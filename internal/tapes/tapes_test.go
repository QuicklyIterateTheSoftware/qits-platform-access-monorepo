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
state no such lease
$ printf 'na%s? ' me; read name; echo "$name in $HOME"; exit 3
see name?
type jo
press Enter
$ printf '\033[7mrow\033[0m\n\033[2mhint\033[0m\n'
$ seq 9 >&2; echo end; exec cat
see 9 end
press Ctrl+C
`)
	if err != nil {
		t.Fatal(err)
	}
	want := `==== $ printf 'na%s? ' me; read name; echo "$name in $HOME"; exit 3
  # no such lease
  $ printf 'na%s? ' me; read name; echo "$name in $HOME"; exit 3
  name?

==== type jo, press Enter (exit 3)
  # no such lease
  $ printf 'na%s? ' me; read name; echo "$name in $HOME"; exit 3
  name? jo
  jo in /home/jordan

==== $ printf '\033[7mrow\033[0m\n\033[2mhint\033[0m\n' (exit 0)
  $ printf '\033[7mrow\033[0m\n\033[2mhint\033[0m\n'
> row
. hint

==== $ seq 9 >&2; echo end; exec cat
  $ seq 9 >&2; echo end; exec cat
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
  $ seq 9 >&2; echo end; exec cat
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

func TestFaults(t *testing.T) {
	before := limit
	limit = 300 * time.Millisecond
	defer func() { limit = before }()
	for tape, want := range map[string]string{
		"$ echo here; cat\nsee there": "it did not come in time\n\nThe screen:\n  $ echo here; cat\n  here",
		"$ cat":                       "it did not come in time",
		"$ echo here\nsee there":      "the program ended before",
		"$ echo $((1+1)); cat\nsee 2\ntype x\nsee 2": "the text was there before the keys",
		"state nonsense":                `no golden master has the state "nonsense"`,
		`$ printf '\033[5n'`:            `does not know the sequence "\x1b[5n"`,
		`$ printf '\033[31m'`:           `does not know the style "31"`,
		"$ printf '\\033]0;title\\007'": `does not know the sequence "\x1b]"`,
		"$ echo $((1+1)); exec cat\nsee 2\npress Ctrl+C\nsee 3": "the program ended before",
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
		"abc\x1b[1;2H\x1b[K":                "  a",
		"abc\x1b[2J":                        "",
		strings.Repeat("a\r\n", rows) + "b": strings.TrimSuffix(strings.Repeat("  a\n", rows-1), "\n") + "\n  b",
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
	f := &fake{state: "no such lease"}
	ask := func(method, url, bearer string) int {
		request, answer := httptest.NewRequest(method, url, nil), httptest.NewRecorder()
		request.Header.Set("Authorization", "Bearer "+bearer)
		f.ServeHTTP(answer, request)
		return answer.Code
	}
	const lease = "https://system.qits.example.test/system/api/leases/00000000-0000-4000-8000-000000000002"
	if got := ask("GET", lease, token); got != 404 || f.faults() != nil {
		t.Error("the state's refusal:", got, f.faults())
	}
	f.state = "an unused work volume"
	if got := ask("GET", lease, token); got != 200 || f.faults() != nil {
		t.Error("any success:", got, f.faults())
	}
	ask("GET", lease, "another")
	ask("GET", "https://system.qits.example.test/system/api/nonsense", token)
	ask("GET", "https://docs.qits.example.test/docs/api/sites", token)
	err := f.faults()
	for _, want := range []string{"without the caller's token", "no golden master of system answers GET /system/api/nonsense", "no golden masters of docs"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Error(want, "is not in", err)
		}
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
