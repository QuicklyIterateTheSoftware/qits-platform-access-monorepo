package adhoc

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"charm.land/cvt"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

func TestTheKeys(t *testing.T) {
	for raw, want := range map[string]string{
		"\x1bOP": "f1", "\x1b[11~": "f1", "\x1b[P": "f1", "\x1b[[A": "f1", "\x1b[1;5P": "ctrl-f1", "\x1b[11;5~": "ctrl-f1",
		"\x1bOQ": "f2", "\x1b[1;5Q": "ctrl-f2", "\x1b[12;5~": "ctrl-f2", "\x1b[1;1:3P": "released", "\x1b[1;2P": "",
		"\x1b[1;69P": "ctrl-f1", // with caps lock
		"\r":         "enter", "\x1b[27u": "escape", "\x1b[122;5u": "ctrl-z", "\x1a": "ctrl-z", "a": "", "\x1b[13;2u": "",
	} {
		got := (&reader{}).feed([]byte(raw))
		if len(got) != 1 || got[0].key != want || string(got[0].raw) != raw {
			t.Errorf("%q: %+v", raw, got)
		}
	}
}

// However the bytes are cut, the same tokens come out.
func TestTokensInPieces(t *testing.T) {
	in := "hé\r\x1b[<0;5;4M\x1b]11;rgb:0/0/0\x1b\\\x1b[200~a\x1bOPb\x1b[201~\x1bOPx"
	want := []string{"hé", "\r", "\x1b[<0;5;4M", "\x1b]11;rgb:0/0/0\x1b\\", "\x1b[200~", "a\x1bOPb\x1b[201~", "\x1bOP", "x"}
	whole := (&reader{}).feed([]byte(in))
	var got []string
	for _, one := range whole {
		got = append(got, string(one.raw))
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%q", got)
	}
	if m := whole[2].mouse; m == nil || *m != (mouse{button: 0, column: 5, row: 4}) || string(m.bytes()) != want[2] {
		t.Error(m)
	}
	if whole[5].key != "" || whole[6].key != "f1" {
		t.Error("a pasted text holds no key")
	}
	for size := 1; size < 9; size++ {
		r, all := &reader{}, ""
		for rest := in; rest != ""; {
			n := min(size, len(rest))
			for _, one := range r.feed([]byte(rest[:n])) {
				all += string(one.raw)
				if one.key == "f1" && !strings.HasSuffix(all, "~\x1bOP") {
					t.Errorf("%d: F1 in the pasted text", size)
				}
			}
			rest = rest[n:]
		}
		if all != in {
			t.Errorf("%d: %q", size, all)
		}
	}
	r := &reader{}
	if got := r.feed([]byte("\x1b")); got != nil {
		t.Error(got)
	}
	if got := r.flush(); len(got) != 1 || got[0].key != "escape" {
		t.Error(got)
	}
}

func TestTheScreen(t *testing.T) {
	s := newScreen(20, 3)
	defer s.Close()
	go func() {
		buffer := make([]byte, 64)
		for {
			if _, err := s.Read(buffer); err != nil {
				return
			}
		}
	}()
	_, _ = s.WriteString("\x1b[?1049h\x1b[?1003h\x1b[?2048h\x1b[c\x1b[>0q\x1b]11;?\x07\x1b[>1u\x1b]0;title\x07\x1b[31mred\x1b[m \x1b]8;;http://x\x07link\x1b]8;;\x07 宽b")
	var out strings.Builder
	s.flush(&out)
	if want := "\x1b[?1003h\x1b[c\x1b[>0q\x1b]11;?\x1b\\\x1b[>1u\x1b]0;title\x1b\\"; out.String() != want {
		t.Errorf("%q", out.String())
	}
	s.paint(&out, []string{"head"}, false)
	person := cvt.NewEmulator(20, 4)
	defer person.Close()
	go func() {
		buffer := make([]byte, 64)
		for {
			if _, err := person.Read(buffer); err != nil {
				return
			}
		}
	}()
	_, _ = person.WriteString(enter + out.String())
	if got := strings.TrimSpace(person.String()); got != "head\nred link 宽b" {
		t.Errorf("%q", got)
	}
	if at := person.CursorPosition(); at.X != 12 || at.Y != 1 {
		t.Error(at)
	}
	if cell := person.CellAt(4, 1); cell.Link.URL != "http://x" {
		t.Error("the link is lost")
	}
	out.Reset()
	s.paint(&out, []string{"other"}, false)
	if strings.Contains(out.String(), "red") {
		t.Error("a line that is the same was painted again")
	}
	out.Reset()
	s.left(&out)
	if !strings.HasPrefix(out.String(), "\x1b[<1u") {
		t.Errorf("%q", out.String())
	}
	if !s.mouse(mouse{button: 35}) {
		t.Error("1003 wants every move")
	}
	_, _ = s.WriteString("\x1b[?2026h")
	if !s.held() {
		t.Error("an unfinished picture")
	}
}

