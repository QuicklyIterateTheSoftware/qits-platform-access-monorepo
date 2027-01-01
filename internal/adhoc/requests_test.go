package adhoc

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
)

func released(id string) map[string]any {
	return map[string]any{"qualifiedId": id, "state": "FINALIZED", "repoName": "some-service"}
}

// The platform's list has the open requests and the last ten released ones.
// An agent keeps all of its own.
func TestTheRequestsOnlyGrow(t *testing.T) {
	b := newBench(t, nobody)
	s := source{p: b.call.Platform, name: "adhoc-one", slug: "qits", landing: "https://qits.x.eu"}
	b.cloud.do(func() {
		b.cloud.requests = []any{map[string]any{"qualifiedId": "a-rr-3", "state": "PENDING", "sources": []any{map[string]string{"name": "ticket/qits-1"}}}}
		b.cloud.ended = map[string]any{"a-rr-1": released("a-rr-1"), "a-rr-2": released("a-rr-2")}
	})
	known := []string{"a-rr-1", "", "a-rr-2", "gone-rr-9"}
	got := s.read(t.Context(), known, nil)
	if got.err != nil || strings.Join(got.joined, " ") != "a-rr-3 a-rr-1 a-rr-2" {
		t.Fatal(got.err, got.joined)
	}
	if one := got.requests[1]; one.status != "FINALIZED" || one.text != "some-service" || !one.ended || !strings.HasSuffix(one.page, "/releases/requests/a-rr-1") {
		t.Errorf("%+v", one)
	}
	h := head{name: "adhoc-one", landing: s.landing, lists: got, loaded: true}
	if line := styles.ReplaceAllString(strings.Join(h.render(60, 30), "\n"), ""); !strings.Contains(line, "F2 1 rr") {
		t.Error(line)
	}

	// One that has ended is not read again, and a failure keeps the list.
	b.cloud.do(func() { b.cloud.alone = nil })
	if again := s.read(t.Context(), known, got.requests); again.err != nil || len(again.requests) != 3 {
		t.Error(again.err, again.joined)
	}
	b.cloud.do(func() {
		if !slices.Equal(b.cloud.alone, []string{"gone-rr-9"}) {
			t.Error("read again:", b.cloud.alone)
		}
		b.cloud.ended["a-rr-2"] = nil
	})
	if broken := s.read(t.Context(), known, nil); broken.err == nil {
		t.Error("a request is lost without a word:", broken.joined)
	}
}

func TestWhichEventsShowARequestOfTheAgent(t *testing.T) {
	s := source{name: "adhoc-one"}
	for i, c := range []struct{ name, payload, want string }{
		{"BranchDeliveryChanged", `{"qualifiedId":"a-rr-1","branch":"ticket/qits-1"}`, "a-rr-1"},
		{"BranchDeliveryChanged", `{"qualifiedId":"a-rr-1","branch":"ticket/qits-2"}`, ""},
		{"BranchDeliveryChanged", `{"branch":"ticket/qits-1"}`, ""},
		{"ReleaseRequestStateChanged", `{"releaseRequestQualifiedId":"a-rr-2","branches":["main","external/adhoc-one-fix"]}`, "a-rr-2"},
		{"ReleaseRequestStateChanged", `{"releaseRequestQualifiedId":"a-rr-2","branches":["main"]}`, ""},
		{"EntityAssigned", `{"qualifiedId":"qits-1"}`, ""},
	} {
		payload, err := answer.Parse([]byte(c.payload))
		if err != nil {
			t.Fatal(err)
		}
		if got := s.takesPart(event{name: c.name, payload: payload}, []string{"qits-1"}); got != c.want {
			t.Error(fmt.Sprint(i), got)
		}
	}
}

// The log is read from its end, for there may be more than fits.
func TestMissedEventsComeInOrder(t *testing.T) {
	b := newBench(t, nobody)
	b.cloud.do(func() {
		for _, at := range []string{"2026-01-01T10:00:03Z", "2026-01-01T10:00:02Z", "2026-01-01T10:00:01Z"} {
			b.cloud.events = append(b.cloud.events, map[string]any{"name": "x", "occurredAt": at, "payload": map[string]any{}})
		}
	})
	got, err := source{p: b.call.Platform}.missed(t.Context(), time.Now())
	if err != nil || len(got) != 3 || !got[0].at.Before(got[1].at) || !got[1].at.Before(got[2].at) {
		t.Error(err, got)
	}
}

