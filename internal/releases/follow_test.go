package releases

import (
	"fmt"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
)

// The step ends between a read of its state and one of its log, and its
// container is away for that one read alone (qits-5762).
func TestFollowWhenTheContainerComesBack(t *testing.T) {
	hurry(t)
	state := "GET " + theStep
	running, over := aStep+`,"state":"RUNNING"}}`, aStep+`,"state":"SUCCEEDED","exitCode":0,"finishedAt":"x","durationSeconds":3}}`
	const lease, stored = `{"source":"LEASE","text":%q,"next":%q}`, `{"source":"STORED","text":"a\nb\nc\nd\n"}`
	for name, c := range map[string]struct {
		answers []string
		want    string
	}{
		"for the last lines": {[]string{state, running, state, running, state, over, log, fmt.Sprintf(lease, "a\nb\n", "4"),
			log + "?after=4", stored, log + "?after=4", fmt.Sprintf(lease, "c\nd\n", "8")}, "a\nb\nc\nd\n"},
		"for all lines": {[]string{state, running, state, over, log, stored, log, fmt.Sprintf(lease, "a\nb\nc\nd\n", "8")}, "a\nb\nc\nd\n"},
		// The container is gone, and the step runs again: what was kept is no log of the new attempt.
		"for a new attempt": {[]string{state, aStep + `,"state":"RUNNING","attempt":1}}`, state, aStep + `,"state":"RUNNING","attempt":1}}`,
			state, aStep + `,"state":"RUNNING","attempt":2}}`, state, aStep + `,"state":"SUCCEEDED","attempt":2,"exitCode":0,"finishedAt":"x","durationSeconds":3}}`,
			log, fmt.Sprintf(lease, "a\nb", "3"), log, fmt.Sprintf(lease, "a\nb\nc\n", "6"), log + "?after=3", `{"source":"STORED","text":""}`, log + "?after=6", fmt.Sprintf(lease, "d\n", "8")},
			"a\nb\n--- step 7 is RUNNING #2 ---\na\nb\nc\nd\n"},
	} {
		out, errs, exit := world(t, c.answers...).Run("", followed)
		_, out, _ = strings.Cut(out, beginning)
		out, _, ended := strings.Cut(out, "--- step 7 ended")
		if out != c.want || !ended || exit != 0 || errs != "" {
			t.Errorf("%s: exit %d %s\n got %q\nwant %q", name, exit, errs, out, c.want)
		}
	}
}

// anyOrder is a step whose log is answered by its container, from the kept log
// or not at all, in any order. It knows the true log.
type anyOrder struct {
	*rand.Rand
	logs    []string // of each attempt
	attempt int      // from 0
	wrote   int      // bytes of this attempt's log
	over    bool
	asked   int
	sources strings.Builder // for the message of a failure
}

// service says that a line is for qits-release alone.
func service(line string) bool { return strings.HasPrefix(line, "qits-release-") }

func without(lines []string, drop func(string) bool) []string {
	return slices.DeleteFunc(slices.Clone(lines), drop)
}

