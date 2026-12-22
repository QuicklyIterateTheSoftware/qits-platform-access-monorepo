package main

import (
	"fmt"
	"io"
	"slices"
	"strings"
)

// report writes one block per command, and says whether one is different.
// all: every command ran, so an entry that allowed nothing is out of date.
func (c *comparison) report(w io.Writer, results []result, all bool) bool {
	counts := map[string]int{}
	var everywhere []*allowance
	for _, r := range results {
		var lines []string
		allowed := map[*allowance][]string{}
		cases := map[string][]string{}
		var order []string
		for _, d := range r.differences {
			if a := c.settings.allows(r.command, d); a != nil {
				if a.Command == "" {
					if !slices.Contains(everywhere, a) {
						everywhere = append(everywhere, a)
					}
				} else {
					allowed[a] = append(allowed[a], d.where)
				}
				continue
			}
			if cases[d.String()] == nil {
				order = append(order, d.String())
			}
			cases[d.String()] = append(cases[d.String()], d.where)
		}
		verdict := "equal"
		for _, a := range c.settings.Allowed {
			if places := allowed[a]; len(places) > 0 {
				verdict = "allowed"
				lines = append(lines, fmt.Sprintf("allowed: %s (%s)%s", a.Why, a.Ticket, at(places)))
			}
		}
		for _, text := range order {
			lines = append(lines, "DIFFERENT "+text+at(cases[text]))
		}
		switch {
		case len(order) > 0:
			verdict = "DIFFERENT"
		case r.onlyGo:
			verdict = "only Go"
		}
		counts[verdict]++
		for _, note := range r.notes {
			lines = append(lines, "note: "+note)
		}
		fmt.Fprintf(w, "%-9s %s (%d cases)\n", verdict, r.command, r.cases)
		for _, text := range lines {
			fmt.Fprintln(w, "    "+text)
		}
	}
	fmt.Fprintf(w, "\n%d commands: %d equal, %d allowed, %d different, %d only in Go.\n",
		len(results), counts["equal"], counts["allowed"], counts["DIFFERENT"], counts["only Go"])
	if len(everywhere) > 0 {
		fmt.Fprintln(w, "Allowed in every command, and not repeated above:")
	}
	for _, a := range c.settings.Allowed {
		if slices.Contains(everywhere, a) {
			fmt.Fprintf(w, "- %s (%s)\n", a.Why, a.Ticket)
		}
	}
	for _, a := range c.settings.Allowed {
		if all && a.used == 0 {
			fmt.Fprintf(w, "OUT OF DATE: compare.yml allows %q, and nothing differs so.\n", a.Is)
		}
	}
	return counts["DIFFERENT"] > 0
}

// at names the cases, or how many there are.
func at(places []string) string {
	places = slices.Compact(slices.Sorted(slices.Values(places)))
	if len(places) > 3 {
		return fmt.Sprintf(" [%s and %d more]", places[0], len(places)-1)
	}
	return " [" + strings.Join(places, "; ") + "]"
}
