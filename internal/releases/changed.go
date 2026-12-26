package releases

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
)

// The changed lines no test ran and the changed contracts of a request
// (qits-5227), in the words of the web app's Reports tab.

const (
	coverageBelow  = "/test-report/changed-coverage"
	contractsBelow = "/changes/contracts"
	// emptyTree is the base of a request before which nothing was released.
	emptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
)

// glance is how long the report waits for what it says in one line only: the
// service may work for 10 s on each.
var glance = 5 * time.Second

// inFull prints one of the two reads.
func inFull(ctx context.Context, call *handwritten.Call, below string, show func(*handwritten.Call, string, *answer.Value)) error {
	path, name, err := requested(call, below)
	if err != nil {
		return err
	}
	said, err := get(ctx, call, path)
	if err != nil {
		return err
	}
	return call.Print(said, func() { show(call, name, said) })
}

// line is one of the two reads in one line, or why it could not be read.
type line struct{ text, failed string }

func (l *line) read(ctx context.Context, call *handwritten.Call, below, option string, text func(*answer.Value) (string, bool)) {
	path, _, err := requested(call, below)
	var said *answer.Value
	if err == nil {
		said, err = get(ctx, call, path)
	}
	switch {
	case err == nil:
		var more bool
		if l.text, more = text(said); more {
			l.text += " More: " + option
		}
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		l.failed = fmt.Sprintf("this takes longer than %s. %s waits for it.", glance, option)
	default:
		l.failed = clean(err.Error())
	}
}

// print says on stderr what could not be read: the report is whole without it.
func (l *line) print(call *handwritten.Call, about, what string) {
	if l.text != "" {
		call.Printf("%s: %s\n", about, l.text)
	}
	if l.failed != "" {
		call.Warn("%s could not be read: %s", what, l.failed)
	}
}

func plural(n int64, one string) string {
	if n != 1 {
		one += "s"
	}
	return fmt.Sprintf("%d %s", n, one)
}

// comparedWith is a line about the base, "" for none.
func comparedWith(said *answer.Value) string {
	tag, base := clean(said.Text("baseTag")), clean(said.Text("base"))
	switch {
	case tag != "":
		return "Compared with " + tag + ".\n"
	case base == emptyTree:
		return "No release came before this request, so everything counts as new.\n"
	case base != "":
		return "Compared with main at " + base[:min(7, len(base))] + ".\n"
	}
	return ""
}

// generated are the files a tool writes and nobody tests by hand, by the rule
// of the web app: *.gen.*, and sqlc's.
var generated = regexp.MustCompile(`\.gen\.[a-z]+$|\.sql\.go$|(^|/)internal/store/(db|models)\.go$`)

// uncovered is a file with changed lines no test ran.
type uncovered struct {
	path   string
	count  int64
	ranges []string
}

// uncoveredFiles are the files people wrote and the generated ones, each with
// the number of their lines.
func uncoveredFiles(said *answer.Value) (written, made []uncovered, lines, madeLines int64) {
	for _, file := range said.Items("files") {
		one := uncovered{path: clean(file.Text("path"))}
		for _, pair := range file.Items("uncovered") {
			ends := pair.Elements()
			if len(ends) != 2 {
				continue
			}
			first, last := ends[0].Int(""), ends[1].Int("")
			one.count += last - first + 1
			text := fmt.Sprint(first)
			if last != first {
				text += fmt.Sprintf("-%d", last)
			}
			one.ranges = append(one.ranges, text)
		}
		if generated.MatchString(file.Text("path")) {
			made, madeLines = append(made, one), madeLines+one.count
		} else {
			written, lines = append(written, one), lines+one.count
		}
	}
	return written, made, lines, madeLines
}

const nothingMeasured = "Whether a test ran the changed lines is not known: the build measured no line."

