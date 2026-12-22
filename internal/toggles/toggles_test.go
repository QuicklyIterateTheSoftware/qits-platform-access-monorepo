package toggles

import (
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/commandtest"
)

func TestToggles(t *testing.T) {
	toggle := `{"slug":"a","declaredDefault":false,"version":3,"rules":[{"kind":"USER","value":true,"userSubjects":["u","v"]},{"kind":"TIME","value":true,"afterInstant":"x"},{"kind":"STATIC","value":false}]}`
	put := "PUT /toggles/api/toggles/a/rules"
	s := testkit.NewServices(t, "GET /toggles/api/toggles", `[`+toggle+`]`, "GET /toggles/api/toggles/a", toggle, put, toggle, put, "409 {}", put, "404 {}", put, `400 {"message":"rule 2"}`)
	run := func(stdin, line string) commandtest.Outcome {
		return commandtest.Run(Commands(), s.Env(), stdin, strings.Fields("toggles "+line)...)
	}
	if got := run("", "list"); got.Out != "SLUG  DEFAULT  VERSION  RULES  LAST USED  REMOVAL TICKET\na     false    3        3      -          -\n" {
		t.Errorf("%+v", got)
	}
	if got := run("", "show a"); !strings.Contains(got.Out, "1  USER    true   u, v\n2  TIME    true   after x\n3  STATIC  false  always\n") {
		t.Errorf("%+v", got)
	}
	s.Asked()
	rules := `{"version":3, "rules":[]}`
	if got := run(rules, "set-rules a"); !strings.HasPrefix(got.Out, "The rules of a are replaced: version 3.\n") || s.Asked()[0] != put+" "+rules {
		t.Errorf("%+v", got)
	}
	for _, want := range []string{"The rules of a changed since", "No toggle is declared as 'a'", "PUT http"} {
		if got := run(rules, "set-rules a"); got.Exit != 1 || !strings.HasPrefix(got.Err, want) {
			t.Errorf("%+v", got)
		}
	}
	s.Asked()
	if got := run("", "set-rules a"); got.Exit != 0 || !strings.HasPrefix(got.Out, "Nothing was sent.") {
		t.Errorf("%+v", got)
	}
	for stdin, line := range map[string]string{"": "set-rules", "[1]": "set-rules a", "x": "set-rules a"} {
		if got := run(stdin, line); got.Exit != 2 {
			t.Errorf("%+v", got)
		}
	}
	if len(s.Asked()) > 0 {
		t.Error("something was sent")
	}
}