func (a *anyOrder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.asked++
	log := a.logs[a.attempt]
	if a.IntN(3) == 0 {
		a.wrote = min(len(log), a.wrote+a.IntN(60))
	}
	last := a.attempt == len(a.logs)-1
	a.over = a.over || last && a.wrote == len(log) && a.IntN(3) == 0
	if a.asked > 1 && a.IntN(6) == 0 {
		a.sources.WriteString(" 503")
		away(w, 503)
		return
	}
	if r.URL.Path == theStep {
		// The next attempt begins when somebody sees it: a reader that is told
		// nothing of the state cannot know whose log it reads.
		if !last && a.wrote >= len(log)/2 && a.IntN(3) == 0 {
			a.attempt, a.wrote = a.attempt+1, 0
		}
		state := `,"state":"RUNNING"`
		if a.over {
			state = `,"state":"SUCCEEDED","exitCode":0,"finishedAt":"x","durationSeconds":3`
		}
		fmt.Fprintf(&a.sources, " state(%d,%v)", a.attempt+1, a.over)
		fmt.Fprintf(w, aStep+`%s,"attempt":%d}}`, state, a.attempt+1)
		return
	}
	after := r.URL.Query().Get("after")
	at, stored := strings.CutPrefix(after, "stored:")
	from, _ := strconv.Atoi(at)
	source, end := "LEASE", a.wrote
	if stored || a.IntN(4) == 0 {
		source = "STORED"
		if !stored {
			from = 0
		}
		// While the step runs, only an earlier attempt can have a kept log.
		log = ""
		if a.over {
			log = a.logs[a.attempt]
		} else if a.attempt > 0 {
			log = a.logs[a.attempt-1]
		}
		log = strings.Join(without(strings.SplitAfter(log, "\n"), service), "")
		end = len(log)
	}
	fmt.Fprintf(&a.sources, " %s(%s)", source, after)
	from = min(from, end)
	to := min(end, from+a.IntN(80)) // also an empty page with the same cursor
	page := map[string]any{"source": source, "text": log[from:to], "next": strconv.Itoa(to), "truncated": to < end}
	if source == "STORED" {
		if to == from {
			to = end
		}
		page["text"], page["truncated"], page["next"] = log[from:to], to < end, ""
		if to < end {
			page["next"] = "stored:" + strconv.Itoa(to)
		}
	} else if to == from && from < end && a.over {
		page["text"], page["truncated"], page["next"] = log[from:end], false, strconv.Itoa(end) // an ended log is answered to its end
	}
	fmt.Fprint(w, answer.Of(page).JSON())
}

// Whatever answers when, each line is printed once, and the command ends.
func TestFollowInAnyOrder(t *testing.T) {
	hurry(t)
	poll = 0
	for n := range uint64(400) {
		a := &anyOrder{Rand: rand.New(rand.NewPCG(5762, n))}
		words := []string{"", "", "ok", "ok", "x y", "2026-01-01T00:00:01Z INFO up", "qits-release-tests: 1", "qits-release-go-error: e"}
		for range 1 + a.IntN(4)/3 {
			var log strings.Builder
			for i := range a.IntN(60) {
				line := words[a.IntN(len(words))]
				if a.IntN(3) == 0 {
					line = fmt.Sprint("line ", i)
				}
				log.WriteString(line + "\n")
			}
			if a.IntN(3) == 0 {
				log.WriteString("no end")
			}
			a.logs = append(a.logs, log.String())
		}
		w := world(t)
		w.Config.Handler = a
		out, errs, exit := w.Run("", followed)
		_, out, _ = strings.Cut(out, beginning)
		out, isOver := strings.CutSuffix(out, "\n")
		got := strings.Split(out, "\n")
		if exit != 0 || !isOver || !strings.HasPrefix(got[len(got)-1], "--- step 7 ended: SUCCEEDED") {
			t.Fatalf("run %d: exit %d\n%s%s", n, exit, out, errs)
		}
		if strings.Contains(out, "may repeat") {
			t.Errorf("run %d: not sure of a whole log", n)
		}
		got = without(got, func(line string) bool { return strings.HasPrefix(line, "--- ") })
		// A line for the service whose end the container did not send any more.
		begun := func(line string) bool {
			return line != "" && !slices.Contains(words, line) && slices.ContainsFunc(forService, func(start string) bool {
				return strings.HasPrefix(start, line) || strings.HasPrefix(line, start)
			})
		}
		// Of the attempt before, what was read until it was gone.
		var first []string
		if len(a.logs) == 2 {
			for i, line := range got {
				if i >= len(lines(a.logs[0])) || !strings.HasPrefix(lines(a.logs[0])[i], line) {
					break
				}
				first = got[:i+1]
			}
		}
		whole := lines(a.logs[len(a.logs)-1])
		right := false
		for i := 0; i <= len(first) && !right; i++ {
			// The lines for the service may be missing: no kept log has them.
			right = slices.Equal(without(without(got[i:], begun), service), without(whole, service)) && within(without(got[i:], begun), whole)
		}
		if !right {
			t.Fatalf("run %d:%s\nlogs %q\n got %q", n, a.sources.String(), a.logs, got)
		}
	}
}

