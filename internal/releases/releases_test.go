package releases

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
)

const (
	inP = "/release/api/projects/qits"
	log = "GET /release/api/repositories/-/release-requests/-/steps/7/log"
)

const aStep = `{"step":{"id":7,"repository":"ci","projectSlug":"qits","requestQualifiedId":"ci-rr-2","phase":"QA","step":"build"`

func init() { time.Local = time.UTC }

func world(t *testing.T, answers ...string) *clitest.World {
	return clitest.New(t, Commands, answers...)
}

// sent is the last request.
func sent(t *testing.T, asked []string, want string) {
	t.Helper()
	if len(asked) == 0 || asked[len(asked)-1] != want {
		t.Errorf("asked %q, want %s", asked, want)
	}
}

func TestComments(t *testing.T) {
	const alone, open, project = "/release/api/repositories/-/release-requests/ci-rr-2/threads", "/release/api/repositories/ci/release-requests/open/threads", "project=qits"
	thread := `{"id":"t1","resolved":true,"resolvedBy":"ann","anchor":{"path":"a.go","lineStart":4,"lineEnd":9,"outdated":true},"comments":[{"author":"ann","createdAt":"2026-12-22T10:00:00Z","body":"one\ntwo\u001b[2J","revision":2}]}`
	w := world(t, "GET "+alone+"?includeRead=false&"+project, `{"threads":[`+thread+`,{"id":"t2","anchor":{"path":"b","lineStart":1,"lineEnd":1}}]}`,
		"GET "+open+"?includeRead=false&"+project, `{"threads":[]}`, "GET "+open+"?includeRead=false&"+project, `409 {"message":"ci has more than one open release request"}`,
		"GET "+alone+"?includeRead=true&"+project, `{"threads":[`+thread+`]}`, "GET "+alone+"?includeRead=true&"+project, `{}`,
		"POST "+alone+"?"+project, `201 {"thread":`+thread+`}`, "POST "+alone+"/t1/comments?"+project, `201 {"id":"c9"}`, "POST "+open+"?"+project, `201 {"thread":{"id":"t3"}}`,
		"GET /release/q/openapi", `{"paths":{"/release/api/repositories/{r}/release-requests/{q}/threads":{"post":{"requestBody":{"content":{"application/json":{"schema":{"required":["body"]}}}}}}}}`)
	const of, on = " --project qits --request ci-rr-2 ", " --project qits --repository ci "
	w.Want("", "release-request comments"+of, 0, "comments you had not read (2)", "Thread t1  resolved by ann  a.go:4-9 (outdated)", "ann  2026-12-22 10:00:00 UTC  (edited)", "    one\n    two\n", "Thread t2  open  b:1\n")
	w.Want("", "release-request comments"+on, 0, "No unread comments on the open request of ci.")
	w.Want("", "release-request comments"+on, 1, "ci has more than one open release request")
	w.Want("", "release-request comments --include-read"+of, 0, "Review threads of ci-rr-2 (1):")
	w.Want("", "release-request comments --include-read"+of, 0, "ci-rr-2 has no review threads.")
	for _, line := range []string{"comments", "comments create"} {
		w.Want(`{"body":"x"}`, "release-request "+line+" --project qits", 2, "Name the request: --request <id>, or its repository")
	}
	sent(t, w.Want(`{"body":"x"}`, "release-request comments create --anchor a:b.go:4:9"+of, 0, "Started thread t1 on ci-rr-2."), "POST "+alone+"?"+project+` {"body":"x","anchor":{"lineEnd":9,"lineStart":4,"path":"a:b.go"}}`)
	sent(t, w.Want(`{"body":"x"}`, "release-request comments create --thread t1"+of, 0, "Replied on thread t1 of ci-rr-2: comment c9."), "POST "+alone+"/t1/comments?"+project+` {"body":"x"}`)
	w.Want(`{"body":"x"}`, "release-request comments create"+on, 0, "Started thread t3 on the open request of ci.", "open  on the whole request")
	w.Want("", "release-request comments create", 0, "Nothing on stdin", "Required: body.")
	for line, want := range map[string]string{"--anchor a": "path:line or path:start:end", "--anchor a:0": "counted from 1", "--anchor a:4:3": "counted from 1", "--anchor a:1 --thread t": "cannot go with --thread"} {
		w.Want(`{"body":"x"}`, "release-request comments create "+line+of, 2, want)
	}
	w.Want(`{"anchor":1}`, "release-request comments create --anchor a:1"+of, 2, "has an anchor already")
	w.Want(`nonsense`, "release-request comments create"+of, 2, "is not JSON")
	w.Want(`{}`, "release-request comments create --project qits --request none", 1, "HTTP 501")
}

