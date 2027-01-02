package complete

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/catalog"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/choices"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
)

func option(name, completes string) index.Arg {
	return index.Arg{Key: name, Options: []string{"--" + name}, Type: "string", Description: "The " + name + ".", Completes: completes}
}

func with(arg index.Arg, change func(*index.Arg)) index.Arg {
	change(&arg)
	return arg
}

func hand(name string, reads bool, args ...index.Arg) handwritten.Command {
	return handwritten.Command{Command: index.Command{Command: name, Summary: "It is " + name + ".", Args: args}, Reads: reads}
}

// finder knows made-up commands. asked gets each line that lists values.
func finder(t *testing.T, asked *[]string) Finder {
	t.Helper()
	project := option("project", "projects list")
	required := with(project, func(a *index.Arg) { a.Required = true })
	needed := with(project, func(a *index.Arg) { a.Needed = true })
	position := func(name, completes string, n int) index.Arg {
		return with(option(name, completes), func(a *index.Arg) { a.Options, a.Position = nil, n })
	}
	item := with(option("item", "items list"), func(a *index.Arg) { a.Within = "--project" })
	commands := []handwritten.Command{
		hand("projects list", true),
		hand("things list", true, required, option("state", "")),
		hand("items list", true, needed, option("tag", ""), option("state", "")),
		hand("items show", true, item),
		hand("items active", true, with(option("active-item", "items list --state ACTIVE"), func(a *index.Arg) { a.Within = "--project"; a.Where = "RUN STATE=RUNNING" })),
		hand("things add", false, required, option("thing", "things list"),
			with(option("kind", ""), func(a *index.Arg) { a.Enum = []any{"SMALL", "LARGE"} }),
			with(option("tags", ""), func(a *index.Arg) { a.Type, a.Items, a.Offers = "array", "string", []string{"new", "old"} }),
			with(option("file", ""), func(a *index.Arg) { a.Path = true }),
			index.Arg{Key: "fast", Options: []string{"--no-fast", "--fast"}, Type: "boolean", Negate: true},
			option("gone", "nothing"), option("written", "things add")),
		hand("things move", false, position("from", "projects list", 1), position("to", "things list", 2), project),
		hand("things say", false, with(position("text", "", 1), func(a *index.Arg) { a.Words = true })),
		hand("things live", false, required, with(option("thing", "things list --state ACTIVE"), func(a *index.Arg) { a.Where = "RUN STATE=RUNNING" }), option("state", "")),
		hand("lone", false),
	}
	generated := index.Command{Command: "items drop", Method: "DELETE", Path: "/", Summary: "Generated.",
		Args: []index.Arg{{Key: "item", Options: []string{"--item"}, Type: "string", Required: true}}}
	all := []index.Command{generated}
	for _, c := range commands {
		all = append(all, c.Command)
	}
	tree := command.NewTree(all, nil)
	root, err := catalog.New(tree, commands)
	if err != nil {
		t.Fatal(err)
	}
	return Finder{Tree: tree, Root: root, List: func(args []string, column, where string) []choices.Choice {
		line := strings.Join(args, " ")
		recorded := line
		if where != "" {
			recorded += " [" + where + "]"
		}
		*asked = append(*asked, recorded)
		listed := map[string][]string{
			"projects list --output table":                                   {"acme", "my-app", "-rf"},
			"things list --project acme --output table":                      {"one", "two"},
			"things list --state ACTIVE --project acme --output table":       {"one"},
			"items list --project acme --output table":                       {"acme-1", "acme-12"},
			"items list --state ACTIVE --project acme --output table":        {"acme-12"},
		}[line]
		var out []choices.Choice
		for _, value := range listed {
			out = append(out, named(value, "row of "+value))
		}
		return out
	}}
}

