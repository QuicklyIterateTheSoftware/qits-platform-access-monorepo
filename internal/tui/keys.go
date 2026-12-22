package tui

import (
	"bufio"
	"io"
	"time"
	"unicode/utf8"
)

// key is one that a person pressed: a character, or one of these names.
type key string

const (
	up        key = "up"
	down      key = "down"
	left      key = "left"
	right     key = "right"
	enter     key = "enter"
	escape    key = "escape"
	backspace key = "backspace"
	pageUp    key = "page-up"
	pageDown  key = "page-down"
	ctrlC     key = "ctrl-c"
	ctrlL     key = "ctrl-l"
	ctrlP     key = "ctrl-p"
	ctrlR     key = "ctrl-r"
)

var controls = map[byte]key{'\r': enter, '\n': enter, 127: backspace, 8: backspace, 3: ctrlC, 12: ctrlL, 16: ctrlP, 18: ctrlR}
var arrows = map[string]key{"A": up, "B": down, "C": right, "D": left, "5~": pageUp, "6~": pageDown}

// escapeWait tells the key Esc from the first byte of an arrow key: the
// other bytes of that follow at once.
const escapeWait = 30 * time.Millisecond

// readKeys sends the keys until the input ends, and closes the channel.
func readKeys(in io.Reader, keys chan<- key) {
	bytes := make(chan byte)
	go func() {
		defer close(bytes)
		reader := bufio.NewReader(in)
		for {
			b, err := reader.ReadByte()
			if err != nil {
				return
			}
			bytes <- b
		}
	}()
	defer close(keys)
	soon := func() (byte, bool) {
		select {
		case b, open := <-bytes:
			return b, open
		case <-time.After(escapeWait):
			return 0, false
		}
	}
	for b := range bytes {
		for again := true; again; {
			again = false
			switch {
			case b == 27:
				next, ok := soon()
				if !ok || next != '[' && next != 'O' {
					keys <- escape
					b, again = next, ok
					continue
				}
				parameters := ""
				for next, ok = soon(); ok && (next < '@' || next > '~'); {
					parameters += string(rune(next))
					next, ok = soon()
				}
				name := string(rune(next))
				if name == "~" {
					name = parameters + name
				}
				if arrow := arrows[name]; ok && arrow != "" {
					keys <- arrow
				}
			case controls[b] != "":
				keys <- controls[b]
			case b < ' ':
			default:
				char := []byte{b}
				for !utf8.FullRune(char) {
					next, ok := soon()
					if !ok {
						break
					}
					char = append(char, next)
				}
				if r, _ := utf8.DecodeRune(char); r != utf8.RuneError {
					keys <- key(string(r))
				}
			}
		}
	}
}
