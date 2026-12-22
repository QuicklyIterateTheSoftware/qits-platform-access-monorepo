package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"reflect"
	"slices"
	"strings"
)

// segment is the value of {name} of the template in the path.
func segment(template, name, path string) (string, bool) {
	a, b := strings.Split(template, "/"), strings.Split(path, "/")
	if i := slices.Index(a, "{"+name+"}"); i >= 0 && len(a) == len(b) {
		value, err := url.PathUnescape(b[i])
		return value, err == nil
	}
	return "", false
}

// field is the value at owner.name in a body.
func field(body any, path string) (string, bool) {
	for _, name := range strings.Split(path, ".") {
		of, _ := body.(map[string]any)
		body = of[name]
	}
	if list, ok := body.([]any); ok {
		var texts []string
		for _, value := range list {
			texts = append(texts, fmt.Sprint(value))
		}
		return strings.Join(texts, ","), true
	}
	return fmt.Sprint(body), body != nil
}

func compact(value any) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

// found is the first value under the key, at any depth. An object's own
// fields come first.
func found(answer any, key string) any {
	switch answer := answer.(type) {
	case map[string]any:
		if value := answer[key]; value != nil && value != "" {
			return value
		}
		for _, name := range slices.Sorted(maps.Keys(answer)) {
			if value := found(answer[name], key); value != nil {
				return value
			}
		}
	case []any:
		for _, one := range answer {
			if value := found(one, key); value != nil {
				return value
			}
		}
	}
	return nil
}

// holding is the first object with these fields, at any depth.
func holding(answer any, fields map[string]any) any {
	switch answer := answer.(type) {
	case map[string]any:
		if !slices.ContainsFunc(slices.Collect(maps.Keys(fields)), func(name string) bool { return answer[name] != fields[name] }) {
			return answer
		}
		for _, name := range slices.Sorted(maps.Keys(answer)) {
			if value := holding(answer[name], fields); value != nil {
				return value
			}
		}
	case []any:
		for _, one := range answer {
			if value := holding(one, fields); value != nil {
				return value
			}
		}
	}
	return nil
}

// differing are the places where two JSON values differ, without the numbers
// of lists. It never holds a value: a live answer may have secrets.
func differing(goes, java any, at string, into map[string]bool) {
	a, isObject := goes.(map[string]any)
	b, isToo := java.(map[string]any)
	if isObject && isToo {
		for name := range a {
			if _, both := b[name]; both {
				differing(a[name], b[name], at+"."+name, into)
			} else {
				into[at+"."+name+" only in Go"] = true
			}
		}
		for name := range b {
			if _, both := a[name]; !both {
				into[at+"."+name+" only in Java"] = true
			}
		}
		return
	}
	list, isList := goes.([]any)
	other, isToo := java.([]any)
	if isList && isToo && len(list) == len(other) {
		for i := range list {
			differing(list[i], other[i], at+"[]", into)
		}
		return
	}
	if !reflect.DeepEqual(goes, java) {
		into[max(at, ".")] = true
	}
}

func parsed(text string) (any, error) {
	var value any
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	return value, decoder.Decode(&value)
}
