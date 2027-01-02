package work

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
)

const (
	one  = "/projects/api/work/qits-1"
	full = `{"id":"u1","qualifiedId":"qits-1","projectSlug":"p1","archetype":"TICKET","status":"DROPPED","outcome":"DUPLICATE","title":"First","supersededByQualifiedId":"qits-9","supersededBy":"u9",` +
		`"blocked":true,"blockSource":"BOTH","blockReason":"no disk","blockedBy":"qits-8","tags":["RESERVED_FOR_HUMAN"],"assignee":"dev","parentQualifiedId":"qits-0","parent":"u0","position":2,"repositoryName":"a-service","repositoryId":"r1",` +
		`"description":"One\n\u001b[31mtwo","acceptanceCriteria":["it works"],"needs":[{"qualifiedId":"qits-2","status":"VERIFIED","currentStatus":"DONE","met":true},` +
		`{"qualifiedId":"qits-3","status":"DONE","currentStatus":"REFINED","met":false},{"qualifiedId":"qits-4","status":"DONE"},` +
		`{"kind":"RELEASE_REQUEST","state":"OPEN","qualifiedId":"a-rr-9","status":"FINALIZED","currentStatus":"PENDING","met":false},` +
		`{"kind":"BRANCH","state":"OPEN","qualifiedId":null,"project":"nodes","repository":"app","branch":"ticket/nodes-1","status":"LIVE","currentStatus":"","met":false},` +
		`{"kind":"BRANCH","state":"IMPOSSIBLE","reason":"it was deleted","project":"nodes","repository":"app","branch":"b","status":"LIVE","currentStatus":"FAILED","met":false},` +
		`{"kind":"DATE","state":"OPEN","at":"2099-01-01T09:00:00Z","status":"2099-01-01T09:00:00Z","currentStatus":"","met":false},` +
		`{"kind":"DATE","state":"MET","at":"2020-01-01T09:00:00Z","status":"2020-01-01T09:00:00Z","currentStatus":"","met":true}],"updatedAt":"2026-01-02T03:04:05Z"}`
	plain = `{"id":"u2","qualifiedId":"qits-22","archetype":"EPIC","status":"REPORTED","title":"Second","blocked":false}`
)

