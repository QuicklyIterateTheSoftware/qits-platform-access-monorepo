package adhoc

import (
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

func answeredWith(t *testing.T, more string) placed {
	t.Helper()
	v, err := answer.Parse([]byte(`{"agentId":"id-1","name":"adhoc-pearl-otter","workspace":{"workspaceId":"ws-7"}` + more + `}`))
	if err != nil {
		t.Fatal(err)
	}
	at, err := placedOf(v, nil)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

// The title is the service's; an older service gives none (qits-5788).
func TestTheTitleOfAnAgent(t *testing.T) {
	for more, want := range map[string][2]string{
		"":                          {"adhoc-pearl-otter", ""},
		`,"displayName":"Ad hoc 1"`: {"Ad hoc 1", "adhoc-pearl-otter"},
		`,"displayName":"Ad hoc 1","sessionName":"1/3 Ad hoc 1"`: {"1/3 Ad hoc 1", "adhoc-pearl-otter"},
	} {
		if at := answeredWith(t, more); at.title() != want[0] || at.beside() != want[1] {
			t.Errorf("%s: %q beside %q", more, at.title(), at.beside())
		}
	}
	long := placed{Name: "a", Title: "1/2 qits-12 " + strings.Repeat("ü", 60), Admin: true}
	if got := long.label(); cells(got) != titleCells+len(" (admin)") || !strings.HasSuffix(got, "ü… (admin)") {
		t.Errorf("%q", got)
	}
}

func TestTheHeadingAndItsListsShowTheTitle(t *testing.T) {
	one := placed{ID: "a", Name: "adhoc-pearl-otter", Title: "1/3 Ad hoc 1", Workspace: "ws-7", Host: "laptop", Running: true, Work: []string{"Fix the login"}}
	two := placed{ID: "b", Name: "fox", Title: "fox", Workspace: "ws-7", Host: "laptop", Running: true, Attention: "a question"}
	a := &agent{crew: &crew{known: map[string]time.Time{}, at: one}, head: head{name: one.Name}}
	a.gather([]placed{one, two}, true)
	if e := a.head.crew[0]; e.id != "1 1/3 Ad hoc 1 ◂" || e.text != "adhoc-pearl-otter · Fix the login" {
		t.Errorf("%+v", e)
	}
	if e := a.head.crew[1]; e.id != "2 fox" || e.text != "a question" {
		t.Errorf("%+v", e)
	}
	if e := a.head.places[0]; e.text != "1/3 Ad hoc 1 adhoc-pearl-otter · fox" {
		t.Errorf("%+v", e)
	}
	shows := func(width int) string { return safetext.Line(a.head.render(width, 30)[0]) }
	if got := shows(140); !strings.HasPrefix(got, " 1/3 Ad hoc 1 · adhoc-pearl-otter ") {
		t.Errorf("%q", got)
	}
	if got := shows(100); !strings.HasPrefix(got, " 1/3 Ad hoc 1  ") || strings.Contains(got, "adhoc-pearl-otter") || !strings.Contains(got, "F12 system") {
		t.Errorf("%q", got)
	}
	one.Title = "1/2 qits-12 Fix the login of the workspace, which is a long title" // it changes while it is shown
	a.gather([]placed{one, two}, true)
	if got := shows(100); !strings.HasPrefix(got, " 1/2 qits-12 Fix the…") || !strings.Contains(got, "F12 system") {
		t.Errorf("%q", got)
	}
}

func TestThePickerShowsTheTitle(t *testing.T) {
	at := placed{ID: "a", Name: "adhoc-pearl-otter", Title: "Ad hoc 1", Workspace: "ws-7"}
	p := &picker{all: []session{titled(at), titled(placed{ID: "b", Name: "fox", Workspace: "ws-8"})}}
	text := styles.ReplaceAllString(strings.Join(p.render(100, 10), "\n"), "")
	for _, want := range []string{"▸ Ad hoc 1  ", "adhoc-pearl-otter  ", "  fox       "} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in %q", want, text)
		}
	}
	for _, filter := range []string{"ad hoc 1", "pearl"} {
		if p.filter = filter; len(p.shown()) != 1 {
			t.Error(filter, p.shown())
		}
	}
}

// A sentence has what people see; a command to type has the name.
func TestWhatIsSaidWhenQitsCloses(t *testing.T) {
	of := placed{Name: "adhoc-pearl-otter", Shown: "Ad hoc 1", Title: "1/2 qits-12 Fix the login"}
	if got := (errand{of: of, step: stopping}).bad(); !strings.HasPrefix(got, "It is not known whether Ad hoc 1 is stopped.") || !strings.HasSuffix(got, "adhoc stop adhoc-pearl-otter") {
		t.Errorf("%q", got)
	}
	if got := (placed{Name: "fox", Shown: "fox"}).full(); got != "fox" {
		t.Errorf("%q", got)
	}
}
