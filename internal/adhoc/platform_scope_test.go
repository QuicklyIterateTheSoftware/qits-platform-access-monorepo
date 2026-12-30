package adhoc

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-integrations-golib/workspacefill"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// secondPlatform makes a second bench for another platform on the same machine
// (sharing Docker and the host filesystem), with either the same state folder
// or a separate one.
func secondPlatform(t *testing.T, a *bench, sameState bool) *bench {
	t.Helper()
	b := &bench{cloud: newCloud(t), docker: a.docker, home: a.home, errs: &bytes.Buffer{}}
	if !sameState {
		b.home = t.TempDir()
	}
	b.inside = newInside(t, b.cloud, func(command string, s *websocket.Conn) { nobody(b, command, s) })
	env := b.cloud.env(b.home)
	env["DOCKER_HOST"] = a.call.Platform.Env["DOCKER_HOST"]
	env["PATH"] = a.call.Platform.Env["PATH"]
	env["QITS_ARTIFACTS_URL"] = "https://registry-b.test"
	b.cloud.spec["image"] = "registry-b.test/qits/workspace:1"
	a.docker.do(func() { a.docker.images["registry-b.test/qits/workspace:1"] = true })
	b.call = &handwritten.Call{Out: io.Discard, Err: b.errs, Platform: &platform.Platform{Env: env, Err: io.Discard}}
	if !sameState {
		b.signIn(t, "one", time.Hour)
	}
	return b
}

