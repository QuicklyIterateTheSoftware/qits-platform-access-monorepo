package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/nodes"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/work"
)

func names(t *testing.T, session *mcp.ClientSession) string {
	t.Helper()
	list, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
	}
	if list.NextCursor != "" {
		t.Error("more than one page")
	}
	return strings.Join(names, " ")
}

// testdata/java-orchestrator.json is what mcp.qits listed on 2026-12-22.
func TestToolsAreThoseOfTheJavaService(t *testing.T) {
	raw, err := os.ReadFile("testdata/java-orchestrator.json")
	if err != nil {
		t.Fatal(err)
	}
	var java []struct {
		Name        string
		InputSchema map[string]any
	}
	if err := json.Unmarshal(raw, &java); err != nil {
		t.Fatal(err)
	}
	shipped, err := index.Shipped()
	if err != nil {
		t.Fatal(err)
	}
	commands, _ := index.Commands(shipped.Services, index.Index{})
	tools, _ := toolsOf(command.NewTree(commands, shipped.Services), nil)
	for _, want := range java {
		i := slices.IndexFunc(tools, func(made tool) bool { return made.name == want.Name })
		if i < 0 {
			t.Errorf("no tool %s", want.Name)
			continue
		}
		var got map[string]any
		if json.Unmarshal(tools[i].schema, &got) != nil || !reflect.DeepEqual(got, want.InputSchema) {
			t.Errorf("%s:\n%s\nwant %v", want.Name, tools[i].schema, want.InputSchema)
		}
	}
}

func TestSchemasAndDescriptions(t *testing.T) {
	w := newWorld(t)
	list, err := w.alice().ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	properties := map[string]string{}
	for _, tool := range list.Tools {
		var schema struct{ Properties, Required json.RawMessage }
		raw, _ := json.Marshal(tool.InputSchema)
		_ = json.Unmarshal(raw, &schema)
		properties[tool.Name] = string(schema.Properties) + string(schema.Required)
		if tool.Name == "parts_list" && tool.Description != "List the parts of a shelf\n\nExamples:\n  qits parts list lab --limit 5\n\n- A shelf nobody knows is HTTP 404." {
			t.Error(tool.Description)
		}
		if tool.Name == "parts_add" && tool.Description != "Add a part\n\n"+payloadHint {
			t.Error(tool.Description)
		}
	}
	output := `"output":{"default":"json","description":"` + outputHelp + `","type":"string"}`
	for name, want := range map[string]string{
		// A fixed argument is none; a default shows.
		"parts_list": `{"bodies":{"default":false,"type":"boolean"},"limit":{"description":"At most this many.","type":"integer"},` + output +
			`,"shelf":{"description":"The shelf's id.","type":"string"},"tag":{"description":"Only with these tags.","items":{"enum":["new","old"],"type":"string"},"type":"array"},` +
			`"trace":{"type":"string"},"view":{"type":"string"}}["shelf"]`,
		"parts_add":  `{` + output + `,"payload":{"description":"The JSON document the command reads on stdin. ` + payloadHint + `","type":"object"},"shelf":{"description":"The shelf's id.","type":"string"}}["shelf"]`,
		"parts_note": `{` + output + `,"part":{"description":"The part's id.","type":"string"},"payload":{"description":"` + textPayload + `","type":"string"}}["part","payload"]`,
		"parts_block": `{"level":{"default":3,"type":"integer"},` + output + `,"part":{"description":"The part's id.","type":"string"},` +
			`"text":{"items":{"type":"string"},"type":"array"}}["text","part"]`,
		"parts_log": `{` + output + `,"part-id":{"type":"string"}}["part-id"]`,
	} {
		if properties[name] != want {
			t.Errorf("%s:\n%s\nwant\n%s", name, properties[name], want)
		}
	}
}

func TestPropertyNames(t *testing.T) {
	for want, arg := range map[string]index.Arg{
		"runId": {Name: "body.runId", Position: 1}, "lease-id": {Name: "id", Position: 1, Label: "lease id"}, "x": {Name: "id", Options: []string{"--x"}},
	} {
		if got := propertyOf(arg).name; got != want {
			t.Errorf("%s, not %s", got, want)
		}
	}
}

// A property means what its description says, whatever its option sends.
func TestAnOptionThatSendsFalse(t *testing.T) {
	for _, c := range []struct {
		arg           index.Arg
		name, on, off string
	}{
		{index.Arg{Name: "dryRun", Options: []string{"--no-dry-run", "--dry-run"}}, "dry-run", "--dry-run=true", "--dry-run=false"},
		{index.Arg{Name: "dryRun", Options: []string{"--dry-run", "--no-dry-run"}}, "dry-run", "--dry-run=true", "--dry-run=false"},
		{index.Arg{Name: "dryRun", Options: []string{"--no-dry-run"}}, "dry-run", "--no-dry-run=false", "--no-dry-run=true"},
		{index.Arg{Name: "body.held", Options: []string{"--off"}}, "held", "--off=false", "--off=true"},
	} {
		c.arg.Type, c.arg.Negate, c.arg.Default = "boolean", true, true
		p := propertyOf(c.arg)
		if p.name != c.name || schemaOf(c.arg, p)["default"] != true {
			t.Errorf("%v: %+v %v", c.arg.Options, p, schemaOf(c.arg, p))
		}
		made := tool{name: "x", properties: []property{p}}
		for value, want := range map[string][]string{"true": {c.on}, "false": {c.off}, "null": nil} {
			got, _, err := made.commandLine(json.RawMessage(`{"` + c.name + `":` + value + `}`))
			if err != nil || !slices.Equal(got, want) {
				t.Errorf("%v %s: %q %v", c.arg.Options, value, got, err)
			}
		}
	}
}

