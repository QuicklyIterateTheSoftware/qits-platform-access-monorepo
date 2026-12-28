package waits

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// The grammar of --when, and its limits, are those of the selections in
// qits-eventstream: what one refuses, the other refuses. It is checked here
// because a mistyped group would be a wait that never fires.
const (
	mostGroups     = 16
	mostConditions = 8
	mostSegments   = 8
	longestPath    = 256
	longestValue   = 1024
	longestEvent   = 128

	operators = `=^?!"`
	forms     = "path=value, path^=value, path? or !path"
)

var segment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*(\[])?$`)

// condition is one, as the service takes it. Absent is "exists" with false.
type condition struct {
	Path  string `json:"path"`
	Op    string `json:"op"` // exact, prefix or exists
	Value any    `json:"value"`
}

// parseWhen reads one --when: conditions that must all hold.
func parseWhen(group string) ([]condition, error) {
	words, err := split(group)
	if err != nil {
		return nil, err
	}
	switch {
	case len(words) == 0:
		return nil, failure.Usagef("--when is empty. Give conditions, for example --when 'releaseRequestQualifiedId=<id> phase=build state=SUCCEEDED'.")
	case len(words) > mostConditions:
		return nil, failure.Usagef("--when '%s' has %d conditions; the most is %d.", strings.TrimSpace(group), len(words), mostConditions)
	}
	var all []condition
	for _, word := range words {
		one, err := parseCondition(word)
		if err != nil {
			return nil, err
		}
		all = append(all, one)
	}
	return all, nil
}

func wrong(word, format string, args ...any) error {
	return failure.Usagef("--when: '"+strings.ReplaceAll(word, "%", "%%")+"' "+format, args...)
}

// split breaks the group at white space outside quotes. The quotes stay.
func split(group string) ([]string, error) {
	var words []string
	word, quoted, escaped := "", false, false
	for _, r := range group {
		switch {
		case quoted:
			word += string(r)
			if escaped {
				escaped = false
			} else if r == '\\' {
				escaped = true
			} else if r == '"' {
				quoted = false
			}
		case unicode.IsSpace(r):
			if word != "" {
				words = append(words, word)
			}
			word = ""
		default:
			word += string(r)
			quoted = r == '"'
		}
	}
	if quoted {
		return nil, wrong(word, "has a quote that is not closed.")
	}
	if word != "" {
		words = append(words, word)
	}
	return words, nil
}

func parseCondition(word string) (condition, error) {
	if name, absent := strings.CutPrefix(word, "!"); absent {
		if strings.ContainsAny(name, operators) {
			return condition{}, wrong(word, "is not a condition. !path takes a path alone, and asks that it is absent.")
		}
		return condition{name, "exists", false}, checkPath(word, name)
	}
	end := strings.IndexAny(word, operators)
	if end < 0 {
		end = len(word)
	}
	path, rest := word[:end], word[end:]
	if err := checkPath(word, path); err != nil {
		return condition{}, err
	}
	op := ""
	switch {
	case rest == "":
		return condition{}, wrong(word, "has no operator. Write %s.", forms)
	case rest == "?":
		return condition{path, "exists", true}, nil
	case rest[0] == '?':
		return condition{}, wrong(word, "has text after the ?. path? stands alone: it asks that the field is present.")
	case strings.HasPrefix(rest, "^="):
		op, rest = "prefix", rest[2:]
	case rest[0] == '=' && !strings.HasPrefix(rest, "=="):
		op, rest = "exact", rest[1:]
	default:
		return condition{}, wrong(word, "has an operator qits does not know. Write %s.", forms)
	}
	if rest == "" {
		return condition{}, wrong(word, "has an empty value. To match an empty string, write %s=\"\".", path)
	}
	value, err := parseValue(word, rest)
	switch {
	case err != nil:
		return condition{}, err
	case op == "prefix" && value == "":
		return condition{}, wrong(word, "asks for an empty prefix, which every value has. Write %s? instead.", path)
	case utf8.RuneCountInString(value) > longestValue:
		return condition{}, wrong(word, "has a value longer than %d characters.", longestValue)
	}
	return condition{path, op, value}, nil
}

func checkPath(word, path string) error {
	if path == "" {
		return wrong(word, "names no path. Write %s, for example releaseRequestQualifiedId=<id> or entities[].status=VERIFIED.", forms)
	}
	if len(path) > longestPath {
		return wrong(word, "has a path longer than %d characters.", longestPath)
	}
	segments := strings.Split(path, ".")
	if len(segments) > mostSegments {
		return wrong(word, "has a path of %d segments; the most is %d.", len(segments), mostSegments)
	}
	if slices.ContainsFunc(segments, func(one string) bool { return !segment.MatchString(one) }) {
		return wrong(word, "has the path '%s', which is not one. A path is field names joined by dots; [] after a field means any element of that array: entities[].status.", path)
	}
	return nil
}

// parseValue is the value as written, or the inside of a quoted one.
func parseValue(word, raw string) (string, error) {
	if raw[0] != '"' {
		if strings.Contains(raw, `"`) {
			return "", wrong(word, `has a quote inside the value. Quote the whole value: label="two words".`)
		}
		return raw, nil
	}
	var value []byte
	for i := 1; i < len(raw); i++ {
		switch {
		case raw[i] == '\\' && i+1 < len(raw) && (raw[i+1] == '"' || raw[i+1] == '\\'):
			i++
			value = append(value, raw[i])
		case raw[i] == '"' && i != len(raw)-1:
			return "", wrong(word, "has text after the closing quote.")
		case raw[i] == '"':
			return string(value), nil
		default:
			value = append(value, raw[i])
		}
	}
	return "", wrong(word, "has a quote that is not closed.")
}

// written is a group of the service's as a person writes it.
func written(group *answer.Value) string {
	quoted := func(value string) string {
		if value != "" && !strings.ContainsFunc(value, unicode.IsSpace) && !strings.ContainsAny(value, `"\`) {
			return value
		}
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(value) + `"`
	}
	var parts []string
	for _, one := range answer.Of(map[string]any{"all": group}).Items("all") {
		path, op, value := one.Text("path"), strings.ToLower(one.Text("op")), one.Text("value")
		has := !one.At("value").Null()
		switch {
		case op == "exact" && has:
			path += "=" + quoted(value)
		case op == "prefix" && has:
			path += "^=" + quoted(value)
		case op == "absent", op == "exists" && value == "false":
			path = "!" + path
		case op == "exists":
			path += "?"
		default:
			path += " " + op
			if has {
				path += " " + quoted(value)
			}
		}
		parts = append(parts, path)
	}
	return safetext.Line(strings.Join(parts, " "))
}