func TestFind(t *testing.T) {
	const projects = "projects list --output table"
	for _, c := range []struct{ before, cursor, after, want, asked string }{
		{"", "", "", "items lone projects things", ""},
		{"", "th", "", "things", ""},
		{"", "-", "", "--help --version", ""},
		{"things", "", "", "add list live move say", ""},
		{"things", "--p", "", "--project", ""}, // a group has the options of its commands
		{"things --project", "a", "", "acme", projects},
		{"nope", "", "", "", ""},
		// An option that is given is not offered, wherever it stands.
		{"things add", "--", "", "--project --thing --kind --tags --file --no-fast --fast --gone --written --output --help", ""},
		{"things add --project acme --fast -o json", "--", "--kind SMALL --tags new", "--thing --tags --file --gone --written --help", ""},
		// What is required comes first.
		{"things add", "", "", "--project", ""},
		{"things add --project acme --thing x --kind SMALL --file x --fast --gone x --written y --output json", "", "", "--tags", ""},
		{"things add --project", "", "", "acme my-app", projects},
		{"things add --thing", "", "--project acme", "one two", "things list --project acme --output table"},
		{"things add --project acme", "--thing=t", "", "--thing= two", "things list --project acme --output table"},
		{"things add --thing", "", "", "", ""}, // no project yet
		{"things add --gone", "", "", "", ""},
		{"things add --written", "", "", "", ""}, // a source must only read
		{"things add --kind", "sm", "", "SMALL", ""},
		{"things add --tags", "new,o", "", "new, old", ""},
		{"things add", "--fast=", "", "--fast= true false", ""},
		{"things add --file", "", "", "files", ""},
		{"things add", "-o", "", "-o", ""},
		{"things add -o", "", "", "table json", ""},
		{"things move", "", "", "acme my-app", projects},
		{"things move acme --project acme", "", "", "one two", "things list --project acme --output table"},
		{"things move a b", "", "", "--project --output", ""},
		{"things say a", "", "", "", ""},
		{"things say --", "--", "", "", ""},
		{"lone", "", "", "--output", ""},
		// An item begins with its project.
		{"items show --item", "", "", "open acme- my-app-", projects},
		{"items show --item", "my-", "", "open my-app-", projects},
		{"items show --item", "acme-1", "", "acme-1 acme-12", projects + ";items list --project acme --output table"},
		{"items drop --item", "acme-12", "", "acme-12", projects + ";items list --project acme --output table"},
		// Fixed flags and Where row filters pass through without duplicating shared flags.
		{"things live --project acme --state REMOVED --thing", "", "", "one", "things list --state ACTIVE --project acme --output table [RUN STATE=RUNNING]"},
		{"items active --active-item", "acme-1", "", "acme-12", projects + ";items list --state ACTIVE --project acme --output table [RUN STATE=RUNNING]"},
	} {
		var asked []string
		found := finder(t, &asked).Find(Line{strings.Fields(c.before), c.cursor, strings.Fields(c.after)})
		var got []string
		if found.Files {
			got = append(got, "files")
		}
		if found.Open {
			got = append(got, "open")
		}
		if found.Head != "" {
			got = append(got, found.Head)
		}
		for _, choice := range found.Choices {
			got = append(got, choice.Value)
		}
		if strings.Join(got, " ") != c.want || strings.Join(asked, ";") != c.asked {
			t.Errorf("%s [%s] %s: %q, asked %q", c.before, c.cursor, c.after, got, asked)
		}
	}
}

func TestSplit(t *testing.T) {
	const breaks = " \t\n\"'><=;|&(:"
	for line, want := range map[string]string{
		"":                  "[]0",
		"qits ":             "qits []0",
		"qits a":            "qits [a]0",
		`qits a\ b`:         "qits [a b]0",
		`qits a\`:           "qits [a]0",
		`qits "a b" 'c'\'d`: "qits,a b [c'd]0",
		`qits "a \$ \x`:     `qits [a $ \x]0"`,
		`qits --x="a:b`:     `qits [--x=a:b]4"`,
		`qits --x='a\`:      `qits [--x=a\]4'`,
		`qits --x=a:b`:      "qits [--x=a:b]6",
		`qits a\:b`:         "qits [a:b]0",
		"qits $HOME `x":     "qits,$HOME [`x]0",
		"a; b | qits c":     "qits [c]0",
		"qits 2>/x >>y a":   "qits [a]0",
		"qits >a":           "qits [a]0file",
		"qits $'a":          "qits [$a]1'odd",
	} {
		words := split(line, breaks)
		last := words[len(words)-1]
		got := strings.TrimSpace(strings.Join(texts(words[:len(words)-1]), ",") + fmt.Sprintf(" [%s]%d", last.text, last.replaced))
		if last.open != 0 {
			got += string(last.open)
		}
		if last.file {
			got += "file"
		}
		if last.odd {
			got += "odd"
		}
		if got != want {
			t.Errorf("%q: %s", line, got)
		}
	}
}