// The queue and its workers can be read by a read-only connection, and only read. An end is orderly
// unless force is asked for.
func TestTheWorkersAreTools(t *testing.T) {
	shipped, err := index.Shipped()
	if err != nil {
		t.Fatal(err)
	}
	projects := shipped.Services[slices.IndexFunc(shipped.Services, func(p index.Part) bool { return p.Service == "projects" })]
	w := newWorldOf(t, []index.Part{projects})
	alice := w.alice()
	reader := " " + names(t, w.connect("/mcp?agentReadOnly=true", w.token("alice", "qits-platform"), "")) + " "
	const settings, workers = "/projects/api/work/queue", "/projects/api/workers"
	for _, c := range []struct {
		tool, arguments, want string
		reads                 bool
	}{
		{"work_queue", `{}`, "GET " + settings, true},
		{"work_queue_set", `{"mode":"DRY"}`, "PATCH " + settings + ` {"mode":"DRY"}`, false},
		{"work_queue_set", `{"per-worker":10,"new-worker-at":0}`, "PATCH " + settings + ` {"newWorkerAt":0,"perWorker":10}`, false},
		{"work_queue_set", `{"target-per-worker":20}`, "PATCH " + settings + ` {"targetPerWorker":20}`, false},
		{"work_queue_set", `{"per-worker":10,"target-per-worker":20,"new-worker-at":0}`, "PATCH " + settings + ` {"newWorkerAt":0,"perWorker":10,"targetPerWorker":20}`, false},
		{"work_queue_set", `{"max-worker-workspaces":3}`, "PATCH " + settings + ` {"maxWorkerWorkspaces":3}`, false},
		{"work_queue_set", `{"harnesses":["CLAUDE","AGY"]}`, "PATCH " + settings + ` {"harnesses":["CLAUDE","AGY"]}`, false},
		{"workers_list", `{}`, "GET " + workers, true},
		{"workers_create", `{}`, "POST " + workers + ` {}`, false},
		{"workers_end", `{"worker":"w-1"}`, "POST " + workers + `/w-1/end {}`, false},
		{"workers_end", `{"worker":"w-1","force":true}`, "POST " + workers + `/w-1/end {"force":true}`, false},
	} {
		if got := strings.Contains(reader, " "+c.tool+" "); got != c.reads {
			t.Errorf("%s: a read-only connection has it: %v", c.tool, got)
		}
		said, failed := call(t, alice, c.tool, c.arguments)
		if got := w.seen(); got != "alice "+c.want || failed {
			t.Errorf("%s %s: sent %q, said %q", c.tool, c.arguments, got, said)
		}
	}
}

// A clean-up of a node removes nothing unless dry-run is false, and a read-only connection only lists
// the runs (nodes-109).
func TestTheCleanUpOfANodeIsATool(t *testing.T) {
	shipped, err := index.Shipped()
	if err != nil {
		t.Fatal(err)
	}
	part := shipped.Services[slices.IndexFunc(shipped.Services, func(p index.Part) bool { return p.Service == "nodes" })]
	w := newWorldOf(t, []index.Part{part}, nodes.Commands...)
	alice := w.alice()
	reader := " " + names(t, w.connect("/mcp?agentReadOnly=true", w.token("alice", "qits-platform"), "")) + " "
	const runs = "/nodes/api/nodes/laptop/cleanup/runs"
	for _, c := range []struct {
		tool, arguments, want string
		reads                 bool
	}{
		{"nodes_cleanups_run", `{"node":"laptop"}`, "POST " + runs + ` {"dryRun":true}`, false},
		{"nodes_cleanups_run", `{"node":"laptop","dry-run":null}`, "POST " + runs + ` {"dryRun":true}`, false},
		{"nodes_cleanups_run", `{"node":"laptop","unused-for":"2h"}`, "POST " + runs + ` {"dryRun":true,"unusedFor":"2h"}`, false},
		{"nodes_cleanups_run", `{"node":"laptop","dry-run":false}`, "POST " + runs + ` {"dryRun":false}`, false},
		{"nodes_cleanups_runs", `{"node":"laptop"}`, "GET " + runs, true},
	} {
		if got := strings.Contains(reader, " "+c.tool+" "); got != c.reads {
			t.Errorf("%s: a read-only connection has it: %v", c.tool, got)
		}
		said, failed := call(t, alice, c.tool, c.arguments)
		if got := w.seen(); got != "alice "+c.want || failed {
			t.Errorf("%s %s: sent %q, said %q", c.tool, c.arguments, got, said)
		}
	}
	for _, arguments := range []string{`{"node":"laptop","no-dry-run":true}`, `{"node":"laptop","no-dry-run":false}`, `{"node":"laptop","dry-run":false,"no-dry-run":false}`} {
		said, failed := call(t, alice, "nodes_cleanups_run", arguments)
		if got := w.seen(); got != "" || !failed || said != "Unknown argument 'no-dry-run' for nodes_cleanups_run.|exit 2" {
			t.Errorf("nodes_cleanups_run %s: sent %q, said %q", arguments, got, said)
		}
	}
}

