package adhoc

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/term"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// The daemon reports its clones to the platform only. But the container runs
// on this machine, so its Docker can say which git command runs in there and
// how much the container has received.

// stage is a step on the way to an agent's terminal. They come in this order.
type stage int

const (
	stageStart stage = iota
	stageProject
	stageRepositories
	stageCheckout
	stageClaude
	stageOpen
)

// stages are the words for each: while it runs, and once it is over.
var stages = [...]struct{ runs, over string }{
	stageStart:        {"The workspace starts", ""},
	stageProject:      {"Getting the project", "Project"},
	stageRepositories: {"Getting the repositories", "Repositories"},
	stageCheckout:     {"Checking out the agent's files", "Checkout"},
	stageClaude:       {"Claude Code starts", "Claude Code"},
}

const (
	baseFolder   = workspaceFolder + "/base"
	agentsFolder = workspaceFolder + "/agents"
	rateSpan     = 3 * time.Second // what a speed is measured over
)

var waitProgress = 100 * time.Millisecond

// progress shows how far the start is: on a terminal one line that changes,
// and a line for each stage that is over.
type progress struct {
	mu       sync.Mutex
	out      io.Writer
	width    func() int // of the terminal; 0 when out is none
	now      func() time.Time
	at       stage
	since    time.Time
	paths    []string // of the project's repositories, in the order of .gitmodules
	name     string   // the repository in work
	done     int      // how many came before it
	received []sample
	from     int64    // received before this stage
	others   int      // Claude Codes that ran before; -1 is not known yet
	overs    []string // the stages that are over, as they were printed
	drawn    bool
	closed   bool
}

type sample struct {
	at    time.Time
	bytes int64
}

func progressOn(out io.Writer) *progress {
	p := &progress{out: out, others: -1, now: time.Now, width: func() int { return 0 }}
	if file, ok := out.(*os.File); ok && term.IsTerminal(int(file.Fd())) {
		p.width = func() int {
			width, _, err := term.GetSize(int(file.Fd()))
			if err != nil {
				return 80
			}
			return width
		}
	}
	p.since = p.now()
	return p
}

// reach goes on to a later stage; an earlier one changes nothing.
func (p *progress) reach(next stage) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.to(next)
}

func (p *progress) to(next stage) {
	if p.closed || next <= p.at {
		return
	}
	p.clear()
	if over := stages[p.at].over; over != "" {
		facts := []string{lasted(p.now().Sub(p.since))}
		if got := p.got(); got > 0 {
			facts = append([]string{megabytes(got)}, facts...)
		}
		if p.at == stageRepositories && len(p.paths) > 0 {
			facts = append([]string{fmt.Sprint(len(p.paths))}, facts...)
		}
		p.overs = append(p.overs, over+": "+strings.Join(facts, ", "))
		fmt.Fprintf(p.out, "  %s\n", p.overs[len(p.overs)-1])
	}
	p.at, p.since, p.name, p.done = next, p.now(), "", 0
	if len(p.received) > 0 {
		p.from = p.received[len(p.received)-1].bytes
	}
	if next == stageOpen {
		p.closed = true
	} else if p.width() == 0 {
		fmt.Fprintf(p.out, "%s.\n", stages[next].runs)
	}
}

// got is what this stage has received. Only the clones have the network for
// themselves: other agents may work in the container.
func (p *progress) got() int64 {
	if p.at != stageProject && p.at != stageRepositories || len(p.received) == 0 {
		return 0
	}
	return p.received[len(p.received)-1].bytes - p.from
}

// close takes the changing line away, for good.
func (p *progress) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.clear()
	p.closed = true
}

func (p *progress) clear() {
	if p.drawn {
		fmt.Fprint(p.out, "\r\x1b[K")
		p.drawn = false
	}
}

func (p *progress) draw() {
	p.mu.Lock()
	defer p.mu.Unlock()
	width := p.width()
	if p.closed || width == 0 {
		return
	}
	line := []rune(p.line())
	if len(line) >= width {
		line = line[:max(width-1, 0)]
	}
	fmt.Fprintf(p.out, "\r%s\x1b[K", string(line))
	p.drawn = true
}

func (p *progress) line() string {
	parts := []string{"  " + stages[p.at].runs}
	if total := len(p.paths); p.name != "" && total > 0 && p.done < total {
		const cells = 20
		full := p.done * cells / total
		parts = append(parts, fmt.Sprintf("[%s%s] %d/%d", strings.Repeat("#", full), strings.Repeat("-", cells-full), p.done+1, total))
	}
	if got := p.got(); got > 0 {
		parts = append(parts, megabytes(got))
		if rate := p.rate(); rate > 0 {
			parts = append(parts, megabytes(rate)+"/s")
		}
	}
	parts = append(parts, lasted(p.now().Sub(p.since)))
	if p.name != "" {
		parts = append(parts, p.name)
	}
	return strings.Join(parts, "  ")
}

