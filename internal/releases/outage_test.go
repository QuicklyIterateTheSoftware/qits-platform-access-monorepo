package releases

import (
	"fmt"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
)

const (
	followed  = "release-request step 7 --follow --project qits"
	theStep   = inP + "/steps/7"
	beginning = "--- following the log of step 7; Ctrl-C stops ---\n"
	silence   = 100 * time.Millisecond // of an answer
	theEnd    = "--- step 7 ended: SUCCEEDED, exit 0, took 3s ---\n"
)

// aRun is a step that writes its log while it is read: each answer about its
// state finds more lines. After the last of them the step has ended, and only
// the kept log is left. A page has two lines.
type aRun struct {
	whole  []string // the log
	grows  int      // lines from one state to the next; 0: it had ended at the start
	states int      // that were told
	asked  []string // of the step, without the server's name
	// fails answers in place of the step when it is true. n counts the requests from 0.
	fails func(n int, w http.ResponseWriter, r *http.Request) bool
}

func (a *aRun) written() (lines int, over bool) {
	lines = a.states * a.grows
	return min(lines, len(a.whole)), a.grows == 0 || lines >= len(a.whole)
}

func (a *aRun) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.asked = append(a.asked, r.URL.RequestURI())
	if a.fails != nil && a.fails(len(a.asked)-1, w, r) {
		return
	}
	if r.URL.Path == theStep {
		a.states++
		if _, over := a.written(); over {
			fmt.Fprint(w, aStep+`,"state":"SUCCEEDED","exitCode":0,"finishedAt":"x","durationSeconds":3}}`)
			return
		}
		fmt.Fprint(w, aStep+`,"state":"RUNNING"}}`)
		return
	}
	lines, over := a.written()
	source, cursor := "LIVE", "c"
	if over {
		source, cursor, lines = "STORED", "s", len(a.whole)
	}
	from := 0
	if at, mine := strings.CutPrefix(r.URL.Query().Get("after"), cursor); mine {
		from, _ = strconv.Atoi(at)
	}
	to := min(from+2, lines)
	text := ""
	for _, line := range a.whole[from:to] {
		text += line + "\n"
	}
	fmt.Fprint(w, answer.Of(map[string]any{"text": text, "source": source, "next": cursor + strconv.Itoa(to), "truncated": to < lines}).JSON())
}

func (a *aRun) world(t *testing.T) *clitest.World {
	w := world(t)
	w.Config.Handler = a
	w.Silence = silence
	return w
}

// away answers as a service that is not there.
func away(w http.ResponseWriter, status int) {
	w.WriteHeader(status)
	fmt.Fprint(w, `{"message":"The step's log cannot be read from qits-system now; ask again shortly.","code":"LOG_UNAVAILABLE"}`)
}

var failures = map[string]func(http.ResponseWriter){
	"503": func(w http.ResponseWriter) { away(w, 503) },
	"500": func(w http.ResponseWriter) { away(w, 500) },
	"an answer cut short": func(w http.ResponseWriter) {
		w.Header().Set("Content-Length", "1000")
		fmt.Fprint(w, `{"text":"half a li`)
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	},
	"an answer that stops": func(w http.ResponseWriter) {
		w.Header().Set("Content-Length", "1000")
		fmt.Fprint(w, `{"text":"half a li`)
		w.(http.Flusher).Flush()
		time.Sleep(4 * silence) // the connection stays open
	},
	"a broken connection": func(http.ResponseWriter) { panic(http.ErrAbortHandler) },
}

var notes = regexp.MustCompile(`^\S+ qits release-request step: asking again, for up to 5 minutes: .+\n\S+ qits release-request step: answered again after \S+\n$`)