// The windows of a node can be read by a read-only connection, and only read. Who may not set one reads
// which role may (qits-5349).
func TestTheMaintenanceOfNodesIsATool(t *testing.T) {
	shipped, err := index.Shipped()
	if err != nil {
		t.Fatal(err)
	}
	part := shipped.Services[slices.IndexFunc(shipped.Services, func(p index.Part) bool { return p.Service == "nodes" })]
	w := newWorldOf(t, []index.Part{part}, nodes.Commands...)
	alice := w.alice()
	reader := " " + names(t, w.connect("/mcp?agentReadOnly=true", w.token("alice", "qits-platform"), "")) + " "
	const window = "/nodes/api/nodes/laptop/maintenance"
	for _, c := range []struct {
		tool, arguments, want string
		reads                 bool
	}{
		{"nodes_maintenance_show", `{"node":"laptop"}`, "GET " + window, true},
		{"nodes_maintenance_start", `{"node":"laptop","until":"2h","reason":"kernel"}`, "PUT " + window + ` {"reason":"kernel","until":"2h"}`, false},
		{"nodes_maintenance_end", `{"node":"laptop"}`, "DELETE " + window, false},
		{"nodes_maintenance_schedule_list", `{"node":"laptop"}`, "GET " + window + "/schedules", true},
		{"nodes_maintenance_schedule_add", `{"node":"laptop","days":["SAT"],"start":"22:00","end":"06:00","zone":"UTC"}`,
			"POST " + window + `/schedules {"days":["SAT"],"end":"06:00","start":"22:00","zone":"UTC"}`, false},
		{"nodes_maintenance_schedule_end", `{"node":"laptop","schedule":"1"}`, "DELETE " + window + "/schedules/1/occurrence", false},
		{"nodes_maintenance_schedule_end", `{"node":"laptop","schedule":"1","started-at":"2026-01-05T00:00:00Z"}`,
			"DELETE " + window + "/schedules/1/occurrence?startedAt=2026-01-05T00%3A00%3A00Z", false},
		{"nodes_maintenance_schedule_remove", `{"node":"laptop","schedule":"1"}`, "DELETE " + window + "/schedules/1", false},
	} {
		if got := strings.Contains(reader, " "+c.tool+" "); got != c.reads {
			t.Errorf("%s: a read-only connection has it: %v", c.tool, got)
		}
		said, failed := call(t, alice, c.tool, c.arguments)
		if got := w.seen(); got != "alice "+c.want || failed {
			t.Errorf("%s %s: sent %q, said %q", c.tool, c.arguments, got, said)
		}
	}
	// An agent reads what a stop would stop before it says yes (qits-5915).
	w.answer = func(rw http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(rw, `{"running":[{"consumer":"qits-workspaces","reference":"workspace 17","memoryMb":2048}]}`)
	}
	said, failed := call(t, alice, "nodes_maintenance_start", `{"node":"laptop","containers":"stop"}`)
	if got := w.seen(); got != "alice GET "+window || !failed || !strings.Contains(said, "qits-workspaces, workspace 17 (2048 MiB)") || !strings.Contains(said, "pass --yes") {
		t.Errorf("a stop without yes: sent %q, said %q", got, said)
	}
	said, failed = call(t, alice, "nodes_maintenance_start", `{"node":"laptop","containers":"stop","yes":true}`)
	if got := w.seen(); got != "alice PUT "+window+` {"containers":"stop"}` || failed {
		t.Errorf("a stop with yes: sent %q, said %q", got, said)
	}
	said, failed = call(t, alice, "nodes_maintenance_schedule_add", `{"node":"laptop","start":"22:00","end":"06:00","zone":"UTC","containers":"stop"}`)
	if got := w.seen(); got != "alice GET "+window || !failed || !strings.Contains(said, "qits-workspaces, workspace 17 (2048 MiB)") || !strings.Contains(said, "pass --yes") {
		t.Errorf("a schedule that stops without yes: sent %q, said %q", got, said)
	}
	w.answer = func(rw http.ResponseWriter, _ *http.Request) { rw.WriteHeader(http.StatusForbidden) }
	said, failed = call(t, alice, "nodes_maintenance_end", `{"node":"laptop"}`)
	if !failed || !strings.Contains(said, "It takes one of the roles qits:admin, qits:admin-agent, qits:desk-admin.") {
		t.Errorf("refused: %q", said)
	}
}

