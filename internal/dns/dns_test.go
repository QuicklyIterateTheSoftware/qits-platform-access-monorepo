package dns

import (
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/commandtest"
)

func TestDns(t *testing.T) {
	shadow := "GET /dns/api/shadow"
	s := testkit.NewServices(t, "GET /dns/api/records", `[{"name":"a","application":"x","answers":{"zone":"A 1.1.1.1"}},{"name":"b","application":"y"}]`,
		shadow, `{"zoneMode":"write","zone":{"create":[{"name":"n","type":"A","values":["1","2"]}],"delete":[{"name":"d","expected":"known"}]}}`)
	run := func(line string) commandtest.Outcome {
		return commandtest.Run(Commands(), s.Env(), "", strings.Fields("dns "+line)...)
	}
	if got := run("records --application x"); !strings.Contains(got.Out, "A 1.1.1.1") || strings.Contains(got.Out, "y") {
		t.Errorf("%+v", got)
	}
	want := "zone mode  write\nzone pass  -\n\nZONE    NAME  TYPE  VALUES  EXPOSURE  EXPECTED\ncreate  n     A     1, 2    -         -\ndelete  d     -     -       -         known\n\nChanges of the zone: 2. Not expected: 1.\n"
	if got := run("shadow"); got.Exit != 0 || got.Out != want {
		t.Errorf("%+v", got)
	}
	if got := run("shadow --check"); got.Exit != 3 || got.Out != want || got.Err != "" {
		t.Errorf("%+v", got)
	}
	if got := run("shadow --check -o json"); got.Exit != 3 || !strings.HasPrefix(got.Out, "{\n") {
		t.Errorf("%+v", got)
	}
	s = testkit.NewServices(t, shadow, `{"zone":{"set":[{"expected":"yes"}]}}`)
	if got := run("shadow --check"); got.Exit != 0 {
		t.Errorf("%+v", got)
	}
	s = testkit.NewServices(t)
	if got := run("shadow --check"); got.Exit != 1 {
		t.Errorf("%+v", got)
	}
}
