package observe

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
)

// condition is one condition as the service reads it.
type condition struct {
	Field string `json:"field"`
	Key   string `json:"key,omitempty"`
	Op    string `json:"op"`
	Value any    `json:"value"`
}

// group are conditions that must all hold.
type group struct {
	Conditions []condition `json:"conditions"`
}

// fields are the names in a filter, and those of the service.
var fields = map[string]string{"kind": "kind", "service": "service", "trace": "traceId", "span": "spanId", "level": "severity",
	"body": "body", "name": "name", "status": "status", "event": "event"}

const (
	operators = `=^~?<>!"`
	fieldList = "kind, service, trace, span, level, body, name, status, event, attr.<key>, resource.<key>"
	forms     = "F=V, F^=V, F~V, F?, !F or level>=V"
)

// filters reads each --filter as a group.
func filters(call *handwritten.Call) ([]group, error) {
	var out []group
	given, _ := call.Line.Values["filter"].([]any)
	for _, filter := range given {
		conditions, err := parse(fmt.Sprint(filter))
		if err != nil {
			return nil, err
		}
		out = append(out, group{conditions})
	}
	return out, nil
}

// parse reads the conditions of one filter; none is every record.
func parse(filter string) ([]condition, error) {
	words, err := split(filter)
	if err != nil {
		return nil, err
	}
	conditions := []condition{}
	switch {
	case len(words) == 0:
		return nil, failure.Usagef("--filter is empty. Give conditions, for example --filter 'kind=log level>=ERROR', or --filter '*' for every record.")
	case slices.Contains(words, "*"):
		if len(words) > 1 {
			return nil, failure.Usagef("--filter '%s': * stands alone. It streams every record; give it as a --filter of its own.", strings.TrimSpace(filter))
		}
		return conditions, nil
	}
	for _, word := range words {
		one, err := read(word)
		if err != nil {
			return nil, err
		}
		conditions = append(conditions, one)
	}
	return conditions, nil
}

func wrong(word, why string, args ...any) error {
	return failure.Usagef("--filter: '%s' %s", word, fmt.Sprintf(why, args...))
}

// split cuts the filter at spaces outside of quotes.
func split(filter string) ([]string, error) {
	var words []string
	word, quoted, escaped := "", false, false
	for _, r := range filter {
		if !quoted && unicode.IsSpace(r) {
			if word != "" {
				words = append(words, word)
			}
			word = ""
			continue
		}
		word += string(r)
		switch {
		case escaped:
			escaped = false
		case quoted && r == '\\':
			escaped = true
		case r == '"':
			quoted = !quoted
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

// read reads one condition.
func read(word string) (condition, error) {
	onlyMin := wrong(word, "does not work on level. The level takes >= only, for example level>=ERROR.")
	if name, absent := strings.CutPrefix(word, "!"); absent {
		if strings.ContainsAny(name, operators) {
			return condition{}, wrong(word, "is not a condition. !F takes a field alone, and asks that the field is absent.")
		}
		c, err := field(word, name)
		if err == nil && c.Field == "severity" {
			err = onlyMin
		}
		c.Op, c.Value = "exists", false
		return c, err
	}
	end := strings.IndexAny(word, operators)
	if end < 0 {
		end = len(word)
	}
	c, err := field(word, word[:end])
	if err != nil {
		return c, err
	}
	value := word[end:]
	if value == "" {
		return c, wrong(word, "has no operator. Write %s.", forms)
	}
	for _, one := range [][2]string{{"^=", "prefix"}, {">=", "min"}, {"=", "exact"}, {"~", "contains"}, {"?", "exists"}} {
		if rest, ok := strings.CutPrefix(value, one[0]); ok && !strings.HasPrefix(value, "==") {
			c.Op, value = one[1], rest
			break
		}
	}
	switch isLevel := c.Field == "severity"; {
	case c.Op == "":
		return c, wrong(word, "has an operator qits does not know. Write %s.", forms)
	case isLevel && c.Op != "min":
		return c, onlyMin
	case !isLevel && c.Op == "min":
		return c, wrong(word, "uses >=, which works on level only.")
	case c.Op == "exists":
		if value != "" {
			return c, wrong(word, "has text after the ?. F? stands alone: it asks that the field is present.")
		}
		c.Value = true
		return c, nil
	}
	if value, err = unquote(word, value); err != nil {
		return c, err
	}
	c.Value = value
	switch {
	case value == "":
		return c, wrong(word, "has an empty value.")
	case c.Field == "severity":
		c.Value, err = severity(word, value)
	case c.Field == "traceId" || c.Field == "spanId":
		c.Value = strings.ToLower(value) // the service holds them so
	}
	return c, err
}

func field(word, name string) (condition, error) {
	if name == "" {
		return condition{}, wrong(word, "names no field. Fields: %s.", fieldList)
	}
	for prefix, one := range map[string][2]string{"attr.": {"attribute", "exception.type"}, "resource.": {"resource", "service.version"}} {
		if key, ok := strings.CutPrefix(name, prefix); ok {
			if key == "" {
				return condition{}, wrong(word, "names no key. Write %s<key>, for example %[1]s%s.", prefix, one[1])
			}
			return condition{Field: one[0], Key: key}, nil
		}
	}
	known, ok := fields[name]
	if !ok {
		return condition{}, wrong(word, "names the field '%s', which qits does not know. Fields: %s.", name, fieldList)
	}
	return condition{Field: known}, nil
}

var quoted = regexp.MustCompile(`^"((?:[^"\\]|\\.|\\)*?)"`)

// unquote takes off the quotes. In them, \" and \\ are a quote and a \.
func unquote(word, value string) (string, error) {
	if !strings.HasPrefix(value, `"`) {
		if strings.Contains(value, `"`) {
			return "", wrong(word, `has a quote inside the value. Quote the whole value: body~"connection refused".`)
		}
		return value, nil
	}
	found := quoted.FindStringSubmatch(value)
	switch {
	case found == nil:
		return "", wrong(word, "has a quote that is not closed.")
	case found[0] != value:
		return "", wrong(word, "has text after the closing quote.")
	}
	return strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(found[1]), nil
}

var bands = []string{"TRACE", "DEBUG", "INFO", "WARN", "ERROR", "FATAL"}

func severity(word, value string) (any, error) {
	name := strings.ToUpper(value)
	if name == "WARNING" {
		name = "WARN"
	}
	if slices.Contains(bands, name) {
		return name, nil
	}
	if n, err := strconv.Atoi(value); err == nil && n >= 1 && n <= 24 {
		return n, nil
	}
	return nil, wrong(word, "names no severity. Give TRACE, DEBUG, INFO, WARN, ERROR, FATAL or a number 1-24.")
}