// A word for null or a boolean, and a blank text, go through a tool as they do
// on the command line. A property that takes a word is a string.
func TestWordsForValues(t *testing.T) {
	part := index.Part{Service: "parts", Commands: []index.Command{{
		Command: "boxes update", Summary: "Update a box.", Method: "PATCH", Path: "/parts/api/boxes/{id}",
		BodyType: "application/json", BodyRequired: true, MinFields: 1,
		Args: []index.Arg{
			{Key: "id", In: "path", Name: "id", Options: []string{"--box"}, Type: "string", Required: true},
			{Key: "body.name", In: "body", Name: "name", Options: []string{"--name"}, Type: "string"},
			{Key: "body.description", In: "body", Name: "description", Options: []string{"--description"}, Type: "string", Blank: true},
			{Key: "body.slots", In: "body", Name: "slots", Options: []string{"--slots"}, Type: "integer", Values: map[string]any{"none": nil}},
			{Key: "body.maximums.desk", In: "body", Name: "maximums.desk", Options: []string{"--max-desk"}, Type: "integer", Values: map[string]any{"none": nil}},
			{Key: "body.maximums.workspace", In: "body", Name: "maximums.workspace", Options: []string{"--max-workspace"}, Type: "integer", Values: map[string]any{"none": nil}},
			{Key: "body.reservations.desk", In: "body", Name: "reservations.desk", Options: []string{"--reserved-desk"}, Type: "integer"},
			{Key: "body.gitMirror", In: "body", Name: "gitMirror", Options: []string{"--git-mirror"}, Type: "boolean", Values: map[string]any{"on": true, "off": false}},
			{Key: "body.imageMirror", In: "body", Name: "imageMirror", Options: []string{"--image-mirror"}, Type: "boolean", Values: map[string]any{"on": true, "off": false}},
			{Key: "body.hostCleanup", In: "body", Name: "hostCleanup", Options: []string{"--host-cleanup"}, Type: "string", Enum: []any{"OWN", "NODE"}},
		},
	}}}
	w := newWorldOf(t, []index.Part{part})
	alice := w.alice()
	list, err := alice.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list.Tools, func(tool *mcp.Tool) bool { return tool.Name == "boxes_update" })
	if i < 0 {
		t.Fatal("no tool boxes_update")
	}
	raw, _ := json.Marshal(list.Tools[i].InputSchema)
	var schema struct{ Properties map[string]map[string]any }
	_ = json.Unmarshal(raw, &schema)
	for name, want := range map[string]string{"slots": "string", "git-mirror": "string", "max-desk": "string", "name": "string", "reserved-desk": "integer"} {
		if got := schema.Properties[name]["type"]; got != want {
			t.Errorf("%s is %v, want %s", name, got, want)
		}
	}
	for arguments, want := range map[string]string{
		`"slots":"none","max-desk":3,"max-workspace":"NONE"`: `{"maximums":{"desk":3,"workspace":null},"slots":null}`,
		`"git-mirror":"on","image-mirror":false`:             `{"gitMirror":true,"imageMirror":false}`,
		`"description":"","name":null,"slots":""`:            `{"description":""}`,
		`"host-cleanup":"node","reserved-desk":1`:            `{"hostCleanup":"NODE","reservations":{"desk":1}}`,
		`"slots":null`:         "",
		`"git-mirror":"maybe"`: "",
	} {
		if want != "" {
			want = "alice PATCH /parts/api/boxes/lab " + want
		}
		said, failed := call(t, alice, "boxes_update", `{"box":"lab",`+arguments+`}`)
		if got := w.seen(); got != want || failed != (want == "") {
			t.Errorf("%s: sent %q, said %q", arguments, got, said)
		}
	}
}

func TestCalls(t *testing.T) {
	w := newWorld(t)
	alice := w.alice()
	for _, c := range []struct{ tool, arguments, sent, said string }{
		{"shelves_list", `{}`, "GET /parts/api/shelves", "{\n  \"id\" : 1\n}\n"},
		{"shelves_list", `null`, "GET /parts/api/shelves", ""},
		{"shelves_list", `{"output":"table"}`, "GET /parts/api/shelves", "id  1\n"},
		{"shelves_list", `{"output":"yaml"}`, "", "--output is table or json, not 'yaml'.\n|exit 2"},
		{"parts_list", `{"shelf":"-h --x","limit":5.0,"tag":["new","old"],"bodies":true,"trace":null}`, "GET /parts/api/shelves/-h%20--x/parts?bodies=true&kind=part&limit=5&tag=new&tag=old", ""},
		{"parts_list", `{"shelf":7,"bodies":"FALSE"}`, "GET /parts/api/shelves/7/parts?bodies=false&kind=part", ""},
		{"parts_list", `{}`, "", "Missing required option: '--shelf=<shelf>'\n|exit 2"},
		{"parts_list", `{"shelf":"a","limit":"x"}`, "", "Invalid value for option '--limit': 'x' is not an int\n|exit 2"},
		{"parts_list", `{"shelf":"a","limit":5.5}`, "", "Invalid value for option '--limit': '5.5' is not an int\n|exit 2"},
		{"parts_list", `{"shelf":"a","limit":101}`, "", "--limit is at most 100, not 101.\n|exit 2"},
		{"parts_list", `{"shelf":["a"]}`, "", "'shelf' takes one value, not a list.|exit 2"},
		{"parts_list", `{"shelf":{}}`, "", "'shelf' takes a plain value.|exit 2"},
		{"parts_list", `{"shelf":"a","bodies":"maybe"}`, "", "'bodies' is true or false.|exit 2"},
		{"parts_list", `{"help":true}`, "", "Unknown argument 'help' for parts_list.|exit 2"},
		{"parts_list", `{"payload":{}}`, "", "Unknown argument 'payload' for parts_list.|exit 2"},
		{"parts_list", `[]`, "", "The arguments are no JSON object.|exit 2"},
		{"parts_add", `{"shelf":"a","payload":{"name":"x","weight":1.50}}`, `POST /parts/api/shelves/a/parts {"name":"x","weight":1.50}`, ""},
		{"parts_add", `{"shelf":"a","payload":"{\"name\":\"y\"}"}`, `POST /parts/api/shelves/a/parts {"name":"y"}`, ""},
		{"parts_add", `{"shelf":"a","payload":[1]}`, "", "The payload on stdin must be a JSON object, not an array. Nothing was sent.\n|exit 2"},
		{"parts_note", `{"part":"p","payload":"a \"b\"\nc"}`, `PATCH /parts/api/parts/p {"note":{"text":"a \"b\"\nc"}}`, ""},
		{"parts_note", `{"part":"p"}`, "", "Nothing on stdin: pipe the note.text in, as in `printf %s ... | qits parts note`. Nothing was sent.\n|exit 2"},
		{"parts_block", `{"part":"p","text":["--two","words"]}`, `PATCH /parts/api/parts/p {"blocked":true,"note":{"level":3,"text":"--two words"}}`, ""},
		{"parts_rank", `{"part":"p","above":"q","dry-run":false}`, `PATCH /parts/api/parts/p {"above":"q","dryRun":false}`, ""},
		{"parts_rank", `{"part":"p","above":"q","dry-run":true}`, `PATCH /parts/api/parts/p {"above":"q","dryRun":true}`, ""},
	} {
		said, failed := call(t, alice, c.tool, c.arguments)
		sent := w.seen()
		if c.sent != "" {
			c.sent = "alice " + c.sent
		}
		if sent != c.sent || c.said != "" && said != c.said || failed != (c.sent == "") {
			t.Errorf("%s %s\nsent %q\nsaid %q", c.tool, c.arguments, sent, said)
		}
	}
	// Without a payload the answer is the schema, and nothing is sent.
	if said, failed := call(t, alice, "parts_add", `{"shelf":"a"}`); failed || !strings.Contains(said, `"required" : [ "name" ]`) || w.seen() != "" {
		t.Error(said)
	}
}

