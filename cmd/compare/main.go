// Command compare runs commands through the Go and the Java qits and says
// where they behave differently. Run it in the repository, signed in:
//
//	go run ./cmd/compare                        # every command Go has
//	go run ./cmd/compare targets "observe rules"  # one or more groups or commands
//	go run ./cmd/compare -checkout ../qits-toggles-goservice toggles  # before the service's release
//
// Both programs get a made-up token and only the address of a fake. The fake
// answers from the services' golden masters. Reads run on the live platform
// too, through a proxy in this process that refuses all but GET.
package main

import (
	"bytes"
	"cmp"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

//go:embed compare.yml
var stated []byte

// settings is compare.yml.
type settings struct {
	Allowed []*allowance
	Values  map[string]source
	Live    []string
	Written map[string][]written
}

// written is a line of a command written in Go. Says answers one of its calls
// with that status and Body: POST /a/{id} 409.
type written struct{ Line, Stdin, State, Says, Body string }

// tests are the line as a table and as JSON.
func (w written) tests() ([]test, error) {
	one := test{name: strings.TrimSpace(w.Line + " " + w.Says), args: strings.Fields(w.Line), stdin: w.Stdin, state: w.State}
	if w.Says != "" {
		var status int
		if _, err := fmt.Sscan(w.Says, &one.method, &one.path, &status); err != nil {
			return nil, fmt.Errorf("says %q is not: METHOD /path status", w.Says)
		}
		one.own = &answer{status: status, body: []byte(cmp.Or(w.Body, `{"message":"made up"}`))}
	}
	json := one
	json.name, json.args = one.name+" as JSON", append(slices.Clone(one.args), json1)
	return []test{one, json}, nil
}

type allowance struct {
	Command, Is, Why, Ticket string

	pattern *regexp.Regexp
	mu      sync.Mutex
	used    int
}

type source struct {
	From, Take string
	Where      map[string]any
}

func readSettings(raw []byte) (*settings, error) {
	var s settings
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	decoder.KnownFields(true)
	if err := decoder.Decode(&s); err != nil {
		return nil, err
	}
	for _, a := range s.Allowed {
		if a.Is == "" || a.Why == "" || a.Ticket == "" {
			return nil, fmt.Errorf("compare.yml: %q needs `is`, `why` and `ticket`", a.Is)
		}
		var err error
		if a.pattern, err = regexp.Compile(`^(?s:` + a.Is + `)$`); err != nil {
			return nil, err
		}
	}
	return &s, nil
}

// allows is the entry for the difference, or nil. One of the command itself
// goes before one for all.
func (s *settings) allows(command string, d difference) *allowance {
	var every *allowance
	for _, a := range s.Allowed {
		if !under(command, a.Command) || !a.pattern.MatchString(d.String()) {
			continue
		}
		if a.Command != "" {
			return a.use()
		}
		if every == nil {
			every = a
		}
	}
	return every.use()
}

func (a *allowance) use() *allowance {
	if a != nil {
		a.mu.Lock()
		a.used++
		a.mu.Unlock()
	}
	return a
}

// under says whether the command is the group or below it.
func under(command, group string) bool {
	return group == "" || strings.HasPrefix(command+" ", group+" ")
}

// checkouts is the repeatable option -checkout, by service.
type checkouts map[string]string

func (c checkouts) String() string { return "" }

func (c checkouts) Set(dir string) error {
	raw, err := os.ReadFile(filepath.Join(dir, "docs/openapi.yml"))
	if err != nil {
		return err
	}
	var doc struct{ Paths map[string]any }
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return err
	}
	for path := range doc.Paths {
		app := strings.Split(path+"/", "/")[1]
		if app == "artifacts" {
			app = "registry"
		}
		c[app] = dir
		return nil
	}
	return errors.New("its docs/openapi.yml has no paths")
}

func main() {
	local := checkouts{}
	flag.Var(local, "checkout", "take the spec and the golden masters of a service from this `folder`, its checkout; repeatable")
	java := flag.String("java", "", "the Java qits; default: the one the installed qits carries, else the installed one")
	flag.Parse()
	different, err := run(os.Stdout, *java, local, flag.Args())
	if err != nil {
		fmt.Fprintln(os.Stderr, "compare:", err)
		os.Exit(2)
	}
	if different {
		os.Exit(1)
	}
}

