package index

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// The committed file. A test cannot ask the services, so it only sees what
// is malformed.
func TestShippedIndex(t *testing.T) {
	idx, err := Shipped()
	if err != nil {
		t.Fatal(err)
	}
	if wrong := Check(idx); len(wrong) > 0 {
		t.Error(strings.Join(wrong, "\n"))
	}
	if len(idx.Services) == 0 {
		t.Error("no services")
	}
}

// By force, qits-projects takes up to 40 s to say what the worker left, longer
// than the default waits (qits-5552).
func TestTheEndOfAWorkerHasAMinute(t *testing.T) {
	idx, err := Shipped()
	if err != nil {
		t.Fatal(err)
	}
	projects := idx.Services[indexOf(idx.Services, "projects")]
	end := projects.command(t, "workers end")
	if got := end.Timeout(); got != time.Minute {
		t.Errorf("it waits %s", got)
	}
}

func spec(t *testing.T, service string) Part {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + service + ".yml")
	if err != nil {
		t.Fatal(err)
	}
	part, _, err := FromSpec(service, raw)
	if err != nil {
		t.Fatal(err)
	}
	return part
}

func (p Part) command(t *testing.T, name string) Command {
	t.Helper()
	i := slices.IndexFunc(p.Commands, func(c Command) bool { return c.Command == name })
	if i < 0 {
		t.Fatalf("no command %s", name)
	}
	return p.Commands[i]
}

func TestFromSpec(t *testing.T) {
	raw, _ := os.ReadFile("testdata/parts.yml")
	part, problems, err := FromSpec("parts", raw)
	if err != nil || part.SpecVersion != "7" || len(part.Commands) != 9 {
		t.Fatal(err, part.SpecVersion, len(part.Commands))
	}
	if len(problems) != 2 || !strings.Contains(problems[0], "`parts broken` is left out") ||
		!strings.Contains(problems[1], "the group `shelves` is left out") {
		t.Error(problems)
	}
	if group := part.Groups["parts"]; len(part.Groups) != 2 || group.Summary != "The parts on the shelves." || len(group.Notes) != 1 {
		t.Errorf("%+v", part.Groups)
	}
	list := part.command(t, "parts list")
	var keys []string
	for _, arg := range list.Args {
		keys = append(keys, arg.Key)
	}
	if got := strings.Join(keys, " "); got != "shelfId X-Trace bodies kind limit tag view" {
		t.Error(got)
	}
	limit, tag := list.Args[4], list.Args[5]
	if *limit.Minimum != 1 || *limit.Maximum != 100 || tag.Items != "string" || len(tag.Enum) != 2 || tag.Minimum != nil {
		t.Errorf("%+v %+v", limit, tag)
	}
	if got := part.command(t, "shelves list").Roles; strings.Join(got, " ") != "qits:admin qits:agent" {
		t.Error(got)
	}
	if got := part.command(t, "parts log"); got.Seconds != 90 || got.AnswerType != "text/plain" {
		t.Errorf("%+v", got)
	}
	change := part.command(t, "parts change")
	if about, hall := change.Args[0], change.Args[3]; change.MinFields != 1 || !about.Blank || len(hall.Values) != 1 || hall.Switch() || hall.Value() != "<n|none>" {
		t.Errorf("%+v", change)
	}
	if lent := change.Args[2]; lent.Switch() || lent.Value() != "<on|off>" {
		t.Errorf("%+v", lent)
	}
	if shelf := change.Args[4]; shelf.Value() != "<shelf|none>" {
		t.Errorf("%+v", shelf)
	}
	// The schema stands alone, and one made of itself ends.
	schema := string(part.command(t, "parts add").BodySchema)
	if strings.Count(schema, `"weight"`) != 2 || !strings.Contains(schema, `"items":{"$ref":"#/components/schemas/Part"}`) {
		t.Error(schema)
	}
	if wrong := Check(Index{MadeAt: time.Now(), Services: []Part{part, spec(t, "orchestrator")}}); wrong != nil {
		t.Error(wrong)
	}
	for _, broken := range []string{"", "<html>", "a: [", "openapi: 3.1.0", "[]"} {
		if _, _, err := FromSpec("x", []byte(broken)); err == nil {
			t.Errorf("%q was read", broken)
		}
	}
}