func TestAnswersOfTheService(t *testing.T) {
	w := newWorld(t)
	alice := w.alice()
	for _, c := range []struct {
		status     int
		body, said string
		failed     bool
	}{
		{404, `{"message":"no such shelf"}`, "answered HTTP 404: no such shelf\n|exit 1", true},
		{403, ``, "Your roles do not allow this (HTTP 403)", true},
		{401, ``, "The platform refused the token (HTTP 401)", true},
		{200, `nope`, "answered with a body that is not JSON.\n|exit 1", true},
		{200, `"` + strings.Repeat("x", answerLimit) + `"`, "ended early: it is too long\n|exit 1", true},
		{204, ``, "", false},
	} {
		w.mu.Lock()
		w.answer = func(rw http.ResponseWriter, _ *http.Request) {
			rw.WriteHeader(c.status)
			fmt.Fprint(rw, c.body)
		}
		w.mu.Unlock()
		if said, failed := call(t, alice, "shelves_list", `{}`); failed != c.failed || !strings.Contains(said, c.said) {
			t.Errorf("%d: %.300q", c.status, said)
		}
	}
}

func TestReadOnly(t *testing.T) {
	hand := func(name string, reads bool) handwritten.Command {
		return handwritten.Command{Command: index.Command{Command: name, Summary: "x"}, Reads: reads,
			Run: func(context.Context, *handwritten.Call) error { return nil }}
	}
	w := newWorld(t, hand("hand read", true), hand("hand write", false))
	token := w.token("alice", "qits-platform")
	if got := names(t, w.connect("/mcp?agentReadOnly=false", token, "")); got != "hand_read hand_write parts_add parts_block parts_change parts_list parts_log parts_note parts_rank shelves_list" {
		t.Error(got)
	}
	for _, query := range []string{"agentReadOnly=true", "agentReadOnly=TRUE", "agentReadOnly", "agentReadOnly=false&agentReadOnly=yes", "x;agentReadOnly=true"} {
		session := w.connect("/mcp?"+query, token, "")
		if got := names(t, session); got != "hand_read parts_list parts_log shelves_list" {
			t.Errorf("%s: %s", query, got)
		}
		if _, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "parts_block", Arguments: map[string]any{"part": "p", "text": []string{"x"}}}); err == nil || w.seen() != "" {
			t.Errorf("%s: a write ran: %v", query, err)
		}
	}
}

func TestWhatIsNotServed(t *testing.T) {
	w := newWorld(t, handwritten.Command{Command: index.Command{Command: "stream", Summary: "x"}, NoMCP: "runs until stopped"},
		handwritten.Command{Command: index.Command{Command: "clash", Summary: "x", Args: []index.Arg{{Name: "output", Position: 1, Type: "string"}}}})
	got := w.alice().InitializeResult().Instructions
	if !strings.Contains(got, "agentReadOnly=true") || !strings.HasSuffix(got, "Not served here (3):\n- qits clash: two of its arguments are called output.\n"+
		"- qits parts delete: it asks for a confirmation first.\n- qits stream: runs until stopped.") {
		t.Error(got)
	}
}

// Many callers at once: each call carries its own caller's bearer, and each
// answer goes to its own caller, while the index changes.
func TestParallelCallers(t *testing.T) {
	w := newWorld(t)
	w.answer = func(rw http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(rw, `{"id":%q}`, r.Header.Get("Subject")+" "+r.URL.Path)
	}
	var wait sync.WaitGroup
	for i := range 20 {
		wait.Go(func() {
			name := fmt.Sprintf("caller-%d", i)
			session := w.connect("/mcp", w.token(name, "qits-platform"), []string{"", "2025-06-18"}[i%2])
			for n := range 10 {
				want := fmt.Sprintf("%s /parts/api/shelves/%s-%d/parts", name, name, n)
				said, failed := call(t, session, "parts_list", fmt.Sprintf(`{"shelf":"%s-%d"}`, name, n))
				if failed || said != "{\n  \"id\" : \""+want+"\"\n}\n" {
					t.Errorf("%s got %q", name, said)
				}
			}
		})
	}
	for range 5 {
		w.server.refreshAll(context.Background())
	}
	wait.Wait()
	for line := range strings.Lines(w.seen()) {
		subject, rest, _ := strings.Cut(line, " ")
		if !strings.Contains(rest, "/"+subject+"-") {
			t.Error(line)
		}
	}
}

