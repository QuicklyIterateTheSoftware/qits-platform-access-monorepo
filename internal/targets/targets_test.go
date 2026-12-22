package targets

import (
	"slices"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/commandtest"
)

const (
	id    = "00000000-0000-4000-8000-000000000001"
	path  = "/system/api/targets/" + id
	box   = `{"id":"` + id + `","name":"box","connected":true,"login":{"claude":"PRESENT","kimi":"ABSENT"}}`
	list1 = `[` + box + `]`
	busy  = `{"id":"` + id + `","name":"box","connectionState":"UPGRADING","upgradingFrom":"1","upgradingTo":"2","used":{"workspace":1,"release":2},` +
		`"reservations":{"workspace":2},"maximums":{"workspace":4,"desk":null},"slotsTotal":8,"slots":{"source":"MEMORY","setting":null,"byMemory":8,"reported":9},` +
		`"quarantined":true,"quarantineReason":"bad","lastHealthCheckAt":"x","lastHealthCheckOk":false,"memory":{"reportedAt":"now","memoryMaxBytes":2147483648,"nodeMemoryReserveBytes":1048576},` +
		`"releaseMemory":{"total":8000,"used":4000,"free":4000},"capabilities":{"b.c":true,"docker":true,"kvm":false,"os":"linux"},"runnerImage":"r:1",` +
		`"maintenance":{"active":true,"kind":"SCHEDULED","until":"later","reason":"disk","startedBy":"me","leases":"DRAIN"},` +
		`"maintenanceWindow":{"startsAt":"2027-01-01T00:00:00Z","leases":"END","setBy":"me"},` +
		`"maintenanceSchedules":[{"id":"s1","days":["MONDAY","TUESDAY"],"start":"22:00","end":"04:00","zone":"UTC","nextStartsAt":"2026-12-28T22:00:00Z","reason":"r"}]}`
)

func run(s *testkit.Services, args string) commandtest.Outcome {
	return commandtest.Run(Commands(), s.Env(), "", strings.Fields("targets "+args)...)
}

// Each line sends exactly these requests.
func TestRequests(t *testing.T) {
	named := "GET /system/api/targets"
	for line, want := range map[string][]string{
		"show --target box -o json":                                           {named, "GET " + path},
		"show --target " + id:                                                 {"GET " + path},
		"rotate-token --target " + id:                                         {"POST " + path + "/registration-token"},
		"greenlight --target " + id:                                           {"POST " + path + "/greenlight"},
		"healthcheck --target " + id:                                          {"POST " + path + "/healthcheck"},
		"login-check --target " + id:                                          {"POST " + path + "/login-check"},
		"recalculate --target " + id:                                          {"POST " + path + "/slots/recalculate"},
		"delete --target " + id:                                               {"DELETE " + path},
		"leases --type release":                                               {"GET /system/api/leases?slotType=release"},
		"leases --target box":                                                 {named, "GET /system/api/leases?targetId=" + id},
		"create --name b --slots 3":                                           {`POST /system/api/targets {"name":"b","slots":3}`},
		"reset-mirror --target " + id + " --mirror GIT":                       {`POST ` + path + `/node-mirror/reset {"mirror":"git"}`},
		"runner-image set --target " + id + " --image r:1":                    {`PUT ` + path + `/runner-image {"runnerImage":"r:1"}`},
		"runner-image clear --target " + id:                                   {`DELETE ` + path + `/runner-image`},
		"maintenance end --target " + id:                                      {`DELETE ` + path + `/maintenance`},
		"maintenance start --target " + id:                                    {`POST ` + path + `/maintenance {}`},
		"maintenance schedule list --target " + id:                            {`GET ` + path + `/maintenance/schedules`},
		"maintenance schedule remove --target " + id + " --schedule s1":       {`DELETE ` + path + `/maintenance/schedules/s1`},
		"docker logs --lease " + id + " --tail 5":                             {`GET /system/api/leases/` + id + `/logs?tail=5`},
		"docker logs --target box c":                                          {`GET /system/api/targets/box/docker/containers/c/logs`},
		"docker exec --target box c -- sh -c a,b":                             {`POST /system/api/targets/box/docker/containers/c/exec {"argv":["sh","-c","a,b"]}`},
		"docker gc images --target box --keep a,b":                            {`POST /system/api/targets/box/docker/gc/images {"dryRun":true,"keep":["a,b"],"keepPrefixes":[]}`},
		"docker gc volumes --target box --no-dry-run --min-age P1D":           {`POST /system/api/targets/box/docker/gc/volumes {"dryRun":false,"minAge":"P1D"}`},
		"docker gc build-cache --target box --dry-run --keep-storage-bytes 0": {`POST /system/api/targets/box/docker/gc/build-cache {"dryRun":true,"keepStorageBytes":0}`},
		"maintenance start --target " + id + " --starts-at 2027-01-01T10:00:00+02:00 --until 1h30m --end-leases": {
			`POST ` + path + `/maintenance {"leases":"END","startsAt":"2027-01-01T08:00:00Z","until":"2027-01-01T09:30:00Z"}`},
		"maintenance schedule add --target " + id + " --days mon,TUESDAY,MON --start 9:05 --end 10:00 --zone UTC": {
			`POST ` + path + `/maintenance/schedules {"days":["MONDAY","TUESDAY"],"end":"10:00","start":"09:05","zone":"UTC"}`},
		"update --target " + id + " --max-desk none --max-workspace 3 --slots 0 --git-mirror ON --image-mirror off --release-memory none --node-memory-reserve NONE --host-cleanup own": {
			`PATCH ` + path + ` {"gitMirror":true,"hostCleanup":"OWN","imageMirror":false,"maximums":{"desk":null,"workspace":3},"nodeMemoryReserve":null,"releaseMemory":null,"slots":0}`},
		"update --target " + id + " --description=": {`PATCH ` + path + ` {"description":""}`},
	} {
		s := testkit.NewServices(t, named, list1)
		run(s, line)
		if got := s.Asked(); !slices.Equal(got, want) {
			t.Errorf("%s:\n got %q\nwant %q", line, got, want)
		}
	}
}

