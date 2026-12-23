package deployments

import (
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/commandtest"
)

const settings = "/deployments/api/settings"

func run(s *testkit.Services, stdin, line string) commandtest.Outcome {
	return commandtest.Run(Commands(), s.Env(), stdin, strings.Fields(line)...)
}

// The value of a setting reaches the service and nothing else.
func TestASettingIsNeverPrinted(t *testing.T) {
	line := "deployments settings set --application a --environment dev --key K"
	put := "PUT " + settings + "/a/dev/K"
	for _, flag := range []string{"", " --secret"} {
		s := testkit.NewServices(t, put, `{"application":"a","key":"K","value":"HUSH","secret":false}`)
		for _, form := range []string{"", " -o json"} {
			got := run(s, "HUSH\n", line+flag+form)
			if got.Exit != 0 || strings.Contains(got.Out+got.Err, "HUSH") || !strings.Contains(got.Out, map[string]string{"": "********", " -o json": `"value" : null`}[form]) {
				t.Errorf("%+v", got)
			}
		}
		if want := put + ` {"secret":` + map[string]string{"": "false", " --secret": "true"}[flag] + `,"value":"HUSH"}`; s.Asked()[1] != want {
			t.Error("not", want)
		}
	}
	s := testkit.NewServices(t, put, "400 {}")
	if got := run(s, "HUSH", line); got.Exit != 1 || strings.Contains(got.Err, "HUSH") {
		t.Errorf("%+v", got)
	}
	s.Asked()
	if got := run(s, "\n", line); got.Exit != 2 || len(s.Asked()) > 0 || !strings.HasPrefix(got.Err, "Nothing on stdin") {
		t.Errorf("%+v", got)
	}
	// A refused line does not repeat what may be a secret typed at the wrong place.
	for _, c := range Commands() {
		if c.Command.Command == "deployments settings set" && c.Stdin != "body.value" {
			t.Error("the value must come from stdin")
		}
	}
}