// The index is read with the server's own token, also after a caller's 404.
func TestTheIndexIsTheServers(t *testing.T) {
	w := newWorld(t)
	alice := w.alice()
	w.mu.Lock()
	w.spec = strings.Replace(w.spec, "command: shelves list", "command: shelves all", 1)
	w.answer = func(rw http.ResponseWriter, _ *http.Request) { rw.WriteHeader(404) }
	w.mu.Unlock()
	said, _ := call(t, alice, "shelves_list", `{}`)
	if !strings.Contains(said, "does not offer `qits shelves list`") {
		t.Error(said)
	}
	if got := names(t, alice); !strings.Contains(got, "shelves_all") || strings.Contains(got, "shelves_list") {
		t.Error(got)
	}
	call(t, alice, "shelves_all", `{}`) // too soon to read it again
	if got := strings.Join(w.specs, " "); got != "mcp" {
		t.Errorf("read by %q", got)
	}
	// Without a token of its own the server reads nothing, and no caller's
	// token takes its place.
	w.server.own = nil
	clear(w.server.checked)
	call(t, alice, "shelves_all", `{}`)
	w.server.refreshAll(context.Background())
	if got := strings.Join(w.specs, " "); got != "mcp" {
		t.Errorf("read by %q", got)
	}
}

func TestTheGate(t *testing.T) {
	w := newWorld(t)
	ping := `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	send := func(method, path, authorization, body string) (int, string) {
		r, _ := http.NewRequest(method, w.http.URL+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		if authorization != "" {
			r.Header.Set("Authorization", authorization)
		}
		response, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		raw, _ := io.ReadAll(response.Body)
		return response.StatusCode, string(raw)
	}
	good := "Bearer " + w.token("alice", "qits-platform")
	for _, c := range []struct {
		method, path, authorization, body string
		status                            int
	}{
		{"POST", "/mcp", good, ping, 200},
		{"POST", "/mcp", "", ping, 401},
		{"POST", "/mcp", "Bearer x", ping, 401},
		{"POST", "/mcp", "Bearer " + w.token("alice", "somebody-else"), ping, 401},
		{"POST", "/mcp", "Bearer qits_tok_gone", ping, 401},
		{"POST", "/mcp?agentReadOnly=true", "", ping, 401},
		{"POST", "/other", "", ping, 401},
		{"GET", "/mcp", good, "", 405},
		{"POST", "/mcp", good, `{"jsonrpc":"2.0","id":1,"method":"ping","params":{"x":"` + strings.Repeat("x", bodyLimit) + `"}}`, 413},
		{"GET", "/q/health/ready", "", "", 200},
		{"GET", "/q/health/live", "", "", 200},
	} {
		if status, said := send(c.method, c.path, c.authorization, c.body); status != c.status {
			t.Errorf("%s %s %.20s: %d %.200s", c.method, c.path, c.authorization, status, said)
		}
	}
	// An agent's opaque token becomes its JWT before the command runs.
	if status, said := send("POST", "/mcp", "Bearer qits_tok_good", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"shelves_list"}}`); status != 200 || w.seen() != "agent GET /parts/api/shelves" {
		t.Error(status, said)
	} else if strings.Contains(said, "null") { // clients refuse a null member
		t.Error(said)
	}
}

func TestACrashIsOneFailedCall(t *testing.T) {
	w := newWorld(t, handwritten.Command{Command: index.Command{Command: "crash", Summary: "x"},
		Run: func(context.Context, *handwritten.Call) error { panic("boom") }})
	alice := w.alice()
	for range maxCalls + 1 { // and it gives its slot back
		if said, failed := call(t, alice, "crash", `{}`); !failed || said != "The command failed: it crashed.\n|exit 1" {
			t.Fatal(said)
		}
	}
}

func TestABusyServerSaysSo(t *testing.T) {
	w := newWorld(t)
	defer func(before time.Duration) { slotTimeout = before }(slotTimeout)
	slotTimeout = time.Millisecond
	for range maxCalls {
		w.server.slots <- struct{}{}
	}
	if said, failed := call(t, w.alice(), "shelves_list", `{}`); !failed || !strings.Contains(said, "busy with 64 calls") || w.seen() != "" {
		t.Error(said)
	}
}

func TestEnvironment(t *testing.T) {
	got := environment(platform.Env{"QITS_TOKEN": "t", "QITS_TOKEN_FILE": "f", "HOME": "/h", "XDG_CONFIG_HOME": "/c", "QITS_PLATFORM": "false",
		"QITS_NETWORK_ACCESS_PROXY": "x", "QITS_RESOURCE_IDP_CLIENT_SECRET": "s", "QITS_DOMAIN": "d.e", "QITS_PARTS_URL": "http://p", "QITS_URL_PARTS": "http://q"})
	want := platform.Env{"QITS_PLATFORM": "true", "QITS_DOMAIN": "d.e", "QITS_PARTS_URL": "http://p", "QITS_URL_PARTS": "http://q"}
	if !reflect.DeepEqual(got, want) {
		t.Error(got)
	}
}

func TestWorkDossierListMCP(t *testing.T) {
	w := newWorld(t, work.Commands...)
	w.answer = func(rw http.ResponseWriter, r *http.Request) {
		fmt.Fprint(rw, `{"pages":[{"id":"p1","slug":"scope","title":"Scope","position":0,"body":"should not appear","size":139,"large":false,"attachmentId":"att-1","version":1,"updatedAt":"2026-01-01T00:00:00Z"}]}`)
	}
	readOnly := w.connect("/mcp?agentReadOnly=true", w.token("alice", "qits-platform"), "")
	if !strings.Contains(names(t, readOnly), "work_dossier_list") {
		t.Fatal("work_dossier_list must be exposed to read-only MCP sessions")
	}
	said, failed := call(t, w.alice(), "work_dossier_list", `{"entity":"qits-1"}`)
	if failed {
		t.Fatalf("work_dossier_list failed: %s", said)
	}
	if got := w.seen(); got != "alice GET /projects/api/work/qits-1/dossier?includeBody=false" {
		t.Errorf("unexpected request: %q", got)
	}
	for _, want := range []string{`"slug" : "scope"`, `"size" : 139`, `"large" : false`, `"attachmentId" : "att-1"`} {
		if !strings.Contains(said, want) {
			t.Errorf("MCP output missing %q:\n%s", want, said)
		}
	}
	if strings.Contains(said, `"body"`) || strings.Contains(said, "should not appear") {
		t.Errorf("MCP output must omit page body:\n%s", said)
	}
}

