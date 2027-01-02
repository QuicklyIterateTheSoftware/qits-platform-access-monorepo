package adhoc

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestNewWorkspaceSetsVoiceRequestsWhileLocked(t *testing.T) {
	b := newBench(t, nobody)
	w, _ := b.up(t)
	raw := b.docker.file(w.homeVolume(), claudeFolder+"/.claude.json")
	var doc map[string]any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("invalid .claude.json: %v\n%s", err, raw)
	}
	if doc["voiceRequestsWhileLocked"] != true {
		t.Errorf("voiceRequestsWhileLocked = %v, want true (raw=%s)", doc["voiceRequestsWhileLocked"], raw)
	}
	if got := b.docker.file(w.homeVolume(), claudeFolder+"/settings.json"); !strings.Contains(got, `"skipDangerousModePermissionPrompt":true`) {
		t.Errorf("settings.json missing expected content: %q", got)
	}
}

func TestGiveClaudeFirstRun(t *testing.T) {
	const configPath = claudeFolder + "/.claude.json"
	const settingsPath = claudeFolder + "/settings.json"
	const customSettings = `{"theme":"light","custom":true}`

	t.Run("missing file writes both first-run files", func(t *testing.T) {
		b := newBench(t, nobody)
		w, _ := b.up(t)
		b.docker.do(func() {
			delete(b.docker.volumes[w.homeVolume()], configPath)
			delete(b.docker.volumes[w.homeVolume()], settingsPath)
		})
		if err := w.giveClaudeFirstRun(t.Context(), w.uid, w.gid); err != nil {
			t.Fatal(err)
		}
		gotConfig := b.docker.file(w.homeVolume(), configPath)
		var doc map[string]any
		if err := json.Unmarshal([]byte(gotConfig), &doc); err != nil {
			t.Fatalf("invalid .claude.json: %v\n%s", err, gotConfig)
		}
		if doc["voiceRequestsWhileLocked"] != true || doc["hasCompletedOnboarding"] != true {
			t.Errorf("unexpected .claude.json: %v", doc)
		}
		gotSettings := b.docker.file(w.homeVolume(), settingsPath)
		if !strings.Contains(gotSettings, `"skipDangerousModePermissionPrompt":true`) {
			t.Errorf("settings.json not written: %q", gotSettings)
		}
	})

	for name, tc := range map[string]struct {
		held        string
		wantCompact string
		wantExact   bool
	}{
		"empty file": {
			held:        "",
			wantCompact: `{"voiceRequestsWhileLocked":true}`,
		},
		"whitespace only": {
			held:        " \n\t ",
			wantCompact: `{"voiceRequestsWhileLocked":true}`,
		},
		"existing missing key preserves others": {
			held:        `{"hasCompletedOnboarding":true,"customKey":"keep","projects":{"/workspace":{"allowedTools":["Bash"]}}}`,
			wantCompact: `{"customKey":"keep","hasCompletedOnboarding":true,"projects":{"/workspace":{"allowedTools":["Bash"]}},"voiceRequestsWhileLocked":true}`,
		},
		"explicit null is backfilled": {
			held:        `{"voiceRequestsWhileLocked":null,"customKey":"keep"}`,
			wantCompact: `{"customKey":"keep","voiceRequestsWhileLocked":true}`,
		},
		"explicit false is never overwritten": {
			held:      `{"voiceRequestsWhileLocked": false, "customKey": "keep"}`,
			wantExact: true,
		},
		"explicit true is unchanged": {
			held:      `{"voiceRequestsWhileLocked": true, "customKey": "keep"}`,
			wantExact: true,
		},
		"invalid JSON is left untouched": {
			held:      `{"customKey":`,
			wantExact: true,
		},
		"non-object JSON array is left untouched": {
			held:      `["a"]`,
			wantExact: true,
		},
		"top-level null is left untouched": {
			held:      `null`,
			wantExact: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, nobody)
			w, _ := b.up(t)
			b.docker.do(func() {
				b.docker.volumes[w.homeVolume()][configPath] = []byte(tc.held)
				b.docker.volumes[w.homeVolume()][settingsPath] = []byte(customSettings)
			})
			if err := w.giveClaudeFirstRun(t.Context(), w.uid, w.gid); err != nil {
				t.Fatal(err)
			}
			got := b.docker.file(w.homeVolume(), configPath)
			if tc.wantExact {
				if got != tc.held {
					t.Errorf(".claude.json changed:\ngot:  %q\nwant: %q", got, tc.held)
				}
			} else {
				var flat bytes.Buffer
				if err := json.Compact(&flat, []byte(got)); err != nil {
					t.Fatalf("invalid JSON %q: %v", got, err)
				}
				if flat.String() != tc.wantCompact {
					t.Errorf(".claude.json mismatch:\ngot:  %s\nwant: %s", flat.String(), tc.wantCompact)
				}
			}
			if gotSettings := b.docker.file(w.homeVolume(), settingsPath); gotSettings != customSettings {
				t.Errorf("settings.json was modified:\ngot:  %q\nwant: %q", gotSettings, customSettings)
			}
		})
	}
}
