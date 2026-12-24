package adhoc

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAgentsAdhocList(t *testing.T) {
	b := newBench(t, nobody)
	now := time.Now()
	b.cloud.agents["id-1"] = &placed{ID: "id-1", Name: "adhoc-one", Project: "qits", Workspace: "ws-7", Host: "laptop", Running: true, Created: now.Add(-time.Hour)}
	b.cloud.agents["id-2"] = &placed{ID: "id-2", Name: "adhoc-two", Project: "qits", Workspace: "ws-7", Host: "laptop", Created: now.Add(-3 * time.Hour)}
	s, err := storeOf(b.call.Platform.Env)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.write(&record{Name: "adhoc-here", Session: "s-1", Project: "qits", Folder: filepath.Join(b.home, "code"), Used: now.Add(-2 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	list := func(json, here bool) (names []string, text string) {
		t.Helper()
		var out bytes.Buffer
		b.call.Out = &out
		b.line(map[string]any{"noWorkspace": here})
		b.call.Line.JSON = json
		if err := listAgents(t.Context(), b.call); err != nil {
			t.Fatal(err)
		}
		for _, row := range strings.Split(strings.TrimSpace(out.String()), "\n")[1:] {
			names = append(names, strings.Fields(row)[0])
		}
		return names, out.String()
	}

	names, text := list(false, false)
	if strings.Join(names, " ") != "adhoc-one adhoc-here adhoc-two" {
		t.Error(text)
	}
	for _, want := range []string{"runs", "stopped", "ws-7", "laptop", "~/code"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if names, text = list(false, true); strings.Join(names, " ") != "adhoc-here" {
		t.Error(text)
	}

	_, text = list(true, false)
	var said struct {
		Agents []struct {
			Name, ID, WorkspaceID, Folder string
			Running                       *bool
		}
	}
	if err := json.Unmarshal([]byte(text), &said); err != nil || len(said.Agents) != 3 {
		t.Fatal(err, text)
	}
	if one := said.Agents[0]; one.ID != "id-1" || one.WorkspaceID != "ws-7" || one.Running == nil || !*one.Running {
		t.Error(text)
	}
	if here := said.Agents[1]; here.ID != "s-1" || here.Running != nil || !strings.HasSuffix(here.Folder, "/code") {
		t.Error(text)
	}

	// A folder can have any name, and the terminal obeys none.
	if err := s.write(&record{Name: "adhoc-odd", Session: "s-2", Project: "qits", Folder: "/tmp/\x1b]52;c;ZXZpbA==\a\u202e", Used: now.Add(-4 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if names, text = list(false, true); strings.Join(names, " ") != "adhoc-here adhoc-odd" || strings.ContainsAny(text, "\x1b\a\u202e") || !strings.Contains(text, `/tmp/\u001B]52`) {
		t.Errorf("%q", text)
	}

	b.cloud.Close()
	if names, text = list(false, false); strings.Join(names, " ") != "adhoc-here adhoc-odd" || !strings.Contains(b.errs.String(), "are not known") {
		t.Error(text, b.errs)
	}
}