func run(w io.Writer, javaPath string, local checkouts, groups []string) (different bool, err error) {
	s, err := readSettings(stated)
	if err != nil {
		return false, err
	}
	folder, err := os.MkdirTemp("", "compare-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(folder)
	shipped, err := index.Shipped()
	if err != nil {
		return false, err
	}
	for app, dir := range local {
		raw, err := os.ReadFile(filepath.Join(dir, "docs/openapi.yml"))
		if err != nil {
			return false, err
		}
		part, problems, err := index.FromSpec(app, raw)
		if err != nil {
			return false, err
		}
		for _, problem := range problems {
			fmt.Fprintln(w, "LEFT OUT", problem)
		}
		shipped.Services = append(slices.DeleteFunc(shipped.Services, func(p index.Part) bool { return p.Service == app }), part)
	}
	goes, err := build(folder, shipped)
	if err != nil {
		return false, err
	}
	java, err := findJava(javaPath)
	if err != nil {
		return false, err
	}
	own := &platform.Platform{Env: platform.ProcessEnv(), Err: os.Stderr}
	c := &comparison{settings: s, goes: goes, java: java, values: map[string]func() (string, error){},
		services: &services{platform: own, checkouts: local, known: map[string]func() (*service, error){}}}
	if c.goTools, err = goTools(goes.path); err != nil {
		return false, err
	}
	if c.javaTools, err = javaTools(own); err != nil {
		return false, fmt.Errorf("the platform's MCP service: %w", err)
	}

	generated, _ := index.Commands(shipped.Services, index.Index{})
	var commands []*index.Command
	for i := range generated {
		commands = append(commands, &generated[i])
	}
	for name := range s.Written {
		commands = append(commands, &index.Command{Command: name})
	}
	slices.SortFunc(commands, func(a, b *index.Command) int { return strings.Compare(a.Command, b.Command) })
	for _, group := range groups {
		if !slices.ContainsFunc(commands, func(c *index.Command) bool { return under(c.Command, group) }) {
			return false, fmt.Errorf("Go has no command `%s`", group)
		}
	}
	if len(groups) > 0 {
		commands = slices.DeleteFunc(commands, func(c *index.Command) bool {
			return !slices.ContainsFunc(groups, func(group string) bool { return under(c.Command, group) })
		})
	}

	results := make([]result, len(commands))
	slots := make(chan struct{}, 8)
	var wait sync.WaitGroup
	for i, command := range commands {
		wait.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			results[i] = c.command(command)
		})
	}
	wait.Wait()
	return c.report(w, results, len(groups) == 0), nil
}

// build makes the Go qits of this checkout, without Java inside, with the
// index as it is here.
func build(folder string, shipped index.Index) (program, error) {
	root, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}").Output()
	if err != nil {
		return program{}, fmt.Errorf("run it in the repository: %w", err)
	}
	embedded := filepath.Join(strings.TrimSpace(string(root)), "internal/index/commands.json")
	overlay, commands := filepath.Join(folder, "overlay.json"), filepath.Join(folder, "commands.json")
	for file, content := range map[string]any{commands: shipped, overlay: map[string]any{"Replace": map[string]string{embedded: commands}}} {
		raw, err := json.Marshal(content)
		if err == nil {
			err = os.WriteFile(file, raw, 0o600)
		}
		if err != nil {
			return program{}, err
		}
	}
	made := program{"Go", filepath.Join(folder, "qits")}
	command := exec.Command("go", "build", "-overlay", overlay, "-o", made.path, "./cmd/qits")
	command.Dir = strings.TrimSpace(string(root))
	if out, err := command.CombinedOutput(); err != nil {
		return made, fmt.Errorf("go build: %s", out)
	}
	return made, nil
}

