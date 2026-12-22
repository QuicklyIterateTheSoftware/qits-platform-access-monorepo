package main

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// difference is one thing Go and Java do not do alike. kind and text together
// are what an entry of `allowed` matches.
type difference struct {
	kind, text string
	where      string // the case
}

func (d difference) String() string { return d.kind + ": " + d.text }

// both runs one line through both programs, each with a host of its own.
func both(goes, java program, open func() *host, stdin string, args []string) (ours, theirs outcome, err error) {
	for _, side := range []struct {
		program program
		into    *outcome
	}{{goes, &ours}, {java, &theirs}} {
		h := open()
		*side.into, err = side.program.run(h, stdin, args...)
		h.Close()
		if err != nil {
			return ours, theirs, err
		}
	}
	return ours, theirs, nil
}

func short(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if letters := []rune(text); len(letters) > 300 {
		text = string(letters[:300]) + "..."
	}
	return "«" + text + "»"
}

func asked(requests []string) string {
	if len(requests) == 0 {
		return "nothing"
	}
	return strings.Join(requests, " + ")
}

// requests shows both sides. For one request each to one path it shows only
// what is sent there, so that an entry of `allowed` cannot hide another path.
func requests(ours, theirs []string) string {
	if len(ours) == 1 && len(theirs) == 1 {
		split := func(request string) (string, string) {
			end := strings.IndexAny(request, " ?")
			if next := strings.IndexAny(request[end+1:], " ?"); next >= 0 {
				return request[:end+1+next], strings.TrimSpace(request[end+1+next:])
			}
			return request, "nothing"
		}
		path, a := split(ours[0])
		if same, b := split(theirs[0]); same == path {
			return path + ": Go " + a + ", Java " + b
		}
	}
	return "Go " + asked(ours) + ", Java " + asked(theirs)
}

// compare says what differs between two outcomes, but for the output.
func compare(ours, theirs outcome) (out []difference) {
	for _, wrong := range append(slices.Clone(ours.wrong), theirs.wrong...) {
		out = append(out, difference{kind: "not compared", text: wrong})
	}
	if len(out) > 0 {
		return out
	}
	if ours.exit != theirs.exit { // all else follows from it
		return []difference{{kind: "exit", text: fmt.Sprintf("Go %d after %s %s, Java %d after %s %s",
			ours.exit, asked(ours.requests), short(ours.err), theirs.exit, asked(theirs.requests), short(theirs.err))}}
	}
	if !slices.Equal(ours.requests, theirs.requests) {
		out = append(out, difference{kind: "request", text: requests(ours.requests, theirs.requests)})
	}
	if ours.err != theirs.err {
		text := "Go " + short(ours.err) + ", Java " + short(theirs.err)
		if more, ends := strings.CutSuffix(theirs.err, ours.err); ends && ours.err != "" {
			text = "Java says first " + short(more)
		}
		if ours.exit == 2 && len(ours.requests)+len(theirs.requests) == 0 {
			text = "used wrongly, " + text
		}
		out = append(out, difference{kind: "stderr", text: text})
	}
	return out
}

// output compares stdout: as it is with -o json, else only whether there is
// any, for tables may differ.
func output(ours, theirs outcome, json bool) []difference {
	if ours.exit != theirs.exit || ours.out == theirs.out {
		return nil
	}
	if !json {
		if (ours.out == "") == (theirs.out == "") {
			return nil
		}
		return []difference{{kind: "table", text: "Go " + short(ours.out) + ", Java " + short(theirs.out)}}
	}
	a, wrong := parsed(ours.out)
	b, failed := parsed(theirs.out)
	if wrong != nil || failed != nil {
		return []difference{{kind: "json", text: "Go prints " + form(ours.out, wrong) + ", Java " + form(theirs.out, failed)}}
	}
	places := map[string]bool{}
	differing(a, b, "", places)
	if len(places) == 0 {
		return []difference{{kind: "json", text: "only the layout"}}
	}
	return []difference{{kind: "json", text: strings.Join(slices.Sorted(maps.Keys(places)), ", ")}}
}

func form(out string, err error) string {
	switch {
	case out == "":
		return "nothing"
	case err != nil:
		return "text"
	}
	return "JSON"
}

// words is what a help text promises: options with their form, positions,
// exit codes and examples.
type words struct{ arguments, codes, examples []string }

var (
	optionLine   = regexp.MustCompile(`^ +(?:-\w, )?(--[a-z0-9-]+)(=|\[=| |$)`)
	positionLine = regexp.MustCompile(`^      \[?<(.+?)>`)
	codeLine     = regexp.MustCompile(`^  (\d+)   \S`)
)

func read(help string) (w words) {
	usage, body, _ := strings.Cut(help, "\n")
	lines := strings.Split(body, "\n")
	for len(lines) > 0 && strings.HasPrefix(lines[0], "       ") { // the usage goes on
		usage += " " + strings.TrimSpace(lines[0])
		lines = lines[1:]
	}
	inExamples := false
	for _, text := range lines {
		if inExamples {
			switch {
			case text == "":
				inExamples = false
			case strings.HasPrefix(text, "  "):
				w.examples = append(w.examples, strings.TrimSpace(text))
			case len(w.examples) > 0: // Java wraps them
				w.examples[len(w.examples)-1] += " " + text
			}
			continue
		}
		inExamples = text == "Examples:"
		if found := optionLine.FindStringSubmatch(text); found != nil {
			if found[1] == "--help" || found[1] == "--version" {
				continue
			}
			option := found[1] + strings.TrimSpace(found[2])
			if strings.Contains(usage+" ", " "+found[1]+" ") || strings.Contains(usage, " "+found[1]+"=") {
				option += " (required)"
			}
			w.arguments = append(w.arguments, option)
		} else if found := positionLine.FindStringSubmatch(text); found != nil {
			w.arguments = append(w.arguments, "<"+found[1]+">")
		} else if found := codeLine.FindStringSubmatch(text); found != nil {
			w.codes = append(w.codes, found[1])
		}
	}
	for i, example := range w.examples {
		w.examples[i] = strings.Join(strings.Fields(example), " ")
	}
	return w
}

// helps compares two help texts. The prose is written anew, so it is not
// compared.
func helps(ours, theirs string) (out []difference) {
	a, b := read(ours), read(theirs)
	// Java breaks an example at any sign, so spaces do not count.
	has := func(list []string, one string) bool {
		dense := func(text string) string { return strings.ReplaceAll(text, " ", "") }
		return slices.ContainsFunc(list, func(other string) bool { return dense(other) == dense(one) })
	}
	for _, part := range []struct {
		name string
		a, b []string
	}{{"", a.arguments, b.arguments}, {"exit code ", a.codes, b.codes}, {"example ", a.examples, b.examples}} {
		for _, one := range part.a {
			if free, ok := strings.CutSuffix(one, " (required)"); ok && has(part.b, free) {
				out = append(out, difference{kind: "help", text: "Go requires " + free})
			} else if !has(part.b, one) {
				out = append(out, difference{kind: "help", text: "only Go has " + part.name + one})
			}
		}
		for _, one := range part.b {
			if !has(part.a, one) && !has(part.a, one+" (required)") {
				out = append(out, difference{kind: "help", text: "only Java has " + part.name + one})
			}
		}
	}
	return out
}