// Used wrongly: nothing is sent, and the message says why.
func TestRefusals(t *testing.T) {
	on := " --target " + id
	for line, want := range map[string]string{
		"update" + on:                            "Nothing to change: give --reserved-workspace, ",
		"update" + on + " --slots 1025":          "--slots must be a whole number from 0 to 1024, or `none`, not '1025'.",
		"update" + on + " --max-workspace x":     "--max-workspace must be",
		"update" + on + " --release-memory=-1":   "--release-memory must be",
		"update" + on + " --git-mirror x":        "--git-mirror must be on, off, true or false, not 'x'.",
		"update" + on + " --host-cleanup x":      "--host-cleanup must be OWN or NODE, not 'x'.",
		"maintenance start" + on + " --until x":  "--until must be an instant",
		"maintenance start" + on + " --until 0m": "--until must be a duration longer than zero",
		"maintenance schedule add" + on + " --days x --start 1:00 --end 2:00 --zone UTC": "--days takes MON",
		"maintenance schedule add" + on + " --start 25:00 --end 2:00 --zone UTC":         "--start must be a time of day",
		"docker logs" + on:                        "Name the container",
		"docker logs x":                           "Give --target",
		"docker logs --lease x":                   "Name the lease by its id",
		"docker logs --lease " + id + " x":        "--lease reads its own container",
		"docker exec" + on + " x":                 "Name the command to run, after --",
		"docker gc images" + on + " --min-age 6h": "--min-age must be an ISO-8601 duration",
		"sign-in --code 1":                        "--code needs --sign-in",
		"sign-in --sign-in 1":                     "--sign-in needs --target",
		"sign-in --harness x":                     "--harness must be claude or kimi",
		"sign-in" + on + " --timeout x":           "--timeout 'x' is not a duration",
		"sign-in" + on + " --timeout 0s":          "--timeout must be longer than nothing",
	} {
		s := testkit.NewServices(t)
		if got := run(s, line); got.Exit != 2 || !strings.HasPrefix(got.Err, want) || got.Out != "" || len(s.Asked()) > 0 {
			t.Errorf("%s: %+v", line, got)
		}
	}
	s := testkit.NewServices(t, "GET /system/api/targets", list1)
	if got := run(s, "show --target nobody"); got.Exit != 2 || got.Err != "No target named 'nobody'." {
		t.Error(got)
	}
}

// The token is on stdout only: in the install line, or with -o json in the
// service's answer.
func TestTheTokenIsPrintedOnce(t *testing.T) {
	answer := `{"target":{"id":"` + id + `","name":"box"},"registrationToken":"SECRET","installLine":"curl SECRET | sh"}`
	s := testkit.NewServices(t, "POST /system/api/targets", answer, "POST "+path+"/registration-token", answer)
	for _, line := range []string{"create --name box", "rotate-token --target " + id} {
		if got := run(s, line); got.Exit != 0 || got.Out != "curl SECRET | sh\n" || strings.Contains(got.Err, "SECRET") ||
			!strings.HasPrefix(got.Err, "Install line for target box ("+id+"): shown only this once.") {
			t.Errorf("%+v", got)
		}
		if got := run(s, line+" -o json"); strings.Count(got.Out, "SECRET") != 2 || got.Err != "" {
			t.Errorf("%+v", got)
		}
	}
	without := strings.Replace(answer, "curl SECRET | sh", "", 1)
	s = testkit.NewServices(t, "POST /system/api/targets", without)
	if got := run(s, "create --name box"); got.Exit != 1 || got.Out != "" || strings.Contains(got.Err, "SECRET") {
		t.Errorf("%+v", got)
	}
	for _, c := range Commands() {
		if name := c.Command.Command; (name == "targets create" || name == "targets rotate-token") && c.NoMCP == "" {
			t.Error("the MCP server offers", name)
		}
	}
}

