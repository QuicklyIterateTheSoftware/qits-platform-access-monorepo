package tapes

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

// home is what a recording shows for the temporary home.
const home = "/home/jordan"

// limit is what one step may take. It is reached only when what the tape
// expects does not come.
var limit = 30 * time.Second

// What a person needs to follow a recording. It is only written into the
// frames: nobody waits for it here.
const (
	typing  = 30 * time.Millisecond
	reading = 2 * time.Second
	lasting = 3 * time.Second
)

// Recording is what a tape showed: the text that is compared, and the frames
// for a person.
type Recording struct {
	Text   string
	Frames []Frame
}

// Frame is a screen and how long a person sees it.
type Frame struct {
	screen *screen
	For    time.Duration
}

// Play plays the tape with the qits in the folder bin.
func (t *Tape) Play(bin string) (*Recording, error) {
	folder, err := os.MkdirTemp("", "tape-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(folder)
	platform, err := newFake()
	if err != nil {
		return nil, err
	}
	defer platform.close()
	environment, err := platform.environment(folder, bin)
	if err != nil {
		return nil, err
	}
	p := &player{terminal: newTerminal(), platform: platform, home: folder, environment: environment, folder: t.folder}
	defer p.kill()
	for i, s := range t.steps {
		last := i == len(t.steps)-1
		if err := p.step(s, last || slices.Contains(starts, t.steps[i+1].verb)); err != nil {
			return nil, fmt.Errorf("%s %s: %w\n\nThe screen:\n%s", s.verb, s.text, err, p.screen)
		}
	}
	p.frames[len(p.frames)-1].For = lasting
	return &Recording{p.text.String(), p.frames}, nil
}

type hiddenInput struct {
	value      string
	promptLine string
	beforeText string
}

type player struct {
	*terminal
	platform    *fake
	home        string
	environment []string
	held        []byte // may be the begin of the home's name

	command *exec.Cmd // nil when none was started
	ended   bool      // it has, and all its output is on the screen
	person  *os.File  // the end of the terminal where the keys go in
	output  chan []byte

	text   strings.Builder
	frames []Frame
	done   []string // the steps since the last screen in the text
	before string   // the screen when these steps began
	state  string
	folder string        // of the tapes
	line   *line         // the open stream or socket
	hidden []hiddenInput // secrets typed to the running command: none may appear on screen
}

func (p *player) step(s step, ends bool) error {
	switch s.verb {
	case "state":
		p.state = s.text
		return p.platform.be(s.text)
	case "answer":
		return p.platform.answer(p.folder, s.text)
	case "$":
		*p.terminal = *newTerminal()
		p.done = []string{"$ " + s.text}
		if p.state != "" {
			p.show("# " + p.state + "\r\n")
			p.state = ""
		}
		p.show("$ ")
		for _, char := range s.text {
			p.show(string(char))
			p.frame(typing)
		}
		p.show("\r\n")
		p.before = p.String()
		p.line = nil
		p.hidden = nil
		if err := p.start(s.text); err != nil {
			return err
		}
	case "open":
		return p.open(strings.Fields(s.text))
	case "type", "press":
		if len(p.done) == 0 {
			p.before = p.String()
		}
		p.done = append(p.done, s.verb+" "+s.text)
		each := strings.Split(s.text, "")
		if s.verb == "press" {
			each = []string{keyOf(s.text)}
		}
		for _, key := range each {
			if err := p.press(key); err != nil {
				return err
			}
		}
	case "secret":
		if len(p.done) == 0 {
			p.before = p.String()
		}
		p.done = append(p.done, s.verb+" "+s.text)
		if err := p.checkEchoOff(s.text); err != nil {
			return err
		}
		before := *p.screen
		p.hidden = append(p.hidden, hiddenInput{
			value:      s.text,
			promptLine: before.line(p.row),
			beforeText: before.String(),
		})
		for _, key := range strings.Split(s.text, "") {
			if err := p.press(key); err != nil {
				return err
			}
			if *p.screen != before {
				return fmt.Errorf("secret %q appeared on screen while typing", s.text)
			}
		}
	case "send", "close":
		if err := p.remote(s); err != nil {
			return err
		}
	case "see":
		wanted := plain(s.text)
		if len(p.done) > 0 && strings.Contains(plain(p.before), wanted) {
			return errors.New("the text was there before the keys, so it proves nothing: expect one that is new")
		}
		if err := p.wait(limit, func() bool { return strings.Contains(plain(p.String()), wanted) }); err != nil {
			return err
		}
		if err := p.checkHidden(); err != nil {
			return err
		}
		p.section("")
	}
	if !ends {
		return nil
	}
	if err := p.wait(limit, func() bool { return false }); !errors.Is(err, errEnded) {
		return err
	}
	if err := p.checkHidden(); err != nil {
		return err
	}
	status := p.command.ProcessState.ExitCode()
	if how, ok := p.command.ProcessState.Sys().(syscall.WaitStatus); ok && how.Signaled() {
		status = 128 + int(how.Signal()) // as a shell says it
	}
	p.section(fmt.Sprintf(" (exit %d)", status))
	return p.platform.faults()
}

// remote is what the platform does with the stream or socket that is open: it
// sends a text, in which \r, \n and \e are signs, or ends it.
func (p *player) remote(s step) error {
	if len(p.done) == 0 {
		p.before = p.String()
	}
	p.done = append(p.done, "the platform "+s.verb+"s")
	if p.line == nil {
		select {
		case opened := <-p.platform.lines:
			p.line = &opened
		case <-time.After(limit):
			return errors.New("the program opened no stream and no socket")
		}
	}
	if s.verb == "close" {
		p.line.end()
		p.line = nil
		return nil
	}
	return p.line.send(strings.NewReplacer(`\r`, "\r", `\n`, "\n", `\e`, "\x1b").Replace(s.text))
}

// open starts the TUI and goes to a command as a person does: a filter for each
// word, and Enter.
func (p *player) open(words []string) error {
	if err := errors.Join(p.step(step{"$", "qits tui"}, false), p.step(step{"see", "q quit"}, false)); err != nil {
		return err
	}
	for i, word := range words {
		if err := p.step(step{"type", "/" + word}, false); err != nil {
			return err
		}
		has := func(text string) func() bool {
			return func() bool { return strings.Contains(plain(p.String()), text) }
		}
		if err := p.wait(limit, has("/"+word+" ┐")); err != nil {
			return err
		}
		for again := 0; !has("> "+word+" ▸")() && !has("> "+word+"▸")(); again++ {
			if again == rows {
				return fmt.Errorf("the TUI does not list %s", word)
			}
			now := *p.screen
			if _, err := p.person.WriteString(keys["Down"]); err != nil {
				return err
			}
			if err := p.wait(limit, func() bool { return *p.screen != now }); err != nil {
				return err
			}
		}
		p.frame(reading / 2)
		if err := p.step(step{"press", "Enter"}, false); err != nil {
			return err
		}
		if err := p.wait(limit, has("┌ "+strings.Join(words[:i+1], " ▸ ")+" ┐")); err != nil {
			return err
		}
		p.section("")
	}
	return nil
}

// plain is a text without what is only layout: more than one space, and the
// frame of the TUI.
func plain(text string) string {
	return strings.Join(strings.Fields(strings.NewReplacer("│", " ", "─", " ").Replace(text)), " ")
}

// section writes the steps and the screen they led to.
func (p *player) section(ending string) {
	p.frame(reading)
	if len(p.done) == 0 && ending == "" {
		return // one more text on the same screen
	}
	fmt.Fprintf(&p.text, "==== %s%s\n%s\n\n", strings.Join(p.done, ", "), ending, short(p.String()))
	p.done = nil
}

// short leaves out all but the first of many equal rows.
func short(screen string) string {
	var out []string
	lines := strings.Split(screen, "\n")
	for i := 0; i < len(lines); {
		same := i + 1
		for same < len(lines) && lines[same] == lines[i] {
			same++
		}
		if out = append(out, lines[i]); same-i > 3 {
			out = append(out, fmt.Sprintf("  (%d more rows like this)", same-i-1))
			i = same
		} else {
			i++
		}
	}
	return strings.Join(out, "\n")
}

// frame adds the screen as it is. The same screen again only lasts longer.
func (p *player) frame(length time.Duration) {
	if n := len(p.frames); n > 0 && *p.frames[n-1].screen == *p.screen {
		p.frames[n-1].For = max(length, p.frames[n-1].For)
		return
	}
	now := *p.screen
	p.frames = append(p.frames, Frame{&now, length})
}

func (p *player) show(text string) { _, _ = p.terminal.Write([]byte(text)) }

func (p *player) start(line string) error {
	person, program, err := testkit.PseudoTerminal(columns, rows)
	if err != nil {
		return err
	}
	defer program.Close()
	// Without the trap dash dies of Ctrl+C itself, and hides how the program ended.
	command := exec.Command("/bin/sh", "-c", "trap : INT\n"+line)
	command.Dir, command.Env = p.home, p.environment
	command.Stdin, command.Stdout, command.Stderr = program, program, program
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true} // so that Ctrl+C is one
	if err := command.Start(); err != nil {
		person.Close()
		return err
	}
	p.command, p.person, p.output, p.ended = command, person, make(chan []byte), false
	go func() {
		defer close(p.output)
		for {
			buffer := make([]byte, 1<<15)
			n, err := person.Read(buffer)
			if err != nil { // the last program has closed the other end
				return
			}
			p.output <- buffer[:n]
		}
	}()
	return nil
}

