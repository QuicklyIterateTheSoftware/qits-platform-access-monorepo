package nodes

import (
	"cmp"
	"slices"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
)

const cleanupRuns = " /nodes/api/nodes/box/cleanup/runs"

// Only --no-dry-run asks for a removal: without it the request says dryRun true (nodes-109). A time that
// is not given is not sent, and the service takes 1h.
func TestACleanUpOfANodeIsADryRun(t *testing.T) {
	w := clitest.New(t, Commands, "POST"+cleanupRuns, `{"state":"done","things":[],"problem":null}`, "GET"+cleanupRuns, `{"runs":[]}`)
	w.Shipped = true
	for line, want := range map[string]string{
		"run --node box":                              "POST" + cleanupRuns + ` {"dryRun":true}`,
		"run --node box -o json":                      "POST" + cleanupRuns + ` {"dryRun":true}`,
		"run --node box --dry-run":                    "POST" + cleanupRuns + ` {"dryRun":true}`,
		"run --node box --unused-for 10m":             "POST" + cleanupRuns + ` {"dryRun":true,"unusedFor":"10m"}`,
		"run --node box --no-dry-run":                 "POST" + cleanupRuns + ` {"dryRun":false}`,
		"run --node box --unused-for 2h --no-dry-run": "POST" + cleanupRuns + ` {"dryRun":false,"unusedFor":"2h"}`,
		"runs --node box":                             "GET" + cleanupRuns,
	} {
		if asked := w.Want("", "nodes cleanups "+line, 0); !slices.Equal(asked, []string{want}) {
			t.Errorf("%s: %q, want %q", line, asked, want)
		}
	}
	for _, line := range []string{"run", "run --no-dry-run", "run --node box --dry-run --no-dry-run", "runs"} {
		if asked := w.Want("", "nodes cleanups "+line, 2); len(asked) > 0 {
			t.Error(line, asked)
		}
	}
}

// Two answers without a row: the agent has not looked yet, and a run that ended because the disk is full.
func TestACleanUpOfANodeWithoutRows(t *testing.T) {
	const full = "the disk of the node is completely full: free a few MB by hand, then ask again"
	w := clitest.New(t, Commands, "POST"+cleanupRuns, `{"state":"asked","lookedAt":null,"things":[],"problem":null}`,
		"POST"+cleanupRuns, `{"state":"asked","lookedAt":null,"things":[],"problem":null}`,
		"POST"+cleanupRuns, `{"state":"stopped","lookedAt":null,"things":[],"problem":"`+full+`"}`)
	w.Shipped = true
	w.Want("", "nodes cleanups run --node box", 0, "Nothing to show.")
	w.Want("", "nodes cleanups run --node box -o json", 0, `"state" : "asked"`, `"lookedAt" : null`)
	w.Want("", "nodes cleanups run --node box --no-dry-run", 0, full)
}

// The service answers after 20 seconds at most, also while the agent still looks.
func TestTheCleanUpOfANodeIsWaitedFor(t *testing.T) {
	shipped, err := index.Shipped()
	if err != nil {
		t.Fatal(err)
	}
	commands, _ := index.Commands(shipped.Services, index.Index{})
	i := slices.IndexFunc(commands, func(c index.Command) bool { return c.Command == "nodes cleanups run" })
	if i < 0 {
		t.Fatal("no such command")
	}
	if waits := cmp.Or(commands[i].Timeout(), platform.AnswerTimeout); waits < 25*time.Second {
		t.Error("it waits only", waits)
	}
}
