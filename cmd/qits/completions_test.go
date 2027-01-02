package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

// completing builds qits once for the tests of TAB. scripts/test-completions.sh
// brings its own into a container without Go.
func completing(t *testing.T) string {
	t.Helper()
	if made := os.Getenv("QITS_TEST_PROGRAM"); made != "" {
		return made
	}
	binary := filepath.Join(t.TempDir(), "qits")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("%s %v", out, err)
	}
	return binary
}

// evil are names a service may send. Whoever runs one makes the file "ran".
var evil = []string{
	"v-$(touch ran)", "w-`touch ran`", "x-;touch ran", "a b", `it's "q" \ $HOME`, "c:d:e", "t-* ? [a] {b,c}", "!!", "h-!x", "~", "=ls", "k=v&", "ü #é",
}

// person sits at a shell whose qits asks a fake platform. Its qits writes down
// each command line, instead of running it.
type person struct {
	*testkit.Terminal
	t     *testing.T
	home  string
	fake  *testkit.Services
	shell string
}

func quoteJSON(text string) string {
	raw, _ := json.Marshal(text)
	return string(raw)
}

func sitDown(t *testing.T, binary, shell, start string, env ...string) *person {
	t.Helper()
	path, err := exec.LookPath(shell)
	if err != nil {
		if os.Getenv("QITS_TEST_SHELLS") != "" {
			t.Fatal("no " + shell)
		}
		t.Skipf("NOT TESTED: there is no %s here. scripts/test-completions.sh runs this in a container.", shell)
	}
	projects := `{"entries":[{"project":{"id":"p1","slug":"acme","name":"Acme"}},{"project":{"id":"p2","slug":"beta","name":"Beta"}}`
	for i, name := range append(evil, "n-\nl", "e-\x1b[31m", "-rf") {
		projects += fmt.Sprintf(`,{"project":{"id":"e%d","slug":%s,"name":"Evil"}}`, i, quoteJSON(name))
	}
	activeAgents := `{"agents":[` +
		`{"agentId":"run-1111","workspaceRowId":1,"entityId":"acme-10","name":"worker-run-1","sessionName":"claude","runState":"RUNNING","phase":"IMPLEMENTING","entityTitle":"Active running one"},` +
		`{"agentId":"run-2222","workspaceRowId":2,"entityId":"zeta-11","name":"worker-run-2","sessionName":"claude","runState":"RUNNING","phase":"VERIFYING","entityTitle":"Active running two"},` +
		`{"agentId":"stp-3333","workspaceRowId":3,"entityId":"beta-20","name":"worker-stop","sessionName":"claude","runState":"STOPPED","phase":"IMPLEMENTING","entityTitle":"Active stopped task"}` +
		`]}`
	allAgents := `{"agents":[` +
		`{"agentId":"run-1111","workspaceRowId":1,"entityId":"acme-10","name":"worker-run-1","sessionName":"claude","runState":"RUNNING","phase":"IMPLEMENTING","entityTitle":"Active running one"},` +
		`{"agentId":"run-2222","workspaceRowId":2,"entityId":"zeta-11","name":"worker-run-2","sessionName":"claude","runState":"RUNNING","phase":"VERIFYING","entityTitle":"Active running two"},` +
		`{"agentId":"stp-3333","workspaceRowId":3,"entityId":"beta-20","name":"worker-stop","sessionName":"claude","runState":"STOPPED","phase":"IMPLEMENTING","entityTitle":"Active stopped task"},` +
		`{"agentId":"rem-4444","workspaceRowId":4,"entityId":"gamma-30","name":"worker-gone","sessionName":"claude","runState":"STOPPED","phase":"REMOVED","entityTitle":"Old removed task"},` +
		`{"agentId":"obs-5555","workspaceRowId":5,"entityId":"delta-40","name":"worker-old","sessionName":"claude","runState":"STOPPED","phase":"OBSOLETE","entityTitle":"Old obsolete task"}` +
		`]}`
	fake := testkit.NewServices(t,
		"GET /projects/api/projects", projects+`]}`,
		"GET /githost/api/projects/acme/repositories", `{"entries":[{"repository":{"id":"r1","name":"acme-shop"}},{"repository":{"id":"r2","name":"acme-shed"}}]}`,
		"GET /githost/api/projects/beta/repositories", `{"entries":[{"repository":{"id":"r3","name":"beta-only"}}]}`,
		"GET /workspaces/api/adhoc/agents", `{"agents":[{"agentId":"a1","name":"adhoc-amber-fox","runState":"STOPPED","workspace":{"workspaceId":"ws-7"}},{"agentId":"a2","name":"adhoc-teal-owl","runState":"RUNNING","workspace":{"workspaceId":"ws-7"}}]}`,
		"GET /workspaces/api/agents?state=ACTIVE", activeAgents,
		"GET /workspaces/api/agents", allAgents,
		"GET /projects/api/projects/acme/work", `{"entities":[{"qualifiedId":"acme-12","archetype":"TICKET","status":"OPEN","title":"Broken"}]}`,
	)
	home := t.TempDir()
	write := func(name, text string, mode os.FileMode) {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(home, name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, name), []byte(text), mode); err != nil {
			t.Fatal(err)
		}
	}
	// TAB gives up on a list after a while, and leaves a file that says so. On a
	// busy machine that happens to any list, so qits is asked again then.
	write("bin/qits", `#!/bin/sh
case $1 in
completions) exec "$QITS_REAL" "$@";;
complete!)
	for try in 1 2 3 4 5 6 7 8; do
		"$QITS_REAL" "$@" > "$HOME/answer"
		[ -z "$ONCE" ] && rm "$HOME"/qits-*-completions/*.late 2>/dev/null || break
	done
	exec cat "$HOME/answer";;
esac
{ for a; do printf '%s\037' "$a"; done; echo; } > "$HOME/argv"
echo RAN
`, 0o755)
	write("my file.txt", "", 0o600)
	arguments := []string{"-i"}
	if shell == "bash" {
		write("rc", "PS1='% '\n"+start+"\n", 0o600)
		arguments = []string{"--noprofile", "--rcfile", home + "/rc", "-i"}
	} else {
		write(".zshrc", "PS1='%% '\nunsetopt zle_bracketed_paste\nunset zle_bracketed_paste\n"+start+"\n", 0o600)
	}
	terminal := testkit.NewTerminal(t, 100, 40)
	c := exec.Command(path, arguments...)
	c.Dir = home
	c.Env = []string{"HOME=" + home, "ZDOTDIR=" + home, "TMPDIR=" + home, "PATH=" + home + "/bin:/usr/bin:/bin", "TERM=xterm", "LANG=C.UTF-8",
		"INPUTRC=/dev/null", "HISTFILE=/dev/null", "QITS_REAL=" + binary}
	for name, value := range fake.Env() {
		c.Env = append(c.Env, name+"="+value)
	}
	c.Env = append(c.Env, env...) // the last of a name wins
	c.Stdin, c.Stdout, c.Stderr = terminal.Program, terminal.Program, terminal.Program
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Process.Kill(); _ = c.Wait() })
	p := &person{terminal, t, home, fake, shell}
	p.Until("% ")
	return p
}