// press sends one key. It gives the program a moment to show it, so that a
// person sees the typing; no result depends on that moment.
func (p *player) press(key string) error {
	if p.ended {
		return errEnded
	}
	if err := p.echoInterrupt(key); err != nil {
		return err
	}
	if _, err := p.person.WriteString(key); err != nil {
		return err
	}
	now := *p.screen
	err := p.wait(100*time.Millisecond, func() bool { return *p.screen != now })
	if err != nil && !errors.Is(err, errLate) && !errors.Is(err, errEnded) {
		return err
	}
	p.frame(typing)
	return nil
}

// echoInterrupt shows the ^C of a Ctrl+C itself where the terminal would echo
// it. The terminal signals first and echoes then, so that the last words of a
// quick program would come before the ^C now and then (qits-4778).
func (p *player) echoInterrupt(key string) error {
	const interrupt = "\x03"
	if key != interrupt {
		return nil
	}
	person, err := p.person.SyscallConn()
	if err != nil {
		return err
	}
	var echoes bool
	var failed error
	if err := person.Control(func(fd uintptr) {
		var state *unix.Termios
		if state, failed = unix.IoctlGetTermios(int(fd), unix.TCGETS); failed != nil {
			return
		}
		if echoes = state.Lflag&unix.ISIG != 0 && state.Lflag&unix.ECHO != 0; echoes {
			state.Lflag &^= unix.ECHO
			failed = unix.IoctlSetTermios(int(fd), unix.TCSETS, state)
		}
	}); err != nil {
		return err
	}
	if failed != nil || !echoes {
		return failed
	}
	// The end of a line can come in a later read than its text, so a ^C drawn
	// as soon as the text is there would land inside the line, and a recording
	// would depend on timing (qits-4779). A ^C is never drawn inside a line:
	// the tape waits for the end of it, or says that it did not come.
	if err := p.wait(limit, func() bool { return p.col == 0 }); err != nil {
		if errors.Is(err, errLate) {
			return errors.New("Ctrl+C would come in the middle of a line: the line did not end in time")
		}
		return err
	}
	p.show("^C")
	return nil
}

