package complete

import (
	"strings"
	"unicode"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// word is one word of a shell's line, without its quotes. Nothing in it is
// expanded: $HOME stays $HOME.
type word struct {
	text string
	// open is the quote the word ends in: ' or ", else 0.
	open rune
	// replaced is where the part begins that bash replaces: behind the last
	// unquoted character of COMP_WORDBREAKS, or behind the open quote.
	replaced int
	// file: it stands behind < or >.
	file bool
	// odd: it has a form that is not read here, such as $'..'.
	odd bool
}

// split reads the last command of a shell's line. Its last word is the one the
// text ends in; it is empty behind a space.
func split(line, breaks string) []word {
	all := commands(line, breaks)
	return all[len(all)-1]
}

// commands reads a line whose commands stand between ; and | and their like.
func commands(line, breaks string) [][]word {
	var all [][]word
	var words []word
	var now word
	var text strings.Builder
	begun, file, opened := false, false, 0
	end := func() {
		if begun {
			now.text, now.file = text.String(), file
			words = append(words, now)
			file = false
		}
		now, begun = word{}, false
		text.Reset()
	}
	runes := []rune(line)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		escaped := r == '\\' && now.open != '\''
		switch {
		case escaped && i+1 == len(runes): // what it quotes is still to come
			begun = true
		case escaped && now.open == '"' && !strings.ContainsRune("$`\"\\\n", runes[i+1]):
			text.WriteRune(r)
		case escaped:
			i++
			begun = true
			if runes[i] != '\n' {
				text.WriteRune(runes[i])
			}
		case now.open != 0:
			if r == now.open {
				now.open = 0
			} else {
				text.WriteRune(r)
			}
		case r == '\'' || r == '"':
			now.odd = now.odd || strings.HasSuffix(text.String(), "$")
			now.open, begun, opened = r, true, text.Len()
		case r == ' ' || r == '\t' || r == '\n':
			end()
		case r == '<' || r == '>':
			if strings.Trim(text.String(), "0123456789") == "" { // 2>
				begun = false
			}
			end()
			for i+1 < len(runes) && strings.ContainsRune("<>&|", runes[i+1]) {
				i++
			}
			file = true
		case strings.ContainsRune(";|&()", r):
			end()
			all, words, file = append(all, words), nil, false
		default:
			begun = true
			text.WriteRune(r)
			if strings.ContainsRune(breaks, r) {
				now.replaced = text.Len()
			}
		}
	}
	now.text, now.file = text.String(), file
	if now.open != 0 {
		now.replaced = opened
	}
	return append(all, append(words, now))
}

// texts are those of the words that are arguments.
func texts(words []word) []string {
	var out []string
	for _, w := range words {
		if !w.file {
			out = append(out, w.text)
		}
	}
	return out
}

// quoted writes a text so that bash reads it as it is, inside the open quote if
// there is one. It says false when that cannot be done.
func quoted(text string, open rune) (string, bool) {
	if text != safetext.Line(text) || strings.ContainsFunc(text, func(r rune) bool { return r != ' ' && unicode.IsSpace(r) }) {
		return "", false
	}
	var out strings.Builder
	switch open {
	case '\'':
		// A quote at the end would look closed to readline.
		return strings.ReplaceAll(text, "'", `'\''`), !strings.HasSuffix(text, "'")
	case '"':
		for _, r := range text {
			if strings.ContainsRune("$`\"\\", r) {
				out.WriteByte('\\')
			}
			out.WriteRune(r)
		}
		// Nothing quotes a ! there.
		return out.String(), !strings.ContainsAny(text, "!") && !strings.HasSuffix(text, `"`)
	}
	for _, r := range text {
		if r < 0x80 && !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("-_./,+@%:=", r) {
			out.WriteByte('\\')
		}
		out.WriteRune(r)
	}
	return out.String(), true
}