// runs types a line with its TABs and Enter, and returns what qits got.
func (p *person) runs(line string) string {
	p.t.Helper()
	_ = os.Remove(p.home + "/argv")
	p.Type(line + "\r")
	var raw []byte
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		raw, _ = os.ReadFile(p.home + "/argv")
		if strings.HasSuffix(string(raw), "\n") {
			break
		}
		if time.Now().After(deadline) {
			p.Type("\x03")
			time.Sleep(100 * time.Millisecond)
			p.t.Fatalf("%s: %q ran no qits: %q", p.shell, line, p.Until("% "))
		}
	}
	p.Until("RAN")
	p.Until("% ")
	return strings.ReplaceAll(strings.TrimSuffix(string(raw), "\x1f\n"), "\x1f", "|")
}

// shells are both, or those the test must have.
func shells() []string {
	if stated := os.Getenv("QITS_TEST_SHELLS"); stated != "" {
		return strings.Fields(stated)
	}
	return []string{"bash", "zsh"}
}

func TestTAB(t *testing.T) {
	binary := completing(t)
	for _, shell := range shells() {
		t.Run(shell, func(t *testing.T) {
			p := sitDown(t, binary, shell, "source <(qits completions)")
			for line, want := range map[string]string{
				"qits projec\t desk ans\t --proj\t ac\t":                       "projects|desk|answer|--project|acme",
				"qits repositories branches --project acme --repo\tacme-sho\t": "repositories|branches|--project|acme|--repository|acme-shop",
				"qits repositories branches --project beta --repository \t":    "repositories|branches|--project|beta|--repository|beta-only",
				"qits repositories branches --project=be\t --repository=\t":    "repositories|branches|--project=beta|--repository=beta-only",
				"qits repositories --project beta branches --repository \t":    "repositories|--project|beta|branches|--repository|beta-only",
				"qits work details --entity acme-\t":                           "work|details|--entity|acme-12",
				"qits work details --entity ac\t\t":                            "work|details|--entity|acme-12",
				"qits agents adhoc restore adhoc-am\t":                         "agents|adhoc|restore|adhoc-amber-fox",
				"qits agents adhoc stop adhoc-t\t":                             "agents|adhoc|stop|adhoc-teal-owl",
				"qits agents adhoc remove adhoc-a\t":                           "agents|adhoc|remove|adhoc-amber-fox",
				"qits agents list --state=act\t":                               "agents|list|--state=ACTIVE",
				"qits projects list --output js\t":                             "projects|list|--output|json",
				"qits projects desk answer --project \"ac\t":                   "projects|desk|answer|--project|acme",
				"qits projects desk answer --project 'ac\t":                    "projects|desk|answer|--project|acme",
			} {
				if got := p.runs(line); got != want {
					t.Errorf("%q: %s", line, got)
				}
			}
		})
	}
}