// findJava: only Go has the command `mcp`, and so has a Go file with Java
// inside.
func findJava(path string) (program, error) {
	if path == "" {
		copies, _ := filepath.Glob(filepath.Join(platform.ProcessEnv().CacheHome(), "cli", "*", "cli"))
		age := func(file string) time.Time {
			info, err := os.Stat(file)
			if err != nil {
				return time.Time{}
			}
			return info.ModTime()
		}
		slices.SortFunc(copies, func(a, b string) int { return age(b).Compare(age(a)) })
		installed, err := exec.LookPath("qits")
		if path = append(copies, installed)[0]; path == "" {
			return program{}, fmt.Errorf("no Java qits: name one with -java (%v)", err)
		}
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return program{}, err
	}
	java := program{"Java", path}
	said, err := java.run(nil, "", "mcp", "--help")
	if err == nil && strings.HasPrefix(said.out, "Usage: qits mcp ") {
		err = errors.New("it is the Go qits; name the Java one with -java, or run `qits help` once so that it unpacks its own")
	}
	if err != nil {
		return java, fmt.Errorf("%s: %w", path, err)
	}
	return java, nil
}

// comparison is one run of the tool.
type comparison struct {
	settings           *settings
	goes, java         program
	goTools, javaTools map[string]tool
	services           *services

	mu     sync.Mutex
	values map[string]func() (string, error)
}

// result is what is known of one command.
type result struct {
	command     string
	onlyGo      bool
	cases       int
	notes       []string
	differences []difference
}

func (c *comparison) command(command *index.Command) (r result) {
	r.command = command.Command
	fail := func(where string, err error) {
		r.differences = append(r.differences, difference{kind: "not compared", text: err.Error(), where: where})
	}
	add := func(where string, found []difference) {
		for _, d := range found {
			d.where = where
			r.differences = append(r.differences, d)
		}
	}
	words := strings.Fields(command.Command)
	ours, theirs, err := both(c.goes, c.java, func() *host { return newHost(c.services, nil) }, "", append(words, "--help"))
	if err != nil {
		fail("--help", err)
		return r
	}
	// Java answers with the help of the group for a command it does not have.
	r.onlyGo = !strings.HasPrefix(strings.Join(strings.Fields(theirs.out), " "), "Usage: qits "+command.Command+" ")
	if !r.onlyGo {
		add("--help", helps(ours.out, theirs.out))
		add("the MCP tool", catalogues(command.Command, c.goTools, c.javaTools))
	}

	var cases []test
	if command.Service == "" {
		for _, l := range c.settings.Written[command.Command] {
			both, err := l.tests()
			if err != nil {
				fail(l.Line, err)
				continue
			}
			cases = append(cases, both...)
		}
	} else {
		known, err := c.services.get(command.Service)
		if err != nil {
			fail("the fake", err)
			return r
		}
		cases = tests(command, known)
	}
	if !r.onlyGo && !strings.Contains(theirs.out, "--output=") { // every command of Go has it
		for i := range cases {
			cases[i].args = slices.DeleteFunc(cases[i].args, func(arg string) bool { return arg == json1 })
		}
	}
	for _, one := range cases {
		open := func() *host {
			return fake(c.services, cmp.Or(one.method, command.Method), cmp.Or(one.path, command.Path), one.own, one.state)
		}
		if r.onlyGo {
			// Nothing to compare with: each recorded success must work.
			if one.own != nil && one.own.status < 300 && strings.HasPrefix(one.name, "HTTP ") {
				h := open()
				got, err := c.goes.run(h, one.stdin, one.args...)
				h.Close()
				r.cases++
				if err != nil {
					fail(one.name, err)
				} else if got.exit != 0 || len(got.requests) != 1 {
					add(one.name, []difference{{kind: "exit", text: fmt.Sprintf("Go %d after %s %s", got.exit, asked(got.requests), short(got.err))}})
				}
			}
			continue
		}
		ours, theirs, err := both(c.goes, c.java, open, one.stdin, one.args)
		if err != nil {
			fail(one.name, err)
			continue
		}
		r.cases++
		found := compare(ours, theirs)
		add(one.name, append(found, output(ours, theirs, slices.Contains(one.args, json1))...))
	}
	if command.Method != "GET" && command.Service != "" || r.onlyGo {
		return r
	}
	c.live(command, &r, add)
	return r
}

