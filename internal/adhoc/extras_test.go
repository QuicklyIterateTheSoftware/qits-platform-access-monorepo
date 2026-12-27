package adhoc

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDockerOnlyWhenAskedFor(t *testing.T) {
	b := newBench(t, nobody)
	socket := strings.TrimPrefix(b.call.Platform.Env["DOCKER_HOST"], "unix://")
	w := b.workspace(t, "ws-7", "l1")
	if err := w.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	body := func() string { raw, _ := json.Marshal(b.docker.box(w.name).body); return string(raw) }
	note := func() string { return b.docker.file("qits-adhoc-ws-7-home", claudeFolder+"/CLAUDE.md") }
	if strings.Contains(body(), socket) || strings.Contains(body(), "GroupAdd") || strings.Contains(body(), "Devices") || note() != "" {
		t.Error("Docker is there without --docker:", body())
	}

	// A container that runs does not get it.
	w.has.Docker = true
	if err := w.up(t.Context(), b.call, 0); err == nil || !strings.Contains(err.Error(), "runs without --docker") {
		t.Error(err)
	}

	// A new start does, and says so.
	w.away(t.Context())
	again := b.workspace(t, "ws-7", "l2")
	again.has = extras{Docker: true, Kvm: true}
	if err := again.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`{"Source":"` + socket + `","Target":"/var/run/docker.sock","Type":"bind"}`, `"GroupAdd":["` + groupOf(socket) + `","` + groupOf(kvmDevice) + `"]`, `"PathOnHost":"/dev/kvm"`} {
		if !strings.Contains(body(), want) {
			t.Errorf("no %s in %s", want, body())
		}
	}
	if !strings.Contains(note(), "`chmod -R` on it as root changes the mirror's own files too") {
		t.Error("nobody warns of the linked files", note())
	}
	if !strings.Contains(note(), "-v qits-adhoc-ws-7-files:/workspace") {
		t.Errorf("the note is %q", note())
	}
	if script := b.docker.file("qits-adhoc-ws-7-home", claudeFolder+"/"+emulatorName); !strings.HasPrefix(script, "#!/bin/bash") || !strings.Contains(note(), emulatorName) {
		t.Error("nothing says how to start an emulator")
	}
	if !strings.Contains(b.errs.String(), "can use this machine's Docker") {
		t.Error(b.errs)
	}

	// The workspace keeps it, without being asked again.
	again.away(t.Context())
	third := b.workspace(t, "ws-7", "l3")
	if err := third.up(t.Context(), b.call, 0); err != nil || !strings.Contains(body(), socket) || third.about().extras != (extras{Docker: true, Kvm: true}) {
		t.Error(err, body())
	}
}

func TestTheGroupOfNoSocket(t *testing.T) {
	if got := groupOf("/no/such/socket"); got != "0" {
		t.Error(got)
	}
}

func TestWhichWorkspaceAnAgentJoins(t *testing.T) {
	none, docker, kvm := extras{}, extras{Docker: true}, extras{Kvm: true}
	for _, c := range []struct {
		has, asked   extras
		covers, fits bool
	}{
		{none, none, true, true}, {none, docker, false, false}, {none, kvm, false, false},
		{docker, none, true, false}, {docker, docker, true, true}, {docker, kvm, false, false},
		{kvm, none, true, true}, {docker.and(kvm), kvm, true, false}, {docker.and(kvm), docker, true, true},
	} {
		if c.has.covers(c.asked) != c.covers || c.has.fits(c.asked) != c.fits {
			t.Errorf("%+v", c)
		}
	}
	if got := docker.and(kvm).options(); got != "--docker --kvm" {
		t.Error(got)
	}
}

// A note that the person or Claude wrote stays.
func TestAnotherNoteStays(t *testing.T) {
	b := newBench(t, nobody)
	w := b.workspace(t, "ws-7", "l1")
	if err := w.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}
	w.has.Kvm = true
	name := claudeFolder + "/" + noteName
	b.docker.do(func() { b.docker.volumes["qits-adhoc-ws-7-home"][name] = []byte("mine") })
	if err := w.tellOfExtras(t.Context()); err != nil || b.docker.file("qits-adhoc-ws-7-home", name) != "mine" {
		t.Error(err, b.docker.file("qits-adhoc-ws-7-home", name))
	}
}
