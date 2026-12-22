//go:build javacli

// These tests run the Java CLI beside this one:
//
//	QITS_JAVA_CLI=~/.local/bin/qits go test -tags javacli ./cmd/qits
package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

type outcome struct {
	out, err string
	exit     int
}

func program(path, home, service string, env ...string) func(stdin string, args ...string) outcome {
	return func(stdin string, args ...string) outcome {
		command := exec.Command(path, args...)
		command.Env = append([]string{"HOME=" + home, "XDG_CONFIG_HOME=" + home, "QITS_AUTO_UPDATE=off",
			"QITS_NETWORK_ACCESS_PROXY=off", "QITS_ORCHESTRATOR_URL=" + service, "QITS_DNS_URL=" + service}, env...)
		command.Stdin = strings.NewReader(stdin)
		var out, errs strings.Builder
		command.Stdout, command.Stderr = &out, &errs
		_ = command.Run()
		return outcome{out.String(), errs.String(), command.ProcessState.ExitCode()}
	}
}

// orchestrator serves the real spec with its commands.
func orchestrator(t *testing.T, answer http.HandlerFunc) string {
	spec, err := os.ReadFile("../../internal/index/testdata/orchestrator.yml")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/orchestrator/q/openapi":
			w.Write(spec)
		case "/dns/api/records":
			fmt.Fprint(w, `[]`)
		default:
			answer(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func binaries(t *testing.T) (java, goBinary string) {
	java = os.Getenv("QITS_JAVA_CLI")
	if java == "" {
		t.Fatal("set QITS_JAVA_CLI to the Java binary")
	}
	goBinary = filepath.Join(t.TempDir(), "qits")
	if out, err := exec.Command("go", "build", "-o", goBinary, ".").CombinedOutput(); err != nil {
		t.Fatalf("%s %v", out, err)
	}
	return java, goBinary
}

// Both programs refresh one session at the same time, again and again: every
// token is spent once.
func TestJavaAndGoRefreshTogether(t *testing.T) {
	javaCLI, goCLI := binaries(t)
	idp := testkit.NewIdp(t)
	idp.Lives = 31 // expires within the margin of 30 s after a second
	home := testkit.SignIn(t, idp.URL+"/idp", -time.Minute, time.Hour)
	service := orchestrator(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `[]`) })
	if first := program(goCLI, home, service)("", "orchestrator", "processes", "-o", "json"); first.exit != 0 {
		t.Fatal(first)
	}
	var wait sync.WaitGroup
	for range 4 {
		for _, path := range []string{javaCLI, goCLI} {
			run := program(path, home, service)
			wait.Go(func() {
				for range 10 {
					if got := run("", "orchestrator", "processes", "-o", "json"); got.exit != 0 || got.out != "[ ]\n" {
						t.Errorf("%s: %v", path, got)
					}
					time.Sleep(300 * time.Millisecond)
				}
			})
		}
	}
	wait.Wait()
	refreshes, replays := idp.Counts()
	t.Logf("%d refreshes, %d replays", refreshes, replays)
	if refreshes < 3 || replays != 0 {
		t.Errorf("%d refreshes, %d replays", refreshes, replays)
	}
}

