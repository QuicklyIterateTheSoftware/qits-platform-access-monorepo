// Package secretinput reads one text value from piped stdin or an interactive
// terminal prompt, hiding keystrokes when requested.
package secretinput

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"golang.org/x/term"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
)

// Read reads one value from in. When terminal is true, it writes prompt to
// errOut and reads a single line — without echoing when hide is true and in is
// a terminal file. When terminal is false, it reads all of stdin and strips one
// trailing line break. Empty or non-UTF-8 input returns a usage error (exit 2).
// The read value is never included in any error message.
func Read(in io.Reader, errOut io.Writer, terminal, hide bool, prompt, commandName string) (string, error) {
	if !terminal {
		raw, err := io.ReadAll(in)
		if err != nil {
			return "", failure.Usagef("Cannot read the value from stdin: %v", err)
		}
		text := trimTrailingNewline(string(raw))
		if text == "" {
			return "", failure.Usagef("Nothing on stdin: pipe the value in, as in `printf %%s ... | %s`. Nothing was sent.", commandName)
		}
		if !utf8.ValidString(text) {
			return "", failure.Usagef("The value on stdin is not UTF-8 text. Nothing was sent.")
		}
		return text, nil
	}
	if prompt != "" && errOut != nil {
		_, _ = fmt.Fprint(errOut, prompt)
	}
	if hide {
		if f, ok := in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
			raw, err := term.ReadPassword(int(f.Fd()))
			if errOut != nil {
				_, _ = fmt.Fprintln(errOut)
			}
			if err != nil && !errors.Is(err, io.EOF) {
				return "", failure.Usagef("Cannot read the value from the terminal: %v", err)
			}
			return validateTerminal(string(raw))
		}
	}
	line, err := bufio.NewReader(in).ReadString('\n')
	if hide && errOut != nil {
		_, _ = fmt.Fprintln(errOut)
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return "", failure.Usagef("Cannot read the value from the terminal: %v", err)
	}
	return validateTerminal(line)
}

func validateTerminal(raw string) (string, error) {
	text := trimTrailingNewline(raw)
	if text == "" {
		return "", failure.Usagef("Nothing was entered. Nothing was sent.")
	}
	if !utf8.ValidString(text) {
		return "", failure.Usagef("The value is not UTF-8 text. Nothing was sent.")
	}
	return text, nil
}

func trimTrailingNewline(s string) string {
	return strings.TrimSuffix(strings.TrimSuffix(s, "\n"), "\r")
}
