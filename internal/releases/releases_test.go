package releases

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
)

const (
	repo     = "/release/api/repositories/r1/release-requests"
	inP      = "/release/api/projects/p1"
	on       = " --project qits --repository ci "
	request  = `{"id":"0011223344","qualifiedId":"ci-rr-2","repoId":"r1","repoName":"ci","state":"READY","mergedSha":"abcdef0123456789","version":"1.2","updatedAt":"2026-12-22T10:00:00Z"`
	requests = `{"requests":[` + request + `},{"id":"99","qualifiedId":"ci-rr-1","state":"FINALIZED"}]}`
	full     = request + `,"priority":"HIGH","participants":["ann","bob"],"approvalState":"PENDING","detail":"a\u001b[2Jb","queuedNext":"0102030405",
		"supersededByQualifiedId":"ci-rr-9","queue":{"group":"NEXT","position":3,"reason":"a node is busy","predictedFinishAt":"2026-12-22T10:00:00Z"},
		"placement":{"wait":"MEMORY","waitNode":"big","detail":"needs more","node":"big","memoryMb":1000,"requestedMb":6000},
		"featureFreeze":{"threshold":3,"features":3,"frozen":true,"source":"PLATFORM"},"deployHold":true,"deployHoldBy":"ann","deployHoldReason":"later",
		"items":[{"label":"first","workItem":{"qualifiedId":"qits-1","title":"Do it"}},{"label":"plain"},{"source":"main"}],
		"qualityGates":[{"kind":"BUILD","position":"FOLD","state":"WAITING","detail":"runs","checks":[{"name":"upstream","state":"OPEN","detail":"x-rr-1"}]}],
		"sources":[{"kind":"BRANCH","name":"b","implicit":false,"feature":true,"explicitJoin":true},{"name":"main","implicit":true}],
		"sourceMoves":[{"branch":"c","fromQualifiedId":"ci-rr-1","reason":"red"}],
		"approvalRequirements":[{"id":"q","reason":"a change","admits":["person","agent"],"satisfied":true,
			"satisfiedBy":{"approver":"ann","roles":["person"],"at":"2026-12-22T10:00:00Z","kind":"REQUEST","mergedSha":"other678901234"}},{"id":"w"}]}`
)

func init() { time.Local = time.UTC }

func world(t *testing.T, answers ...string) *clitest.World {
	return clitest.New(t, Commands, append([]string{
		"GET /projects/api/projects", `{"entries":[{"project":{"id":"p1","slug":"qits"}}]}`,
		"GET /githost/api/projects/p1/repositories", `{"entries":[{"repository":{"id":"r1","name":"ci"}}]}`,
		"GET " + repo, requests,
		"GET " + inP + "/release-requests/ci-rr-2", `{"request":` + request + `}}`,
	}, answers...)...)
}

// sent is the last request.
func sent(t *testing.T, asked []string, want string) {
	t.Helper()
	if len(asked) == 0 || asked[len(asked)-1] != want {
		t.Errorf("asked %q, want %s", asked, want)
	}
}

