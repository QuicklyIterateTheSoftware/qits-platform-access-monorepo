package work

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
)

const (
	one  = "/projects/api/work/qits-1"
	full = `{"id":"u1","qualifiedId":"qits-1","projectId":"p1","archetype":"TICKET","status":"DROPPED","outcome":"DUPLICATE","title":"First","supersededBy":"qits-9",` +
		`"blocked":true,"blockSource":"BOTH","blockReason":"no disk","blockedBy":"qits-8","tags":["RESERVED_FOR_HUMAN"],"assignee":"dev","parent":"u0","position":2,"repositoryId":"r1",` +
		`"description":"One\n\u001b[31mtwo","acceptanceCriteria":["it works"],"needs":[{"qualifiedId":"qits-2","status":"VERIFIED","currentStatus":"DONE","met":true},` +
		`{"qualifiedId":"qits-3","status":"DONE","currentStatus":"REFINED","met":false},{"qualifiedId":"qits-4","status":"DONE"}],"updatedAt":"2026-01-02T03:04:05Z"}`
	plain = `{"id":"u2","archetype":"EPIC","status":"REPORTED","title":"Second","blocked":false}`
	room  = `{"refinement":{"id":7,"entityId":"u1","label":"room","runtimeStatus":"RUNNING"}}`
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
		"GET /projects/api/projects/p1/work", `{"entities":[]}`, me, `{"name":"developer","projectId":"p1","project":"qits"}`)
	asked(t, w, "", "work list --project qits --archetype epic --status refined --parent qits-9 --tag x --outcome duplicate --by-priority --limit 3",
		[]string{"GET /projects/api/projects/qits/work?archetype=EPIC&status=REFINED&parent=qits-9&outcome=DUPLICATE&tag=x&order=priority&limit=3"},
		"ID      ARCHETYPE  STATUS               BLOCKED  NEEDS", "qits-1  TICKET     DROPPED (DUPLICATE)  yes      qits-3@DONE, qits-4@DONE  reserved for human  dev       First",
		"u2      EPIC       REPORTED             -        -")
	asked(t, w, "", "work list --assigned-to-me", []string{me, "GET /projects/api/projects/p1/work?assignee=developer&active=true"}, "Nothing to show.")
	asked(t, w, "", "work list --unassigned", []string{me, "GET /projects/api/projects/p1/work?unassigned=true"})
	asked(t, w, "", "work list --assignee x --project qits -o json", []string{"GET /projects/api/projects/qits/work?assignee=x"}, `"title" : "First"`, `\u001B[31m`)
	for line, says := range map[string]string{
		"":                               "Name the project: --project <id, slug or name>.\n",
		"--assigned-to-me --assignee x":  "is --assignee <your name>",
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
		"404 {}":            {"--assigned-to-me is for a project's long-running agent", "does not know this caller"},
		`{"projectId":"p"}`: {"without the agent's name", "501"},
		`{"name":"a"}`:      {"without the agent's project", "does not know this caller"},
	} {
		w := clitest.New(t, Commands, me, answer)
		w.Want("", "work list --assigned-to-me", 2, want[0])
		_, errs, _ := w.Run("", "work list --unassigned")
		if !strings.Contains(errs, want[1]) {
			t.Errorf("%s: %s", answer, errs)
		}
	}
	clitest.New(t, Commands, me, "500 {}").Want("", "work list --assigned-to-me", 1, "HTTP 500")
	clitest.New(t, Commands).Want("", "work list --project x", 1, "HTTP 501")
}

