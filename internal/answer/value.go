// Package answer is a service's JSON answer for a command written in Go: get
// it, read and change it, and print it.
package answer

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
)

// Value is a JSON value. An object keeps the order of its fields, a number
// its digits. nil is an absent value, and every reading method takes it.
type Value struct {
	kind  byte   // o, a, s, n (a number), b or 0 (null)
	text  string // of a text, a number or a boolean
	names []string
	items []*Value // an array's, or an object's in the order of names
}

// Parse reads one JSON value.
func Parse(raw []byte) (*Value, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	v, err := parse(decoder)
	if err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("more follows the JSON value")
	}
	return v, nil
}

func parse(decoder *json.Decoder) (*Value, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	switch token := token.(type) {
	case string:
		return &Value{kind: 's', text: token}, nil
	case json.Number:
		return &Value{kind: 'n', text: token.String()}, nil
	case bool:
		if token {
			return &Value{kind: 'b', text: "true"}, nil
		}
		return &Value{kind: 'b', text: "false"}, nil
	case json.Delim:
		v := &Value{kind: 'o'}
		if token == '[' {
			v.kind = 'a'
		}
		for decoder.More() {
			if v.kind == 'o' {
				name, err := decoder.Token()
				if err != nil {
					return nil, err
				}
				v.names = append(v.names, name.(string))
			}
			item, err := parse(decoder)
			if err != nil {
				return nil, err
			}
			v.items = append(v.items, item)
		}
		_, err := decoder.Token()
		return v, err
	}
	return &Value{}, nil
}

// Of is the value of a Go value as encoding/json writes it. A *Value stays
// what it is.
func Of(value any) *Value {
	if v, ok := value.(*Value); ok {
		return v
	}
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err) // a command passes only plain values
	}
	v, _ := Parse(raw)
	return v
}

// List is an array of the values.
func List(items []*Value) *Value { return &Value{kind: 'a', items: items} }

// At is the value at the path: owner.name. It is nil when there is none. ""
// is v itself.
func (v *Value) At(path string) *Value {
	if path == "" {
		return v
	}
	for _, name := range strings.Split(path, ".") {
		v = v.Field(name)
	}
	return v
}

// Field is the field with this name, which may hold dots.
func (v *Value) Field(name string) *Value {
	if v == nil {
		return nil
	}
	if i := slices.Index(v.names, name); i >= 0 {
		return v.items[i]
	}
	return nil
}

// Text is the text, number or boolean at the path, else "".
func (v *Value) Text(path string) string {
	if v = v.At(path); v == nil {
		return ""
	}
	return v.text
}

// String is the text, number or boolean itself, else "".
func (v *Value) String() string {
	if v == nil {
		return ""
	}
	return v.text
}

// True says whether true is at the path.
func (v *Value) True(path string) bool {
	v = v.At(path)
	return v != nil && v.kind == 'b' && v.text == "true"
}

// False says whether false is at the path.
func (v *Value) False(path string) bool {
	v = v.At(path)
	return v != nil && v.kind == 'b' && v.text == "false"
}

// Int is the whole number at the path, else 0.
func (v *Value) Int(path string) int64 {
	n, _ := json.Number(v.Text(path)).Int64()
	return n
}

// Items are the values of the array at the path.
func (v *Value) Items(path string) []*Value { return v.At(path).Elements() }

// Elements are the values of the array itself.
func (v *Value) Elements() []*Value {
	if v == nil || v.kind != 'a' {
		return nil
	}
	return v.items
}

// Texts are the texts of the array at the path.
func (v *Value) Texts(path string) (out []string) {
	for _, item := range v.Items(path) {
		out = append(out, item.String())
	}
	return out
}

// Names are the fields of an object.
func (v *Value) Names() []string {
	if v == nil {
		return nil
	}
	return v.names
}

// Null says whether there is no value, or null.
func (v *Value) Null() bool { return v == nil || v.kind == 0 }