func TestTABAgentsScoping(t *testing.T) {
	binary := completing(t)
	for _, shell := range shells() {
		t.Run(shell, func(t *testing.T) {
			p := sitDown(t, binary, shell, "source <(qits completions)")
			for line, want := range map[string]string{
				// agents attach completes ACTIVE+RUNNING agents and excludes STOPPED, REMOVED, and OBSOLETE.
				"qits agents attach run-1\t":        "agents|attach|run-1111",
				"qits agents attach stp-\t":         "agents|attach|stp-",
				"qits agents attach rem-\t":         "agents|attach|rem-",
				"qits agents attach obs-\t":         "agents|attach|obs-",
				"qits agents attach --work ac\t":     "agents|attach|--work|acme-10",
				"qits agents attach --work ze\t":     "agents|attach|--work|zeta-11",
				"qits agents attach --work beta-\t":  "agents|attach|--work|beta-",
				"qits agents attach --work gamma-\t": "agents|attach|--work|gamma-",
				// agents interrupt also completes only RUNNING agents.
				"qits agents interrupt run-2\t": "agents|interrupt|run-2222",
				"qits agents interrupt stp-\t":  "agents|interrupt|stp-",
				// agents prompt completes ACTIVE agents (both RUNNING and STOPPED), excluding REMOVED/OBSOLETE,
				// and does not collide with agents attach's RUNNING-only cache entry.
				"qits agents prompt run-1\t": "agents|prompt|run-1111",
				"qits agents prompt stp-\t":  "agents|prompt|stp-3333",
				"qits agents prompt rem-\t":  "agents|prompt|rem-",
				"qits agents prompt obs-\t":  "agents|prompt|obs-",
				// Historical read-only commands still complete REMOVED and OBSOLETE agents.
				"qits agents show rem-\t":       "agents|show|rem-4444",
				"qits agents show obs-\t":       "agents|show|obs-5555",
				"qits agents transcript rem-\t": "agents|transcript|rem-4444",
			} {
				if got := p.runs(line); got != want {
					t.Errorf("%q: got %q, want %q", line, got, want)
				}
			}

			// Verify agents attach keeps agent labels and excludes STOPPED/REMOVED/OBSOLETE.
			p.Type("qits agents attach \t\t\t")
			shown := p.Until("Active running two")
			if !strings.Contains(shown, "run-1111") || !strings.Contains(shown, "worker-run-1") || !strings.Contains(shown, "Active running one") ||
				!strings.Contains(shown, "run-2222") || !strings.Contains(shown, "worker-run-2") ||
				strings.Contains(shown, "stp-3333") || strings.Contains(shown, "rem-4444") || strings.Contains(shown, "obs-5555") {
				t.Errorf("agents attach labels unexpected: %q", shown)
			}
			p.Type("\x03\x15clear; echo CLE''AR\r")
			p.Until("CLEAR")
			p.Until("% ")

			// Verify agents prompt shows both RUNNING and STOPPED ACTIVE agents with labels and excludes REMOVED/OBSOLETE.
			p.Type("qits agents prompt \t\t\t")
			shown = p.Until("Active stopped task")
			if !strings.Contains(shown, "worker-run-1") || !strings.Contains(shown, "worker-stop") ||
				strings.Contains(shown, "worker-gone") || strings.Contains(shown, "worker-old") {
				t.Errorf("agents prompt labels unexpected: %q", shown)
			}
			p.Type("\x03\x15clear; echo CLE''AR\r")
			p.Until("CLEAR")
			p.Until("% ")
		})
	}
}

