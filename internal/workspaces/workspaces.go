// Package workspaces is `qits workspaces`, as far as no service generates it.
package workspaces

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"os/signal"
	"strings"
	"syscall"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/attach"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/rest"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

var first = 1.0
var one = &first // the least number of a slot

const app = "workspaces"

// log follows a stream of events until the one that says done. Stopping it
// is no failure.
func log(ctx context.Context, call *handwritten.Call) error {
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	id := call.Text("process")
	response, err := call.Platform.Do(ctx, platform.Request{App: app, Method: http.MethodGet,
		Path: answer.Path("/workspaces/api/technical-processes/{}/events", id), Header: http.Header{"Accept": {"text/event-stream"}}, Stream: true})
	if ctx.Err() != nil {
		return nil
	}
	if err != nil {
		return err
	}
	defer response.Body.Close()
	stream := bufio.NewReader(response.Body)
	var data []string
	for {
		line, err := stream.ReadString('\n')
		line = strings.TrimRight(line, "\r\n")
		if text, ok := strings.CutPrefix(line, "data:"); ok {
			data = append(data, strings.TrimPrefix(text, " "))
		} else if line == "" && err == nil {
			frame, broken := answer.Parse([]byte(strings.Join(data, "\n")))
			data = nil
			if broken == nil && frame.Text("kind") != "ping" {
				if printFrame(call, frame) != nil || frame.Text("kind") == "done" {
					return nil
				}
			}
		}
		switch {
		case ctx.Err() != nil, err == io.EOF:
			return nil
		case err != nil:
			return failure.Failedf("The log stream of %s dropped before the process ended.", safetext.Line(id))
		}
	}
}

// printFrame fails when stdout is closed.
func printFrame(call *handwritten.Call, frame *answer.Value) error {
	if call.Line.JSON {
		raw, err := frame.MarshalJSON()
		if err == nil {
			_, err = fmt.Fprintf(call.Out, "%s\n", raw)
		}
		return err
	}
	segment, status, text := frame.Text("segment"), frame.Text("status"), ""
	switch frame.Text("kind") {
	case "segment-open":
		text = "== " + segment
	case "line":
		if text = frame.Text("line"); segment != "" {
			text = segment + "  " + text
		}
	case "segment-settled":
		if status == "" {
			status = "settled"
		}
		text = "== " + segment + ": " + status
		if hint := frame.Text("hint"); hint != "" {
			text += " (" + hint + ")"
		}
	case "done":
		if text = "== done"; status != "" {
			text += ": " + status
		}
	default: // a kind that a newer service made
		return nil
	}
	_, err := fmt.Fprintln(call.Out, safetext.Line(text))
	return err
}

func attachCommand(ctx context.Context, call *handwritten.Call) error {
	return attachTo(ctx, call, call.Text("command"))
}

func attachTo(ctx context.Context, call *handwritten.Call, command string) error {
	_, err := attach.Run(ctx, call, attach.Target{App: app, Label: "command " + command, Noun: "the command",
		Path: answer.Path("/workspaces/container/{}/terminal/commands/{}", call.Text("workspace"), command)})
	return err
}

func signIn(ctx context.Context, call *handwritten.Call) error {
	if call.On("attach") && call.Platform.Handed != "" {
		return failure.Usagef("Attaching needs a terminal, and the MCP service has none: run `qits agents attach` or `qits workspaces attach` in a terminal.")
	}
	body := map[string]string{}
	if harness := call.Text("harness"); harness != "" {
		body["agentType"] = harness
	}
	slot := call.Text("workspace")
	v, err := rest.Send(ctx, call, http.MethodPost, app, answer.Path("/workspaces/container/{}/agents/sign-in", slot), body)
	if err != nil {
		return err
	}
	command := v.Text("command.id")
	if !call.On("attach") {
		return call.Print(v, func() {
			rest.Say(call, "Opened the sign-in terminal on slot %s: command %s. Attach to it with `qits workspaces attach %s --workspace %s`.",
				slot, command, command, slot)
		})
	}
	_ = call.Print(v, func() {})
	if command == "" {
		return failure.Failedf("The daemon of slot %s opened the sign-in without naming its command, so there is nothing to attach to.", slot)
	}
	// stdout is the terminal's from here on.
	fmt.Fprintf(call.Err, "Opened the sign-in terminal on slot %s: command %s. Attaching.\n", slot, safetext.Line(command))
	return attachTo(ctx, call, command)
}
