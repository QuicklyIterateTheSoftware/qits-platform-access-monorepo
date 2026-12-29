package adhoc

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestAgentsAdhocList(t *testing.T) {
	b := newBench(t, nobody)
	now := time.Now()
	b.cloud.agents["id-1"] = &placed{ID: "id-1", Name: "adhoc-one", Title: "1/3 Ad hoc 1", Project: "qits", Workspace: "ws-7", Host: "laptop", Running: true, Created: now.Add(-time.Hour)}
	b.cloud.agents["id-2"] = &placed{ID: "id-2", Name: "adhoc-two", Project: "qits", Workspace: "ws-7", Host: "laptop", Created: now.Add(-3 * time.Hour)}
	list := func(json bool) (names []string, text string) {
		t.Helper()
		var out bytes.Buffer
		b.call.Out = &out
		b.line(map[string]any{})
		b.call.Line.JSON = json
		if err := listAgents(t.Context(), b.call); err != nil {
			t.Fatal(err)
		}
		for _, row := range strings.Split(strings.TrimSpace(out.String()), "\n")[1:] {
			names = append(names, strings.Fields(row)[0])
		}
		return names, out.String()
	}

	names, text := list(false)
	if strings.Join(names, " ") != "adhoc-one adhoc-two" {
		t.Error(text)
	}
	for _, want := range []string{"runs", "stopped", "ws-7", "laptop", "1/3 Ad hoc 1"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	_, text = list(true)
	var said struct {
		Agents []struct {
			Name, Title, ID, WorkspaceID, Host string
			Running                            *bool
		}
	}
	if err := json.Unmarshal([]byte(text), &said); err != nil || len(said.Agents) != 2 {
		t.Fatal(err, text)
	}
	if one := said.Agents[0]; one.ID != "id-1" || one.Title != "1/3 Ad hoc 1" || one.WorkspaceID != "ws-7" || one.Running == nil || !*one.Running {
		t.Error(text)
	}
	if two := said.Agents[1]; two.ID != "id-2" || two.Title != "adhoc-two" || two.Running == nil || *two.Running || two.Host != "laptop" {
		t.Error(text)
	}

	b.cloud.Close()
	if err := listAgents(t.Context(), b.call); err == nil {
		t.Error("the platform is away")
	}
}