// Whichever requests fail, stdout has the whole log, to the byte.
func TestFollowThroughAnOutage(t *testing.T) {
	hurry(t)
	stamped, plain := []string{}, []string{}
	for i := range 23 {
		stamped = append(stamped, fmt.Sprintf("2026-01-01T00:00:%02dZ line %d", i, i))
		plain = append(plain, fmt.Sprintf("line %d", i))
	}
	for name, c := range map[string]struct {
		whole []string
		grows int
		live  int // lines that the container still sent
	}{
		"with time stamps":    {stamped, 5, 20},
		"without time stamps": {plain, 5, 20},
		"it had ended":        {stamped, 0, 0},
	} {
		want := strings.Join(c.whole, "\n") + "\n" + theEnd
		if c.live > 0 {
			want = strings.Join(c.whole[:c.live], "\n") + "\n" + remainder + "\n" + strings.Join(c.whole[c.live:], "\n") + "\n" + theEnd
		}
		follow := func(a *aRun) (string, string, int) {
			a.whole, a.grows = c.whole, c.grows
			out, errs, exit := a.world(t).Run("", followed)
			_, out, _ = strings.Cut(out, beginning)
			return out, errs, exit
		}
		calm := &aRun{}
		if out, errs, exit := follow(calm); out != want || errs != "" || exit != 0 {
			t.Fatalf("%s: exit %d %s\n got %q\nwant %q", name, exit, errs, out, want)
		}
		for kind, fail := range failures {
			for _, times := range []int{1, 4} {
				if times > 1 && kind == "an answer that stops" {
					continue // it takes long; TestFollowGivesUpOnAnswersThatStop has several
				}
				for first := 1; first < len(calm.asked); first++ { // 0 is before the following
					a := &aRun{fails: func(n int, w http.ResponseWriter, _ *http.Request) bool {
						if n < first || n >= first+times {
							return false
						}
						fail(w)
						return true
					}}
					out, errs, exit := follow(a)
					at := fmt.Sprintf("%s, %s, %d times from request %d (%s)", name, kind, times, first, calm.asked[first])
					// When live pages fail, the container may be gone sooner, and the
					// line that says so comes sooner. The log itself is the same.
					said := remainder + "\n"
					same := out == want || strings.Contains(calm.asked[first], "/log") && !strings.Contains(calm.asked[first], "after=s") &&
						strings.Replace(out, said, "", 1) == strings.Replace(want, said, "", 1)
					if !same || exit != 0 {
						t.Errorf("%s: exit %d %s\n got %q\nwant %q", at, exit, errs, out, want)
					}
					// The HTTP client itself asks again when a connection breaks between two answers.
					if (kind != "a broken connection" || errs != "") && !notes.MatchString(errs) {
						t.Errorf("%s: stderr %q", at, errs)
					}
					sameCursor(t, at, a.asked, first)
				}
			}
		}
	}
}

// sameCursor: after the failed request the log is asked for from where it was
// printed to. The pages of the kept log are printed together, so from its first.
func sameCursor(t *testing.T, at string, asked []string, failed int) {
	t.Helper()
	isLog := func(uri string) bool { return strings.Contains(uri, "/log") }
	if failed+1 >= len(asked) || !isLog(asked[failed]) {
		return
	}
	from := failed
	for strings.Contains(asked[from], "after=s") {
		from--
	}
	next := slices.IndexFunc(asked[failed+1:], isLog)
	if next < 0 || asked[failed+1+next] != asked[from] {
		t.Errorf("%s: after %s it asked %q, want %s", at, asked[failed], asked[failed+1:], asked[from])
	}
}

// Only the state is away: the log goes on. Only the log is away: the end of
// the step is noticed, and said after the log.
func TestFollowWithOneOfTwoAway(t *testing.T) {
	hurry(t)
	whole := []string{"a", "b", "c", "d"}
	a := &aRun{whole: whole, grows: 3}
	a.fails = func(n int, w http.ResponseWriter, r *http.Request) bool {
		if n > 0 && n < 9 && r.URL.Path == theStep {
			away(w, 503)
			return true
		}
		return false
	}
	out, errs, exit := a.world(t).Run("", followed)
	if _, out, _ = strings.Cut(out, beginning); out != "a\nb\nc\n"+remainder+"\nd\n"+theEnd || exit != 0 || !notes.MatchString(errs) {
		t.Errorf("the state: exit %d %q\n%s", exit, out, errs)
	}
	logs := 0
	for _, uri := range a.asked[1:min(9, len(a.asked))] {
		if strings.Contains(uri, "/log") {
			logs++
		}
	}
	if logs < 4 {
		t.Errorf("the log did not go on: %q", a.asked)
	}

	a = &aRun{whole: whole, grows: 3}
	a.fails = func(n int, w http.ResponseWriter, r *http.Request) bool {
		if n < 12 && r.URL.Path != theStep {
			away(w, 503)
			return true
		}
		return false
	}
	out, errs, exit = a.world(t).Run("", followed)
	if _, out, _ = strings.Cut(out, beginning); out != "a\nb\nc\nd\n"+theEnd || exit != 0 || !notes.MatchString(errs) || a.states != 2 {
		t.Errorf("the log: exit %d %q %d states\n%s", exit, out, a.states, errs)
	}
}