func item(id, status string, ended, alarm bool) entry {
	return entry{id: id, status: status, text: "a title that is much longer than the room there is for it", page: "https://x/" + id, ended: ended, alarm: alarm}
}

func TestTheHead(t *testing.T) {
	h := head{name: "adhoc-a", loaded: true, lists: lists{work: []entry{item("qits-1", "IMPLEMENTING", false, false), item("qits-20", "DONE", true, false)}}}
	plain := func(lines []string) string {
		for i, line := range lines {
			lines[i] = safetext.Line(line)
			if safetext.Cells(lines[i]) != 50 {
				t.Errorf("%d cells: %q", safetext.Cells(lines[i]), lines[i])
			}
			lines[i] = strings.TrimRight(lines[i], " ")
		}
		return strings.Join(lines, "\n")
	}
	if got := plain(h.render(50, 30)); got != " adhoc-a   F1 1 work   F2 0 rr" {
		t.Errorf("%q", got)
	}
	h.toggle(workTile, false)
	want := " adhoc-a   F1 1 work   F2 0 rr\n" +
		"  qits-1   IMPLEMENTING  a title that is much lon…\n" +
		"  qits-20  DONE          a title that is much lon…\n" +
		"── click an id to open it ────────────────────────"
	if got := plain(h.render(50, 30)); got != want || h.height != 4 {
		t.Errorf("%s", got)
	}
	if spot, ok := h.at(mouse{column: 4, row: 3}); !ok || spot.entry != 1 {
		t.Error(spot, ok)
	}
	if spot, ok := h.at(mouse{column: 25, row: 1}); !ok || spot.tile != requestTile {
		t.Error(spot, ok)
	}
	h.toggle(workTile, true)
	h.move(5)
	if h.render(50, 30); h.selected != 1 || !h.focused {
		t.Error(h.selected)
	}
	h.toggle(requestTile, false)
	if got := plain(h.render(50, 30)); !strings.Contains(got, "No release requests yet") {
		t.Error(got)
	}
	h.toggle(requestTile, false)
	if h.render(50, 30); h.height != 1 {
		t.Error("the same key closes it")
	}
}

