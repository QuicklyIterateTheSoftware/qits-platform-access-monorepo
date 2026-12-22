package complete

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// Hidden is the command the scripts run on TAB. It is no word a service can claim.
const Hidden = "complete!"

// The first line of an answer says what follows, or what the shell does itself.
const (
	words = "words" // one on each line
	open  = "open"  // the same, and no space comes behind one
	files = "files" // the shell completes the name of a file
)

// listing is bash's COMP_TYPE when it only lists the answers, and inserts none.
const listing = "63"

// Shell answers a script: args are what it passes behind the hidden command.
// It prints nothing for what it does not understand.
func Shell(out io.Writer, args []string, find func(Line) Answer) {
	switch {
	case len(args) == 7 && args[0] == "bash":
		bash(out, args[1:], find)
	case len(args) >= 4 && args[0] == "zsh":
		zsh(out, args[1:], find)
	}
}

// bash gets COMP_TYPE, the terminal's width, COMP_WORDBREAKS, what the command
// is an alias of, and the line before and behind the cursor.
func bash(out io.Writer, args []string, find func(Line) Answer) {
	breaks, alias := args[2], args[3]
	before := split(args[4], breaks)
	cursor := before[len(before)-1]
	line := Line{Before: texts(before[:len(before)-1]), Cursor: cursor.text, After: behind(args[5], cursor.open)}
	for len(line.Before) > 0 && strings.Contains(line.Before[0], "=") { // HOME=/tmp qits
		line.Before = line.Before[1:]
	}
	if len(line.Before) == 0 || cursor.odd {
		return
	}
	line.Before = line.Before[1:]
	if alias != "" { // alias ql='qits work list'
		meant := texts(split(strings.TrimSpace(alias), ""))
		line.Before = append(meant[min(1, len(meant)):], line.Before...)
	}
	if cursor.file {
		fmt.Fprintln(out, files)
		return
	}
	found := find(line)
	if found.Files {
		fmt.Fprintln(out, files)
		return
	}
	var insert, list []string
	widest, about := 0, false
	for _, c := range found.Choices {
		// bash replaces only the end of the word. The rest must be right already.
		full := found.Head + c.Value
		if len(full) < cursor.replaced || full[:cursor.replaced] != cursor.text[:cursor.replaced] {
			continue
		}
		if text, ok := quoted(full[cursor.replaced:], cursor.open); ok {
			insert, list = append(insert, text), append(list, c.Value)
			widest, about = max(widest, safetext.Cells(c.Value)), about || c.About != ""
		}
	}
	if args[0] == listing && len(insert) > 1 && about {
		width, _ := strconv.Atoi(args[1])
		about := map[string]string{}
		for _, c := range found.Choices {
			about[c.Value] = c.About
		}
		widest = min(widest, 40)
		for i, value := range list {
			insert[i] = value
			if text := safetext.Line(about[value]); text != "" {
				insert[i] += strings.Repeat(" ", max(0, widest-safetext.Cells(value))) + "  -- " + text
			}
			insert[i] = answer.Cut(insert[i], max(20, width-3))
		}
	}
	write(out, kind(found), insert)
}

// zsh gets the terminal's width, the word at the cursor as far as the cursor,
// CURRENT and the words of the line. It quotes what it inserts itself.
func zsh(out io.Writer, args []string, find func(Line) Answer) {
	current, err := strconv.Atoi(args[2])
	line := args[3:]
	if err != nil || current < 2 || current > len(line) {
		return
	}
	plain := func(raw []string) []string {
		var out []string
		for _, text := range raw {
			w := split(text, "")
			out = append(out, w[len(w)-1].text)
		}
		return out
	}
	before := split(args[1], "")
	cursor := before[len(before)-1]
	if cursor.odd {
		return
	}
	found := find(Line{Before: plain(line[1 : current-1]), Cursor: cursor.text, After: plain(line[current:])})
	first := kind(found)
	if option, _, attached := strings.Cut(found.Head, "="); attached && strings.HasPrefix(option, "--") {
		first += "=" // the script takes --option= off the word
		found.Head = strings.TrimPrefix(found.Head, option+"=")
	}
	escape := strings.NewReplacer(`\`, `\\`, `:`, `\:`)
	width, _ := strconv.Atoi(args[0])
	var lines []string
	for _, c := range found.Choices {
		value := found.Head + c.Value
		if value != safetext.Line(value) {
			continue
		}
		text := escape.Replace(value)
		if about := safetext.Line(c.About); about != "" {
			text += ":" + answer.Cut(about, max(20, width))
		}
		lines = append(lines, text)
	}
	write(out, first, lines)
}

// behind are the arguments after the cursor. The text begins inside the
// cursor's own word, and ends with the command.
func behind(text string, open rune) []string {
	if open != 0 {
		text = string(open) + text
	}
	words := commands("x"+text+" ;", "")[0]
	return texts(words[1:])
}

func kind(found Answer) string {
	switch {
	case found.Files:
		return files
	case found.Open:
		return open
	}
	return words
}

func write(out io.Writer, first string, lines []string) {
	lines = slices.Insert(lines, 0, first)
	_, _ = io.WriteString(out, strings.Join(lines, "\n")+"\n")
}