// seedLegacy creates a pre-change legacy workspace ws-7 on b (no platform/workspace
// in ws-7.json, no platform label on container or volume).
func seedLegacy(t *testing.T, b *bench, id, lease, filler, ended string, running bool) (statePath, dirPath string) {
	t.Helper()
	s, err := storeOf(b.call.Platform.Env)
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(string(s), "workspaces")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	rec := map[string]any{
		"lease": lease,
		"uid":   1000,
		"gid":   0,
	}
	if filler != "" {
		rec["filler"] = filler
		rec["filled"] = true
	}
	if ended != "" {
		rec["ended"] = ended
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	statePath = filepath.Join(folder, id+".json")
	if err := os.WriteFile(statePath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	dirPath = workspacefill.Directory(id)
	if filler != "" {
		if err := os.MkdirAll(b.host(dirPath+"/base/qits"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(b.host(dirPath+"/base/qits/work"), []byte("legacy-work"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	boxName := prefix + id
	filesVol, homeVol := boxName+"-files", boxName+"-home"
	b.docker.do(func() {
		b.docker.volumes[filesVol] = map[string][]byte{"/workspace/work": []byte("legacy-work")}
		b.docker.volumes[homeVol] = map[string][]byte{}
		if filler != "" {
			b.docker.named[filesVol] = dirPath
		}
		if running {
			img := filler
			if img == "" {
				img = testImage
			}
			b.docker.boxes[boxName] = &box{
				running: true,
				ip:      "172.17.0.9",
				body: map[string]any{
					"Image": img,
					"Env": []any{
						"QITS_WORKSPACE_DAEMON_API_TOKEN=local-token",
						"QITS_WORKSPACE_DAEMON_API_BASE_PATH=/workspaces/container/7/",
					},
					"Labels": map[string]any{
						labelWorkspace: id,
						labelLease:     lease,
					},
					"HostConfig": map[string]any{
						"Memory":     float64(4 << 30),
						"MemorySwap": float64(5 << 30),
						"Mounts": []any{
							map[string]any{"Type": "volume", "Source": filesVol, "Target": workspaceFolder},
							map[string]any{"Type": "volume", "Source": homeVol, "Target": claudeHome},
						},
					},
				},
			}
		}
	})
	return statePath, dirPath
}

func TestPlatformIDCanonicalization(t *testing.T) {
	idA, err := platformID(&platform.Platform{Env: platform.Env{"QITS_WORKSPACES_URL": "HTTPS://Workspaces.Alpha.Test:8443/prefix/"}})
	if err != nil {
		t.Fatal(err)
	}
	idA2, err := platformID(&platform.Platform{Env: platform.Env{"QITS_WORKSPACES_URL": "https://workspaces.alpha.test:8443/prefix"}})
	if err != nil {
		t.Fatal(err)
	}
	idB, err := platformID(&platform.Platform{Env: platform.Env{"QITS_WORKSPACES_URL": "https://workspaces.beta.test:8443/prefix"}})
	if err != nil {
		t.Fatal(err)
	}
	if idA != "https://workspaces.alpha.test:8443/prefix" || idA != idA2 {
		t.Fatalf("canonical mismatch: %q vs %q", idA, idA2)
	}
	if scopedKey("ws-7", idA) != scopedKey("ws-7", idA2) {
		t.Fatal("same platform gave different scoped keys")
	}
	if scopedKey("ws-7", idA) == scopedKey("ws-7", idB) {
		t.Fatal("different platforms gave the same scoped key")
	}
	if len(scopedKey("ws-7", idA)) != len("ws-7-")+12 {
		t.Fatalf("unexpected scoped key shape: %q", scopedKey("ws-7", idA))
	}
}

// AC1, AC2, AC3: Two platforms with the same workspace label (ws-7) do not
// collide on containers, volumes, directories or state files, in either the
// same state folder or separate state folders. Removing one platform's last
// agent deletes only its own resources and leaves the other's intact.
func TestTwoPlatformsSameLabelIsolatedAndRemovedSafely(t *testing.T) {
	for _, sameState := range []bool{true, false} {
		name := "separate-state"
		if sameState {
			name = "same-state"
		}
		t.Run(name, func(t *testing.T) {
			a := newBench(t, nobody)
			a.moved(t)
			b := secondPlatform(t, a, sameState)

			wa := a.workspace(t, "ws-7", "lease-a")
			wb := b.workspace(t, "ws-7", "lease-b")
			if wa.key == wb.key || wa.name == wb.name || wa.dir() == wb.dir() || wa.filesVolume() == wb.filesVolume() || wa.homeVolume() == wb.homeVolume() {
				t.Fatalf("collision between platforms: a=%+v b=%+v", wa, wb)
			}

			if err := wa.up(t.Context(), a.call, 0); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(a.host(wa.dir()+"/base/qits/work-a"), []byte("alpha"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := wb.up(t.Context(), b.call, 0); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(b.host(wb.dir()+"/base/qits/work-b"), []byte("beta"), 0o600); err != nil {
				t.Fatal(err)
			}

			// Both containers, volumes, directories and state records coexist.
			if boxA, boxB := a.docker.box(wa.name), b.docker.box(wb.name); boxA == nil || !boxA.running || boxB == nil || !boxB.running {
				t.Fatalf("both containers should run: a=%v b=%v", boxA, boxB)
			}
			if recA, recB := wa.about(), wb.about(); recA.Platform != wa.platform || recA.Workspace != "ws-7" || recB.Platform != wb.platform || recB.Workspace != "ws-7" {
				t.Fatalf("kept records: a=%+v b=%+v", recA, recB)
			}

			// Remove the last agent of ws-7 on platform B.
			b.cloud.do(func() {
				b.cloud.agents["id-b"] = &placed{ID: "id-b", Name: "agent-b", Project: "qits", Workspace: "ws-7", Lease: "lease-b", Running: true}
			})
			b.line(map[string]any{"agent": "agent-b", "force": true})
			if err := removeAgent(t.Context(), b.call); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(b.errs.String(), "with the container and its files on this machine.") {
				t.Errorf("expected local-deletion message, got: %s", b.errs.String())
			}

			// AC2: Platform B's container, both volumes, directory and state record are gone.
			if !b.nothingOf(wb) || b.has(wb.dir()) {
				t.Fatalf("platform B workspace not fully cleaned: dir=%v box=%v lease=%q", b.has(wb.dir()), b.docker.box(wb.name), wb.about().Lease)
			}

			// AC1: Platform A's container, both volumes, directory, files and state record are untouched.
			if boxA := a.docker.box(wa.name); boxA == nil || !boxA.running {
				t.Fatalf("platform A container was touched: %v", boxA)
			}
			if !a.has(wa.dir() + "/base/qits/work-a") {
				t.Fatal("platform A files were deleted")
			}
			a.docker.do(func() {
				if a.docker.volumes[wa.filesVolume()] == nil || a.docker.volumes[wa.homeVolume()] == nil {
					t.Fatal("platform A volumes were deleted")
				}
			})
			if wa.about().Lease != "lease-a" {
				t.Fatalf("platform A record changed: %+v", wa.about())
			}
		})
	}
}

// AC1: Removing an agent on platform B whose ws-7 was never on this machine
// leaves platform A's ws-7 (scoped or legacy) untouched and omits the local
// deletion phrase.
func TestRemoveRemoteWorkspaceOnPlatformBKeepsPlatformA(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		label := "scoped-on-a"
		if legacy {
			label = "legacy-on-a"
		}
		t.Run(label, func(t *testing.T) {
			a := newBench(t, nobody)
			a.moved(t)
			b := secondPlatform(t, a, true)

			var checkStillThere func()
			if legacy {
				statePath, dirPath := seedLegacy(t, a, "ws-7", "lease-a", "", "its last agent is stopped", false)
				_ = dirPath
				checkStillThere = func() {
					t.Helper()
					if _, err := os.Stat(statePath); err != nil {
						t.Fatalf("legacy state deleted: %v", err)
					}
					if a.docker.file(prefix+"ws-7-files", "/workspace/work") != "legacy-work" {
						t.Fatal("legacy volume deleted")
					}
				}
			} else {
				wa := a.workspace(t, "ws-7", "lease-a")
				if err := wa.up(t.Context(), a.call, 0); err != nil {
					t.Fatal(err)
				}
				checkStillThere = func() {
					t.Helper()
					if !a.has(wa.dir()+"/base/qits") || a.docker.box(wa.name) == nil || wa.about().Lease != "lease-a" {
						t.Fatal("platform A scoped workspace was touched")
					}
				}
			}

			// Platform B has a stopped ws-7 that ran on another machine (no local files for B).
			b.cloud.do(func() {
				b.cloud.agents["id-b"] = &placed{ID: "id-b", Name: "agent-b", Project: "qits", Workspace: "ws-7", Lease: "", Running: false}
			})
			b.line(map[string]any{"agent": "agent-b", "force": true})
			if err := removeAgent(t.Context(), b.call); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(b.errs.String(), "with the container and its files on this machine") {
				t.Errorf("should not claim local deletion: %s", b.errs.String())
			}
			if !strings.Contains(b.errs.String(), "agent-b was the last agent of workspace ws-7: both are removed.") {
				t.Errorf("unexpected message: %s", b.errs.String())
			}
			checkStillThere()
		})
	}
}

// AC1 & AC3: clearRemoved only queries leases belonging to the active platform
// and never deletes another platform's workspace.
func TestClearRemovedFiltersByPlatform(t *testing.T) {
	a := newBench(t, nobody)
	b := secondPlatform(t, a, true)

	wa := filled(t, a, "ws-7", "lease-a")
	wb := filled(t, b, "ws-7", "lease-b")

	// Track which leaseIds platform B is asked about.
	var askedB []string
	b.cloud.do(func() {
		b.cloud.claimant = wb.lease.claimant
		b.cloud.removed = map[string]string{"lease-b": "ws-7", "lease-a": "ws-7"}
		b.cloud.first = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == "/workspaces/api/adhoc/leases/removed" {
				raw, _ := io.ReadAll(r.Body)
				r.Body = io.NopCloser(bytes.NewReader(raw))
				var body struct {
					LeaseIDs []string `json:"leaseIds"`
				}
				_ = json.Unmarshal(raw, &body)
				askedB = append(askedB, body.LeaseIDs...)
			}
			return false
		}
	})

	b.line(nil)
	if err := listAgents(t.Context(), b.call); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(askedB, "lease-a") || !slices.Contains(askedB, "lease-b") {
		t.Fatalf("platform B asked about wrong leases: %v", askedB)
	}
	if !b.nothingOf(wb) {
		t.Fatal("platform B workspace was not deleted")
	}
	a.keeps(t, wa)
	if !strings.Contains(b.errs.String(), "Workspace ws-7 was removed, so its container and its files on this machine are deleted.") {
		t.Errorf("unexpected output: %s", b.errs.String())
	}
}

// AC4: Legacy workspaces created before this change keep working across
// restore, stop, hold, update, and remove (both running and stopped).
func TestLegacyWorkspaceLifecycle(t *testing.T) {
	t.Run("running restore, hold, update, stop, and remove", func(t *testing.T) {
		a := newBench(t, nobody)
		a.moved(t)
		statePath, dirPath := seedLegacy(t, a, "ws-7", "l1", testImage, "", true)
		a.cloud.do(func() {
			a.cloud.leases["l1"] = stateRunning
			a.cloud.agents["id-1"] = &placed{ID: "id-1", Name: "one", Project: "qits", Workspace: "ws-7", Lease: "l1", Running: true}
		})

		// workspaceOf discovers the legacy record.
		w := a.workspace(t, "ws-7", "l1")
		if w.key != "ws-7" || w.name != prefix+"ws-7" || w.dir() != dirPath {
			t.Fatalf("did not discover legacy workspace: key=%q name=%q dir=%q", w.key, w.name, w.dir())
		}
		if here, err := w.here(t.Context()); err != nil || !here {
			t.Fatalf("here=%v err=%v", here, err)
		}
		// up reuses the running legacy container without restarting.
		started := a.docker.started
		if err := w.up(t.Context(), a.call, 0); err != nil || a.docker.started != started {
			t.Fatalf("expected running container reuse: err=%v started=%d->%d", err, started, a.docker.started)
		}

		// hold watches the legacy container.
		ctx, cancel := context.WithCancel(t.Context())
		gone := holds(t, ctx, w)
		eventually(t, "legacy hold reports", func() bool { return a.cloud.state("l1") == stateRunning })
		cancel()
		<-gone

		// update/exchange replaces the container on the same legacy key and stamps platform/workspace.
		a.cloud.do(func() { a.cloud.leases["l2"] = "QUEUED" })
		w.replaces(a.call, service{a.call.Platform})
		if err := w.exchange(t.Context(), "id-1", "l2"); err != nil {
			t.Fatal(err)
		}
		if box := a.docker.box(prefix + "ws-7"); box == nil || !box.running || box.body["Labels"].(map[string]any)[labelPlatform] != w.platform {
			t.Fatalf("updated legacy container missing platform label: %+v", box)
		}
		if rec := w.about(); rec.Lease != "l2" || rec.Platform != w.platform || rec.Workspace != "ws-7" {
			t.Fatalf("legacy record not upgraded: %+v", rec)
		}

		// stop ends the container and keeps files.
		a.cloud.do(func() { a.cloud.agents["id-1"].Lease = "l2" })
		a.line(map[string]any{"agent": "one"})
		if err := stopAgent(t.Context(), a.call); err != nil {
			t.Fatal(err)
		}
		if a.docker.box(prefix+"ws-7") != nil || !a.has(dirPath+"/base/qits/work") {
			t.Fatal("stop should remove container and keep files")
		}

		// remove deletes the legacy container, volumes, directory and state file.
		a.line(map[string]any{"agent": "one", "force": true})
		if err := removeAgent(t.Context(), a.call); err != nil {
			t.Fatal(err)
		}
		if a.has(dirPath) || len(a.docker.volumes) != 0 {
			t.Fatalf("legacy workspace not fully deleted: dir=%v vols=%v", a.has(dirPath), a.docker.volumes)
		}
		if _, err := os.Stat(statePath); !os.IsNotExist(err) {
			t.Fatalf("legacy state file still exists: %v", err)
		}
	})

	t.Run("stopped unstamped legacy restore and remove", func(t *testing.T) {
		a := newBench(t, nobody)
		a.moved(t)
		statePath, dirPath := seedLegacy(t, a, "ws-7", "l1", testImage, "its last agent is stopped", false)

		// Restoring with a new lease l2 adopts legacy ws-7 and reuses its directory without refilling.
		a.docker.do(func() { delete(a.docker.boxes, mirrorBox) })
		w := a.workspace(t, "ws-7", "l2")
		if w.key != "ws-7" {
			t.Fatalf("expected legacy key, got %q", w.key)
		}
		if err := w.up(t.Context(), a.call, 0); err != nil {
			t.Fatal(err)
		}
		if !a.has(dirPath + "/base/qits/work") {
			t.Fatal("legacy work lost on restore")
		}
		if rec := w.about(); rec.Platform != w.platform || rec.Workspace != "ws-7" {
			t.Fatalf("expected upgraded record, got %+v", rec)
		}
		_ = statePath
	})

	t.Run("stopped unstamped legacy remove with empty lease uses removedOf confirmation", func(t *testing.T) {
		a := newBench(t, nobody)
		a.moved(t)
		statePath, dirPath := seedLegacy(t, a, "ws-7", "l1", testImage, "its last agent is stopped", false)

		// Claimant must exist and match cloud.claimant for removedOf confirmation.
		s, err := storeOf(a.call.Platform.Env)
		if err != nil {
			t.Fatal(err)
		}
		claimant, err := claimantOf(string(s))
		if err != nil {
			t.Fatal(err)
		}
		a.cloud.do(func() {
			a.cloud.claimant = claimant
			a.cloud.removed = map[string]string{"l1": "ws-7"}
			a.cloud.agents["id-1"] = &placed{ID: "id-1", Name: "one", Project: "qits", Workspace: "ws-7", Lease: "", Running: false}
		})
		a.line(map[string]any{"agent": "one", "force": true})
		if err := removeAgent(t.Context(), a.call); err != nil {
			t.Fatal(err)
		}
		if a.has(dirPath) || len(a.docker.volumes) != 0 {
			t.Fatalf("confirmed legacy workspace not deleted: dir=%v vols=%v", a.has(dirPath), a.docker.volumes)
		}
		if _, err := os.Stat(statePath); !os.IsNotExist(err) {
			t.Fatalf("legacy state file still exists: %v", err)
		}
	})

	t.Run("separate state folder never adopts unlabeled legacy volume", func(t *testing.T) {
		a := newBench(t, nobody)
		a.moved(t)
		seedLegacy(t, a, "ws-7", "l1", testImage, "its last agent is stopped", false)
		b := secondPlatform(t, a, false)

		wb := b.workspace(t, "ws-7", "")
		if wb.key == "ws-7" {
			t.Fatalf("platform B must not adopt legacy key across state folders: %q", wb.key)
		}
		if here, err := wb.here(t.Context()); err != nil || here {
			t.Fatalf("platform B must not see platform A's unlabeled legacy volume: here=%v err=%v", here, err)
		}
	})
}

// AC5: Failed creation (admin refused, container create failure) or unguarded
// clearOf("") never deletes a legacy or scoped workspace of another platform.
func TestFailedCreationAndGuardsNeverDeleteOtherPlatform(t *testing.T) {
	t.Run("clearOf rejects empty lease wildcard", func(t *testing.T) {
		a := newBench(t, nobody)
		wa := filled(t, a, "ws-7", "l1")
		if cleared, err := wa.clearOf(t.Context(), "", 0); err != nil || cleared {
			t.Fatalf("clearOf empty lease should be a no-op: cleared=%v err=%v", cleared, err)
		}
		a.keeps(t, wa)
	})

	t.Run("forget on failed new never touches legacy or scoped workspace of platform A", func(t *testing.T) {
		for _, mode := range []string{"admin-refused", "create-fails"} {
			t.Run(mode, func(t *testing.T) {
				a := newBench(t, nobody)
				a.moved(t)
				// Seed BOTH a stopped unstamped legacy ws-7 (with empty Filler!) AND a scoped ws-7 on platform A.
				legState, _ := seedLegacy(t, a, "ws-7", "leg-a", "", "its last agent is stopped", false)
				wa := a.workspace(t, "ws-7", "lease-a")
				// workspaceOf saw legacy ws-7.json (empty Filler, Ended != ""), so make a scoped workspace explicitly for A too.
				waScoped, err := workspaceScoped(a.call.Platform, wa.engine, store(filepath.Join(a.home, "state", "qits", "adhoc")), "ws-7", "lease-a-scoped")
				if err != nil {
					t.Fatal(err)
				}
				a.cloud.do(func() { a.cloud.leases["lease-a-scoped"] = "QUEUED" })
				if err := waScoped.up(t.Context(), a.call, 0); err != nil {
					t.Fatal(err)
				}

				b := secondPlatform(t, a, true)
				newPerson(t, b)
				switch mode {
				case "admin-refused":
					b.cloud.do(func() { b.cloud.before = true })
					b.line(map[string]any{"name": "adhoc-b", "project": "qits", "admin": true})
				case "create-fails":
					b.docker.do(func() { b.docker.refuse["POST /containers/"+b.boxName("ws-7")+"/start"] = "boom" })
					b.line(map[string]any{"name": "adhoc-b", "project": "qits"})
				}
				if err := start(t.Context(), b.call); err == nil {
					t.Fatal("expected start failure")
				}

				// Legacy ws-7 untouched.
				if _, err := os.Stat(legState); err != nil {
					t.Fatalf("legacy state file deleted: %v", err)
				}
				if a.docker.file(prefix+"ws-7-files", "/workspace/work") != "legacy-work" {
					t.Fatal("legacy volume deleted")
				}
				// Scoped ws-7 of platform A untouched.
				if a.docker.box(waScoped.name) == nil || !a.has(waScoped.dir()+"/base/qits") || waScoped.about().Lease != "lease-a-scoped" {
					t.Fatal("platform A scoped workspace was touched")
				}
				// Platform B's own failed agent was forgotten and local state cleaned up.
				if !has(b.cloud.calls, "DELETE /workspaces/api/adhoc/agents/") {
					t.Fatalf("expected forget to delete agent on platform B, calls=%v", b.cloud.calls)
				}
				if len(b.cloud.agents) != 0 {
					t.Fatalf("platform B agent left behind: %v", b.cloud.agents)
				}
				if wb := b.workspace(t, "ws-7", ""); wb.key != "ws-7" && wb.about().Lease != "" {
					t.Fatalf("platform B failed record left behind: %+v", wb.about())
				}
				if b.has(workspacefill.Directory(b.wsKey("ws-7"))) {
					t.Fatal("platform B failed directory left behind")
				}
			})
		}
	})

	t.Run("belt-and-suspenders container and volume platform guards", func(t *testing.T) {
		a := newBench(t, nobody)
		a.moved(t)
		b := secondPlatform(t, a, false)

		// Put a container at legacy name qits-adhoc-ws-7 belonging to platform A
		// (via labelPlatform AND via registry image), and a files volume labeled for A.
		wa := a.workspace(t, "ws-7", "l-a")
		seedLegacy(t, a, "ws-7", "l-a", testImage, "", true)
		a.docker.do(func() {
			a.docker.boxes[prefix+"ws-7"].body["Labels"].(map[string]any)[labelPlatform] = wa.platform
			a.docker.volLabels[prefix+"ws-7-files"] = map[string]string{labelWorkspace: "ws-7", labelPlatform: wa.platform}
		})

		// Force a workspace handle for platform B pointing at the legacy key ws-7.
		sB, err := storeOf(b.call.Platform.Env)
		if err != nil {
			t.Fatal(err)
		}
		eB, err := engineOf(t.Context(), b.call.Platform.Env)
		if err != nil {
			t.Fatal(err)
		}
		wb, err := workspaceWithKey(b.call.Platform, eB, sB, "ws-7", "l-b", "ws-7")
		if err != nil {
			t.Fatal(err)
		}
		b.cloud.do(func() { b.cloud.leases["l-b"] = "QUEUED" })

		// upLocked refuses to touch platform A's container.
		if err := wb.up(t.Context(), b.call, 0); err == nil || !strings.Contains(err.Error(), "belongs to another platform") {
			t.Fatalf("expected platform mismatch error from up, got: %v", err)
		}
		// away does not stop/remove platform A's container.
		wb.away(t.Context())
		if box := a.docker.box(prefix + "ws-7"); box == nil || !box.running {
			t.Fatal("away touched platform A's container")
		}
		// clearLocked does not stop/remove platform A's container, volumes or directory,
		// and reports cleared=false so callers do not claim local files were deleted.
		if cleared, err := wb.clearLocked(t.Context()); err != nil || cleared {
			t.Fatalf("clearLocked with foreign container: cleared=%v err=%v", cleared, err)
		}
		if box := a.docker.box(prefix + "ws-7"); box == nil || !box.running {
			t.Fatal("clearLocked touched platform A's container")
		}
		if !a.has(workspacefill.Directory("ws-7") + "/base/qits/work") {
			t.Fatal("clearLocked deleted platform A's directory")
		}

		// Also verify legacy container WITHOUT labelPlatform is protected by registry check.
		a.docker.do(func() {
			delete(a.docker.boxes[prefix+"ws-7"].body["Labels"].(map[string]any), labelPlatform)
		})
		if err := wb.up(t.Context(), b.call, 0); err == nil || !strings.Contains(err.Error(), "belongs to another platform") {
			t.Fatalf("expected registry mismatch error from up, got: %v", err)
		}
		wb.away(t.Context())
		if box := a.docker.box(prefix + "ws-7"); box == nil || !box.running {
			t.Fatal("away touched legacy container of another registry")
		}

		// Volume labeled for platform A is protected when container is absent.
		a.docker.do(func() { delete(a.docker.boxes, prefix+"ws-7") })
		if cleared, err := wb.clearLocked(t.Context()); err != nil || cleared {
			t.Fatalf("clearLocked with foreign volume: cleared=%v err=%v", cleared, err)
		}
		a.docker.do(func() {
			if a.docker.volumes[prefix+"ws-7-files"] == nil {
				t.Fatal("clearLocked deleted platform A's volume")
			}
		})
		if !a.has(workspacefill.Directory("ws-7") + "/base/qits/work") {
			t.Fatal("clearLocked deleted directory of platform A's volume")
		}
	})
}

// AC1 via F3 Delete (farewell): deleting the last agent of ws-7 on platform B
// clears platform B's workspace and leaves platform A's ws-7 intact.
func TestFarewellClearOwnedLeavesOtherPlatformUntouched(t *testing.T) {
	a := newBench(t, nobody)
	a.moved(t)
	b := secondPlatform(t, a, true)

	wa := a.workspace(t, "ws-7", "lease-a")
	if err := wa.up(t.Context(), a.call, 0); err != nil {
		t.Fatal(err)
	}
	wb := b.workspace(t, "ws-7", "lease-b")
	if err := wb.up(t.Context(), b.call, 0); err != nil {
		t.Fatal(err)
	}

	// Simulate farewell's clearOwned on a legacy handle whose record belongs to A.
	sB, _ := storeOf(b.call.Platform.Env)
	eB, _ := engineOf(t.Context(), b.call.Platform.Env)
	seedLegacy(t, a, "ws-9", "lease-a9", testImage, "", true)
	a.docker.do(func() {
		a.docker.boxes[prefix+"ws-9"].body["Labels"].(map[string]any)[labelPlatform] = wa.platform
	})
	wLegA := a.workspace(t, "ws-9", "lease-a9")
	_ = wLegA.keep(wLegA.about()) // stamps Platform: wa.platform on ws-9.json
	wLegB, err := workspaceWithKey(b.call.Platform, eB, sB, "ws-9", "lease-b9", "ws-9")
	if err != nil {
		t.Fatal(err)
	}
	if cleared, err := wLegB.clearOwned(t.Context()); err != nil || cleared {
		t.Fatalf("clearOwned should refuse foreign legacy record: cleared=%v err=%v", cleared, err)
	}
	if a.docker.box(prefix+"ws-9") == nil {
		t.Fatal("foreign legacy container deleted")
	}

	// Now clearOwned on wb deletes only wb, leaving wa intact.
	if cleared, err := wb.clearOwned(t.Context()); err != nil || !cleared {
		t.Fatalf("wb.clearOwned: cleared=%v err=%v", cleared, err)
	}
	if !b.nothingOf(wb) || b.has(wb.dir()) {
		t.Fatal("wb not deleted")
	}
	if a.docker.box(wa.name) == nil || !a.has(wa.dir()+"/base/qits") {
		t.Fatal("wa touched")
	}
}

// End-to-end restore tests for legacy records without Platform and with empty
// Ended (reboot and errAgain): when Filler is from this platform's registry,
// restore reuses the legacy ws-7 directory and fills nothing.
func TestLegacyRestoreAfterRebootAndErrAgain(t *testing.T) {
	t.Run("reboot with empty ended reuses legacy directory without filling", func(t *testing.T) {
		a := newBench(t, echo)
		a.moved(t)
		statePath, dirPath := seedLegacy(t, a, "ws-7", "l1", testImage, "", false)
		// Remove the git mirror so any accidental attempt to fill a new directory fails loudly.
		a.docker.do(func() { delete(a.docker.boxes, mirrorBox) })

		a.cloud.do(func() {
			a.cloud.leases["l1"] = stateEnded
			a.cloud.agents["id-1"] = &placed{ID: "id-1", Name: "one", Project: "qits", Workspace: "ws-7", Lease: "", Running: false, Session: "old-session"}
		})

		p := newPerson(t, a)
		a.line(map[string]any{"agent": "one"})
		done := make(chan error, 1)
		go func() { done <- restore(t.Context(), a.call) }()
		eventually(t, "restored legacy agent", func() bool { return p.sees("ready-command-id-1") })
		a.docker.do(func() {
			if box := a.docker.boxes[prefix+"ws-7"]; box == nil || !box.running {
				t.Fatalf("expected running legacy container qits-adhoc-ws-7, got: %+v", box)
			}
			if box := a.docker.boxes[a.boxName("ws-7")]; box != nil {
				t.Fatalf("unexpected scoped container created: %+v", box)
			}
		})
		p.types("Q")
		if err := result(t, done); err != nil {
			t.Fatal(err)
		}

		// Legacy directory and work were reused; no scoped directory or fill container ran.
		if !a.has(dirPath + "/base/qits/work") {
			t.Fatal("legacy work missing after reboot restore")
		}
		if a.has(workspacefill.Directory(a.wsKey("ws-7"))) {
			t.Fatal("unexpected scoped directory created during legacy reboot restore")
		}
		a.docker.do(func() {
			for _, h := range a.docker.helped {
				if strings.HasSuffix(h, "-fill") {
					t.Fatalf("unexpected fill container ran: %v", a.docker.helped)
				}
			}
		})
		raw, err := os.ReadFile(statePath)
		if err != nil {
			t.Fatal(err)
		}
		var rec kept
		if err := json.Unmarshal(raw, &rec); err != nil {
			t.Fatal(err)
		}
		plat, _ := platformID(a.call.Platform)
		if rec.Platform != plat || rec.Workspace != "ws-7" || rec.Lease == "" || rec.Lease == "l1" {
			t.Fatalf("legacy record not upgraded to new lease: %+v", rec)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(statePath), a.wsKey("ws-7")+".json")); !os.IsNotExist(err) {
			t.Fatalf("unexpected scoped state file created: %v", err)
		}
	})

	t.Run("errAgain with empty ended reuses legacy directory without filling", func(t *testing.T) {
		a := newBench(t, echo)
		a.moved(t)
		statePath, dirPath := seedLegacy(t, a, "ws-7", "l1", testImage, "", false)
		// Remove the git mirror so any accidental attempt to fill a new directory fails loudly.
		a.docker.do(func() { delete(a.docker.boxes, mirrorBox) })

		var l1Claims, starts int
		a.cloud.do(func() {
			a.cloud.leases["l1"] = stateRunning
			a.cloud.agents["id-1"] = &placed{ID: "id-1", Name: "one", Project: "qits", Workspace: "ws-7", Lease: "l1", Running: true, Session: "old-session"}
			a.cloud.first = func(w http.ResponseWriter, r *http.Request) bool {
				a.cloud.mu.Lock()
				defer a.cloud.mu.Unlock()
				if r.Method == http.MethodPost && r.URL.Path == adhocPath+"/id-1/start" {
					starts++
				}
				if r.Method == http.MethodPost && r.URL.Path == "/workspaces/api/adhoc/leases/l1/claim" {
					l1Claims++
					a.cloud.leases["l1"] = stateEnded
					w.WriteHeader(410)
					_ = json.NewEncoder(w).Encode(map[string]string{"code": codeEnded, "message": "ended"})
					return true
				}
				return false
			}
		})

		p := newPerson(t, a)
		a.line(map[string]any{"agent": "one"})
		done := make(chan error, 1)
		go func() { done <- restore(t.Context(), a.call) }()
		eventually(t, "restored legacy agent after errAgain", func() bool { return p.sees("ready-command-id-1") })
		a.docker.do(func() {
			if box := a.docker.boxes[prefix+"ws-7"]; box == nil || !box.running {
				t.Fatalf("expected running legacy container qits-adhoc-ws-7, got: %+v", box)
			}
			if box := a.docker.boxes[a.boxName("ws-7")]; box != nil {
				t.Fatalf("unexpected scoped container created: %+v", box)
			}
		})
		p.types("Q")
		if err := result(t, done); err != nil {
			t.Fatal(err)
		}

		a.cloud.do(func() {
			if l1Claims != 1 || starts < 2 {
				t.Fatalf("expected errAgain retry path (l1Claims=%d starts=%d)", l1Claims, starts)
			}
		})
		if !a.has(dirPath + "/base/qits/work") {
			t.Fatal("legacy work missing after errAgain restore")
		}
		if a.has(workspacefill.Directory(a.wsKey("ws-7"))) {
			t.Fatal("unexpected scoped directory created during errAgain restore")
		}
		a.docker.do(func() {
			for _, h := range a.docker.helped {
				if strings.HasSuffix(h, "-fill") {
					t.Fatalf("unexpected fill container ran: %v", a.docker.helped)
				}
			}
		})
		raw, err := os.ReadFile(statePath)
		if err != nil {
			t.Fatal(err)
		}
		var rec kept
		if err := json.Unmarshal(raw, &rec); err != nil {
			t.Fatal(err)
		}
		plat, _ := platformID(a.call.Platform)
		if rec.Platform != plat || rec.Workspace != "ws-7" || rec.Lease == "" || rec.Lease == "l1" {
			t.Fatalf("legacy record not upgraded to new lease: %+v", rec)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(statePath), a.wsKey("ws-7")+".json")); !os.IsNotExist(err) {
			t.Fatalf("unexpected scoped state file created: %v", err)
		}
	})
}

// Pre-filler legacy workspaces (2026-12-22 to 2026-12-26) have neither
// Platform nor Filler in ws-7.json and store their files in a plain Docker
// volume (path == ""). After a reboot (new lease), asking this platform about
// the old lease identifies ownership so the workspace restores cleanly on a
// single-platform machine with its existing plain volume and files, while
// another platform that does not know the old lease refuses without touching
// the files.
func TestPreFillerPlainVolumeLegacyRestoreAfterReboot(t *testing.T) {
	t.Run("one platform restores plain Docker volume after reboot without refilling", func(t *testing.T) {
		a := newBench(t, echo)
		a.moved(t)
		statePath, _ := seedLegacy(t, a, "ws-7", "l1", "", "", false)
		// Remove the git mirror so any accidental attempt to fill a new directory fails loudly.
		a.docker.do(func() { delete(a.docker.boxes, mirrorBox) })

		a.cloud.do(func() {
			a.cloud.leases["l1"] = stateEnded
			a.cloud.agents["id-1"] = &placed{ID: "id-1", Name: "one", Project: "qits", Workspace: "ws-7", Lease: "", Running: false, Session: "old-session"}
		})

		p := newPerson(t, a)
		a.line(map[string]any{"agent": "one"})
		done := make(chan error, 1)
		go func() { done <- restore(t.Context(), a.call) }()
		eventually(t, "restored pre-filler plain-volume legacy agent", func() bool { return p.sees("ready-command-id-1") })
		a.docker.do(func() {
			box := a.docker.boxes[prefix+"ws-7"]
			if box == nil || !box.running {
				t.Fatalf("expected running legacy container qits-adhoc-ws-7, got: %+v", box)
			}
			if scoped := a.docker.boxes[a.boxName("ws-7")]; scoped != nil {
				t.Fatalf("unexpected scoped container created: %+v", scoped)
			}
			if a.docker.named[prefix+"ws-7-files"] != "" {
				t.Fatalf("expected plain Docker volume (path == \"\"), got bound path %q", a.docker.named[prefix+"ws-7-files"])
			}
		})
		p.types("Q")
		if err := result(t, done); err != nil {
			t.Fatal(err)
		}

		// Existing plain Docker volume and files were kept; nothing was filled.
		if got := a.docker.file(prefix+"ws-7-files", "/workspace/work"); got != "legacy-work" {
			t.Fatalf("plain volume files lost: got %q", got)
		}
		if a.has(workspacefill.Directory(a.wsKey("ws-7"))) {
			t.Fatal("unexpected scoped directory created during plain-volume restore")
		}
		a.docker.do(func() {
			for _, h := range a.docker.helped {
				if strings.HasSuffix(h, "-fill") {
					t.Fatalf("unexpected fill container ran: %v", a.docker.helped)
				}
			}
		})
		raw, err := os.ReadFile(statePath)
		if err != nil {
			t.Fatal(err)
		}
		var rec kept
		if err := json.Unmarshal(raw, &rec); err != nil {
			t.Fatal(err)
		}
		plat, _ := platformID(a.call.Platform)
		if rec.Platform != plat || rec.Workspace != "ws-7" || rec.Lease == "" || rec.Lease == "l1" || rec.Filler != "" {
			t.Fatalf("legacy record not upgraded cleanly: %+v", rec)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(statePath), a.wsKey("ws-7")+".json")); !os.IsNotExist(err) {
			t.Fatalf("unexpected scoped state file created: %v", err)
		}
	})

	t.Run("known accepts stopped pre-filler plain Docker volume via platform lease check", func(t *testing.T) {
		a := newBench(t, nobody)
		a.moved(t)
		seedLegacy(t, a, "ws-7", "l1", "", "", false)
		a.cloud.do(func() { a.cloud.leases["l1"] = stateEnded })
		s, err := storeOf(a.call.Platform.Env)
		if err != nil {
			t.Fatal(err)
		}
		e, err := engineOf(t.Context(), a.call.Platform.Env)
		if err != nil {
			t.Fatal(err)
		}
		l := &local{call: a.call, store: s, engine: e, all: service{a.call.Platform}}
		got, err := l.known(t.Context(), "ws-7")
		if err != nil || got != "ws-7" {
			t.Fatalf("known(ws-7) = %q, %v", got, err)
		}
	})

	t.Run("other platform refuses unknown pre-filler plain volume, then succeeds once owner restores and stamps platform", func(t *testing.T) {
		a := newBench(t, echo)
		a.moved(t)
		statePath, _ := seedLegacy(t, a, "ws-7", "l-a", "", "", false)
		a.cloud.do(func() {
			a.cloud.leases["l-a"] = stateEnded
			a.cloud.agents["id-a"] = &placed{ID: "id-a", Name: "agent-a", Project: "qits", Workspace: "ws-7", Lease: "", Running: false, Session: "old-a"}
		})

		b := secondPlatform(t, a, true)
		b.inside = newInside(t, b.cloud, func(command string, s *websocket.Conn) { echo(b, command, s) })
		b.cloud.do(func() {
			// Platform B does NOT have "l-a" in b.cloud.leases -> 404 NO_SUCH_LEASE.
			b.cloud.agents["id-b"] = &placed{ID: "id-b", Name: "agent-b", Project: "qits", Workspace: "ws-7", Lease: "", Running: false}
		})

		// Platform B refuses with actionable guidance and does not touch A's plain volume.
		newPerson(t, b)
		b.line(map[string]any{"agent": "agent-b"})
		err := restore(t.Context(), b.call)
		platB, _ := platformID(b.call.Platform)
		if err == nil || !strings.Contains(err.Error(), prefix+"ws-7-files") || !strings.Contains(err.Error(), statePath) ||
			!strings.Contains(err.Error(), platB) || !strings.Contains(err.Error(), "docker volume rm") {
			t.Fatalf("expected actionable refusal from platform B, got: %v", err)
		}
		if a.docker.file(prefix+"ws-7-files", "/workspace/work") != "legacy-work" {
			t.Fatal("platform A plain volume was touched")
		}

		// Platform A restores its ws-7 cleanly via l-a (410 LEASE_ENDED) and stamps Platform.
		a.docker.do(func() { a.docker.port = a.inside.port() })
		pa := newPerson(t, a)
		a.line(map[string]any{"agent": "agent-a"})
		doneA := make(chan error, 1)
		go func() { doneA <- restore(t.Context(), a.call) }()
		eventually(t, "platform A restored plain volume", func() bool { return pa.sees("ready-command-id-a") })
		pa.types("Q")
		if err := result(t, doneA); err != nil {
			t.Fatal(err)
		}
		if a.docker.file(prefix+"ws-7-files", "/workspace/work") != "legacy-work" {
			t.Fatal("platform A plain volume files lost")
		}

		// Now that ws-7.json carries Platform A, Platform B restores its own ws-7 on its scoped key.
		a.docker.do(func() { a.docker.port = b.inside.port() })
		pb := newPerson(t, b)
		b.line(map[string]any{"agent": "agent-b"})
		doneB := make(chan error, 1)
		go func() { doneB <- restore(t.Context(), b.call) }()
		eventually(t, "platform B restored scoped workspace", func() bool { return pb.sees("ready-command-id-b") })
		pb.types("Q")
		if err := result(t, doneB); err != nil {
			t.Fatal(err)
		}
		if !b.has(workspacefill.Directory(b.wsKey("ws-7")) + "/base/qits") {
			t.Fatal("expected platform B scoped directory")
		}
		if a.docker.file(prefix+"ws-7-files", "/workspace/work") != "legacy-work" {
			t.Fatal("platform A plain volume touched by platform B")
		}
	})
}

// Where qits cannot tell whose old record it is and old files exist, restore
// refuses with an actionable error naming the record, directory (or Docker
// volume), and next steps instead of filling a new scoped directory in silence.
// Fresh workspaces and foreign registry legacy records still proceed cleanly
// under scoped keys.
func TestUnknownLegacyRecordRefusesRestoreAndAllowsFresh(t *testing.T) {
	t.Run("unknown owner with legacy directory and volume refuses restore with next steps", func(t *testing.T) {
		for _, withVolume := range []bool{true, false} {
			name := "dir-only"
			if withVolume {
				name = "dir-and-volume"
			}
			t.Run(name, func(t *testing.T) {
				a := newBench(t, echo)
				a.moved(t)
				// l-unknown is not in a.cloud.leases -> 404 NO_SUCH_LEASE (e.g. another platform or pre-qits-5350 lease).
				statePath, dirPath := seedLegacy(t, a, "ws-7", "l-unknown", "", "", false)
				// Place old files in workspacefill.Directory("ws-7") without Filler in ws-7.json.
				if err := os.MkdirAll(a.host(dirPath+"/base/qits"), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(a.host(dirPath+"/base/qits/work"), []byte("unpushed-work"), 0o600); err != nil {
					t.Fatal(err)
				}
				a.docker.do(func() {
					if withVolume {
						a.docker.named[prefix+"ws-7-files"] = dirPath
					} else {
						delete(a.docker.volumes, prefix+"ws-7-files")
						delete(a.docker.named, prefix+"ws-7-files")
					}
				})
				a.cloud.do(func() {
					a.cloud.agents["id-1"] = &placed{ID: "id-1", Name: "one", Project: "qits", Workspace: "ws-7", Lease: "", Running: false, Session: "old-session"}
				})

				newPerson(t, a)
				a.line(map[string]any{"agent": "one"})
				err := restore(t.Context(), a.call)
				platA, _ := platformID(a.call.Platform)
				if err == nil || !strings.Contains(err.Error(), dirPath) || !strings.Contains(err.Error(), statePath) ||
					!strings.Contains(err.Error(), platA) || !strings.Contains(err.Error(), "inspect or back up") {
					t.Fatalf("expected actionable error naming %s and %s, got: %v", dirPath, statePath, err)
				}
				if a.has(workspacefill.Directory(a.wsKey("ws-7"))) {
					t.Fatal("scoped directory should not have been created")
				}
				if _, statErr := os.Stat(filepath.Join(filepath.Dir(statePath), a.wsKey("ws-7")+".json")); !os.IsNotExist(statErr) {
					t.Fatalf("scoped state file should not exist: %v", statErr)
				}
				a.docker.do(func() {
					for _, h := range a.docker.helped {
						if strings.HasSuffix(h, "-fill") {
							t.Fatalf("unexpected fill container ran: %v", a.docker.helped)
						}
					}
				})
				if !a.has(dirPath + "/base/qits/work") {
					t.Fatal("legacy work was touched")
				}
			})
		}
	})

	t.Run("unknown owner with plain Docker volume refuses with actionable next steps", func(t *testing.T) {
		a := newBench(t, echo)
		a.moved(t)
		// l-unknown is not in a.cloud.leases -> 404 NO_SUCH_LEASE.
		statePath, _ := seedLegacy(t, a, "ws-7", "l-unknown", "", "", false)
		a.cloud.do(func() {
			a.cloud.agents["id-1"] = &placed{ID: "id-1", Name: "one", Project: "qits", Workspace: "ws-7", Lease: "", Running: false, Session: "old-session"}
		})

		newPerson(t, a)
		a.line(map[string]any{"agent": "one"})
		err := restore(t.Context(), a.call)
		platA, _ := platformID(a.call.Platform)
		if err == nil || !strings.Contains(err.Error(), prefix+"ws-7-files") || !strings.Contains(err.Error(), statePath) ||
			!strings.Contains(err.Error(), platA) || !strings.Contains(err.Error(), "docker volume rm "+prefix+"ws-7-files "+prefix+"ws-7-home") {
			t.Fatalf("expected actionable error naming %s and %s, got: %v", prefix+"ws-7-files", statePath, err)
		}
		if a.has(workspacefill.Directory(a.wsKey("ws-7"))) {
			t.Fatal("scoped directory should not have been created")
		}
		if _, statErr := os.Stat(filepath.Join(filepath.Dir(statePath), a.wsKey("ws-7")+".json")); !os.IsNotExist(statErr) {
			t.Fatalf("scoped state file should not be left behind: %v", statErr)
		}
		a.docker.do(func() {
			for _, h := range a.docker.helped {
				if strings.HasSuffix(h, "-fill") {
					t.Fatalf("unexpected fill container ran: %v", a.docker.helped)
				}
			}
		})
	})

	t.Run("foreign registry legacy record allows other platform to restore under scoped key", func(t *testing.T) {
		a := newBench(t, echo)
		a.moved(t)
		_, dirPathA := seedLegacy(t, a, "ws-7", "l-a", testImage, "", false)
		b := secondPlatform(t, a, true)
		b.inside = newInside(t, b.cloud, func(command string, s *websocket.Conn) { echo(b, command, s) })
		// Platform B has a ws-7 whose session never ran locally yet; Filler in ws-7.json is from registry.test (A),
		// clearly not registry-b.test (B), so B uses its own scoped key without touching A's legacy ws-7.
		b.cloud.do(func() {
			b.cloud.agents["id-b"] = &placed{ID: "id-b", Name: "agent-b", Project: "qits", Workspace: "ws-7", Lease: "", Running: false}
		})
		a.docker.do(func() { a.docker.port = b.inside.port() })

		p := newPerson(t, b)
		b.line(map[string]any{"agent": "agent-b"})
		done := make(chan error, 1)
		go func() { done <- restore(t.Context(), b.call) }()
		eventually(t, "platform B agent restored on scoped key", func() bool { return p.sees("ready-command-id-b") })
		p.types("Q")
		if err := result(t, done); err != nil {
			t.Fatal(err)
		}

		if !b.has(workspacefill.Directory(b.wsKey("ws-7")) + "/base/qits") {
			t.Fatal("expected platform B scoped directory to be created")
		}
		if !a.has(dirPathA + "/base/qits/work") {
			t.Fatal("platform A legacy directory was touched")
		}
	})

	t.Run("fresh workspace succeeds beside unknown legacy record without adopting it", func(t *testing.T) {
		a := newBench(t, echo)
		a.moved(t)
		legState, legDir := seedLegacy(t, a, "ws-7", "l-a", "", "", false)
		if err := os.MkdirAll(a.host(legDir+"/base/qits"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(a.host(legDir+"/base/qits/work"), []byte("legacy-work"), 0o600); err != nil {
			t.Fatal(err)
		}
		a.docker.do(func() { a.docker.named[prefix+"ws-7-files"] = legDir })

		b := secondPlatform(t, a, true)
		b.inside = newInside(t, b.cloud, func(command string, s *websocket.Conn) { echo(b, command, s) })
		a.docker.do(func() { a.docker.port = b.inside.port() })

		p := newPerson(t, b)
		b.line(map[string]any{"name": "adhoc-b", "project": "qits"})
		done := make(chan error, 1)
		go func() { done <- start(t.Context(), b.call) }()
		eventually(t, "fresh scoped agent", func() bool { return p.sees("ready-command-agent-adhoc-b") })
		p.types("Q")
		if err := result(t, done); err != nil {
			t.Fatal(err)
		}

		if !b.has(workspacefill.Directory(b.wsKey("ws-7")) + "/base/qits") {
			t.Fatal("fresh scoped directory was not created")
		}
		if _, err := os.Stat(legState); err != nil {
			t.Fatalf("legacy state file was touched: %v", err)
		}
		if !a.has(legDir + "/base/qits/work") {
			t.Fatal("legacy work was touched")
		}
	})
}

// When clearLocked skips deleting a container or volume because it belongs to
// another platform, removeAgent and clearAll must not report that local files
// were deleted.
func TestClearSkippedCrossPlatformDoesNotClaimDeleted(t *testing.T) {
	for _, kind := range []string{"container", "files-volume", "home-volume"} {
		t.Run("removeAgent/"+kind, func(t *testing.T) {
			a := newBench(t, nobody)
			a.moved(t)
			b := secondPlatform(t, a, true)

			// Seed legacy ws-7 whose record belongs to platform B (matching lease),
			// while the container or one of the volumes belongs to platform A.
			platA, _ := platformID(a.call.Platform)
			seedLegacy(t, b, "ws-7", "lease-b", "registry-b.test/qits/workspace:1", "", kind == "container")
			a.docker.do(func() {
				switch kind {
				case "container":
					a.docker.boxes[prefix+"ws-7"].body["Labels"].(map[string]any)[labelPlatform] = platA
				case "files-volume":
					a.docker.volLabels[prefix+"ws-7-files"] = map[string]string{labelWorkspace: "ws-7", labelPlatform: platA}
				case "home-volume":
					a.docker.volLabels[prefix+"ws-7-home"] = map[string]string{labelWorkspace: "ws-7", labelPlatform: platA}
				}
			})

			b.cloud.do(func() {
				b.cloud.agents["id-b"] = &placed{ID: "id-b", Name: "agent-b", Project: "qits", Workspace: "ws-7", Lease: "lease-b", Running: true}
			})
			b.line(map[string]any{"agent": "agent-b", "force": true})
			if err := removeAgent(t.Context(), b.call); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(b.errs.String(), "with the container and its files on this machine") {
				t.Errorf("removeAgent falsely claimed local deletion: %s", b.errs.String())
			}
			if !strings.Contains(b.errs.String(), "agent-b was the last agent of workspace ws-7: both are removed.") {
				t.Errorf("unexpected output: %s", b.errs.String())
			}
			if !a.has(workspacefill.Directory("ws-7") + "/base/qits/work") {
				t.Fatal("other platform's files were deleted")
			}
			if kind == "container" && a.docker.box(prefix+"ws-7") == nil {
				t.Fatal("other platform's container was deleted")
			}
		})
	}

	t.Run("clearAll does not claim deleted when container belongs to another platform", func(t *testing.T) {
		a := newBench(t, nobody)
		a.moved(t)
		b := secondPlatform(t, a, true)

		platA, _ := platformID(a.call.Platform)
		seedLegacy(t, b, "ws-7", "lease-b", "registry-b.test/qits/workspace:1", "", true)
		a.docker.do(func() {
			a.docker.boxes[prefix+"ws-7"].body["Labels"].(map[string]any)[labelPlatform] = platA
		})
		sB, err := storeOf(b.call.Platform.Env)
		if err != nil {
			t.Fatal(err)
		}
		claimant, err := claimantOf(string(sB))
		if err != nil {
			t.Fatal(err)
		}
		b.cloud.do(func() {
			b.cloud.claimant = claimant
			b.cloud.removed = map[string]string{"lease-b": "ws-7"}
		})

		b.line(nil)
		if err := listAgents(t.Context(), b.call); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(b.errs.String(), "its container and its files on this machine are deleted") {
			t.Errorf("clearAll falsely claimed local deletion: %s", b.errs.String())
		}
		if a.docker.box(prefix+"ws-7") == nil || !a.has(workspacefill.Directory("ws-7")+"/base/qits/work") {
			t.Fatal("other platform's container or files were deleted")
		}
	})
}

// In doubt, nothing is deleted: a record without a lease, a damaged/unparseable
// record JSON, unlabeled volumes without a record, or a lease that a
// replacement has changed.
func TestClearInDoubtDeletesNothing(t *testing.T) {
	t.Run("record without a lease", func(t *testing.T) {
		a := newBench(t, nobody)
		a.moved(t)
		w := a.workspace(t, "ws-7", "l1")
		if err := w.up(t.Context(), a.call, 0); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(w.file(".json"), []byte(`{"platform":"`+w.platform+`","workspace":"ws-7"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if cleared, err := w.clearOwned(t.Context()); err != nil || cleared {
			t.Fatalf("clearOwned should leave record without lease: cleared=%v err=%v", cleared, err)
		}
		if a.docker.box(w.name) == nil || !a.has(w.dir()+"/base/qits") {
			t.Fatal("files or container deleted when record had no lease")
		}
	})

	t.Run("damaged record JSON", func(t *testing.T) {
		a := newBench(t, nobody)
		a.moved(t)
		w := a.workspace(t, "ws-7", "l1")
		if err := w.up(t.Context(), a.call, 0); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(w.file(".json"), []byte(`{damaged`), 0o600); err != nil {
			t.Fatal(err)
		}
		if cleared, err := w.clearOwned(t.Context()); err != nil || cleared {
			t.Fatalf("clearOwned should leave damaged record: cleared=%v err=%v", cleared, err)
		}
		if cleared, err := w.clearOf(t.Context(), "l1", 0); err != nil || cleared {
			t.Fatalf("clearOf should leave damaged record: cleared=%v err=%v", cleared, err)
		}
		if a.docker.box(w.name) == nil || !a.has(w.dir()+"/base/qits") {
			t.Fatal("files or container deleted when record was damaged")
		}
	})

	t.Run("unlabeled volumes without a record", func(t *testing.T) {
		a := newBench(t, nobody)
		a.moved(t)
		w := a.workspace(t, "ws-7", "l1")
		a.docker.do(func() {
			a.docker.volumes[w.filesVolume()] = map[string][]byte{"/workspace/work": []byte("keep")}
			a.docker.volumes[w.homeVolume()] = map[string][]byte{}
		})
		if cleared, err := w.clearOwned(t.Context()); err != nil || cleared {
			t.Fatalf("clearOwned should leave unlabeled volumes without record: cleared=%v err=%v", cleared, err)
		}
		if a.docker.file(w.filesVolume(), "/workspace/work") != "keep" {
			t.Fatal("unlabeled volume without record was deleted")
		}
	})

	t.Run("lease changed by replacement", func(t *testing.T) {
		a := newBench(t, nobody)
		a.moved(t)
		w := a.workspace(t, "ws-7", "l1")
		if err := w.up(t.Context(), a.call, 0); err != nil {
			t.Fatal(err)
		}
		rec := w.about()
		rec.Lease = "l2"
		if err := w.keep(rec); err != nil {
			t.Fatal(err)
		}
		if cleared, err := w.clearOf(t.Context(), "l1", 0); err != nil || cleared {
			t.Fatalf("clearOf with stale lease l1 should delete nothing: cleared=%v err=%v", cleared, err)
		}
		if a.docker.box(w.name) == nil || !a.has(w.dir()+"/base/qits") {
			t.Fatal("files or container deleted after lease changed")
		}
	})
}
