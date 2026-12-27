package answer

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

// The layouts were taken from the Java CLI.
func TestPretty(t *testing.T) {
	for raw, want := range map[string]string{
		`{}`:                             `{ }`,
		`[]`:                             `[ ]`,
		`"[ "`:                           `"[ "`,
		`[1,"a",null,true]`:              `[ 1, "a", null, true ]`,
		`[["[ "],[]]`:                    `[ [ "[ " ], [ ] ]`,
		`[{"b":1.50,"a":{}},{"c":[{}]}]`: "[ {\n  \"b\" : 1.50,\n  \"a\" : { }\n}, {\n  \"c\" : [ { } ]\n} ]",
		`{"a":{"b":[1,{"c":2}]}}`:        "{\n  \"a\" : {\n    \"b\" : [ 1, {\n      \"c\" : 2\n    } ]\n  }\n}",
		`"é<\n\"\\\/\u001b\u009b\u202e"`: `"é<\n\"\\/\u001B\u009B\u202E"`,
		`12345678901234567890`:           `12345678901234567890`,
	} {
		if got := value(t, raw).JSON(); got != want {
			t.Errorf("%s\n got %s\nwant %s", raw, got, want)
		}
	}
	for _, raw := range []string{``, `{`, `[1`, `{"a"`, `{"a":`, `[1,{]`, `1 2`, `nope`} {
		if got, err := Parse([]byte(raw)); err == nil {
			t.Errorf("%s: %s", raw, got.JSON())
		}
	}
}

