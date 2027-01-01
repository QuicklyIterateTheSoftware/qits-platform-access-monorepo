package tapes

import (
	"image/gif"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// A tape that presses Ctrl+C on `exec cat` runs its commands in a subshell:
// play.go traps INT, so a Ctrl+C between the printed text and the `exec` is
// swallowed and cat waits for ever. A subshell takes the default again
// (qits-5241).
func play(t *testing.T, text string) (*Recording, error) {
	t.Helper()
	tape, err := parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return tape.Play("/nowhere")
}

func TestPlay(t *testing.T) {
	got, err := play(t, `
# A question, the home, colours, and Ctrl+C.
state a toggle slug is not declared
$ printf 'na%s? ' me; read name; echo "$name in $HOME"; exit 3
see name?
type jo
press Enter
$ printf '\033[7mrow\033[0m\n\033[2mhint\033[0m\n'
$ (seq 9 >&2; echo end; exec cat)
see 9 end
press Ctrl+C
`)
	if err != nil {
		t.Fatal(err)
	}
	want := `==== $ printf 'na%s? ' me; read name; echo "$name in $HOME"; exit 3
  # a toggle slug is not declared
  $ printf 'na%s? ' me; read name; echo "$name in $HOME"; exit 3
  name?

==== type jo, press Enter (exit 3)
  # a toggle slug is not declared
  $ printf 'na%s? ' me; read name; echo "$name in $HOME"; exit 3
  name? jo
  jo in /home/jordan

==== $ printf '\033[7mrow\033[0m\n\033[2mhint\033[0m\n' (exit 0)
  $ printf '\033[7mrow\033[0m\n\033[2mhint\033[0m\n'
> row
. hint

==== $ (seq 9 >&2; echo end; exec cat)
  $ (seq 9 >&2; echo end; exec cat)
  1
  2
  3
  4
  5
  6
  7
  8
  9
  end

==== press Ctrl+C (exit 130)
  $ (seq 9 >&2; echo end; exec cat)
  1
  2
  3
  4
  5
  6
  7
  8
  9
  end
  ^C

`
	if got.Text != want {
		t.Error(got.Text)
	}

	file := filepath.Join(t.TempDir(), "new", "a.gif")
	if err := got.WriteGIF(file); err != nil {
		t.Fatal(err)
	}
	raw, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	picture, err := gif.DecodeAll(raw)
	if err != nil || len(picture.Image) != len(got.Frames) || picture.Delay[len(picture.Delay)-1] != 300 {
		t.Error(err, len(picture.Image), len(got.Frames), picture.Delay)
	}
}

func TestAKeyThatEndsIt(t *testing.T) {
	got, err := play(t, "$ stty -echo; echo $((1+1)); read x\nsee 2\npress Enter\n$ true")
	if err != nil || !strings.Contains(got.Text, "==== press Enter (exit 0)\n  $ stty -echo; echo $((1+1)); read x\n  2\n") {
		t.Error(err, got)
	}
}

func TestSecretStep(t *testing.T) {
	// Succeeds when echo is off and the secret is never printed back.
	got, err := play(t, "$ stty -echo; printf 'Enter (input %s): ' hidden; read x; printf '\\nStored.\\n'\nsee input hidden\nsecret my-secret-value\npress Enter")
	if err != nil {
		t.Fatalf("hidden secret should succeed: %v", err)
	}
	if err := CheckHiddenOutput(got.Text); err != nil {
		t.Fatalf("CheckHiddenOutput failed on clean recording: %v", err)
	}
	// Fails when echo is still on before typing the secret.
	if _, err := play(t, "$ printf 'Enter (input %s): ' hidden; read x\nsee input hidden\nsecret my-secret-value\npress Enter"); err == nil || !strings.Contains(err.Error(), "terminal echo is still on") {
		t.Errorf("expected echo-on failure, got %v", err)
	}
	// Fails when the command prints the secret back.
	if _, err := play(t, "$ stty -echo; printf 'Enter (input %s): ' hidden; read x; printf '\\n%s\\n' \"$x\"\nsee input hidden\nsecret my-secret-value\npress Enter"); err == nil || !strings.Contains(err.Error(), "appeared on screen") {
		t.Errorf("expected leaked secret failure, got %v", err)
	}
	// Fails when even a partial prefix of the secret appears on screen.
	if _, err := play(t, "$ stty -echo; printf 'Enter (input %s): ' hidden; read x; printf '\\ngot %s-%s\\n' my sec\nsee input hidden\nsecret my-secret-value\npress Enter"); err == nil || !strings.Contains(err.Error(), "prefix") {
		t.Errorf("expected leaked prefix failure, got %v", err)
	}
	// Fails when a tape uses plain `type` right after `see input hidden`.
	if _, err := parse("$ foo\nsee input hidden\ntype my-secret\npress Enter"); err == nil || !strings.Contains(err.Error(), "use `secret`") {
		t.Errorf("expected parse error for type after hidden prompt, got %v", err)
	}
	// CheckHiddenOutput rejects any echoed text after "(input hidden):".
	leaked := "==== secret my-hidden-secret, press Enter (exit 0)\n  Enter secret value for API_TOKEN (input hidden): my-hidden-s\n"
	if err := CheckHiddenOutput(leaked); err == nil {
		t.Error("expected CheckHiddenOutput to reject echoed hidden prompt")
	}
}

// The end of a line can come in a later read than the text a `see` matched.
// The ^C waits for it instead of landing inside the line (qits-4779). The
// text is built by printf so that the command line does not hold it.
func TestTheEndOfALineComesLater(t *testing.T) {
	got, err := play(t, `$ (printf 'id-%s' 12; (sleep 0.5; printf ' rest\n'; exec cat) & exec cat)
see id-12
press Ctrl+C`)
	if err != nil {
		t.Fatal(err)
	}
	want := "==== press Ctrl+C (exit 130)\n  $ (printf 'id-%s' 12; (sleep 0.5; printf ' rest\\n'; exec cat) & exec cat)\n  id-12 rest\n  ^C\n"
	if !strings.Contains(got.Text, want) {
		t.Errorf("want the section:\n%s\ngot:\n%s", want, got.Text)
	}
}

func TestFaults(t *testing.T) {
	// Only what waits in vain has a short limit: a busy machine takes long to
	// end a program.
	before := limit
	defer func() { limit = before }()
	for tape, want := range map[string]string{
		"$ echo here; cat\nsee there": "it did not come in time\n\nThe screen:\n  $ echo here; cat\n  here",
		"$ cat":                       "it did not come in time",
		"$ (printf 'id-%s' 12; exec cat)\nsee id-12\npress Ctrl+C": "Ctrl+C would come in the middle of a line",
	} {
		limit = 3 * time.Second
		if _, err := play(t, tape); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", tape, err)
		}
	}
	limit = before
	for tape, want := range map[string]string{
		"$ echo here\nsee there":                                  "the program ended before",
		"$ echo $((1+1)); cat\nsee 2\ntype x\nsee 2":              "the text was there before the keys",
		"state nonsense":                                          `no golden master has the state "nonsense"`,
		`$ printf '\033[5n'`:                                      `does not know the sequence "\x1b[5n"`,
		`$ printf '\033[31m'`:                                     `does not know the style "31"`,
		"$ printf '\\033]0;title\\007'":                           `does not know the sequence "\x1b]"`,
		"$ (echo $((1+1)); exec cat)\nsee 2\npress Ctrl+C\nsee 3": "the program ended before",
	} {
		if _, err := play(t, tape); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", tape, err)
		}
	}
}