func TestStep(t *testing.T) {
	const at, of = "GET " + inP + "/steps/7", "release-request step 7 --project qits"
	w := world(t, at, aStep+`,"state":"FAILED","exitCode":1,"targetName":"big","oomKilled":true,"generation":2,"worktreeKind":"FOLD","memoryMb":5}}`,
		log, `{"text":"one\n\u001b[1mtwo\r\n","source":"STORED","truncated":true,"next":"c2"}`, log+"?after=c2", `{"text":"three\n\n","source":"STORED"}`)
	w.Want("", of, 0, "Step 7  QA/build", "killed for memory  yes", "target             big\n", "0/5 (held/asked)", "FOLD (move 2)", "--- its last 3 lines ---\none\ntwo\nthree\n", "step 7 --logs")
	w.Want("", of+" --logs", 0, "--- log of step 7 ---\none\ntwo\nthree\n\n--- the log, as kept")
	w.Want("", of+" --logs -o json", 0, `"log" : {`, `"text" : "one\n\u001B[1mtwo\r\nthree\n\n"`, `"cut" : false`)
	w.Want("", "release-request step 07x --project qits", 2, "A step id is a whole number", "'07x' is not one")
	w.Want("", "release-request step 0 --project qits", 2, "A step id is a whole number")
	w.Want("", "release-request step 9 --project qits", 1, "HTTP 501")
	w.Want("", of+" --follow -o json", 2, "it takes no -o json")
	world(t, at, `404 {"message":"No step run 7 here."}`).Want("", of, 1, "No step run 7 here.")
	w = world(t, at, aStep+`,"state":"FAILED"}}`)
	w.Want("", of, 0, "The log of step 7 could not be read:")
	w.Want("", of+" --logs", 1, "HTTP 501")
	w.Want("", of+" --logs -o json", 1, "HTTP 501")
	w.Handed = "x.y.z"
	w.Want("", of+" --follow", 2, "a tool call cannot stream")
	w = world(t, at, aStep+`,"state":"RUNNING","attempt":2,"queue":{"group":"NEXT","position":3,"reason":"a node"},"durationSeconds":75,"expectedSeconds":3700,"jobId":"3","worktreeKind":"RELEASE_COMMIT","place":"CONTAINER"}}`,
		at, aStep+`,"state":"FAILED","finishedAt":"x"}}`, log, `{"text":""}`)
	w.Want("", of, 0, "NEXT #3", "RUNNING #2", "1m15s so far / ~1h01m", "3 release commit in container")
	if out, _, _ := w.Run("", of); strings.Contains(out, "---") {
		t.Error(out)
	}
	w.Want("", of+" --logs", 0, "(no output kept)")
	world(t, at, aStep+`}}`, log, `{"text":""}`).Want("", of+" --logs", 0, "(no output yet)")
}

