package tui

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/catalog"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

func option(name string) catalog.Arg {
	return catalog.Arg{Name: name, Options: []string{name}, Label: "<x>", Type: "string"}
}

func with(arg catalog.Arg, change func(*catalog.Arg)) catalog.Arg {
	change(&arg)
	return arg
}

func mustHave(a *catalog.Arg) { a.Required = true }

func leaf(name, behaves string, args ...catalog.Arg) *catalog.Command {
	return &catalog.Command{Name: name, Description: []string{"The " + name + "."}, Runs: true, Behaves: behaves, Args: args}
}

// reader is a command that only reads, as one that fills a list must.
func reader(name string, args ...catalog.Arg) *catalog.Command {
	c := leaf(name, "", args...)
	c.Reads = true
	return c
}

// commands are made up: the TUI needs no real one.
func commands() *catalog.Command {
	thing := with(option("--thing"), func(a *catalog.Arg) { a.Completes = "things" })
	stream := leaf("tap", handwritten.Streaming, option("--filter"))
	stream.Commands = []*catalog.Command{leaf("past", "", option("--since"))}
	secret := leaf("keep", "", option("--name"))
	secret.Stdin = "text"
	hidden := leaf("screen", "")
	hidden.NoTUI = true
	return &catalog.Command{Name: "qits", Commands: []*catalog.Command{
		leaf("instep", handwritten.CI),
		{Name: "builds", Description: []string{"The builds."}, Commands: []*catalog.Command{
			leaf("show", "",
				with(option("--status"), func(a *catalog.Arg) { a.Values = []string{"RED", "GREEN"} }),
				catalog.Arg{Name: "--logs", Options: []string{"--logs"}, Type: "boolean"},
				with(option("--limit"), func(a *catalog.Arg) { a.Fallback = "20" }),
				with(option("--project"), mustHave),
				catalog.Arg{Name: "<build>", Label: "<build>", Type: "string", Required: true}),
		}},
		leaf("pick", "",
			with(option("--part"), func(a *catalog.Arg) { a.Completes, a.Column, a.Required = "parts", "THE ID", true }),
			with(option("--live-part"), func(a *catalog.Arg) { a.Completes, a.Column, a.Where = "parts", "THE ID", "STATE=LIVE" }),
			option("--other"), thing),
		reader("things", with(option("--output"), func(a *catalog.Arg) { a.Values = []string{"table"} })),
		reader("parts", with(option("--thing"), func(a *catalog.Arg) { a.Needed = true }), option("--other")),
		stream, secret, hidden,
		leaf("opener", handwritten.Browser),
		leaf("loop", "", with(option("--a"), func(a *catalog.Arg) { a.Completes = "as" }), with(option("--b"), func(a *catalog.Arg) { a.Completes = "bs" })),
		reader("as", with(option("--b"), mustHave)), reader("bs", with(option("--a"), mustHave)),
	}}
}

// fakeQits answers in place of qits, and writes down each command line.
const fakeQits = `#!/bin/sh
echo "$*" >> "$0.calls"
[ -e "$0.fail" ] && { echo "401 - no" >&2; echo more >&2; exit 1; }
case "$1$2" in
  things--output)
    while [ -e "$0.hold" ] && kill -0 $PPID; do sleep 0.01; done
    printf 'SLUG  NAME\none   The first\ntwo   The second\n\nnot a row\n';;
  parts--thing)  printf 'STATE   THE ID  X\nLIVE    p1      y\nFAILED  p2      y\n';;
  buildsshow)
    [ "$3" = many ] || { echo "tui=$QITS_TUI"; echo "to stderr" >&2; exit 3; }
    echo "the width is $QITS_TUI_WIDTH"
    printf '%097d\n' 0 | tr 0 x
    for i in $(seq 40); do echo "line $i"; done;;
  keep)   read value; echo "got ${#value} characters"; echo "argv=$*";;
  tap)    echo tick; sleep 60 & wait;;
  *)      echo "tui=$QITS_TUI"; echo "to stderr" >&2; exit 3;;
esac
`