var (
	errLate  = errors.New("it did not come in time")
	errEnded = errors.New("the program ended before")
)

// wait reads what the program prints until the screen is complete and good.
func (p *player) wait(most time.Duration, good func() bool) error {
	late := time.After(most)
	for p.painting || !good() {
		if p.ended {
			return errEnded
		}
		select {
		case output, open := <-p.output:
			if !open {
				p.show(string(p.held))
				p.held, p.ended = nil, true
				p.person.Close()
				_ = p.command.Wait() // the state says how it ended
				return errEnded
			}
			if _, err := p.terminal.Write(p.nameless(output)); err != nil {
				return err
			}
		case <-late:
			return errLate
		}
	}
	return nil
}

// nameless puts the shown home in place of the temporary one. A begin of its
// name at the end waits for the rest.
func (p *player) nameless(output []byte) []byte {
	output = bytes.ReplaceAll(append(p.held, output...), []byte(p.home), []byte(home))
	p.held = nil
	for n := min(len(p.home)-1, len(output)); n > 0; n-- {
		if bytes.HasSuffix(output, []byte(p.home[:n])) {
			p.held = bytes.Clone(output[len(output)-n:])
			return output[:len(output)-n]
		}
	}
	return output
}

// kill ends what still runs after a fault.
func (p *player) kill() {
	if p.command == nil || p.ended {
		return
	}
	_ = syscall.Kill(-p.command.Process.Pid, syscall.SIGKILL)
	for range p.output { // until the terminal is closed
	}
	_ = p.command.Wait()
	p.person.Close()
}