// Object says whether it is one.
func (v *Value) Object() bool { return v != nil && v.kind == 'o' }

// IsText says whether it is a text.
func (v *Value) IsText() bool { return v != nil && v.kind == 's' }

// IsNumber says whether it is a number.
func (v *Value) IsNumber() bool { return v != nil && v.kind == 'n' }

// IsList says whether it is an array.
func (v *Value) IsList() bool { return v != nil && v.kind == 'a' }

// Set changes the field of an object, or adds it at the end.
func (v *Value) Set(name string, to any) {
	if i := slices.Index(v.names, name); i >= 0 {
		v.items[i] = Of(to)
		return
	}
	v.kind = 'o'
	v.names, v.items = append(v.names, name), append(v.items, Of(to))
}

// Drop removes the fields of an object.
func (v *Value) Drop(names ...string) {
	for _, name := range names {
		if i := slices.Index(v.names, name); i >= 0 {
			v.names, v.items = slices.Delete(v.names, i, i+1), slices.Delete(v.items, i, i+1)
		}
	}
}

// Keep leaves only the wanted items in the array of the field.
func (v *Value) Keep(name string, wanted func(*Value) bool) {
	kept := []*Value{}
	for _, item := range v.Items(name) {
		if wanted(item) {
			kept = append(kept, item)
		}
	}
	v.Set(name, List(kept))
}

// Cell is the text at the path for a table: one clean line, "-" for nothing.
func (v *Value) Cell(path string) string { return Dash(Line(v.Text(path))) }

// Dash is the text, or "-" for none.
func Dash(text string) string {
	if text == "" {
		return "-"
	}
	return text
}

// YesNo is how a table shows true and false.
func YesNo(on bool) string {
	if on {
		return "yes"
	}
	return "no"
}

// MarshalJSON is the value on one line.
func (v *Value) MarshalJSON() ([]byte, error) {
	var out bytes.Buffer
	err := json.Compact(&out, []byte(v.JSON()))
	return out.Bytes(), err
}

// Line is the JSON on one line.
func (v *Value) Line() string {
	raw, _ := v.MarshalJSON() // JSON is valid
	return string(raw)
}

// JSON is the value in the layout of the Java CLI (Jackson's default):
// `"a" : 1`, lists on one line, only objects indent. Control characters are
// escaped, so text somebody else wrote cannot move the cursor.
func (v *Value) JSON() string {
	var out strings.Builder
	v.write(&out, 0)
	return out.String()
}

func (v *Value) write(out *strings.Builder, depth int) {
	switch {
	case v.Null():
		out.WriteString("null")
	case v.kind == 's':
		quote(out, v.text)
	case v.kind == 'a':
		out.WriteString("[ ")
		for i, item := range v.items {
			if i > 0 {
				out.WriteString(", ")
			}
			item.write(out, depth)
		}
		if len(v.items) > 0 {
			out.WriteByte(' ')
		}
		out.WriteByte(']')
	case v.kind == 'o' && len(v.items) == 0:
		out.WriteString("{ }")
	case v.kind == 'o':
		for i, item := range v.items {
			out.WriteString(map[bool]string{true: "{", false: ","}[i == 0] + "\n" + strings.Repeat("  ", depth+1))
			quote(out, v.names[i])
			out.WriteString(" : ")
			item.write(out, depth+1)
		}
		out.WriteString("\n" + strings.Repeat("  ", depth) + "}")
	default:
		out.WriteString(v.text)
	}
}

var short = map[rune]string{'"': `\"`, '\\': `\\`, '\n': `\n`, '\r': `\r`, '\t': `\t`, '\b': `\b`, '\f': `\f`}

func quote(out *strings.Builder, text string) {
	out.WriteByte('"')
	for _, r := range text {
		if known, ok := short[r]; ok {
			out.WriteString(known)
		} else {
			out.WriteString(Escaped(r))
		}
	}
	out.WriteByte('"')
}