func TestList(t *testing.T) {
	w := world(t,
		"GET "+inP+"/release-requests", `{"requests":[`+full+`,{"id":"0102030405060708","state":"READY","repoName":"x","sources":[{"name":"main"},{"name":"b"}],
			"placement":{"phase":"QA","step":"build","since":"2026-12-22T10:00:00Z","targetId":"t","memoryMb":500},"featureFreeze":{"threshold":3,"features":1}},
			{"id":"3","queuedBehind":"1","queue":{"group":"WAITING","reason":"a request"}},{"id":"4","featureFreeze":{"threshold":0},"placement":{"requestedMb":5}}]}`,
		"GET "+inP+"/release-requests?state=FAILED", `{"requests":[]}`,
		"GET "+repo+"?state=READY", `{"requests":[]}`,
		"GET "+inP+"/last-releases", `{"requests":[{"id":"1","repoName":"ci","repoId":"r1"},{"id":"2","repoName":"other"}]}`)
	sent(t, w.Want("", "release-request --project qits list", 0, "ci-rr-2", "NEXT #3", "big 1000->6000 MB", "MEMORY on big: needs more", "~2026-12-22 10:00:00 UTC",
		"queued", "first; plain", "01020304", "QA/build since 2026", "t 500 MB", "1/3", "WAITING", "a request", "0->5 MB", "off"), "GET "+inP+"/release-requests")
	w.Want("", "release-request list --project qits --limit 1 -o json", 0, `"qualifiedId" : "ci-rr-2"`, "!0102030405060708")
	w.Want("", "release-request list"+on, 0, "ci-rr-2", "!ci-rr-1")
	w.Want("", "release-request list --state READY"+on, 0, "No release requests in state READY for ci.")
	w.Want("", "release-request list --project qits --state FAILED", 0, "No release requests in state FAILED for project qits.")
	w.Want("", "release-request list --last --project qits", 0, "ci", "other")
	w.Want("", "release-request list --last"+on, 0, "ci", "!other")
	w.Want("", "release-request list --last --project qits --repository none", 0, "No release requests for none.")
	w.Want("", "release-request list --last --state x --project qits", 2, "--last takes no --state")
	w.Want("", "release-request list --limit 0 --project qits", 2, "at least 1")
	w.Want("", "release-request list --project no", 2, "No project")
	w.Want("", "release-request list --project qits --repository no", 2, "has no repository")
}

func TestTheWrites(t *testing.T) {
	post := "POST " + repo
	at := post + "/0011223344"
	w := world(t, post, `{"placement":{"detail":"It went in."},"request":`+full+`}`,
		at+"/sources", `{"request":`+request+`}}`, at+"/withdraw", `{"request":`+request+`}}`,
		at+"/sources/move", `{"from":{"id":"f"},"to":`+request+`}}`, at+"/upstream-overrides", `{"request":`+request+`}}`,
		at+"/approve", `{"request":`+full+`}`, at+"/decline", `{"request":`+request+`}}`, at+"/automations/cli-tapes/runs", `202 {"id":"j1"}`,
		at+"/pipeline/QA/rerun", `{"request":`+request+`}}`, "PUT "+repo+"/0011223344/deploy-hold", `{"request":{"deployHold":false}}`,
		"PUT "+repo+"/0011223344/deploy-hold", `{"request":{}}`,
		at+"/relocate", `{"from":"a","to":"b","waitsForStep":true,"detail":"soon"}`)
	sent(t, w.Want("", "release-request create --branch x --priority high"+on, 0, "It went in.", "Release request ci-rr-2", "0011223344",
		"NEXT #3: a node is busy, ends ~", "3 of 3 counted branches, frozen (platform default)", "next           01020304", "superseded by  ci-rr-9", "ann, bob",
		"on by ann: later", "\ndetail         ab\n", "qits-1 Do it", "  plain\n", "  main\n", "BUILD", "  upstream", "counted, explicit join", "implicit", "red"),
		post+` {"branch":"x","priority":"HIGH"}`)
	sent(t, w.Want("", "release-request join --request CI-rr-2 --branch x"+on, 0, "ci-rr-2"), at+`/sources {"branch":"x"}`)
	sent(t, w.Want("", "release-request withdraw --request 0011"+on, 0, "ci-rr-2"), at+`/withdraw {}`)
	sent(t, w.Want("", "release-request move --request ci-rr-2 --branch x --reason red"+on, 0, "x moved from f to ci-rr-2"), at+`/sources/move {"branch":"x","reason":"red"}`)
	sent(t, w.Want("", "release-request override --request ci-rr-2 --upstream u-rr-1 --note n"+on, 0, "ci-rr-2"), at+`/upstream-overrides {"note":"n","upstreamRequestId":"u-rr-1"}`)
	sent(t, w.Want("", "release-request approve --request ci-rr-2 --kind request --project qits", 0, "Approved ci-rr-2 at abcdef0123456789 and every later fold of the request.",
		"Requirements after approve:", "person, agent", "ann (person) at 2026-12-22 10:00:00 UTC, REQUEST, carried from other67890"), at+`/approve {"kind":"REQUEST","mergedSha":"abcdef0123456789"}`)
	sent(t, w.Want("", "release-request decline --request ci-rr-2 --sha s --note n --project qits", 0, "Declined ci-rr-2 at s."), at+`/decline {"mergedSha":"s","note":"n"}`)
	sent(t, w.Want("", "release-request regenerate --kind CLI-tapes"+on, 0, "automation job j1", "maintenance/automations/cli-tapes/0011223344"), at+`/automations/cli-tapes/runs`)
	sent(t, w.Want("", "release-request rerun --phase qa --request ci-rr-2"+on, 0, "ci-rr-2"), at+`/pipeline/QA/rerun`)
	hold := "PUT " + repo + "/0011223344/deploy-hold"
	sent(t, w.Want("", "release-request hold-deploy --off"+on, 0, "is not held"), hold+` {"hold":false}`)
	sent(t, w.Want("", "release-request hold-deploy --reason later"+on, 0, "is held"), hold+` {"hold":true,"reason":"later"}`)
	sent(t, w.Want("", "release-request relocate --request ci-rr-2 --target b --force"+on, 0, "moves from a to b once the step that runs ended.", "soon", "--project qits steps"),
		at+`/relocate {"force":true,"target":"b"}`)
}