// asked checks the requests of a line that must succeed.
func asked(t *testing.T, w *clitest.World, stdin, line string, want []string, texts ...string) {
	t.Helper()
	if got := w.Want(stdin, line, 0, texts...); !slices.Equal(got, want) {
		t.Errorf("%s asks\n%s\nnot\n%s", line, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestList(t *testing.T) {
	const me = "GET /workspaces/api/agents/me"
	w := clitest.New(t, Commands, "GET /projects/api/projects/qits/work", `{"entities":[`+full+`,`+plain+`]}`,
		me, `{"id":"a1","name":"developer","projectId":"p1","project":"qits"}`,
		"GET /projects/api/work", `{"entities":[{"qualifiedId":"qits-22","projectSlug":"qits","archetype":"EPIC","status":"REPORTED","title":"Second"},`+
			`{"qualifiedId":"nodes-32","projectSlug":"nodes","archetype":"TICKET","status":"REFINED","title":"Third"}]}`)
	asked(t, w, "", "work list --project qits --archetype epic --status refined --parent qits-9 --tag x --outcome duplicate --by-priority --limit 3",
		[]string{"GET /projects/api/projects/qits/work?archetype=EPIC&status=REFINED&parent=qits-9&outcome=DUPLICATE&tag=x&order=priority&limit=3"},
		"ID       ARCHETYPE  STATUS               BLOCKED  NEEDS", "qits-1   TICKET     DROPPED (DUPLICATE)  yes      qits-3@DONE, qits-4@DONE, a-rr-9@FINALIZED, nodes/app:ticket/nodes-1@LIVE, nodes/app:b@LIVE (cannot be met), 2099-01-01 09:00:00 UTC  reserved for human  dev       First",
		"qits-22  EPIC       REPORTED             -        -")
	asked(t, w, "", "work list --assigned-to-me", []string{me, "GET /projects/api/work?assigneeId=a1&active=true"}, "qits-22   EPIC", "nodes-32  TICKET")
	asked(t, w, "", "work list --assigned-to-me --archetype ticket --status refined --by-priority --limit 5",
		[]string{me, "GET /projects/api/work?archetype=TICKET&status=REFINED&assigneeId=a1&active=true&order=priority&limit=5"}, "nodes-32")
	asked(t, w, "", "work list --assigned-to-me --project qits --parent qits-9 --outcome duplicate --tag x",
		[]string{me, "GET /projects/api/projects/qits/work?parent=qits-9&outcome=DUPLICATE&tag=x&assigneeId=a1&active=true"})
	asked(t, w, "", "work list --assigned-to-me --parent qits-9 --outcome duplicate --tag x",
		[]string{me, "GET /projects/api/work?parent=qits-9&outcome=DUPLICATE&tag=x&assigneeId=a1&active=true"})
	asked(t, w, "", "work list --unassigned", []string{me, "GET /projects/api/projects/qits/work?unassigned=true"})
	asked(t, w, "", "work list --assignee x --project qits -o json", []string{"GET /projects/api/projects/qits/work?assignee=x"}, `"title" : "First"`, `\u001B[31m`)
	// The issues of all projects (qits-5417); no other archetype, and not with a filter that means the agent's own project.
	all := clitest.New(t, Commands, "GET /projects/api/work", `{"entities":[`+strings.ReplaceAll(plain, "EPIC", "ISSUE")+`]}`,
		"GET /projects/api/projects/qits/work", `{"entities":[]}`, me, `{"id":"a1","project":"qits"}`)
	asked(t, all, "", "work list --archetype issue --status open --limit 5", []string{"GET /projects/api/work?archetype=ISSUE&status=OPEN&limit=5"}, "qits-22  ISSUE")
	asked(t, all, "", "work list --archetype ISSUE --assignee x", []string{"GET /projects/api/work?archetype=ISSUE&assignee=x"})
	asked(t, all, "", "work list --archetype ISSUE --project qits", []string{"GET /projects/api/projects/qits/work?archetype=ISSUE"})
	asked(t, all, "", "work list --archetype ISSUE --unassigned", []string{me, "GET /projects/api/projects/qits/work?archetype=ISSUE&unassigned=true"})
	// A list the service cut says so on stderr, whatever stdout prints; a whole one does not.
	cut := clitest.New(t, Commands, "GET /projects/api/work", `{"truncated":true,"entities":[`+plain+`]}`, "GET /projects/api/projects/qits/work", `{"truncated":true,"entities":[`+plain+`]}`)
	for _, line := range []string{"--archetype ISSUE", "--archetype ISSUE -o json", "--project qits --limit 1"} {
		out, errs, exit := cut.Run("", "work list "+line)
		if want := "The list was cut at 1; more items match. Narrow it with --status or --project, or set --limit (at most 200).\n"; exit != 0 || errs != want || !strings.Contains(out, "qits-22") {
			t.Errorf("%s: exit %d, %q, %q", line, exit, out, errs)
		}
	}
	if _, errs, _ := all.Run("", "work list --archetype ISSUE"); errs != "" {
		t.Errorf("a whole list says %q", errs)
	}
	for line, says := range map[string]string{
		"--archetype ticket":             "Name the project",
		"--status OPEN":                  "Name the project",
		"":                               "Name the project: --project <id, slug or name>. Only --archetype ISSUE and --assigned-to-me list all projects without it.\n",
		"--assigned-to-me --assignee x":  "exclude each other",
		"--assigned-to-me --unassigned":  "exclude each other",
		"--assignee x --unassigned":      "exclude each other",
		"--project qits --limit 201":     "--limit is at most 200",
		"--project qits --outcome wrong": "expected one of [DUPLICATE, ",
	} {
		if got := w.Want("", "work list "+line, 2, says); len(got) > 0 {
			t.Error(got)
		}
	}
	for answer, want := range map[string][3]string{
		"404 {}":                     {"--assigned-to-me is for a project's long-running agent", "does not know this caller"},
		`{"project":"p"}`:            {"without the agent's id", "501"},
		`{"id":"a","projectId":"p"}`: {"/projects/api/work?assigneeId=a&active=true answered HTTP 501", "does not know this caller"},
	} {
		w := clitest.New(t, Commands, me, answer)
		exit := 2
		if strings.Contains(want[0], "HTTP") { // a caller without a project is asked about all of them
			exit = 1
		}
		w.Want("", "work list --assigned-to-me", exit, want[0])
		_, errs, _ := w.Run("", "work list --unassigned")
		if !strings.Contains(errs, want[1]) {
			t.Errorf("%s: %s", answer, errs)
		}
	}
	clitest.New(t, Commands, me, "500 {}").Want("", "work list --assigned-to-me", 1, "HTTP 500")
	// What cannot be read is never "you hold nothing".
	for answer, says := range map[string]string{
		"404 {}": "answered HTTP 404, so qits-projects is older than this qits", "405 {}": "answered HTTP 405, so qits-projects is older",
		"500 {}": "HTTP 500", `{}`: "without a list of items", `{"entities":null}`: "without a list of items",
	} {
		w := clitest.New(t, Commands, me, `{"id":"a1"}`, "GET /projects/api/work", answer)
		w.Want("", "work list --assigned-to-me", 1, says, "!Nothing to show", "!ARCHETYPE")
	}
	clitest.New(t, Commands).Want("", "work list --project x", 1, "HTTP 501")
}

func TestDetailsNameTheCreator(t *testing.T) {
	const id = `"createdBy":"ab9c11c9-c970-4068-9016-fdba1978eb04"`
	for fields, want := range map[string]string{
		id + `,"createdByName":"dana"`: "created by  dana\n", id: "created by  -\n", `"createdBy":"scout"`: "created by  scout\n",
	} {
		w := clitest.New(t, Commands, "GET "+one, `{"id":"u1","qualifiedId":"qits-1",`+fields+`}`,
			"GET "+one+"/comments", `{"entries":[]}`, "GET "+one+"/children", `{"children":[]}`)
		out, errs, _ := w.Run("", "work details --entity qits-1")
		if !strings.Contains(out, want) {
			t.Errorf("%s: %s%s", fields, out, errs)
		}
	}
}

func TestDetails(t *testing.T) {
	answers := []string{"GET " + one, full, "GET " + one + "/comments", `{"entries":[{"comment":{"id":"c1","author":"a","authorAgentOf":"qits-5","body":"x\ny"}},{"comment":{"author":"b","authorName":"Bea"}},{}]}`,
		"GET " + one + "/children", `{"children":[` + plain + `]}`, "GET /projects/api/projects/p1/work", `{"entities":[{"qualifiedId":"qits-5","supersededByQualifiedId":"qits-1"},{"qualifiedId":"qits-6","supersededByQualifiedId":"qits-16","supersededBy":"u1"},{"qualifiedId":"qits-7"}]}`}
	w := clitest.New(t, Commands, append(answers[:8:8], "GET /projects/api/projects", `{"entries":[{"project":{"slug":"p1"}}]}`)...)
	reads := []string{"GET " + one, "GET " + one + "/comments", "GET " + one + "/children", "GET /projects/api/projects/p1/work?supersededBy=qits-1",
		"GET /projects/api/projects"}
	asked(t, w, "", "work --entity qits-1 details", reads, "TICKET qits-1\n", "parent        qits-0\n", "repository    a-service\n", "!u0", "!r1", "status        DROPPED (DUPLICATE)\n",
		"blocked       yes: no disk (by qits-8), agent waiting\n", "needs         qits-3 at DONE (now REFINED)\n              qits-4 at DONE\n              a-rr-9 at FINALIZED (now PENDING)\n"+
			"              nodes/app:ticket/nodes-1 at LIVE (in no release request yet)\n              nodes/app:b at LIVE (can no longer be met: it was deleted)\n"+
			"              2099-01-01 09:00:00 UTC\nneeds met     qits-2 at VERIFIED (now DONE)\n              2020-01-01 09:00:00 UTC (passed)\n",
		"duplicate of  qits-9\n", "Description:\n  One\n  two\n", "Acceptance criteria:\n  1. it works\n", "Comments (2):\n  -  qits-5's agent\n    x\n    y\n  -  Bea\n",
		"Children (1):\nID       ARCHETYPE", "Closes (1):\n", "\nqits-5 ", "!qits-6 ", "!qits-7 ")
	out, _, _ := w.Run("", "work details --entity qits-1 -o json")
	for _, part := range []string{"{\n  \"entity\" : {", `"comments" : [ {`, `"children" : [ {`, `"supersedes" : [ {`} {
		if !strings.Contains(out, part) {
			t.Error(part, out)
		}
	}
	w = clitest.New(t, Commands, append(answers[:6:6], "GET /projects/api/projects/p1/work", "500 {}")...)
	w.Want("", "work details --entity qits-1", 0, "The items this one closes could not be read: ", "Closes: could not be read.\n")
	w.Want("", "work details --entity qits-1 -o json", 0, `!"supersedes"`)
	w = clitest.New(t, Commands, "GET "+one, plain, "GET "+one+"/comments", `{}`, "GET "+one+"/children", `{}`)
	w.Want("", "work details --entity qits-1", 0, "blocked     no\n", "Description:\n  (none)\nComments: none.\nChildren: none.\nCloses: could not be read.\n")
	for i := range 3 {
		clitest.New(t, Commands, answers[:2*i]...).Want("", "work details --entity qits-1", 1, "HTTP 501")
	}
	clitest.New(t, Commands).Want("", "work details", 2, "--entity=<entity>")
}

func TestDetailsOfAGivenUpBranch(t *testing.T) {
	const row = `{"repository":"a-service","branch":"ticket/qits-1","commit":"0123456789abcdef0123456789abcdef01234567","keptRef":"refs/x","reason":"Not\u001b[31m wanted.","by":null,"at":"2026-01-02T03:04:05Z"}`
	for more, texts := range map[string][]string{
		``: {"!Given-up"}, `,"givenUpBranches":[]`: {"!Given-up"}, // a server that has none, or does not know them
		`,"givenUpBranches":[` + row + `]`: {"Given-up branches (1):\nREPOSITORY  BRANCH", "\na-service   ticket/qits-1  0123456789abcdef0123456789abcdef01234567  -   2026-01-02 03:04:05 UTC  Not", "!\x1b"},
	} {
		w := clitest.New(t, Commands, "GET "+one, `{"qualifiedId":"qits-1"`+more+`}`, "GET "+one+"/comments", `{}`, "GET "+one+"/children", `{}`)
		w.Want("", "work details --entity qits-1", 0, texts...)
	}
}

// The command comes from the service's spec. What it refuses must reach the reader.
func TestGiveUpABranch(t *testing.T) {
	const door, line = "POST " + one + "/given-up-branches", "work branch give-up --entity qits-1 --repository a-service --reason Unwanted"
	run := func(answer string) *clitest.World {
		w := clitest.New(t, Commands, door, answer)
		w.Shipped = true
		return w
	}
	w := run(`{"givenUp":{"repository":"a-service","branch":"ticket/qits-1","commit":"abc","keptRef":"refs/x","reason":"Unwanted","by":"dev","at":"2026-01-02T03:04:05Z"}}`)
	asked(t, w, "", line, []string{door + ` {"reason":"Unwanted","repository":"a-service"}`}, "ticket/qits-1", "abc", "dev")
	asked(t, w, "", line+" --branch ticket/qits-1-x -o json", []string{door + ` {"branch":"ticket/qits-1-x","reason":"Unwanted","repository":"a-service"}`}, `"keptRef" : "refs/x"`)
	w.Want("", "work branch give-up --entity qits-1 --repository a-service", 2, "--reason")
	w.Want("", "work branch give-up --entity qits-1 --reason x", 2, "--repository")
	for status, code := range map[string]string{"403": "", "404": "", "409": "BRANCH_IN_RELEASE", "409 ": "BRANCH_MOVED", "502": "COMMIT_NOT_KEPT", "503": ""} {
		answer := strings.TrimSpace(status) + ` {"message":"This is why, at commit abc."}`
		if code != "" {
			answer = strings.TrimSpace(status) + ` {"error":"` + code + `","message":"This is why, at commit abc."}`
		}
		w := run(answer)
		sent := slices.DeleteFunc(w.Want("", line, 1, "This is why, at commit abc.", strings.TrimSpace(status)), func(asked string) bool {
			return !strings.HasPrefix(asked, door) // a 404 also asks whether the spec is newer
		})
		if len(sent) != 1 {
			t.Errorf("%s is sent %d times", status, len(sent)) // a person sends it again, not the command
		}
	}
}

// An item of another project can name this one as its supersededBy.
func TestDetailsCloseAcrossProjects(t *testing.T) {
	answers := []string{"GET " + one, `{"qualifiedId":"qits-1","projectSlug":"qits"}`, "GET " + one + "/comments", `{}`, "GET " + one + "/children", `{}`,
		"GET /projects/api/projects/qits/work", `{"entities":[]}`,
		"GET /projects/api/projects", `{"entries":[{"project":{"slug":"qits"}},{"project":{"slug":"nodes"}}]}`}
	other := "GET /projects/api/projects/nodes/work"
	w := clitest.New(t, Commands, append(answers, other, `{"entities":[{"qualifiedId":"nodes-4","supersededByQualifiedId":"qits-1"}]}`)...)
	w.Want("", "work details --entity qits-1", 0, "Closes (1):\n", "\nnodes-4 ")
	for _, broken := range [][]string{append(answers, other, "500 {}"), append(answers[:8:8], "GET /projects/api/projects", "500 {}"), append(answers[:8:8], "GET /projects/api/projects", `{}`)} {
		clitest.New(t, Commands, broken...).Want("", "work details --entity qits-1", 0, "The items this one closes could not be read: ", "Closes: could not be read.\n")
	}
}

func TestBlocks(t *testing.T) {
	for more, want := range map[string]struct{ detail, cell string }{
		`"blocked":true`:                                                                                                               {"blocked     yes\n", "yes"},
		`"blocked":true,"blockSource":"AGENT_WAITING"`:                                                                                 {"blocked     yes (agent waiting)\n", "waiting"},
		`"blocked":true,"blockSource":"AGENT_WAITING","blockSources":["AGENT_WAITING","UNMET_NEEDS"]`:                                  {"blocked     yes (agent waiting), unmet needs\n", "waiting"},
		`"blocked":true,"blockSource":"UNMET_NEEDS","blockSources":["UNMET_NEEDS"],"blockReason":"Waiting on unmet needs: qits-3"`:     {"blocked     yes (unmet needs)\n", "needs"},
		`"blocked":true,"blockSource":"EXPLICIT","blockSources":["EXPLICIT","UNMET_NEEDS"],"blockReason":"no disk","blockedBy":"qits-8"`: {"blocked     yes: no disk (by qits-8), unmet needs\n", "yes"},
		`"blocked":true,"blockSource":"EXPLICIT","blockSources":["EXPLICIT","UNMET_NEEDS"]`:                                            {"blocked     yes, unmet needs\n", "yes"},
		`"blocked":true,"blockSource":"BOTH","blockSources":["EXPLICIT","AGENT_WAITING","UNMET_NEEDS"],"blockReason":"no disk","blockedBy":"qits-8"`: {
			"blocked     yes: no disk (by qits-8), agent waiting, unmet needs\n", "yes",
		},
		`"blocked":null`: {"!blocked", ""},
	} {
		w := clitest.New(t, Commands, "GET "+one, `{"id":"u1",`+more+`}`, "GET "+one+"/comments", `{}`, "GET "+one+"/children",
			`{"children":[{"id":"u3","qualifiedId":"qits-3","archetype":"TICKET","status":"REPORTED",`+more+`,"unmetNeeds":2}]}`)
		wants := []string{want.detail, "2 unmet"}
		if want.cell != "" {
			wants = append(wants, "BLOCKED", "qits-3  TICKET     REPORTED  "+want.cell+" ")
		}
		w.Want("", "work details --entity qits-1", 0, wants...)
	}
	w := clitest.New(t, Commands, "GET /projects/api/projects/qits/work", `{"entities":[`+
		`{"qualifiedId":"qits-1","archetype":"TICKET","status":"REPORTED","title":"A","blocked":true,"blockSource":"EXPLICIT"},`+
		`{"qualifiedId":"qits-2","archetype":"TICKET","status":"REPORTED","title":"B","blocked":true,"blockSource":"AGENT_WAITING"},`+
		`{"qualifiedId":"qits-3","archetype":"TICKET","status":"REPORTED","title":"C","blocked":true,"blockSource":"UNMET_NEEDS","blockSources":["UNMET_NEEDS"]},`+
		`{"qualifiedId":"qits-4","archetype":"TICKET","status":"REPORTED","title":"D","blocked":false}]}`)
	w.Want("", "work list --project qits", 0,
		"qits-1  TICKET     REPORTED  yes ",
		"qits-2  TICKET     REPORTED  waiting ",
		"qits-3  TICKET     REPORTED  needs ",
		"qits-4  TICKET     REPORTED  - ")
}

const (
	schemas = "/projects/api/work/archetypes/"
	spec    = `{"openapi":"3.1.0","paths":{"/projects/api/work/transition":{"post":{"requestBody":{"content":{"application/json":{"schema":{"title":"map"}}}}}},` +
		`"/projects/api/work/{id}/dossier":{"post":{"requestBody":{"content":{"application/json":{"schema":{"title":"new page","required":["title"]}}}}}},` +
		`"/projects/api/work/{id}/dossier/{page}":{"put":{"requestBody":{"content":{"application/json":{"schema":{"title":"old page"}}}}}},` +
		`"/projects/api/refinements/{id}/designs":{"post":{"requestBody":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/D"}}}}}}},"components":{"schemas":{"D":{"title":"a design"}}}}`
	openapi = "GET /projects/q/openapi"
)

func TestCreate(t *testing.T) {
	w := clitest.New(t, Commands, "GET "+schemas+"TICKET/schemas/create", `{"required":["title"],"title":"new"}`, "POST /projects/api/work", full)
	asked(t, w, "", "work create --archetype ticket", []string{"GET " + schemas + "TICKET/schemas/create"}, "nothing was sent", "Required: title.", `"title" : "new"`)
	asked(t, w, " ", "work create --archetype ticket -o json", []string{"GET " + schemas + "TICKET/schemas/create"}, "!nothing was sent")
	asked(t, w, `{"title":"a<b","n":1.50}`, "work create --archetype ticket", []string{`POST /projects/api/work {"title":"a<b","n":1.50,"archetype":"TICKET"}`}, "qits-1  TICKET")
	asked(t, w, `{"archetype":"Ticket"}`, "work create --archetype ticket", []string{`POST /projects/api/work {"archetype":"TICKET"}`})
	asked(t, w, `{"project":"qits","title":"Refine cache","inspiredBy":"qits-i-12","ideaRelation":"IMPLEMENTS"}`, "work create --archetype epic",
		[]string{`POST /projects/api/work {"project":"qits","title":"Refine cache","inspiredBy":"qits-i-12","ideaRelation":"IMPLEMENTS","archetype":"EPIC"}`}, "qits-1  TICKET")
	for _, c := range [][3]string{
		{`{"archetype":"EPIC"}`, "work create --archetype ticket", `The payload says "archetype": "EPIC", and --archetype says TICKET. Nothing was sent.`},
		{`{}`, "work create", "--archetype"}, {``, "work create", "--archetype"},
		{`[]`, "work create --archetype ticket", "must be a JSON object, not an array"}, {`{`, "work create --archetype ticket", "is not JSON"},
	} {
		if got := w.Want(c[0], c[1], 2, c[2]); len(got) > 0 {
			t.Error(got)
		}
	}
	w = clitest.New(t, Commands)
	w.Want("", "work create --archetype ticket", 1, "Nothing was sent. The payload's schema comes from the service (GET /projects/api/work/archetypes/TICKET/schemas/create)")
}

// `work update` was written in Go until qits-5133. The shipped index has it now,
// and its call stays what it was.
func TestUpdate(t *testing.T) {
	w := clitest.New(t, Commands, "PATCH "+one, full, "GET "+schemas+"TICKET/schemas/update", `{"title":"patch"}`)
	w.Shipped = true
	asked(t, w, "", "work update --entity qits-1", nil, "nothing was sent", "`qits work schema --archetype <type> --for update`", `"expectedAssignee" :`, `"ideaRelation" :`)
	asked(t, w, "", "work update", nil, `"expectedAssignee" :`, `"ideaRelation" :`)
	asked(t, w, `{"assignee":null}`, "work update --entity qits-1 -o json", []string{"PATCH " + one + ` {"assignee":null}`}, `"qualifiedId" : "qits-1"`)
	asked(t, w, `{"title":"b"}`, "work --entity qits-1 update", []string{"PATCH " + one + ` {"title":"b"}`}, "qits-1", "First")
	asked(t, w, `{"inspiredBy":"qits-i-12","ideaRelation":"IMPLEMENTS"}`, "work update --entity qits-1",
		[]string{"PATCH " + one + ` {"inspiredBy":"qits-i-12","ideaRelation":"IMPLEMENTS"}`}, "qits-1", "First")
	asked(t, w, `{"assignee":"ann"}`, "work update --entity qits-1 --overwrite-assignee", []string{"PATCH " + one + `?overwriteAssignee=true {"assignee":"ann"}`})
	asked(t, w, "", "work schema --archetype ticket --for update", []string{"GET " + schemas + "TICKET/schemas/update"}, `"title" : "patch"`)
	for _, c := range [][3]string{
		{`{}`, "work update", "--entity"}, {`[]`, "work update --entity qits-1", "must be a JSON object, not an array"}, {`{`, "work update --entity qits-1", "is not JSON"},
		{``, "work schema --archetype ticket", "--for"}, {``, "work schema --archetype ticket --for read", "expected one of [create, update, transition]"},
	} {
		if got := w.Want(c[0], c[1], 2, c[2]); len(got) > 0 {
			t.Error(got)
		}
	}
	const held = `qits-1 is assigned to dana, so nothing was changed. Send it with "overwriteAssignee": true.`
	said, _ := json.Marshal(map[string]string{"message": held, "error": "ASSIGNEE_HELD"})
	w = clitest.New(t, Commands, "PATCH "+one, "409 "+string(said))
	w.Shipped = true
	w.Want(`{"assignee":null}`, "work update --entity qits-1", 1, held, "!HTTP 409", "!ASSIGNEE_HELD")
}

// An older CLI has the command in Go. A newer document that has it too takes
// nothing away: the one in Go wins.
func TestCommandInGoWins(t *testing.T) {
	own := handwritten.Command{Command: index.Command{Command: "work update"}, Run: func(_ context.Context, call *handwritten.Call) error {
		fmt.Fprintln(call.Out, "in Go")
		return nil
	}}
	w := clitest.New(t, []handwritten.Command{own})
	w.Shipped = true
	asked(t, w, "", "work update", nil, "in Go")
}

func TestTransition(t *testing.T) {
	door := schemas + "FEATURE/schemas/transition"
	w := clitest.New(t, Commands, "GET "+one, full, "GET "+door, `{"required":["title","kind","membership","size"],"properties":{"title":{},"status":{},"membership":{"required":["parent","rank"]},"size":{"required":["w"]}}}`,
		"POST "+root+"/transition", `{"qits-1":`+full+`}`, openapi, spec)
	asked(t, w, "", "work transition --entity qits-1 --archetype feature", []string{"GET " + one, "GET " + door},
		"Required and missing (the item does not carry them yet): kind, membership.rank, size.w.\n",
		"Not carried: description, outcome, assignee, supersededBy, repositoryId, acceptanceCriteria have no slot on FEATURE.\n")
	asked(t, w, `{"archetype":"x","title":null,"membership":{"parent":"qits-7","position":null},"odd":1}`, "work transition --entity qits-1 --archetype feature",
		[]string{"GET " + one, "GET " + door, "POST " + root + `/transition {"qits-1":{"status":"DROPPED","membership":{"parent":"qits-7"},"archetype":"FEATURE"}}`},
		"acceptanceCriteria, odd have no slot on FEATURE and are not carried.\n", "qits-1  TICKET")
	asked(t, w, "", "work transition --map", []string{openapi + "?format=json"}, `"title" : "map"`)
	asked(t, w, `{"qits-1":{}}`, "work transition --map", []string{"POST " + root + `/transition {"qits-1":{}}`}, "qits-1  TICKET")
	asked(t, w, `{"expectedAssignee":"ann"}`, "work transition --entity qits-1 --archetype feature", []string{"GET " + one, "GET " + door,
		"POST " + root + `/transition {"qits-1":{"title":"First","status":"DROPPED","membership":{"parent":"qits-0","position":2},"expectedAssignee":"ann","archetype":"FEATURE"}}`})
	// Only the caller says that the holder may lose the item.
	asked(t, w, `{"qits-1":{}}`, "work transition --map --overwrite-assignee", []string{"POST " + root + `/transition?overwriteAssignee=true {"qits-1":{}}`})
	w.Want("{}", "work transition --entity qits-1 --archetype feature --overwrite-assignee", 0)
	w.Want("", "work transition --map --entity qits-1", 2, "--map takes no --entity")
	w.Want("", "work transition --entity qits-1", 2, "Name the archetype")
	w.Want("", "work transition --archetype epic", 2, "Name the entity")
	w = clitest.New(t, Commands, "GET "+one, full, "GET "+door, `{}`)
	w.Want("{}", "work transition --entity qits-1 --archetype feature", 1, "lists no properties")
	w = clitest.New(t, Commands, "GET "+one, `{"title":"a","status":"b"}`, "GET "+door, `{"properties":{"title":{}}}`)
	w.Want("{}", "work transition --entity qits-1 --archetype feature", 1, "status has no slot on FEATURE and is not carried.", "HTTP 501")
	w.Want("{}", "work transition --map", 1, "HTTP 501")
	w.Want("{}", "work transition --entity qits-1 --archetype epic", 1, "Nothing was sent. The payload's schema")
	clitest.New(t, Commands).Want("{}", "work transition --entity qits-1 --archetype epic", 1, "HTTP 501")
}

// What the item has goes back readably, and never without its repository.
func TestTransitionSendsNames(t *testing.T) {
	const item = `{"id":"u1","qualifiedId":"qits-1","archetype":"TASK","title":"T","status":"DROPPED","outcome":"DUPLICATE","supersededBy":"u9","supersededByQualifiedId":"qits-9",` +
		`"parent":"u0","parentQualifiedId":"qits-7","position":2,"repositoryId":"r1","repositoryName":`
	door, sent := "GET "+schemas+"TASK/schemas/transition", "POST "+root+"/transition "
	reads := []string{"GET " + one, door}
	world := func(name, properties string) *clitest.World {
		return clitest.New(t, Commands, "GET "+one, item+name+"}", door, `{"required":["title","repositoryId"],"properties":{"title":{},"status":{},"outcome":{},"supersededBy":{},"membership":{}`+properties+`}}`,
			"POST "+root+"/transition", `{"qits-1":`+plain+`}`)
	}
	const state = `{"qits-1":{"title":"T","status":"DROPPED","outcome":"DUPLICATE","supersededBy":"qits-9",`
	const at = `"membership":{"parent":"qits-7","position":2}`
	named, unnamed := world(`"a-service"`, `,"repositoryId":{}`), world("null", `,"repositoryId":{}`)
	asked(t, named, "{}", "work transition --entity qits-1 --archetype task", append(reads[:2:2], sent+state+`"repositoryId":"a-service",`+at+`,"archetype":"TASK"}}`))
	asked(t, unnamed, `{"repositoryId":"b"}`, "work transition --entity qits-1 --archetype task", append(reads[:2:2], sent+state+at+`,"repositoryId":"b","archetype":"TASK"}}`))
	asked(t, unnamed, "", "work transition --entity qits-1 --archetype task", reads, "Required and missing (the item does not carry them yet): repositoryId.\n")
	if got := unnamed.Want("{}", "work transition --entity qits-1 --archetype task", 1, "Nothing was sent. A TASK takes a repositoryId, and the platform names no repository for qits-1", `put "repositoryId" on stdin`); !slices.Equal(got, reads) {
		t.Error(got)
	}
	// null on stdin asks to clear it, and a target without a repository loses nothing.
	asked(t, unnamed, `{"repositoryId":null}`, "work transition --entity qits-1 --archetype task", append(reads[:2:2], sent+state+at+`,"archetype":"TASK"}}`))
	asked(t, world("null", ""), "{}", "work transition --entity qits-1 --archetype task", append(reads[:2:2], sent+state+at+`,"archetype":"TASK"}}`))
}

func TestDetailsOfATask(t *testing.T) {
	for name, want := range map[string]string{`"a-service"`: "repository  a-service\n", "null": "repository  -\n"} {
		w := clitest.New(t, Commands, "GET "+one, `{"qualifiedId":"qits-1","archetype":"TASK","repositoryId":"r1","repositoryName":`+name+`}`,
			"GET "+one+"/comments", `{}`, "GET "+one+"/children", `{}`)
		w.Want("", "work details --entity qits-1", 0, want, "!r1")
	}
}

func TestStatus(t *testing.T) {
	registry := "GET " + root + "/archetypes"
	w := clitest.New(t, Commands, "GET "+one, `{"archetype":"TICKET","status":"OPEN","qualifiedId":"qits-1"}`, "POST "+one+"/status", full, registry,
		`{"archetypes":[{"archetype":"EPIC"},{"archetype":"TICKET","lifecycle":["OPEN"],"transitions":{"OPEN":[{"to":"REFINED"},"DROPPED"]}}]}`)
	asked(t, w, "", "work status --entity qits-1", []string{"GET " + one, registry}, "Current status: OPEN. Open moves: REFINED, DROPPED.", `DROPPED takes "outcome"`,
		`"title" : "TICKET status move from OPEN"`, `"enum" : [ "REFINED", "DROPPED" ]`, `"WONT_DO"`, `"allOf"`)
	asked(t, w, `{"target":"REFINED"}`, "work status --entity qits-1", []string{"GET " + one, registry, "POST " + one + `/status {"target":"REFINED"}`}, "qits-1  TICKET")
	w = clitest.New(t, Commands, "GET "+one, `{"archetype":"TICKET","status":"DONE"}`, registry, `{"archetypes":[{"archetype":"TICKET","lifecycle":["DONE"]}]}`)
	w.Want("", "work status --entity qits-1", 0, "Open moves: none.", `"enum" : [ ]`, "!allOf")
	w = clitest.New(t, Commands, "GET "+one, `{"archetype":"NOTE"}`, registry, `{"archetypes":[]}`)
	w.Want("{}", "work status --entity qits-1", 2, "qits-1 is a NOTE, and the service's archetype registry gives it no lifecycle")
	w = clitest.New(t, Commands, "GET "+one, `{}`)
	w.Want("", "work status --entity qits-1", 1, "HTTP 501")
	clitest.New(t, Commands).Want("", "work status --entity qits-1", 1, "HTTP 501")
	w.Want("", "work status", 2, "--entity")
}

func TestDossierList(t *testing.T) {
	const resp = `{"pages":[` +
		`{"id":"p1","slug":"scope","title":"Scope","position":0,"body":"secret body","size":139,"large":false,"attachmentId":"att-1","version":1,"createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-01T00:00:00Z"},` +
		`{"id":"p2","slug":"huge","title":"Huge page","position":1,"size":131072,"large":true,"attachmentId":"att-2","version":3,"createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-02T03:04:05Z"}` +
		`]}`
	const smallOnly = `{"pages":[{"id":"p1","slug":"scope","title":"Scope","position":0,"size":1536,"large":false,"attachmentId":"att-1","version":0,"createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-01T00:00:00Z"}]}`
	const path = "GET " + one + "/dossier?includeBody=false"

	w := clitest.New(t, Commands, path, resp)
	asked(t, w, "", "work dossier list --entity qits-1", []string{path},
		"POSITION  SLUG   TITLE      SIZE               VERSION  UPDATED AT",
		"0         scope  Scope      139 B              1        2026-01-01 00:00:00 UTC",
		"1         huge   Huge page  128.0 KiB [large]  3        2026-01-02 03:04:05 UTC",
		"Large page huge (128.0 KiB): read with `qits work dossier get --entity qits-1 --page huge` or download with `qits work attachments download --entity qits-1 --attachment att-2 --output <file>`.",
		"!secret body",
	)
	asked(t, w, "", "work dossier list --entity qits-1 -o json", []string{path},
		`"size" : 139`, `"large" : false`, `"attachmentId" : "att-1"`,
		`"size" : 131072`, `"large" : true`, `"attachmentId" : "att-2"`,
		`!"body"`, `!secret body`,
	)
	w.Want("", "work dossier list", 2, "--entity")
	w.Want("", "work dossier list --entity qits-2", 1, "HTTP 501")

	wSmall := clitest.New(t, Commands, path, smallOnly)
	asked(t, wSmall, "", "work dossier list --entity qits-1", []string{path},
		"1.5 KiB", "!Large page", "![large]",
	)
}

func TestDossier(t *testing.T) {
	w := clitest.New(t, Commands, openapi, spec, "POST "+one+"/dossier", `{"slug":"a","version":1}`, "PUT "+one+"/dossier/a%2Fb", `{"slug":"a","version":2}`)
	asked(t, w, "", "work dossier put", []string{openapi + "?format=json"}, "Required: title.", `"title" : "new page"`, "POST /projects/api/work/{qualifiedId}/dossier, application/json.")
	asked(t, w, "", "work dossier put --page a", []string{openapi + "?format=json"}, `"title" : "old page"`)
	asked(t, w, `{"title":"a"}`, "work dossier put --entity qits-1", []string{"POST " + one + `/dossier {"title":"a"}`}, "version   1\n")
	asked(t, w, `{"version":1}`, "work dossier put --entity qits-1 --page a/b", []string{"PUT " + one + `/dossier/a%2Fb {"version":1}`}, "version   2\n")
	w.Want("{}", "work dossier put", 2, "--entity")
	w.Want("{}", "work dossier put --entity qits-2", 1, "HTTP 501")
	clitest.New(t, Commands).Want("", "work dossier put", 1, "comes from the service's OpenAPI document (/projects/q/openapi), which could not be read")
	clitest.New(t, Commands, openapi, `{"openapi":"3.1.0","paths":{"/x":{}}}`).Want("", "work dossier put", 1, "describes no body for POST")
	clitest.New(t, Commands, openapi, "nonsense").Want("", "work dossier put", 1, "is no OpenAPI document")
}

func TestPutDesign(t *testing.T) {
	const at = "/projects/api/refinements/qits-1/designs"
	w := clitest.New(t, Commands, openapi, spec, "POST "+at, `{"id":"d2"}`, "PUT "+at+"/d1", `{"id":"d1","html":"<p>\n</p>"}`)
	asked(t, w, "{}", "work --entity qits-1 design put", []string{"POST " + at + " {}"}, "id       d2\n")
	asked(t, w, "{}", "work design put --entity qits-1 --design d1", []string{"PUT " + at + "/d1 {}"}, "id       d1\n", "\n\n<p>\n</p>\n")
	asked(t, w, "", "work design put", []string{openapi + "?format=json"}, `"title" : "a design"`)
	w.Want("[]", "work design put --entity qits-1", 2, "must be a JSON object")
	w.Want("{}", "work design put --entity qits-2", 1, "HTTP 501")
}

func TestDetailsOfIdeaRelation(t *testing.T) {
	for fields, want := range map[string]string{
		`"inspiredByQualifiedId":"qits-i-12","ideaRelation":"IMPLEMENTS"`:  "idea        qits-i-12 (IMPLEMENTS)\n",
		`"inspiredByQualifiedId":"qits-i-12","ideaRelation":"INSPIRED_BY"`: "idea        qits-i-12 (INSPIRED_BY)\n",
		`"inspiredByQualifiedId":"qits-i-12"`:                              "idea        qits-i-12\n",
		``:                                                                 "!idea ",
	} {
		more := ""
		if fields != "" {
			more = "," + fields
		}
		w := clitest.New(t, Commands, "GET "+one, `{"qualifiedId":"qits-1","archetype":"EPIC"`+more+`}`,
			"GET "+one+"/comments", `{}`, "GET "+one+"/children", `{}`)
		w.Want("", "work details --entity qits-1", 0, want)
	}
}

func TestSpawn(t *testing.T) {
	const idea, door = "GET /projects/api/ideas/qits-i-1", "GET " + schemas + "EPIC/schemas/create"
	w := clitest.New(t, Commands, idea, `{"id":"i","qualifiedId":"qits-i-1","projectId":"p","projectSlug":"qits","title":"T","description":"D"}`, door, `{"required":["title","impetus"],"properties":{"title":{}}}`, "POST "+root, plain)
	asked(t, w, "", "ideas spawn --entity qits-i-1 --archetype epic", []string{idea, door}, "Filled in from the idea: project, title, description, inspiredBy, ideaRelation.", "(put them on stdin): impetus.")
	asked(t, w, `{"description":null,"impetus":"x"}`, "ideas spawn --entity qits-i-1 --archetype EPIC",
		[]string{idea, "POST " + root + ` {"project":"qits","title":"T","inspiredBy":"qits-i-1","ideaRelation":"INSPIRED_BY","impetus":"x","archetype":"EPIC"}`}, "qits-22  EPIC")
	asked(t, w, `{"impetus":"x"}`, "ideas spawn --entity qits-i-1 --archetype epic --relation implements",
		[]string{idea, "POST " + root + ` {"project":"qits","title":"T","description":"D","inspiredBy":"qits-i-1","ideaRelation":"IMPLEMENTS","impetus":"x","archetype":"EPIC"}`}, "qits-22  EPIC")
	asked(t, w, `{"ideaRelation":"implements","impetus":"x"}`, "ideas spawn --entity qits-i-1 --archetype epic --relation IMPLEMENTS",
		[]string{idea, "POST " + root + ` {"project":"qits","title":"T","description":"D","inspiredBy":"qits-i-1","ideaRelation":"IMPLEMENTS","impetus":"x","archetype":"EPIC"}`}, "qits-22  EPIC")
	asked(t, w, `{"ideaRelation":"IMPLEMENTS","impetus":"x"}`, "ideas spawn --entity qits-i-1 --archetype epic",
		[]string{idea, "POST " + root + ` {"project":"qits","title":"T","description":"D","inspiredBy":"qits-i-1","ideaRelation":"IMPLEMENTS","impetus":"x","archetype":"EPIC"}`}, "qits-22  EPIC")
	w.Want(`{"archetype":"TICKET"}`, "ideas spawn --entity qits-i-1 --archetype epic", 2, "and --archetype says EPIC")
	w.Want(`{"ideaRelation":"INSPIRED_BY"}`, "ideas spawn --entity qits-i-1 --archetype epic --relation implements", 2, "and --relation says IMPLEMENTS")
	w.Want("", "ideas spawn --entity qits-i-1 --archetype epic --relation wrong", 2, "expected one of [INSPIRED_BY, IMPLEMENTS]")
	w.Want("", "ideas spawn --entity qits-i-1 --archetype task", 2, "expected one of [EPIC, TICKET]")
	w.Want("", "ideas spawn --archetype epic", 2, "--entity")
	clitest.New(t, Commands).Want("", "ideas spawn --entity qits-i-1 --archetype epic", 1, "HTTP 501")
	clitest.New(t, Commands, idea, "{}").Want("", "ideas spawn --entity qits-i-1 --archetype epic", 1, "Nothing was sent. The platform answered the idea without")
	clitest.New(t, Commands, idea, `{"qualifiedId":"qits-i-1","projectSlug":"qits"}`, door, "{}").Want("", "ideas spawn --entity qits-i-1 --archetype epic", 1, "lists no properties")
}
