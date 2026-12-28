package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

func TestLinks(t *testing.T) {
	l := newLinks([]string{"qits", " qits-ci ", "", "qits"}, "https://l", false)
	link := func(slug, n string) string {
		return "[" + slug + "-" + n + "](https://l/projects/" + slug + "/work/detail/" + slug + "-" + n + ")"
	}
	for text, want := range map[string]string{
		"see qits-1, qits-ci-22.":                               "see " + link("qits", "1") + ", " + link("qits-ci", "22") + ".",
		"(qits-1) \"qits-2\" üb qits-3!":                        "(" + link("qits", "1") + ") \"" + link("qits", "2") + "\" üb " + link("qits", "3") + "!",
		"ticket/qits-1 xqits-1 .qits-1 -qits-1 _qits-1 üqits-1": "", "qits-1-x qits-1x qits-1_ qits-1ü qits- qits-x": "",
		"[qits-1](u) [qits-1]": "", "qits-1](": "", "`qits-1` and `x": "", "other-1": "", "": "",
		"`a` qits-1 `b`":             "`a` " + link("qits", "1") + " `b`",
		"```\nqits-1\n```\nqits-2\n": "```\nqits-1\n```\n" + link("qits", "2") + "\n",
		"  ~~~sh\nqits-1\n":          "",
	} {
		if want == "" {
			want = text
		}
		if got, _ := l.text(text, false); got != want {
			t.Errorf("%q: %q", text, got)
		}
	}
	if got, open := l.text("qits-1\n```", true); got != "qits-1\n```" || open {
		t.Error(got, open)
	}
	if got, open := l.text("a\n```\nb", false); got != "a\n```\nb" || !open {
		t.Error(got, open)
	}
	if got := newLinks([]string{"q"}, "l", true).link(workID{"q", "q-1"}); got != "\x1b]8;;l/projects/q/work/detail/q-1\x1b\\q-1\x1b]8;;\x1b\\" {
		t.Errorf("%q", got)
	}
	if got := l.ids("`qits-1` x/qits-2 qits-3"); !slices.Equal(got, []workID{{"qits", "qits-1"}, {"qits", "qits-3"}}) {
		t.Error(got)
	}
	if got := quote("a\"\\\n\t\x01\x1b\x7f\u2028<ü"); got != `"a\"\\\n\t\u0001\u001B`+"\x7f\u2028<ü\"" {
		t.Error(got)
	}
}

// home is a workspace without a network.
type home struct {
	t       *testing.T
	env     platform.Env
	spawned []string
}

func newHome(t *testing.T) *home {
	dir := t.TempDir()
	return &home{t: t, env: platform.Env{"QITS_TOKEN": "made-up", "QITS_DOMAIN": "example.org", "XDG_CACHE_HOME": dir}}
}

func (h *home) file(name string) string { return filepath.Join(h.env["XDG_CACHE_HOME"], "qits", name) }

func (h *home) write(name, text string, age time.Duration) {
	h.t.Helper()
	then := time.Now().Add(-age)
	if os.MkdirAll(filepath.Dir(h.file(name)), 0o755) != nil || os.WriteFile(h.file(name), []byte(text), 0o644) != nil ||
		os.Chtimes(h.file(name), then, then) != nil {
		h.t.Fatal(name)
	}
}

func (h *home) read(name string) string {
	raw, err := os.ReadFile(h.file(name))
	if err != nil {
		return err.Error()
	}
	return string(raw)
}

// run is what a command prints, stderr after stdout.
func (h *home) run(run func(context.Context, *handwritten.Call) error, stdin string, values map[string]any) string {
	h.t.Helper()
	h.spawned = nil
	if values["limit"] == nil {
		values = map[string]any{"limit": json.Number("5"), "refresh": values["refresh"], "style": values["style"], "report-quota": values["report-quota"]}
		for name, value := range values {
			if value == nil {
				delete(values, name)
			}
		}
	}
	var out bytes.Buffer
	err := run(context.Background(), &handwritten.Call{Line: &command.Line{Values: values}, In: strings.NewReader(stdin), Out: &out, Err: &out,
		Platform: &platform.Platform{Env: h.env}, Terminal: stdin == "a terminal",
		Spawn: func(args ...string) { h.spawned = append(h.spawned, strings.Join(args, " ")) }})
	if err != nil {
		return "error: " + err.Error()
	}
	return out.String()
}

