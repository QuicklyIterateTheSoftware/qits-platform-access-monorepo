package index

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// Drift is how one service's shipped commands differ from its live ones.
type Drift struct {
	Service string
	// MadeAt is the date of the shipped part.
	MadeAt             time.Time
	New, Gone, Changed []string // names of commands
}

// Count is the number of commands that differ.
func (d Drift) Count() int { return len(d.New) + len(d.Gone) + len(d.Changed) }

// Drifts compares the shipped index with the live parts: one Drift for each
// service of either side, by name, also when nothing differs. handWritten are
// left out: the generated command of the same name is never used.
func Drifts(shipped Index, live []Part, handWritten []string) []Drift {
	services := map[string]*Drift{}
	for _, part := range live {
		services[part.Service] = &Drift{Service: part.Service, MadeAt: shipped.MadeAt}
	}
	for _, part := range shipped.Services {
		services[part.Service] = &Drift{Service: part.Service, MadeAt: cmp.Or(part.MadeAt, shipped.MadeAt)}
	}
	// A command that moved to another service is gone in one and new in the other.
	type key struct{ service, command string }
	behaviours := func(commands []Command) map[key]string {
		all := map[key]string{}
		for _, c := range commands {
			if !slices.Contains(handWritten, c.Command) {
				all[key{c.Service, c.Command}] = c.behaviour()
			}
		}
		return all
	}
	// The shipped index settles on both sides which service keeps a command.
	old, _ := Commands(shipped.Services, shipped)
	now, _ := Commands(live, shipped)
	before, after := behaviours(old), behaviours(now)
	for k, behaviour := range after {
		drift := services[k.service]
		if was, ok := before[k]; !ok {
			drift.New = append(drift.New, k.command)
		} else if was != behaviour {
			drift.Changed = append(drift.Changed, k.command)
		}
	}
	for k := range before {
		if _, ok := after[k]; !ok {
			services[k.service].Gone = append(services[k.service].Gone, k.command)
		}
	}
	var drifts []Drift
	for _, d := range services {
		slices.Sort(d.New)
		slices.Sort(d.Gone)
		slices.Sort(d.Changed)
		drifts = append(drifts, *d)
	}
	slices.SortFunc(drifts, func(a, b Drift) int { return strings.Compare(a.Service, b.Service) })
	return drifts
}

// behaviour is the command without what is only text. It is JSON, because a
// number is an int from a spec and a float64 from the file.
func (c Command) behaviour() string {
	c.Summary, c.Notes, c.Examples, c.OperationID, c.Roles, c.BodySchema = "", nil, nil, "", nil, nil
	if c.Confirm != "" {
		c.Confirm = "yes"
	}
	c.Args = slices.Clone(c.Args)
	for i := range c.Args {
		// cmd/commandindex removes a Completes that lists nothing, the live parts keep it.
		c.Args[i].Description, c.Args[i].Completes, c.Args[i].Column = "", "", ""
	}
	raw, err := json.Marshal(c)
	if err != nil {
		panic(err) // the types hold nothing JSON has not
	}
	return string(raw)
}