// rate is the bytes per second of the last moments.
func (p *progress) rate() int64 {
	if len(p.received) < 2 {
		return 0
	}
	first, last := p.received[0], p.received[len(p.received)-1]
	span := last.at.Sub(first.at).Seconds()
	if span <= 0 {
		return 0
	}
	return int64(float64(last.bytes-first.bytes) / span)
}

// saw takes in what runs in the container, and what it has received.
func (p *progress) saw(commands []string, agent string, received int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if received >= 0 {
		p.received = append(p.received, sample{p.now(), received})
		for len(p.received) > 2 && p.now().Sub(p.received[1].at) >= rateSpan {
			p.received = p.received[1:]
		}
	}
	claudes := 0
	for _, command := range commands {
		if isAgent(command) {
			claudes++
		}
		at, repository := readCommand(command, agent)
		if at < p.at || at == stageStart {
			continue
		}
		p.to(at)
		if repository == "" {
			continue
		}
		order := p.paths
		if at == stageCheckout { // the daemon does these by name
			order = slices.Sorted(slices.Values(p.paths))
		}
		if i := slices.Index(order, repository); i >= p.done {
			p.done, p.name = i, safetext.Line(path.Base(repository))
		}
	}
	if p.others < 0 {
		p.others = claudes
	} else if claudes > p.others {
		p.to(stageClaude)
	}
}

// isAgent says whether the command is Claude Code at work: then it names its
// session. The daemon also asks it for its version, its options and its login.
func isAgent(command string) bool {
	words := strings.Fields(command)
	return len(words) > 0 && path.Base(words[0]) == "claude" && (slices.Contains(words, "--session-id") || slices.Contains(words, "--resume"))
}

// readCommand is the stage that a command of the daemon belongs to, and the
// path of its repository. Another agent's commands are none.
func readCommand(command, agent string) (stage, string) {
	words := strings.Fields(command)
	if len(words) < 2 || path.Base(words[0]) != "git" {
		return stageStart, ""
	}
	last := words[len(words)-1]
	switch {
	case slices.Contains(words, "clone") && last == baseFolder:
		return stageProject, ""
	case strings.Contains(command, " -C "+baseFolder+" submodule update --init "):
		return stageRepositories, last
	case strings.Contains(command, " worktree add "):
		for _, word := range words {
			if below, ok := strings.CutPrefix(word, agentsFolder+"/"+agent+"/"); ok {
				_, repository, _ := strings.Cut(below, "/") // after the project's folder
				return stageCheckout, repository
			}
		}
	}
	return stageStart, ""
}

// showStart shows what the container does until ctx ends. What it cannot find out
// is not shown; it never fails the start.
func (w *workspace) showStart(ctx context.Context, p *progress, agent string) {
	for ; ctx.Err() == nil; pause(ctx, waitProgress) {
		if commands, err := w.engine.commands(ctx, w.name); err == nil {
			received, err := w.engine.received(ctx, w.name)
			if err != nil {
				received = -1
			}
			p.saw(commands, agent, received)
		}
		if p.lacksPaths() {
			if raw, err := w.engine.get(ctx, w.name, baseFolder+"/.gitmodules"); err == nil && raw != nil {
				p.know(repositoryPaths(string(raw)))
			}
		}
		p.draw()
	}
}

func (p *progress) lacksPaths() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.paths == nil && (p.at == stageRepositories || p.at == stageCheckout)
}

func (p *progress) know(paths []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.paths = paths
}

// repositoryPaths are the paths in a .gitmodules file.
func repositoryPaths(text string) []string {
	paths := []string{}
	for line := range strings.Lines(text) {
		key, value, _ := strings.Cut(line, "=")
		if value = strings.TrimSpace(value); strings.TrimSpace(key) == "path" && value != "" {
			paths = append(paths, value)
		}
	}
	return paths
}

func megabytes(n int64) string { return fmt.Sprintf("%.1f MB", float64(n)/1e6) }

func lasted(d time.Duration) string {
	seconds := int(d.Round(time.Second).Seconds())
	if seconds < 60 {
		return fmt.Sprintf("%d s", seconds)
	}
	return fmt.Sprintf("%d:%02d min", seconds/60, seconds%60)
}

// commands are the command lines that run in the container.
func (e *engine) commands(ctx context.Context, name string) ([]string, error) {
	var said struct{ Processes [][]string }
	if err := e.call(ctx, http.MethodGet, "/containers/"+name+"/top?ps_args="+url.QueryEscape("-eo pid,args"), nil, &said); err != nil {
		return nil, err
	}
	var out []string
	for _, process := range said.Processes {
		if len(process) > 0 {
			out = append(out, process[len(process)-1])
		}
	}
	return out, nil
}

// received is how many bytes came to the container over its networks.
func (e *engine) received(ctx context.Context, name string) (int64, error) {
	var said struct {
		Networks map[string]struct {
			Bytes int64 `json:"rx_bytes"`
		} `json:"networks"`
	}
	if err := e.call(ctx, http.MethodGet, "/containers/"+name+"/stats?stream=false&one-shot=true", nil, &said); err != nil {
		return 0, err
	}
	total := int64(0)
	for _, one := range said.Networks {
		total += one.Bytes
	}
	return total, nil
}