// These errors do not pass: nothing is asked again, in an outage neither.
func TestFollowEndsAtAFinalError(t *testing.T) {
	hurry(t)
	for _, status := range []int{400, 401, 403, 404, 410, 429} {
		for _, last := range []int{1, 2, 3} { // the log, the state, the log
			for _, before := range []bool{false, true} {
				a := &aRun{whole: []string{"a", "b", "c", "d", "e"}, grows: 2}
				a.fails = func(n int, w http.ResponseWriter, _ *http.Request) bool {
					switch {
					case n >= last:
						away(w, status)
					case before && n == last-1 && n > 0:
						away(w, 503)
					default:
						return false
					}
					return true
				}
				out, errs, exit := a.world(t).Run("", followed)
				if exit != 1 || len(a.asked) != last+1 || !strings.Contains(errs, fmt.Sprint("HTTP ", status)) || strings.Contains(out, "ended:") ||
					strings.Contains(errs, "asking again") != (before && last > 1) {
					t.Errorf("%d at request %d, in an outage %v: exit %d, asked %q\n%s%s", status, last, before, exit, a.asked, out, errs)
				}
			}
		}
	}
}

// Each request takes a minute here.
func TestFollowGivesUp(t *testing.T) {
	hurry(t)
	slow := func(a *aRun) *clitest.World {
		w := a.world(t)
		begin := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		w.Now = func() time.Time { return begin.Add(time.Duration(len(a.asked)) * time.Minute) }
		return w
	}
	for name, c := range map[string]struct {
		grows   int
		from    int // the first request that fails
		state   string
		asked   int
		printed string
	}{
		"while it runs":    {2, 1, "RUNNING", 7, ""},
		"after some lines": {2, 3, "RUNNING", 9, "a\nb\n"},
		"it had ended":     {0, 1, "SUCCEEDED", 7, ""},
		"in the kept log":  {0, 2, "SUCCEEDED", 8, ""},
	} {
		a := &aRun{whole: []string{"a", "b", "c", "d", "e"}, grows: c.grows, fails: func(n int, w http.ResponseWriter, _ *http.Request) bool {
			if n < c.from {
				return false
			}
			away(w, 503)
			return true
		}}
		out, errs, exit := slow(a).Run("", followed)
		_, out, _ = strings.Cut(out, beginning)
		if exit != 1 || out != c.printed || strings.Count(errs, "asking again") != 1 || strings.Contains(errs, "answered again") {
			t.Errorf("%s: exit %d %q\n%s", name, exit, out, errs)
		}
		if len(a.asked) != c.asked {
			t.Errorf("%s: %d requests, want %d", name, len(a.asked), c.asked)
		}
		_, last, _ := strings.Cut(errs, "\n") // below the note
		for _, want := range []string{"Gave up following step 7", "for 5m00s", "last known state: " + c.state, "HTTP 503: The step's log cannot be read"} {
			if !strings.Contains(last, want) {
				t.Errorf("%s: no %q in\n%s", name, want, errs)
			}
		}
	}

	// Two outages of four minutes each, one good round between them.
	a := &aRun{whole: []string{"a", "b", "c", "d", "e", "f", "g"}, grows: 2, fails: func(n int, w http.ResponseWriter, _ *http.Request) bool {
		if n >= 1 && n < 5 || n >= 8 && n < 12 {
			away(w, 503)
			return true
		}
		return false
	}}
	out, errs, exit := slow(a).Run("", followed)
	if exit != 0 || !strings.HasSuffix(out, theEnd) || strings.Count(errs, "asking again") != 2 || strings.Count(errs, "answered again") != 2 {
		t.Errorf("two outages: exit %d %q\n%s%s", exit, a.asked, out, errs)
	}
}

