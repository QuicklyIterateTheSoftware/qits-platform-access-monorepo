package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// pretty writes one JSON value in the layout of the Java CLI (Jackson's
// default): `"a" : 1`, lists on one line, only objects indent. Fields keep
// their order and numbers their digits. Control characters are escaped, so
// text somebody else wrote cannot move the cursor.
func pretty(raw []byte) (string, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var out strings.Builder
	if err := value(&out, decoder, 0); err != nil {
		return "", err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return "", errors.New("more follows the JSON value")
	}
	return out.String(), nil
}

func value(out *strings.Builder, decoder *json.Decoder, depth int) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	switch token := token.(type) {
	case json.Delim:
		if token == '[' {
			return list(out, decoder, depth)
		}
		return object(out, decoder, depth)
	case string:
		quote(out, token)
	case nil:
		out.WriteString("null")
	default:
		fmt.Fprint(out, token)
	}
	return nil
}

func list(out *strings.Builder, decoder *json.Decoder, depth int) error {
	out.WriteString("[ ")
	for first := true; decoder.More(); first = false {
		if !first {
			out.WriteString(", ")
		}
		if err := value(out, decoder, depth); err != nil {
			return err
		}
	}
	_, err := decoder.Token()
	if !strings.HasSuffix(out.String()[max(0, out.Len()-2):], "[ ") {
		out.WriteByte(' ')
	}
	out.WriteByte(']')
	return err
}

func object(out *strings.Builder, decoder *json.Decoder, depth int) error {
	out.WriteByte('{')
	empty := true
	for ; decoder.More(); empty = false {
		if !empty {
			out.WriteByte(',')
		}
		name, err := decoder.Token()
		if err != nil {
			return err
		}
		out.WriteString("\n" + strings.Repeat("  ", depth+1))
		quote(out, name.(string))
		out.WriteString(" : ")
		if err := value(out, decoder, depth+1); err != nil {
			return err
		}
	}
	_, err := decoder.Token()
	if empty {
		out.WriteString(" }")
	} else {
		out.WriteString("\n" + strings.Repeat("  ", depth) + "}")
	}
	return err
}

var short = map[rune]string{'"': `\"`, '\\': `\\`, '\n': `\n`, '\r': `\r`, '\t': `\t`, '\b': `\b`, '\f': `\f`}

func quote(out *strings.Builder, text string) {
	out.WriteByte('"')
	for _, r := range text {
		if escaped, ok := short[r]; ok {
			out.WriteString(escaped)
		} else if control(r) {
			fmt.Fprintf(out, `\u%04X`, r)
		} else {
			out.WriteRune(r)
		}
	}
	out.WriteByte('"')
}

// control: C0, DEL, C1, the bidirectional controls and the line separators.
func control(r rune) bool {
	return r < 0x20 || r >= 0x7F && r <= 0x9F || r == 0x061C || r == 0x200E || r == 0x200F ||
		r >= 0x2028 && r <= 0x202E || r >= 0x2066 && r <= 0x2069
}