// within says that some are lines of all, in their order.
func within(some, all []string) bool {
	for _, line := range all {
		if len(some) > 0 && some[0] == line {
			some = some[1:]
		}
	}
	return len(some) == 0
}

// A kept log of more than 8 MiB has a gap, and one from long ago only its end.
func TestUnprintedOfAKeptLog(t *testing.T) {
	log := make([]string, 200)
	for i := range log {
		log[i] = fmt.Sprint("line ", i)
	}
	const gap = "… [qits-release: 80 lines cut here] …"
	cut := slices.Concat(log[:60], []string{gap}, log[140:])
	same := slices.Repeat([]string{"."}, 300_000)
	for name, c := range map[string]struct {
		all     []string
		printed []string
		from    int
		sure    bool
	}{
		"nothing printed":            {cut, nil, 0, true},
		"before the gap":             {cut, log[:50], 50, true},
		"up to the gap":              {cut, log[:60], 60, true},
		"in the gap":                 {cut, log[:100], 60, false},
		"just behind the gap":        {cut, log[:145], 60, false},
		"behind the gap":             {cut, log[:170], 91, true},
		"all of a log with a gap":    {cut, log, 121, true},
		"only the end":               {log[150:], log[:160], 10, true},
		"only the end, all printed":  {log[150:], log, 50, true},
		"shorter than what was read": {log[:20], log[:30], 20, true},
		"nothing in common":          {[]string{"x", "y"}, log[:3], 0, false},
		"one line all over":          {same, same[:200_000], 200_000, true},
		"one line, another before":   {same, append([]string{"a"}, same[:200_000]...), 200_000, true},
		"fewer than tailLines matching later in kept log": {log[:10], log[3:6], 6, true},
		"ANSI escapes in printed only":                    {[]string{"line 1", "line 2", "line 3"}, []string{"\x1b[32mline 1\x1b[0m", "\x1b[31mline 2\x1b[0m"}, 2, true},
		"ANSI escapes in kept log only":                   {[]string{"\x1b[32mline 1\x1b[0m", "\x1b[31mline 2\x1b[0m", "line 3"}, []string{"line 1", "line 2"}, 2, true},
	} {
		if from, sure := unprinted(c.all, marks(c.printed)); from != c.from || sure != c.sure {
			t.Errorf("%s: %d %v, want %d %v", name, from, sure, c.from, c.sure)
		}
	}
	for range 2000 { // against comparing at each place
		some := func() (out []uint64) {
			for range 1 + rand.IntN(12) {
				out = append(out, rand.Uint64N(2))
			}
			return out
		}
		log, printed := some(), some()
		for n, got := range endings(log, printed) {
			want := 0
			for want < min(n, len(printed)) && log[n-1-want] == printed[len(printed)-1-want] {
				want++
			}
			if got != want {
				t.Fatalf("%v %v at %d: %d, want %d", log, printed, n, got, want)
			}
		}
	}
}

// A page may end inside a line.
func TestFollowALineInParts(t *testing.T) {
	hurry(t)
	state := "GET " + theStep
	w := world(t, state, aStep+`,"state":"RUNNING"}}`, state, aStep+`,"state":"SUCCEEDED","exitCode":0,"finishedAt":"x","durationSeconds":3}}`,
		log, `{"source":"LEASE","text":"one\ntw","next":"6"}`, log+"?after=6", `{"source":"LEASE","text":"o\nthree","next":"13"}`)
	if out, errs, exit := w.Run("", followed); !strings.HasSuffix(out, beginning+"one\ntwo\nthree\n"+theEnd) || exit != 0 {
		t.Errorf("exit %d %s\n%s", exit, errs, out)
	}
}

