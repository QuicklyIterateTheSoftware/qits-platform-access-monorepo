// Package tapes records the qits program in a terminal, for the tests: it
// plays the files in tapes/ against a fake platform that answers from the
// services' golden masters. AGENTS.md says how a tape is written.
package tapes

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Tape is one file: what a person does, a step a line.
type Tape struct {
	Name   string
	folder string
	steps  []step
}

type step struct{ verb, text string }

// starts are the steps before which the command before ends.
var starts = []string{"$", "open", "state", "answer"}

// keys are what `press` knows, besides Ctrl+ and a letter.
var keys = map[string]string{"Enter": "\r", "Escape": "\x1b", "Up": "\x1b[A", "Down": "\x1b[B", "Backspace": "\x7f", "PageUp": "\x1b[5~", "PageDown": "\x1b[6~"}

func keyOf(name string) string {
	if letter, ok := strings.CutPrefix(name, "Ctrl+"); ok && len(letter) == 1 && letter[0] >= 'A' && letter[0] <= '_' {
		return string(rune(letter[0] - 'A' + 1))
	}
	return keys[name]
}

// Read reads the tapes of a folder.
func Read(folder string) ([]*Tape, error) {
	files, err := filepath.Glob(filepath.Join(folder, "*.tape"))
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("%s has no tape", folder)
	}
	var tapes []*Tape
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		tape, err := parse(string(raw))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		tape.folder = folder
		tape.Name = strings.TrimSuffix(filepath.Base(file), ".tape")
		tapes = append(tapes, tape)
	}
	return tapes, nil
}

func parse(text string) (*Tape, error) {
	tape := &Tape{}
	running := false // a command may run: only then there is somebody to type to
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		verb, rest, _ := strings.Cut(line, " ")
		s := step{verb, strings.TrimSpace(rest)}
		wrong := ""
		switch s.verb {
		case "$", "open", "state", "answer":
			running = s.verb == "$" || s.verb == "open"
		case "see", "type", "secret", "press", "send", "close":
			if !running {
				wrong = "comes before a command"
			}
		default:
			wrong = "is no step: a line begins with $, open, state, answer, see, type, secret, press, send or close"
		}
		if s.verb == "type" && len(tape.steps) > 0 {
			prev := tape.steps[len(tape.steps)-1]
			if prev.verb == "see" && strings.Contains(strings.ToLower(prev.text), "input hidden") {
				wrong = "uses `type` after a hidden prompt: use `secret` so the tape checks that nothing is echoed"
			}
		}
		if s.verb == "press" && keyOf(s.text) == "" {
			wrong = "names no key"
		}
		if s.text == "" && s.verb != "close" {
			wrong = "says nothing"
		}
		if wrong != "" {
			return nil, fmt.Errorf("line %d: %q %s", i+1, line, wrong)
		}
		tape.steps = append(tape.steps, s)
	}
	if len(tape.steps) == 0 {
		return nil, errors.New("it has no step")
	}
	return tape, nil
}

var redirection = regexp.MustCompile(`^[0-9]?>`)

// Lines are the arguments of each qits that the tape runs, in the TUI too.
func (t *Tape) Lines() [][]string {
	var lines [][]string
	for _, s := range t.steps {
		if s.verb == "open" {
			lines = append(lines, []string{"tui"}, words(s.text))
		}
		if s.verb != "$" {
			continue
		}
		var command []string
		for _, word := range append(words(s.text), "|") {
			switch {
			case redirection.MatchString(word):
				continue
			case !slices.Contains([]string{"|", ";", "&&", "||"}, word):
				command = append(command, word)
				continue
			}
			if i := slices.Index(command, "qits"); i >= 0 {
				lines = append(lines, command[i+1:])
			}
			command = nil
		}
	}
	return lines
}

// words splits a shell line at its spaces, but for those in quotes. A ";" is a
// word.
func words(line string) []string {
	var out []string
	word, begun, quote := "", false, rune(0)
	for _, r := range line + " " {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote == 0 && (r == '\'' || r == '"'):
			quote, begun = r, true
		case quote == 0 && (r == ' ' || r == ';'):
			if begun {
				out = append(out, word)
			}
			if r == ';' {
				out = append(out, ";")
			}
			word, begun = "", false
		default:
			word, begun = word+string(r), true
		}
	}
	return out
}
