package command

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

func tree(t *testing.T) *Node {
	t.Helper()
	var parts []index.Part
	for _, service := range []string{"orchestrator", "parts"} {
		raw, err := os.ReadFile("../index/testdata/" + service + ".yml")
		if err != nil {
			t.Fatal(err)
		}
		part, _, err := index.FromSpec(service, raw)
		if err != nil {
			t.Fatal(err)
		}
		parts = append(parts, part)
	}
	commands, _ := index.Commands(parts, index.Index{})
	return NewTree(commands, parts)
}

// sent is the request of a command line: method, path, body and headers.
func sent(t *testing.T, line, stdin string) (string, error) {
	t.Helper()
	parsed, err := tree(t).Parse(split(line))
	if err != nil {
		return "", err
	}
	r, err := parsed.Request(strings.NewReader(stdin), false)
	if err != nil {
		return "", err
	}
	out := r.Method + " " + r.Path
	if r.Body != nil {
		out += " " + string(r.Body)
	}
	return out, nil
}

// split is a shell for tests: ” keeps an empty argument.
func split(line string) []string {
	args := strings.Fields(line)
	for i, arg := range args {
		if arg == "''" {
			args[i] = ""
		}
	}
	return args
}

func TestRequests(t *testing.T) {
	const runs = "GET /orchestrator/api/processes/gc/runs"
	for _, c := range []struct{ line, stdin, want string }{
		{"orchestrator processes", "", "GET /orchestrator/api/processes"},
		{"orchestrator runs --kind gc", "", runs},
		{"orchestrator runs --kind=gc --limit 5 -o json", "", runs + "?limit=5"},
		// Options before the command and between its words.
		{"--kind gc orchestrator runs", "", runs},
		{"orchestrator --kind gc -o json runs --limit=5", "", runs + "?limit=5"},
		{"-ojson orchestrator --kind runs runs", "", "GET /orchestrator/api/processes/runs/runs"},
		{"orchestrator --dry-run start --kind gc", "", `POST /orchestrator/api/processes/gc/runs {"dryRun":true}`},
		{"orchestrator start --kind gc", "", "POST /orchestrator/api/processes/gc/runs {}"},
		{"orchestrator start --kind gc --dry-run=false", "", `POST /orchestrator/api/processes/gc/runs {"dryRun":false}`},
		// A value is one path segment.
		{"orchestrator runs --kind a/b?c", "", "GET /orchestrator/api/processes/a%2Fb%3Fc/runs"},
		// Position or option, default, fixed, lists.
		{"parts list lab", "", "GET /parts/api/shelves/lab/parts?bodies=false&kind=part"},
		{"parts list --shelf lab --bodies --tag new,old --tag NEW", "", "GET /parts/api/shelves/lab/parts?bodies=true&kind=part&tag=new&tag=old&tag=new"},
		{"parts block --part 7 it is broken", "", `PATCH /parts/api/parts/7 {"blocked":true,"note":{"level":3,"text":"it is broken"}}`},
		{"parts block --part 7 -- --not an --option", "", `PATCH /parts/api/parts/7 {"blocked":true,"note":{"level":3,"text":"--not an --option"}}`},
		{"parts block --part -7 --level 4 -5", "", `PATCH /parts/api/parts/-7 {"blocked":true,"note":{"level":4,"text":"-5"}}`},
		{"parts rank --part 7 --above 3", "", `PATCH /parts/api/parts/7 {"above":"3","dryRun":true}`},
		{"parts rank --part 7 --above <3 --no-dry-run --sizes 1,02 --weight 1.50", "", `PATCH /parts/api/parts/7 {"above":"<3","dryRun":false,"sizes":[1,2],"weight":1.50}`},
		{"parts rank --part 7 --below 3 --dry-run --sizes ,", "", `PATCH /parts/api/parts/7 {"below":"3","dryRun":true,"sizes":[]}`},
		{"parts rank --part 7 --below 3 --above '' --dry-run", "", `PATCH /parts/api/parts/7 {"below":"3","dryRun":true}`},
		// Words that stand for a value, a blank text, and a blank option that is none.
		{"parts change --part 7 --most NONE --lent On --shelf none --kind own", "", `PATCH /parts/api/parts/7/change {"kind":"OWN","lent":true,"most":{"hall":null},"shelf":null}`},
		{"parts change --part 7 --most 09 --lent=FALSE --shelf Nones", "", `PATCH /parts/api/parts/7/change {"lent":false,"most":{"hall":9},"shelf":"Nones"}`},
		{"parts change --part 7 --about '' --lent '' --most= --shelf=", "", `PATCH /parts/api/parts/7/change {"about":""}`},
		// Stdin is the body as it was written, or a field.
		{"parts add --shelf lab", " {\"name\": \"x\", \"weight\": 1.0}\n", `POST /parts/api/shelves/lab/parts {"name": "x", "weight": 1.0}`},
		{"parts note --part 7", "two\nlines\n\n", `PATCH /parts/api/parts/7 {"note":{"text":"two\nlines\n"}}`},
	} {
		if got, err := sent(t, c.line, c.stdin); err != nil || got != c.want {
			t.Errorf("%s\n got %s %v\nwant %s", c.line, got, err, c.want)
		}
	}
}