func value(t *testing.T, raw string) *Value {
	t.Helper()
	v, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestReading(t *testing.T) {
	v := value(t, `{"a":{"b":"x"},"n":12,"big":1.5,"on":true,"off":false,"none":null,"list":["p",2,null],"text":"a\n\u001b[2Jb"}`)
	for path, want := range map[string]string{"a.b": "x", "n": "12", "on": "true", "none": "", "a": "", "a.b.c": "", "gone.b": "", "list": ""} {
		if got := v.Text(path); got != want {
			t.Errorf("%s: %q", path, got)
		}
	}
	if !v.True("on") || v.True("off") || v.True("a.b") || v.True("gone") {
		t.Error("True")
	}
	if v.Int("n") != 12 || v.Int("big") != 0 || v.Int("gone") != 0 {
		t.Error("Int")
	}
	if got := v.Texts("list"); !slices.Equal(got, []string{"p", "2", ""}) || v.Items("n") != nil || v.Items("gone") != nil {
		t.Error("Items", got)
	}
	if !v.At("none").Null() || !v.At("gone").Null() || v.At("n").Null() || !v.At("a").Object() || v.At("gone").Object() {
		t.Error("Null, Object")
	}
	if !v.At("n").IsNumber() || !v.At("big").IsNumber() || v.At("a.b").IsNumber() || v.At("gone").IsNumber() {
		t.Error("IsNumber")
	}
	if !slices.Equal(v.At("a").Names(), []string{"b"}) || v.At("gone").Names() != nil || v.At("gone").String() != "" {
		t.Error("Names")
	}
	if v.Cell("gone") != "-" || v.Cell("text") != "a …" || v.Cell("n") != "12" {
		t.Error("Cell", v.Cell("text"))
	}
}

func TestChanging(t *testing.T) {
	v := value(t, `{"b":1.50,"list":[{"n":1},{"n":2},{"n":3}],"a":"<"}`)
	v.Keep("list", func(item *Value) bool { return item.Int("n") != 2 })
	v.Set("b", map[string]any{"x": true})
	v.Set("new", v.At("a"))
	raw, err := json.Marshal(v)
	if want := `{"b":{"x":true},"list":[{"n":1},{"n":3}],"a":"\u003c","new":"\u003c"}`; err != nil || string(raw) != want {
		t.Errorf("%s %v", raw, err)
	}
	v.Keep("gone", func(*Value) bool { return true })
	if got := v.At("gone").JSON(); got != "[ ]" {
		t.Error(got)
	}
	var none *Value
	if none.JSON() != "null" {
		t.Error(none.JSON())
	}
}

func TestTable(t *testing.T) {
	var out strings.Builder
	Table(&out, 24, []string{"ID", "SUMMARY"}, [][]string{{"a", "a long text that is cut"}, {"b", "-"}})
	if want := "ID  SUMMARY\na   a long text that is…\nb   -\n"; out.String() != want {
		t.Errorf("%q", out.String())
	}
}

func TestCall(t *testing.T) {
	s := testkit.NewServices(t, "GET /projects/a%20b/c%2Fd?x=1%202", `{"a":1}`, "POST /projects/x", "204 ", "GET /projects/html", "<html>", "GET /projects/no", `404 {"message":"none"}`)
	p := &platform.Platform{Env: s.Env()}
	ctx := context.Background()
	v, err := Get(ctx, p, "projects", Path("/projects/{}/{}", "a b", "c/d")+Query("none", " ", "x", " 1 2 "))
	if err != nil || v.Int("a") != 1 {
		t.Error(v, err)
	}
	s.Asked()
	v, err = Call(ctx, p, platform.Request{App: "projects", Method: http.MethodPost, Path: "/projects/x" + Query("none", "")}, map[string]string{"a": "<b>"})
	if err != nil || v != nil {
		t.Error(v, err)
	}
	if asked := s.Asked(); !slices.Equal(asked, []string{`POST /projects/x {"a":"<b>"}`}) {
		t.Error(asked)
	}
	for path, want := range map[string]string{"/projects/html": "a body that is not JSON", "/projects/no": "HTTP 404: none"} {
		if _, err := Get(ctx, p, "projects", path); err == nil || !strings.Contains(err.Error(), want) {
			t.Error(path, err)
		}
	}
	if _, err := Call(ctx, p, platform.Request{App: "projects"}, func() {}); err == nil {
		t.Error("a function is no JSON")
	}
}

func TestTheTerminalIsNarrow(t *testing.T) {
	headings := []string{"IDENTIFIER", "STARTED AT", "A LONG HEADING", "SUMMARY", "N"}
	row := [][]string{{"0123456789", "2026-01-02 03:04:05 UTC", "x", "a text that is longer than the others", "7"}, {"b", "-", "-", "-", "-"}}
	for _, c := range []struct {
		terminal      int
		first, hidden string
	}{
		{0, "0123456789  2026-01-02 03:04:05 UTC  x               a text that is longer than the others  7", ""},
		{80, "0123456789  2026-01-02 03:04:05 UTC  x               a text that is longer t…  7", ""},
		{66, "0123456789  2026-01-02 03:04:05 UTC  x               a text th…  7", ""},
		{65, "0123456789  2026-01-02 03:04  x               a text that is…   7", ""},
		{52, "0123456789  2026-01-02  x              a text th…  7", ""},
		{48, "0123456789  2026-01-02  x             a text th…", "N"},
		{30, "0123456789  2026-01-02 03:04", "A LONG HEADING SUMMARY N"},
		{5, "0123456789", "STARTED AT A LONG HEADING SUMMARY N"},
	} {
		var out strings.Builder
		hidden := Table(&out, c.terminal, headings, row)
		lines := strings.Split(out.String(), "\n")
		if lines[1] != c.first || strings.Join(hidden, " ") != c.hidden {
			t.Errorf("%d: %q %q", c.terminal, lines[:2], hidden)
		}
		for _, line := range lines {
			if c.terminal > 9 && len([]rune(line)) > c.terminal {
				t.Errorf("%d: too long: %q", c.terminal, line)
			}
		}
	}
	var said strings.Builder
	if Hidden(&said, nil); said.String() != "" {
		t.Error(said.String())
	}
	if Hidden(&said, headings[3:]); said.String() != "Not shown, for the terminal is too narrow: SUMMARY, N.\n" {
		t.Error(said.String())
	}
}
