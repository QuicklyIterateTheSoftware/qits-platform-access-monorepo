package nodes

import (
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
)

const (
	window     = "/nodes/api/nodes/laptop/maintenance"
	workspace  = `{"id":"1","consumer":"dev-qits-workspaces","reference":"workspace 17","memoryMb":2048}`
	build      = `{"id":"2","consumer":"dev-qits-release","reference":null,"memoryMb":512}`
	start      = "nodes maintenance start --node laptop --containers stop"
	pausesSaid = "Workspaces and agents there pause until the maintenance ends, and then go on by themselves. Commands that run in them at that time are lost."
)

// windowsOf is an answer with one window by hand that stops containers.
func windowsOf(holds, running, stopped string) string {
	maintenance := "null"
	if holds == "true" {
		maintenance = `{"since":"2026-01-01T00:00:00Z","until":null,"reason":"kernel","containers":"stop"}`
	}
	return `200 {"node":{"id":"7","target":"laptop"},"holds":` + holds + `,"maintenance":` + maintenance + `,"nextStartsAt":null,` +
		`"window":{"startsAt":"2026-01-02T00:00:00Z","until":null,"reason":"kernel","containers":"stop","setBy":"alice","holds":` + holds + `},` +
		`"schedules":[],"running":[` + running + `],"stopped":[` + stopped + `]}`
}

func TestMaintenanceNamesItsContainers(t *testing.T) {
	w := clitest.New(t, Commands, "GET "+window, windowsOf("false", workspace+","+build, ""), "GET "+window, windowsOf("true", "", workspace), "GET "+window, windowsOf("false", workspace, ""))
	out, _, exit := w.Run("", "nodes maintenance show --node laptop")
	for _, line := range []string{
		"window.reason           kernel\n", "window.containers       stop\n",
		"running                 dev-qits-workspaces, workspace 17 (2048 MiB)\n                        dev-qits-release (512 MiB)\nstopped                 -\n",
		"\nWhen the planned window starts, it stops the containers that run there then.\n",
	} {
		if exit != 0 || !strings.Contains(out, line) {
			t.Errorf("exit %d: no %q in\n%s", exit, line, out)
		}
	}
	w.Want("", "nodes maintenance show --node laptop", 0, "running                 -\nstopped                 dev-qits-workspaces, workspace 17 (2048 MiB)\n", "!planned window")
	w.Want("", "nodes maintenance show --node laptop -o json", 0, `"consumer" : "dev-qits-workspaces"`, "!planned window")
	if show := Commands[2]; !show.Reads || Commands[3].Reads {
		t.Error("a read-only MCP connection has show, and no start")
	}
}

func TestAStopAsksFirst(t *testing.T) {
	get, put := "GET "+window, "PUT "+window
	w := clitest.New(t, Commands,
		get, windowsOf("false", workspace, ""), put, windowsOf("true", "", workspace),
		get, windowsOf("false", build, ""),
		get, windowsOf("false", "", ""),
		get, windowsOf("false", build, ""), put, windowsOf("false", build, ""),
		get, `404 {"message":"no such node"}`,
		put, windowsOf("true", "", build),
		put, windowsOf("true", "", ""))
	w.Now = func() time.Time { return time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC) }

	asked := w.Want("yes\n", start+" --reason kernel", 0, "This stops on laptop:\n  dev-qits-workspaces, workspace 17 (2048 MiB)\n"+pausesSaid+"\nType yes to go on: ", "stopped                 dev-qits-workspaces")
	if len(asked) != 2 || asked[1] != put+` {"containers":"stop","reason":"kernel"}` {
		t.Error(asked)
	}
	// Without a yes, which is also a script or an agent, nothing is sent. A build does not pause.
	if asked = w.Want("no\n", start, 1, "  dev-qits-release (512 MiB)\nType yes", "Nothing was sent. Without a terminal, pass --yes.", "!"+pausesSaid); len(asked) != 1 {
		t.Error(asked)
	}
	if asked = w.Want("", start, 1, "No container runs on laptop now.\nType yes", "!"+pausesSaid); len(asked) != 1 {
		t.Error(asked)
	}
	// What runs when a planned one starts is not known yet.
	asked = w.Want("YES\n", start+" --starts-at 2h", 0, "These containers run on laptop now, and would be stopped:\n  dev-qits-release (512 MiB)\n"+
		"The window stops whatever runs there when it starts.\n"+pausesSaid+"\nType yes", "When the planned window starts, it stops")
	if len(asked) != 2 || asked[1] != put+` {"containers":"stop","startsAt":"2h"}` {
		t.Error(asked)
	}
	if asked = w.Want("yes\n", start, 1, "no such node", "!Type yes"); len(asked) != 1 {
		t.Error(asked)
	}
	if asked = w.Want("yes\n", "nodes maintenance start --containers stop", 2, "--node"); len(asked) > 0 {
		t.Error(asked)
	}
	if asked = w.Want("", start+" --yes", 0, "!Type yes"); len(asked) != 1 || asked[0] != put+` {"containers":"stop"}` {
		t.Error(asked)
	}
	if asked = w.Want("", "nodes maintenance start --node laptop --until 2h", 0, "!Type yes"); len(asked) != 1 || asked[0] != put+` {"until":"2h"}` {
		t.Error(asked)
	}
}