func TestRequestHeaders(t *testing.T) {
	line, err := tree(t).Parse(split("parts list lab --trace abc --view short"))
	if err != nil {
		t.Fatal(err)
	}
	r, err := line.Request(nil, true)
	if err != nil || r.Header.Get("X-Trace") != "abc" || r.Header.Get("Cookie") != "view=short" || r.App != "parts" {
		t.Error(r, err)
	}
	line, _ = tree(t).Parse(split("parts log 7"))
	r, _ = line.Request(nil, true)
	if r.Timeout.Seconds() != 90 || r.Header.Get("Accept") != "text/plain" {
		t.Error(r)
	}
	line, _ = tree(t).Parse(split("parts block --part 7 x"))
	r, _ = line.Request(nil, true)
	if r.Header.Get("Content-Type") != "application/merge-patch+json" {
		t.Error(r)
	}
}

func TestTextIsTheTable(t *testing.T) {
	for output, json := range map[string]bool{"table": false, "text": false, "json": true} {
		if line, err := tree(t).Parse(split("orchestrator processes -o " + output)); err != nil || line.JSON != json {
			t.Error(output, line, err)
		}
	}
}

// The messages are the Java CLI's where it has them.
func TestWrongLines(t *testing.T) {
	for _, c := range []struct {
		line, stdin, message string
		usage                bool
	}{
		{"", "", "Name a command.", true},
		{"orchestrator", "", "Name a command.", true},
		{"nope", "", "Unmatched argument at index 0: 'nope'", true},
		{"orchestrator nope x", "", "Unmatched arguments from index 1: 'nope', 'x'", true},
		{"orchestrator --nope", "", "Unknown option: '--nope'", true},
		{"orchestrator runs", "", "Missing required option: '--kind=<kind>'", true},
		{"parts list lab --tag x", "", "Invalid value for option '--tag': expected one of [new, old] (case-insensitive) but was 'x'", true},
		{"orchestrator runs --nope x", "", "Missing required option: '--kind=<kind>'", true},
		{"orchestrator runs --kind x --nope --blah", "", "Unknown options: '--nope', '--blah'", true},
		{"orchestrator runs --kind x --limit 3 extra", "", "Unmatched argument at index 6: 'extra'", true},
		{"orchestrator runs --kind", "", "Missing required parameter for option '--kind' (<kind>)", true},
		{"orchestrator runs --kind --limit 3", "", "Expected parameter for option '--kind' but found '--limit'", true},
		{"orchestrator runs --kind x --limit abc", "", "Invalid value for option '--limit': 'abc' is not an int", true},
		{"orchestrator runs --kind gc --kind scan", "", "option '--kind' (<kind>) should be specified only once", true},
		{"orchestrator start --kind gc --dry-run --dry-run", "", "option '--dry-run' should be specified only once", true},
		{"orchestrator processes -o json --output json", "", "option '--output' (table|json) should be specified only once", true},
		{"orchestrator processes -o", "", "Missing required parameter for option '-o' (table|json)", true},
		{"orchestrator start --kind x --dry-run=maybe", "", "Invalid value for option '--dry-run': 'maybe' is not a boolean", true},
		{"orchestrator processes --yes", "", "Unknown option: '--yes'", true},
		{"parts block", "", "Missing required options and parameters: '--part=<part>', '<text>'", true},
		{"parts delete", "", "Missing required parameter: '<id>'", true},
		{"parts rank --part 7 --above 3 --sizes 1,x", "", "Invalid value for option '--sizes': 'x' is not an int", true},
		{"parts rank --part 7 --above 3 --weight 0x1", "", "Invalid value for option '--weight': '0x1' is not a number", true},
		{"parts add", `{"name":"x"}`, "Missing required option: '--shelf=<shelf>'", true},

		{"orchestrator processes -o xml", "", "--output is table or json, not 'xml'.", false},
		{"orchestrator processes --orchestrator-url http://x", "", "--orchestrator-url is gone: qits finds the services itself. A test sets QITS_ORCHESTRATOR_URL instead.", false},
		{"orchestrator --orchestrator-url=http://x processes", "", "--orchestrator-url is gone", false},
		{"parts list lab --limit 0", "", "--limit is at least 1, not 0.", false},
		{"parts list lab --limit 101", "", "--limit is at most 100, not 101.", false},
		{"parts rank --part 7 --above 3 --sizes 10", "", "--sizes is at most 9, not 10.", false},
		{"orchestrator runs --kind ''", "", "--kind needs a value.", false},
		{"orchestrator runs --kind ..", "", "--kind cannot be '..'.", false},
		{"parts rank --part 7", "", "Give exactly one of --above and --below. Nothing was sent.", false},
		{"parts rank --part 7 --above 1 --below 2", "", "Give exactly one of --above and --below. Nothing was sent.", false},
		{"parts change --part 7", "", "Nothing to change: give --about, --kind, --lent, --most or --shelf.", false},
		{"parts change --part 7 --most=", "", "Nothing to change: give --about, ", false},
		{"parts change --part 7 --most 10", "", "--most must be a whole number from 0 to 9, or `none`, not '10'.", false},
		{"parts change --part 7 --most x", "", "--most must be a whole number from 0 to 9, or `none`, not 'x'.", false},
		{"parts change --part 7 --lent 1", "", "--lent must be on, off, true or false, not '1'.", false},
		{"parts change --part 7 --lent", "", "Missing required parameter for option '--lent' (<on|off>)", true},
		{"parts add --shelf x", "{\n\"a\" 1}", "The payload on stdin is not JSON (invalid character '1' after object key, line 2). Nothing was sent.", false},
		{"parts add --shelf x", "[1]", "The payload on stdin must be a JSON object, not an array. Nothing was sent.", false},
		{"parts note --part 7", "\n", "Nothing on stdin: pipe the note.text in, as in `printf %s ... | qits parts note`. Nothing was sent.", false},
		{"parts note --part 7", "\xff", "not UTF-8", false},
	} {
		_, err := sent(t, c.line, c.stdin)
		var usage *UsageError
		var failed *failure.Error
		switch {
		case err == nil, !strings.HasPrefix(err.Error(), c.message) && c.message != "not UTF-8":
			t.Errorf("%s\n got %v\nwant %s", c.line, err, c.message)
		case c.usage != errors.As(err, &usage), !c.usage && (!errors.As(err, &failed) || failed.Exit != 2):
			t.Errorf("%s: %#v", c.line, err)
		}
	}
	for _, value := range []string{"null", `"x"`, "1", "true"} {
		if _, err := sent(t, "parts add --shelf x", value); err == nil {
			t.Error(value)
		}
	}
}

