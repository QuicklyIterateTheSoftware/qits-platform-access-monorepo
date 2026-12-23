package targets

import (
	"slices"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/commandtest"
)

const (
	id    = "00000000-0000-4000-8000-000000000001"
	path  = "/system/api/targets/box"
	box   = `{"id":"` + id + `","name":"box","connected":true,"login":{"claude":"PRESENT","kimi":"ABSENT"}}`
	list1 = `[` + box + `]`
)

func run(s *testkit.Services, args string) commandtest.Outcome {
	return commandtest.Run(Commands(), s.Env(), "", strings.Fields("targets "+args)...)
}

// Each line sends exactly these requests. The service finds a target by its name.
func TestRequests(t *testing.T) {
	for line, want := range map[string]string{
		"rotate-token --target box":               `POST ` + path + `/registration-token`,
		"rotate-token --target box --slots 3":     `POST ` + path + `/registration-token {"slots":3}`,
		"create --name b --slots 3":               `POST /system/api/targets {"name":"b","slots":3}`,
		"docker logs --lease " + id + " --tail 5": `GET /system/api/leases/` + id + `/logs?tail=5`,
		"docker logs --target box c":              `GET ` + path + `/docker/containers/c/logs`,
		"docker exec --target box c -- sh -c a,b": `POST ` + path + `/docker/containers/c/exec {"argv":["sh","-c","a,b"]}`,
		"docker volumes --target box":             `GET ` + path + `/docker/volumes`,
		"update --target box --max-desk none --max-workspace 3 --slots 0 --git-mirror ON --image-mirror off --release-memory none --node-memory-reserve NONE --host-cleanup own": `PATCH ` + path +
			` {"gitMirror":true,"hostCleanup":"OWN","imageMirror":false,"maximums":{"desk":null,"workspace":3},"nodeMemoryReserve":null,"releaseMemory":null,"slots":0}`,
		"update --target box --name build-box":      `PATCH ` + path + ` {"name":"build-box"}`,
		"update --target " + id + " --description=": `PATCH /system/api/targets/` + id + ` {"description":""}`,
	} {
		s := testkit.NewServices(t)
		run(s, line)
		if got := s.Asked(); !slices.Equal(got, []string{want}) {
			t.Errorf("%s:\n got %q\nwant %q", line, got, want)
		}
	}
}

// Used wrongly: nothing is sent, and the message says why.
func TestRefusals(t *testing.T) {
	on := " --target " + id
	for line, want := range map[string]string{
		"update" + on:                          "Nothing to change: give --name, --reserved-workspace, ",
		"update" + on + " --slots 1025":        "--slots must be a whole number from 0 to 1024, or `none`, not '1025'.",
		"update" + on + " --max-workspace x":   "--max-workspace must be",
		"update" + on + " --release-memory=-1": "--release-memory must be",
		"update" + on + " --git-mirror x":      "--git-mirror must be on, off, true or false, not 'x'.",
		"update" + on + " --host-cleanup x":    "--host-cleanup must be OWN or NODE, not 'x'.",
		"docker logs" + on:                     "Name the container",
		"docker logs x":                        "Give --target",
		"docker logs --lease x":                "Name the lease by its id",
		"docker logs --lease " + id + " x":     "--lease reads its own container",
		"docker exec" + on + " x":              "Name the command to run, after --",
		"sign-in --code 1":                     "--code needs --sign-in",
		"sign-in --sign-in 1":                  "--sign-in needs --target",
		"sign-in --harness x":                  "--harness must be claude or kimi",
		"sign-in" + on + " --timeout x":        "--timeout 'x' is not a duration",
		"sign-in" + on + " --timeout 0s":       "--timeout must be longer than nothing",
	} {
		s := testkit.NewServices(t)
		if got := run(s, line); got.Exit != 2 || !strings.HasPrefix(got.Err, want) || got.Out != "" || len(s.Asked()) > 0 {
			t.Errorf("%s: %+v", line, got)
		}
	}
}

// The token is on stdout only: in the install line, or with -o json in the
// service's answer.
func TestTheTokenIsPrintedOnce(t *testing.T) {
	answer := `{"target":{"id":"` + id + `","name":"box"},"registrationToken":"SECRET","installLine":"curl SECRET | sh"}`
	s := testkit.NewServices(t, "POST /system/api/targets", answer, "POST "+path+"/registration-token", answer)
	for _, line := range []string{"create --name box", "rotate-token --target box"} {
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

func TestUpdateSaysWhatIsSet(t *testing.T) {
	set := `{"name":"box","description":"d","used":{"workspace":1,"release":2},"reservations":{"workspace":2},"maximums":{"workspace":4,"desk":null},` +
		`"slotsTotal":8,"releaseMemory":{"total":8000,"used":4000}}`
	s := testkit.NewServices(t, "PATCH "+path, set, "PATCH "+path, set, "PATCH "+path, `{"name":"box"}`)
	for _, c := range [][2]string{
		{"--slots 8", "Target box: ws 1/2≤4, desk 0/0, total 3/8, d.\n"},
		{"--release-memory 5", "Target box: ws 1/2≤4, desk 0/0, total 3/8, d.\nRelease memory: 4000/8000 MB.\n"},
		{"--release-memory none", "Target box: ws 0/0, desk 0/0, total 0/0, -.\nRelease memory: -.\n"},
	} {
		if got := run(s, "update --target box "+c[0]); got.Exit != 0 || got.Out != c[1] {
			t.Errorf("%s: %+v", c[0], got)
		}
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
	for bytes, want := range map[int64]string{0: "0B", 999: "999B", 2000: "2kB", 5e18: "5EB"} {
		if got := decimal(bytes); got != want {
			t.Error(bytes, got)
		}
	}
}
