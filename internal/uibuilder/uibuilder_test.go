package uibuilder

import (
	"slices"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/commandtest"
)

func services(t *testing.T, more ...string) *testkit.Services {
	from := func(repository string) string {
		return `{"versions":[{"version":"1"},{"version":"2","metadata":{"git.repository.name":"` + repository + `"}}]}`
	}
	return testkit.NewServices(t, append([]string{
		"GET " + docs, `{"sites":[{"name":"@other/x"},{"name":"@routes/a","latestVersion":"2"},{"name":"@routes/b","latestVersion":"2"},{"name":"@contracts/s","latestVersion":"2"},{"name":"@contracts/new"},{"name":"@contracts/empty"}]}`,
		"GET " + docs + "/@routes/a", from("repo-a"), "GET " + docs + "/@routes/b", from("repo-b"),
		"GET " + docs + "/@contracts/s", from("s-goservice"), "GET " + docs + "/@contracts/new", `{"versions":[{"version":"7"}]}`, "GET " + docs + "/@contracts/empty", `{"versions":[]}`,
		"GET " + docs + "/@routes/b/-/2/manifest.json", `{"byRoute":{"/":1,"/x":2},"freezes":[{"file":"d/p.html","route":"/","records":[{"provider":"s","state":"st"}],"triggers":["t"]},{"file":"../up.html"}]}`,
		"GET " + docs + "/@contracts/s/-/2/golden-masters/index.json", `{"provider":"s","states":[{"slug":"one","name":"State one","params":{"p":1},"operations":[{"operationId":"get","file":"one/get.json"},{"operationId":"none"},{"operationId":"bad","file":"../x"},{"operationId":"gone","file":"gone.json"}]}]}`,
		"GET " + docs + "/@contracts/s/-/2/golden-masters/one/get.json", `{"b":1,"a":2}`,
		"GET " + docs + "/@contracts/s/-/2/golden-masters/gone.json", "404 {}",
		"GET " + docs + "/@contracts/s/-/2/entities.json", `{"application":"s","entities":[{"entity":"E","table":"e","dtos":["x","y"]}]}`,
		"GET " + docs + "/@contracts/s/-/9/entities.json", "404 {}",
		"GET " + docs + "/@contracts/new/-/7/entities.json", `{"application":"new"}`,
		"GET " + docs + "/@routes/b/-/2/d/p.html", "<html>\x1b[1m</html>",
	}, more...)...)
}

func run(s *testkit.Services, line string) commandtest.Outcome {
	return commandtest.Run(Commands(), s.Env(), "", strings.Split("ui-builder "+line, " ")...)
}

func TestReads(t *testing.T) {
	s := services(t)
	for line, wants := range map[string][]string{
		"routes --repository repo-b":                               {"SITE     @routes/b\nVERSION  2\nROUTES   2 with freezes\n", "d/p.html    /"},
		"routes --repository repo-b -o json":                       {"{\n  \"site\" : \"@routes/b\",\n  \"version\" : \"2\",\n  \"manifest\" : {\n    \"byRoute\""},
		"freeze --repository repo-b --screenshot d/p.html":         {"triggers      t\n", "PROVIDER  STATE  OPERATION\ns         st     -\n"},
		"freeze --repository repo-b --screenshot d/p.html -o json": {"{\n  \"file\" : \"d/p.html\""},
		"golden-masters --provider s":                              {"PROVIDER s\n", "one    4           State one"},
		"golden-masters --provider s-goservice --state=one":        {"STATE    one (State one)\nPARAMS   {\"p\":1}\n"},
		"golden-masters --provider s --state one --operation get":  {"{\n  \"b\" : 1,\n  \"a\" : 2\n}\n"},
		"golden-masters --provider s --state one -o json":          {"{\n  \"slug\" : \"one\""},
		"golden-masters --provider s -o json":                      {"{\n  \"provider\" : \"s\""},
		"entities --provider s":                                    {"APPLICATION s\n", "E       e      -        2     0"},
		"entities --provider new -o json":                          {`"application" : "new"`},
	} {
		got := run(s, line)
		for _, want := range wants {
			if got.Exit != 0 || !strings.Contains(got.Out, want) {
				t.Errorf("%s: no %q in %+v", line, want, got)
			}
		}
	}
	s.Asked()
	if got := run(s, "freeze --repository repo-b --screenshot d/p.html --html"); got.Out != "<html>\x1b[1m</html>" {
		t.Errorf("the page is not as it was published: %+v", got)
	}
	asked := s.Asked()
	commandtest.Width = 80
	defer func() { commandtest.Width = 0 }()
	if got := run(s, "freeze --repository repo-b --screenshot d/p.html --html"); got.Out != "<html></html>\n" {
		t.Errorf("a terminal obeys the page: %+v", got)
	}
	want := []string{"GET " + docs, "GET " + docs + "/@routes/a", "GET " + docs + "/@routes/b", "GET " + docs + "/@routes/b/-/2/manifest.json", "GET " + docs + "/@routes/b/-/2/d/p.html"}
	if !slices.Equal(asked, want) {
		t.Errorf("%q", asked)
	}
}