func TestUnknownIsOnlyAWord(t *testing.T) {
	for line, want := range map[string]bool{"nope": true, "orchestrator nope": true, "orchestrator": false, "--nope": false, "orchestrator runs": false} {
		_, err := tree(t).Parse(split(line))
		var usage *UsageError
		if !errors.As(err, &usage) || usage.Unknown != want {
			t.Errorf("%s: %#v", line, err)
		}
	}
}

func TestEmptyStdinWantsTheSchema(t *testing.T) {
	// Also when a required option is missing, as in the Java CLI.
	for _, line := range []string{"parts add --shelf x", "parts add"} {
		if _, err := sent(t, line, " \n"); err != ErrNoBody {
			t.Errorf("%s: %v", line, err)
		}
		parsed, _ := tree(t).Parse(split(line))
		if _, err := parsed.Request(nil, true); err != ErrNoBody {
			t.Errorf("%s: %v", line, err)
		}
	}
}

func TestHelpAndVersionNeedNothingElse(t *testing.T) {
	for _, line := range []string{"orchestrator runs -h", "orchestrator --help --nope", "-h", "orchestrator runs --limit x -hV", "-h orchestrator runs"} {
		if parsed, err := tree(t).Parse(split(line)); err != nil || !parsed.Help {
			t.Errorf("%s: %v", line, err)
		}
	}
	for _, line := range []string{"-V", "orchestrator runs --version"} {
		if parsed, err := tree(t).Parse(split(line)); err != nil || !parsed.Version {
			t.Errorf("%s: %v", line, err)
		}
	}
	// A value is no option.
	if parsed, err := tree(t).Parse([]string{"parts", "block", "--part", "1", "--", "-h"}); err != nil || parsed.Help {
		t.Error(err)
	}
}

