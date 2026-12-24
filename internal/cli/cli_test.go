package cli

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// world is a fake platform whose only service is parts.
type world struct {
	t       *testing.T
	env     platform.Env
	shipped index.Index
	cache   string
	spec    string // served; "" is a 404
	answer  http.HandlerFunc
	calls   []string // but for the spec
	fetches int      // of the spec
	spawned []string

	hand     []handwritten.Command
	terminal bool
	width    int
	person   bool
	out, err string
}

func newWorld(t *testing.T) *world {
	raw, err := os.ReadFile("../index/testdata/parts.yml")
	if err != nil {
		t.Fatal(err)
	}
	part, _, err := index.FromSpec("parts", raw)
	if err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, spec: string(raw), cache: t.TempDir(),
		shipped: index.Index{Format: index.Format, MadeAt: time.Now().Add(-time.Minute), Services: []index.Part{part}},
		answer:  func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"id":1}`) }}
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/parts/q/openapi" {
			w.fetches++
			if w.spec == "" {
				rw.WriteHeader(404)
			}
			fmt.Fprint(rw, w.spec)
			return
		}
		body, _ := io.ReadAll(r.Body)
		w.calls = append(w.calls, strings.TrimSpace(r.Method+" "+r.RequestURI+" "+string(body)))
		w.answer(rw, r)
	}))
	t.Cleanup(server.Close)
	w.env = platform.Env{"QITS_TOKEN": "x", "QITS_PARTS_URL": server.URL, "QITS_DNS_URL": "http://127.0.0.1:1"}
	return w
}

func (w *world) run(stdin string, args ...string) int {
	var out, errs strings.Builder
	p := &platform.Platform{Env: w.env, Err: &errs}
	app := &App{In: strings.NewReader(stdin), Terminal: w.terminal, Width: w.width, Person: w.person, Out: &out, Err: &errs, Platform: p, Version: "2026.1222.1", HandWritten: w.hand,
		Store: &index.Store{Platform: p, Shipped: w.shipped, Dir: w.cache},
		Spawn: func(args ...string) { w.spawned = append(w.spawned, args...) }}
	code := app.Run(context.Background(), args)
	w.out, w.err = out.String(), errs.String()
	return code
}

// want checks the last run.
func (w *world) want(name string, code, wantCode int, out, err string) {
	w.t.Helper()
	if code != wantCode || w.out != out || !strings.HasPrefix(w.err, err) || err == "" && w.err != "" {
		w.t.Errorf("%s: exit %d\nout %q\nerr %q", name, code, w.out, w.err)
	}
}

func TestACall(t *testing.T) {
	w := newWorld(t)
	w.want("json", w.run("", "parts", "list", "lab", "-o", "json"), 0, "{\n  \"id\" : 1\n}\n", "")
	if fmt.Sprint(w.calls) != "[GET /parts/api/shelves/lab/parts?bodies=false&kind=part]" {
		t.Error(w.calls)
	}
	// One background refresh for a part that was never checked.
	w.run("", "parts", "list", "lab")
	if fmt.Sprint(w.spawned) != "[refresh-commands! parts]" {
		t.Error(w.spawned)
	}
	w.answer = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }
	w.want("204", w.run("", "parts", "delete", "7", "--yes"), 0, "", "")
	w.answer = func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "line\x1b[1m\n") }
	w.want("text", w.run("", "parts", "log", "7"), 0, "line\x1b[1m\n", "")
	w.want("no JSON", w.run("", "parts", "list", "lab"), 1, "",
		"GET "+w.env["QITS_PARTS_URL"]+"/parts/api/shelves/lab/parts?bodies=false&kind=part answered with a body that is not JSON.\n")
	w.answer = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "9")
		fmt.Fprint(w, "x")
	}
	for _, command := range []string{"list", "log"} {
		if code := w.run("", "parts", command, "7"); code != 1 || !strings.Contains(w.err, "ended early") {
			t.Error(code, w.err)
		}
	}
}

func TestRefusalsKeepTheirExitCode(t *testing.T) {
	w := newWorld(t)
	w.answer = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(409)
		fmt.Fprint(w, `{"message":"Not \u001b[2Jnow."}`)
	}
	url := w.env["QITS_PARTS_URL"] + "/parts/api/parts/7"
	w.want("409", w.run("", "parts", "block", "--part", "7", "x"), 1, "", "PATCH "+url+" answered HTTP 409: Not now.\n")
	w.env["QITS_PARTS_URL"] = "http://127.0.0.1:1"
	w.want("down", w.run("", "parts", "log", "7"), 1, "", "Cannot reach http://127.0.0.1:1/parts/api/parts/7/log: ")
	w.env = platform.Env{"XDG_CONFIG_HOME": t.TempDir()}
	w.want("signed out", w.run("", "parts", "log", "7"), 2, "", "Not signed in — run `qits login`.\n")
	w.want("wrong", w.run("", "parts", "log"), 2, "", "Missing required parameter: '<part id>'\nUsage: qits parts log [-hV]")
}

func TestHelpWorksSignedOutAndOffline(t *testing.T) {
	w := newWorld(t)
	w.env = platform.Env{"XDG_CONFIG_HOME": t.TempDir()}
	if code := w.run("", "parts", "list", "--help"); code != 0 || !strings.HasPrefix(w.out, "Usage: qits parts list") || w.err != "" {
		t.Error(code, w.out, w.err)
	}
	w.want("version", w.run("", "parts", "-V"), 0, "2026.1222.1\n", "")
	if len(w.spawned)+len(w.calls) > 0 {
		t.Error(w.spawned, w.calls)
	}
}

// A new action works with no CLI change: the first use finds it.
func TestANewCommand(t *testing.T) {
	w := newWorld(t)
	w.spec = strings.ReplaceAll(w.spec, "command: shelves list", "command: shelves all")
	w.want("new", w.run("", "shelves", "all"), 0, "id  1\n", "")
	w.spec = ""
	w.want("cached", w.run("", "shelves", "all"), 0, "id  1\n", "")
	w.want("gone", w.run("", "shelves", "list"), 2, "", "Unmatched argument at index 1: 'list'\nUsage: qits shelves ")
}

// An option that the service added after the shipped part was made works at
// the first try; a wrong one is still wrong, after one read of the spec.
func TestANewOption(t *testing.T) {
	w := newWorld(t)
	w.spec = strings.Replace(w.spec, "        - { name: id, in: path, required: true, schema: { type: string } }\n      responses: { \"200\": { content: { text/plain",
		"        - { name: id, in: path, required: true, schema: { type: string } }\n        - { name: since, in: query, schema: { type: string } }\n      responses: { \"200\": { content: { text/plain", 1)
	w.spec = strings.Replace(w.spec, "args: { id: { position: 1, label: part id } } }", "args: { id: { position: 1, label: part id }, since: {} } }", 1)
	w.answer = func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "line\n") }
	w.want("new", w.run("", "parts", "log", "7", "--since", "5"), 0, "line\n", "")
	if fmt.Sprint(w.calls) != "[GET /parts/api/parts/7/log?since=5]" || w.fetches != 1 {
		t.Error(w.calls, w.fetches)
	}
	w.cache = t.TempDir() // nothing cached, so the next line reads the spec again
	w.fetches = 0
	w.want("bogus", w.run("", "parts", "log", "7", "--bogus"), 2, "", "Unknown option: '--bogus'\n")
	if w.fetches != 1 || len(w.calls) != 1 {
		t.Error(w.fetches, w.calls)
	}
}

func TestANewOptionWithoutASpec(t *testing.T) {
	w := newWorld(t)
	w.spec = ""
	w.want("no spec", w.run("", "parts", "log", "7", "--since", "5"), 2, "", "Unknown options: '--since', '5'\n")
	if len(w.calls) > 0 {
		t.Error(w.calls)
	}
}

// Help reads nothing from the network, but it tells the background that the
// part may be old.
func TestHelpStartsARefresh(t *testing.T) {
	w := newWorld(t)
	if code := w.run("", "parts", "log", "-h"); code != 0 || !strings.HasPrefix(w.out, "Usage: qits parts log") || w.err != "" {
		t.Error(code, w.out, w.err)
	}
	if fmt.Sprint(w.spawned) != "[refresh-commands! parts]" || w.fetches != 0 {
		t.Error(w.spawned, w.fetches)
	}
	w.run("", "parts", "log", "-h")
	if fmt.Sprint(w.spawned) != "[refresh-commands! parts]" {
		t.Error("again:", w.spawned)
	}
}

// What the spec does not say needs no read of it.
func TestAnUnknownOptionOfAHandWrittenCommand(t *testing.T) {
	w := newWorld(t)
	w.hand = []handwritten.Command{{
		Command: index.Command{Command: "parts log", Summary: "Written in Go", NoOutput: true},
		Run:     func(context.Context, *handwritten.Call) error { return nil },
	}}
	w.want("unknown", w.run("", "parts", "log", "--bogus"), 2, "", "Unknown option: '--bogus'\n")
	if w.fetches != 0 {
		t.Error(w.fetches)
	}
}

func TestOutOfStep(t *testing.T) {
	w := newWorld(t)
	status := 404
	w.answer = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }
	refusal := "GET " + w.env["QITS_PARTS_URL"] + "/parts/api/parts/7/log answered HTTP "
	w.want("item", w.run("", "parts", "log", "7"), 1, "", refusal+"404\n")

	spec := w.spec
	w.spec = ""
	w.want("no spec", w.run("", "parts", "log", "7"), 1, "", refusal+"404\n")

	status = 405
	w.spec = strings.ReplaceAll(spec, "/parts/{id}/log:", "/parts/{id}/output:")
	w.want("moved", w.run("", "parts", "log", "7"), 1, "",
		"The service parts changed `qits parts log`. qits has read the new form: run the command again.\n")
	status = 200
	w.answer = func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, r.URL.Path) }
	w.want("again", w.run("", "parts", "log", "7"), 0, "/parts/api/parts/7/output", "")

	w.answer = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(404) }
	w.spec = strings.ReplaceAll(spec, "command: parts log", "command: parts other")
	w.want("gone", w.run("", "parts", "log", "7"), 1, "",
		"The service parts does not offer `qits parts log`: its API has no GET /parts/api/parts/{id}/output for it.\n")
}

func TestSchema(t *testing.T) {
	w := newWorld(t)
	if code := w.run("", "parts", "add"); code != 0 || !strings.HasPrefix(w.out, "{\n  \"properties\" : {\n") ||
		w.err != "Nothing on stdin, so nothing was sent. Pipe in a JSON document of this schema to send it.\n"+
			"Required: name.\nFrom the service's OpenAPI document: POST /parts/api/shelves/{shelfId}/parts, application/json.\n\n" {
		t.Error(code, w.out, w.err)
	}
	if code := w.run("", "parts", "add", "-o", "json"); code != 0 || !strings.HasPrefix(w.out, "{\n") {
		t.Error(code, w.out)
	}
	w.shipped.Services[0].Commands[0].BodySchema = nil // parts add
	w.cache = ""
	w.want("broken", w.run("", "parts", "add", "-o", "json"), 1, "", "cannot print the schema as JSON\n")
	if len(w.calls) > 0 {
		t.Error(w.calls)
	}
}

func TestConfirm(t *testing.T) {
	w := newWorld(t)
	w.want("no terminal", w.run("", "parts", "delete", "7"), 1, "", "This deletes the part for good. Type yes to go on: Nothing was sent. Without a terminal, pass --yes.\n")
	w.terminal = true
	w.want("no", w.run("no\n", "parts", "delete", "7"), 1, "", "This deletes the part for good. Type yes to go on: Nothing was sent. Without a terminal, pass --yes.\n")
	if len(w.calls) > 0 {
		t.Error(w.calls)
	}
	w.terminal = false
	w.want("yes", w.run("Yes\n", "parts", "delete", "7"), 0, "{\n  \"id\" : 1\n}\n", "This deletes")
}

func TestAClashIsReported(t *testing.T) {
	w := newWorld(t)
	w.shipped.Services = append(w.shipped.Services, index.Part{Service: "zoo", Commands: []index.Command{{Command: "parts log", Method: "GET", Path: "/zoo"}}})
	w.want("clash", w.run("", "parts", "log", "7"), 0, `{"id":1}`, "The services parts and zoo both offer `qits parts log`; parts keeps it.\n")
}

// A command written in Go wins over the generated one, with its own help.
func TestAHandWrittenCommand(t *testing.T) {
	w := newWorld(t)
	w.shipped.Services = append(w.shipped.Services, index.Part{Service: "zoo", Commands: []index.Command{{Command: "parts log", Method: "GET", Path: "/zoo"}}})
	w.hand = []handwritten.Command{{
		Command: index.Command{Command: "parts log", Summary: "Written in Go", Confirm: "Sure?", ExitCodes: []string{"Good."}, NoOutput: true,
			Args: []index.Arg{{Key: "loud", Options: []string{"--loud"}, Type: "boolean"},
				{Key: "secret", Options: []string{"--secret"}, Type: "boolean", Hidden: true}}},
		Run: func(_ context.Context, call *handwritten.Call) error {
			if call.On("secret") {
				return failure.Usagef("No \x1b[2Jsecrets.")
			}
			fmt.Fprintln(call.Out, call.On("loud"), call.Version)
			return nil
		},
	}}
	w.want("run", w.run("", "parts", "log", "--loud", "--yes"), 0, "true 2026.1222.1\n", "")
	w.want("fail", w.run("", "parts", "log", "--secret", "--yes"), 2, "", "No secrets.\n")
	w.want("confirm", w.run("", "parts", "log"), 1, "", "Sure? Type yes to go on: Nothing was sent.")
	w.want("no -o", w.run("", "parts", "log", "-o", "json"), 2, "", "Unknown options: '-o', 'json'\n")
	w.want("help", w.run("", "parts", "log", "-h"), 0, "Usage: qits parts log [-hV] [--loud] [--yes]\nWritten in Go\n"+
		"  -h, --help     Show this help message and exit.\n      --loud\n  -V, --version  Print version information and exit.\n"+
		"      --yes      Do not ask for the confirmation.\n\nExit codes:\n  0   Good.\n", "")
	if len(w.calls)+len(w.spawned) > 0 {
		t.Error(w.calls, w.spawned)
	}
}

func TestTheBackgroundRefresh(t *testing.T) {
	w := newWorld(t)
	w.spec = strings.ReplaceAll(w.spec, "Print a part's log", "Print it")
	w.want("refresh", w.run("", refreshCommand, "parts"), 0, "", "")
	if w.run("", "parts", "log", "-h"); !strings.Contains(w.out, "\nPrint it\n") {
		t.Error(w.out)
	}
	w.want("unknown", w.run("", refreshCommand, "zoo"), 2, "", "QITS_DOMAIN is not set")
}

func TestCatalog(t *testing.T) {
	w := newWorld(t)
	p := &platform.Platform{Env: w.env}
	app := &App{Platform: p, Store: &index.Store{Platform: p, Shipped: w.shipped}}
	if root, err := app.Catalog(); err != nil || root.Find("parts list") == nil || root.Find("work list") != nil {
		t.Error(root, err)
	}
}

// A long help would push the error off the screen.
func TestAPersonSeesTheError(t *testing.T) {
	w := newWorld(t)
	w.person = true
	w.want("an option", w.run("", "parts", "log"), 2, "",
		"Missing required parameter: '<part id>'\nUsage: qits parts log [-hV] [-o=table|json] <part id>\n`qits parts log --help` says more.\n")
	w.want("a wrong word", w.run("", "parts", "lst"), 2, "", "Unmatched argument at index 1: 'lst'\nUsage: qits parts [-hV] [-o=table|json] [COMMAND]\nCommands: ")
	if code := w.run("", "parts"); code != 2 || !strings.HasPrefix(w.err, "Usage: qits parts ") || !strings.HasSuffix(w.err, "\n\nName a command.\n") {
		t.Error("no command:", code, w.err)
	}
}
