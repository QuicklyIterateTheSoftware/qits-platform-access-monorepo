package registry

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
)

// helper is the name in Docker's credHelpers: Docker runs docker-credential-qits
// for each pull, and no token is in the file.
const (
	helper   = "qits"
	shimName = "docker-credential-" + helper
)

// host is the key Docker finds a registry by: the host, with a port only when
// it is not the scheme's own.
func host(address string) (string, error) {
	address = strip(address)
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}
	at, err := url.Parse(address)
	if err != nil || at.Hostname() == "" {
		return "", errors.New("no host in " + address)
	}
	name, port := strings.ToLower(at.Hostname()), at.Port()
	if port == "" || strings.EqualFold(at.Scheme, "https") && port == "443" || strings.EqualFold(at.Scheme, "http") && port == "80" {
		return name, nil
	}
	return name + ":" + port, nil
}

// file is a file to be written: its text now and then.
type file struct {
	path, before, after string
	warnings            []string
	removed             []string // logins dropped from the Docker configuration
}

func (f file) changed() bool { return f.before != f.after }

// dockerConfig puts the helper for the registry in Docker's config.json. All
// else stays, in its order, but for the stored logins that removeStale drops.
func dockerConfig(path, registry string, removeStale bool) (file, error) {
	f := file{path: path}
	config, err := f.readDocker()
	if err != nil {
		return f, err
	}
	if auths := config.at("auths"); auths != nil {
		for _, name := range append([]string(nil), auths.keys...) {
			key, failed := host(name)
			if failed != nil {
				key = strings.ToLower(strip(name))
			}
			same := failed == nil && key == registry
			stale := !same && strings.HasSuffix(portAtEnd.ReplaceAllString(key, ""), staleHost)
			switch {
			case (same || stale) && removeStale:
				f.removed = append(f.removed, name)
				auths.drop(name) // an empty auths stays, as after `docker logout`
			case same:
				f.warnings = append(f.warnings, fmt.Sprintf("Warning: %s also has a stored login for %s under auths. credHelpers takes precedence, so it is no longer used; `docker logout %s` removes it, and --remove-stale drops it.", path, name, registry))
			case stale:
				f.warnings = append(f.warnings, fmt.Sprintf("Warning: %s has a stored login for %s under auths, an old *.dev.localhost registry; --remove-stale drops it.", path, name))
			}
		}
	}
	helpers := config.at("credHelpers")
	if helpers == nil {
		if config.has("credHelpers") {
			return f, fmt.Errorf("%s is not a Docker config file: credHelpers is not a JSON object", path)
		}
		helpers = &object{values: map[string]any{}}
		config.set("credHelpers", helpers)
	}
	if helpers.values[registry] == helper && len(f.removed) == 0 {
		return f, nil
	}
	helpers.set(registry, helper)
	f.after = dockerText(config, "") + "\n"
	return f, nil
}

var portAtEnd = regexp.MustCompile(`:\d+$`)

// withoutHelper is config.json without the entries that name our helper.
func withoutHelper(path string) (file, error) {
	f := file{path: path}
	config, err := f.readDocker()
	if err != nil {
		return f, err
	}
	helpers := config.at("credHelpers")
	if helpers == nil {
		return f, nil
	}
	for _, name := range append([]string(nil), helpers.keys...) {
		if helpers.values[name] == helper {
			helpers.drop(name)
			f.removed = append(f.removed, name)
		}
	}
	if len(f.removed) > 0 {
		f.after = dockerText(config, "") + "\n"
	}
	return f, nil
}

func (f *file) readDocker() (*object, error) {
	text, err := readText(f.path)
	if err != nil {
		return nil, err
	}
	f.before, f.after = text, text
	if isBlank(text) {
		return &object{values: map[string]any{}}, nil
	}
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	value, err := ordered(decoder)
	if _, more := decoder.Token(); err != nil || more != io.EOF {
		// Its message can quote the file, which can hold credentials.
		return nil, fmt.Errorf("%s is not valid JSON", f.path)
	}
	config, ok := value.(*object)
	if !ok {
		return nil, fmt.Errorf("%s is not a Docker config file: it is not a JSON object", f.path)
	}
	return config, nil
}

func dockerDiff(f file) string {
	own := map[int]bool{}
	for i, line := range lines(f.after) {
		line = strip(line)
		own[i] = strings.HasPrefix(line, `"credHelpers"`) || strings.HasSuffix(strings.TrimSuffix(line, ","), `: "`+helper+`"`)
	}
	return diff(f.path, f.before, f.after, func(text string) string {
		return dockerSecret.ReplaceAllString(text, "${1}<token>${3}")
	}, own)
}