// live compares a read on the platform.
func (c *comparison) live(command *index.Command, r *result, add func(string, []difference)) {
	var lines []string
	if command.Service != "" && !slices.ContainsFunc(command.Args, func(a index.Arg) bool { return a.Required }) {
		lines = append(lines, command.Command)
	}
	for _, l := range c.settings.Live {
		if c.of(l) == command.Command {
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 && command.Service != "" {
		r.notes = append(r.notes, "not compared live: compare.yml has no line for it")
	}
	for _, text := range lines {
		filled, err := c.fill(text)
		if err != nil {
			r.notes = append(r.notes, "not compared live: "+text+": "+err.Error())
			continue
		}
		args := append(strings.Fields(filled), json1)
		open := func() *host { return live(c.services) }
		ours, theirs, err := both(c.goes, c.java, open, "", args)
		if err != nil {
			r.notes = append(r.notes, "not compared live: "+text+": "+err.Error())
			continue
		}
		r.cases++
		found := compare(ours, theirs)
		if ours.exit == theirs.exit && ours.out != theirs.out {
			found = append(found, c.moving(ours, theirs, args)...)
		}
		add("live: "+text, found)
	}
}

// of is the longest command that begins the line.
func (c *comparison) of(text string) string {
	best := ""
	for name := range c.goTools {
		if name = strings.ReplaceAll(name, "_", " "); under(text, name) && len(name) > len(best) {
			best = name
		}
	}
	return best
}

// moving compares two live answers but for what changes by itself: it reads
// again with Go, and leaves out what then differs. Docker, for one, lists
// mounts in any order.
func (c *comparison) moving(ours, theirs outcome, args []string) []difference {
	java, wrong := parsed(theirs.out)
	first, failed := parsed(ours.out)
	if wrong != nil || failed != nil {
		return output(ours, theirs, true)
	}
	left := map[string]bool{}
	differing(first, java, "", left)
	for range 5 {
		h := live(c.services)
		again, err := c.goes.run(h, "", args...)
		h.Close()
		if err != nil || again.out == theirs.out {
			return nil
		}
		next, err := parsed(again.out)
		if err != nil {
			continue
		}
		moved := map[string]bool{}
		differing(first, next, "", moved)
		still := map[string]bool{}
		differing(next, java, "", still)
		maps.DeleteFunc(left, func(place string, _ bool) bool { return moved[place] || !still[place] })
		if len(left) == 0 {
			return nil
		}
	}
	return []difference{{kind: "json", text: strings.Join(slices.Sorted(maps.Keys(left)), ", ")}}
}

var hole = regexp.MustCompile(`\{([a-z-]+)\}`)

// fill puts live values into a line.
func (c *comparison) fill(text string) (string, error) {
	var failed error
	filled := hole.ReplaceAllStringFunc(text, func(name string) string {
		name = strings.Trim(name, "{}")
		c.mu.Lock()
		get := c.values[name]
		if get == nil {
			get = sync.OnceValues(func() (string, error) { return c.value(name) })
			c.values[name] = get
		}
		c.mu.Unlock()
		value, err := get()
		if err != nil {
			failed = err
		}
		return value
	})
	return filled, failed
}

// value reads with Go, or with Java what Go does not have yet.
func (c *comparison) value(name string) (string, error) {
	from, ok := c.settings.Values[name]
	if !ok {
		return "", fmt.Errorf("compare.yml has no value %s", name)
	}
	text, err := c.fill(from.From)
	if err != nil {
		return "", err
	}
	for _, p := range []program{c.goes, c.java} {
		h := live(c.services)
		got, err := p.run(h, "", append(strings.Fields(text), json1)...)
		h.Close()
		if err != nil || got.exit != 0 {
			continue
		}
		answer, err := parsed(got.out)
		if err != nil {
			continue
		}
		if len(from.Where) > 0 {
			answer = holding(answer, from.Where)
		}
		for _, key := range strings.Fields(from.Take) {
			answer = found(answer, key)
		}
		if answer != nil {
			return fmt.Sprint(answer), nil
		}
	}
	return "", fmt.Errorf("the platform has no %s now", name)
}
