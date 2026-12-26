package testcount

import (
	"slices"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
)

func read(t *testing.T, raw string) *answer.Value {
	t.Helper()
	v, err := answer.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestText(t *testing.T) {
	for _, c := range []struct{ name, tests, live, ended string }{
		{"null", `null`, "", ""},
		{"no run", `{"expected":5}`, "", ""},
		{"with a total", `{"run":1812,"failed":0,"skipped":3,"expected":4019,"failedTests":[]}`, "1812 / ~4019", "1812 tests"},
		{"with failures", `{"run":1812,"failed":2,"skipped":0,"expected":4019}`, "1812 / ~4019, 2 failed", "1812 tests, 2 failed"},
		{"without a total", `{"run":1812,"failed":0,"expected":null}`, "1812 tests", "1812 tests"},
		{"without a total, failures", `{"run":1812,"failed":1,"expected":null}`, "1812 tests, 1 failed", "1812 tests, 1 failed"},
		{"past the total", `{"run":4021,"failed":2,"expected":4019}`, "4021 tests, 2 failed", "4021 tests, 2 failed"},
		{"at the total", `{"run":4019,"failed":0,"expected":4019}`, "4019 / ~4019", "4019 tests"},
		{"none yet", `{"run":0,"failed":0,"expected":4019}`, "0 / ~4019", "0 tests"},
		{"one", `{"run":1,"failed":0,"expected":null}`, "1 test", "1 test"},
	} {
		v := read(t, c.tests)
		if live, ended := Text(v, true), Text(v, false); live != c.live || ended != c.ended {
			t.Errorf("%s: live %q, ended %q", c.name, live, ended)
		}
	}
	if got := Text(nil, true); got != "" {
		t.Error("an older service has no field:", got)
	}
}

func TestFailed(t *testing.T) {
	names, more := Failed(read(t, `{"failed":5,"failedTests":["a","b"]}`))
	if !slices.Equal(names, []string{"a", "b"}) || more != 3 {
		t.Error(names, more)
	}
	if names, more := Failed(nil); names != nil || more != 0 {
		t.Error(names, more)
	}
}

func TestCell(t *testing.T) {
	const count = `{"run":3,"failed":1,"expected":9}`
	steps, _ := ColumnOf("listProjectReleaseSteps")
	requests, _ := ColumnOf("listProjectReleaseRequests")
	for _, c := range []struct {
		column    Column
		row, want string
	}{
		{steps, `{"tests":` + count + `,"queue":{"group":"RUNNING"}}`, "3 / ~9, 1 failed"},
		{steps, `{"tests":` + count + `,"queue":{"group":"FINISHED"}}`, "3 tests, 1 failed"},
		{steps, `{"tests":` + count + `,"finishedAt":"x"}`, "3 tests, 1 failed"},
		{steps, `{"tests":null}`, ""},
		{requests, `{"placement":{"tests":` + count + `}}`, "3 / ~9, 1 failed"},
		{requests, `{"placement":null}`, ""},
		{requests, `{}`, ""},
	} {
		if got := c.column.Cell(read(t, c.row)); got != c.want {
			t.Errorf("%s: %q", c.row, got)
		}
	}
	if _, ok := ColumnOf(""); ok {
		t.Error("a command without an operation has no such column")
	}
}