// One name may be a switch in one command and take a value in another.
func TestAnOptionOfTwoKinds(t *testing.T) {
	commands := []index.Command{
		{Command: "a x", Args: []index.Arg{{Key: "all", Name: "all", Type: "boolean", Options: []string{"--all"}}}},
		{Command: "a y", Args: []index.Arg{{Key: "all", Name: "all", Type: "string", Options: []string{"--all"}}}},
		{Command: "a", Args: []index.Arg{{Key: "w", Name: "w", Type: "string", Position: 1}}},
	}
	root := NewTree(commands, nil)
	for line, want := range map[string]string{"a --all x": "a x map[all:true]", "a --all v y": "a y map[all:v]", "a w": "a map[w:w]", "a w x": "", "a x": "a x map[]"} {
		parsed, err := root.Parse(split(line))
		got := ""
		if err == nil {
			got = fmt.Sprint(parsed.Node.Command.Command, " ", parsed.Values)
		}
		if got != want {
			t.Errorf("%s: %q %v", line, got, err)
		}
	}
}

func TestHelp(t *testing.T) {
	for _, words := range []string{"", "parts", "orchestrator", "orchestrator runs", "parts list", "parts add", "parts block", "parts change", "parts delete", "parts note", "parts rank"} {
		var out strings.Builder
		tree(t).Find(strings.Fields(words)).Help(&out)
		file := "testdata/help/" + strings.ReplaceAll("qits "+words, " ", "-") + ".txt"
		if os.Getenv("QITS_GOLDEN_UPDATE") == "true" {
			os.MkdirAll("testdata/help", 0o755)
			os.WriteFile(file, []byte(out.String()), 0o644)
		}
		if want, _ := os.ReadFile(file); string(want) != out.String() {
			t.Errorf("%s differs (QITS_GOLDEN_UPDATE=true writes it):\n%s", file, out.String())
		}
		for _, line := range strings.Split(out.String(), "\n") {
			if len([]rune(line)) > width && !strings.HasPrefix(line, "  qits") {
				t.Errorf("%s: too wide: %s", words, line)
			}
		}
	}
}

func TestStated(t *testing.T) {
	if stated(5.0) != json.Number("5") || stated("a") != "a" {
		t.Error("stated")
	}
}

func TestServicesShareAGroup(t *testing.T) {
	part := func(service, summary string, notes ...string) index.Part {
		return index.Part{Service: service, Groups: map[string]index.Group{"g": {Summary: summary, Notes: notes}}}
	}
	commands := []index.Command{{Command: "g x"}}
	parts := []index.Part{part("c", "Third.", "Two.", "Three."), part("b", "Second.", "One.", "Two."), part("a", "", "One.")}
	got := NewTree(commands, parts).Find([]string{"g"}).Group
	if got.Summary != "Second." || strings.Join(got.Notes, " ") != "One. Two. Three." {
		t.Errorf("%+v", got)
	}
}

// A command may take --version for itself; -V stays the program's.
func TestAVersionOfItsOwn(t *testing.T) {
	root := NewTree([]index.Command{{Command: "rollback", Method: "POST", Path: "/rollbacks",
		Args: []index.Arg{{Key: "version", Options: []string{"--version"}, In: "query", Name: "version", Type: "string", Required: true}}}}, nil)
	line, err := root.Parse(split("rollback --version 2026.1204.1"))
	if err != nil || line.Version || len(line.Values) != 1 {
		t.Fatalf("%v %+v", err, line)
	}
	if line, err = root.Parse(split("rollback -V")); err != nil || !line.Version {
		t.Errorf("%v %+v", err, line)
	}
}

func TestAHiddenCommandIsInNoList(t *testing.T) {
	root := NewTree([]index.Command{{Command: "a x", Hidden: true}, {Command: "b x", Hidden: true}, {Command: "b y"}}, nil)
	var out strings.Builder
	root.Help(&out)
	if got := out.String(); strings.Contains(got, "\n  a ") || !strings.Contains(got, "\n  b ") {
		t.Error(got)
	}
	if _, err := root.Parse([]string{"a", "x"}); err != nil {
		t.Error("it still runs:", err)
	}
}
