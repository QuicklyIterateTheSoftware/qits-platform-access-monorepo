package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

// shown is what a person sees of the answer.
func shown(t *testing.T, width int, o index.Output, answer string) (string, string) {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(answer))
	decoder.UseNumber()
	var v any
	if err := decoder.Decode(&v); err != nil {
		t.Fatal(err)
	}
	var out, errs strings.Builder
	(&App{Out: &out, Err: &errs, Width: width}).show(o, "", v)
	return out.String(), errs.String()
}

func inBerlin(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	local := time.Local
	time.Local = berlin
	t.Cleanup(func() { time.Local = local })
}

func TestShow(t *testing.T) {
	inBerlin(t)
	for name, c := range map[string]struct {
		width            int
		output           index.Output
		answer, out, err string
	}{
		"a table": {0, index.Output{Rows: "page.items", Columns: []string{"id", "owner.startedAt", "dryRun", "steps", "tags"}},
			`{"page":{"items":[
				{"id":"a","owner":{"startedAt":"2026-12-22T10:47:52.113918Z"},"dryRun":true,"steps":[{},{}],"tags":["x","y"]},
				{"id":12345678901234567890,"owner":null,"dryRun":false,"steps":[],"tags":[1.50,null]}]}}`,
			"ID                    OWNER STARTED AT         DRY RUN  STEPS  TAGS\n" +
				"a                     2026-12-22 11:47:52 CET  yes      2      x, y\n" +
				"12345678901234567890  -                        no       -      1.50, -\n", ""},
		"wide and combining characters": {0, index.Output{Columns: []string{"name", "n"}},
			`[{"name":"日本","n":1},{"name":"e\u0301","n":2},{"name":"✅ok","n":3}]`,
			"NAME  N\n日本  1\ne\u0301     2\n✅ok  3\n", ""},
		"text somebody else wrote": {0, index.Output{Columns: []string{"a"}},
			`[{"a":"x\u001b[2J\u009b\u202ey\tz"},{"a":"\n one \r\ntwo"},{"a":" "}]`,
			"A\nx\\u001B[2J\\u009B\\u202Ey z\none …\n-\n", ""},
		"an object": {0, index.Output{Columns: []string{"id", "startedAt", "owner", "gone"}},
			`{"id":"a","startedAt":"2026-07-01T00:00:00+00:00","owner":{"n":1}}`,
			"id         a\nstartedAt  2026-07-01 02:00:00 CEST\nowner      {\"n\":1}\ngone       -\n", ""},
		"an empty list":     {0, index.Output{Columns: []string{"id"}}, `[]`, "", "Nothing to show.\n"},
		"no list":           {0, index.Output{Rows: "items", Columns: []string{"id"}}, `{"items":null}`, "", "Nothing to show.\n"},
		"no text":           {0, index.Output{Text: "log"}, `{"log":null}`, "", "Nothing to show.\n"},
		"a text as it is":   {0, index.Output{Text: "log"}, `{"log":"a\u001b[1m\r\nb"}`, "a\x1b[1m\r\nb", ""},
		"text for a person": {80, index.Output{Text: "log"}, `{"log":"a\u001b[1m\r\n\tb\rc"}`, "a\\u001B[1m\n\tb\\u000Dc\n", ""},
		"fields, then text": {80, index.Output{Columns: []string{"id"}, Text: "log"}, `{"id":1,"log":"a\n"}`, "id  1\n\na\n", ""},
		"cut to a terminal": {40, index.Output{Columns: []string{"id", "status", "summary"}},
			`[{"id":"0123456789012345","status":"SUCCEEDED","summary":"日本日本日本日本"},{"id":"1","status":"NO","summary":"short"}]`,
			"ID                STATUS     SUMMARY\n0123456789012345  SUCCEEDED  日本日本日…\n1                 NO         short\n", ""},
	} {
		out, err := shown(t, c.width, c.output, c.answer)
		if out != c.out || err != c.err {
			t.Errorf("%s\n got %q %q\nwant %q %q", name, out, err, c.out, c.err)
		}
	}
}