func TestTheRefusals(t *testing.T) {
	at := repo + "/0011223344"
	for _, c := range []struct {
		line, answers string
		status, exit  string
		want          string
	}{
		{"join --branch b --request ci-rr-2", "POST " + at + "/sources", "404", "1", "No such request or branch. POST"},
		{"join --branch b --request ci-rr-2", "POST " + at + "/sources", "409", "1", "!takes no more branches"},
		{"join --branch b --request ci-rr-1", "POST " + repo + "/99/sources", "409", "1", "ci-rr-1 is FINALIZED and takes no more branches"},
		{"withdraw --request ci-rr-1", "POST " + repo + "/99/withdraw", "409", "1", "ci-rr-1 is FINALIZED already and cannot be withdrawn"},
		{"withdraw --request ci-rr-2", "POST " + at + "/withdraw", "409", "1", "is RELEASED, FINALIZED, WITHDRAWN or OBSOLETE already"},
		{"withdraw --request ci-rr-2", "POST " + at + "/withdraw", "404", "1", "No such request. POST"},
		{"move --branch b --reason r --request ci-rr-2", "POST " + at + "/sources/move", "400", "2", "A move says why"},
		{"move --branch b --reason r --request ci-rr-2", "POST " + at + "/sources/move", "403", "1", "You may not move b"},
		{"regenerate --kind k", "POST " + at + "/automations/k/runs", "504", "1", "whether k was started on release request ci-rr-2 is unknown"},
		{"rerun --phase x --request ci-rr-2", "POST " + at + "/pipeline/X/rerun", "400", "1", "must be QA, PUBLISH or DEPLOY"},
		{"hold-deploy", "PUT " + at + "/deploy-hold", "404", "1", "No such release request ci-rr-2"},
		{"relocate --request ci-rr-2", "POST " + at + "/relocate", "409", "1", "does not move now"},
		{"override --upstream u --request ci-rr-2", "POST " + at + "/upstream-overrides", "409", "1", "nope"},
		{"approve --request ci-rr-2", "POST " + at + "/approve", "403", "1", "!reads but does not write"},
		{"create --branch b", "POST " + repo, "409", "1", "nope"},
		{"builds", "GET " + at + "/builds", "404", "1", "nope"},
		{"list", "GET " + repo, "", "0", "ci-rr-2"},
	} {
		var answers []string
		if c.status != "" {
			answers = []string{c.answers, c.status + ` {"message":"nope"}`}
		}
		world(t, answers...).Want("", "release-request "+c.line+on, int(c.exit[0]-'0'), c.want)
	}
	w := world(t, "GET "+inP+"/release-requests/x", `{"request":{"id":"u"}}`)
	w.Want("", "release-request approve --request x --project qits", 1, "Release request u has not been folded yet, so there is no fold to approve.")
	w.Want("", "release-request approve --request y --project qits", 1, "HTTP 501")
	w.Want("", "release-request approve --request x --project no", 2, "No project")
	for _, verb := range []string{"join --branch b --request q", "withdraw --request q", "move --branch b --reason r --request q", "override --upstream u --request q",
		"regenerate --kind k --request q", "rerun --phase p --request q", "hold-deploy --request q", "relocate --request q", "builds --request q"} {
		w.Want("", "release-request "+verb+on, 2, "has no release request 'q'")
	}
	w.Want("", "release-request create --branch b --project no --repository x", 2, "No project")
	// A blank request is an empty variable of a script. It must not become the open one.
	w.Want("", "release-request hold-deploy --request="+on, 2, "--request needs a value")
}