// Entity-type lookup commands come from qits-search's spec and are read-only MCP tools (qits-6207).
func TestEntityTypesAreTools(t *testing.T) {
	shipped, err := index.Shipped()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(shipped.Services, func(p index.Part) bool { return p.Service == "search" })
	if i < 0 {
		t.Fatal("shipped index has no search service")
	}
	w := newWorldOf(t, []index.Part{shipped.Services[i]})
	alice := w.alice()
	reader := " " + names(t, w.connect("/mcp?agentReadOnly=true", w.token("alice", "qits-platform"), "")) + " "
	for _, c := range []struct {
		tool, arguments, want string
	}{
		{"entity-types_around", `{"entity":["WorkEntity"],"depth":1}`, "GET /search/api/entity-types/around?depth=1&entity=WorkEntity"},
		{"entity-types_around", `{"entity":["WorkEntity","Project"],"operation":["listWork"],"service":"qits-projects","depth":2}`,
			"GET /search/api/entity-types/around?depth=2&entity=WorkEntity&entity=Project&operation=listWork&service=qits-projects"},
		{"entity-types_search", `{"q":"release approval","limit":10}`, "GET /search/api/entity-types/search?limit=10&q=release%20approval"},
		{"entity-types_search", `{"q":"work","service":"qits-projects","marking":"domain"}`,
			"GET /search/api/entity-types/search?marking=domain&q=work&service=qits-projects"},
		{"entity-types_show", `{"entity":"qits-projects:WorkEntity"}`, "GET /search/api/entity-types/show?entity=qits-projects%3AWorkEntity"},
		{"entity-types_show", `{"entity":"WorkEntity","service":"qits-projects-goservice"}`,
			"GET /search/api/entity-types/show?entity=WorkEntity&service=qits-projects-goservice"},
	} {
		if !strings.Contains(reader, " "+c.tool+" ") {
			t.Errorf("%s must be exposed to read-only MCP sessions", c.tool)
		}
		said, failed := call(t, alice, c.tool, c.arguments)
		if got := w.seen(); got != "alice "+c.want || failed {
			t.Errorf("%s %s: sent %q, said %q", c.tool, c.arguments, got, said)
		}
	}
	for _, c := range []struct {
		tool, arguments, wantErr string
	}{
		{"entity-types_around", `{"entity":["WorkEntity"],"depth":3}`, "--depth is at most 2, not 3."},
		{"entity-types_around", `{"entity":["WorkEntity"],"depth":-1}`, "--depth is at least 0, not -1."},
		{"entity-types_search", `{}`, "Missing required parameter: '<q>'"},
		{"entity-types_search", `{"q":"work","limit":51}`, "--limit is at most 50, not 51."},
		{"entity-types_show", `{}`, "Missing required parameter: '<entity>'"},
	} {
		said, failed := call(t, alice, c.tool, c.arguments)
		if got := w.seen(); got != "" || !failed || !strings.Contains(said, c.wantErr) {
			t.Errorf("%s %s: sent %q, said %q (want %q)", c.tool, c.arguments, got, said, c.wantErr)
		}
	}
	// Table output renders rows identically to the CLI.
	w.answer = func(rw http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(rw, `{"entities":[{"score":3.62,"service":"qits-release-service","name":"ReleaseApproval","table":"release_approval","marking":"domain","operations":[{"operationId":"approveReleaseRequest"}]}],"crossServiceNote":"intra-service only","unmappedServices":[]}`)
	}
	said, failed := call(t, alice, "entity-types_search", `{"q":"release approval","output":"table"}`)
	if failed || !strings.Contains(said, "ReleaseApproval") || !strings.Contains(said, "release_approval") {
		t.Errorf("table output failed=%v:\n%s", failed, said)
	}
}