func TestFromSpecLeavesOutASecondClaim(t *testing.T) {
	doc := `{"openapi":"3.1.0","paths":{"/a":{"get":{"x-qits-action":{"command":"a","summary":"x"}}},"/b":{"get":{"x-qits-action":{"command":"a","summary":"y"}}}}}`
	part, problems, err := FromSpec("x", []byte(doc))
	if err != nil || len(part.Commands) != 1 || len(problems) != 1 || part.Commands[0].Path != "/a" {
		t.Error(part, problems, err)
	}
}

func TestCommandsKeepsTheOwner(t *testing.T) {
	part := func(service string, names ...string) Part {
		p := Part{Service: service}
		for _, name := range names {
			p.Commands = append(p.Commands, Command{Command: name})
		}
		return p
	}
	parts := []Part{part("b", "x", "y", "z"), part("a", "x", "y"), part("c", "y")}
	commands, clashes := Commands(parts, Index{Services: []Part{part("b", "x")}})
	got := ""
	for _, c := range commands {
		got += c.Command + "=" + c.Service + " "
	}
	if got != "x=b y=a z=b " {
		t.Error(got)
	}
	if fmt.Sprint(clashes) != "[The services b and a both offer `qits x`; b keeps it. The services a and b both offer `qits y`; a keeps it."+
		" The services a and c both offer `qits y`; a keeps it.]" {
		t.Error(clashes)
	}
}

func TestCheck(t *testing.T) {
	bad := Index{Services: []Part{{}, {Service: "a", SpecVersion: "1", Commands: []Command{
		{Command: "x", Summary: "s", Method: "GET", Path: "/p", Stdin: "body", ExactlyOne: []string{"n"},
			Args: []Arg{{Key: "id", In: "path", Name: "id"}}}, {Command: "x"}}}}}
	wrong := strings.Join(Check(bad), "\n")
	for _, want := range []string{"madeAt", `service ""`, "is there twice", "no summary", "no schema", "neither option nor position", "not in the path", "exactlyOne"} {
		if !strings.Contains(wrong, want) {
			t.Errorf("%q is not found in\n%s", want, wrong)
		}
	}
	for _, raw := range []string{"{", `{"format":99}`} {
		if _, err := Parse([]byte(raw)); err == nil {
			t.Error(raw)
		}
	}
}

func TestSplitCompletes(t *testing.T) {
	for _, c := range []struct {
		in, cmd string
		fixed   []string
	}{
		{"", "", nil},
		{"agents list", "agents list", nil},
		{"agents list --state ACTIVE", "agents list", []string{"--state", "ACTIVE"}},
		{"agents list --state=ACTIVE --project qits", "agents list", []string{"--state=ACTIVE", "--project", "qits"}},
		{"--state ACTIVE", "", []string{"--state", "ACTIVE"}},
	} {
		cmd, fixed := SplitCompletes(c.in)
		if cmd != c.cmd || !slices.Equal(fixed, c.fixed) {
			t.Errorf("%q: got (%q, %v), want (%q, %v)", c.in, cmd, fixed, c.cmd, c.fixed)
		}
	}
}

func TestCheckCompletes(t *testing.T) {
	option := func(name, completes string) Arg {
		return Arg{Key: name, Options: []string{"--" + name}, Completes: completes, Required: true}
	}
	parts := []Part{
		{Service: "a", Commands: []Command{{Command: "a show", Args: []Arg{
			option("project", "projects list"), option("ok", "b list"), option("other", "b by-repo"), option("gone", "nope"),
			option("write", "b add"), option("bare", "b raw"),
			{Key: "colok", Options: []string{"--colok"}, Completes: "b cols", Column: "SUBJECT"},
			{Key: "colbad", Options: []string{"--colbad"}, Completes: "b cols", Column: "NOPE"},
			option("fixedok", "b by-repo --repository foo"),
			option("fixedeq", "b by-repo --repository=foo"),
			option("fixedhand", "projects list --state ACTIVE"),
			option("fixedmiss", "b by-repo --state ACTIVE"),
			option("fixedgone", "nope --state ACTIVE"),
		}}}},
		{Service: "b", Commands: []Command{
			{Command: "b list", Method: "GET", Output: Output{Columns: []string{"id"}}, Args: []Arg{option("project", "")}},
			{Command: "b by-repo", Method: "GET", Output: Output{Columns: []string{"id"}}, Args: []Arg{option("repository", "")}},
			{Command: "b cols", Method: "GET", Output: Output{Columns: []string{"username", "subject"}}},
			{Command: "b add", Method: "POST"}, {Command: "b raw", Method: "GET"}}},
	}
	wrong := strings.Join(CheckCompletes(parts, []string{"projects list"}), "\n")
	want := "a show: other completes `b by-repo`, which needs --repository\n" +
		"a show: gone completes `nope`, which is no command\n" +
		"a show: write completes `b add`, which does not read\n" +
		"a show: bare completes `b raw`, which has no columns\n" +
		`a show: colbad completes ` + "`b cols`" + `, which has no column "NOPE"` + "\n" +
		"a show: fixedmiss completes `b by-repo --state ACTIVE`, which needs --repository\n" +
		"a show: fixedgone completes `nope --state ACTIVE`, which is no command"
	if wrong != want {
		t.Error(wrong)
	}
	args := parts[0].Commands[0].Args
	if args[0].Completes == "" || args[1].Completes == "" || args[2].Completes != "" || args[6].Completes == "" || args[6].Column != "SUBJECT" || args[7].Completes != "" || args[7].Column != "" ||
		args[8].Completes != "b by-repo --repository foo" || args[9].Completes != "b by-repo --repository=foo" || args[10].Completes != "projects list --state ACTIVE" || args[11].Completes != "" || args[12].Completes != "" {
		t.Error(args)
	}
}