func TestTheReads(t *testing.T) {
	at := "GET " + repo + "/0011223344"
	w := world(t,
		at+"/dependency-changes", `{"detail":"one is unknown","dependencies":[{"name":"a","from":"1","to":"3","versions":[{"version":"2","tickets":[{"qualifiedId":"q-1"},{"qualifiedId":"q-2"}]},{"version":"3","ticketsRead":false}]},{"name":"b"}]}`,
		at+"/dependency-changes", `{}`,
		at+"/builds", `{"folds":[{"foldSha":"0123456789abc","current":true,"buildVerdict":{"state":"RED","reason":"a step"},"release":{"version":"1","stage":"TAG","attempts":2,"detail":"late"},
			"phases":[{"phase":"QA","state":"RED"}],"pipelines":[{"id":"7","worktreeName":"w","jobs":[{"steps":[{"step":"a","state":"SUCCEEDED"},{"step":"b","state":"FAILED"},{"state":"SUCCEEDED"}]}]},{"id":"8","worktreeLabel":"l"}]},
			{"foldSha":"ff","release":{"detail":"never"}}]}`,
		at+"/builds", `{"folds":[]}`,
		at+"/reports", `{"sha":"0123456789abcdef","parity":null}`,
		at+"/reports", `{"sha":"s","parity":{"repository":"cli","counterpart":"app","counterpartAt":"2","unmatched":1,"main":{"version":"1","unmatched":2},"failures":["bad"],
			"added":[{"status":"unmatched","operationId":"op","introduction":{"shortSha":"abc","tickets":["q-1"]}}],"closed":[{"now":"matched","operationId":"old"}],"entries":[]}}`,
		at+"/reports", `{"parity":{"repository":"cli"}}`)
	w.Want("", "release-request dependencies"+on, 0, "1 → 3", "q-1 q-2", "(unread)", "one is unknown")
	w.Want("", "release-request dependencies"+on, 0, "No dependency changes")
	w.Want("", "release-request builds"+on, 0, "RED (a step)", "1 TAG (2 tries)", "QA RED", "Fold 0123456789 (current): late", "2 SUCCEEDED, 1 FAILED; b FAILED", "Fold ff: never")
	w.Want("", "release-request builds"+on, 0, "No folds yet")
	w.Want("", "release-request parity"+on, 0, "No parity report for ci-rr-2 at 0123456789ab yet")
	w.Want("", "release-request parity"+on, 0, "Parity of cli (ci-rr-2 at s) with app at 2: 1 unmatched, 0 ignored.", "release 1 (2 unmatched): 1 added, 1 closed.", "failure: bad", "abc q-1", "old", "No entries.")
	w.Want("", "release-request parity"+on, 0, "No release to compare with")
}