var dockerSecret = regexp.MustCompile(`("[^"]*(?i:auth|token|password|secret)[^"]*"[\s\v]*:[\s\v]*")((?:[^"\\]|\\.)*)(")`)

// object is a JSON object that keeps the order of its fields.
type object struct {
	keys   []string
	values map[string]any
}

func (o *object) at(key string) *object {
	inner, _ := o.values[key].(*object)
	return inner
}

func (o *object) has(key string) bool {
	_, there := o.values[key]
	return there
}

func (o *object) set(key string, value any) {
	if !o.has(key) {
		o.keys = append(o.keys, key)
	}
	o.values[key] = value
}

func (o *object) drop(key string) {
	delete(o.values, key)
	var keys []string
	for _, other := range o.keys {
		if other != key {
			keys = append(keys, other)
		}
	}
	o.keys = keys
}

func ordered(decoder *json.Decoder) (any, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('['):
		list := []any{}
		for decoder.More() {
			value, err := ordered(decoder)
			if err != nil {
				return nil, err
			}
			list = append(list, value)
		}
		_, err := decoder.Token()
		return list, err
	case json.Delim('{'):
		o := &object{values: map[string]any{}}
		for decoder.More() {
			key, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			value, err := ordered(decoder)
			if err != nil {
				return nil, err
			}
			o.set(key.(string), value)
		}
		_, err := decoder.Token()
		return o, err
	}
	return token, nil
}

// dockerText is the JSON in docker's own layout, with tabs.
func dockerText(value any, indent string) string {
	var parts []string
	open, shut := "[", "]"
	switch value := value.(type) {
	case *object:
		open, shut = "{", "}"
		for _, key := range value.keys {
			parts = append(parts, dockerText(key, "")+": "+dockerText(value.values[key], indent+"\t"))
		}
	case []any:
		for _, one := range value {
			parts = append(parts, dockerText(one, indent+"\t"))
		}
	case string:
		return quoted(value)
	case nil:
		return "null"
	default: // a number or boolean
		return fmt.Sprint(value)
	}
	if len(parts) == 0 {
		return open + shut
	}
	return open + "\n" + indent + "\t" + strings.Join(parts, ",\n"+indent+"\t") + "\n" + indent + shut
}

func quoted(text string) string {
	out := []byte{'"'}
	for i := 0; i < len(text); i++ {
		c := text[i]
		at := strings.IndexByte("\"\\\b\f\n\r\t", c)
		switch {
		case at >= 0:
			out = append(out, '\\', `"\bfnrt`[at])
		case c < 0x20:
			out = fmt.Appendf(out, "\\u%04X", c)
		default:
			out = append(out, c)
		}
	}
	return string(append(out, '"'))
}

func writeDocker(f file) error { return private.Replace(f.path, []byte(f.after), 0o600) }

// called is the qits that the person calls: the one that the PATH finds, else
// the one they typed, when that is the executable or a link to it. Docker looks
// on the PATH, and not where the link points.
func called(env map[string]string, typed, executable string) string {
	var places []string
	for _, dir := range filepath.SplitList(env["PATH"]) {
		places = append(places, filepath.Join(dir, "qits"))
	}
	if strings.Contains(typed, "/") {
		if absolute, err := filepath.Abs(typed); err == nil {
			places = append(places, absolute)
		}
	}
	for _, at := range places {
		if to, err := filepath.EvalSymlinks(at); err == nil && filepath.IsAbs(at) && to == executable {
			return at
		}
	}
	return executable
}

// shim is docker-credential-qits, which Docker finds on the PATH beside qits
// and which only runs `qits docker-credential`. install.sh writes the same.
func shim(executable string) (file, error) {
	f := file{path: filepath.Join(filepath.Dir(executable), shimName)}
	var err error
	f.before, err = readText(f.path)
	f.after = "#!/bin/sh\nexec " + program.Quoted(executable) + " docker-credential \"$@\"\n"
	return f, err
}

// writeShim writes it when it differs or cannot be run.
func writeShim(f file) (written bool, err error) {
	info, err := os.Stat(f.path)
	if err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o755 == 0o755 && !f.changed() {
		return false, nil
	}
	if err := private.Allowed(f.path); err != nil {
		return false, err
	}
	return true, private.Swap(f.path, []byte(f.after), 0o755)
}
