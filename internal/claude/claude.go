// Package claude is what Claude Code runs on a person's machine: a hook that
// shows work ids as links, and a status line. Claude waits for both, so they
// use no network, and an error prints nothing and exits with 0. What needs the
// network runs in the background.
package claude

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
)

// quietly runs what must never fail a session.
func quietly(call *handwritten.Call, what string, show func(event []byte) string) error {
	if call.Terminal {
		fmt.Fprintln(call.Err, "Reads "+what+" on stdin. Claude runs this; see --help.")
		return nil
	}
	defer func() { _ = recover() }()
	var event json.RawMessage
	if json.NewDecoder(call.In).Decode(&event) == nil {
		if text := show(event); text != "" {
			fmt.Fprintln(call.Out, text)
		}
	}
	return nil
}

func landing(call *handwritten.Call) (string, error) {
	if stated := call.Text("landing-url"); stated != "" {
		return strings.TrimRight(stated, "/"), nil
	}
	return call.Platform.Landing()
}

func workLinks(ctx context.Context, call *handwritten.Call) error {
	if call.On("refresh") {
		return refreshSlugs(ctx, call)
	}
	return quietly(call, "one MessageDisplay event", func(stdin []byte) string {
		event, err := answer.Parse(stdin)
		if err != nil {
			return ""
		}
		at, err := landing(call)
		if err != nil || event.Text("delta") == "" {
			return ""
		}
		style := call.Text("style")
		if style == "" {
			style = call.Platform.Env["QITS_LINK_STYLE"]
		}
		return display(newLinks(slugs(call), at, strings.EqualFold(strings.TrimSpace(style), "osc8")), event, fences(call))
	})
}

var strange = regexp.MustCompile(`[^\w-]`)

// display is the hook's answer, or "" to leave the text as it is. A code
// block can go on in the next event of the message, so a file in the folder
// says that one is open. Without a folder ("") nobody knows.
func display(l links, event *answer.Value, folder string) string {
	delta := event.Text("delta")
	name := strange.ReplaceAllString(event.Text("message_id"), "")
	if name == "" {
		name = "x"
	}
	open := filepath.Join(folder, name)
	_, missing := os.Lstat(open)
	was := folder != "" && missing == nil
	text, inFence := l.text(delta, was && event.Int("index") > 0)
	inFence = inFence && event.Text("final") != "true"
	switch {
	case was && !inFence:
		_ = os.Remove(open)
	case !was && inFence && folder != "":
		if file, err := os.OpenFile(open, os.O_CREATE|os.O_EXCL|os.O_WRONLY|syscall.O_NOFOLLOW, 0o600); err == nil {
			_ = file.Close()
		}
	}
	if text == delta {
		return ""
	}
	return `{"hookSpecificOutput":{"hookEventName":"MessageDisplay","displayContent":` + quote(text) + `}}`
}

// fences is the folder for display, "" when it is not ours alone.
func fences(call *handwritten.Call) string {
	env := call.Platform.Env
	parent := env["XDG_RUNTIME_DIR"]
	if !filepath.IsAbs(parent) {
		var err error
		if parent, err = folder(env); err != nil {
			return ""
		}
	}
	dir := filepath.Join(parent, "qits-work-links")
	if private.Mine(dir) != nil {
		return ""
	}
	return dir
}

var short = map[rune]string{'"': `\"`, '\\': `\\`, '\n': `\n`, '\r': `\r`, '\t': `\t`, '\b': `\b`, '\f': `\f`}

// quote is a JSON text, byte for byte as the Java CLI wrote it.
func quote(text string) string {
	var out strings.Builder
	for _, r := range text {
		switch known := short[r]; {
		case known != "":
			out.WriteString(known)
		case r < 0x20:
			fmt.Fprintf(&out, `\u%04X`, r)
		default:
			out.WriteRune(r)
		}
	}
	return `"` + out.String() + `"`
}

func refreshSlugs(ctx context.Context, call *handwritten.Call) error {
	all, err := answer.Get(ctx, call.Platform, "projects", "/projects/api/projects")
	if err != nil {
		return err
	}
	var known slugFile
	for _, entry := range all.Items("entries") {
		if slug := strings.TrimSpace(entry.Text("project.slug")); slug != "" {
			known.Slugs = append(known.Slugs, slug)
		}
	}
	if len(known.Slugs) == 0 {
		return nil
	}
	raw, err := json.Marshal(known)
	if err == nil {
		err = replace(call.Platform.Env, slugsFile, raw)
	}
	if err != nil {
		return failure.Failedf("Cannot write the work-links cache: %v", err)
	}
	return nil
}