// The service cannot name the test counts of release steps as a column.
func TestTheTestCountsOfSteps(t *testing.T) {
	const operation = "listProjectReleaseSteps"
	for name, c := range map[string]struct {
		width             int
		columns           []string
		operation, answer string
		out               string
	}{
		"counted": {0, []string{"id", "state", "detail"}, operation,
			`[{"id":1,"state":"RUNNING","tests":{"run":1812,"failed":2,"expected":4019}},{"id":2,"state":"FAILED","finishedAt":"x","tests":{"run":7,"failed":1,"expected":9}},{"id":3,"state":"QUEUED","tests":null}]`,
			"ID  STATE    TESTS                   DETAIL\n1   RUNNING  1812 / ~4019, 2 failed  -\n2   FAILED   7 tests, 1 failed       -\n3   QUEUED   -                       -\n"},
		"never cut": {52, []string{"id", "state", "detail"}, operation,
			`[{"id":1,"state":"RUNNING","detail":"a long text that says why","tests":{"run":1812,"failed":2,"expected":4019}}]`,
			"ID  STATE    TESTS                   DETAIL\n1   RUNNING  1812 / ~4019, 2 failed  a long text th…\n"},
		"none counted":     {0, []string{"id", "state"}, operation, `[{"id":1,"state":"RUNNING","tests":null}]`, "ID  STATE\n1   RUNNING\n"},
		"an older service": {0, []string{"id", "state"}, operation, `[{"id":1,"state":"RUNNING"}]`, "ID  STATE\n1   RUNNING\n"},
		"another command":  {0, []string{"id"}, "other", `[{"id":1,"tests":{"run":1}}]`, "ID\n1\n"},
		"named by the service": {0, []string{"id", "tests", "state"}, operation, `[{"id":1,"state":"RUNNING","tests":{"run":1}},{"id":2}]`,
			"ID  TESTS   STATE\n1   1 test  RUNNING\n2   -       -\n"},
		"without its neighbour": {0, []string{"id"}, operation, `[{"id":1,"tests":{"run":2}}]`, "ID  TESTS\n1   2 tests\n"},
	} {
		var out strings.Builder
		var v any
		if err := json.Unmarshal([]byte(c.answer), &v); err != nil {
			t.Fatal(err)
		}
		(&App{Out: &out, Err: io.Discard, Width: c.width}).show(index.Output{Columns: c.columns}, c.operation, v)
		if out.String() != c.out {
			t.Errorf("%s\n got %q\nwant %q", name, out.String(), c.out)
		}
	}
}

func TestWorkerTransitionsColumn(t *testing.T) {
	columns := []string{"id", "name", "harness", "state"}
	for name, c := range map[string]struct {
		answer string
		out    string
	}{
		"with active transition label": {
			`{"workers":[{"id":"w1","name":"worker-1","harness":"CLAUDE","state":"ENDING","transitionStatus":"ENDING","transitionTarget":"AGY","transitionTargetLabel":"Antigravity"},{"id":"w2","name":"worker-2","harness":"AGY","state":"WORKING","transitionStatus":null,"transitionTarget":null}]}`,
			"ID  NAME      HARNESS  STATE    TRANSITION\nw1  worker-1  CLAUDE   ENDING   ENDING -> Antigravity\nw2  worker-2  AGY      WORKING  -\n",
		},
		"with legacy transitionTarget fallback": {
			`{"workers":[{"id":"w1","name":"worker-1","harness":"CLAUDE","state":"ENDING","transitionStatus":"ENDING","transitionTarget":"AGY"}]}`,
			"ID  NAME      HARNESS  STATE   TRANSITION\nw1  worker-1  CLAUDE   ENDING  ENDING -> AGY\n",
		},
		"none transitioning": {
			`{"workers":[{"id":"w1","name":"worker-1","harness":"CLAUDE","state":"WORKING","transitionStatus":null,"transitionTarget":null}]}`,
			"ID  NAME      HARNESS  STATE\nw1  worker-1  CLAUDE   WORKING\n",
		},
	} {
		var out strings.Builder
		var v any
		if err := json.Unmarshal([]byte(c.answer), &v); err != nil {
			t.Fatal(err)
		}
		(&App{Out: &out, Err: io.Discard}).show(index.Output{Rows: "workers", Columns: columns}, "listWorkers", v)
		if out.String() != c.out {
			t.Errorf("%s\n got %q\nwant %q", name, out.String(), c.out)
		}
	}
}