func TestTables(t *testing.T) {
	time.Local = time.UTC
	lease := `{"id":"l1","slotType":"RELEASE","ownerApp":"qits-release","ownerRef":"r","state":"QUEUED","releaseMemory":500,"resolvers":["1.1.1.1"],"resolversStale":true}`
	s := testkit.NewServices(t,
		"GET /system/api/targets", `[`+busy+`,{"name":"old","connected":false,"maintenanceSchedules":[{"nextStartsAt":"2026-12-28T22:00:00Z"}],"maintenanceWindow":{"startsAt":"2026-12-27T00:00:00Z"}}]`,
		"GET /system/api/targets/capacity", `{"queued":3}`,
		"GET "+path, busy, "PATCH "+path, busy, "POST "+path+"/greenlight", busy, "POST "+path+"/slots/recalculate", busy,
		"POST "+path+"/healthcheck", `202 {"requestId":"r"}`, "DELETE "+path, "204 ",
		"GET /system/api/leases", `[`+lease+`,{"resolvers":[]},{}]`,
		"GET /system/api/work-volumes", `[{"ownerApp":"a","workKey":"k","targetId":"`+id+`","volumeName":"v"},{"targetId":"other"}]`,
		"POST "+path+"/maintenance", busy, "DELETE "+path+"/maintenance", busy,
		"GET "+path+"/maintenance/schedules", `[{"id":"s1","days":["MONDAY"],"start":"22:00"},{}]`,
		"POST "+path+"/maintenance/schedules", `{"id":"s1","start":"22:00","end":"04:00","zone":"UTC","nextStartsAt":"n"}`,
		"PUT "+path+"/runner-image", busy, "DELETE "+path+"/runner-image", box,
	)
	on := " --target " + id
	for line, wants := range map[string][]string{
		"list": {"upgrading", "ws 1/2≤4, desk 0/0, total 3/8", "4000/8000 MB", "b.c, docker", "scheduled until later (disk)",
			"from 2026-12-27 00:00:00 UTC", "3 release leases wait in the queue"},
		"show" + on: {"upgrading from 1 to 2 (finishes its leases first)", "8 (memory; setting -, by memory 8, reported 9)", "yes: bad", "x (failed)",
			"limit 2.0 GiB, reported now", "1.0 MiB", "offered 8000 MB, leased 4000 MB, free 4000 MB", "3 release leases wait for release memory on any target",
			"yes, scheduled, until later, leases drain, set by me: disk", "from 2027-01-01 00:00:00 UTC, until ended, leases end, set by me",
			"Mon,Tue 22:00-04:00 UTC, next 2026-12-28 22:00:00 UTC: r (s1)", "capability b.c"},
		"recalculate" + on:                    {"slots total"},
		"update" + on + " --release-memory 5": {"Target box: ws 1/2≤4", "Release memory: 4000/8000 MB."},
		"greenlight" + on:                     {"is still quarantined"},
		"healthcheck" + on:                    {"Queued a health check on target " + id},
		"delete" + on:                         {"Deleted target " + id},
		"leases":                              {"500 MB", "1.1.1.1 !", "default", "qits-release/r"},
		"work-volumes list":                   {"box", "other"},
		"maintenance start" + on:              {"is in maintenance, until `qits targets maintenance end`", "running leases are ended"},
		"maintenance end" + on:                {"A scheduled window still holds it, until later."},
		"maintenance schedule list" + on:      {"Mon", "every day"},
		"maintenance schedule add" + on + " --start 22:00 --end 04:00 --zone UTC": {"Added the maintenance schedule s1", "every day 22:00-04:00 UTC, next n"},
		"runner-image set" + on + " --image r:1":                                  {"is pinned to its own runner image", "r:1"},
		"runner-image clear" + on:                                                 {"follows the service pin"},
	} {
		got := run(s, line)
		for _, want := range wants {
			if got.Exit != 0 || !strings.Contains(got.Out, want) {
				t.Errorf("%s: no %q in %+v", line, want, got)
			}
		}
	}
	if got := run(s, "delete"+on+" -o json"); got.Out != "" || got.Exit != 0 {
		t.Error(got)
	}
	// The queue is an extra: without it the table still shows.
	s = testkit.NewServices(t, "GET /system/api/targets", `[`+busy+`]`)
	if got := run(s, "list"); got.Exit != 0 || !strings.Contains(got.Err, "The release queue cannot be read") {
		t.Error(got)
	}
}

