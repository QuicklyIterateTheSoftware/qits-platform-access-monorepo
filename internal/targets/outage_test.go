package targets

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/commandtest"
)

const (
	signIns = path + "/sign-ins"
	s1      = signIns + "/s1"
	all     = "/system/api/targets"
	lost    = "qits-system loses its sign-ins when it restarts"
)

// hidden is what the browser showed. No message may have it.
const hidden = "c0de"

func signInState(state string) string {
	return `{"signInId":"s1","state":"` + state + `","url":"https://claude.example/x"}`
}

var absentBox = strings.Replace(box, "PRESENT", "ABSENT", 1)

// scene is one command with the answers of a service that never fails.
type scene struct {
	line, stdin string
	answers     []string
}

var scenes = map[string]scene{
	"sign-in": {"targets sign-in --target box", hidden + "\n", []string{
		"GET " + path, absentBox, "GET " + path, absentBox, "GET " + path, box,
		"POST " + signIns, signInState("STARTING"),
		"GET " + s1, signInState("STARTING"), "GET " + s1, signInState("AWAITING_CODE"),
		"POST " + s1 + "/code", signInState("AWAITING_CODE"),
		"GET " + s1, signInState("AWAITING_CODE"), "GET " + s1, signInState("SUCCEEDED")}},
	"login-check":         {"targets login-check", "", checkAll},
	"login-check in JSON": {"targets login-check -o json", "", checkAll},
	"login-check of one": {"targets login-check --target box", "", []string{
		"POST " + all + "/id-box/login-check", "202 ",
		"GET " + path, target("box", "CONNECTED", both, "PRESENT", before),
		"GET " + path, target("box", "CONNECTED", both, "PRESENT", before),
		"GET " + path, target("box", "CONNECTED", both, "PRESENT", later)}},
}

// a is checked at the first poll, b at the third.
var checkAll = []string{
	"POST " + all + "/id-a/login-check", "202 ", "POST " + all + "/id-b/login-check", "202 ",
	"GET " + all, list(target("a", "CONNECTED", both, "PRESENT", before), target("b", "CONNECTED", both, "PRESENT", before)),
	"GET " + all, list(target("a", "CONNECTED", both, "PRESENT", later), target("b", "CONNECTED", both, "PRESENT", before)),
	"GET " + all, list(target("a", "CONNECTED", both, "PRESENT", later), target("b", "CONNECTED", both, "PRESENT", before)),
	"GET " + all, list(target("a", "CONNECTED", both, "PRESENT", later), target("b", "CONNECTED", both, "ABSENT", later)),
}

// shaky is qits-system with failures. fails answers in place of the service
// when it is not nil. n counts the requests from 0.
type shaky struct {
	inner http.Handler
	mu    sync.Mutex
	asked []string // method and path
	fails func(n int, request string) func(http.ResponseWriter)
}

func (s *shaky) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	request := r.Method + " " + r.URL.Path
	s.mu.Lock()
	s.asked = append(s.asked, request)
	s.mu.Unlock()
	if s.fails != nil {
		if fail := s.fails(s.count()-1, request); fail != nil {
			fail(w)
			return
		}
	}
	s.inner.ServeHTTP(w, r)
}

func (s *shaky) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.asked)
}

func (s *shaky) only(method string) (some []string) {
	for _, request := range s.asked {
		if strings.HasPrefix(request, method) {
			some = append(some, request)
		}
	}
	return some
}

// play runs the scene. Each request takes a minute.
func (c scene) play(t *testing.T, fails func(int, string) func(http.ResponseWriter), more ...string) (s *shaky, out, errs string, exit int) {
	t.Helper()
	w := clitest.New(t, Commands(), c.answers...)
	s = &shaky{inner: w.Services, fails: fails}
	w.Config.Handler = s
	begin := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	was := clock
	clock = func() time.Time { return begin.Add(time.Duration(s.count()) * time.Minute) }
	defer func() { clock = was }()
	line := c.line + " --timeout 1h"
	if len(more) > 0 {
		line = strings.Join(append([]string{c.line}, more...), " ")
	}
	out, errs, exit = w.Run(c.stdin, line)
	s.count() // the lock: the test reads what the server wrote
	return s, out, errs, exit
}

func status(code int, body string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.WriteHeader(code)
		fmt.Fprint(w, body)
	}
}