func TestAgentShowTransition(t *testing.T) {
	columns := []string{"agentId", "name", "harness"}
	for name, tc := range map[string]struct {
		answer string
		wants  []string
	}{
		"harness targetLabel": {
			`{"agentId":"a1","name":"adhoc-fox","harness":"CLAUDE","transition":{"status":"COMPLETED","targetHarness":"AGY","targetId":"harness:AGY","targetLabel":"Antigravity","targetKind":"HARNESS","reason":"quota","automatic":true,"replacementAgentId":"a2","handover":"Done pushing branch."}}`,
			[]string{
				"Transition: COMPLETED -> Antigravity [automatic]",
				"Reason: quota",
				"Replacement agent: a2",
				"Handover:\nDone pushing branch.",
			},
		},
		"bearer targetLabel": {
			`{"agentId":"a1","name":"adhoc-fox","harness":"CLAUDE","transition":{"status":"HANDOVER","targetHarness":"CLAUDE","targetId":"bearer:ADMIN","targetLabel":"Admin","targetKind":"BEARER","targetAdmin":true,"automatic":false}}`,
			[]string{"Transition: HANDOVER -> Admin"},
		},
		"legacy targetHarness fallback": {
			`{"agentId":"a1","name":"adhoc-fox","harness":"CLAUDE","transition":{"status":"HANDOVER","targetHarness":"AGY","automatic":false}}`,
			[]string{"Transition: HANDOVER -> AGY"},
		},
		"handover-only": {
			`{"agentId":"a1","name":"adhoc-fox","harness":"CLAUDE","transition":{"status":"HANDOVER","automatic":false}}`,
			[]string{"Transition: HANDOVER (handover-only)"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			var out strings.Builder
			var v any
			if err := json.Unmarshal([]byte(tc.answer), &v); err != nil {
				t.Fatal(err)
			}
			(&App{Out: &out, Err: io.Discard}).show(index.Output{Columns: columns}, "getAgent", v)
			got := out.String()
			for _, want := range tc.wants {
				if !strings.Contains(got, want) {
					t.Errorf("missing %q in:\n%s", want, got)
				}
			}
		})
	}
}

func TestWarnings(t *testing.T) {
	w := newWorld(t)
	for i := range w.shipped.Services[0].Commands {
		if c := &w.shipped.Services[0].Commands[i]; c.Command == "shelves list" {
			c.Output = index.Output{Rows: "items", Columns: []string{"id"}, Warn: map[string]string{"cut": "There are more.", "b": "No b."}}
		}
	}
	w.answer = func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"items":[{"id":1}],"cut":true,"b":"true"}`)
	}
	w.want("table", w.run("", "shelves", "list"), 0, "ID\n1\n", "There are more.\n")
	w.want("json", w.run("", "shelves", "list", "-o", "json"), 0,
		"{\n  \"items\" : [ {\n    \"id\" : 1\n  } ],\n  \"cut\" : true,\n  \"b\" : \"true\"\n}\n", "There are more.\n")
}

func TestNoAnswer(t *testing.T) {
	w := newWorld(t)
	status := 204
	w.answer = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }
	w.width = 80
	w.want("204", w.run("", "parts", "delete", "7", "--yes"), 0, "", "Done.\n")
	w.want("json", w.run("", "parts", "delete", "7", "--yes", "-o", "json"), 0, "", "")
	status = 202
	w.want("202", w.run("", "parts", "delete", "7", "--yes"), 0, "", "Accepted.\n")
}

// What has arrived is shown before more comes.
func TestAStreamIsNotHeldBack(t *testing.T) {
	from, to := io.Pipe()
	out := make(chan string)
	app := &App{Out: writer(out), Width: 80}
	ended := make(chan error)
	go func() { ended <- app.copyText(from) }()
	to.Write([]byte("one\n"))
	if got := <-out; got != "one\n" {
		t.Error(got)
	}
	go to.CloseWithError(errors.New("broken"))
	if err := <-ended; err == nil {
		t.Error("the error is lost")
	}
}

type writer chan string

func (w writer) Write(p []byte) (int, error) { w <- string(p); return len(p), nil }