const shown = `{"hookSpecificOutput":{"hookEventName":"MessageDisplay","displayContent":"[qits-1](https://qits.example.org/projects/qits/work/detail/qits-1)"}}` + "\n"

func TestTheHook(t *testing.T) {
	h := newHome(t)
	const one = `{"message_id":"m/1","index":0,"delta":"qits-1"}`
	const refresh = "agents claude hook work-links --refresh"
	if got := h.run(workLinks, one, nil); got != shown {
		t.Error(got)
	}
	// Without a cache the first run starts a refresh, and the next one does not.
	if !slices.Equal(h.spawned, []string{refresh}) || h.read("work-links.json") != "{}" {
		t.Error(h.spawned)
	}
	if h.run(workLinks, one, nil); h.spawned != nil {
		t.Error(h.spawned)
	}
	h.write("work-links.json", `{"slugs":["x"]}`, 2*time.Hour)
	if got := h.run(workLinks, one, nil); got != "" || len(h.spawned) != 1 { // old, and still used
		t.Error(got, h.spawned)
	}
	h.env["QITS_LINK_PROJECTS"] = "qits,x"
	for _, stdin := range []string{"", "nonsense", "null", "[]", "{}", `{"delta":""}`, `{"delta":"no id"}`} {
		if got := h.run(workLinks, stdin, nil); got != "" {
			t.Errorf("%s: %s", stdin, got)
		}
	}
	if got := h.run(workLinks, one, map[string]any{"style": "osc8"}); !strings.Contains(got, `\u001B]8;;https://qits.example.org/`) {
		t.Error(got)
	}
	h.env["QITS_LANDING_URL"] = "https://qits.example.org/"
	delete(h.env, "QITS_DOMAIN")
	if got := h.run(workLinks, one, nil); got != shown {
		t.Error(got)
	}
	delete(h.env, "QITS_LANDING_URL")
	if got := h.run(workLinks, one, nil); got != "" {
		t.Error("without an address:", got)
	}
	if got := h.run(workLinks, "a terminal", nil); got != "Reads one MessageDisplay event on stdin. Claude runs this; see --help.\n" {
		t.Error(got)
	}
}

func TestABlockOverSeveralEvents(t *testing.T) {
	h := newHome(t)
	h.env["QITS_LINK_PROJECTS"] = "qits"
	runtime := t.TempDir()
	for _, folder := range []string{"", runtime} {
		h.env["XDG_RUNTIME_DIR"] = folder
		for i, event := range []string{`"m/1","index":0,"delta":"` + "```" + `\n"`, `"m/1","index":1,"delta":"qits-1"`, `"m/2","index":1,"delta":"qits-1"`,
			`"m/1","index":2,"delta":"` + "```" + `\n"`, `"m/1","index":3,"delta":"qits-1"`, `"","index":0,"delta":"~~~"`, `"","index":1,"final":true,"delta":"qits-1"`, `"","index":2,"delta":"qits-1"`} {
			want := ""
			if i == 2 || i == 4 || i == 7 {
				want = shown
			}
			if got := h.run(workLinks, `{"message_id":`+event+`}`, nil); got != want {
				t.Errorf("%d: %s", i, got)
			}
		}
	}
	if left, err := os.ReadDir(filepath.Join(runtime, "qits-work-links")); err != nil || len(left) > 0 {
		t.Error(left, err)
	}
	h.env["XDG_RUNTIME_DIR"] = "/proc/none" // cannot be written
	if got := h.run(workLinks, `{"message_id":"a","delta":"qits-1\n`+"```"+`"}`, nil); !strings.Contains(got, "[qits-1](") {
		t.Error(got)
	}
}

