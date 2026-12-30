package cli

import (
	"encoding/json"
	"io"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

func TestServiceMoves(t *testing.T) {
	inBerlin(t)
	move := index.Output{Columns: []string{"to"}, Text: "reason"}
	moves := index.Output{Rows: "moves", Columns: []string{"to", "reason"}}
	const listed = `{"moves":[{"applicationName":"a","to":"n2","since":"2026-01-01T00:00:00Z","reason":"it did not answer on n2: it answered 502"},{"applicationName":"b","to":"n2","reason":null}]}`
	for name, c := range map[string]struct {
		width                  int
		output                 index.Output
		operation, answer, out string
	}{
		"begun": {0, move, "moveApplication", `{"id":"1","to":"n2","reason":null}`,
			"to  n2\n\nThe move began. `qits deployments moves` shows its step, its result, and the reason when it goes back.\n"},
		"only asked": {0, move, "moveApplication", `{"id":null,"to":"n2","reason":null}`,
			"to  n2\n\nThe service can move there. Nothing was changed: without --check the move begins.\n"},
		"there already": {0, move, "moveApplication", `{"id":null,"to":"n2","reason":"a is on n2 already."}`, "to  n2\n\na is on n2 already."},
		"a narrow terminal": {24, moves, "listMoves", listed,
			"TO  REASON\nn2  it did not answer o…\nn2  -\n\na to n2, 2026-01-01 01:00:00 CET: it did not answer on n2: it answered 502\n"},
		"a pipe": {0, moves, "listMoves", listed, "TO  REASON\nn2  it did not answer on n2: it answered 502\nn2  -\n"},
		"none":   {80, moves, "listMoves", `{"moves":[]}`, ""},
	} {
		var out strings.Builder
		var v any
		if err := json.Unmarshal([]byte(c.answer), &v); err != nil {
			t.Fatal(err)
		}
		(&App{Out: &out, Err: io.Discard, Width: c.width}).show(c.output, c.operation, v)
		if out.String() != c.out {
			t.Errorf("%s\n got %q\nwant %q", name, out.String(), c.out)
		}
	}
}