func workItems(ctx context.Context, call *handwritten.Call) error {
	if ids, ok := call.Line.Values["refresh"].([]any); ok {
		return refreshStates(ctx, call, ids)
	}
	if session := call.Text("report-quota"); session != "" {
		return reportQuota(ctx, call, session)
	}
	return quietly(call, "Claude's status line JSON", func(stdin []byte) string {
		noteQuota(call, stdin) // also before the first id
		var event struct {
			Transcript string `json:"transcript_path"`
		}
		_ = json.Unmarshal(stdin, &event)
		if strings.TrimSpace(event.Transcript) == "" {
			return ""
		}
		limit, _ := call.Line.Values["limit"].(json.Number).Int64()
		at, noAddress := landing(call)
		l := newLinks(slugs(call), at, true)
		ids := newest(event.Transcript, l, max(1, int(limit)))
		if len(ids) == 0 {
			return ""
		}
		names := make([]string, len(ids))
		for i, id := range ids {
			names[i] = id.id
		}
		known := readStates(call.Platform.Env)
		if old := known.claim(names); len(old) > 0 {
			spawn(call, "agents", "claude", "statusline", "work-items", "--refresh="+strings.Join(old, ","))
		}
		var shown []string
		for _, id := range ids {
			text := id.id
			if noAddress == nil {
				text = l.link(id)
			}
			if mark := marker(known.all[id.id]); mark != "" {
				text = mark + " " + text
			}
			shown = append(shown, text)
		}
		return strings.Join(shown, "  ")
	})
}

// squares are the palette of Claude's session names in qits-coding-agents and
// of the landing app's STATUS_TONES. A change to one is a change to all.
var squares = map[string]string{"REPORTED": "⬜", "REFINED": "🟪", "READY_FOR_DEV": "🟪", "IMPLEMENTING": "🟦",
	"IMPLEMENTED": "🟦", "VERIFYING": "🟦", "VERIFIED": "✅", "DONE": "🟩", "DROPPED": "⬜"}

func marker(s state) string {
	if s.Status == nil {
		return ""
	}
	square := squares[strings.ToUpper(strings.TrimSpace(*s.Status))]
	switch {
	case !s.Blocked:
		return square
	case s.BlockSource != nil && *s.BlockSource == "AGENT_WAITING":
		return "⁉️" + square
	}
	return "❗" + square
}

func refreshStates(ctx context.Context, call *handwritten.Call, ids []any) error {
	fresh := map[string]state{}
	for _, id := range ids {
		name := fmt.Sprint(id)
		item, err := answer.Get(ctx, call.Platform, "projects", answer.Path("/projects/api/work/{}", name))
		if err != nil {
			continue // it is asked again when its mark is old
		}
		status := item.Text("status")
		next := state{Status: &status, Blocked: item.True("blocked"), Checked: time.Now().UnixMilli()}
		if source := item.Text("blockSource"); source != "" {
			next.BlockSource = &source
		}
		fresh[name] = next
	}
	known := readStates(call.Platform.Env) // now: another may have written meanwhile
	for name, next := range fresh {
		known.all[name] = next
	}
	if err := known.write(); err != nil {
		return failure.Failedf("Cannot write the work-states cache: %v", err)
	}
	return nil
}

// tail is how much of a transcript's end is read: it grows without end.
const tail = 200 << 10

// newest are the ids the session spoke of last, each once.
func newest(transcript string, l links, limit int) (out []workID) {
	file, err := os.Open(transcript)
	if err != nil {
		return nil
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil
	}
	from := max(0, info.Size()-tail)
	raw := make([]byte, info.Size()-from)
	if _, err := file.ReadAt(raw, from); err != nil && err != io.EOF {
		return nil
	}
	lines := strings.Split(string(raw), "\n")
	if from > 0 {
		lines = lines[1:] // it begins in the middle
	}
	for _, line := range slices.Backward(lines) {
		for _, text := range slices.Backward(texts(line)) {
			for _, id := range slices.Backward(l.ids(text)) {
				if !slices.Contains(out, id) {
					out = append(out, id)
				}
				if len(out) == limit {
					return out
				}
			}
		}
	}
	return out
}

// texts are what the agent wrote and what its tools answered in a line of the
// transcript: Claude Code's, or a step of Antigravity's (qits-5310).
func texts(line string) (out []string) {
	type block struct {
		Type, Text string
		Content    json.RawMessage
	}
	var entry struct {
		Type    string
		Message struct{ Content json.RawMessage }
		Content json.RawMessage // of a step
	}
	if json.Unmarshal([]byte(line), &entry) != nil {
		return nil
	}
	if entry.Type == "PLANNER_RESPONSE" || entry.Type == "GENERIC" {
		var text string
		_ = json.Unmarshal(entry.Content, &text)
		return []string{text}
	}
	var blocks []block
	if json.Unmarshal(entry.Message.Content, &blocks) != nil {
		return nil
	}
	for _, b := range blocks {
		switch {
		case entry.Type == "assistant" && b.Type == "text":
			out = append(out, b.Text)
		case entry.Type == "user" && b.Type == "tool_result":
			var text string
			var parts []block
			if json.Unmarshal(b.Content, &text) == nil {
				out = append(out, text)
			} else if json.Unmarshal(b.Content, &parts) == nil {
				for _, part := range parts {
					if part.Type == "text" {
						out = append(out, part.Text)
					}
				}
			}
		}
	}
	return out
}
