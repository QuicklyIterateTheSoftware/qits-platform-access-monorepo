package cli

import (
	"encoding/json"
	"io"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

// The service can name only one plain field as its text; this is put together
// (qits-5618).
func TestTheNextWorker(t *testing.T) {
	const operation = "getWorkQueue"
	const next = `"next":[{"qualifiedId":"shop-1"}]`
	for name, c := range map[string]struct{ operation, answer, out string }{
		"several in turn, one passed over": {operation,
			`{"mode":"ON","waiting":1,"settings":{"harnesses":["CLAUDE","AGY"]},"nextWorker":{"harness":"AGY","itemsLeft":3,"passedOver":[{"harness":"CLAUDE","reason":"nobody is signed in"}],"reason":null},` + next + `}`,
			"QUALIFIED ID\nshop-1\n\nHarness of new workers, in turn: CLAUDE, AGY\nNext worker: Antigravity, after 3 more items are finished\nPassed over: Claude Code, nobody is signed in\n"},
		"after one": {operation,
			`{"mode":"ON","waiting":1,"nextWorker":{"harness":"CLAUDE","itemsLeft":1,"passedOver":[],"reason":null}}`,
			"Next worker: Claude Code, after 1 more item is finished\n"},
		"nothing waits": {operation,
			`{"mode":"ON","waiting":0,"settings":{"harnesses":["CLAUDE"]},"nextWorker":{"harness":"CLAUDE","itemsLeft":0,"passedOver":[],"reason":null},"next":[]}`,
			"Harness of new workers: CLAUDE\nNext worker: Claude Code, as soon as there is an item\n"},
		"due": {operation,
			`{"mode":"ON","waiting":2,"nextWorker":{"harness":"CLAUDE","itemsLeft":0,"passedOver":[],"reason":null}}`,
			"Next worker: Claude Code, within half a minute\n"},
		"held back": {operation,
			`{"mode":"ON","waiting":2,"nextWorker":{"harness":"CLAUDE","itemsLeft":0,"passedOver":[],"reason":"No node has room.\u001b[2J"}}`,
			"Next worker: Claude Code, but not yet. No node has room.\n"},
		"held back by workspace cap": {operation,
			`{"mode":"ON","waiting":2,"nextWorker":{"harness":"CLAUDE","itemsLeft":0,"passedOver":[],"reason":"2 of 2 worker workspaces are active, so no further worker workspace is created"}}`,
			"Next worker: Claude Code, but not yet. 2 of 2 worker workspaces are active, so no further worker workspace is created\n"},
		"a living worker comes first": {operation,
			`{"mode":"ON","waiting":2,"nextWorker":{"harness":"AGY","itemsLeft":0,"passedOver":[],"reason":"worker-1 has 4 of its 10 items to come, so it takes the next ones first."}}`,
			"Next worker: Antigravity, but not yet. worker-1 has 4 of its 10 items to come, so it takes the next ones first.\n"},
		"none usable": {operation,
			`{"mode":"ON","waiting":2,"nextWorker":{"harness":null,"itemsLeft":0,"passedOver":[],"reason":"No chosen harness is signed in."}}`,
			"Next worker: none. No chosen harness is signed in.\n"},
		"off": {operation,
			`{"mode":"OFF","waiting":0,"nextWorker":{"harness":null,"itemsLeft":0,"passedOver":[],"reason":null}}`,
			"Next worker: none by itself, because the queue is off\n"},
		"before the first pass": {operation,
			`{"mode":"ON","waiting":0,` + next + `,"nextWorker":{"harness":null,"itemsLeft":0,"passedOver":[],"reason":null}}`,
			"QUALIFIED ID\nshop-1\n"},
		"an older service": {operation, `{"mode":"ON",` + next + `}`, "QUALIFIED ID\nshop-1\n"},
		"another command":  {"other", `{"nextWorker":{"harness":"CLAUDE"},` + next + `}`, "QUALIFIED ID\nshop-1\n"},
		"transitioning worker": {operation,
			`{"mode":"ON","waiting":0,"workers":[{"id":"w1","name":"worker-1","harness":"CLAUDE","transitionStatus":"ENDING","transitionTarget":"AGY"},{"id":"w2","name":"worker-2","harness":"AGY","transitionStatus":null,"transitionTarget":null}],` + next + `}`,
			"QUALIFIED ID\nshop-1\n\nTransitioning: worker-1 (CLAUDE -> AGY, ENDING)\n"},
		"transitioning worker with label": {operation,
			`{"mode":"ON","waiting":0,"workers":[{"id":"w1","name":"worker-1","harness":"CLAUDE","transitionStatus":"ENDING","transitionTarget":"AGY","transitionTargetLabel":"Antigravity"}],` + next + `}`,
			"QUALIFIED ID\nshop-1\n\nTransitioning: worker-1 (CLAUDE -> Antigravity, ENDING)\n"},
	} {
		var out strings.Builder
		decoder := json.NewDecoder(strings.NewReader(c.answer))
		decoder.UseNumber()
		var v any
		if err := decoder.Decode(&v); err != nil {
			t.Fatal(err)
		}
		(&App{Out: &out, Err: io.Discard}).show(index.Output{Rows: "next", Columns: []string{"qualifiedId"}}, c.operation, v)
		if out.String() != c.out {
			t.Errorf("%s\n got %q\nwant %q", name, out.String(), c.out)
		}
	}
}