// live is a fake platform: qits-dns and the services it lists.
type live struct {
	specs map[string]string // by service
	dns   int               // status
}

func (l *live) start(t *testing.T) platform.Env {
	env := platform.Env{"QITS_TOKEN": "x"}
	add := func(app string, h http.HandlerFunc) {
		server := httptest.NewServer(h)
		t.Cleanup(server.Close)
		env[platform.Variable(app)] = server.URL
	}
	for service := range l.specs {
		add(service, func(w http.ResponseWriter, r *http.Request) {
			doc := l.specs[service]
			tag := fmt.Sprintf(`"%d"`, len(doc))
			if r.URL.Path != "/"+platform.Prefix(service)+"/q/openapi" || doc == "" {
				w.WriteHeader(404)
				return
			}
			w.Header().Set("ETag", tag)
			if r.Header.Get("If-None-Match") == tag {
				w.WriteHeader(304)
				return
			}
			fmt.Fprint(w, doc)
		})
	}
	add("dns", func(w http.ResponseWriter, r *http.Request) {
		if l.dns != 0 {
			w.WriteHeader(l.dns)
			return
		}
		records := []map[string]any{
			{"name": "@", "exposure": "public"}, {"name": "public.qits", "exposure": "public", "application": "qits-public"},
			{"name": "qits", "exposure": "private", "application": "qits-landing"}, {"name": "node.qits", "exposure": "private"}}
		for service := range l.specs {
			if service == "nodes" { // and a node, which is no service
				records = append(records, map[string]any{"name": "nodes", "exposure": "private", "application": "nodes-control"},
					map[string]any{"name": "laptop.nodes", "exposure": "private", "application": "nodes-control"})
				continue
			}
			records = append(records, map[string]any{"name": service + ".qits", "exposure": "private", "application": service})
		}
		json.NewEncoder(w).Encode(records)
	})
	return env
}

func oneCommand(name, summary string) string {
	return `{"openapi":"3.1.0","info":{"version":"1"},"paths":{"/a":{"get":{"x-qits-action":{"command":"` + name + `","summary":"` + summary + `"}}}}}`
}

func summaries(parts []Part) string {
	commands, _ := Commands(parts, Index{})
	out := ""
	for _, c := range commands {
		out += c.Command + ":" + c.Summary + " "
	}
	return out
}

