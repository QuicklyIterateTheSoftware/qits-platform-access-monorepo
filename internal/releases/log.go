package releases

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/stream"
)

const (
	mostPages = 2000 // of one read of a log
	tailLines = 20   // of a failed step's log, and what follow compares

	noted = "release-request step" // the command in the notes about an outage
)

// poll is how long --follow waits between two reads.
var poll = 2 * time.Second

// patience is how long --follow asks again before it gives up.
var patience = 5 * time.Minute

func (r *run) page(ctx context.Context, after string) (*answer.Value, error) {
	return get(ctx, r.call, r.path("/log")+answer.Query("after", after))
}

// more is where the next page begins, "" when there is none.
func more(page *answer.Value, after string) string {
	if next := page.Text("next"); page.True("truncated") && next != after {
		return next
	}
	return ""
}

// log hands over each page of the step's log. cut: it stopped before the end.
func (r *run) log(ctx context.Context, take func(string)) (source string, cut bool, err error) {
	after := ""
	for range mostPages {
		page, err := r.page(ctx, after)
		if err != nil {
			return "", false, err
		}
		source = page.Text("source")
		take(page.Text("text"))
		if after = more(page, after); after == "" {
			return source, false, nil
		}
	}
	return source, true, nil
}

// lines are a text's lines without their ends.
func lines(text string) (out []string) {
	for line := range strings.Lines(text) {
		out = append(out, strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r"))
	}
	return out
}

func (r *run) print(lines ...string) {
	for _, line := range lines {
		fmt.Fprintln(r.call.Out, clean(line))
	}
}

func (r *run) printLog(ctx context.Context) error {
	r.print("", "--- log of step "+r.id+" ---")
	any := false
	source, cut, err := r.log(ctx, func(text string) {
		any = any || text != ""
		r.print(lines(text)...)
	})
	switch {
	case err != nil:
		return err
	case !any && ended(r.step()):
		r.print("(no output kept)")
	case !any:
		r.print("(no output yet)")
	case source == "STORED":
		r.print("--- the log, as kept when the step ended ---")
	}
	if cut {
		r.print(fmt.Sprintf("--- stopped after %d pages ---", mostPages))
	}
	return nil
}

// printTail shows the end of a failed step's log.
func (r *run) printTail(ctx context.Context) {
	var tail []string
	_, _, err := r.log(ctx, func(text string) {
		tail = append(tail, lines(text)...)
		tail = tail[max(0, len(tail)-2*tailLines):] // some for empty lines at the end
	})
	if err != nil {
		fmt.Fprintf(r.call.Err, "The log of step %s could not be read: %v\n", r.id, clean(err.Error()))
		return
	}
	for len(tail) > 0 && strings.TrimSpace(tail[len(tail)-1]) == "" {
		tail = tail[:len(tail)-1]
	}
	tail = tail[max(0, len(tail)-tailLines):]
	if len(tail) == 0 {
		return
	}
	many := "s"
	if len(tail) == 1 {
		many = ""
	}
	r.print("", fmt.Sprintf("--- its last %d line%s ---", len(tail), many))
	r.print(tail...)
	r.print(fmt.Sprintf("All of it: qits release-request --project %s step %s --logs", r.project, r.id))
}

// remainder is said before what the container could not send any more.
const remainder = "--- the container is gone; the rest of the log, as kept when the step ended ---"

// follower prints a log as it grows. While the step runs, the pages come from
// its container; after the end, from the log that was kept, which begins
// again and may be only the end of it.
type follower struct {
	*run
	after  string
	last   time.Time // the newest time stamp printed; zero for none
	recent []string  // the last lines printed
	count  int       // of all lines printed
	stored bool      // the kept log was read
	away   time.Time // when the outage began; zero for none
}

func follow(ctx context.Context, r *run) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	f := &follower{run: r}
	r.print("", "--- following the log of step "+r.id+"; Ctrl-C stops ---")
	state, count := r.step().Text("state"), tests(r.step())
	known := true // the step's state was answered in this round
	for {
		over := ended(r.step()) // asked before the log, so that none is missed
		err := f.drain(ctx)
		if err != nil {
			if err := f.lost(ctx, err); err != nil {
				return stopped(ctx, err)
			}
		} else if known {
			f.found()
		}
		if over && err == nil {
			exit := about("", ", exit ", r.step().Text("exitCode"))
			r.print(fmt.Sprintf("--- step %s ended: %s%s, took %s%s ---", r.id, stepState(r.step()), exit, took(r.step()), about("", ", ", tests(r.step()))))
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(poll):
		}
		if over {
			continue // only its log is missing
		}
		err = r.read(ctx)
		if known = err == nil; !known {
			if err := f.lost(ctx, err); err != nil {
				return stopped(ctx, err)
			}
			continue
		}
		if now := r.step().Text("state"); now != state && !ended(r.step()) {
			r.print(fmt.Sprintf("--- step %s is %s%s ---", r.id, stepState(r.step()), about("", " on ", r.step().Text("targetName"))))
			state = now
		}
		if now := tests(r.step()); now != "" && now != count && !ended(r.step()) {
			r.print("--- " + now + " ---")
			count = now
		}
	}
}