func TestComments(t *testing.T) {
	threads := repo + "/0011223344/threads"
	thread := `{"id":"t1","resolved":true,"resolvedBy":"ann","anchor":{"path":"a.go","lineStart":4,"lineEnd":9,"outdated":true},"comments":[{"author":"ann","createdAt":"2026-12-22T10:00:00Z","body":"one\ntwo\u001b[2J","revision":2}]}`
	w := world(t, "GET "+threads+"?includeRead=false", `{"threads":[`+thread+`,{"id":"t2","anchor":{"path":"b","lineStart":1,"lineEnd":1}}]}`, "GET "+threads+"?includeRead=false", `{"threads":[]}`,
		"GET "+threads+"?includeRead=true", `{"threads":[`+thread+`]}`, "GET "+threads+"?includeRead=true", `{}`,
		"POST "+threads, `201 {"thread":`+thread+`}`, "POST "+threads+"/t1/comments", `201 {"id":"c9"}`, "PATCH "+threads+"/t1/comments/c1", `{"comment":{"revision":3}}`,
		"PUT "+threads+"/t1/resolved", `{"thread":{"id":"t1"}}`,
		"GET /release/q/openapi", `{"paths":{"/release/api/repositories/{r}/release-requests/{q}/threads":{"post":{"requestBody":{"content":{"application/json":{"schema":{"required":["body"]}}}}}}}}`)
	const of = " --project qits --request ci-rr-2 "
	w.Want("", "release-request comments"+of, 0, "comments you had not read (2)", "Thread t1  resolved by ann  a.go:4-9 (outdated)", "ann  2026-12-22 10:00:00 UTC  (edited)", "    one\n    two\n", "Thread t2  open  b:1\n")
	w.Want("", "release-request comments"+on, 0, "No unread comments on ci-rr-2.")
	w.Want("", "release-request comments --include-read"+of, 0, "Review threads of ci-rr-2 (1):")
	w.Want("", "release-request comments --include-read"+of, 0, "ci-rr-2 has no review threads.")
	w.Want("", "release-request comments --project qits", 2, "Name the request: --request <id>, or its repository")
	w.Want("", "release-request comments --project no --request x", 2, "No project")
	sent(t, w.Want(`{"body":"x"}`, "release-request comments create --anchor a:b.go:4:9"+of, 0, "Started thread t1 on ci-rr-2."), "POST "+threads+` {"body":"x","anchor":{"lineEnd":9,"lineStart":4,"path":"a:b.go"}}`)
	sent(t, w.Want(`{"body":"x"}`, "release-request comments create --thread t1"+of, 0, "Replied on thread t1 of ci-rr-2: comment c9."), "POST "+threads+`/t1/comments {"body":"x"}`)
	sent(t, w.Want(`{"body":"x"}`, "release-request comments update --thread t1 --comment c1"+of, 0, "Edited comment c1 on thread t1 of ci-rr-2 (revision 3)."), "PATCH "+threads+`/t1/comments/c1 {"body":"x"}`)
	sent(t, w.Want("", "release-request comments resolve --thread t1"+of, 0, "Resolved thread t1 of ci-rr-2.", "open  on the whole request"), "PUT "+threads+`/t1/resolved {"resolved":true}`)
	sent(t, w.Want("", "release-request comments unresolve --thread t1"+of, 0, "Reopened thread t1"), "PUT "+threads+`/t1/resolved {"resolved":false}`)
	w.Want("", "release-request comments create -o json", 0, "{\n  \"required\" : [ \"body\" ]\n}\n", "!Nothing")
	w.Want("", "release-request comments create", 0, "Nothing on stdin", "Required: body.")
	w.Want("", "release-request comments update", 1, "Nothing was sent.")
	for line, want := range map[string]string{"--anchor a": "path:line or path:start:end", "--anchor a:0": "counted from 1", "--anchor a:4:3": "counted from 1", "--anchor a:1 --thread t": "cannot go with --thread"} {
		w.Want(`{"body":"x"}`, "release-request comments create "+line+of, 2, want)
	}
	w.Want(`{"anchor":1}`, "release-request comments create --anchor a:1"+of, 2, "has an anchor already")
	w.Want(`nonsense`, "release-request comments create"+of, 2, "is not JSON")
	for _, line := range []string{"create", "update --thread t --comment c", "resolve --thread t"} {
		w.Want(`{}`, "release-request comments "+line+" --project qits --request none", 1, "HTTP 501")
		w.Want(`{}`, "release-request comments "+line+" --thread t --project qits --request ci-rr-2", map[bool]int{true: 1, false: 2}[line == "create"])
	}
}