func TestStepLogLineSplits(t *testing.T) {
	const at, of = "GET " + inP + "/steps/7", "release-request step 7 --project qits"
	failed := aStep + `,"state":"FAILED","exitCode":1}}`
	page := func(text, source, next string) string {
		v := answer.Of(map[string]any{"text": text, "source": source, "next": next, "truncated": next != ""})
		return v.JSON()
	}

	// --logs joins lines split across 2 and 3+ pages, empty pages, CRLF, ANSI
	// escapes, UTF-8 text, and an unterminated final line.
	w := world(t, at, failed,
		log, page("one\ntw", "STORED", "c2"),
		log+"?after=c2", page("", "STORED", "c3"),
		log+"?after=c3", page("o-mid", "STORED", "c4"),
		log+"?after=c4", page("-end\r", "STORED", "c5"),
		log+"?after=c5", page("\n\x1b[3", "STORED", "c6"),
		log+"?after=c6", page("1mred\x1b[0m\ncaf", "STORED", "c7"),
		log+"?after=c7", page("é\nlast-", "STORED", "c8"),
		log+"?after=c8", page("part", "STORED", ""))
	out, errs, exit := w.Run("", of+" --logs")
	const wantLog = "--- log of step 7 ---\none\ntwo-mid-end\nred\ncafé\nlast-part\n--- the log, as kept when the step ended ---\n"
	if exit != 0 || errs != "" || !strings.HasSuffix(out, wantLog) {
		t.Errorf("--logs split pages: exit %d %s\n got %q\nwant suffix %q", exit, errs, out, wantLog)
	}

	// Single unterminated line on a live step is printed once without empty-log text.
	out, errs, exit = world(t, at, aStep+`,"state":"RUNNING"}}`, log, page("only", "LIVE", "")).Run("", of+" --logs")
	const wantSingle = "--- log of step 7 ---\nonly\n"
	if exit != 0 || errs != "" || !strings.HasSuffix(out, wantSingle) {
		t.Errorf("--logs unterminated single line: exit %d %s\n got %q\nwant suffix %q", exit, errs, out, wantSingle)
	}

	// Mid-stream error after a partial line still flushes the partial line once.
	out, errs, exit = world(t, at, failed,
		log, page("one\ntw", "STORED", "c2"),
		log+"?after=c2", "500 {}").Run("", of+" --logs")
	if exit != 1 || !strings.HasSuffix(out, "--- log of step 7 ---\none\ntw\n") || !strings.Contains(errs, "HTTP 500") {
		t.Errorf("--logs mid-stream error: exit %d %s\n got %q", exit, errs, out)
	}

	// Failed-step tail joins split lines before counting the last 20 lines,
	// including a 3-page split, CRLF split, ANSI split, and unterminated final line.
	var firstNine strings.Builder
	for i := 1; i <= 9; i++ {
		fmt.Fprintf(&firstNine, "line %d\n", i)
	}
	w = world(t, at, failed,
		log, page(firstNine.String()+"line ", "STORED", "c2"),
		log+"?after=c2", page("", "STORED", "c3"),
		log+"?after=c3", page("1", "STORED", "c4"),
		log+"?after=c4", page("0\nline 11\r", "STORED", "c5"),
		log+"?after=c5", page("\n\x1b[3", "STORED", "c6"),
		log+"?after=c6", page("1mline 12\x1b[0m\nline 13\nline 14\nline 15\nline 16\nline 17\nline 18\nline 19\nline ", "STORED", "c7"),
		log+"?after=c7", page("20", "STORED", ""))
	out, errs, exit = w.Run("", of)
	var wantTail20 strings.Builder
	wantTail20.WriteString("--- its last 20 lines ---\n")
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&wantTail20, "line %d\n", i)
	}
	wantTail20.WriteString("All of it: qits release-request --project qits step 7 --logs\n")
	if exit != 0 || errs != "" || !strings.HasSuffix(out, wantTail20.String()) {
		t.Errorf("failed tail 20 lines: exit %d %s\n got %q\nwant suffix %q", exit, errs, out, wantTail20.String())
	}

	// Failed-step tail with >20 lines, trailing blank lines, and a split line near the end.
	var prefix21 strings.Builder
	for i := 1; i <= 21; i++ {
		fmt.Fprintf(&prefix21, "line %d\n", i)
	}
	w = world(t, at, failed,
		log, page(prefix21.String()+"line 2", "STORED", "c2"),
		log+"?after=c2", page("2\nline 23\nline 24\nline 25\n\n  \n", "STORED", ""))
	out, errs, exit = w.Run("", of)
	var wantTail25 strings.Builder
	wantTail25.WriteString("--- its last 20 lines ---\n")
	for i := 6; i <= 25; i++ {
		fmt.Fprintf(&wantTail25, "line %d\n", i)
	}
	wantTail25.WriteString("All of it: qits release-request --project qits step 7 --logs\n")
	if exit != 0 || errs != "" || !strings.HasSuffix(out, wantTail25.String()) {
		t.Errorf("failed tail >20 lines: exit %d %s\n got %q\nwant suffix %q", exit, errs, out, wantTail25.String())
	}

	// Single unterminated line on a failed step.
	out, errs, exit = world(t, at, failed, log, page("boom", "STORED", "")).Run("", of)
	const wantTailOne = "--- its last 1 line ---\nboom\nAll of it: qits release-request --project qits step 7 --logs\n"
	if exit != 0 || errs != "" || !strings.HasSuffix(out, wantTailOne) {
		t.Errorf("failed tail 1 unterminated line: exit %d %s\n got %q\nwant suffix %q", exit, errs, out, wantTailOne)
	}
}