func TestAStartInThePastIsRefused(t *testing.T) {
	put := "PUT " + window
	w := clitest.New(t, Commands, put, windowsOf("true", "", ""), put, windowsOf("false", "", ""), put, `400 {"message":"startsAt is a time"}`)
	w.Now = func() time.Time { return time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC) }
	const line = "nodes maintenance start --node laptop --starts-at "
	for _, past := range []string{"2026-01-01T11:58:59Z", "2026-01-01T12:30:00+01:00", "2026-01-01T09:00Z", "2026-01-01t09:00:00z", "2026-01-01t12:30+01:00"} {
		if asked := w.Want("", line+past, 2, "--starts-at "+past+" is in the past. Leave it out to start now. Nothing was sent."); len(asked) > 0 {
			t.Error(asked)
		}
	}
	// A script takes the time of now, and is a moment late.
	w.Want("", line+"2026-01-01T11:59:30Z", 0)
	w.Want("", line+"2026-01-01T12:30:00Z", 0)
	// The service says what it does not take.
	w.Want("", line+"tomorrow", 1, "startsAt is a time")
}

func TestAScheduleThatStopsAsksFirst(t *testing.T) {
	get, post := "GET "+window, "POST "+window+"/schedules"
	const added = `201 {"id":"3","days":["saturday"],"start":"22:00","end":"06:00","zone":"Europe/Berlin","containers":"stop","reason":null,"holds":false,"endedAt":null,"nextStartsAt":"2026-01-03T21:00:00Z","createdBy":"alice"}`
	w := clitest.New(t, Commands,
		get, windowsOf("false", build, ""), post, added,
		get, windowsOf("false", workspace, ""),
		get, windowsOf("false", "", ""),
		post, added, post, added)
	w.Now = func() time.Time { return time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC) } // a Thursday
	const add = "nodes maintenance schedule add --node laptop --containers stop"
	const later = "The window stops whatever runs there each time it starts.\n" + pausesSaid + "\nType yes to go on: "

	asked := w.Want("yes\n", add+" --days sat,SUNDAY --start 22:00 --end 06:00 --zone Europe/Berlin", 0,
		"These containers run on laptop now, and would be stopped:\n  dev-qits-release (512 MiB)\n"+
			"The first time is from Sat 2026-01-03 22:00 to Sun 2026-01-04 06:00 (Europe/Berlin). "+later, "nextStartsAt  2026-01-03")
	if len(asked) != 2 || asked[1] != post+` {"containers":"stop","days":["SAT","SUNDAY"],"end":"06:00","start":"22:00","zone":"Europe/Berlin"}` {
		t.Error(asked)
	}
	// 12:00 in UTC is 13:00 there, on a night that began on Wednesday.
	if asked = w.Want("", add+" --days WED --start 14:00 --end 13:30 --zone Europe/Berlin", 1, "This stops on laptop:\n  dev-qits-workspaces, workspace 17 (2048 MiB)\n"+
		"Its hours include now: it stops them AT ONCE, until Thu 2026-01-01 13:30 (Europe/Berlin). "+later, "pass --yes"); len(asked) != 1 {
		t.Error(asked)
	}
	// What this program cannot read, the service may take: so it asks here too.
	if asked = w.Want("", add+" --start 22:00 --end 06:00 --zone Mars/Base", 1, "No container runs on laptop now.\n"+later, "!The first time"); len(asked) != 1 {
		t.Error(asked)
	}
	if asked = w.Want("yes\n", add+" --start 22:00 --end 06:00", 2, "--zone"); len(asked) > 0 {
		t.Error(asked)
	}
	if asked = w.Want("", add+" --yes --start 22:00 --end 06:00 --zone UTC", 0, "!Type yes"); len(asked) != 1 {
		t.Error(asked)
	}
	if asked = w.Want("", "nodes maintenance schedule add --node laptop --start 22:00 --end 06:00 --zone UTC", 0, "!Type yes"); len(asked) != 1 {
		t.Error(asked)
	}
}

func TestTheFirstTimeOfASchedule(t *testing.T) {
	at := func(text string) time.Time {
		out, err := time.Parse(time.RFC3339, text)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	for _, c := range []struct{ days, start, end, zone, now, from, until string }{
		{"", "03:00", "04:00", "UTC", "2026-01-01T04:00:00Z", "2026-01-02T03:00:00Z", "2026-01-02T04:00:00Z"}, // its end is no part of it
		{"", "03:00", "04:00", "UTC", "2026-01-01T03:00:00Z", "2026-01-01T03:00:00Z", "2026-01-01T04:00:00Z"},
		{"THU", "0:00", "0:00", "UTC", "2026-01-01T23:59:59Z", "2026-01-01T00:00:00Z", "2026-01-02T00:00:00Z"}, // a whole day
		{"THU", "00:00", "00:00", "UTC", "2026-01-02T00:00:00Z", "2026-01-08T00:00:00Z", "2026-01-09T00:00:00Z"},
		{"SUN", "02:30", "04:00", "Europe/Berlin", "2026-03-28T12:00:00Z", "2026-03-29T01:00:00Z", "2026-03-29T02:00:00Z"}, // the clocks leave 02:30 out
	} {
		var days []string
		if c.days != "" {
			days = []string{c.days}
		}
		from, until, ok := first(days, c.start, c.end, c.zone, at(c.now))
		if !ok || !from.Equal(at(c.from)) || !until.Equal(at(c.until)) {
			t.Errorf("%v: %v %v %v", c, from.UTC(), until.UTC(), ok)
		}
	}
}