// checkEchoOff verifies that the pseudo-terminal already has ECHO disabled
// before a secret is typed into it.
func (p *player) checkEchoOff(value string) error {
	if p.ended {
		return errEnded
	}
	conn, err := p.person.SyscallConn()
	if err != nil {
		return err
	}
	var echoed bool
	var failed error
	if err := conn.Control(func(fd uintptr) {
		var state *unix.Termios
		if state, failed = unix.IoctlGetTermios(int(fd), unix.TCGETS); failed != nil {
			return
		}
		echoed = state.Lflag&unix.ECHO != 0
	}); err != nil {
		return err
	}
	if failed != nil {
		return failed
	}
	if echoed {
		return fmt.Errorf("terminal echo is still on before typing secret %q", value)
	}
	return nil
}

// checkHidden verifies that no typed secret, partial prefix or echoed
// characters on the prompt line appeared on screen.
func (p *player) checkHidden() error {
	if len(p.hidden) == 0 {
		return nil
	}
	screenText := p.screen.String()
	for _, h := range p.hidden {
		if h.promptLine != "" {
			for row := range rows {
				line := p.screen.line(row)
				if strings.HasPrefix(line, h.promptLine) && line != h.promptLine {
					return fmt.Errorf("secret %q echoed onto prompt line: %q", h.value, line)
				}
			}
		}
		if strings.Contains(screenText, h.value) {
			return fmt.Errorf("secret %q appeared on screen", h.value)
		}
		if len(h.value) >= 4 {
			for n := 4; n <= len(h.value); n++ {
				prefix := h.value[:n]
				if strings.Contains(screenText, prefix) && !strings.Contains(h.beforeText, prefix) {
					return fmt.Errorf("prefix %q of secret %q appeared on screen", prefix, h.value)
				}
			}
		}
	}
	return nil
}

// CheckHiddenOutput fails if any recorded screen line echoes anything after an
// "(input hidden):" prompt.
func CheckHiddenOutput(text string) error {
	for i, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "====") {
			continue
		}
		if _, after, ok := strings.Cut(line, "(input hidden):"); ok && strings.TrimSpace(after) != "" {
			return fmt.Errorf("line %d echoed hidden input on screen: %q", i+1, line)
		}
	}
	return nil
}

// Compare says where the recording is not the text of the file.
func Compare(file, text string) error {
	raw, err := os.ReadFile(file)
	if err != nil {
		return fmt.Errorf("%s has no text yet", filepath.Base(file))
	}
	want, got := strings.Split(string(raw), "\n"), strings.Split(text, "\n")
	for i := range max(len(want), len(got)) {
		at := func(lines []string) string {
			if i < len(lines) {
				return lines[i]
			}
			return "(the end)"
		}
		if at(want) != at(got) {
			return fmt.Errorf("line %d of %s differs\n was: %s\n now: %s", i+1, file, at(want), at(got))
		}
	}
	return nil
}
