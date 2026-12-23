package maintenance

import (
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
)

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
	clitest.New(t, Commands).Want("", "userflows trace --consumer x", 1, "HTTP 501")
}