// Partial live lines at the handoff to STORED: a live-only partial line is kept
// and flushed before the banner and remaining stored lines, and a CRLF-split
// line is not duplicated.
func TestFollowPartialLineAtKeptHandoff(t *testing.T) {
	hurry(t)
	const (
		state   = "GET " + theStep
		running = aStep + `,"state":"RUNNING"}}`
		over    = aStep + `,"state":"SUCCEEDED","exitCode":0,"finishedAt":"x","durationSeconds":3}}`
	)
	page := func(source, text, next string) string {
		return answer.Of(map[string]any{"source": source, "text": text, "next": next, "truncated": false}).JSON()
	}
	for name, c := range map[string]struct {
		live string
		kept string
		want string
	}{
		"live-only partial line kept before banner and remaining stored lines": {
			live: "one\nqits-release-tests: 1",
			kept: "one\ntwo\n",
			want: "one\nqits-release-tests: 1\n" + remainder + "\ntwo\n",
		},
		"live-only partial line kept when stored has no remaining lines": {
			live: "one\nqits-release-tests: 1",
			kept: "one\n",
			want: "one\nqits-release-tests: 1\n",
		},
		"CRLF-split live line not duplicated on stored handoff": {
			live: "one\r\ntwo\r",
			kept: "one\r\ntwo\r\nthree\r\n",
			want: "one\n" + remainder + "\ntwo\nthree\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := world(t,
				state, running,
				state, over,
				log, page("LEASE", c.live, "10"),
				log+"?after=10", page("STORED", c.kept, ""),
			)
			out, errs, exit := w.Run("", followed)
			_, out, _ = strings.Cut(out, beginning)
			out, _, ended := strings.Cut(out, "--- step 7 ended")
			if out != c.want || !ended || exit != 0 || errs != "" {
				t.Errorf("exit %d %s\n got %q\nwant %q", exit, errs, out, c.want)
			}
		})
	}
}

