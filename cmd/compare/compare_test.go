package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/golden"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// parts are the services with one known service, and no way to others.
func parts(t *testing.T) *services {
	recordings, err := golden.Read(fstest.MapFS{
		"index.json": {Data: []byte(`{"states":[{"name":"a part","params":{"id":"7","shelf":"a b"},"operations":[
			{"operationId":"getPart","method":"GET","path":"/parts/api/parts/{id}","query":{"shelf":"{shelf}"},"status":200,"file":"one.json"},
			{"operationId":"setPart","method":"PUT","path":"/parts/api/parts/{id}","body":{"name":"x {shelf}"},"status":200,"file":"one.json"},
			{"operationId":"setPart","method":"PUT","path":"/parts/api/parts/{id}","status":409,"file":"busy.json"}]}]}`)},
		"one.json": {Data: []byte(`{"id":7}`)}, "busy.json": {Data: []byte(`{"message":"busy"}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &services{platform: &platform.Platform{Env: platform.Env{}}, known: map[string]func() (*service, error){
		"parts": func() (*service, error) { return &service{recordings: recordings}, nil }}}
}

func ask(t *testing.T, h *host, method, path, body string) (int, string) {
	t.Helper()
	request, _ := http.NewRequest(method, h.URL+path, strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+madeUp)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var said strings.Builder
	response.Write(&said)
	return response.StatusCode, said.String()
}

func TestFake(t *testing.T) {
	h := fake(parts(t), "PUT", "/parts/api/parts/{id}", &answer{status: 418}, "a part")
	defer h.Close()
	if status, said := ask(t, h, "GET", "/parts/api/parts/8?b=2&a=1", ""); status != 200 || !strings.Contains(said, `{"id":7}`) {
		t.Error(status, said)
	}
	if status, _ := ask(t, h, "PUT", "/parts/api/parts/8", `{"b": 1, "a": 2}`); status != 418 || len(h.wrong) != 0 {
		t.Error(status, h.wrong)
	}
	want := []string{"GET /parts/api/parts/8?a=1&b=2", `PUT /parts/api/parts/8 {"a":2,"b":1}`}
	if !slices.Equal(h.requests, want) {
		t.Errorf("%q", h.requests)
	}
	// What nobody recorded, and a service nobody knows, make the run worthless.
	ask(t, h, "DELETE", "/parts/api/parts/8", "")
	ask(t, h, "GET", "/shelves/api/shelves", "")
	if len(h.wrong) != 2 {
		t.Errorf("%q", h.wrong)
	}
	if found := compare(outcome{wrong: h.wrong}, outcome{}); len(found) != 2 || found[0].kind != "not compared" {
		t.Error(found)
	}
}

// The live proxy passes on reads, with the real token, and no write.
func TestLiveOnlyReads(t *testing.T) {
	var arrived []string
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		arrived = append(arrived, r.Method+" "+r.RequestURI+" "+r.Header.Get("Authorization"))
		w.WriteHeader(404)
		fmt.Fprint(w, `{"message":"none"}`)
	}))
	defer service.Close()
	s := parts(t)
	s.platform.Env = platform.Env{"QITS_TOKEN": "real", "QITS_DOMAIN": "example.org", "QITS_PARTS_URL": service.URL}
	h := live(s)
	defer h.Close()
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE", "OPTIONS", "HEAD"} {
		if status, _ := ask(t, h, method, "/parts/api/parts", "{}"); status != 403 {
			t.Error(method, status)
		}
	}
	if len(arrived) != 0 || len(h.wrong) != 6 {
		t.Errorf("%q %q", arrived, h.wrong)
	}
	if status, said := ask(t, h, "GET", "/parts/api/parts/a%2Fb?x=1", ""); status != 404 || !strings.Contains(said, "none") {
		t.Error(status, said)
	}
	if !slices.Equal(arrived, []string{"GET /parts/api/parts/a%2Fb?x=1 Bearer real"}) {
		t.Errorf("%q", arrived)
	}
}

// A program gets nothing of the caller, and each service at the fake.
func TestProgramKnowsNoPlatform(t *testing.T) {
	t.Setenv("QITS_TOKEN", "the caller's")
	t.Setenv("QITS_DOMAIN", "example.org")
	file := filepath.Join(t.TempDir(), "program")
	script := "#!/bin/sh\nread token < $HOME/qits/t.json\nexport -p\necho \"$token\"\necho \"$QITS_PARTS_URL/x <id>\nUsage: qits\" >&2\nexit 3\n"
	if err := os.WriteFile(file, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	h := newHost(parts(t), nil)
	defer h.Close()
	got, err := program{"test", file}.run(h, "", "x")
	if err != nil || got.exit != 3 || got.err != "/x <>" {
		t.Fatal(got, err)
	}
	for _, bad := range []string{"caller", "example.org", "QITS_DOMAIN", "QITS_TOKEN"} {
		if strings.Contains(got.out, bad) {
			t.Errorf("it knows %s: %s", bad, got.out)
		}
	}
	if !strings.Contains(got.out, madeUp) || !strings.Contains(got.out, h.URL+"/idp") {
		t.Error("it has no made-up session: ", got.out)
	}
	for _, line := range regexp.MustCompile(`QITS_\w+_URL=.*`).FindAllString(got.out, -1) {
		if !strings.Contains(line, h.URL) {
			t.Error(line)
		}
	}
	// A service missing in `apps` would be asked at this address.
	if err := os.WriteFile(file, []byte("#!/bin/sh\necho \"Cannot reach https://x.qits."+nowhere+"\" >&2\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got, err := (program{"test", file}).run(h, ""); err != nil || len(got.wrong) != 1 {
		t.Error(got, err)
	}
}

func TestEachKindOfDifference(t *testing.T) {
	same := outcome{exit: 1, err: "no", out: `{"a":[{"b":1},{"b":2}]}`, requests: []string{"PUT /a/7 {}"}}
	with := func(change func(*outcome)) outcome {
		next := same
		change(&next)
		return next
	}
	for want, c := range map[string]struct {
		java outcome
		json bool
	}{
		"": {same, true},
		"exit: Go 1 after PUT /a/7 {} «no», Java 0 after PUT /a/7 {} «no»": {with(func(o *outcome) { o.exit = 0 }), true},
		`request: PUT /a/7: Go {}, Java {"x":1}`:                           {with(func(o *outcome) { o.requests = []string{`PUT /a/7 {"x":1}`} }), true},
		"request: Go PUT /a/7 {}, Java GET /a + PUT /a/7 {}":               {with(func(o *outcome) { o.requests = []string{"GET /a", "PUT /a/7 {}"} }), true},
		"stderr: Go «no», Java «never»":                                    {with(func(o *outcome) { o.err = "never" }), true},
		"stderr: Java says first «hint:»":                                  {with(func(o *outcome) { o.err = "hint: no" }), true},
		"json: .a[].b":                                                     {with(func(o *outcome) { o.out = `{"a":[{"b":1},{"b":3}]}` }), true},
		"json: .a[].b only in Go, .a[].c only in Java":                     {with(func(o *outcome) { o.out = `{"a":[{"b":1},{"c":2}]}` }), true},
		"json: only the layout":                                            {with(func(o *outcome) { o.out = `{"a": [{"b":1},{"b":2}]}` }), true},
		"json: Go prints JSON, Java nothing":                               {with(func(o *outcome) { o.out = "" }), true},
		`table: Go «{"a":[{"b":1},{"b":2}]}», Java «»`:                     {with(func(o *outcome) { o.out = "" }), false},
	} {
		got := ""
		for _, d := range append(compare(same, c.java), output(same, c.java, c.json)...) {
			got += d.String()
		}
		if got != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	}
}

func TestHelp(t *testing.T) {
	goes := "Usage: qits x [-hV] [--limit=<n>]\n       --kind=<kind> [-o=table|json] <id>\nDoes x.\n      <id>     It.\n" +
		"  -h, --help   Help.\n      --kind=<kind>  The kind.\n      --limit=<n>\n  -o, --output=table|json\n\nExit codes:\n  0   Done.\n  1   No.\n\nExamples:\n  qits x --kind a:b long\n  qits x\n"
	java := "Usage: qits x [-hV] [--kind=<k>] [--kind-url=<url>]\n              [-o=table|json] <the id>\nDoes x.\n      <the id>   It.\n" +
		"  -h, --help   Help.\n      --kind=<k>\n      --kind-url=<url>\n      --limit\n  -o, --output=table|json\n\nExit codes:\n  0   Done.\n  1   No.\n  3   Later.\n\nExamples:\n  qits x --kind a:\nb long\n"
	var got []string
	for _, d := range helps(goes, java) {
		got = append(got, d.text)
	}
	want := []string{"only Go has <id>", "Go requires --kind=", "only Go has --limit=", "only Java has <the id>",
		"only Java has --kind-url=", "only Java has --limit", "only Java has exit code 3", "only Go has example qits x"}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}

func TestTools(t *testing.T) {
	goes := map[string]tool{"a_b": {arguments: []string{"id: string (required)", "x: string"}, reads: true}, "c": {}}
	java := map[string]tool{"a_b": {arguments: []string{"id: string", "x: string"}}, "d": {}}
	for command, want := range map[string]int{"a b": 2, "c": 1, "d": 1, "e": 0} {
		if got := catalogues(command, goes, java); len(got) != want {
			t.Error(command, got)
		}
	}
}

func TestCases(t *testing.T) {
	least := 1.0
	command := &index.Command{Command: "parts set", OperationID: "setPart", Method: "PUT", Path: "/parts/api/parts/{id}", Args: []index.Arg{
		{Key: "id", In: "path", Name: "id", Position: 1, Type: "integer", Required: true, Minimum: &least},
		{Key: "body.name", In: "body", Name: "name", Type: "string", Options: []string{"--name"}},
		{Key: "body.dry", In: "body", Name: "dry", Type: "boolean", Options: []string{"--dry"}},
		{Key: "body.kind", In: "body", Name: "kind", Type: "string", Enum: []any{"NEW"}, Options: []string{"--kind"}},
	}}
	known, _ := parts(t).get("parts")
	lines := map[string]string{}
	for _, one := range tests(command, known) {
		if one.own == nil {
			t.Error(one.name, "has no answer")
		}
		lines[one.name] = strings.Join(one.args, "|")
	}
	for name, want := range map[string]string{
		"HTTP 200: a part":         "parts|set|--name=x a b|7|--output=json",
		"HTTP 409: a part":         "parts|set|7|--output=json",
		"as a table":               "parts|set|--name=x a b|7",
		"only what is required":    "parts|set|7|--output=json",
		"with --dry":               "parts|set|--dry|7|--output=json",
		"without <n>":              "parts|set|--name=x a b|--output=json",
		"-1 as <n>":                "parts|set|--name=x a b|-1|--output=json",
		"the other case in --kind": "parts|set|--name=x a b|--kind=new|7|--output=json",
		"odd characters":           "parts|set|--name=" + odd + "|7|--output=json",
		"--name without a value":   "parts|set|7|--output=json|--name",
	} {
		if lines[name] != want {
			t.Errorf("%s: %s", name, lines[name])
		}
	}
}

func TestReport(t *testing.T) {
	s, err := readSettings([]byte("allowed:\n- { is: 'help: a.*', why: all, ticket: t-1 }\n- { command: x y, is: 'json: b', why: one, ticket: t-2 }\n- { is: 'nothing', why: old, ticket: t-3 }"))
	if err != nil {
		t.Fatal(err)
	}
	d := func(kind, text string) difference { return difference{kind, text, "case"} }
	var out strings.Builder
	different := (&comparison{settings: s}).report(&out, []result{
		{command: "x y", differences: []difference{d("help", "abc"), d("json", "b")}},
		{command: "x yz", differences: []difference{d("json", "b")}},
		{command: "z", differences: []difference{d("help", "abc")}},
	}, true)
	want := `allowed   x y (0 cases)
    allowed: one (t-2) [case]
DIFFERENT x yz (0 cases)
    DIFFERENT json: b [case]
equal     z (0 cases)

3 commands: 1 equal, 1 allowed, 1 different, 0 only in Go.
Allowed in every command, and not repeated above:
- all (t-1)
OUT OF DATE: compare.yml allows "nothing", and nothing differs so.
`
	if !different || out.String() != want {
		t.Error(different, out.String())
	}
	if _, err := readSettings([]byte("allowed: [{ is: x, why: y }]")); err == nil {
		t.Error("an entry without a ticket")
	}
}

func TestSettings(t *testing.T) {
	if _, err := readSettings(stated); err != nil {
		t.Error(err)
	}
}

func TestValues(t *testing.T) {
	answer, _ := parsed(`{"z":[{"id":"1","on":false},{"id":"2","on":true}],"a":{"m":[{"Name":""},{"Name":"n"}]}}`)
	if found(answer, "id") != "1" || found(holding(answer, map[string]any{"on": true}), "id") != "2" || found(found(answer, "m"), "Name") != "n" || found(answer, "x") != nil {
		t.Error(answer)
	}
	if !later("2026.1222.90719", "2026.1221.234338") || later("2026.1", "2026.1") || !golden.Fits("/a/{x}/b", "/a/1/b") || golden.Fits("/a/{x}/b", "/a/1/c") || golden.Fits("/a/{x}", "/a/1/c") {
		t.Error("versions or paths")
	}
}