type world struct {
	*testing.T
	*app
	program string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	path := filepath.Join(t.TempDir(), "qits")
	if err := os.WriteFile(path, []byte(fakeQits), 0o755); err != nil {
		t.Fatal(err)
	}
	r := newRunner(func() string { return path }, func() {}, func(do func() error) error { return do() })
	t.Cleanup(func() {
		r.end()
		r.lists.Wait() // a list writes into the directory that is removed next
	})
	a := newApp(commands(), "qits tui · here", false, r)
	a.size = frame{width: 100, height: 30}
	return &world{t, a, path}
}

var style = regexp.MustCompile("\x1b\\[[0-9;]*m")

func (w *world) screenText() string {
	return style.ReplaceAllString(strings.Join(w.size.render(w.view()), "\n"), "")
}

// keys presses one key for each word; a word in quotes is typed.
func (w *world) keys(line string) {
	for _, word := range strings.Fields(line) {
		if text, err := strconv.Unquote(word); err == nil {
			for _, r := range text {
				w.press(key(string(r)))
			}
		} else {
			w.press(key(word))
		}
		w.view()
	}
}

// on walks from the root to a command, and then to a row.
func (w *world) on(path, name string) {
	w.Helper()
	w.selection = newSelection(w.root())
	w.top()
	for _, word := range append(strings.Fields(path), name) {
		if word == "" {
			continue
		}
		i := slices.IndexFunc(w.entries(), func(e entry) bool { return e.name == word })
		if i < 0 {
			w.Fatalf("no row %s in\n%s", word, w.screenText())
		}
		w.selected = i
		if w.entries()[i].child != nil {
			w.press(enter)
		}
	}
}

func (w *world) shows(texts ...string) {
	w.Helper()
	for _, text := range texts {
		if screen := w.screenText(); !strings.Contains(screen, text) {
			w.Fatalf("%q is not in\n%s", text, screen)
		}
	}
}

func (w *world) not(text string) {
	w.Helper()
	if screen := w.screenText(); strings.Contains(screen, text) {
		w.Fatalf("%q is in\n%s", text, screen)
	}
}

func (w *world) until(text string) {
	w.Helper()
	for end := time.Now().Add(10 * time.Second); !strings.Contains(w.screenText(), text); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(end) {
			w.Fatalf("%q never came:\n%s", text, w.screenText())
		}
	}
}

// hold keeps the list of things from answering until release is called. A test
// that fails before that removes the file with its directory, and a script whose
// test process is gone stops waiting too.
func (w *world) hold() (release func()) {
	w.Helper()
	path := w.program + ".hold"
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		w.Fatal(err)
	}
	return func() {
		w.Helper()
		if err := os.Remove(path); err != nil {
			w.Fatal(err)
		}
	}
}

func (w *world) calls() []string {
	raw, _ := os.ReadFile(w.program + ".calls")
	return strings.Split(strings.TrimSpace(string(raw)), "\n")
}

func (w *world) names() string {
	var names []string
	for _, e := range w.entries() {
		names = append(names, e.name)
	}
	return strings.Join(names, " ")
}

func TestDrillingDownBuildsTheCommandLine(t *testing.T) {
	w := newWorld(t)
	w.shows("qits tui · here", "┌ qits ─", "builds              ▸ The builds.", " $ qits\n")
	if got := w.names(); got != "builds pick things parts tap keep opener loop as bs instep" {
		t.Error("what is for CI stands last, and the screen itself is not there:", got)
	}
	w.on("builds show", "")
	w.shows("┌ builds ▸ show ─", " $ qits builds show\n", "* <build>", "* --project", "  --limit               20", "RED GREEN", "--status              (any)")
	if got := w.names(); got != "<build> --project --status --logs --limit" {
		t.Error("required ones first:", got)
	}
	w.keys(`enter "a\x20b" enter down enter "qits" enter`)
	w.shows(" $ qits builds show 'a b' --project qits\n")
	w.keys(`escape`)
	w.shows(" $ qits builds\n")
	w.keys("escape escape escape")
	w.shows(" $ qits\n")
}

