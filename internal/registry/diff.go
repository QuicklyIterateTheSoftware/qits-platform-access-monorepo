package registry

import (
	"fmt"
	"strings"
)

const context3 = 3 // lines of context

// op is one line of an edit: ' ', '-' or '+', and its place in each text, or -1.
type op struct {
	kind     byte
	old, new int
}

// diff is a unified diff for --dry-run that is safe to paste. The lines are
// compared as they are, and shown from the masked texts. A line outside the
// blocks (own) shows only when it changes, never as context.
func diff(path, before, after string, mask func(string) string, own map[int]bool) string {
	if before == after {
		return ""
	}
	a, b := lines(before), lines(after)
	// The masks know only \n, and keep it: so each line has its masked one.
	shownA, shownB := strings.Split(mask(joined(a)), "\n"), strings.Split(mask(joined(b)), "\n")
	ops := edits(a, b)
	context := func(k int) bool { return ops[k].kind == ' ' && own[ops[k].new] }
	out := "--- " + path + "\n+++ " + path + "\n"
	for i := 0; i < len(ops); {
		if ops[i].kind == ' ' {
			i++
			continue
		}
		start := i
		for start > 0 && i-start < context3 && context(start-1) {
			start--
		}
		stop := i
		for {
			for stop < len(ops) && ops[stop].kind != ' ' {
				stop++
			}
			gap := stop
			for gap < len(ops) && context(gap) {
				gap++
			}
			if gap < len(ops) && ops[gap].kind != ' ' && gap-stop <= 2*context3 {
				stop = gap
				continue
			}
			stop = min(gap, stop+context3)
			break
		}
		out += hunk(ops, start, stop, shownA, shownB)
		i = stop
	}
	return out
}

func hunk(ops []op, start, stop int, a, b []string) string {
	oldStart, newStart, oldCount, newCount := 0, 0, 0, 0
	for _, o := range ops[:start] { // the line before, for an empty side
		if o.old >= 0 {
			oldStart++
		}
		if o.new >= 0 {
			newStart++
		}
	}
	var out strings.Builder
	for _, o := range ops[start:stop] {
		if o.old >= 0 {
			oldCount++
		}
		if o.new >= 0 {
			newCount++
		}
		line := ""
		if o.kind == '+' {
			line = b[o.new]
		} else {
			line = a[o.old]
		}
		out.WriteString(string(o.kind) + redact(line) + "\n")
	}
	if oldCount > 0 {
		oldStart++
	}
	if newCount > 0 {
		newStart++
	}
	return fmt.Sprintf("@@ -%d,%d +%d,%d @@\n", oldStart, oldCount, newStart, newCount) + out.String()
}

// edits is a longest common subsequence. The files are small.
func edits(a, b []string) []op {
	common := make([][]int, len(a)+1)
	for i := range common {
		common[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				common[i][j] = common[i+1][j+1] + 1
			} else {
				common[i][j] = max(common[i+1][j], common[i][j+1])
			}
		}
	}
	var out []op
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			out = append(out, op{' ', i, j})
			i++
			j++
		case j == len(b) || i < len(a) && common[i+1][j] >= common[i][j+1]:
			out = append(out, op{'-', i, -1})
			i++
		default:
			out = append(out, op{'+', -1, j})
			j++
		}
	}
	return out
}

// allLines says that each line of the text is ours.
func allLines(text string) map[int]bool {
	own := map[int]bool{}
	for i := range lines(text) {
		own[i] = true
	}
	return own
}

func asItIs(text string) string { return text }