// What is quoted, bash reads as it was.
func TestQuoted(t *testing.T) {
	for _, name := range []string{"plain-1.2_x/y,+@%:=", "a b", "$(touch ran)", "`x`", `\`, "it's", `"q"`, "~", "#a", "!!", "*?[a]{b,c}", "a;b&c|d<e>f(g)", "ü日", ""} {
		for _, open := range []rune{0, '"', '\''} {
			text, ok := quoted(name, open)
			if !ok {
				if open == 0 || !strings.ContainsAny(name, "!\"'") {
					t.Errorf("%q in %q is left out", name, open)
				}
				continue
			}
			if open != 0 {
				text = string(open) + text + string(open)
			}
			out, err := exec.Command("bash", "-c", "cd /; printf '%s' "+text).Output()
			if err != nil || string(out) != name {
				t.Errorf("%q as %s: %q %v", name, text, out, err)
			}
		}
	}
	for _, name := range []string{"a\nb", "a\x1b[31m", "a\tb", "a\u202eb", "a\u00a0b"} {
		if text, ok := quoted(name, 0); ok {
			t.Errorf("%q: %q", name, text)
		}
	}
}

func TestShell(t *testing.T) {
	var asked []string
	ask := func(args ...string) string {
		var out bytes.Buffer
		Shell(&out, args, finder(t, &asked).Find)
		return out.String()
	}
	const breaks = "\"'><=;|&(:"
	for want, args := range map[string][]string{
		"words\nthings\n":        {"bash", "9", "80", breaks, "", "qits th", ""},
		"words\nadd\n":           {"bash", "9", "80", breaks, "qits things ", "qt a", ""},
		"words\ntwo\n":           {"bash", "9", "80", breaks, "", "X=1 qits things add --thing=t", " --project acme; ls"},
		"words\n--thing=two\n":   {"bash", "9", "80", "", "", "qits things add --project acme --thing=t", ""},
		"files\n":                {"bash", "9", "80", breaks, "", "qits lone > ", ""},
		"open\nacme-\nmy-app-\n": {"bash", "9", "80", breaks, "", "qits items show --item ", ""},
		"":                       {"bash", "9", "80", breaks, "", "qits $'a", ""},
		"words\none  -- row of one\ntwo  -- row of two\n": {"bash", "63", "80", breaks, "", "qits things add --project acme --thing ", ""},
		"words=\ntwo:row of two\n":                        {"zsh", "80", "--thing=t", "5", "qits", "things", "add", "--project=acme", "--thing=t"},
		"words\nSMALL\nLARGE\n":                           {"zsh", "80", "", "5", "qits", "things", "add", "--kind", ""},
	} {
		if got := ask(args...); got != want {
			t.Errorf("%q: %q", args, got)
		}
	}
	for _, args := range [][]string{nil, {"bash"}, {"zsh", "80", "", "x", "qits"}, {"zsh", "80", "", "9", "qits"}, {"fish", "", "", "", "", "", ""}} {
		if got := ask(args...); got != "" {
			t.Errorf("%q: %q", args, got)
		}
	}
	var out bytes.Buffer
	Shell(&out, []string{"zsh", "80", "", "2", "qits", ""}, func(Line) Answer {
		return Answer{Choices: []choices.Choice{{Value: `a:b\c`, About: "x\x1b[2Jy"}, {Value: "a\nb"}}}
	})
	if out.String() != "words\na\\:b\\\\c:xy\n" {
		t.Errorf("%q", out.String())
	}
}

// aged stops the clock when the file is so old, whatever the test takes.
func aged(t *testing.T, file string, age time.Duration) {
	t.Helper()
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	now = func() time.Time { return info.ModTime().Add(age) }
}

// quick refuses to wait for the disk, and gives the clock back after the test.
func quick(t *testing.T) {
	sync := private.Sync
	private.Sync = func(*os.File) error { t.Error("it waits for the disk"); return nil }
	t.Cleanup(func() { private.Sync, now = sync, time.Now })
}

func TestLists(t *testing.T) {
	quick(t)
	dir := filepath.Join(t.TempDir(), "lists")
	of := func(token, url string) *Lists {
		return &Lists{Dir: dir, Platform: &platform.Platform{Env: platform.Env{"QITS_TOKEN": token, "QITS_DOMAIN": "example.org", "QITS_PROJECTS_URL": url}}}
	}
	line := []string{"projects", "list"}
	fill := func(l *Lists, where, table string, err error) {
		l.Fill(context.Background(), line, "", where, func(_ context.Context, out *bytes.Buffer) error { out.WriteString(table); return err })
	}
	fileOf := func(l *Lists, where string) string { return l.file(l.Platform.Caller(), line, "", where) }
	fill(of("a", "u"), "", "NAME  RUN STATE\nx     RUNNING\ny     STOPPED\n", nil)
	file := fileOf(of("a", "u"), "")
	aged(t, file, fresh-1)
	if got := of("a", "u").Get(line, "", ""); len(got) != 2 || got[0].Value != "x" || got[1].Value != "y" {
		t.Error(got)
	}
	// A Where filter has its own cache key and never collides with the unfiltered list.
	if got := of("a", "u").Get(line, "", "RUN STATE=RUNNING"); got != nil {
		t.Errorf("filtered list collided with unfiltered cache: %+v", got)
	}
	fill(of("a", "u"), "RUN STATE=RUNNING", "NAME  RUN STATE\nx     RUNNING\ny     STOPPED\n", nil)
	filteredFile := fileOf(of("a", "u"), "RUN STATE=RUNNING")
	if filteredFile == file {
		t.Error("filtered and unfiltered lists share cache path")
	}
	aged(t, filteredFile, fresh-1)
	if got := of("a", "u").Get(line, "", "RUN STATE=RUNNING"); len(got) != 1 || got[0].Value != "x" {
		t.Errorf("filtered list = %+v", got)
	}
	aged(t, file, fresh-1)
	if got := of("a", "u").Get(line, "", ""); len(got) != 2 {
		t.Errorf("unfiltered list changed after filtered fill: %+v", got)
	}
	// Another caller or another address has another list.
	for _, l := range []*Lists{of("b", "u"), of("a", "v")} {
		if got := l.Get(line, "", ""); got != nil {
			t.Error(got)
		}
		if _, usable := read(fileOf(l, "")); usable {
			t.Error("a list of somebody else")
		}
	}
	aged(t, file, fresh)
	if _, usable := read(file); usable {
		t.Error("an old list")
	}
	aged(t, file, 0)
	old := now().Add(-2*fresh - 1)
	if err := os.Chtimes(file, old, old); err != nil {
		t.Fatal(err)
	}
	fill(of("b", "u"), "", "", errors.New("no"))
	if _, err := os.Stat(file); err == nil {
		t.Error("the old list is still there")
	}
	failed := fileOf(of("b", "u"), "")
	aged(t, failed, pause-1)
	if found, usable := read(failed); !usable || !found.Failed {
		t.Error("a failure is not kept")
	}
	aged(t, failed, pause)
	if _, usable := read(failed); usable {
		t.Error("a failure is kept too long")
	}
	names, _ := filepath.Glob(dir + "/*")
	for _, name := range names {
		if info, _ := os.Stat(name); info.Mode().Perm() != 0o600 {
			t.Error(name, info.Mode())
		}
	}
	signedOut := &Lists{Dir: filepath.Join(dir, "none"), Platform: &platform.Platform{Env: platform.Env{"XDG_CONFIG_HOME": t.TempDir()}}}
	signedOut.Get(line, "", "")
	if _, err := os.Stat(signedOut.Dir); err == nil {
		t.Error("something was written without a session")
	}
}

// A list's own process asks for no list, whatever the program is: here a script
// that counts its starts.
func TestAListStartsOneProcess(t *testing.T) {
	quick(t)
	dir := t.TempDir()
	program := filepath.Join(dir, "program")
	if err := os.WriteFile(program, []byte("#!/bin/sh\necho \"$QITS_COMPLETE_LIST $*\" >> "+dir+"/starts\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	line := []string{"projects", "list"}
	of := func(env platform.Env) *Lists {
		env["QITS_TOKEN"], env["QITS_DOMAIN"] = "a", "example.org"
		// It waits for the process to end, however busy the machine is.
		return &Lists{Dir: dir + "/lists", Program: program, Platform: &platform.Platform{Env: env}, until: time.Now().Add(time.Hour)}
	}
	get := func(env platform.Env, where string) { of(env).Get(line, "ID", where) }
	get(platform.Env{inner: "1"}, "")
	if _, err := os.Stat(dir + "/starts"); err == nil {
		t.Fatal("the inner process started another")
	}
	get(platform.Env{}, "")
	l := of(platform.Env{})
	file := l.file(l.Platform.Caller(), line, "ID", "")
	aged(t, file+".late", pause-1)
	get(platform.Env{}, "") // no answer is remembered too
	if starts, _ := os.ReadFile(dir + "/starts"); string(starts) != "1 complete! list ID projects list\n" {
		t.Errorf("%q", starts)
	}
	// When where is set, the subprocess receives list-where with the filter expression.
	get(platform.Env{}, "RUN STATE=RUNNING")
	if starts, _ := os.ReadFile(dir + "/starts"); string(starts) != "1 complete! list ID projects list\n1 complete! list-where ID RUN STATE=RUNNING projects list\n" {
		t.Errorf("%q", starts)
	}
	// TAB writes nothing where the list goes: it may have come just now.
	if _, err := os.Stat(file); err == nil {
		t.Error("TAB wrote the file of the list")
	}
	l.Fill(context.Background(), line, "ID", "", func(_ context.Context, out *bytes.Buffer) error { out.WriteString("ID\nx\n"); return nil })
	aged(t, file, 0)
	if got := l.Get(line, "ID", ""); len(got) != 1 {
		t.Error("a late list is not used", got)
	}
}

// The first TAB waits for the list, more than a second and less than two.
func TestTheFirstTABShowsTheList(t *testing.T) {
	quick(t)
	dir := t.TempDir()
	l := &Lists{Dir: dir, Platform: &platform.Platform{Env: platform.Env{"QITS_TOKEN": "a", "QITS_DOMAIN": "example.org"}}}
	line := []string{"projects", "list"}
	file := l.file(l.Platform.Caller(), line, "ID", "")
	l.Program = filepath.Join(t.TempDir(), "program")
	if err := os.WriteFile(l.Program, []byte("#!/bin/sh\numask 077\necho '{\"choices\":[{\"value\":\"x\"}]}' > "+file+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	now = func() time.Time { // as old as the list, whatever the test takes
		if info, err := os.Stat(file); err == nil {
			return info.ModTime()
		}
		return time.Now()
	}
	l.until = time.Now().Add(time.Hour) // however busy the machine is
	if got := l.Get(line, "ID", ""); len(got) != 1 || got[0].Value != "x" {
		t.Error(got)
	}
	// How long it waits otherwise is only read, not measured.
	l.until, l.Program = time.Time{}, "/bin/true"
	before := time.Now()
	l.Get([]string{"another"}, "ID", "")
	if l.until.Before(before.Add(time.Second)) || l.until.After(time.Now().Add(2*time.Second)) {
		t.Error("it waits", l.until.Sub(before))
	}
}

func TestTheCallingShell(t *testing.T) {
	if got := caller(os.Getpid()); got != "" {
		t.Errorf("caller(self) = %q, want %q", got, "")
	}
	bash := exec.Command("bash", "-c", "echo; read x")
	in, err := bash.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := bash.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := bash.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		in.Close()
		_ = bash.Wait()
	}()
	var ready [1]byte
	if _, err := io.ReadFull(out, ready[:]); err != nil {
		t.Fatal(err)
	}
	if got := caller(bash.Process.Pid); got != "bash" {
		t.Errorf("caller(%d) = %q, want %q", bash.Process.Pid, got, "bash")
	}
}

// zsh is on few machines, and not where a release is built. So the script that
// real ones ran is written down.
func TestTheZshScriptIsTested(t *testing.T) {
	passed, err := os.ReadFile("testdata/zsh-passed")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x\n", sha256.Sum256([]byte(zshScript))) != string(passed) {
		t.Error("zsh.sh changed: run scripts/test-completions.sh")
	}
}

func TestTheScriptsEvaluateNothing(t *testing.T) {
	for name, script := range map[string]string{"bash": bashScript, "zsh": zshScript} {
		for _, line := range strings.Split(script, "\n") {
			code, _, _ := strings.Cut(line, "#")
			if slices.Contains(strings.Fields(code), "eval") {
				t.Errorf("%s: %s", name, line)
			}
		}
	}
	if strings.Count(zshScript, "'") != 2 {
		t.Error("the zsh script stands between two quotes")
	}
}