func TestStepTests(t *testing.T) {
	const at, of = "GET " + inP + "/steps/7", "release-request step 7 --project qits"
	counted := func(rest string) string {
		return aStep + rest + `,"tests":{"run":1812,"failed":5,"skipped":0,"expected":4019,"failedTests":["TestA","a \u001b[1mb"]}}}`
	}
	const names = "\n\nFailed tests:\n  TestA\n  a b\n  and 3 more\n"
	w := world(t, at, counted(`,"state":"RUNNING"`), log, `{"text":"one\n"}`)
	w.Want("", of+" --logs", 0, "tests       1812 / ~4019, 5 failed\n", names+"\n--- log of step 7 ---\none\n")
	w.Want("", of+" -o json", 0, `"expected" : 4019`, "!Failed tests:")
	world(t, at, counted(`,"state":"FAILED","finishedAt":"x"`), log, `{"text":"one\n"}`).
		Want("", of, 0, "tests       1812 tests, 5 failed\n", names+"\n--- its last 1 line ---\none\n")
	world(t, at, aStep+`,"state":"RUNNING","tests":null}}`).Want("", of, 0, "!tests", "!Failed")
	world(t, at, aStep+`,"state":"RUNNING","tests":{"run":3,"failed":0,"expected":null,"failedTests":[]}}}`).
		Want("", of, 0, "tests       3 tests\n", "!Failed")
}

func TestExport(t *testing.T) {
	const path = signingKey
	good := `{"keystore":"a2V5\nc3RvcmU=","password":"s3cret"}`
	dir := filepath.Join(t.TempDir(), "a", "b")
	keystore, password := filepath.Join(dir, "qits-android-signing.p12"), filepath.Join(dir, "qits-android-signing.password")
	w := world(t, "GET "+path, `{"certificateSha256":"AA:BB"}`, "POST "+path+"/export", good)
	sent(t, w.Want("AA:BB\n", "signing-keys export --out "+dir, 0, "fingerprint is AA:BB", keystore+"\n"+password+"\n", "!s3cret", "!a2V5"), "POST "+path+`/export {"confirm":"AA:BB"}`)
	for file, want := range map[string]string{keystore: "keystore", password: "s3cret\n"} {
		raw, err := os.ReadFile(file)
		info, _ := os.Stat(file)
		if err != nil || string(raw) != want || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %q %v %v", file, raw, info.Mode(), err)
		}
	}
	// An existing file is refused before the key leaves the platform.
	if asked := w.Want("", "signing-keys export --confirm x --out "+dir, 1, keystore+" exists already; nothing was exported."); len(asked) > 0 {
		t.Error(asked)
	}
	os.Remove(keystore)
	w.Want("", "signing-keys export --confirm x --out "+dir, 1, password+" exists already; nothing was exported.")
	fresh := func() string { return " --out " + filepath.Join(t.TempDir(), "new") }
	w.Want("\n", "signing-keys export"+fresh(), 1, "No fingerprint was typed; nothing was exported.")
	for said, want := range map[string]string{`{"keystore":"===","password":"x"}`: "not base64", `{"keystore":"","password":"x"}`: "without a keystore or a password",
		`{"keystore":"YQ=="}`: "without a keystore or a password", `409 {"message":"other key"}`: "other key"} {
		world(t, "POST "+path+"/export", said).Want("", "signing-keys export --confirm x"+fresh(), 1, want)
	}
	world(t, "GET "+path, "404 {}").Want("x", "signing-keys export"+fresh(), 1, "there is nothing to export")
	world(t).Want("x", "signing-keys export"+fresh(), 1, "HTTP 501")
	taken := filepath.Join(t.TempDir(), "file")
	os.WriteFile(taken, nil, 0o600)
	world(t, "POST "+path+"/export", good).Want("", "signing-keys export --confirm x --out "+taken, 1, "Cannot write in "+taken)
	// One that appears in between is not written over.
	if err := writeNew(password, []byte("other")); err == nil {
		t.Error("written over")
	}
}

// The log of a running step comes from its container; when it ends, the kept
// log begins again.
// hurry has --follow wait only a moment between two reads.
func hurry(t *testing.T) {
	wait, longest := poll, patience
	poll = time.Millisecond
	t.Cleanup(func() { poll, patience = wait, longest })
}

