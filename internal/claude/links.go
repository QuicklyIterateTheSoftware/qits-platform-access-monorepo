package claude

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// workID is an id such as qits-111 and its project's slug.
type workID struct{ slug, id string }

// links finds the work ids of some projects in a text, and makes them links to
// the landing app. An id counts only where it stands alone: not in a branch
// (ticket/qits-1), a longer name (qits-1-x) or a link that is there already.
type links struct {
	slugs   []string // the longest first: qits-ci-5 is not of qits
	landing string
	osc8    bool // a terminal's hyperlink, not Markdown
}

func newLinks(slugs []string, landing string, osc8 bool) links {
	var known []string
	for _, slug := range slugs {
		if slug = strings.TrimSpace(slug); slug != "" && !slices.Contains(known, slug) {
			known = append(known, slug)
		}
	}
	slices.SortStableFunc(known, func(a, b string) int { return len(b) - len(a) })
	return links{known, landing, osc8}
}

func inWord(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.In(r, unicode.M, unicode.Nl, unicode.Pc, unicode.Other_Alphabetic, unicode.Join_Control)
}

// next is the first id at or after from, and where it begins and ends;
// start is -1 without one.
func (l links) next(text string, from int) (id workID, start, end int) {
	for i := from; i < len(text); {
		before, _ := utf8.DecodeLastRuneInString(text[:i])
		if i == 0 || !inWord(before) && !strings.ContainsRune("/.-[", before) {
			for _, slug := range l.slugs {
				if end := idEnd(text, i, slug); end > 0 {
					return workID{slug, text[i:end]}, i, end
				}
			}
		}
		_, size := utf8.DecodeRuneInString(text[i:])
		i += size
	}
	return workID{}, -1, -1
}

// idEnd is where the slug's id that begins at i ends, or 0.
func idEnd(text string, i int, slug string) int {
	rest, ok := strings.CutPrefix(text[i:], slug+"-")
	if !ok {
		return 0
	}
	after := strings.TrimLeftFunc(rest, unicode.IsDigit)
	follows, _ := utf8.DecodeRuneInString(after)
	if after == rest || after != "" && (inWord(follows) || follows == '-') || strings.HasPrefix(after, "](") {
		return 0
	}
	return len(text) - len(after)
}

// ids are those in the text, in order, also those in code.
func (l links) ids(text string) (out []workID) {
	for at := 0; ; {
		id, start, end := l.next(text, at)
		if start < 0 {
			return out
		}
		out, at = append(out, id), end
	}
}

func (l links) link(id workID) string {
	url := l.landing + "/projects/" + id.slug + "/work/detail/" + id.id
	if l.osc8 {
		return "\x1b]8;;" + url + "\x1b\\" + id.id + "\x1b]8;;\x1b\\"
	}
	return "[" + id.id + "](" + url + ")"
}

var inlineCode = regexp.MustCompile("`[^`]*`")

// text is Markdown with its ids as links, but for those in code. inFence says
// whether a code block is open where the text begins, and then where it ends.
func (l links) text(text string, inFence bool) (string, bool) {
	var out strings.Builder
	for line := range strings.Lines(text) {
		start := strings.TrimLeftFunc(line, unicode.IsSpace)
		switch {
		case strings.HasPrefix(start, "```"), strings.HasPrefix(start, "~~~"):
			inFence = !inFence
			out.WriteString(line)
		case inFence:
			out.WriteString(line)
		default:
			at := 0
			for _, code := range inlineCode.FindAllStringIndex(line, -1) {
				l.plain(&out, line[at:code[0]])
				out.WriteString(line[code[0]:code[1]])
				at = code[1]
			}
			l.plain(&out, line[at:])
		}
	}
	return out.String(), inFence
}

func (l links) plain(out *strings.Builder, text string) {
	at := 0
	for {
		id, start, end := l.next(text, at)
		if start < 0 {
			out.WriteString(text[at:])
			return
		}
		out.WriteString(text[at:start] + l.link(id))
		at = end
	}
}
