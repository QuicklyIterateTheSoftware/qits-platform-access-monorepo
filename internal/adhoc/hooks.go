package adhoc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"regexp"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
)

// socketOf tells the hooks of the harness where this program listens.
const socketOf = "QITS_ADHOC_SOCKET"

// The hooks. await stays until there is a notice: it then ends with exit code
// 2, with which Claude Code wakes the session, an idle one too.
const (
	started = "started"
	used    = "used"
	await   = "await"
)

const awaitSeconds = 30 * 24 * 60 * 60

// settings are the hooks in the form of Claude's settings.json. They add to
// the person's own.
func settings(self string) string {
	hook := func(kind string, more map[string]any) map[string]any {
		out := map[string]any{"type": "command", "command": program.Quoted(self) + " agents claude hook adhoc " + kind, "timeout": 10}
		for name, value := range more {
			out[name] = value
		}
		return out
	}
	waiting := hook(await, map[string]any{"asyncRewake": true, "timeout": awaitSeconds})
	raw, _ := json.Marshal(map[string]any{"hooks": map[string]any{
		"SessionStart": []any{map[string]any{"hooks": []any{hook(started, nil), waiting}}},
		"Stop":         []any{map[string]any{"hooks": []any{waiting}}},
		"PostToolUse": []any{map[string]any{"matcher": "Bash|mcp__.*",
			"hooks": []any{hook(used, map[string]any{"async": true})}}},
	}})
	return string(raw)
}

// runHook is `qits agents claude hook adhoc`. Outside an ad-hoc agent it does
// nothing, and it never disturbs the session.
func runHook(ctx context.Context, call *handwritten.Call) error {
	address := call.Platform.Env[socketOf]
	if address == "" {
		return nil
	}
	said, _ := io.ReadAll(io.LimitReader(call.In, 8<<20))
	socket, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "unix", address)
	if err != nil {
		return nil // the terminal is closed
	}
	defer socket.Close()
	if !json.Valid(said) {
		said = []byte("{}")
	}
	raw, _ := json.Marshal(message{call.Text("kind"), said})
	if _, err := socket.Write(append(raw, '\n')); err != nil {
		return nil
	}
	text, _ := io.ReadAll(socket)
	if len(text) == 0 {
		return nil
	}
	fmt.Fprintln(call.Err, string(text))
	return &failure.Error{Exit: 2}
}

type message struct {
	Kind  string          `json:"kind"`
	Event json.RawMessage `json:"event"`
}

// hooked is what a hook said. A waiting one has the socket for the answer.
type hooked struct {
	message
	socket net.Conn
}

// listen passes on what the hooks say.
func listen(listener net.Listener, out chan<- hooked) {
	for {
		socket, err := listener.Accept()
		if err != nil {
			return
		}
		go func() {
			_ = socket.SetReadDeadline(time.Now().Add(10 * time.Second))
			line, err := bufio.NewReaderSize(socket, 1<<16).ReadBytes('\n')
			var said hooked
			if err != nil || json.Unmarshal(line, &said.message) != nil {
				socket.Close()
				return
			}
			if said.Kind == await {
				said.socket = socket
			} else {
				socket.Close()
			}
			out <- said
		}()
	}
}

// gone says whether the waiting hook has ended.
func gone(socket net.Conn) bool {
	_ = socket.SetReadDeadline(time.Now().Add(time.Millisecond))
	_, err := socket.Read(make([]byte, 1))
	failed, ok := err.(net.Error)
	return !ok || !failed.Timeout()
}

var (
	requestID = regexp.MustCompile(`\b[a-z][a-z0-9]*-rr-[0-9]+\b`)
	itemID    = regexp.MustCompile(`\b[a-z][a-z0-9-]*-[0-9]+\b`)
	joins     = regexp.MustCompile(`release[-_]request[-_\s]+(create|join)\b`)
	writes    = regexp.MustCompile(`\bqits\b.*\b(work|release[-_]request)\b|mcp__.*(work|release[-_]request)`)
)

// did reads a tool call of the harness: the release requests it takes part in
// from now on, and the ids it wrote about itself, of which it needs no notice.
func did(event json.RawMessage) (requests, own []string) {
	var e struct {
		Tool     string          `json:"tool_name"`
		Input    json.RawMessage `json:"tool_input"`
		Response json.RawMessage `json:"tool_response"`
	}
	if json.Unmarshal(event, &e) != nil {
		return nil, nil
	}
	var bash struct{ Command string }
	_ = json.Unmarshal(e.Input, &bash)
	asked := e.Tool + " " + bash.Command
	if e.Tool != "Bash" {
		asked = e.Tool + " " + string(e.Input)
	}
	if !writes.MatchString(strings.ReplaceAll(asked, "\n", " ")) {
		return nil, nil
	}
	own = itemID.FindAllString(asked, -1)
	if joins.MatchString(asked) {
		requests = requestID.FindAllString(string(bytes.ReplaceAll(append([]byte(asked+" "), e.Response...), []byte(`\n`), []byte(" "))), -1)
		own = append(own, requests...)
	}
	return requests, own
}