func TestWhatIsNotThere(t *testing.T) {
	s := services(t)
	for line, want := range map[string]string{
		"routes --repository nope":                                  "No routes bundle names the repository nope",
		"freeze --repository repo-b --screenshot x":                 "The manifest of @routes/b at 2 has no screenshot x.",
		"freeze --repository repo-b --screenshot ../up.html --html": "names a path outside the bundle",
		"golden-masters --provider nope":                            "No contracts bundle for the provider nope",
		"golden-masters --provider empty":                           "No contracts bundle for the provider empty",
		"golden-masters --provider s --state x":                     "have no state x.",
		"golden-masters --provider s --state one --operation x":     "recorded no operation x.",
		"golden-masters --provider s --state one --operation none":  "recorded no response file for none",
		"golden-masters --provider s --state one --operation bad":   "a path outside its own tree",
		"golden-masters --provider s --state one --operation gone":  "has no recorded response at version 2 (golden-masters/gone.json, HTTP 404).",
		"entities --provider s --bundle-version 9":                  "@contracts/s has no entity map (entities.json) at version 9 (entities.json, HTTP 404).",
	} {
		if got := run(s, line); got.Exit != 1 || !strings.Contains(got.Err, want) || got.Out != "" {
			t.Errorf("%s: %+v", line, got)
		}
	}
	s.Asked()
	for line, want := range map[string]string{"routes --repository a --bundle-version ../1": "--bundle-version is a published version", "golden-masters --provider s --operation x": "--operation needs --state"} {
		if got := run(s, line); got.Exit != 2 || !strings.HasPrefix(got.Err, want) || len(s.Asked()) > 0 {
			t.Errorf("%s: %+v", line, got)
		}
	}
	for _, line := range []string{"routes --repository a", "entities --provider a"} {
		if got := run(testkit.NewServices(t), line); got.Exit != 1 {
			t.Errorf("%+v", got)
		}
	}
}

func manifest(t *testing.T, body string) *testkit.Services {
	return services(t, "GET "+docs+"/@routes/b/-/3/manifest.json", body)
}

// A manifest that stores its lists once prints as one that repeats them.
func TestSharedLists(t *testing.T) {
	const records, marks = `[{"provider":"s","state":"st","operationId":"o"}]`, `[{"source":"s#o","item":null,"field":null,"derived":[]}]`
	repeated := manifest(t, `{"routes":[],"freezes":[`+
		`{"file":"a.html","records":`+records+`,"triggers":[],"dataMarks":`+marks+`,"kind":"k"},`+
		`{"file":"b.html","records":`+records+`,"triggers":["t"]}],"byRoute":{},"outcomes":{}}`)
	shared := manifest(t, `{"routes":[],"shared":{"records":[`+records+`],"triggers":[[],["t"]],"dataMarks":[`+marks+`]},"freezes":[`+
		`{"file":"a.html","records":0,"triggers":0,"dataMarks":0,"kind":"k"},`+
		`{"file":"b.html","records":0,"triggers":1}],"byRoute":{},"outcomes":{}}`)
	for _, line := range []string{"routes", "freeze --screenshot a.html", "freeze --screenshot b.html"} {
		for _, format := range []string{"", " -o json"} {
			line := line + " --repository repo-b --bundle-version 3" + format
			want, got := run(repeated, line), run(shared, line)
			if want.Exit != 0 || got != want {
				t.Errorf("%s: %+v, want %+v", line, got, want)
			}
		}
	}
}

func TestSharedListNotThere(t *testing.T) {
	for body, want := range map[string]string{
		`{"shared":{"records":[[]]},"freezes":[{"file":"a","records":1}]}`:    "records list 1",
		`{"shared":{"records":[[]]},"freezes":[{"file":"a","records":-1}]}`:   "records list -1",
		`{"shared":{"records":[[]]},"freezes":[{"file":"a","records":0.5}]}`:  "records list 0.5",
		`{"shared":{"records":[[]]},"freezes":[{"file":"a","triggers":0}]}`:   "triggers list 0",
		`{"shared":{"dataMarks":[7]},"freezes":[{"file":"a","dataMarks":0}]}`: "dataMarks list 0",
		`{"freezes":[{"file":"a","records":0}]}`:                              "records list 0",
	} {
		s := manifest(t, body)
		for _, line := range []string{"routes -o json", "routes", "freeze --screenshot a"} {
			got := run(s, line+" --repository repo-b --bundle-version 3")
			if got.Exit != 1 || got.Out != "" || !strings.Contains(got.Err, "The manifest of @routes/b at 3 names shared "+want+", which it does not hold.") {
				t.Errorf("%s %s: %+v", body, line, got)
			}
		}
	}
}