func TestKeptParts(t *testing.T) {
	const (
		hBuild1 = "--- build of the image app 1.0, command cmd-b1 ---"
		hPush1  = "--- push of the image app 1.0, command cmd-p1 ---"
		hBuild2 = "--- build of the image web 1.0, command cmd-b2 ---"
		hPush2  = "--- push of the image web 1.0, command cmd-p2 ---"
		hOwn    = "--- PUBLISH/publish artifacts: the step's own output ---"

		lineNone     = "qits-release: no output yet."
		lineAway     = "qits-release: the output cannot be read from qits-system now."
		lineWithheld = "qits-release: the output of this command is withheld: it was started with a secret and its step daemon restarted since, so it can no longer be masked. The command itself runs on."
		lineLost     = "qits-release: the rest of the output of cmd-b1, if there was any, could not be read."
		lineNothing  = "qits-release: this command wrote nothing."
	)
	manyOwn := make([]string, 25)
	for i := range manyOwn {
		manyOwn[i] = fmt.Sprintf("own %d", i+1)
	}
	bigBuild := make([]string, 80)
	for i := range bigBuild {
		bigBuild[i] = fmt.Sprintf("build line %d", i+1)
	}
	const gap = "… [qits-release: 30 lines cut here] …"
	cutBuild := slices.Concat([]string{hBuild1}, bigBuild[:20], []string{gap}, bigBuild[50:])

	equalMissed := func(a, b [][]string) bool {
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if !slices.Equal(a[i], b[i]) {
				return false
			}
		}
		return true
	}

	for name, c := range map[string]struct {
		all     []string
		printed []string
		missed  [][]string
		from    int
		sure    bool
	}{
		"ticket fake case with no output yet": {
			all:     []string{hPush1, "pushed", "digest", "", hOwn, "line 1", "line 2"},
			printed: []string{hPush1, lineNone, "pushed", "digest", "", hOwn, "line 1"},
			from:    6,
			sure:    true,
		},
		"live-only away line excluded": {
			all:     []string{hBuild1, "step 1", "", hOwn, "ok", "done"},
			printed: []string{hBuild1, lineAway, "step 1", "", hOwn, "ok"},
			from:    5,
			sure:    true,
		},
		"live-only withheld line excluded when nothing missed": {
			all:     []string{hBuild1, lineNothing, "", hOwn, "ok", "done"},
			printed: []string{hBuild1, lineWithheld, "", hOwn, "ok"},
			from:    5,
			sure:    true,
		},
		"live-only lost line excluded when nothing missed": {
			all:     []string{hBuild1, "step 1", "", hOwn, "ok", "done"},
			printed: []string{hBuild1, "step 1", lineLost, "", hOwn, "ok"},
			from:    5,
			sure:    true,
		},
		"kept qits-release lines still compared": {
			all:     []string{hBuild1, "qits-release: building on the node's shared builder", "built", "", hOwn, "ok", "done"},
			printed: []string{hBuild1, "qits-release: building on the node's shared builder", "built", "", hOwn, "ok"},
			from:    6,
			sure:    true,
		},
		"missed middle section with under 20 trailing lines": {
			all:     []string{hBuild1, "built", "", hPush1, "pushed", "digest", "", hOwn, "line 1", "line 2"},
			printed: []string{hBuild1, "built", "", hOwn, "line 1"},
			missed:  [][]string{{hPush1, "pushed", "digest"}},
			from:    9,
			sure:    true,
		},
		"missed middle section with 20+ trailing lines": {
			all:     slices.Concat([]string{hBuild1, "built", "", hPush1, "pushed", "digest", "", hOwn}, manyOwn),
			printed: slices.Concat([]string{hBuild1, "built", "", hOwn}, manyOwn[:22]),
			missed:  [][]string{{hPush1, "pushed", "digest"}},
			from:    8 + 22,
			sure:    true,
		},
		"missed earlier section when from reaches end": {
			all:     []string{hBuild1, "built", "", hPush1, "pushed", "", hOwn, "line 1", "line 2"},
			printed: []string{hBuild1, "built", "", hOwn, "line 1", "line 2"},
			missed:  [][]string{{hPush1, "pushed"}},
			from:    9,
			sure:    true,
		},
		"multiple missed sections": {
			all:     []string{hBuild1, "b1", "", hPush1, "p1", "", hBuild2, "b2", "", hPush2, "p2", "", hOwn, "o1", "o2"},
			printed: []string{hBuild1, "b1", "", hOwn, "o1"},
			missed:  [][]string{{hPush1, "p1"}, {hBuild2, "b2"}, {hPush2, "p2"}},
			from:    14,
			sure:    true,
		},
		"missed tail of earlier section after lost": {
			all:     []string{hBuild1, "b1", "b2", "b3", "", hPush1, "p1", "", hOwn, "o1", "o2"},
			printed: []string{hBuild1, "b1", lineLost, "", hPush1, "p1", "", hOwn, "o1"},
			missed:  [][]string{{hBuild1, "b2", "b3"}},
			from:    10,
			sure:    true,
		},
		"missed body of earlier section after withheld": {
			all:     []string{hBuild1, "secret-free line 1", "secret-free line 2", "", hOwn, "o1", "o2"},
			printed: []string{hBuild1, lineWithheld, "", hOwn, "o1"},
			missed:  [][]string{{hBuild1, "secret-free line 1", "secret-free line 2"}},
			from:    6,
			sure:    true,
		},
		"benign wrote-nothing placeholder after no output yet": {
			all:     []string{hBuild1, lineNothing, "", hOwn, "o1", "o2"},
			printed: []string{hBuild1, lineNone, "", hOwn, "o1"},
			from:    5,
			sure:    true,
		},
		"duplicate heading when first builder attempt was missed": {
			all:     []string{hBuild1, "local attempt", "", hBuild1, "qits-release: building on the node's shared builder", "ok", "", hOwn, "o1", "o2"},
			printed: []string{hBuild1, "qits-release: building on the node's shared builder", "ok", "", hOwn, "o1"},
			missed:  [][]string{{hBuild1, "local attempt"}},
			from:    9,
			sure:    true,
		},
		"late attach during own output": {
			all:     []string{hBuild1, "b1", "", hPush1, "p1", "", hOwn, "o1", "o2", "o3"},
			printed: []string{"o1", "o2"},
			missed:  [][]string{{hBuild1, "b1"}, {hPush1, "p1"}},
			from:    9,
			sure:    true,
		},
		"late attach during own output caught up to end": {
			all:     []string{hBuild1, "b1", "", hOwn, "o1", "o2"},
			printed: []string{"o1", "o2"},
			missed:  [][]string{{hBuild1, "b1"}},
			from:    6,
			sure:    true,
		},
		"late attach with empty own output falls back": {
			all:     []string{hBuild1, "b1", "", hOwn},
			printed: []string{"unrelated"},
			from:    0,
			sure:    false,
		},
		"normal publish log with cut gap in earlier image build": {
			all:     slices.Concat(cutBuild, []string{"", hOwn, "o1", "o2"}),
			printed: slices.Concat([]string{hBuild1}, bigBuild, []string{"", hOwn, "o1"}),
			from:    len(cutBuild) + 3,
			sure:    true,
		},
		"live stopped inside first section before later sections": {
			all:     []string{hBuild1, "b1", "b2", "", hPush1, "p1", "", hOwn, "o1"},
			printed: []string{hBuild1, "b1"},
			from:    2,
			sure:    true,
		},
		"single image section delegates to unprinted": {
			all:     []string{hBuild1, "b1", "b2", "b3"},
			printed: []string{hBuild1, lineNone, "b1"},
			from:    2,
			sure:    true,
		},
		"non-publish log with cut gap unchanged": {
			all:     slices.Concat(bigBuild[:20], []string{gap}, bigBuild[50:]),
			printed: bigBuild[:75],
			from:    46,
			sure:    true,
		},
		"tail-only kept log unchanged": {
			all:     bigBuild[50:],
			printed: bigBuild[:60],
			from:    10,
			sure:    true,
		},
	} {
		missed, from, sure := keptParts(c.all, marks(c.printed))
		if !equalMissed(missed, c.missed) || from != c.from || sure != c.sure {
			t.Errorf("%s:\n got missed=%q from=%d sure=%v\nwant missed=%q from=%d sure=%v",
				name, missed, from, sure, c.missed, c.from, c.sure)
		}
	}
}