func TestParity(t *testing.T) {
	w := world(t, "GET "+inP+"/parity", `{"repositories":[{"repoName":"cli","repoId":"c","version":"1","counterpart":"app","entries":[
			{"status":"unmatched","operationId":"a","actions":{"add":{"ticket":"q-1","state":"pending"},"ignore":{"request":"x-rr-1"}}},{"status":"ignored","operationId":"b"}]},{"repoId":"other"}]}`,
		"GET "+inP+"/parity", `{}`,
		"POST "+inP+"/parity/tickets", `201 {"kind":"add","ticket":"q-1","state":"filed","actor":"ann","at":"2026-12-22T10:00:00Z"}`,
		"POST "+inP+"/parity/ignores", `201 {"kind":"ignore","commit":"0123456789abcdef","branch":"m","request":"x-rr-1","reason":"r"}`,
		"POST "+inP+"/parity/ignores", `403 {}`)
	w.Want("", "parity --project qits list", 0, "cli at 1: 0 unmatched, 0 ignored, compared with app.", "add q-1 (pending); ignore x-rr-1", "b", "other at -", "No entries.")
	w = world(t, "GET "+inP+"/parity", `{"repositories":[{"repoName":"cli","entries":[{"status":"unmatched","operationId":"opA"},{"status":"ignored","operationId":"opB"}]}]}`,
		"POST "+inP+"/parity/tickets", `201 {"kind":"add","ticket":"q-1","state":"filed","actor":"ann","at":"2026-12-22T10:00:00Z"}`,
		"POST "+inP+"/parity/ignores", `201 {"kind":"ignore","commit":"0123456789abcdef","branch":"m","request":"x-rr-1","reason":"r"}`,
		"POST "+inP+"/parity/ignores", `403 {}`)
	w.Want("", "parity list --project qits --repository CLI --unmatched", 0, "opA", "!opB")
	w.Want("", "parity list --project qits --repository none", 0, "No parity for 'none'")
	const of = " --project qits --provider p --operation o --made-by m "
	sent(t, w.Want("", "parity ticket --kind ADD"+of, 0, "add ticket q-1 for p o (made by m) (filed).", "by ann at 2026-12-22 10:00:00 UTC"),
		"POST "+inP+`/parity/tickets {"kind":"add","madeBy":"m","operationId":"o","provider":"p"}`)
	w.Want("", "parity ignore --reason r"+of, 0, "ignore of p o (made by m) (-): commit 0123456789ab on m, release request x-rr-1.")
	w.Want("", "parity ignore --reason r"+of, 1, "is for a person holding qits:admin")
	w.Want("", "parity ignore --reason "+strings.Repeat("ü", 501)+of, 2, "has 501 characters; at most 500")
	w.Want("", "parity ticket --kind add --project no --provider p --operation o --made-by m", 2, "No project")
	w.Want("", "parity list --project no", 2, "No project")
	world(t, "GET "+inP+"/parity", `{}`).Want("", "parity list --project qits", 0, "No parity yet")
	world(t).Want("", "parity list --project qits", 1, "HTTP 501")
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

const aStep = `{"step":{"id":7,"repoId":"r1","requestId":"q","requestQualifiedId":"ci-rr-2","phase":"QA","step":"build"`

func TestSteps(t *testing.T) {
	at := inP + "/steps/7"
	run := repo + "/q/steps/7"
	w := world(t, "GET "+inP+"/steps", `{"counts":{"running":1,"stopped":2},"steps":[
			{"id":7,"queue":{"group":"RUNNING"},"phase":"QA","step":"build","state":"RUNNING","attempt":2,"targetName":"big","memoryMb":4000,"memoryHeldMb":1000,"startedAt":"2026-12-22T10:00:00Z","durationSeconds":75,"expectedSeconds":3700,"jobId":"3","worktreeKind":"RELEASE_COMMIT","place":"CONTAINER"},
			{"id":8,"queue":{"group":"FINISHED"},"state":"FAILED","failure":"EXIT","oomKilled":true,"exitCode":1,"queuedAt":"2026-12-22T09:00:00Z","finishedAt":"2026-12-22T11:00:00Z","durationSeconds":5,"jobId":"4","worktree":"w"},
			{"id":9,"queue":{"group":"WAITING","reason":"a node"},"expectedSeconds":-3},{"id":10,"state":"SKIPPED","detail":"no change","finishedAt":"x"}]}`,
		"GET "+inP+"/steps?state=NEXT%2CWAITING&repository=ci&request=x&limit=3", `{}`, "GET "+inP+"/steps?state=NO", `400 {"message":"no state NO"}`,
		"GET "+at, aStep+`,"state":"FAILED","exitCode":1,"targetId":"t","targetName":"big","oomKilled":true,"generation":2,"worktreeKind":"FOLD","memoryMb":5}}`,
		"GET "+run+"/log", `{"text":"one\n\u001b[1mtwo\r\n","source":"STORED","truncated":true,"next":"c2"}`, "GET "+run+"/log?after=c2", `{"text":"three\n\n","source":"STORED"}`,
		"POST "+run+"/cancel", aStep+`}}`, "POST "+run+"/cancel", `503 {}`, "POST "+run+"/cancel", `409 {}`,
		"POST "+run+"/rerun", `{"scope":"PIPELINE","detail":"again","step":{"id":7}}`, "POST "+run+"/rerun", `409 {}`)
	w.Want("", "release-request steps --project qits", 0, "RUNNING #2", "1000/4000", "1m15s so far / ~1h01m", "3 release commit in container", "EXIT, killed for memory", "4 w", "2026-12-22 11:00:00 UTC",
		"~0s usually", "a node", "no change", "1 running, 0 next, 0 waiting, 2 stopped, 0 finished shown.")
	w.Want("", "release-request steps --state next,waiting --request x --limit 3"+on, 0, "No steps of project qits match.")
	w.Want("", "release-request steps --state no --project qits", 1, "does not know that --state or --limit (HTTP 400). GET", "no state NO")
	w.Want("", "release-request step 7 --project qits", 0, "Step 7  QA/build", "killed for memory  yes", "big (t)", "0/5 (held/asked)", "FOLD (move 2)", "--- its last 3 lines ---\none\ntwo\nthree\n", "step 7 --logs")
	w.Want("", "release-request step 7 --project qits --logs", 0, "--- log of step 7 ---\none\ntwo\nthree\n\n--- the log, as kept")
	w.Want("", "release-request step 7 --project qits --logs -o json", 0, `"log" : {`, `"text" : "one\n\u001B[1mtwo\r\nthree\n\n"`, `"cut" : false`)
	sent(t, w.Want("", "release-request cancel-step 7 --reason why --project qits", 0, "Step 7 is cancelled."), "POST "+run+`/cancel {"reason":"why"}`)
	w.Want("", "release-request cancel-step 7 --project qits", 1, "is busy; ask again in a moment (HTTP 503).")
	w.Want("", "release-request cancel-step 7 --project qits", 1, "Step 7 has ended, or is a publish step")
	sent(t, w.Want("", "release-request rerun-step 7 --project qits", 0, "Step 7 runs again: scope PIPELINE. again", "steps --request ci-rr-2"), "POST "+run+"/rerun")
	w.Want("", "release-request rerun-step 7 --project qits", 1, "Step 7 cannot run again now (HTTP 409).")
	for _, verb := range []string{"step", "cancel-step", "rerun-step"} {
		w.Want("", "release-request "+verb+" 07x --project qits", 2, "A step id is a whole number", "'07x' is not one")
		w.Want("", "release-request "+verb+" 7 --project no", 2, "No project")
	}
	w.Want("", "release-request step 0 --project qits", 2, "A step id is a whole number")
	w.Want("", "release-request step 9 --project qits", 1, "HTTP 501")
	w.Want("", "release-request step 7 --follow -o json --project qits", 2, "it takes no -o json")
	world(t, "GET "+at, `404 {}`).Want("", "release-request step 7 --project qits", 1, "Project qits has no step 7 (HTTP 404). `qits release-request --project qits steps` lists them.")
	w = world(t, "GET "+at, aStep+`,"state":"FAILED"}}`)
	w.Want("", "release-request step 7 --project qits", 0, "The log of step 7 could not be read:")
	w.Want("", "release-request step 7 --logs --project qits", 1, "HTTP 501")
	w.Want("", "release-request step 7 --logs --project qits -o json", 1, "HTTP 501")
	w.Handed = "x.y.z"
	w.Want("", "release-request step 7 --follow --project qits", 2, "a tool call cannot stream")
	w = world(t, "GET "+at, aStep+`,"state":"FAILED"}}`, "GET "+at, aStep+`,"state":"FAILED","finishedAt":"x"}}`, "GET "+run+"/log", `{"text":""}`)
	if out, _, _ := w.Run("", "release-request step 7 --project qits"); strings.Contains(out, "---") {
		t.Error(out)
	}
	w.Want("", "release-request step 7 --logs --project qits", 0, "(no output kept)")
	world(t, "GET "+at, aStep+`}}`, "GET "+run+"/log", `{"text":""}`).Want("", "release-request step 7 --logs --project qits", 0, "(no output yet)")
}

func TestPreparers(t *testing.T) {
	const path = "GET /release/api/preparers"
	w := world(t, path, `{"preparers":[
			{"targetName":"a","state":"READY","memoryHeldMb":10,"memoryAskedMb":20,"commands":[{"state":"RUNNING","requestQualifiedId":"ci-rr-1","phase":"QA","step":"checkout","startedAt":"2026-01-01T00:00:00Z"},{"state":"WAITING"}]},
			{"targetId":"0123456789","commands":[{"state":"WAITING","requestQualifiedId":"ci-rr-2","detail":"memory"}]},
			{"targetName":"c","memoryHeldMb":7},{"targetName":"d","detail":"starts"},{"targetName":"e"},
			{"targetName":"f","lastCommand":{"requestQualifiedId":"ci-rr-3","startedAt":"2026-01-01T00:00:00Z","finishedAt":"2026-01-01T00:01:05Z","state":"FAILED"}}]}`,
		path, `{"preparers":[]}`, path, `503 {}`)
	w.Want("", "release-request preparers", 0, "now: ci-rr-1 QA/checkout, ", "waiting: ci-rr-2 : memory", "01234567", "busy: holds 7 MB", "starts", "last: ci-rr-3 , 1m05s, FAILED")
	w.Want("", "release-request preparers", 0, "No release preparers.")
	w.Want("", "release-request preparers", 1, "ask again in a moment (HTTP 503)")
}

// The log of a running step comes from its container; when it ends, the kept
// log begins again.
func TestFollow(t *testing.T) {
	wait := poll
	poll = time.Millisecond
	t.Cleanup(func() { poll = wait })
	const line = "release-request step 7 --follow --project qits"
	at, log := "GET "+inP+"/steps/7", "GET "+repo+"/q/steps/7/log"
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
		"nothing in common":                 {[]string{at, running, at, over, log, page("LIVE", "c1", "", "a", "b"), log + "?after=c1", page("STORED", "", "", "x", "y")}, "a\nb\n--- the container is gone; the log, as kept when the step ended (it may repeat lines above) ---\nx\ny\n" + end},
	} {
		out, errs, exit := world(t, c.answers...).Run("", line)
		if _, got, _ := strings.Cut(out, begin); got != c.want || exit != 0 {
			t.Errorf("%s: exit %d %s\n got %q\nwant %q", name, exit, errs, got, c.want)
		}
	}
	world(t, at, running, at, "500 {}", log, page("LIVE", "", "")).Want("", line, 1, "HTTP 500")
	world(t, at, running).Want("", line, 1, "HTTP 501")
}