func TestMovingAndFiltering(t *testing.T) {
	w := newWorld(t)
	w.keys(`"j" "j" "k" down up up`)
	w.shows("builds              ▸ The builds.")
	w.keys("up")
	w.shows("instep              ▸")
	w.keys(`"/" "pikc" backspace backspace`)
	w.shows("/pi ┐", "pick                ▸ The pick.")
	w.not("The builds.")
	w.keys(`"q"`)
	if w.quit {
		t.Error("q is a letter in the filter")
	}
	w.keys("escape")
	w.shows("The builds.")
	w.keys(`"q"`)
	if !w.quit {
		t.Error("q quits")
	}
}

// Whoever chose something with a filter is out of it: q quits again.
func TestAChoiceEndsTheFilter(t *testing.T) {
	w := newWorld(t)
	w.keys(`"/" "tap"`)
	w.shows("/tap ┐", "␛ leave the filter")
	w.keys("enter")
	w.shows("q quit")
	w.keys(`"/" "filt" enter "x" enter`)
	w.shows(" $ qits tap --filter x\n", "past", "--filter            ▸ x", "q quit")
	w.on("builds show", "")
	w.keys(`"/" "logs" enter`)
	w.shows(" $ qits builds show --logs\n", "--logs              ▸ on", "q quit")
	w.keys(`"q"`)
	if !w.quit {
		t.Error("q is no letter any more")
	}
}

func TestScrolling(t *testing.T) {
	w := newWorld(t)
	w.on("builds show", "<build>")
	w.keys(`enter "many" enter down enter "p" enter ctrl-r`)
	w.until("30 above · PgUp · exit 0 ┐")
	w.shows("│ line 40 ")
	w.keys("page-up")
	w.shows("18 above · PgUp · 12 below · PgDn · exit 0 ┐", "│ line 16 ", "│ line 28 ")
	w.not("line 29 ")
	w.keys("page-up page-up page-up")
	w.shows(" output ", "│ the width is 95 ", "│ xx  ", "│ line 10 ")
	w.not("above")
	w.keys("page-down page-down page-down")
	w.shows("│ line 40 ")
	w.not("below")
	w.keys("page-up ctrl-r") // a new run shows its end
	w.until("30 above · PgUp · exit 0 ┐")
}

func TestEditing(t *testing.T) {
	w := newWorld(t)
	w.on("builds show", "--status")
	w.keys("enter")
	w.shows("┌ --status ─", "▸ RED", "  GREEN")
	w.keys(`"gre"`)
	w.shows("gre ┐", "▸ GREEN")
	w.not("RED")
	w.keys("enter")
	w.shows(" $ qits builds show --status GREEN\n", "--status            ▸ GREEN")
	w.keys(`enter down escape enter "blue" enter`)
	w.shows(" $ qits builds show --status GREEN\n") // Esc, and what is no value, change nothing

	w.on("builds show", "--logs")
	w.keys("enter")
	w.shows("--logs\n", "▸ on")
	w.keys("enter")
	w.shows(" $ qits builds show\n")

	w.on("builds show", "--limit")
	w.keys(`enter "5q" enter enter`)
	w.shows("▸ 5q_") // a field starts with the value
	w.keys("backspace enter")
	w.shows("--limit 5\n")
	w.keys("enter backspace enter")
	w.shows(" $ qits builds show\n")
}

