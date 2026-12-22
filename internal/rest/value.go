package rest

import (
	"encoding/json"
	"strings"
)

// At is the value at the path (owner.name), or nil. "" is v itself.
func At(v any, path string) any {
	if path == "" {
		return v
	}
	for _, name := range strings.Split(path, ".") {
		of, _ := v.(map[string]any)
		v = of[name]
	}
	return v
}

// Text is a text or a number at the path, else "".
func Text(v any, path string) string {
	switch value := At(v, path).(type) {
	case string:
		return value
	case json.Number:
		return value.String()
	}
	return ""
}

// On says whether true is at the path.
func On(v any, path string) bool { return At(v, path) == true }

// Objects are the objects of the list at the path.
func Objects(v any, path string) []map[string]any {
	list, _ := At(v, path).([]any)
	var out []map[string]any
	for _, one := range list {
		if object, ok := one.(map[string]any); ok {
			out = append(out, object)
		}
	}
	return out
}

// Texts are the texts of the list at the path.
func Texts(v any, path string) []string {
	list, _ := At(v, path).([]any)
	var out []string
	for _, one := range list {
		if text := Text(one, ""); text != "" {
			out = append(out, text)
		}
	}
	return out
}