func TestParse(t *testing.T) {
	for text, want := range map[string]string{
		"":                "it has no step",
		"see x":           `line 1: "see x" comes before a command`,
		"$ a\npress Home": `line 2: "press Home" names no key`,
		"# a\n\n$":        `line 3: "$" says nothing`,
		"qits work list":  `line 1: "qits work list" is no step`,
	} {
		if _, err := parse(text); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%q: %v", text, err)
		}
	}
	tape, err := parse("$ echo '{\"a\": 1}' | TERM=dumb qits work add --x \"a b\" '' && qits b; ls\nopen c d")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := tape.Lines(), [][]string{{"work", "add", "--x", "a b", ""}, {"b"}, {"tui"}, {"c", "d"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("%q", got)
	}
	if _, err := Read(t.TempDir()); err == nil {
		t.Error("a folder without tapes is a mistake")
	}
}

func TestTerminal(t *testing.T) {
	full := strings.Repeat("x", columns)
	for output, want := range map[string]string{
		"a\tb\r\nc\bd":                  "  a       b\n  d",
		full + "\r\nb":                  "  " + full + "\n  b", // a full line does not break
		full + "yz":                     "  " + full + "\n  yz",
		strings.Repeat("x", 109) + "日本": "  " + strings.Repeat("x", 109) + "\n  日本",
		"main\x1b[?1049h\x1b[?25l\x1b[2;3Hother\x1b[?1049l": "  main",
		"abc\x1b[1;2H\x1b[K":                         "  a",
		"\x1b]8;;https://a\x1b\\link\x1b]8;;\x1b\\.": "  link.",
		"abc\x1b[2J":                                 "",
		strings.Repeat("a\r\n", rows) + "b":          strings.TrimSuffix(strings.Repeat("  a\n", rows-1), "\n") + "\n  b",
	} {
		// Byte by byte: a sequence and a character may come in parts.
		whole, parts := newTerminal(), newTerminal()
		_, err := whole.Write([]byte(output))
		for i := range len(output) {
			_, _ = parts.Write([]byte{output[i]})
		}
		if err != nil || whole.String() != want || parts.String() != want {
			t.Errorf("%q: %v\n%s\n%s", output, err, whole, parts)
		}
	}
	busy := newTerminal()
	if _, _ = busy.Write([]byte("\x1b[?2026ha")); !busy.painting {
		t.Error("the screen is not complete yet")
	}
}