func TestDetails(t *testing.T) {
	answers := []string{"GET " + one, full, "GET " + one + "/comments", `{"entries":[{"comment":{"id":"c1","author":"a","authorAgentOf":"qits-5","body":"x\ny"}},{"comment":{"author":"b"}},{}]}`,
		"GET " + one + "/children", `{"children":[` + plain + `]}`, "GET /projects/api/projects/p1/work", `{"entities":[{"id":"u5","supersededBy":"u1"},{"id":"u6","supersededBy":"other"},{"id":"u7"}]}`}
	w := clitest.New(t, Commands, answers...)
	reads := []string{"GET " + one, "GET " + one + "/comments", "GET " + one + "/children", "GET /projects/api/projects/p1/work?supersededBy=qits-1"}
	asked(t, w, "", "work --entity qits-1 details", reads, "TICKET qits-1  (u1)\n", "status        DROPPED (DUPLICATE)\n",
		"blocked       yes: no disk (by qits-8), agent waiting\n", "needs         qits-3 at DONE (now REFINED)\n              qits-4 at DONE\nneeds met     qits-2 at VERIFIED (now DONE)\n",
		"duplicate of  qits-9\n", "Description:\n  One\n  two\n", "Acceptance criteria:\n  1. it works\n", "Comments (2):\n  -  qits-5's agent\n    x\n    y\n  -  b\n",
		"Children (1):\nID  ARCHETYPE", "Closes (1):\n", "!u6")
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

func TestBlocks(t *testing.T) {
	for more, want := range map[string]string{
		`"blocked":true`: "blocked     yes\n", `"blocked":true,"blockSource":"AGENT_WAITING"`: "blocked     yes (agent waiting)\n", `"blocked":null`: "!blocked"} {
		w := clitest.New(t, Commands, "GET "+one, `{"id":"u1",`+more+`}`, "GET "+one+"/comments", `{}`, "GET "+one+"/children", `{"children":[{"id":"u3",`+more+`,"unmetNeeds":2}]}`)
		w.Want("", "work details --entity qits-1", 0, want, "2 unmet")
	}
}

const (
	schemas = "/projects/api/work/archetypes/"
	spec    = `{"openapi":"3.1.0","paths":{"/projects/api/work/transition":{"post":{"requestBody":{"content":{"application/json":{"schema":{"title":"map"}}}}}},` +
		`"/projects/api/work/{id}/dossier":{"post":{"requestBody":{"content":{"application/json":{"schema":{"title":"new page","required":["title"]}}}}}},` +
		`"/projects/api/work/{id}/dossier/{page}":{"put":{"requestBody":{"content":{"application/json":{"schema":{"title":"old page"}}}}}},` +
		`"/projects/api/refinements/{id}/designs":{"post":{"requestBody":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/D"}}}}}}},"components":{"schemas":{"D":{"title":"a design"}}}}`
	openapi = "GET /projects/q/openapi"
)

func TestCreateAndUpdate(t *testing.T) {
	w := clitest.New(t, Commands, "GET "+schemas+"TICKET/schemas/create", `{"required":["title"],"title":"new"}`, "GET "+schemas+"TICKET/schemas/update", `{"title":"patch"}`,
		"POST /projects/api/work", full, "GET "+one, full, "PATCH "+one, full)
	asked(t, w, "", "work create --archetype ticket", []string{"GET " + schemas + "TICKET/schemas/create"}, "nothing was sent", "Required: title.", `"title" : "new"`)
	asked(t, w, " ", "work create --archetype ticket -o json", []string{"GET " + schemas + "TICKET/schemas/create"}, "!nothing was sent")
	asked(t, w, `{"title":"a<b","n":1.50}`, "work create --archetype ticket", []string{`POST /projects/api/work {"title":"a<b","n":1.50,"archetype":"TICKET"}`}, "qits-1  TICKET")
	asked(t, w, `{"archetype":"Ticket"}`, "work create --archetype ticket", []string{`POST /projects/api/work {"archetype":"TICKET"}`})
	asked(t, w, "", "work update --entity qits-1", []string{"GET " + one, "GET " + schemas + "TICKET/schemas/update"}, `"title" : "patch"`)
	asked(t, w, `{"assignee":null}`, "work update --entity qits-1 -o json", []string{"PATCH " + one + ` {"assignee":null}`}, `"qualifiedId" : "qits-1"`)
	for _, c := range [][3]string{
		{`{"archetype":"EPIC"}`, "work create --archetype ticket", `The payload says "archetype": "EPIC", and --archetype says TICKET. Nothing was sent.`},
		{`{}`, "work create", "--archetype"}, {``, "work create", "--archetype"}, {``, "work update", "--entity"}, {`{}`, "work update", "--entity"},
		{`[]`, "work update --entity qits-1", "must be a JSON object, not an array"}, {`{`, "work create --archetype ticket", "is not JSON"},
	} {
		if got := w.Want(c[0], c[1], 2, c[2]); len(got) > 0 {
			t.Error(got)
		}
	}
	w = clitest.New(t, Commands)
	w.Want("", "work create --archetype ticket", 1, "Nothing was sent. The payload's schema comes from the service (GET /projects/api/work/archetypes/TICKET/schemas/create)")
	w.Want("", "work update --entity qits-1", 1, "HTTP 501")
	w.Want("{}", "work update --entity qits-1", 1, "HTTP 501")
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

func TestTheRoom(t *testing.T) {
	const its = "GET " + one + "/refinement"
	const at = "/projects/api/refinements/7"
	const image = `{"id":"i1","label":"sketch","inUse":true}`
	w := clitest.New(t, Commands, its, room, openapi, spec, "POST "+one+"/refinement", room, "POST "+at+"/ensure-container", `{"refinement":{"id":7},"technicalProcessId":"t1"}`,
		"POST "+at+"/discard", `{"success":true}`, "POST "+at+"/ensure", room, "POST "+at+"/stop", room,
		"GET "+at+"/prompt-draft", `{"draft":{"promptVersion":3,"content":"a\nb"}}`, "PUT "+at+"/prompt-draft", `{"draft":null}`, "DELETE "+at+"/prompt-draft", "204 ",
		"GET "+at+"/prompt-attachments", `{"attachments":[`+image+`]}`, "POST "+at+"/prompt-attachments", image, "PUT "+at+"/prompt-attachments/i1", image, "DELETE "+at+"/prompt-attachments/i1", "204 ",
		"GET "+at+"/designs", `{"designs":[{"id":"d1","title":"A page"}]}`, "GET "+at+"/designs/d1", `{"id":"d1","html":"<p>\n</p>"}`, "POST "+at+"/designs", `{"id":"d2"}`,
		"PUT "+at+"/designs/d1", `{"id":"d1"}`, "DELETE "+at+"/designs/d1", "204 ")
	for _, c := range []struct {
		stdin, line, request string
		texts                []string
	}{
		{"", "refinement discard", "POST " + at + "/discard", []string{"Discarded the refinement room of qits-1.\n"}},
		{"", "refinement start", "POST " + at + "/ensure", []string{"ID  ENTITY  LABEL  STATUS\n7   u1      room   RUNNING\n"}},
		{"", "refinement stop", "POST " + at + "/stop", nil},
		{"", "refinement prompt show", "GET " + at + "/prompt-draft", []string{"version  3\nupdated  -\n\na\nb\n"}},
		{`{"content":"x"}`, "refinement prompt save", "PUT " + at + `/prompt-draft {"content":"x"}`, []string{"The room has no saved prompt."}},
		{"", "refinement prompt discard", "DELETE " + at + "/prompt-draft", []string{"Discarded the prompt of the refinement room of qits-1."}},
		{"", "refinement prompt discard -o json", "DELETE " + at + "/prompt-draft", []string{"null\n"}},
		{"", "refinement images list", "GET " + at + "/prompt-attachments", []string{"i1  sketch  -       -     yes"}},
		{"{}", "refinement images add", "POST " + at + "/prompt-attachments {}", []string{"i1  sketch"}},
		{"{}", "refinement images replace --image i1", "PUT " + at + "/prompt-attachments/i1 {}", []string{"i1  sketch"}},
		{"", "refinement images delete --image i1", "DELETE " + at + "/prompt-attachments/i1", []string{"Deleted image i1.\n"}},
		{"", "design list", "GET " + at + "/designs", []string{"d1  A page"}},
		{"", "design get --design d1", "GET " + at + "/designs/d1", []string{"\n\n<p>\n</p>\n"}},
		{"{}", "design put", "POST " + at + "/designs {}", []string{"id       d2\n"}},
		{"{}", "design put --design d1", "PUT " + at + "/designs/d1 {}", []string{"id       d1\n"}},
		{"", "design delete --design d1", "DELETE " + at + "/designs/d1", []string{"Deleted design d1.\n"}},
	} {
		asked(t, w, c.stdin, "work --entity qits-1 "+c.line, []string{its, c.request}, c.texts...)
	}
	asked(t, w, "", "work refinement open --entity qits-1", []string{"POST " + one + "/refinement", "POST " + at + "/ensure-container"}, "\n\nTechnical process: t1\n")
	asked(t, w, "", "work design put", []string{openapi + "?format=json"}, `"title" : "a design"`)
	w.Want("[]", "work design put --entity qits-1", 2, "must be a JSON object")

	none := clitest.New(t, Commands, its, `{"refinement":null}`, "POST "+one+"/refinement", `{}`)
	none.Want("", "work design list --entity qits-1", 1, "No refinement is open for qits-1, so it has no designs.")
	for _, line := range []string{"refinement discard", "refinement stop", "refinement prompt show"} {
		none.Want("", "work --entity qits-1 "+line, 1, "No refinement is open for qits-1.")
	}
	none.Want("{}", "work refinement images add --entity qits-1", 1, "No refinement is open for qits-1.")
	none.Want("", "work refinement open --entity qits-1", 1, "answered the open with no room")
	clitest.New(t, Commands, "POST "+one+"/refinement", room).Want("", "work refinement open --entity qits-1", 1, "HTTP 501")
	clitest.New(t, Commands).Want("", "work refinement open --entity qits-1", 1, "HTTP 501")
}

func TestSpawn(t *testing.T) {
	const idea, door = "GET /projects/api/ideas/qits-i-1", "GET " + schemas + "EPIC/schemas/create"
	w := clitest.New(t, Commands, idea, `{"id":"i","projectId":"p","title":"T","description":"D"}`, door, `{"required":["title","impetus"],"properties":{"title":{}}}`, "POST "+root, plain)
	asked(t, w, "", "ideas spawn --entity qits-i-1 --archetype epic", []string{idea, door}, "Filled in from the idea: project, title, description, inspiredBy.", "(put them on stdin): impetus.")
	asked(t, w, `{"description":null,"impetus":"x"}`, "ideas spawn --entity qits-i-1 --archetype EPIC",
		[]string{idea, "POST " + root + ` {"project":"p","title":"T","inspiredBy":"i","impetus":"x","archetype":"EPIC"}`}, "u2  EPIC")
	w.Want(`{"archetype":"TICKET"}`, "ideas spawn --entity qits-i-1 --archetype epic", 2, "and --archetype says EPIC")
	w.Want("", "ideas spawn --entity qits-i-1 --archetype task", 2, "expected one of [EPIC, TICKET]")
	w.Want("", "ideas spawn --archetype epic", 2, "--entity")
	clitest.New(t, Commands).Want("", "ideas spawn --entity qits-i-1 --archetype epic", 1, "HTTP 501")
	clitest.New(t, Commands, idea, "{}").Want("", "ideas spawn --entity qits-i-1 --archetype epic", 1, "Nothing was sent.")
	clitest.New(t, Commands, idea, "{}", door, "{}").Want("", "ideas spawn --entity qits-i-1 --archetype epic", 1, "lists no properties")
}

func TestPitch(t *testing.T) {
	const at = "GET /projects/api/pitches/p1"
	w := clitest.New(t, Commands, at, `{"id":"p1","kind":"DATA","viewport":"PHONE","colorScheme":"DARK","manifestVersion":4,"repositoryName":"r","repositoryId":"1","note":"n1","versions":[{"number":1,"htmlBytes":5}]}`,
		at+"/versions/latest", `{"html":"<p>"}`, at+"/versions/2", `{"html":"<i>"}`)
	asked(t, w, "", "pitches show --pitch p1", []string{at}, "repository  r (1)\n", "freeze      DATA, PHONE, DARK, manifest 4\n", "Note:\n  n1\nVersions:\nVERSION  BYTES", "!archived")
	asked(t, w, "", "pitches --pitch p1 show --number LATEST", []string{at + "/versions/latest"}, "<p>\n")
	asked(t, w, "", "pitches show --pitch p1 --number 2 -o json", []string{at + "/versions/2"}, `"html" : "<i>"`)
	for _, number := range []string{"0", "x", "1234567890"} {
		w.Want("", fmt.Sprintf("pitches show --pitch p1 --number %s", number), 2, "--number is a number from 1, or latest")
	}
	w.Want("", "pitches show --pitch p1 --number 9", 1, "HTTP 501")
	w.Want("", "pitches show --pitch p2", 1, "HTTP 501")
}