func TestDocker(t *testing.T) {
	on := "/system/api/targets/box/docker"
	volumes := `[{"Name":"a","Driver":"local"},{"Name":"b"}]`
	s := testkit.NewServices(t,
		"GET "+on+"/containers/c/logs", "one\x1b[31m\ntwo\n",
		"POST "+on+"/containers/c/exec", `{"stdout":"out\n","stderr":"err","exitCode":3,"truncated":true}`,
		"POST "+on+"/containers/c/exec", `{"stdout":"","exitCode":137}`,
		"GET "+on+"/volumes", volumes,
		"GET "+on+"/volume-sizes", `{"truncated":true,"volumes":[{"name":"a","sizeBytes":1234567,"links":2}]}`,
		"GET "+on+"/volume-sizes", `{"volumes":[{"name":"a","sizeBytes":1234567,"links":2}]}`,
		"GET "+on+"/volume-sizes", `403 {}`,
		"POST "+on+"/gc/images", `{"dryRun":true,"scope":"NODE","examined":4,"removed":[{"id":"i","reason":"DANGLING","sizeBytes":1048576}],"kept":[{"reason":"PINNED"},{"reason":"PINNED"}],"failed":[{"id":"x","error":"no"}]}`,
		"POST "+on+"/gc/images", `{"dryRun":false,"bytesReclaimed":5}`,
		"POST "+on+"/gc/volumes", `{"removedByReason":{"OLD":7}}`,
		"POST "+on+"/gc/build-cache", `{"host":{"reclaimedBytes":2097152,"detail":"d"},"builders":[{"container":"b","error":"gone"}]}`,
	)
	docker := func(line string) commandtest.Outcome { return run(s, "docker "+line) }
	if got := docker("logs --target box c"); got.Out != "one\x1b[31m\ntwo\n" {
		t.Errorf("a pipe gets every byte: %+v", got)
	}
	commandtest.Width = 80
	if got := docker("logs --target box c"); got.Out != "one\ntwo\n" {
		t.Errorf("a terminal obeys the log: %+v", got)
	}
	commandtest.Width = 0
	if got := docker("exec --target box c -- false"); got.Exit != 3 || got.Out != "out\n" || got.Err != "err\nstdout or stderr was cut off at 1 MiB.\n" {
		t.Errorf("%+v", got)
	}
	if got := docker("exec --target box c -- false"); got.Exit != 0 {
		t.Errorf("a shell's code is not repeated: %+v", got)
	}
	if got := docker("volumes --target box --size -o json"); !strings.Contains(got.Out, `"sizeBytes" : 1234567`) || !strings.Contains(got.Out, `"links" : null`) ||
		!strings.Contains(got.Err, "shows null.") {
		t.Errorf("%+v", got)
	}
	if got := docker("volumes --target box --size"); !strings.Contains(got.Out, "1.235MB") {
		t.Errorf("%+v", got)
	}
	if got := docker("volumes --target box --size"); got.Exit != 0 || strings.Contains(got.Out, "SIZE") || !strings.Contains(got.Err, "Sizes unavailable: your roles") {
		t.Errorf("%+v", got)
	}
	for line, wants := range map[string][]string{
		"gc images --target box":      {"dry run: yes", "examined: 4", "kept     PINNED", "2", "failed: x: no", "would reclaim: 1.0 MiB"},
		"gc volumes --target box":     {"removed  OLD     7"},
		"gc build-cache --target box": {"host   2.0 MiB", "failed: gone"},
	} {
		got := docker(line)
		for _, want := range wants {
			if !strings.Contains(got.Out, want) {
				t.Errorf("%s: no %q in %+v", line, want, got)
			}
		}
	}
	if got := docker("gc images --target box --no-dry-run"); !strings.Contains(got.Out, "dry run: no\n") || !strings.Contains(got.Out, "reclaimed: 5 B") {
		t.Errorf("%+v", got)
	}
	for bytes, want := range map[int64]string{0: "0B", 999: "999B", 2000: "2kB", 5e18: "5EB"} {
		if got := decimal(bytes); got != want {
			t.Error(bytes, got)
		}
	}
}