// linesText says what is known of the changed lines, and whether there is more to it.
func linesText(said *answer.Value) (text string, more bool) {
	switch said.Text("state") {
	case "NO_REPORT":
		return "Nothing is known of the changed lines before a build stores a test report.", false
	case "PRUNED":
		return "Which changed lines no test ran is not known any more: only the numbers of this report are kept.", false
	case "NO_COVERAGE":
		return nothingMeasured, false
	case "COMMIT_GONE":
		return "Whether a test ran the changed lines cannot be told: the commit of the report, or the one it is compared with, is no longer there.", false
	}
	written, made, lines, _ := uncoveredFiles(said)
	left := said.Items("leftOut")
	more = len(written)+len(made)+len(left) > 0
	changed, measured := said.Int("changedFiles"), said.Int("measuredFiles")
	if lines > 0 {
		for _, file := range left {
			if !generated.MatchString(file.Text("path")) {
				text = "At least "
				break
			}
		}
		return text + fmt.Sprintf("%s in %s ran in no test.", plural(lines, "changed line"), plural(int64(len(written)), "file")), more
	}
	switch {
	case measured == 0 && changed == 0:
		return "No file changed.", more
	case measured == 0:
		return fmt.Sprintf("None of the %s was measured, so nothing is known of their lines.", plural(changed, "changed file")), more
	}
	compared := measured
	for _, file := range left {
		switch file.Text("reason") {
		case "TOO_MANY_FILES", "TIME", "PATCH_TOO_LARGE": // the others are not among the measured ones
			compared--
		}
	}
	if compared <= 0 {
		return "No measured file could be compared, so nothing is known of the changed lines.", more
	}
	var where []string
	if len(left) > 0 {
		where = append(where, "in the files that could be compared")
	}
	if len(made) > 0 {
		where = append(where, "outside generated files")
	}
	return "A test ran every changed line that was measured" + about("", " ", strings.Join(where, ", ")) + ".", more
}

// measuredText says how many of the changed files the text above speaks of.
func measuredText(said *answer.Value) string {
	changed, measured := said.Int("changedFiles"), said.Int("measuredFiles")
	const why = "overage names no test, no document and no file that no test loads.\n"
	if changed == 0 { // so are all states without a comparison
		return ""
	}
	if measured == 0 {
		return "C" + why
	}
	were := "were"
	if measured == 1 {
		were = "was"
	}
	text := fmt.Sprintf("%d of %s %s measured.", measured, plural(changed, "changed file"), were)
	switch others := changed - measured; {
	case others <= 0:
		return text + "\n"
	case others == 1:
		return text + " Nothing is known of the other one: c" + why
	default:
		return text + fmt.Sprintf(" Nothing is known of the other %d: c", others) + why
	}
}

var notCompared = map[string]string{
	"TOO_MANY_FILES":  "too many files changed to compare them all",
	"TIME":            "there was no time left to compare it",
	"PATCH_TOO_LARGE": "its diff is too large",
	"SUBMODULE":       "it is in a submodule, whose changes are not compared",
	"CHANGES_CUT":     "the list of changed files is too long to say whether it changed",
}

func showLines(call *handwritten.Call, name string, said *answer.Value) {
	call.Println("Changed lines of " + name + " that no test ran")
	made := said.At("report")
	written, tools, _, toolLines := uncoveredFiles(said)
	if !made.Null() {
		madeFrom(call, made, "")
		if made.True("outdated") && len(written)+len(tools) > 0 {
			call.Println("The line numbers are those of this commit, so they may have moved since.")
		}
	}
	text, _ := linesText(said)
	call.Println(text)
	call.Printf("%s%s", measuredText(said), comparedWith(said))
	if len(written) > 0 {
		call.Println()
	}
	for _, file := range written {
		call.Printf("%s  %s: %s\n", file.path, plural(file.count, "line"), strings.Join(file.ranges, ", "))
	}
	if len(tools) > 0 {
		call.Printf("\nGenerated files: %s, not counted above. -o json has the numbers.\n", plural(toolLines, "line"))
		for _, file := range tools {
			call.Printf("%s  %s\n", file.path, plural(file.count, "line"))
		}
	}
	if left := said.Items("leftOut"); len(left) > 0 {
		call.Printf("\nNot compared: %s with lines no test ran\n", plural(int64(len(left)), "file"))
		leftOut(call, left, notCompared)
	}
}

// leftOut prints the files with the reasons. One the CLI does not know yet
// stays the service's word.
func leftOut(call *handwritten.Call, files []*answer.Value, reasons map[string]string) {
	for _, file := range files {
		why := cmp.Or(reasons[file.Text("reason")], file.Cell("reason"))
		call.Println("  " + strings.TrimPrefix(clean(file.Text("path"))+": "+why, ": "))
	}
}

// kinds are the changes of a pact, what is gone first.
var kinds = []struct{ kind, word string }{{"REMOVED", "removed"}, {"CHANGED", "changed"}, {"ADDED", "new"}}

func pactsOf(said *answer.Value, kind string) (of []*answer.Value) {
	for _, pact := range said.Items("pacts") {
		if pact.Text("change") == kind {
			of = append(of, pact)
		}
	}
	return of
}

// tally adds how many became what: 1 pact removed, 2 new. "" is none.
func tally(so string, n int64, noun, word string) string {
	switch {
	case n == 0:
		return so
	case so == "":
		return plural(n, noun) + " " + word
	}
	return fmt.Sprintf("%s, %d %s", so, n, word)
}