// Idea graduation, REFINING status, and IMPLEMENTS relation are exposed in MCP (qits-6254).
func TestIdeasGraduateAndRelationTools(t *testing.T) {
	shipped, err := index.Shipped()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(shipped.Services, func(p index.Part) bool { return p.Service == "projects" })
	if i < 0 {
		t.Fatal("shipped index has no projects service")
	}
	w := newWorldOf(t, []index.Part{shipped.Services[i]}, work.Commands...)
	alice := w.alice()
	reader := " " + names(t, w.connect("/mcp?agentReadOnly=true", w.token("alice", "qits-platform"), "")) + " "
	if strings.Contains(reader, " ideas_graduate ") {
		t.Error("ideas_graduate must not be exposed to read-only MCP sessions")
	}
	if !strings.Contains(reader, " ideas_list ") || !strings.Contains(reader, " ideas_details ") {
		t.Error("ideas_list and ideas_details must be exposed to read-only MCP sessions")
	}

	// ideas_graduate invokes POST /projects/api/ideas/{id}/graduate and formats result.
	w.answer = func(rw http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST" && r.URL.Path == "/projects/api/ideas/qits-i-12/graduate":
			fmt.Fprint(rw, `{"qualifiedId":"qits-i-12","status":"QUEUED","archived":false,"priority":null,"title":"Faster builds","updatedAt":"2026-01-01T00:00:00Z","inspired":[{"qualifiedId":"qits-100","title":"Cache deps","status":"READY_FOR_DEV","archetype":"EPIC","relation":"INSPIRED_BY"}]}`)
		case r.Method == "POST" && r.URL.Path == "/projects/api/ideas/qits-i-99/graduate":
			rw.WriteHeader(http.StatusConflict)
			fmt.Fprint(rw, `{"message":"Cannot graduate idea qits-i-99: pre-checks failed.","failures":[{"qualifiedId":"qits-100","archetype":"EPIC","refusals":[{"gate":"acceptanceCriteria","reason":"At least one criterion is required."}]}]}`)
		case r.Method == "GET" && r.URL.Path == "/projects/api/ideas/qits-i-12":
			fmt.Fprint(rw, `{"qualifiedId":"qits-i-12","projectSlug":"qits","status":"REFINING","archived":false,"priority":null,"title":"Faster builds","description":"Cache deps.","updatedAt":"2026-01-01T00:00:00Z","inspired":[{"qualifiedId":"qits-100","title":"Cache deps","status":"REFINED","archetype":"EPIC","relation":"IMPLEMENTS"}]}`)
		case r.Method == "GET" && r.URL.Path == "/projects/api/ideas":
			fmt.Fprint(rw, `{"ideas":[{"qualifiedId":"qits-i-12","status":"REFINING","archived":false,"priority":null,"title":"Faster builds","updatedAt":"2026-01-01T00:00:00Z"}]}`)
		case r.Method == "POST" && r.URL.Path == "/projects/api/work":
			fmt.Fprint(rw, `{"qualifiedId":"qits-100","archetype":"EPIC","status":"REPORTED","title":"Faster builds","inspiredByQualifiedId":"qits-i-12","ideaRelation":"IMPLEMENTS","updatedAt":"2026-01-01T00:00:00Z"}`)
		case r.Method == "PATCH" && r.URL.Path == "/projects/api/work/qits-100":
			fmt.Fprint(rw, `{"qualifiedId":"qits-100","archetype":"EPIC","status":"REPORTED","title":"Faster builds","inspiredByQualifiedId":"qits-i-12","ideaRelation":"IMPLEMENTS","updatedAt":"2026-01-01T00:00:00Z"}`)
		default:
			http.NotFound(rw, r)
		}
	}

	said, failed := call(t, alice, "ideas_graduate", `{"entity":"qits-i-12"}`)
	if failed || w.seen() != "alice POST /projects/api/ideas/qits-i-12/graduate" || !strings.Contains(said, `"status" : "QUEUED"`) {
		t.Errorf("ideas_graduate json failed=%v:\n%s", failed, said)
	}
	said, failed = call(t, alice, "ideas_graduate", `{"entity":"qits-i-12","output":"table"}`)
	if failed || !strings.Contains(said, "Linked work (1):") || !strings.Contains(said, "INSPIRED_BY") || !strings.Contains(said, "READY_FOR_DEV") {
		t.Errorf("ideas_graduate table failed=%v:\n%s", failed, said)
	}
	_ = w.seen()

	// 409 pre-check refusal lists every failing item and gate refusal.
	said, failed = call(t, alice, "ideas_graduate", `{"entity":"qits-i-99"}`)
	if !failed || !strings.Contains(said, "HTTP 409") || !strings.Contains(said, "qits-100 (EPIC) [acceptanceCriteria]: At least one criterion is required.") {
		t.Errorf("ideas_graduate 409 failed=%v:\n%s", failed, said)
	}
	_ = w.seen()

	// ideas_list supports REFINING status.
	said, failed = call(t, alice, "ideas_list", `{"status":"REFINING"}`)
	if failed || w.seen() != "alice GET /projects/api/ideas?status=REFINING" || !strings.Contains(said, `"status" : "REFINING"`) {
		t.Errorf("ideas_list REFINING failed=%v:\n%s", failed, said)
	}

	// ideas_details table output displays IMPLEMENTS relation.
	said, failed = call(t, alice, "ideas_details", `{"entity":"qits-i-12","output":"table"}`)
	if failed || !strings.Contains(said, "IMPLEMENTS") || !strings.Contains(said, "qits-100") {
		t.Errorf("ideas_details table failed=%v:\n%s", failed, said)
	}
	_ = w.seen()

	// ideas_spawn sends ideaRelation=IMPLEMENTS when relation=IMPLEMENTS.
	said, failed = call(t, alice, "ideas_spawn", `{"entity":"qits-i-12","archetype":"EPIC","relation":"IMPLEMENTS","payload":{}}`)
	got := w.seen()
	if failed || !strings.Contains(got, `"ideaRelation":"IMPLEMENTS"`) || !strings.Contains(said, `"ideaRelation" : "IMPLEMENTS"`) {
		t.Errorf("ideas_spawn IMPLEMENTS failed=%v req=%q:\n%s", failed, got, said)
	}

	// work_update accepts ideaRelation in payload.
	said, failed = call(t, alice, "work_update", `{"entity":"qits-100","payload":{"inspiredBy":"qits-i-12","ideaRelation":"IMPLEMENTS"}}`)
	got = w.seen()
	if failed || !strings.Contains(got, `"ideaRelation":"IMPLEMENTS"`) || !strings.Contains(said, `"ideaRelation" : "IMPLEMENTS"`) {
		t.Errorf("work_update IMPLEMENTS failed=%v req=%q:\n%s", failed, got, said)
	}
}