// The same command line gives the same request, stdout, message and exit code.
func TestJavaAndGoDoTheSame(t *testing.T) {
	javaCLI, goCLI := binaries(t)
	status, body, asked := 200, "", ""
	service := orchestrator(t, func(w http.ResponseWriter, r *http.Request) {
		asked = r.Method + " " + r.RequestURI
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	})
	home := testkit.SignIn(t, "https://idp.qits.example.org/idp", time.Hour, time.Hour)
	signedOut, over := t.TempDir(), testkit.SignIn(t, "https://idp.qits.example.org/idp", -time.Hour, -time.Minute)
	for _, c := range []struct {
		home, line string
		status     int
		body       string
		env        []string
	}{
		{home, "orchestrator processes -o json", 200, `[{"kind":"gc","steps":[{"id":"a","dependsOn":[]},{"id":"b","dependsOn":["a","c"]}],"x":{},"n":1.5,"t":"ü \" <a>\n","z":null,"ok":true}]`, nil},
		{home, "orchestrator -o json runs --kind a/b --limit 3", 200, `[[1,[2]],[]]`, nil},
		{home, "orchestrator runs --kind=gc -ojson", 404, `{"message":"no technical process of kind 'gc'"}`, nil},
		{home, "orchestrator runs --kind gc -o json", 500, `<html>`, nil},
		{home, "orchestrator runs --kind gc -o json", 403, `{"errors":[{"field":"a","message":"b"}]}`, nil},
		{home, "orchestrator runs --kind gc -o json", 401, ``, nil},
		{home, "orchestrator processes -o json", 200, `<html>`, nil},
		{home, "orchestrator processes -o xml", 200, `[]`, nil},
		{home, "orchestrator runs", 200, `[]`, nil},
		{home, "orchestrator runs --kind", 200, `[]`, nil},
		{home, "orchestrator runs --kind --limit 3", 200, `[]`, nil},
		{home, "orchestrator runs --kind x --limit abc", 200, `[]`, nil},
		{home, "orchestrator runs --kind x --limit 3 extra", 200, `[]`, nil},
		{home, "orchestrator runs --kind x --kind y", 200, `[]`, nil},
		{home, "orchestrator runs --kind x --nope --blah", 200, `[]`, nil},
		{home, "orchestrator", 200, `[]`, nil},
		{signedOut, "orchestrator processes", 200, `[]`, nil},
		{over, "orchestrator processes", 200, `[]`, nil},
		{signedOut, "orchestrator processes", 200, `[]`, []string{"QITS_PLATFORM=true", "QITS_DOMAIN=example.org"}},
		{signedOut, "orchestrator processes -o json", 401, ``, []string{"QITS_TOKEN=x", "QITS_DOMAIN=example.org"}},
		{signedOut, "orchestrator processes", 200, `[]`, []string{"QITS_TOKEN_FILE=/nope", "QITS_DOMAIN=example.org"}},
	} {
		status, body = c.status, c.body
		var got [2]outcome
		var requests [2]string
		// The index comes first, from a call that works.
		for i, path := range []string{javaCLI, goCLI} {
			run := program(path, c.home, service, c.env...)
			if i == 1 {
				cache := t.TempDir()
				status, body = 200, `[]`
				if warm := program(path, home, service, "XDG_CACHE_HOME="+cache)("", "orchestrator", "processes"); warm.exit != 0 {
					t.Fatal(warm)
				}
				status, body = c.status, c.body
				run = program(path, c.home, service, append(c.env, "XDG_CACHE_HOME="+cache)...)
			}
			asked = ""
			got[i] = run("", strings.Fields(c.line)...)
			requests[i] = asked
			got[i].err, _, _ = strings.Cut(got[i].err, "\nUsage: ") // help is laid out anew
		}
		if got[0] != got[1] || requests[0] != requests[1] {
			t.Errorf("%s (%d)\njava %+v %s\n  go %+v %s", c.line, c.status, got[0], requests[0], got[1], requests[1])
		}
	}
}

// An installed Java CLI updates to the Go file, and that one to a newer one.
func TestJavaUpdatesToGo(t *testing.T) {
	java := os.Getenv("QITS_JAVA_CLI")
	if java == "" {
		t.Fatal("set QITS_JAVA_CLI to the Java binary")
	}
	one, two := build(t, "2099.1.1"), build(t, "2099.1.2")
	registry := testkit.NewRegistry(t, "2099.1.1", read(t, one))
	w := install(t, java, registry)
	if out := w.run("update"); !strings.HasSuffix(out, " to 2099.1.1.\n") || w.run("-V") != "2099.1.1\n" {
		t.Fatal(out)
	}
	w.alone(t)
	registry.Set(func(r *testkit.Release) { r.Latest, r.File = "2099.1.2", read(t, two) })
	if out := w.run("update"); out != "Updated qits from 2099.1.1 to 2099.1.2.\n" || w.run("-V") != "2099.1.2\n" {
		t.Fatal(out)
	}
	w.alone(t)

	// Both share the hour and the failure.
	other := install(t, java, registry)
	command := func(program string) string {
		out, _ := other.command(program, "nope").CombinedOutput()
		return string(out)
	}
	os.WriteFile(filepath.Join(other.home, "qits", "update.json"),
		[]byte(fmt.Sprintf(`{"checkedAt":%q,"failure":"it failed"}`, time.Now().UTC().Format(time.RFC3339Nano))), 0o600)
	registry.Calls()
	if out := command(other.installed); !strings.HasPrefix(out, "it failed\n") {
		t.Error(out)
	}
	javaState := other.state()
	if out := command(w.installed); strings.Contains(out, "it failed") {
		t.Error(out)
	}
	time.Sleep(time.Second)
	if calls := registry.Calls(); len(calls) > 0 || other.state() != javaState {
		t.Error(calls, other.state(), javaState)
	}
}