// VERIFIED is done in F1 (qits-5853): green and not counted. A blocked one does not get DONE, so it stays an alarm.
func TestVerifiedWorkIsDone(t *testing.T) {
	b := newBench(t, nobody)
	b.cloud.do(func() { b.cloud.items = map[string]string{"qits-2": "VERIFIED", "qits-3": "VERIFIED blocked"} })
	got := source{p: b.call.Platform, name: "adhoc-one", slug: "qits", landing: "https://qits.x.eu"}.read(t.Context(), nil, nil)
	if got.err != nil || strings.Join(ids(got.work), " ") != "qits-3 qits-1 qits-2" {
		t.Fatal(got.err, ids(got.work))
	}
	if blocked, verified := got.work[0], got.work[2]; !blocked.alarm || blocked.ended || verified.alarm || !verified.ended {
		t.Errorf("%+v, %+v", blocked, verified)
	}
	h := head{name: "adhoc-one", lists: got, loaded: true, open: workTile}
	if text := strings.Join(h.render(80, 30), "\n"); !strings.Contains(text, "F1 2 work") || !strings.Contains(text, green+"VERIFIED") {
		t.Errorf("%q", text)
	}
}

func requestInState(id, state string) map[string]any {
	return map[string]any{
		"qualifiedId": id,
		"state":       state,
		"repoName":    "some-service",
		"sources":     []any{map[string]string{"name": "ticket/qits-1"}},
	}
}

