package command

import (
	"slices"
	"strings"
)

// Partial is a command line that is not finished: what TAB knows of it.
type Partial struct {
	Node *Node
	// Pending is the option whose value stands at the cursor, or "".
	Pending string
	// Ended: a -- came, so no option follows.
	Ended bool
	// Given are the values of the options, by the name typed; "" for a switch.
	Given map[string][]string
	// Words are the texts that are no option and no word of the command.
	Words []string
}

// Partial reads the arguments before the cursor and those behind it. The word
// at the cursor is in neither.
func (n *Node) Partial(before, after []string) Partial {
	node, tokens := n.resolve(append(slices.Clone(before), "\x00")) // it stands for the word at the cursor
	last := len(tokens) - 1
	cursor, tokens := tokens[last], tokens[:last]
	p := Partial{Node: node, Given: map[string][]string{}}
	if cursor.plain {
		option := last - 1
		if option >= 0 && tokens[option].index == cursor.index-1 && !tokens[option].plain {
			p.Pending, tokens = tokens[option].text, tokens[:option]
		} else {
			p.Ended = true
		}
	}
	p.Words = p.read(tokens)
	_, behind := node.resolve(after)
	p.read(behind)
	return p
}

// read adds the options to Given and returns the other words.
func (p *Partial) read(tokens []token) (words []string) {
	for i := 0; i < len(tokens); i++ {
		t := tokens[i]
		if t.plain || !isOption(t.text) {
			words = append(words, t.text)
			continue
		}
		name, value, attached := strings.Cut(t.text, "=")
		if strings.HasPrefix(name, "-o") && len(t.text) > 2 {
			name, value, attached = "-o", strings.TrimPrefix(t.text[2:], "="), true
		}
		if !attached && i+1 < len(tokens) && tokens[i+1].index == t.index+1 && p.Node.takesValue(name, tokens[i+1].text) {
			i++
			value = tokens[i].text
		}
		p.Given[name] = append(p.Given[name], value)
	}
	return words
}