var away = status(503, `{"message":"It is not up yet."}`)

var passingFailures = map[string]func(http.ResponseWriter){
	"503":          away,
	"502 and HTML": status(502, "<html>Bad Gateway</html>"),
	"an answer cut short": func(w http.ResponseWriter) {
		w.Header().Set("Content-Length", "1000")
		fmt.Fprint(w, `{"signInId":"s1`)
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	},
	"a broken connection": func(http.ResponseWriter) { panic(http.ErrAbortHandler) },
}

// from fails each request from this one on.
func from(first int, fail func(http.ResponseWriter)) func(int, string) func(http.ResponseWriter) {
	return func(n int, _ string) func(http.ResponseWriter) {
		if n < first {
			return nil
		}
		return fail
	}
}

func hurry(t *testing.T) {
	was := poll
	poll = time.Millisecond
	t.Cleanup(func() { poll = was })
}

var notes = regexp.MustCompile(`^\S+ qits targets (sign-in|login-check): asking again until --timeout \(1h\) is over: .+\n\S+ qits targets (sign-in|login-check): answered again after \dm0s\n$`)

// polls are the numbers of the GETs after the first request.
func polls(asked []string) (some []int) {
	for n, request := range asked {
		if n > 0 && strings.HasPrefix(request, "GET") {
			some = append(some, n)
		}
	}
	return some
}

// Whichever polls fail, stdout and the exit code are the same, and no POST is
// sent twice.
func TestPollsThroughAnOutage(t *testing.T) {
	hurry(t)
	for name, c := range scenes {
		calm, want, errs, exit := c.play(t, nil)
		if exit != 0 || errs != "" || len(polls(calm.asked)) < 2 {
			t.Fatalf("%s: exit %d %q\n%s", name, exit, calm.asked, errs)
		}
		for kind, fail := range passingFailures {
			for _, times := range []int{1, 4} {
				for _, first := range polls(calm.asked) {
					s, out, errs, exit := c.play(t, func(n int, _ string) func(http.ResponseWriter) {
						if n >= first && n < first+times {
							return fail
						}
						return nil
					})
					at := fmt.Sprintf("%s, %s, %d times from request %d (%s)", name, kind, times, first, calm.asked[first])
					if out != want || exit != 0 || !notes.MatchString(errs) {
						t.Errorf("%s: exit %d\n got %q\nwant %q\n%s", at, exit, out, want, errs)
					}
					if !slices.Equal(s.only("POST"), calm.only("POST")) || len(s.asked) != len(calm.asked)+times {
						t.Errorf("%s: asked %q", at, s.asked)
					}
				}
			}
		}
	}
}

func TestTwoOutages(t *testing.T) {
	hurry(t)
	for name, c := range scenes {
		calm, _, _, _ := c.play(t, nil)
		first := polls(calm.asked)[0]
		_, _, errs, exit := c.play(t, func(n int, _ string) func(http.ResponseWriter) {
			if n == first || n == first+1 || n == first+3 {
				return away
			}
			return nil
		})
		if exit != 0 || strings.Count(errs, "asking again") != 2 || strings.Count(errs, "answered again") != 2 {
			t.Errorf("%s: exit %d\n%s", name, exit, errs)
		}
	}
}

// These errors do not pass: nothing is asked again, in an outage neither.
func TestPollsEndAtAFinalError(t *testing.T) {
	hurry(t)
	for name, c := range scenes {
		calm, _, _, _ := c.play(t, nil)
		for _, code := range []int{400, 401, 403, 404, 409} {
			for _, last := range polls(calm.asked) {
				for _, outage := range []bool{false, true} {
					end := last
					if outage {
						end++
					}
					s, out, errs, exit := c.play(t, func(n int, _ string) func(http.ResponseWriter) {
						switch {
						case n >= end:
							return status(code, `{"message":"It said no."}`)
						case n >= last:
							return away
						}
						return nil
					})
					at := fmt.Sprintf("%s, %d at %s, in an outage %v", name, code, calm.asked[last], outage)
					if exit != 1 || len(s.asked) != end+1 || !strings.Contains(errs, fmt.Sprint("HTTP ", code)) ||
						strings.Contains(out, "is signed in") || strings.Contains(out, "CHECKED") || strings.Contains(errs, "asking again") != outage {
						t.Errorf("%s: exit %d, asked %q\n%s%s", at, exit, s.asked, out, errs)
					}
					if strings.Contains(errs, lost) != (code == 404 && calm.asked[last] == "GET "+s1) {
						t.Errorf("%s: the restart: %s", at, errs)
					}
				}
			}
		}
	}
}