func TestTheHomeInParts(t *testing.T) {
	p := &player{home: "/tmp/tape-1"}
	got := ""
	for _, part := range []string{"in /tmp/ta", "pe-1/x and /t", "mp and /tmp/", "tape-1"} {
		got += string(p.nameless([]byte(part)))
	}
	if got += string(p.held); got != "in /home/jordan/x and /tmp and /home/jordan" {
		t.Error(got)
	}
}

func TestThePlatform(t *testing.T) {
	f := &fake{states: []string{"a toggle slug is not declared"}}
	ask := func(method, url, bearer string) int {
		request, answer := httptest.NewRequest(method, url, nil), httptest.NewRecorder()
		request.Header.Set("Authorization", "Bearer "+bearer)
		f.ServeHTTP(answer, request)
		return answer.Code
	}
	const toggle = "https://toggles.qits.example.test/toggles/api/toggles/toggles-smoke"
	if got := ask("GET", toggle, token); got != 404 || f.faults() != nil {
		t.Error("the state's refusal:", got, f.faults())
	}
	if err := f.be("a toggle no deployed pact has used for three days, asked by a service + a toggle slug is not declared"); err != nil || ask("GET", toggle, token) != 404 {
		t.Error("the second state:", err)
	}
	if err := f.be("a toggle no deployed pact has used for three days, asked by a service + nonsense"); err == nil {
		t.Error("nonsense is no state")
	}
	f.states = []string{"a toggle no deployed pact has used for three days, asked by a service"}
	if got := ask("GET", toggle, token); got != 200 || f.faults() != nil {
		t.Error("any success:", got, f.faults())
	}
	ask("GET", toggle, "another")
	ask("GET", "https://toggles.qits.example.test/toggles/api/nonsense", token)
	ask("GET", "https://unknown.qits.example.test/unknown/api", token)
	err := f.faults()
	for _, want := range []string{"without the caller's token", "no golden master of toggles answers GET /toggles/api/nonsense", "no golden masters of unknown"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Error(want, "is not in", err)
		}
	}
}

// The more exact address wins, a plain text is no JSON, and an agent's files
// are those of its daemon.
func TestWhichRecordingAnswers(t *testing.T) {
	f := &fake{states: []string{"a reported ticket", "a workspace daemon with an agent whose worktree holds files"}}
	for path, want := range map[string]string{
		"projects /projects/api/work/archetypes":                                                      `"archetypes"`,
		"registry /artifacts/go/go/qits.wohlben.eu%2Fexample/@v/list":                                 "v0.21000101.10101\n",
		"workspaces /workspaces/agent/00000000-0000-4000-8000-0000000000a1/files":                     "Login.java",
		"registry /artifacts/docs/docs/@contracts/qits-projects/-/2100.1.0/golden-masters/index.json": "states",
	} {
		app, path, _ := strings.Cut(path, " ")
		request, answer := httptest.NewRequest("GET", "https://"+app+".qits.example.test"+path, nil), httptest.NewRecorder()
		request.Header.Set("Authorization", "Bearer "+token)
		if f.ServeHTTP(answer, request); answer.Code != 200 || !strings.Contains(answer.Body.String(), want) {
			t.Error(path, answer.Code, answer.Body, f.faults())
		}
	}
}

func TestAnAnswerOfTheTape(t *testing.T) {
	folder := t.TempDir()
	if err := os.MkdirAll(filepath.Join(folder, "answers"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "answers", "a.jar"), []byte("PK"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := &fake{own: map[string][]byte{}}
	for text, want := range map[string]string{
		`GET /dns/api/records [{"name": "a b"}]`: "",
		"GET /artifacts/maven/a.jar a.jar":       "",
		"GET /dns/api/records none.json":         "no such file",
		"GET /dns/api/records":                   "say the method",
		"GET /projects/api/projects {}":          "a golden master answers this",
	} {
		if err := f.answer(folder, text); (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
			t.Error(text, err)
		}
	}
	if len(f.own) != 2 || string(f.own["GET /dns/api/records"]) != `[{"name": "a b"}]` || string(f.own["GET /artifacts/maven/a.jar"]) != "PK" {
		t.Errorf("%q", f.own)
	}
}

func TestCompare(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a.txt")
	if err := Compare(file, "a"); err == nil || err.Error() != "a.txt has no text yet" {
		t.Error(err)
	}
	if err := os.WriteFile(file, []byte("a\nb"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Compare(file, "a\nb"); err != nil {
		t.Error(err)
	}
	if err := Compare(file, "a\nc\nd"); err == nil || !strings.HasSuffix(err.Error(), " was: b\n now: c") {
		t.Error(err)
	}
}