// lost is a call that failed. nil: ask again.
func (f *follower) lost(ctx context.Context, err error) error {
	if ctx.Err() != nil || !platform.Transient(err) {
		return err
	}
	now := operation.Now(f.call)
	if f.away.IsZero() {
		f.away = now
		stream.Note(f.call, noted, fmt.Sprintf("asking again, for up to %d minutes: %v", int(patience.Minutes()), err))
		return nil
	}
	if long := now.Sub(f.away); long >= patience {
		return failure.Failedf("Gave up following step %s: it asked again for %s, and the log is not printed to its end. The step's last known state: %s. The last error:\n%v",
			f.id, duration(int64(long.Seconds())), stepState(f.step()), err)
	}
	return nil
}

// found ends an outage: the log and the state were both answered.
func (f *follower) found() {
	if f.away.IsZero() {
		return
	}
	stream.Note(f.call, noted, "answered again after "+duration(int64(operation.Now(f.call).Sub(f.away).Seconds())))
	f.away = time.Time{}
}

// stopped: a call that a person ended with Ctrl-C is no failure.
func stopped(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return nil
	}
	return err
}

// drain prints what the log has now.
func (f *follower) drain(ctx context.Context) error {
	for range mostPages {
		page, err := f.page(ctx, f.after)
		if err != nil {
			return err
		}
		if page.Text("source") == "STORED" {
			if f.stored {
				return nil
			}
			err := f.kept(ctx, page)
			f.stored = err == nil // else it is read again from its first page
			return err
		}
		f.show(lines(page.Text("text")))
		next := more(page, f.after)
		if at := page.Text("next"); at != "" {
			f.after = at
		}
		if next == "" {
			return nil
		}
	}
	return nil
}

func (f *follower) show(lines []string) {
	for _, line := range lines {
		if at := stamp(line); !at.IsZero() {
			f.last = at
		}
	}
	f.print(lines...)
	f.count += len(lines)
	f.recent = append(f.recent, lines...)
	f.recent = slices.Clone(f.recent[max(0, len(f.recent)-tailLines):])
}

// kept prints the lines of the kept log that were not printed before. It
// prints nothing when a page fails.
func (f *follower) kept(ctx context.Context, page *answer.Value) error {
	all := lines(page.Text("text"))
	for after, n := f.after, 1; n < mostPages; n++ {
		if after = more(page, after); after == "" {
			break
		}
		var err error
		if page, err = f.page(ctx, after); err != nil {
			return err
		}
		all = append(all, lines(page.Text("text"))...)
	}
	from := 0
	said := remainder
	switch {
	case f.count == 0:
		said = ""
	case !f.last.IsZero():
		from = slices.IndexFunc(all, func(line string) bool { return stamp(line).After(f.last) })
		if from < 0 {
			return nil
		}
	case f.count <= len(all) && slices.Equal(all[f.count-len(f.recent):f.count], f.recent):
		from = f.count
	default:
		if from = overlap(all, f.recent); from == 0 {
			said = "--- the container is gone; the log, as kept when the step ended (it may repeat lines above) ---"
		}
	}
	if from == len(all) {
		return nil
	}
	if said != "" {
		f.print(said)
	}
	f.print(all[from:]...)
	return nil
}

// overlap is how many lines of the kept log are the end of what was printed.
func overlap(all, recent []string) int {
	for n := 1; n <= len(all); n++ {
		same := min(n, len(recent))
		if slices.Equal(all[n-same:n], recent[len(recent)-same:]) {
			return n
		}
	}
	return 0
}

// stamp is the time a line begins with, else zero.
func stamp(line string) time.Time {
	first, _, _ := strings.Cut(line, " ")
	at, _ := time.Parse(time.RFC3339Nano, first)
	return at
}
