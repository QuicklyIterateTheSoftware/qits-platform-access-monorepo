package maintenance

import (
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
)

func TestTheCommands(t *testing.T) {
	const (
		artifacts = "GET /maintenance/api/artifacts"
		latest    = "GET /maintenance/api/adoption/latest"
		ingest    = "POST /maintenance/api/artifacts/ingest"
	)
	w := clitest.New(t, Commands,
		"GET /projects/api/projects", `{"entries":[{"project":{"id":"p1","slug":"qits"}}]}`,
		artifacts, `[{"name":"a","repository":"r","dependentCount":3},{"name":"b","repository":"s"}]`,
		latest, `{"repositories":[{"repository":"lib","version":"1","adopted":2,"adopters":3}]}`, latest+"?project=p1", `{}`,
		ingest, `202 {"id":"j1"}`, ingest, `404 {"message":"unknown"}`)
	w.Want("", "maintenance artifacts", 0, "a", "b")
	w.Want("", "maintenance artifacts --repository r", 0, "a", "!b     ")
	w.Want("", "maintenance artifacts --repository r -o json", 0, `"name" : "b"`)
	w.Want("", "maintenance artifacts --repository x", 0, "No artifact of x is released.")
	w.Want("", "maintenance artifacts --project x", 2, "leave --project out")
	w.Want("", "maintenance adoption latest", 0, "lib", "2        3")
	w.Want("", "maintenance adoption latest --project qits", 0, "No released library of project qits is consumed")
	w.Want("", "maintenance adoption latest --project no", 2, "No project")
	w.Want("", "maintenance adoption latest --repository x", 2, "leave --repository out")
	const reread = "maintenance sbom reread --ecosystem maven --name a:b --version 1"
	if asked := w.Want("", reread, 0, "Queued an SBOM read of a:b 1 (maven): job j1"); asked[0] != ingest+` {"ecosystem":"maven","name":"a:b","version":"1"}` {
		t.Error(asked)
	}
	w.Want("", reread, 1, "unknown")
	down := clitest.New(t, Commands, artifacts, `[]`)
	down.Want("", "maintenance artifacts", 0, "No artifact is released.")
	down.Want("", "maintenance adoption latest", 1, "HTTP 501")
	down.Want("", "userflows trace --consumer x", 1, "HTTP 501")
	clitest.New(t, Commands).Want("", "maintenance artifacts", 1, "HTTP 501")
}

func TestTrace(t *testing.T) {
	const path = "GET /maintenance/api/userflows/traces"
	w := clitest.New(t, Commands, path+"?consumer=app", `{"unresolved":["no pact"],"traces":[
		{"interaction":"press","routes":["/a","/b"],"calls":[{"method":"POST","provider":"work","operationId":"move","eventsRecorded":true,
			"publishes":[{"event":"Moved","reactions":[{"method":"GET","provider":"x","operationId":"y","consumer":"ci","eventsRecorded":true,"cycle":true}]},{"event":"Loop","cycle":true}],
			"calls":[{"method":"GET","provider":"idp","operationId":"who","via":"lib","unresolved":"no golden master"}]}]},{"interaction":"open"}]}`,
		path+"?consumer=app&interaction=no", `{"traces":[]}`)
	w.Want("", "userflows trace --consumer app", 0, `press  (/a, /b)
  POST work move
    publishes Moved
      -> GET x y  [ci reacts]  (cycle)
    publishes Loop  (cycle)
    calls GET idp who  via lib  events not recorded  unresolved: no golden master

open

unresolved: no pact
`)
	w.Want("", "userflows trace --consumer app --interaction no", 0, "app has no traced UI interaction no.")
}