// The first reads are not asked again, and nothing is started after them.
func TestTheFirstReadFailsAtOnce(t *testing.T) {
	hurry(t)
	failures := map[string]func(http.ResponseWriter){"404": status(404, `{"message":"No sign-in s1"}`)}
	for kind, fail := range passingFailures {
		failures[kind] = fail
	}
	resumed := scenes["sign-in"]
	resumed.line += " --sign-in s1 --code " + hidden
	firsts := map[string]scene{"the list": {"targets sign-in", "", nil}}
	for name, c := range scenes {
		firsts[name] = c
	}
	for kind, fail := range failures {
		for name, c := range firsts {
			if s, _, errs, exit := c.play(t, from(0, fail)); exit != 1 || len(s.asked) != 1 || strings.Contains(errs, "asking again") {
				t.Errorf("%s, %s: exit %d, asked %q\n%s", name, kind, exit, s.asked, errs)
			}
		}
		s, _, errs, exit := resumed.play(t, from(1, fail))
		if exit != 1 || !slices.Equal(s.asked, []string{"GET " + path, "GET " + s1}) || strings.Contains(errs, "asking again") || strings.Contains(errs, lost) {
			t.Errorf("--sign-in, %s: exit %d, asked %q\n%s", kind, exit, s.asked, errs)
		}
	}
}

// Whatever a POST is answered, it is sent once.
func TestNoPostIsSentTwice(t *testing.T) {
	hurry(t)
	failures := map[string]func(http.ResponseWriter){}
	for kind, fail := range passingFailures {
		failures[kind] = fail
	}
	for _, code := range []int{400, 401, 403, 404, 409} {
		failures[fmt.Sprint(code)] = status(code, "{}")
	}
	for name, c := range scenes {
		calm, _, _, _ := c.play(t, nil)
		for kind, fail := range failures {
			for _, post := range calm.only("POST") {
				// Its polls find nothing new when the check of a target did not start.
				s, out, errs, _ := c.play(t, func(_ int, request string) func(http.ResponseWriter) {
					if request == post {
						return fail
					}
					return nil
				})
				sent := s.only("POST")
				slices.Sort(sent)
				if len(slices.Compact(slices.Clone(sent))) != len(sent) || !slices.Contains(sent, post) || strings.Contains(errs, "asking again") {
					t.Errorf("%s, %s to %s: asked %q\n%s%s", name, kind, post, s.asked, out, errs)
				}
				if name == "sign-in" && s.asked[len(s.asked)-1] != post {
					t.Errorf("%s to %s: it went on: %q", kind, post, s.asked)
				}
			}
		}
	}
}

func TestACodeThatMayNotHaveArrived(t *testing.T) {
	hurry(t)
	typed := scenes["sign-in"]
	given := scene{typed.line + " --sign-in s1 --code " + hidden, "", []string{"GET " + path, absentBox, "GET " + s1, signInState("AWAITING_CODE")}}
	agy, kimi := typed, given
	agy.line += " --harness agy"
	kimi.line += " --harness kimi"
	const command = "`qits targets sign-in --target box --sign-in s1"
	for name, c := range map[string]struct {
		scene
		resume string
	}{
		"typed": {typed, command + "`"}, "given": {given, command + "`"},
		"typed for agy": {agy, command + " --harness agy`"}, "given for kimi": {kimi, command + " --harness kimi`"},
	} {
		code := func(fail func(http.ResponseWriter)) func(int, string) func(http.ResponseWriter) {
			return func(_ int, request string) func(http.ResponseWriter) {
				if request == "POST "+s1+"/code" {
					return fail
				}
				return nil
			}
		}
		for kind, fail := range passingFailures {
			_, out, errs, exit := c.play(t, code(fail))
			if exit != 1 || !strings.Contains(errs, c.resume) || !strings.Contains(errs, "not known whether the code arrived") || strings.Contains(out+errs, hidden) {
				t.Errorf("%s, %s: exit %d\n%s%s", name, kind, exit, out, errs)
			}
		}
		for _, refusal := range []int{400, 404, 409} {
			_, out, errs, exit := c.play(t, code(status(refusal, `{"message":"It said no."}`)))
			if exit != 1 || !strings.Contains(errs, "It said no.") || strings.Contains(errs, "Resume") || strings.Contains(out+errs, hidden) ||
				strings.Contains(errs, lost) != (refusal == 404) {
				t.Errorf("%s, %d: exit %d\n%s%s", name, refusal, exit, out, errs)
			}
		}
	}

	agy.stdin = ""
	if _, _, errs, exit := agy.play(t, nil); exit != 1 || !strings.Contains(errs, "No code given. Resume with "+command+" --harness agy --code <code>`.") {
		t.Errorf("no code for agy: exit %d\n%s", exit, errs)
	}
}

