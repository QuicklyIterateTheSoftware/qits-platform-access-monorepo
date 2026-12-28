package releases

import (
	"context"
	"fmt"
	"hash/maphash"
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

// logLines hands over whole lines of the step's log, joining any that a page
// boundary split.
func (r *run) logLines(ctx context.Context, take func([]string)) (source string, cut bool, err error) {
	var part strings.Builder
	source, cut, err = r.log(ctx, func(text string) {
		end := strings.LastIndexByte(text, '\n') + 1
		if end == 0 {
			part.WriteString(text)
			return
		}
		whole := text[:end]
		if part.Len() > 0 {
			part.WriteString(whole)
			whole = part.String()
			part.Reset()
		}
		part.WriteString(text[end:])
		take(lines(whole))
	})
	if part.Len() > 0 {
		take(lines(part.String()))
	}
	return source, cut, err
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
	source, cut, err := r.logLines(ctx, func(batch []string) {
		any = any || len(batch) > 0
		r.print(batch...)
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
	_, _, err := r.logLines(ctx, func(batch []string) {
		tail = append(tail, batch...)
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
// its container; after the end from there too, or from the log that was kept,
// which begins again and may lack lines.
type follower struct {
	*run
	attempt int64 // whose log it is: each attempt of the step writes its own
	after   string
	part    string    // the log's last line so far, while its end is missing
	printed []uint64  // the lines of the log that were printed, see marks
	away    time.Time // when the outage began; zero for none
}

func follow(ctx context.Context, r *run) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	f := &follower{run: r, attempt: r.step().Int("attempt")}
	defer f.flush()
	r.print("", "--- following the log of step "+r.id+"; Ctrl-C stops ---")
	state, count := stepState(r.step()), tests(r.step())
	known := true // the step's state was answered in this round
	for {
		over := ended(r.step()) // asked before the log, so that none is missed
		err := f.drain(ctx, over)
		if err != nil {
			if err := f.lost(ctx, err); err != nil {
				return stopped(ctx, err)
			}
		} else if known {
			f.found()
		}
		if over && err == nil {
			f.flush()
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
		if now := r.step().Int("attempt"); now != f.attempt {
			// The cursor and the lines are of a log that is gone.
			f.flush()
			f.attempt, f.after, f.printed = now, "", nil
		}
		if now := stepState(r.step()); now != state && !ended(r.step()) {
			r.print(fmt.Sprintf("--- step %s is %s%s ---", r.id, now, about("", " on ", r.step().Text("targetName"))))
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

// drain prints what the log has now. over: the step is known to have ended.
func (f *follower) drain(ctx context.Context, over bool) error {
	for range mostPages {
		page, err := f.page(ctx, f.after)
		if err != nil {
			return err
		}
		if page.Text("source") == "STORED" {
			// Before the end is known, the kept log may be an earlier attempt's,
			// and the container may answer again, from the same cursor. So it is
			// read only as the last of all.
			if !over {
				return nil
			}
			return f.kept(ctx, page)
		}
		f.show(page.Text("text"))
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

// show prints the whole lines of the log's next text. A page of the container
// may end inside a line.
func (f *follower) show(text string) {
	text = f.part + text
	end := strings.LastIndexByte(text, '\n') + 1
	f.part = text[end:]
	whole := lines(text[:end])
	f.print(whole...)
	f.printed = append(f.printed, marks(whole)...)
}

// flush prints a last line that has no end.
func (f *follower) flush() {
	if f.part != "" {
		f.show("\n")
	}
}

// kept prints the lines of the kept log that were not printed before. It
// prints nothing when a page fails.
func (f *follower) kept(ctx context.Context, page *answer.Value) error {
	text := page.Text("text")
	for after, n := f.after, 1; n < mostPages; n++ {
		if after = more(page, after); after == "" {
			break
		}
		var err error
		if page, err = f.page(ctx, after); err != nil {
			return err
		}
		text += page.Text("text")
	}
	all := lines(text)
	hadPrinted := len(f.printed) > 0
	missed, from, sure := keptParts(all, f.printed)
	if from < len(all) && strings.HasPrefix(all[from], strings.TrimSuffix(f.part, "\r")) {
		f.part = "" // the kept log has the whole line
	}
	f.flush()
	if len(missed) == 0 && from == len(all) {
		return nil
	}
	if len(missed) > 0 {
		f.print("--- the container is gone; earlier in the kept log, not printed above ---")
		for i, sec := range missed {
			if i > 0 {
				f.print("")
			}
			f.print(sec...)
		}
		if from < len(all) {
			said := "--- the rest of the log, as kept when the step ended ---"
			if !sure {
				said = "--- the rest of the log, as kept when the step ended (it may repeat lines above) ---"
			}
			f.print(said)
			f.print(all[from:]...)
		}
		return nil
	}
	said := remainder
	switch {
	case !hadPrinted:
		said = ""
	case !sure:
		said = "--- the container is gone; the log, as kept when the step ended (it may repeat lines above) ---"
	}
	if said != "" {
		f.print(said)
	}
	f.print(all[from:]...)
	return nil
}

// forService start the lines that only a live log has and no kept log carries:
// marker lines qits-release strips when storing a log, and status lines it
// synthesizes while reading an image build's live log.
var forService = []string{
	"qits-release-tests: ",
	"qits-release-go-error: ",
	"qits-release: no output yet.",
	"qits-release: the output cannot be read from qits-system now.",
	"qits-release: the output of this command is withheld:",
	"qits-release: the rest of the output of ",
}

var seed = maphash.MakeSeed()

// marks stand for the lines of a log, so that a long one need not be held.
// Lines that no kept log has are left out.
func marks(lines []string) (out []uint64) {
	for _, line := range lines {
		if !slices.ContainsFunc(forService, func(start string) bool { return strings.HasPrefix(line, start) }) {
			out = append(out, maphash.String(seed, clean(line)))
		}
	}
	return out
}

func hashes(all []string) []uint64 {
	log := make([]uint64, len(all))
	for i, line := range all {
		log[i] = maphash.String(seed, clean(line))
	}
	return log
}

// imageHeading says whether line starts an image build or push section of a
// publish artifacts step's log.
func imageHeading(line string) bool {
	return (strings.HasPrefix(line, "--- build of the image ") || strings.HasPrefix(line, "--- push of the image ")) &&
		strings.Contains(line, ", command ") && strings.HasSuffix(line, " ---")
}

// sectionHeading says whether line starts any section of a publish artifacts
// step's log (an image command, or the step's own output).
func sectionHeading(line string) bool {
	return imageHeading(line) || (strings.HasPrefix(line, "--- ") && strings.HasSuffix(line, ": the step's own output ---"))
}

// keptParts finds what of the kept log was not printed yet. For a multi-section
// publish artifacts log it matches section by section so an earlier image
// command missed between live reads is returned in missed while from continues
// from the last matched section without repeating it. All other logs delegate
// to unprinted.
func keptParts(all []string, printed []uint64) (missed [][]string, from int, sure bool) {
	if len(printed) == 0 || len(all) == 0 || !imageHeading(all[0]) {
		from, sure = unprinted(all, printed)
		return nil, from, sure
	}
	type section struct{ start, end int }
	var secs []section
	for i, line := range all {
		if sectionHeading(line) {
			if n := len(secs); n > 0 {
				end := i
				if end > secs[n-1].start+1 && all[end-1] == "" {
					end--
				}
				secs[n-1].end = end
			}
			secs = append(secs, section{start: i})
		}
	}
	secs[len(secs)-1].end = len(all)
	if len(secs) < 2 {
		from, sure = unprinted(all, printed)
		return nil, from, sure
	}

	log := hashes(all)
	if len(printed) <= len(log) && slices.Equal(log[:len(printed)], printed) {
		return nil, len(printed), true
	}

	bodyMatches := func(s section, pIdx int) bool {
		return s.start+1 < s.end && pIdx+1 < len(printed) && log[s.start+1] == printed[pIdx+1]
	}

	matchPos := make([]int, len(secs))
	for i := range matchPos {
		matchPos[i] = -1
	}
	pos, last := 0, -1
	for k, s := range secs {
		h := log[s.start]
		rel := slices.Index(printed[pos:], h)
		if rel < 0 {
			continue
		}
		pIdx := pos + rel
		// When a build moves to or from the shared builder under the same
		// command, two sections share a heading. If this section's first body
		// line does not match what follows in printed while a later section
		// with the same heading does, leave this one unmatched.
		if !bodyMatches(s, pIdx) {
			later := false
			for j := k + 1; j < len(secs); j++ {
				if log[secs[j].start] == h && bodyMatches(secs[j], pIdx) {
					later = true
					break
				}
			}
			if later {
				continue
			}
		}
		matchPos[k] = pIdx
		pos = pIdx + 1
		last = k
	}

	if last < 0 {
		// Late attach during the step's own output: live omitted its heading.
		own := secs[len(secs)-1]
		if !imageHeading(all[own.start]) && own.start+1 < own.end {
			if subFrom, subSure := unprintedHashes(log[own.start+1:own.end], printed); subSure {
				for _, s := range secs[:len(secs)-1] {
					missed = append(missed, all[s.start:s.end])
				}
				return missed, own.start + 1 + subFrom, true
			}
		}
		from, sure = unprintedHashes(log, printed)
		return nil, from, sure
	}

	blank := maphash.String(seed, "")
	for k := 0; k < last; k++ {
		s := secs[k]
		if matchPos[k] < 0 {
			missed = append(missed, all[s.start:s.end])
			continue
		}
		next := k + 1
		for matchPos[next] < 0 {
			next++
		}
		pEnd := matchPos[next]
		if pEnd > matchPos[k]+1 && printed[pEnd-1] == blank {
			pEnd--
		}
		secLines := all[s.start:s.end]
		subFrom, _ := unprintedHashes(log[s.start:s.end], printed[matchPos[k]:pEnd])
		if subFrom < len(secLines) {
			if subFrom == 1 && len(secLines) == 2 && secLines[1] == "qits-release: this command wrote nothing." {
				continue
			}
			missed = append(missed, slices.Concat(secLines[:1], secLines[subFrom:]))
		}
	}

	s := secs[last]
	subFrom, sure := unprintedHashes(log[s.start:s.end], printed[matchPos[last]:])
	return missed, s.start + subFrom, sure
}

// unprinted is where the lines of the kept log begin that were not printed. A kept
// log has all lines, or its beginning and its end with a gap between them, or
// only its end. Not sure: the last line printed was not found in it, as when it
// fell into the gap; then only the beginning that both share is left out.
func unprinted(all []string, printed []uint64) (from int, sure bool) {
	return unprintedHashes(hashes(all), printed)
}

func unprintedHashes(log, printed []uint64) (from int, sure bool) {
	shared := 0
	for shared < min(len(log), len(printed)) && log[shared] == printed[shared] {
		shared++
	}
	if shared == len(printed) || shared == len(log) {
		return shared, true
	}
	// The place before which the most lines are the last ones printed.
	best := 0
	for i, same := range endings(log, printed) {
		if same > best && (same == i || same == len(printed) || same >= tailLines) {
			from, best = i, same
		}
	}
	if from <= shared {
		return shared, false
	}
	return from, true
}

// endings tells for each n how many lines at the end of log[:n] are the end of
// printed. It is the Z algorithm, from the end to the beginning: logs are long
// and may repeat one line, so comparing at each place would take too long.
func endings(log, printed []uint64) []int {
	both := slices.Concat(log, printed)
	last := len(both) - 1
	same := make([]int, len(both)) // for the lines up to and with i
	out := make([]int, len(log)+1)
	for i, left, right := last-1, last, last; i >= 0; i-- { // both[left+1:right+1] is an end of printed
		n := 0
		if i > left {
			n = min(i-left, same[last-(right-i)])
		}
		for n <= i && n < len(printed) && both[i-n] == both[last-n] {
			n++
		}
		same[i] = n
		if i-n < left {
			left, right = i-n, i
		}
		if i < len(log) {
			out[i+1] = n
		}
	}
	return out
}