// F2 counts only release requests that have not ended, while opening F2 keeps all of them in sight (qits-6162).
func TestF2CountsOnlyPendingReleaseRequests(t *testing.T) {
	t.Run("fifteen total with fourteen finalized shows F2 1 rr and lists all fifteen", func(t *testing.T) {
		b := newBench(t, nobody)
		s := source{p: b.call.Platform, name: "adhoc-one", slug: "qits", landing: "https://qits.x.eu"}
		reqs := []any{requestInState("a-rr-15", "PENDING")}
		for i := 1; i <= 14; i++ {
			reqs = append(reqs, requestInState(fmt.Sprintf("a-rr-%d", i), "FINALIZED"))
		}
		b.cloud.do(func() { b.cloud.requests = reqs })

		got := s.read(t.Context(), nil, nil)
		if got.err != nil || len(got.requests) != 15 {
			t.Fatalf("read: err=%v len=%d", got.err, len(got.requests))
		}
		h := head{name: "adhoc-one", landing: s.landing, lists: got, loaded: true}
		if line := styles.ReplaceAllString(strings.Join(h.render(80, 30), "\n"), ""); !strings.Contains(line, "F2 1 rr") {
			t.Errorf("expected F2 1 rr, got:\n%s", line)
		}
		h.toggle(requestTile)
		if len(h.entries()) != 15 {
			t.Fatalf("expected 15 entries when F2 is open, got %d", len(h.entries()))
		}
		opened := styles.ReplaceAllString(strings.Join(h.render(80, 36), "\n"), "")
		if !strings.Contains(opened, "F2 1 rr") || !strings.Contains(opened, "a-rr-15") || !strings.Contains(opened, "a-rr-1") || !strings.Contains(opened, "1–12 of 15") {
			t.Errorf("expected open F2 list to show pending and finalized entries of 15, got:\n%s", opened)
		}
	})

	t.Run("finalized withdrawn and obsolete are excluded from count", func(t *testing.T) {
		b := newBench(t, nobody)
		s := source{p: b.call.Platform, name: "adhoc-one", slug: "qits", landing: "https://qits.x.eu"}
		b.cloud.do(func() {
			b.cloud.requests = []any{
				requestInState("a-rr-1", "PENDING"),
				requestInState("a-rr-2", "RUNNING"),
				requestInState("a-rr-3", "FINALIZED"),
				requestInState("a-rr-4", "WITHDRAWN"),
				requestInState("a-rr-5", "OBSOLETE"),
			}
		})

		got := s.read(t.Context(), nil, nil)
		if got.err != nil || len(got.requests) != 5 {
			t.Fatalf("read: err=%v len=%d", got.err, len(got.requests))
		}
		h := head{name: "adhoc-one", landing: s.landing, lists: got, loaded: true}
		if line := styles.ReplaceAllString(strings.Join(h.render(80, 30), "\n"), ""); !strings.Contains(line, "F2 2 rr") {
			t.Errorf("expected F2 2 rr, got:\n%s", line)
		}
		h.toggle(requestTile)
		opened := styles.ReplaceAllString(strings.Join(h.render(80, 30), "\n"), "")
		for _, want := range []string{"a-rr-1", "a-rr-2", "a-rr-3", "a-rr-4", "a-rr-5"} {
			if !strings.Contains(opened, want) {
				t.Errorf("missing %s in opened F2 list:\n%s", want, opened)
			}
		}
	})

	t.Run("all ended shows F2 0 rr and keeps ended entries in open list", func(t *testing.T) {
		b := newBench(t, nobody)
		s := source{p: b.call.Platform, name: "adhoc-one", slug: "qits", landing: "https://qits.x.eu"}
		b.cloud.do(func() {
			b.cloud.requests = []any{
				requestInState("a-rr-1", "FINALIZED"),
				requestInState("a-rr-2", "WITHDRAWN"),
				requestInState("a-rr-3", "OBSOLETE"),
			}
		})

		got := s.read(t.Context(), nil, nil)
		if got.err != nil || len(got.requests) != 3 {
			t.Fatalf("read: err=%v len=%d", got.err, len(got.requests))
		}
		h := head{name: "adhoc-one", landing: s.landing, lists: got, loaded: true}
		if line := styles.ReplaceAllString(strings.Join(h.render(80, 30), "\n"), ""); !strings.Contains(line, "F2 0 rr") {
			t.Errorf("expected F2 0 rr, got:\n%s", line)
		}
		h.toggle(requestTile)
		opened := styles.ReplaceAllString(strings.Join(h.render(80, 30), "\n"), "")
		for _, want := range []string{"a-rr-1", "FINALIZED", "a-rr-2", "WITHDRAWN", "a-rr-3", "OBSOLETE"} {
			if !strings.Contains(opened, want) {
				t.Errorf("missing %s in opened F2 list:\n%s", want, opened)
			}
		}
	})

	t.Run("failed rejected and conflicted stay counted with red alarm highlight", func(t *testing.T) {
		const alarmStyle = "\x1b[48;5;88;38;5;231m"
		for _, state := range []string{"FAILED", "REJECTED", "CONFLICTED"} {
			t.Run(state, func(t *testing.T) {
				b := newBench(t, nobody)
				s := source{p: b.call.Platform, name: "adhoc-one", slug: "qits", landing: "https://qits.x.eu"}
				b.cloud.do(func() {
					b.cloud.requests = []any{
						requestInState("a-rr-1", state),
						requestInState("a-rr-2", "FINALIZED"),
						requestInState("a-rr-3", "WITHDRAWN"),
						requestInState("a-rr-4", "OBSOLETE"),
					}
				})

				got := s.read(t.Context(), nil, nil)
				if got.err != nil || len(got.requests) != 4 {
					t.Fatalf("read: err=%v len=%d", got.err, len(got.requests))
				}
				if !got.requests[0].alarm || got.requests[0].ended {
					t.Fatalf("expected %s entry to be alarm=true ended=false: %+v", state, got.requests[0])
				}
				h := head{name: "adhoc-one", landing: s.landing, lists: got, loaded: true}
				rendered := strings.Join(h.render(80, 30), "\n")
				if !strings.Contains(rendered, alarmStyle+" F2 1 rr ") {
					t.Errorf("expected red alarm highlight on F2 1 rr for %s, got:\n%q", state, rendered)
				}
			})
		}
	})
}