func TestRefresh(t *testing.T) {
	l := &live{specs: map[string]string{"a": oneCommand("a x", "one")}}
	env := l.start(t)
	shipped := Index{Format: Format, MadeAt: time.Now().Add(-time.Hour), Services: []Part{{Service: "a", Commands: []Command{{Command: "a x", Summary: "shipped"}}}}}
	dir := filepath.Join(t.TempDir(), "qits", "commands")
	store := func() *Store { return &Store{Platform: &platform.Platform{Env: env}, Shipped: shipped, Dir: dir} }
	ctx := context.Background()

	if got := summaries(store().Parts()); got != "a x:shipped " {
		t.Error(got)
	}
	// The first command asks for a refresh, the next one does not.
	if !store().Due("a") || store().Due("a") {
		t.Error("due once")
	}
	if got := summaries(store().Parts()); got != "a x:shipped " {
		t.Error("the mark replaced the shipped part: " + got)
	}
	if _, _, err := store().Refresh(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	if got := summaries(store().Parts()); got != "a x:one " {
		t.Error(got)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	info, _ := os.Stat(files[0])
	folder, _ := os.Stat(dir)
	if len(files) != 1 || info.Mode().Perm() != 0o600 || folder.Mode().Perm() != 0o700 {
		t.Error(files, info.Mode(), folder.Mode())
	}
	// Not changed: 304, and the part stays.
	if part, _, err := store().Refresh(ctx, "a"); err != nil || part.Commands[0].Summary != "one" {
		t.Error(part, err)
	}
	// Old: due again.
	old := time.Now().Add(-2 * TTL)
	os.Chtimes(files[0], old, old)
	if !store().Due("a") {
		t.Error("an old part is not due")
	}
	// A new service, and one that does not answer.
	l.specs["a"] = ""
	if got := summaries(store().RefreshAll(ctx)); got != "a x:one " {
		t.Error("a failed refresh lost the part: " + got)
	}
	// Another platform does not see this one's cache.
	other := store()
	other.Platform = &platform.Platform{Env: platform.Env{"QITS_TOKEN": "x", "QITS_DOMAIN": "example.org"}}
	if got := summaries(other.Parts()); got != "a x:shipped " {
		t.Error(got)
	}
	// A newer release wins over an older cache.
	newer := store()
	newer.Shipped.MadeAt = time.Now().Add(time.Hour)
	if got := summaries(newer.Parts()); got != "a x:shipped " {
		t.Error(got)
	}
	// A file somebody else can write, and one of another format, are not read.
	os.Chmod(files[0], 0o666)
	if got := summaries(store().Parts()); got != "a x:shipped " {
		t.Error(got)
	}
	os.WriteFile(files[0], []byte(`{"format":0}`), 0o600)
	os.Chmod(files[0], 0o600)
	if got := summaries(store().Parts()); got != "a x:shipped " {
		t.Error(got)
	}
}

func TestRefreshAllFindsANewService(t *testing.T) {
	l := &live{specs: map[string]string{"a": oneCommand("a x", "one"), "registry": oneCommand("artifacts x", "two"),
		"nodes": oneCommand("nodes x", "four")}}
	env := l.start(t)
	store := &Store{Platform: &platform.Platform{Env: env}, Dir: t.TempDir()}
	if got := summaries(store.RefreshAll(context.Background())); got != "a x:one artifacts x:two nodes x:four " {
		t.Error(got)
	}
	if got := summaries(store.Parts()); got != "a x:one artifacts x:two nodes x:four " {
		t.Error(got)
	}
	// Without the list of services, the known ones are refreshed.
	l.dns, l.specs["a"] = 403, oneCommand("a x", "three")
	if got := summaries(store.RefreshAll(context.Background())); got != "a x:three artifacts x:two nodes x:four " {
		t.Error(got)
	}
	store.Dir = "" // no cache: only this process has it
	if got := summaries(store.RefreshAll(context.Background())); got != "" {
		t.Error(got)
	}
	if store.Due("a") {
		t.Error("due without a cache")
	}
	store.Dir = "/proc/none"
	if store.Due("a") {
		t.Error("due with a cache that cannot be written")
	}
}

func TestRefreshNeedsAnAddressAndADocument(t *testing.T) {
	l := &live{specs: map[string]string{"a": "<html>"}}
	store := &Store{Platform: &platform.Platform{Env: l.start(t)}, Dir: t.TempDir()}
	for _, service := range []string{"a", "unknown"} {
		if _, _, err := store.Refresh(context.Background(), service); err == nil {
			t.Error(service)
		}
	}
	l.specs["a"] = oneCommand("a", "b")
	if _, err := Services(context.Background(), &platform.Platform{Env: platform.Env{"QITS_TOKEN": "x", "QITS_DNS_URL": store.Platform.Env["QITS_A_URL"]}}); err == nil {
		t.Error("read records from a 404")
	}
}

func TestLabels(t *testing.T) {
	for want, arg := range map[string]Arg{
		"--days <days>[,<days>...]": {Name: "days", Options: []string{"--days"}, Type: "array"},
		"--limit <n>":               {Name: "limit", Options: []string{"--limit"}, Type: "integer"},
		"<lease id> <lease id>":     {Name: "id", Label: "lease id", Type: "integer"},
		"<name> <name>":             {Name: "owner.name", Type: "string"},
	} {
		if got := arg.Shown() + " " + arg.Value(); got != want {
			t.Errorf("%q, not %q", got, want)
		}
	}
}