func TestTheNotices(t *testing.T) {
	s := source{name: "adhoc-a"}
	for _, c := range []struct {
		name, payload string
		changed       bool
		want          string
	}{
		{"BranchDeliveryChanged", `{"branch":"external/qits-1-x","qualifiedId":"qx-rr-2","step":"FAILED","failure":"CI"}`, true, "your external/qits-1-x failed its build in qx-rr-2"},
		{"BranchDeliveryChanged", `{"branch":"external/adhoc-a-x","qualifiedId":"qx-rr-2","step":"CONFLICTED"}`, true, "your external/adhoc-a-x conflicts in qx-rr-2"},
		{"BranchDeliveryChanged", `{"branch":"external/qits-1","qualifiedId":"qx-rr-2","step":"JOINED"}`, true, ""},
		{"BranchDeliveryChanged", `{"branch":"external/qits-12-x","qualifiedId":"qx-rr-2","step":"FAILED","failure":"CI"}`, false, ""},
		{"BranchDeliveryChanged", `{"branch":"external/adhoc-ab","qualifiedId":"qx-rr-2","step":"CONFLICTED"}`, false, ""},
		{"ReleaseRequestStateChanged", `{"releaseRequestQualifiedId":"qx-rr-1","repoName":"x","state":"FINALIZED","version":"1.2"}`, true, "qx-rr-1 (x) is FINALIZED: 1.2 is released"},
		{"ReleaseRequestStateChanged", `{"releaseRequestQualifiedId":"qx-rr-9","state":"FAILED"}`, false, ""},
		{"EntityAssigned", `{"qualifiedId":"qits-5","assignee":"adhoc-a","title":"T"}`, true, "qits-5 is assigned to you: T"},
		{"EntityAssigned", `{"qualifiedId":"qits-1","assignee":null}`, true, "qits-1 is no longer assigned to you"},
		{"EntityAssigned", `{"qualifiedId":"qits-5","assignee":"other"}`, false, ""},
		{"EntityCommented", `{"qualifiedId":"qits-1","authorName":"Ann"}`, false, "new comment on qits-1 by Ann"},
		{"EntityBlockChanged", `{"qualifiedId":"qits-1","blocked":true,"reason":"R"}`, true, "qits-1 is blocked: R"},
		{"EntityTransitioned", `{"entities":[{"qualifiedId":"qits-1"}]}`, true, ""},
	} {
		payload, err := answer.Parse([]byte(c.payload))
		if err != nil {
			t.Fatal(err)
		}
		changed, told := s.notices(event{name: c.name, payload: payload}, []string{"qits-1"}, []string{"qx-rr-1"})
		text := ""
		for _, one := range told {
			text += one.text
		}
		if changed != c.changed || text != c.want {
			t.Errorf("%s %s: %v %q", c.name, c.payload, changed, text)
		}
	}
}

func TestWhatTheHarnessDid(t *testing.T) {
	for _, c := range []struct {
		event         string
		requests, own string
	}{
		{`{"tool_name":"Bash","tool_input":{"command":"qits release-request create --branch external/qits-1-x"},"tool_response":{"stdout":"Opened qx-rr-7\nfine"}}`, "qx-rr-7", "qits-1 qx-rr-7"},
		{`{"tool_name":"Bash","tool_input":{"command":"echo '{}' |\n qits work update --entity qits-3"},"tool_response":{"stdout":"qits-9"}}`, "", "qits-3"},
		{`{"tool_name":"Bash","tool_input":{"command":"qits release-request list"},"tool_response":{"stdout":"qx-rr-7"}}`, "", ""},
		{`{"tool_name":"Bash","tool_input":{"command":"git log qits-3"},"tool_response":{}}`, "", ""},
	} {
		requests, own := did(json.RawMessage(c.event))
		if strings.Join(requests, " ") != c.requests || strings.Join(own, " ") != c.own {
			t.Errorf("%s: %q %q", c.event, requests, own)
		}
	}
}

func TestTheSessions(t *testing.T) {
	home := t.TempDir()
	env := platform.Env{"HOME": home}
	s, err := storeOf(env)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.write(&record{Name: s.free(), Session: "one", Folder: "/a", Used: time.Now()}); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(home, ".claude", "projects", "-b")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	for id, text := range map[string]string{"one": `{"type":"last-prompt","lastPrompt":"P"}`, "two": `{"cwd":"/b"}` + "\n" + `{"type":"ai-title","aiTitle":"T"}`, "none": `{}`} {
		if err := os.WriteFile(filepath.Join(folder, id+".jsonl"), []byte(text+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	all := sessions(env, s)
	if len(all) != 2 || all[0].record == nil || all[0].title != "P" || all[1].id != "two" || all[1].folder != "/b" || all[1].title != "T" {
		t.Errorf("%+v", all)
	}
	p := &picker{all: all}
	p.press(token{raw: []byte("/b")})
	if chosen, done := p.press(token{raw: []byte("\r"), key: "enter"}); !done || chosen.id != "two" {
		t.Error(chosen, done)
	}
}