func TestTABOnNamesThatWouldRun(t *testing.T) {
	binary := completing(t)
	for _, shell := range shells() {
		t.Run(shell, func(t *testing.T) {
			p := sitDown(t, binary, shell, "source <(qits completions)")
			for _, name := range evil {
				// The first two characters, quoted by the person.
				typed := []rune(name)
				start := ""
				for _, r := range typed[:min(2, len(typed)-1)] {
					start += `\` + string(r)
				}
				if name == "~" {
					start = `\~`
				}
				if got := p.runs("qits projects desk answer --project " + start + "\t"); got != "projects|desk|answer|--project|"+name {
					t.Errorf("%q: %q", name, got)
				}
			}
			if _, err := os.Stat(p.home + "/ran"); err == nil {
				t.Error("a name was run")
			}
		})
	}
}

// left moves the cursor back over the text.
func left(text string) string { return strings.Repeat("\x02", len(text)) }

const answer = "qits projects desk answer --project "

func TestTABInOddPlaces(t *testing.T) {
	binary := completing(t)
	for _, shell := range shells() {
		t.Run(shell, func(t *testing.T) {
			p := sitDown(t, binary, shell, "alias q=qits ql='qits projects'\nsource <(qits completions)")
			for line, want := range map[string]string{
				// What stands behind the cursor counts too.
				"qits repositories branches --repository  --project beta" + left(" --project beta") + "\t": "repositories|branches|--repository|beta-only|--project|beta",
				"qits repo branches --project beta" + left(" branches --project beta") + "\t":              "repositories|branches|--project|beta",
				"q projects desk answer --project ac\t":                                                    "projects|desk|answer|--project|acme",
				"ql desk answer --project ac\t":                                                            "projects|desk|answer|--project|acme",
				"HOME=$HOME qits projects desk ans\t":                                                      "projects|desk|answer",
				"true; qits projects desk ans\t":                                                           "projects|desk|answer",
				"qits projects desk answer 2>/dev/null --project ac\t":                                     "projects|desk|answer|--project|acme",
				"qits images download --out my\t":                                                          "images|download|--out|my file.txt",
				"qits images download --out=my\t":                                                          "images|download|--out=my file.txt",
				"qits nodes maintenance schedule add --days mon,t\tu\t":                                    "nodes|maintenance|schedule|add|--days|mon,TUE",
				answer + "a\\ \t": "projects|desk|answer|--project|a b",
				answer + "\"a \t": "projects|desk|answer|--project|a b",
				answer + "'a \t":  "projects|desk|answer|--project|a b",
				answer + "\"v-\t": "projects|desk|answer|--project|v-$(touch ran)",
				answer + "'w-\t":  "projects|desk|answer|--project|w-`touch ran`",
				answer + "'it\t":  `projects|desk|answer|--project|it's "q" \ $HOME`,
				answer + "c:d\t":  "projects|desk|answer|--project|c:d:e",
				"qits projects desk answer --project=c:d:\t": "projects|desk|answer|--project=c:d:e",
				"qits projects desk answer --project=\"a \t": "projects|desk|answer|--project=a b",
				"qits projects desk answer --project='v-\t":  "projects|desk|answer|--project=v-$(touch ran)",
				"qits projects desk answer --project=it\t":   `projects|desk|answer|--project=it's "q" \ $HOME`,
				// Names that a table cannot show, or that read as an option.
				answer + "n-\tx": "projects|desk|answer|--project|n-x",
				answer + "e-\tx": "projects|desk|answer|--project|e-x",
			} {
				if got := p.runs(line); got != want {
					t.Errorf("%q: %s", line, got)
				}
			}
			if _, err := os.Stat(p.home + "/ran"); err == nil {
				t.Error("a name was run")
			}
		})
	}
}

// The person's shell may be strict, and zsh's completion on, off or started late.
func TestTABInOddShells(t *testing.T) {
	binary := completing(t)
	starts := map[string][]string{
		"bash": {
			"set -eu; source <(qits completions)",
			"set -u; eval \"$(qits completions)\"; COMP_WORDBREAKS=${COMP_WORDBREAKS//[:=]}",
			"shopt -s nullglob failglob extglob; IFS=pr; set -f; source <(qits completions bash)",
		},
		"zsh": {
			"source <(qits completions); autoload -Uz compinit; compinit -D",
			"autoload -Uz compinit; compinit -D; source <(qits completions)",
			"setopt ksh_arrays sh_word_split no_unset glob_subst null_glob complete_aliases; source <(qits completions zsh); source <(qits completions zsh)",
			"emulate ksh; source <(qits completions zsh)",
			"setopt err_exit; autoload -Uz compinit; compinit -D; zstyle ':completion:*' menu select; eval \"$(qits completions)\"",
			"alias command=false local=false; IFS=pr; source <(qits completions)",
		},
	}
	for _, shell := range shells() {
		for i, start := range starts[shell] {
			t.Run(fmt.Sprint(shell, i), func(t *testing.T) {
				p := sitDown(t, binary, shell, start)
				for line, want := range map[string]string{
					"qits projec\t desk ans\t --project=ac\t": "projects|desk|answer|--project=acme",
					answer + "c:\t": "projects|desk|answer|--project|c:d:e",
					"qits projects desk answer --project=c:d\t": "projects|desk|answer|--project=c:d:e",
					answer + "a\\ \t":                 "projects|desk|answer|--project|a b",
					"qits images download --out my\t": "images|download|--out|my file.txt",
				} {
					if got := p.runs(line); got != want {
						t.Errorf("%s: %q: %s", start, line, got)
					}
				}
			})
		}
	}
}

func TestTABShowsWhatIsWhat(t *testing.T) {
	binary := completing(t)
	for _, shell := range shells() {
		t.Run(shell, func(t *testing.T) {
			p := sitDown(t, binary, shell, "source <(qits completions)")
			for line, want := range map[string][]string{
				"qits \t\t":               {"completions ", "-- Print the script that completes"},
				"qits agents list --\t\t": {"--project ", "-- Only the agents"},
				"qits repositories branches --project acme --repository \t\t\t": {"acme-shop", "-- r1", "acme-shed", "-- r2"},
			} {
				p.Type(line)
				for _, text := range want {
					if shown := p.Until(text); strings.Contains(shown, "usage") || strings.Contains(shown, "Cannot") {
						t.Errorf("%q: %q", line, shown)
					}
				}
				p.Type("\x03\x15clear; echo CLE''AR\r")
				p.Until("CLEAR")
				p.Until("% ")
			}
		})
	}
}

// Without an answer TAB still knows the fixed parts, and says nothing.
func TestTABWithoutThePlatform(t *testing.T) {
	binary := completing(t)
	for _, shell := range shells() {
		t.Run(shell, func(t *testing.T) {
			answers := make(chan struct{}) // closed when the slow platform may answer
			slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				select {
				case <-answers:
				case <-r.Context().Done():
				}
				fmt.Fprint(w, `{"entries":[{"project":{"id":"p1","slug":"slow-one","name":"Slow"}}]}`)
			}))
			defer slow.Close()
			for name, env := range map[string][]string{
				"signed out": {"QITS_TOKEN="},
				"offline":    {"QITS_PROJECTS_URL=http://127.0.0.1:1"},
				"slow":       {"QITS_PROJECTS_URL=" + slow.URL},
			} {
				p := sitDown(t, binary, shell, "source <(qits completions)", append(env, "ONCE=1")...)
				if got := p.runs(answer + "slow\t"); got != "projects|desk|answer|--project|slow" {
					t.Error(name, got)
				}
				if got := p.runs("qits agents list --state act\t"); got != "agents|list|--state|ACTIVE" {
					t.Error(name, got)
				}
				if name == "slow" { // the list that came too late is there now
					close(answers)
					for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
						if list, _ := filepath.Glob(p.home + "/qits-*-completions/*.json"); list != nil {
							break
						}
					}
					if got := p.runs(answer + "slow\t"); got != "projects|desk|answer|--project|slow-one" {
						t.Error(got)
					}
				}
				if _, err := os.Stat(p.home + "/.config"); err == nil {
					t.Error("it wrote a session")
				}
			}
		})
	}
}
