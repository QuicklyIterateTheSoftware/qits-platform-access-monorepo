package operation

import (
	"context"
	"errors"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/commandtest"
)

func TestCommand(t *testing.T) {
	things := Command("dns", index.Command{Command: "things", Method: "GET", Path: "/dns/a/{id}",
		Args: []index.Arg{{Key: "id", In: "path", Name: "id", Position: 1, Type: "string"}}},
		func(_ context.Context, call *handwritten.Call) error {
			switch call.Text("id") {
			case "bad":
				return errors.New("refused")
			case "b":
				At(call, "/dns/b/{id}")
			}
			return nil
		},
		func(call *handwritten.Call, v *answer.Value) {
			Table(call, v.Items("list"), Column{"NAME", "n"}, Column{"ON", "of.on"})
		})
	text := handwritten.Command{Command: index.Command{Command: "text"}, Run: func(ctx context.Context, call *handwritten.Call) error {
		body, header, err := Text(ctx, call, "dns", "/dns/text")
		if err == nil {
			_, err = call.Out.Write([]byte(body + header.Get("Content-Type")))
		}
		return err
	}}
	if !things.Reads {
		t.Error("a GET reads")
	}
	s := testkit.NewServices(t, "GET /dns/a/1", `{"list":[{"n":"x","of":{"on":true}},{}]}`, "GET /dns/b/b", "204 ", "GET /dns/a/null", "null",
		"GET /dns/text", "hello ", "GET /dns/text", "404 {}")
	run := func(line string) commandtest.Outcome {
		return commandtest.Run([]handwritten.Command{things, text}, s.Env(), "", strings.Fields(line)...)
	}
	for line, want := range map[string]string{"things 1": "NAME  ON\nx     yes\n-     -\n", "things b -o json": "", "things null -o json": "",
		"things 1 -o json": "{\n  \"list\" : [ {\n    \"n\" : \"x\",\n    \"of\" : {\n      \"on\" : true\n    }\n  }, { } ]\n}\n"} {
		if got := run(line); got.Out != want || got.Exit != 0 {
			t.Errorf("%s: %+v", line, got)
		}
	}
	if got := run("things bad"); got.Err != "refused" {
		t.Error(got)
	}
	if got := run("things none"); got.Exit != 1 {
		t.Error(got)
	}
	if got := run("text"); !strings.HasPrefix(got.Out, "hello text/plain") {
		t.Error(got)
	}
	if got := run("text"); got.Exit != 1 {
		t.Error(got)
	}
}
