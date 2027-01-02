package cli

import (
	"encoding/json"
	"io"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
)

func TestIdeaDetailsAndGraduateOutput(t *testing.T) {
	detailCols := []string{"qualifiedId", "status", "archived", "priority", "title"}
	t.Run("getIdea shows linked work with IMPLEMENTS and INSPIRED_BY relations and archived enabler note", func(t *testing.T) {
		body := `{
			"qualifiedId": "qits-i-12",
			"status": "REFINING",
			"archived": false,
			"priority": 3,
			"title": "Faster builds",
			"enabledByIdea": {"qualifiedId": "qits-i-1", "archived": true},
			"inspired": [
				{"qualifiedId": "qits-100", "title": "Cache dependencies", "status": "REFINED", "archetype": "EPIC", "relation": "IMPLEMENTS"},
				{"qualifiedId": "qits-101", "title": "Measure cache hit rate", "status": "READY_FOR_DEV", "archetype": "TICKET", "relation": "INSPIRED_BY"}
			]
		}`
		var v any
		if err := json.Unmarshal([]byte(body), &v); err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		(&App{Out: &out, Err: io.Discard}).show(index.Output{Columns: detailCols}, "getIdea", v)
		got := out.String()
		for _, want := range []string{
			"status       REFINING",
			"Note: enabling idea qits-i-1 is archived.",
			"Linked work (2):",
			"ID        RELATION     ARCHETYPE  STATUS         TITLE",
			"qits-100  IMPLEMENTS   EPIC       REFINED        Cache dependencies",
			"qits-101  INSPIRED_BY  TICKET     READY_FOR_DEV  Measure cache hit rate",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("missing %q in:\n%s", want, got)
			}
		}
	})

	t.Run("graduateIdea shows graduated status and linked work", func(t *testing.T) {
		body := `{
			"qualifiedId": "qits-i-12",
			"status": "QUEUED",
			"archived": false,
			"priority": null,
			"title": "Faster builds",
			"inspired": [
				{"qualifiedId": "qits-100", "title": "Cache dependencies", "status": "READY_FOR_DEV", "archetype": "EPIC", "relation": "INSPIRED_BY"}
			]
		}`
		var v any
		if err := json.Unmarshal([]byte(body), &v); err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		(&App{Out: &out, Err: io.Discard}).show(index.Output{Columns: detailCols}, "graduateIdea", v)
		got := out.String()
		for _, want := range []string{
			"status       QUEUED",
			"Linked work (1):",
			"qits-100  INSPIRED_BY  EPIC       READY_FOR_DEV  Cache dependencies",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("missing %q in:\n%s", want, got)
			}
		}
	})

	t.Run("getIdea without linked work or archived enabler omits extra sections", func(t *testing.T) {
		body := `{"qualifiedId":"qits-i-1","status":"PLANNED","archived":false,"priority":null,"title":"Plain","enabledByIdea":{"qualifiedId":"qits-i-0","archived":false},"inspired":[]}`
		var v any
		if err := json.Unmarshal([]byte(body), &v); err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		(&App{Out: &out, Err: io.Discard}).show(index.Output{Columns: detailCols}, "getIdea", v)
		got := out.String()
		if strings.Contains(got, "Linked work") || strings.Contains(got, "Note:") {
			t.Errorf("unexpected extra section:\n%s", got)
		}
	})
}