func TestFollowIsStoppedInAnOutage(t *testing.T) {
	hurry(t)
	for name, wait := range map[string]time.Duration{"in a request": time.Millisecond, "between two": time.Minute} {
		poll = wait
		a := &aRun{whole: []string{"a", "b"}, grows: 1}
		a.fails = func(n int, w http.ResponseWriter, r *http.Request) bool {
			if n == 0 {
				return false
			}
			if wait == time.Minute { // the answer is there before the signal
				away(w, 503)
				w.(http.Flusher).Flush()
				time.AfterFunc(50*time.Millisecond, func() { _ = syscall.Kill(os.Getpid(), syscall.SIGINT) })
				return true
			}
			if n == 3 {
				_ = syscall.Kill(os.Getpid(), syscall.SIGINT)
				<-r.Context().Done()
				return true
			}
			away(w, 503)
			return true
		}
		begun := time.Now()
		out, errs, exit := a.world(t).Run("", followed)
		if exit != 0 || strings.Count(errs, "\n") != 1 || !strings.Contains(errs, "asking again") || strings.Contains(out, "ended:") || time.Since(begun) > 30*time.Second {
			t.Errorf("%s: exit %d\n%s%s", name, exit, out, errs)
		}
	}
}

// The request that Ctrl-C breaks off is no outage.
func TestFollowIsStoppedInARequest(t *testing.T) {
	hurry(t)
	for last := 1; last < 4; last++ {
		a := &aRun{whole: []string{"a", "b", "c", "d"}, grows: 1}
		a.fails = func(n int, _ http.ResponseWriter, r *http.Request) bool {
			if n == last {
				_ = syscall.Kill(os.Getpid(), syscall.SIGINT)
				<-r.Context().Done()
			}
			return n == last
		}
		if out, errs, exit := a.world(t).Run("", followed); exit != 0 || errs != "" || strings.Contains(out, "ended:") {
			t.Errorf("in request %d: exit %d\n%s%s", last, exit, out, errs)
		}
	}
}

// An answer that stops in the middle, each time: it asks again, and gives up.
func TestFollowGivesUpOnAnswersThatStop(t *testing.T) {
	hurry(t)
	a := &aRun{whole: []string{"a", "b", "c"}, grows: 2, fails: func(n int, w http.ResponseWriter, _ *http.Request) bool {
		if n > 0 {
			failures["an answer that stops"](w)
		}
		return n > 0
	}}
	patience = 5 * silence
	begun := time.Now()
	_, errs, exit := a.world(t).Run("", followed)
	if took := time.Since(begun); exit != 1 || len(a.asked) < 4 || took < patience || took > 10*time.Second {
		t.Errorf("exit %d, %d requests in %s\n%s", exit, len(a.asked), took, errs)
	}
	for _, want := range []string{"asking again", "Gave up following step 7", "ended early: nothing more came for 100ms"} {
		if !strings.Contains(errs, want) {
			t.Errorf("no %q in\n%s", want, errs)
		}
	}
}

// An unterminated line is flushed when follow stops early (Ctrl-C, give-up, or final error).
func TestFollowFlushesPartialLineOnEarlyExit(t *testing.T) {
	hurry(t)
	page := answer.Of(map[string]any{"source": "LIVE", "text": "one\npartial", "next": "11", "truncated": false}).JSON()
	for name, c := range map[string]struct {
		wantExit int
		stop     func(n int, w http.ResponseWriter, r *http.Request) bool
	}{
		"Ctrl-C": {
			wantExit: 0,
			stop: func(n int, _ http.ResponseWriter, r *http.Request) bool {
				if n == 2 {
					_ = syscall.Kill(os.Getpid(), syscall.SIGINT)
					<-r.Context().Done()
					return true
				}
				return false
			},
		},
		"give-up": {
			wantExit: 1,
			stop: func(n int, w http.ResponseWriter, _ *http.Request) bool {
				if n >= 2 {
					away(w, 503)
					return true
				}
				return false
			},
		},
		"final error": {
			wantExit: 1,
			stop: func(n int, w http.ResponseWriter, _ *http.Request) bool {
				if n == 2 {
					away(w, 404)
					return true
				}
				return false
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			asked := 0
			w := world(t)
			w.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := asked
				asked++
				if c.stop(n, w, r) {
					return
				}
				if r.URL.Path == theStep {
					fmt.Fprint(w, aStep+`,"state":"RUNNING"}}`)
					return
				}
				fmt.Fprint(w, page)
			})
			begin := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
			w.Now = func() time.Time { return begin.Add(time.Duration(asked) * time.Minute) }
			out, errs, exit := w.Run("", followed)
			_, out, _ = strings.Cut(out, beginning)
			if exit != c.wantExit || out != "one\npartial\n" || strings.Contains(out, "ended:") {
				t.Errorf("exit %d (want %d)\n got %q\nwant %q\nerrs:\n%s", exit, c.wantExit, out, "one\npartial\n", errs)
			}
		})
	}
}