func TestThePlatformFillsAList(t *testing.T) {
	w := newWorld(t)
	w.on("pick", "")
	if got := w.names(); got != "--thing --part --live-part --other" {
		t.Error("what a list needs stands above it:", got)
	}
	w.on("pick", "--part")
	w.keys("enter")
	w.shows("pick --thing first", "--thing             ▸")
	if got := w.calls(); got[0] != "" {
		t.Error("nothing was to be asked:", got)
	}
	release := w.hold()
	w.keys("enter")
	w.shows("loading…")
	release()
	w.until("▸ one   The first")
	w.not("not a row")
	w.keys(`"SECOND" enter`)
	w.shows(" $ qits pick --thing two\n")
	w.on("pick", "--thing") // the list is known
	w.keys("enter down enter")
	w.shows(" $ qits pick --thing two\n")

	w.on("pick", "--other")
	w.keys(`enter "x" enter`)
	w.jump("--thing")
	w.keys("enter enter")
	w.jump("--part")
	w.keys("enter")
	w.until("▸ LIVE    p1")
	w.keys(`"failed" enter`)
	w.shows(" $ qits pick --thing one --part p2 --other x\n")
	if got := strings.Join(w.calls(), "|"); got != "things --output table|parts --thing one --other x" {
		t.Error(got)
	}

	// --live-part filters STATE=LIVE and keeps a separate cache entry from --part.
	w.jump("--live-part")
	w.keys("enter")
	w.until("▸ LIVE    p1")
	w.not("FAILED")
	w.keys("enter")
	w.shows("--live-part p1")

	// Another thing has other parts.
	w.jump("--thing")
	w.keys("enter down enter")
	w.shows(" $ qits pick --thing two --other x\n")
	// Ctrl-L asks again.
	w.jump("--thing")
	release = w.hold()
	w.keys("enter ctrl-l")
	w.shows("loading…")
	release()
	w.until("The first")
	w.keys(`"three"`)
	w.shows("▸ not in the list: three")
	w.keys("enter")
	w.shows("--thing three")
	if got := w.calls(); len(got) != 4 {
		t.Error(got)
	}
}

func TestAListThatFailsIsAField(t *testing.T) {
	w := newWorld(t)
	os.WriteFile(w.program+".fail", nil, 0o600)
	w.on("pick", "--thing")
	w.keys(`enter`)
	w.until("could not list --thing: 401 - no")
	w.keys(`"mine"`)
	w.shows("could not list --thing", "▸ mine_")
	w.keys("enter")
	w.shows(" $ qits pick --thing mine\n")
	os.Remove(w.program + ".fail")
	w.keys("enter")
	w.until("The first") // a failure is not remembered

	// An answer that comes for a closed list changes no other editor.
	w.keys("ctrl-l escape")
	w.jump("--other")
	w.keys("enter")
	for w.asked != nil {
		w.view()
	}
	w.shows("┌ --other ─")
}

// A list is asked for without a question. So a spec that names a command which
// changes something gets a field.
func TestACommandThatWritesFillsNoList(t *testing.T) {
	root := commands()
	root.Find("things").Reads = false
	s := newSelection(root)
	s.enter(root.Find("pick"))
	if source := s.of().Source(*s.current().Arg("--thing")); source != nil {
		t.Error(source.Name)
	}
}

func TestNothingATerminalObeysIsDrawn(t *testing.T) {
	bad := "a\x1b]0;title\x07b\x1b[2Jc\u202ed"
	v := view{header: bad, title: bad, typed: bad, hint: bad, line: bad, message: bad, outputTitle: bad, output: []string{bad},
		items: []item{{mark: "*", name: bad, value: bad, extra: bad}}}
	for _, line := range (frame{100, 30, false}).render(v) {
		if line = style.ReplaceAllString(line, ""); strings.ContainsFunc(line, safetext.Control) || strings.Contains(line, "title") || strings.Contains(line, "[2J") {
			t.Errorf("%q", line)
		}
	}
}

func TestListsThatNeedEachOtherAreFields(t *testing.T) {
	w := newWorld(t)
	w.on("loop", "--a")
	w.keys("enter")
	if w.screen == list {
		t.Error("a dead end:", w.screenText())
	}
}