func TestTheStatusLine(t *testing.T) {
	h := newHome(t)
	h.env["QITS_LINK_PROJECTS"] = "q"
	h.env["QITS_LANDING_URL"] = "L"
	transcript := filepath.Join(t.TempDir(), "t")
	stdin := `{"transcript_path":"` + transcript + `"}`
	link := func(id string) string {
		return "\x1b]8;;L/projects/q/work/detail/" + id + "\x1b\\" + id + "\x1b]8;;\x1b\\"
	}
	if got := h.run(workItems, stdin, nil); got != "" {
		t.Error("no transcript:", got)
	}
	lines := `{"type":"assistant","message":{"content":[{"type":"text","text":"q-1 q-2"}]}}
{"type":"user","message":{"content":[{"type":"tool_result","content":"q-3"},{"type":"tool_result","content":[{"type":"text","text":"q-4 q-1"},{"type":"image","text":"q-8"}]}]}}
{"type":"user","message":{"content":"q-9"}}
{"type":"user","message":{"content":[{"type":"text","text":"q-9"}]}}
{"type":"assis`
	if err := os.WriteFile(transcript, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := h.run(workItems, stdin, nil); got != strings.Join([]string{link("q-1"), link("q-4"), link("q-3"), link("q-2")}, "  ")+"\n" {
		t.Errorf("%q", got)
	}
	if !slices.Equal(h.spawned, []string{"agents claude statusline work-items --refresh=q-1,q-4,q-3,q-2"}) {
		t.Error(h.spawned)
	}
	if h.run(workItems, stdin, nil); h.spawned != nil { // a refresh runs already
		t.Error(h.spawned)
	}
	now := time.Now().UnixMilli()
	states, _ := json.Marshal(map[string]any{"q-1": map[string]any{"status": "done", "checked": now}, "q-4": map[string]any{"status": "REFINED", "blocked": true, "checked": now},
		"q-3": map[string]any{"status": "VERIFIED", "blocked": true, "blockSource": "AGENT_WAITING", "checked": now - 61_000}, "q-7": map[string]any{"checked": now - 25*3600_000}})
	h.write("work-states.json", string(states), 0)
	if got := h.run(workItems, stdin, map[string]any{"limit": json.Number("3")}); got != "🟩 "+link("q-1")+"  ❗🟪 "+link("q-4")+"  ⁉️✅ "+link("q-3")+"\n" {
		t.Errorf("%q", got)
	}
	if !slices.Equal(h.spawned, []string{"agents claude statusline work-items --refresh=q-3"}) || strings.Contains(h.read("work-states.json"), "q-7") {
		t.Error(h.spawned, h.read("work-states.json"))
	}
	delete(h.env, "QITS_LANDING_URL")
	delete(h.env, "QITS_DOMAIN")
	h.env["XDG_CACHE_HOME"] = "/proc/none" // no cache can be kept, so nothing is started either
	if got := h.run(workItems, stdin, map[string]any{"limit": json.Number("0")}); got != "q-1\n" || h.spawned != nil {
		t.Error(got, h.spawned)
	}
	long := `{"type":"assistant","message":{"content":[{"type":"text","text":"q-5"}]}}` + "\n" + strings.Repeat("x", tail) + "\n" + lines
	if err := os.WriteFile(transcript, []byte(long), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := h.run(workItems, stdin, nil); got != "q-1  q-4  q-3  q-2\n" {
		t.Error(got)
	}
	for _, odd := range []string{"", "[]", "{}", `{"transcript_path":"/"}`} {
		if got := h.run(workItems, odd, nil); got != "" {
			t.Error(odd, got)
		}
	}
}

// Antigravity names its transcript in the same field, and writes steps.
func TestTheStatusLineOfAntigravity(t *testing.T) {
	h := newHome(t)
	h.env["QITS_LINK_PROJECTS"] = "q"
	delete(h.env, "QITS_DOMAIN")
	transcript := filepath.Join(t.TempDir(), "transcript.jsonl")
	lines := `{"step_index":0,"type":"USER_INPUT","content":"<USER_REQUEST>q-9</USER_REQUEST>"}
{"step_index":1,"type":"PLANNER_RESPONSE","content":"q-1","tool_calls":[{"name":"run_command","args":{"CommandLine":"q-8"}}]}
{"step_index":2,"type":"GENERIC","content":"q-3 q-4"}
{"step_index":3,"type":"PLANNER_RESPONSE","thinking":"q-7"}
{"step_index":4,"type":"CHECKPOINT","content":"q-6"}
`
	if err := os.WriteFile(transcript, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := h.run(workItems, `{"product":"antigravity","transcript_path":"`+transcript+`"}`, nil); got != "q-4  q-3  q-1\n" {
		t.Errorf("%q", got)
	}
}

// Without a home the caches are in the shared temporary folder, where
// somebody else may have been first. The hook then works without them, and
// touches nothing.
func TestAFolderOfSomebodyElse(t *testing.T) {
	const event = `{"message_id":"m","index":1,"delta":"qits-1"}`
	h := newHome(t)
	delete(h.env, "XDG_CACHE_HOME")
	begin := func() (cache string) {
		t.Setenv("TMPDIR", t.TempDir())
		return h.env.CacheFolders("claude")[0]
	}
	cache := begin()
	if got := h.run(workLinks, event, nil); got != shown || len(h.spawned) != 1 {
		t.Error("nobody was there:", got, h.spawned)
	}
	if info, err := os.Lstat(cache); err != nil || info.Mode().Perm() != 0o700 {
		t.Error(info, err)
	}

	// A link to a folder of ours, with a cache in it.
	cache = begin()
	target := t.TempDir()
	os.Chmod(target, 0o755)
	planted := `{"slugs":["evil"]}`
	if os.WriteFile(filepath.Join(target, slugsFile), []byte(planted), 0o600) != nil || os.Symlink(target, cache) != nil {
		t.Fatal(cache)
	}
	if got := h.run(workLinks, event, nil); got != shown || h.spawned != nil {
		t.Error("a link:", got, h.spawned)
	}
	if raw, _ := os.ReadFile(filepath.Join(target, slugsFile)); string(raw) != planted {
		t.Error(string(raw))
	}
	if info, _ := os.Stat(target); info.Mode().Perm() != 0o755 {
		t.Error(info.Mode())
	}
	if got := h.run(workItems, `{"transcript_path":"/none"}`, nil); got != "" {
		t.Error(got)
	}

	// Files that are links, in a folder of ours.
	cache = begin()
	victim := filepath.Join(t.TempDir(), "victim")
	if os.WriteFile(victim, []byte(planted), 0o600) != nil || os.Mkdir(cache, 0o700) != nil {
		t.Fatal(cache)
	}
	for _, name := range []string{slugsFile, statesFile} {
		if err := os.Symlink(victim, filepath.Join(cache, name)); err != nil {
			t.Fatal(err)
		}
	}
	if got := h.run(workLinks, event, nil); got != shown {
		t.Error("a linked file:", got)
	}
	if readStates(h.env).write() != nil {
		t.Error("the link is not replaced")
	}
	if raw, _ := os.ReadFile(victim); string(raw) != planted {
		t.Error(string(raw))
	}
}

func TestTheRefreshes(t *testing.T) {
	services := testkit.NewServices(t, "GET /projects/api/projects", `{"entries":[{"project":{"slug":"a"}},{"project":{"slug":" "}},{"project":{"slug":"b"}}]}`,
		"GET /projects/api/work/q-1", `{"status":"DONE","blocked":true,"blockSource":"BOTH"}`, "GET /projects/api/work/q-3", `{"status":"OPEN","blockSource":null}`)
	h := newHome(t)
	h.env = services.Env()
	h.env["XDG_CACHE_HOME"] = t.TempDir()
	h.write("work-states.json", `{"q-9":{"status":"DONE","checked":`+json.Number("9999999999999").String()+`}}`, 0)
	slugs := map[string]any{"refresh": true}
	if got := h.run(workLinks, "", slugs); got != "" || h.read("work-links.json") != `{"slugs":["a","b"]}` {
		t.Error(got, h.read("work-links.json"))
	}
	ids := map[string]any{"refresh": []any{"q-1", "q-2", "q-3"}} // q-2 is refused
	if got := h.run(workItems, "", ids); got != "" {
		t.Error(got)
	}
	known := readStates(h.env)
	if len(known.all) != 3 || marker(known.all["q-1"]) != "❗🟩" || marker(known.all["q-3"]) != "" || known.all["q-1"].Checked < time.Now().Add(-time.Minute).UnixMilli() {
		t.Error(h.read("work-states.json"))
	}
	if left, _ := filepath.Glob(h.file("*.tmp")); len(left) > 0 {
		t.Error(left)
	}
	h.env["XDG_CACHE_HOME"] = "/proc/none"
	for _, got := range []string{h.run(workLinks, "", slugs), h.run(workItems, "", ids)} {
		if !strings.HasPrefix(got, "error: Cannot write the work-") {
			t.Error(got)
		}
	}
	h.env = testkit.NewServices(t, "GET /projects/api/projects", `{}`).Env()
	if got := h.run(workLinks, "", slugs); got != "" {
		t.Error(got)
	}
	h.env = testkit.NewServices(t).Env()
	if got := h.run(workLinks, "", slugs); !strings.Contains(got, "HTTP 501") {
		t.Error(got)
	}
}
