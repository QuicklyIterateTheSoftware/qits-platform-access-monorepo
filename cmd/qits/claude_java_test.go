//go:build javacli

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

// ownHome is a home of its own for one program, with both caches fresh, so
// that neither starts a refresh.
func ownHome(t *testing.T, binary string, env ...string) (run func(stdin string, args ...string) outcome, home string) {
	home = testkit.SignIn(t, "https://idp.qits.example.org/idp", -time.Hour, time.Hour) // expired: nobody refreshes it
	cache := filepath.Join(home, "cache", "qits")
	if err := os.MkdirAll(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UnixMilli()
	states := map[string]any{"qits-4": map[string]any{"status": nil, "checked": now}, "qits-ci-5": map[string]any{"checked": now}}
	for id, state := range map[string][3]any{"qits-1": {"IMPLEMENTING", true, "EXPLICIT"}, "qits-2": {"done", false, nil},
		"qits-3": {"REFINED", true, "AGENT_WAITING"}, "qits-6": {"NEW_WORD", true, nil}} {
		states[id] = map[string]any{"status": state[0], "blocked": state[1], "blockSource": state[2], "checked": now}
	}
	for name, content := range map[string]any{"work-links.json": map[string]any{"slugs": []string{"qits", "qits-ci", "höhe"}}, "work-states.json": states} {
		raw, _ := json.Marshal(content)
		if err := os.WriteFile(filepath.Join(cache, name), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return program(binary, home, "http://127.0.0.1:1", append([]string{"XDG_CACHE_HOME=" + filepath.Join(home, "cache"),
		"XDG_RUNTIME_DIR=" + filepath.Join(home, "run")}, env...)...), home
}

// What Claude Code's commands print is the same, byte for byte, and so are
// the files they leave.
func TestClaudeCommandsAreTheSame(t *testing.T) {
	javaCLI, goCLI := binaries(t)
	event := func(delta string, more ...any) string {
		of := map[string]any{"message_id": "msg/1 x", "index": 0, "delta": delta}
		for i := 0; i+1 < len(more); i += 2 {
			of[more[i].(string)] = more[i+1]
		}
		raw, _ := json.Marshal(of)
		return string(raw)
	}
	hook := []string{"agents", "claude", "hook", "work-links"}
	events := []string{
		event("see qits-1, qits-22."), event("nothing here"), event(""), "", "nonsense", "null", "[1]", "{}", `{"delta":5}`, `{"delta":null}`, event("a qits-1") + " x",
		event("ticket/qits-1 qits-1-x qits-1x xqits-1 .qits-1 -qits-1 [qits-1](u) [qits-1] (qits-1) qits-1](x qits-1/ qits- qits-1a qits-01"),
		event("qits-ci-5 qits-ci-x qits-ci höhe-7 üqits-1 qits-1ü qits-1\u0301 qits-\u0663 qits-1_ _qits-1 qits-1\u200dx €qits-1€"),
		event("`qits-1` qits-2 `a` qits-3 ` qits-1"), event("```\nqits-1\n```\nqits-2\n"), event("  ~~~x\nqits-1\n~~~ qits-9\nqits-2"),
		event("\"q\" \\ \t \u0001 \u001b[1m \u007f \u0085 \u2028 \u202e <b>&'/ 🟦 qits-1\r\n"), event("\n\nqits-1\n\n"),
		event("open\n```\nqits-1\n"), event("qits-1 still open\n", "index", 1), event("qits-1\n```\nqits-2", "index", 2), event("qits-1", "index", 3),
		event("```\n"), event("qits-1", "index", 1, "final", true), event("qits-1", "index", 2),
		event("```\n", "message_id", ""), event("qits-1", "message_id", "", "index", "1"), event("~~~", "message_id", "other", "final", "true"),
	}
	for name, setting := range map[string]struct {
		env, args []string
	}{
		"by itself": {}, "osc8": {args: []string{"--style", "osc8"}}, "a strange style": {args: []string{"--style=x"}},
		"style from the environment": {env: []string{"QITS_LINK_STYLE= OSC8 "}}, "both": {env: []string{"QITS_LINK_STYLE=osc8"}, args: []string{"--style", "markdown"}},
		"landing": {env: []string{"QITS_LANDING_URL=https://l.example//"}}, "landing option": {args: []string{"--landing-url", "https://m.example/"}},
		"old landing": {env: []string{"QITS_URL_LANDING=https://landing.example/"}},
		"projects":    {env: []string{"QITS_LINK_PROJECTS= qits , ,x.y"}}, "in the platform": {env: []string{"QITS_PLATFORM=true"}},
		"workspace": {env: []string{"QITS_TOKEN=x", "QITS_DOMAIN=example.com"}}, "workspace without a domain": {env: []string{"QITS_TOKEN=x"}},
	} {
		t.Run(name, func(t *testing.T) {
			java, javaHome := ownHome(t, javaCLI, setting.env...)
			ours, goHome := ownHome(t, goCLI, setting.env...)
			for _, stdin := range events {
				args := append(append([]string{}, hook...), setting.args...)
				want, got := java(stdin, args...), ours(stdin, args...)
				if got != want || got.exit != 0 || got.err != "" {
					t.Errorf("%s\n Go  %+q %d\nJava %+q %d", stdin, got.out+got.err, got.exit, want.out+want.err, want.exit)
				}
				if a, b := files(t, goHome), files(t, javaHome); a != b {
					t.Errorf("%s: Go leaves %s, Java %s", stdin, a, b)
				}
			}
		})
	}
	t.Run("status line", func(t *testing.T) {
		java, _ := ownHome(t, javaCLI)
		ours, _ := ownHome(t, goCLI)
		none, _ := ownHome(t, goCLI, "QITS_TOKEN=x")
		noneJava, _ := ownHome(t, javaCLI, "QITS_TOKEN=x")
		transcript := filepath.Join(t.TempDir(), "t.jsonl")
		lines := []string{
			`{"type":"assistant","message":{"content":[{"type":"text","text":"qits-9 is too old"}]}}`,
			`{"type":"user","message":{"content":[{"type":"tool_result","content":"ticket/qits-7 ` + "`qits-6`" + ` qits-4"}]}}`,
			`{"type":"user","message":{"content":[{"type":"tool_result","content":[{"type":"text","text":"qits-3"},{"type":"image"}]}]}}`,
			`{"type":"user","message":{"content":"qits-8 typed by a person"}}`, `{"type":"assistant","message":{"content":[{"type":"tool_use","text":"qits-8"}]}}`,
			`{"type":"assistant","message":{"content":[{"type":"text","text":"qits-1 and qits-2, then qits-1 and qits-ci-5"}]}}`, `{"type":"summary"}`, `nonsense`, `[]`, `{"type":"assistant","mess`,
		}
		write := func(text string) {
			if err := os.WriteFile(transcript, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		stdin := `{"transcript_path":"` + transcript + `"}`
		command := []string{"agents", "claude", "statusline", "work-items"}
		check := func(stdin string, args ...string) {
			t.Helper()
			for _, pair := range [][2]func(string, ...string) outcome{{java, ours}, {noneJava, none}} {
				want, got := pair[0](stdin, append(command, args...)...), pair[1](stdin, append(command, args...)...)
				if got != want || got.exit != 0 || got.err != "" {
					t.Errorf("%s %s\n Go  %+q %d\nJava %+q %d", stdin, args, got.out+got.err, got.exit, want.out+want.err, want.exit)
				}
			}
		}
		write(strings.Join(lines, "\n"))
		check(stdin)
		check(stdin, "--limit", "2")
		check(stdin, "--limit", "0")
		check(stdin, "--limit", "50")
		// Java ignores the option when it has a token and no domain.
		args := append(command, "--landing-url", "https://x.example")
		if got, want := ours(stdin, args...), java(stdin, args...); got != want {
			t.Errorf("%+q, Java %+q", got.out, want.out)
		}
		for _, odd := range []string{"", "x", "null", "{}", `{"transcript_path":""}`, `{"transcript_path":"/no/such/file"}`, `{"transcript_path":"/"}`} {
			check(odd)
		}
		write(lines[0] + "\n" + strings.Repeat(`{"type":"x","y":"`+strings.Repeat("ü", 1000)+`"}`+"\n", 110) + strings.Join(lines[1:], "\n") + "\n")
		check(stdin, "--limit", "50")
		write("")
		check(stdin)
	})
}

// files are those the hook keeps for open code blocks.
func files(t *testing.T, home string) string {
	found, err := filepath.Glob(filepath.Join(home, "run/qits-work-links/*"))
	if err != nil {
		t.Fatal(err)
	}
	for i := range found {
		found[i] = filepath.Base(found[i])
	}
	return strings.Join(found, " ")
}