func TestRunning(t *testing.T) {
	w := newWorld(t)
	w.keys("ctrl-r")
	w.shows("pick a command first")
	w.on("builds show", "")
	w.keys(`"/" "lim" ctrl-r`)
	w.shows("<build> is required", "<build>             ▸")
	w.keys(`enter "1" enter down enter "p" enter ctrl-r`)
	w.until(" exit 3 ┐")
	w.shows("tui=0", "to stderr")
	if got := w.calls(); got[0] != "builds show 1 --project p" {
		t.Error(got)
	}

	w.on("opener", "")
	w.keys("ctrl-r")
	w.shows("this opens a browser")

	w.on("instep", "")
	w.keys("ctrl-r")
	w.shows("run outside CI? y/n")
	w.keys(`"x" "n"`)
	w.not("run outside CI?")
	if got := w.history; len(got) != 2 {
		t.Error("it ran:", got)
	}
	w.keys(`ctrl-r "y"`)
	w.shows(" $ qits instep\n")
	if len(w.history) != 3 {
		t.Error("it did not run")
	}
}

func TestAStreamIsStoppedAndTheScreenStays(t *testing.T) {
	w := newWorld(t)
	w.on("tap", "")
	if got := w.names(); got != "past --filter" {
		t.Error("a command with commands below it shows both:", got)
	}
	w.keys("ctrl-r")
	w.shows(" streaming ┐", "⌃C stop")
	w.until("tick")
	began := time.Now()
	w.keys("ctrl-c")
	w.until(" stopped ┐")
	w.shows("tick")
	if w.quit || time.Since(began) > 5*time.Second {
		t.Error("what the command started is stopped too")
	}
	w.on("tap past", "--since")
	w.keys("ctrl-r")
	w.not("streaming")
}

func TestASecretGoesToStdinOnly(t *testing.T) {
	w := newWorld(t)
	w.on("keep", "")
	w.keys(`ctrl-r`)
	w.shows("<stdin> is required")
	w.keys(`enter "hunter2"`)
	w.shows("▸ •••••••_")
	w.not("hunter2")
	w.keys("enter")
	w.shows("(typed, not shown)", " $ qits keep\n")
	w.keys("ctrl-r")
	w.until(" exit 0 ┐")
	w.shows("got 7 characters", "argv=keep")
	w.keys("enter")
	w.shows("▸ _")
	w.keys("escape ctrl-p enter")
	w.shows("<stdin> is required") // the history does not have it
	if strings.Contains(fmt.Sprint(w.history), "hunter2") {
		t.Error("the history has the secret")
	}
}

func TestHistory(t *testing.T) {
	w := newWorld(t)
	w.keys("ctrl-p")
	w.shows("nothing has run yet")
	for _, value := range []string{"one", "two", "one"} {
		w.on("tap past", "--since")
		w.keys(`enter "` + value + `" enter ctrl-r`)
	}
	w.until("exit 3")
	w.on("builds", "")
	w.keys("ctrl-p")
	w.shows("┌ history ─", "▸ qits tap past --since one ", "  qits tap past --since two ")
	if len(w.history) != 2 {
		t.Error("one line for each command:", len(w.history))
	}
	w.keys("escape")
	w.shows(" $ qits builds\n")
	w.keys(`ctrl-p down "e"`)
	w.shows(" $ qits tap past --since two\n", "┌ tap ▸ past ─")
	ran := len(w.calls())
	w.keys("ctrl-p down enter")
	w.until("exit 3")
	if got := w.calls(); len(got) != ran+1 || got[ran] != "tap past --since two" {
		t.Error(got)
	}
	w.shows("┌ tap ▸ past ─")
}

func TestInThePlatformABrowserCommandStandsLast(t *testing.T) {
	w := newWorld(t)
	w.inPlatform = true
	if got := w.names(); !strings.HasSuffix(got, " instep opener") {
		t.Error(got)
	}
}