func TestFollow(t *testing.T) {
	hurry(t)
	const line = "release-request step 7 --follow --project qits"
	at := "GET " + inP + "/steps/7"
	queued, running, over := aStep+`,"state":"QUEUED"}}`, aStep+`,"state":"RUNNING","targetName":"big"}}`, aStep+`,"state":"SUCCEEDED","exitCode":0,"finishedAt":"x","durationSeconds":3}}`
	const (
		one, two, three = "2026-01-01T00:00:01.5Z one", "2026-01-01T00:00:02Z two", "2026-01-01T00:00:03Z three"
		end             = "--- step 7 ended: SUCCEEDED, exit 0, took 3s ---\n"
	)
	page := func(source, next, more string, lines ...string) string {
		v := answer.Of(map[string]any{"text": strings.Join(lines, "\n") + "\n", "source": source, "next": next, "truncated": more != ""})
		if len(lines) == 0 {
			v.Set("text", "")
		}
		return v.JSON()
	}
	counted := func(state string, run int) string {
		group := "RUNNING"
		if state == "FAILED" {
			group = "FINISHED"
		}
		return fmt.Sprintf(aStep+`,"state":%q,"queue":{"group":%q},"tests":{"run":%d,"failed":1,"expected":9}}}`, state, group, run)
	}
	const begin = "--- following the log of step 7; Ctrl-C stops ---\n"
	for name, c := range map[string]struct {
		answers []string
		want    string
	}{
		"from the container to the kept log": {[]string{at, queued, at, running, at, over, log, page("LIVE", "", ""), log + "?after=c1", page("LIVE", "c2", "x", two), log + "?after=c2", page("STORED", "s2", "x", one, two), log + "?after=s2", page("STORED", "", "", three),
			log, page("LIVE", "c1", "", one)},
			"--- step 7 is RUNNING on big ---\n" + one + "\n" + two + "\n" + remainder + "\n" + three + "\n" + end},
		"nothing new in the kept log":       {[]string{at, running, at, over, log, page("LIVE", "c1", "", one), log + "?after=c1", page("STORED", "", "", one)}, one + "\n" + end},
		"it had ended":                      {[]string{at, over, log, page("STORED", "", "", one, two)}, one + "\n" + two + "\n" + end},
		"without time stamps, whole":        {[]string{at, running, at, over, log, page("LIVE", "c1", "", "a", "b"), log + "?after=c1", page("STORED", "", "", "a", "b", "c")}, "a\nb\n" + remainder + "\nc\n" + end},
		"without time stamps, only the end": {[]string{at, running, at, over, log, page("LIVE", "c1", "", "a", "b", "c"), log + "?after=c1", page("STORED", "", "", "b", "c", "d")}, "a\nb\nc\n" + remainder + "\nd\n" + end},
		"without time stamps, all printed":  {[]string{at, running, at, over, log, page("LIVE", "c1", "", "a", "b"), log + "?after=c1", page("STORED", "", "", "a", "b")}, "a\nb\n" + end},
		"with a test count": {[]string{at, counted("RUNNING", 1), at, counted("RUNNING", 1), at, counted("RUNNING", 2), at, counted("FAILED", 3), log, page("LIVE", "", "", "a"), log, page("LIVE", "", ""), log, page("LIVE", "", "", "b"), log, page("LIVE", "", "")},
			"a\n--- 2 / ~9, 1 failed ---\nb\n--- step 7 ended: FAILED, took -, 3 tests, 1 failed ---\n"},
		"nothing in common": {[]string{at, running, at, over, log, page("LIVE", "c1", "", "a", "b"), log + "?after=c1", page("STORED", "", "", "x", "y")}, "a\nb\n--- the container is gone; the log, as kept when the step ended (it may repeat lines above) ---\nx\ny\n" + end},
	} {
		out, errs, exit := world(t, c.answers...).Run("", line)
		if _, got, _ := strings.Cut(out, begin); got != c.want || exit != 0 {
			t.Errorf("%s: exit %d %s\n got %q\nwant %q", name, exit, errs, got, c.want)
		}
	}
	patience = 10 * time.Millisecond
	world(t, at, running, at, "500 {}", log, page("LIVE", "", "")).Want("", line, 1, "HTTP 500")
	world(t, at, running).Want("", line, 1, "HTTP 501")
}