func TestFollowPublishArtifactsKeptLog(t *testing.T) {
	hurry(t)
	const (
		state   = "GET " + theStep
		running = aStep + `,"state":"RUNNING"}}`
		over    = aStep + `,"state":"SUCCEEDED","exitCode":0,"finishedAt":"x","durationSeconds":3}}`
		earlier = "--- the container is gone; earlier in the kept log, not printed above ---"
		rest    = "--- the rest of the log, as kept when the step ended ---"

		hBuild1 = "--- build of the image app 1.0, command cmd-b1 ---"
		hPush1  = "--- push of the image app 1.0, command cmd-p1 ---"
		hBuild2 = "--- build of the image web 1.0, command cmd-b2 ---"
		hOwn    = "--- PUBLISH/publish artifacts: the step's own output ---"
	)
	page := func(source, text, next string) string {
		return answer.Of(map[string]any{"source": source, "text": text, "next": next, "truncated": false}).JSON()
	}
	join := func(ls ...string) string { return strings.Join(ls, "\n") + "\n" }

	manyOwn := make([]string, 24)
	for i := range manyOwn {
		manyOwn[i] = fmt.Sprintf("own %d", i+1)
	}

	for name, c := range map[string]struct {
		live string
		kept string
		want string
	}{
		"ticket fake case with no output yet": {
			live: join(hPush1, "qits-release: no output yet.", "pushed", "digest", "", hOwn, "line 1"),
			kept: join(hPush1, "pushed", "digest", "", hOwn, "line 1", "line 2"),
			want: join(hPush1, "qits-release: no output yet.", "pushed", "digest", "", hOwn, "line 1", remainder, "line 2"),
		},
		"all four live-only status lines without repetition": {
			live: join(
				hBuild1, "qits-release: no output yet.", "qits-release: the output cannot be read from qits-system now.", "b1",
				"qits-release: the rest of the output of cmd-b1, if there was any, could not be read.", "",
				hPush1, "qits-release: the output of this command is withheld: secret", "",
				hOwn, "o1",
			),
			kept: join(
				hBuild1, "b1", "",
				hPush1, "qits-release: this command wrote nothing.", "",
				hOwn, "o1", "o2",
			),
			want: join(
				hBuild1, "qits-release: no output yet.", "qits-release: the output cannot be read from qits-system now.", "b1",
				"qits-release: the rest of the output of cmd-b1, if there was any, could not be read.", "",
				hPush1, "qits-release: the output of this command is withheld: secret", "",
				hOwn, "o1",
				remainder, "o2",
			),
		},
		"missed middle image section with under 20 trailing lines": {
			live: join(hBuild1, "built", "", hOwn, "line 1"),
			kept: join(hBuild1, "built", "", hPush1, "pushed", "digest", "", hOwn, "line 1", "line 2"),
			want: join(hBuild1, "built", "", hOwn, "line 1", earlier, hPush1, "pushed", "digest", rest, "line 2"),
		},
		"missed middle image section with 20+ trailing lines": {
			live: join(append([]string{hBuild1, "built", "", hOwn}, manyOwn[:22]...)...),
			kept: join(append([]string{hBuild1, "built", "", hPush1, "pushed", "", hOwn}, manyOwn...)...),
			want: join(slices.Concat(
				[]string{hBuild1, "built", "", hOwn}, manyOwn[:22],
				[]string{earlier, hPush1, "pushed", rest}, manyOwn[22:],
			)...),
		},
		"missed earlier section with no trailing lines left": {
			live: join(hBuild1, "built", "", hOwn, "line 1", "line 2"),
			kept: join(hBuild1, "built", "", hPush1, "pushed", "", hOwn, "line 1", "line 2"),
			want: join(hBuild1, "built", "", hOwn, "line 1", "line 2", earlier, hPush1, "pushed"),
		},
		"multiple missed sections separated by blank line": {
			live: join(hBuild1, "b1", "", hOwn, "o1"),
			kept: join(hBuild1, "b1", "", hPush1, "p1", "", hBuild2, "b2", "", hOwn, "o1", "o2"),
			want: join(hBuild1, "b1", "", hOwn, "o1", earlier, hPush1, "p1", "", hBuild2, "b2", rest, "o2"),
		},
		"late attach during own output": {
			live: join("o1", "o2"),
			kept: join(hBuild1, "b1", "", hPush1, "p1", "", hOwn, "o1", "o2", "o3"),
			want: join("o1", "o2", earlier, hBuild1, "b1", "", hPush1, "p1", rest, "o3"),
		},
		"missed tail of earlier image section": {
			live: join(hBuild1, "b1", "qits-release: the rest of the output of cmd-b1, if there was any, could not be read.", "", hOwn, "o1"),
			kept: join(hBuild1, "b1", "b2", "b3", "", hOwn, "o1", "o2"),
			want: join(hBuild1, "b1", "qits-release: the rest of the output of cmd-b1, if there was any, could not be read.", "", hOwn, "o1",
				earlier, hBuild1, "b2", "b3", rest, "o2"),
		},
	} {
		w := world(t,
			state, running,
			state, over,
			log, page("LEASE", c.live, "10"),
			log+"?after=10", page("STORED", c.kept, ""),
		)
		out, errs, exit := w.Run("", followed)
		_, out, _ = strings.Cut(out, beginning)
		out, _, ended := strings.Cut(out, "--- step 7 ended")
		if out != c.want || !ended || exit != 0 || errs != "" {
			t.Errorf("%s: exit %d %s\n got:\n%s\nwant:\n%s", name, exit, errs, out, c.want)
		}
	}
}