func TestTheOutput(t *testing.T) {
	r := &run{announce: func() {}}
	r.Write([]byte("a\x1b[31mb\r"))
	r.Write([]byte("\nprogress 1\rprogress 2\r\n\nlast"))
	if got := strings.Join(r.lines, "|"); got != "ab|progress 1|progress 2|" || string(r.line) != "last" {
		t.Errorf("%q %q", got, r.line)
	}
	for i := range 3 * kept {
		fmt.Fprintln(r, i)
	}
	if len(r.lines) > 2*kept || r.lines[len(r.lines)-1] != strconv.Itoa(3*kept-1) {
		t.Error(len(r.lines))
	}
	r.Write([]byte(strings.Repeat("x", 3*longest)))
	if len(r.line) > longest {
		t.Error("a line without an end:", len(r.line))
	}
}

func TestTheFrame(t *testing.T) {
	v := view{header: "h", title: "a ▸ b", typed: "/x", hint: "⏎", line: strings.Repeat("word ", 1000), message: "m…",
		items: []item{{name: "日本", value: strings.Repeat("日本", 99), extra: "e"}}, output: []string{"1", "2"}}
	for _, size := range [][2]int{{80, 24}, {101, 24}, {120, 50}} {
		for _, plain := range []bool{false, true} {
			lines := frame{size[0], size[1], plain}.render(v)
			if len(lines) != size[1] {
				t.Errorf("%v: %d lines", size, len(lines))
			}
			for _, line := range lines {
				if text := style.ReplaceAllString(line, ""); len([]rune(text)) > size[0] || strings.HasSuffix(text, "┐") && len([]rune(text)) != size[0] {
					t.Errorf("%v: %q", size, text)
				}
			}
			whole := strings.Join(lines, "")
			if plain && strings.ContainsAny(whole, "┌─│▸⏎…") {
				t.Error("signs that this terminal has not:", whole)
			}
			if !strings.Contains(whole, "output") {
				t.Error("no room for the output")
			}
		}
	}
	if got := (frame{79, 24, false}).render(v); len(got) != 1 || !strings.Contains(got[0], "at least 80x24") {
		t.Error(got)
	}
	if got := firstVisible(9, 10, 4); got != 6 {
		t.Error(got)
	}
}

func TestReadingKeys(t *testing.T) {
	keys := make(chan key, 99)
	readKeys(strings.NewReader("aé\x1b[A\x1bOB\x1b[3~\x1b[1;5C\r\x7f\x03\x0c\x10\x12\x01\x1bx\x1b"), keys)
	var got []string
	for k := range keys {
		got = append(got, string(k))
	}
	if want := "a é up down right enter backspace ctrl-c ctrl-l ctrl-p ctrl-r escape x escape"; strings.Join(got, " ") != want {
		t.Errorf("%q", got)
	}
}

func TestQuote(t *testing.T) {
	for in, want := range map[string]string{"a-b": "a-b", "": "''", "it's": `'it'\''s'`, "a b": "'a b'", "$x": "'$x'"} {
		if got := quote(in); got != want {
			t.Errorf("%q: %s", in, got)
		}
	}
}

// ordinary words are commands too, and mean something else in this package.
var ordinary = []string{"qits", "tui", "list", "show", "run", "start", "stop", "history", "up", "down"}

// The TUI treats no command in its own way.
func TestNoCommandIsNamed(t *testing.T) {
	shipped, err := index.Shipped()
	if err != nil {
		t.Fatal(err)
	}
	commands, _ := index.Commands(shipped.Services, shipped)
	root, err := catalog.New(command.NewTree(commands, shipped.Services), nil)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	var collect func(*catalog.Command)
	collect = func(c *catalog.Command) {
		names[c.Name] = true
		for _, child := range c.Commands {
			collect(child)
		}
	}
	collect(root)
	files, err := filepath.Glob("*.go")
	if err != nil || len(names) < 100 {
		t.Fatal(err, len(names))
	}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			if _, ok := n.(*ast.ImportSpec); ok {
				return false
			}
			if literal, ok := n.(*ast.BasicLit); ok && literal.Kind == token.STRING {
				if text, _ := strconv.Unquote(literal.Value); names[text] && !slices.Contains(ordinary, text) {
					t.Errorf("%s names the command %q", file, text)
				}
			}
			return true
		})
	}
}