// contractsText says what is known of the contracts, and whether there is more to it.
func contractsText(said *answer.Value) (text string, more bool) {
	pacts := ""
	for _, k := range kinds {
		pacts = tally(pacts, int64(len(pactsOf(said, k.kind))), "pact", k.word)
	}
	states := tally("", said.Int("providerStates.removedTotal"), "provider state", "removed")
	states = tally(states, said.Int("providerStates.addedTotal"), "provider state", "new")
	counts := strings.TrimPrefix(about(pacts, "; ", states), "; ")
	switch said.Text("state") {
	case "NOT_FOLDED":
		return "Nothing is known of the contracts before the request is folded.", false
	case "COMMIT_GONE":
		return "The contracts cannot be compared: the commit of this request, or the one it is compared with, is no longer there.", false
	case "NO_CONTRACTS":
		return "This repository commits no contracts: no pact and no provider state.", false
	case "NOTHING_CHANGED":
		return "No pact and no provider state changed.", false
	case "INCOMPLETE":
		if counts == "" {
			return "No change was found in what could be compared, but not everything could be.", true
		}
		counts = "At least " + counts
	}
	return counts + ".", true
}

// interactionsText is what became of a pact's interactions.
func interactionsText(pact *answer.Value) string {
	before, after := pact.Int("interactionsBefore"), pact.Int("interactionsAfter")
	switch pact.Text("change") {
	case "ADDED":
		return plural(after, "interaction") + ", none before"
	case "REMOVED":
		return plural(before, "interaction") + " before, none now"
	}
	var parts []string
	for _, k := range []struct{ field, word string }{{"Removed", "removed"}, {"Changed", "changed"}, {"Added", "new"}} {
		if n := pact.Int("interactions" + k.field); n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, k.word))
		}
	}
	return fmt.Sprintf("%s before, %d now: %s", plural(before, "interaction"), after, strings.Join(parts, ", "))
}

var noContract = map[string]string{
	"TOO_LARGE":       "it is too large to read",
	"NOT_JSON":        "it is not valid JSON",
	"NOT_A_CONTRACT":  "it reads neither as a pact nor as a list of provider states",
	"TOO_MANY_FILES":  "too many pacts changed to compare them all",
	"TIME":            "there was no time left to compare it",
	"TOO_MANY_STATES": "it has more provider states than are named here",
	"CHANGES_CUT":     "the list of changed files is too long, so pacts may be missing here",
}

func showContracts(call *handwritten.Call, name string, said *answer.Value) {
	call.Println("Contracts that " + name + " changes")
	if !said.At("mergedSha").Null() {
		call.Printf("commit %s\n", said.Cell("mergedSha"))
	}
	text, _ := contractsText(said)
	call.Println(text)
	call.Printf("%s", comparedWith(said))
	if files := said.Items("leftOut"); len(files) > 0 {
		total := said.Int("leftOutTotal")
		call.Printf("\nNot compared, or not in full: %d\n", total)
		leftOut(call, files, noContract)
		unnamed(call, "  ", total-int64(len(files)))
	}
	states := said.At("providerStates")
	if states.Int("removedTotal")+states.Int("addedTotal") > 0 {
		call.Println("\nProvider states of this repository, which the pacts of others ask for by name")
		stateNames(call, states, "removed", "removed")
		stateNames(call, states, "added", "new")
	}
	if len(said.Items("pacts")) > 0 {
		call.Println("\nPacts of this repository: what it asks of others")
	}
	for _, k := range kinds {
		for _, pact := range pactsOf(said, k.kind) {
			call.Printf("%s  %s with %s: %s\n  %s\n", strings.ToUpper(k.word), clean(pact.Text("consumer")), clean(pact.Text("provider")), interactionsText(pact), clean(pact.Text("path")))
			stateNames(call, pact.At("providerStates"), "removed", "provider states no longer asked for")
			stateNames(call, pact.At("providerStates"), "added", "provider states now asked for")
		}
	}
}

// stateNames prints the names one below the other: each is a text of any kind.
func stateNames(call *handwritten.Call, states *answer.Value, field, label string) {
	total := states.Int(field + "Total")
	if total == 0 {
		return
	}
	names := states.Texts(field)
	call.Printf("  %s (%d)\n", label, total)
	for _, name := range names {
		call.Println("    " + clean(name))
	}
	unnamed(call, "    ", total-int64(len(names)))
}

func unnamed(call *handwritten.Call, indent string, n int64) {
	if n > 0 {
		call.Printf("%sand %d more, not named here\n", indent, n)
	}
}