func TestTheRestartIsExplained(t *testing.T) {
	hurry(t)
	_, _, errs, exit := scenes["sign-in"].play(t, from(3, status(404, `{"message":"No sign-in s1"}`)))
	for _, want := range []string{"HTTP 404: No sign-in s1", lost, "`qits targets login-check --target box`", "at most 10 minutes"} {
		if exit != 1 || !strings.Contains(errs, want) {
			t.Errorf("exit %d, no %q in\n%s", exit, want, errs)
		}
	}
}

// The outage lasts until --timeout.
func TestTimeoutInAnOutage(t *testing.T) {
	hurry(t)
	for name, c := range map[string]struct {
		scene string
		from  int // the first request that fails
		want  []string
		out   []string
	}{
		"while it starts":      {"sign-in", 3, []string{"last known state is STARTING", "(10m)"}, nil},
		"after the code":       {"sign-in", 5, []string{"last known state is AWAITING_CODE", "(10m)"}, nil},
		"after it succeeded":   {"sign-in", 7, []string{"The sign-in for box succeeded", "not known whether", "10m"}, nil},
		"target not there yet": {"sign-in", 8, []string{"The sign-in for box succeeded", "not known whether", "10m"}, nil},
		"nothing checked":      {"login-check", 3, []string{"No new login state of a, b."}, []string{`"result" : "NO_ANSWER"`, "qits-system could not be read"}},
		"one checked":          {"login-check", 4, []string{"No new login state of b."}, []string{`"result" : "CHECKED"`, `"result" : "NO_ANSWER"`, "qits-system could not be read"}},
		"the only one":         {"login-check of one", 2, []string{"No new login state of box."}, []string{`"result" : "NO_ANSWER"`, "qits-system could not be read"}},
	} {
		more := []string{"--timeout 10m"}
		if c.out != nil {
			more = append(more, "-o json")
		}
		s, out, errs, exit := scenes[c.scene].play(t, from(c.from, away), more...)
		note, last, _ := strings.Cut(errs, "\n")
		if exit != 1 || !strings.Contains(note, "asking again until --timeout (10m)") || strings.Contains(last, "asking again") || strings.Contains(errs, "answered again") {
			t.Errorf("%s: exit %d\n%s", name, exit, errs)
		}
		for _, want := range append(c.want, "HTTP 503: It is not up yet.") {
			if !strings.Contains(last, want) {
				t.Errorf("%s: no %q in\n%s", name, want, last)
			}
		}
		for _, want := range c.out {
			if !strings.Contains(out, want) {
				t.Errorf("%s: no %q in\n%s", name, want, out)
			}
		}
		deletes := 0
		if c.scene == "sign-in" && c.from < 7 {
			deletes = 1
		}
		if len(s.only("DELETE")) != deletes || len(s.asked) < 10 {
			t.Errorf("%s: asked %q", name, s.asked)
		}
	}

	// The table for a person.
	_, out, _, _ := scenes["login-check"].play(t, from(4, away), "--timeout 10m")
	if !regexp.MustCompile(`(?m)^a .* checked .*\nb .* no answer .*qits-system could not be read`).MatchString(out) {
		t.Error(out)
	}
}

// The call's clock stands still in a tape. --timeout ends the command there too.
func TestTimeoutWhileTheShownTimeStandsStill(t *testing.T) {
	hurry(t)
	starting := []string{"GET " + path, absentBox, "POST " + signIns, signInState("STARTING"), "GET " + s1, signInState("STARTING")}
	succeeded := []string{"GET " + path, absentBox, "POST " + signIns, signInState("SUCCEEDED")}
	for name, c := range map[string]struct {
		scene
		want string
	}{
		"sign-in":     {scene{"targets sign-in --target box", "", starting}, "Sign-in for box is still STARTING after PT0.05S."},
		"succeeded":   {scene{"targets sign-in --target box", "", succeeded}, "Target box is still ABSENT after PT0.05S."},
		"login-check": {scene{"targets login-check", "", checkAll[:6]}, "No new login state of a, b."},
	} {
		for kind, fails := range map[string]func(int, string) func(http.ResponseWriter){"answered": nil, "in an outage": from(3, away)} {
			w := clitest.New(t, Commands(), c.answers...)
			w.Config.Handler = &shaky{inner: w.Services, fails: fails}
			w.Now = func() time.Time { return time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC) }
			ended := make(chan struct{})
			go func() {
				defer close(ended)
				_, errs, exit := w.Run("", c.line+" --timeout PT0.05S")
				if exit != 1 || fails == nil && !strings.Contains(errs, c.want) {
					t.Errorf("%s, %s: exit %d\n%s", name, kind, exit, errs)
				}
			}()
			select {
			case <-ended:
			case <-time.After(20 * time.Second):
				t.Fatalf("%s, %s: it does not end", name, kind)
			}
		}
	}
}

// The outage is over before --timeout, so the messages are as without it.
func TestTimeoutAfterAnOutage(t *testing.T) {
	hurry(t)
	starting := []string{"GET " + path, absentBox, "POST " + signIns, signInState("STARTING"), "GET " + s1, signInState("STARTING")}
	for name, c := range map[string]struct {
		scene
		want string
	}{
		"sign-in":     {scene{"targets sign-in --target box", "", starting}, "\nSign-in for box is still STARTING after 10m.\n"},
		"succeeded":   {scene{"targets sign-in --target box", "", []string{"GET " + path, absentBox, "POST " + signIns, signInState("SUCCEEDED")}}, "\nTarget box is still ABSENT after 10m.\n"},
		"login-check": {scene{"targets login-check", "", checkAll[:6]}, "\nNo new login state of a, b.\n"},
	} {
		s, out, errs, exit := c.play(t, func(n int, _ string) func(http.ResponseWriter) {
			if n == 4 {
				return away
			}
			return nil
		}, "--timeout 10m")
		if exit != 1 || !strings.HasSuffix(errs, c.want) || strings.Count(errs, "answered again") != 1 ||
			name == "login-check" && strings.Count(out, "no answer within 10m\n") != 2 {
			t.Errorf("%s: exit %d %q\n%s%s", name, exit, s.asked, out, errs)
		}
	}
}

// The MCP service ends a call by its context.
func TestCancelledInAnOutage(t *testing.T) {
	for name, c := range scenes {
		hurry(t) // the scene before may have made it long
		calm, _, _, _ := c.play(t, nil)
		first := polls(calm.asked)[0]
		for at, of := range map[string]struct {
			last    int // the request that sees the end
			between bool
			notes   int
		}{
			"in the first request that fails": {first, false, 0},
			"in a later one":                  {first + 2, false, 1},
			"between two":                     {first, true, 1},
		} {
			hurry(t)
			ctx, cancel := context.WithCancel(context.Background())
			w := clitest.New(t, Commands(), c.answers...)
			s := &shaky{inner: w.Services}
			s.fails = func(n int, _ string) func(http.ResponseWriter) {
				switch {
				case n < first:
					return nil
				case n < of.last:
				case of.between:
					poll = time.Minute // the command waits when it has the answer
					time.AfterFunc(50*time.Millisecond, cancel)
				default:
					cancel()
				}
				return away
			}
			w.Config.Handler = s
			var out, errs commandtest.Text
			begun := time.Now()
			exit := commandtest.RunTo(ctx, Commands(), w.Env(), c.stdin, &out, &errs, strings.Fields(c.line)...)
			if exit != 1 || s.count() != of.last+1 || strings.Count(errs.String(), "asking again") != of.notes || strings.Contains(errs.String(), "answered again") || time.Since(begun) > 30*time.Second {
				t.Errorf("%s, %s: exit %d, asked %q\n%s", name, at, exit, s.asked, errs.String())
			}
			cancel()
		}
	}
}
