package agents

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/cli"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

func testPNGBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.SetRGBA(0, 0, color.RGBA{R: 10, G: 120, B: 220, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func testJWTWithAgent(agentUUID string) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`))
	payload := `{"sub":"tok-agent-1","groups":["qits:agent"]}`
	if agentUUID != "" {
		payload = `{"sub":"tok-agent-1","groups":["qits:agent"],"agent":"` + agentUUID + `"}`
	}
	return header + "." + base64.RawURLEncoding.EncodeToString([]byte(payload)) + ".sig"
}

type imageRun struct {
	t        *testing.T
	services *testkit.Services
	extraEnv map[string]string
	handed   string
	terminal bool
}

func (r *imageRun) run(stdin string, args ...string) (out, errs string, exit int) {
	r.t.Helper()
	env := r.services.Env()
	maps.Copy(env, r.extraEnv)
	var o, e strings.Builder
	p := &platform.Platform{Env: env, Err: &e, Handed: r.handed}
	store := &index.Store{Platform: p, Dir: r.t.TempDir()}
	app := &cli.App{
		In:          strings.NewReader(stdin),
		Terminal:    r.terminal,
		Out:         &o,
		Err:         &e,
		Platform:    p,
		HandWritten: Commands,
		Store:       store,
	}
	exit = app.Run(context.Background(), args)
	return o.String(), e.String(), exit
}

func (r *imageRun) want(stdin string, wantExit int, contains []string, args ...string) []string {
	r.t.Helper()
	r.services.Asked()
	out, errs, exit := r.run(stdin, args...)
	if exit != wantExit {
		r.t.Errorf("%v: exit %d, want %d\nout=%q\nerrs=%q", args, exit, wantExit, out, errs)
	}
	for _, want := range contains {
		if !strings.Contains(out+errs, want) {
			r.t.Errorf("%v: missing %q in:\nout=%q\nerrs=%q", args, want, out, errs)
		}
	}
	return r.services.Asked()
}

func TestAgentsImagesList(t *testing.T) {
	const (
		agentUUID = "00000000-0000-4000-8000-0000000000a1"
		otherUUID = "00000000-0000-4000-8000-0000000000a2"
		img1      = "019c0000-0000-7000-8000-000000000001.png"
	)
	listResp := `{"images":[{
		"id":"` + img1 + `",
		"filename":"` + img1 + `",
		"contentType":"image/png",
		"size":1024,
		"createdAt":"2026-12-31T19:30:00Z",
		"width":320,
		"height":180,
		"path":"/var/tmp/qits-agent-images/` + agentUUID + `/` + img1 + `",
		"hasHtml":true,
		"htmlPath":"/var/tmp/qits-agent-images/` + agentUUID + `/019c0000-0000-7000-8000-000000000001.html",
		"latestPitchVersion":2,
		"latestPitchAt":"2026-12-31T19:32:00Z",
		"pitches":[
			{"version":1,"note":"First pass","hasHtml":true,"imageSize":900,"createdAt":"2026-12-31T19:31:00Z","imagePath":"/var/tmp/qits-agent-images/` + agentUUID + `/019c0000-0000-7000-8000-000000000001.pitches/v1.png"},
			{"version":2,"note":"Tighter padding","hasHtml":true,"imageSize":950,"createdAt":"2026-12-31T19:32:00Z","imagePath":"/var/tmp/qits-agent-images/` + agentUUID + `/019c0000-0000-7000-8000-000000000001.pitches/v2.png"}
		]
	}]}`

	s := testkit.NewServices(t,
		"GET /workspaces/agent/"+agentUUID+"/images", listResp,
		"GET /workspaces/agent/qits-123/images", listResp,
		"GET /workspaces/agent/"+otherUUID+"/images", `{"images":[]}`,
	)
	r := &imageRun{t: t, services: s}

	// Positional agent.
	out, errs, exit := r.run("", "agents", "images", "list", agentUUID)
	if exit != 0 || errs != "" {
		t.Fatalf("positional list failed: exit=%d errs=%q out=%q", exit, errs, out)
	}
	for _, want := range []string{img1, "320x180", "yes", "2 (v2)", "Tighter padding"} {
		if !strings.Contains(out, want) {
			t.Errorf("list output missing %q:\n%s", want, out)
		}
	}

	// --agent option and --work option.
	if got := r.want("", 0, []string{img1}, "agents", "images", "list", "--agent", agentUUID); !slices.Equal(got, []string{"GET /workspaces/agent/" + agentUUID + "/images"}) {
		t.Errorf("--agent asked %v", got)
	}
	if got := r.want("", 0, []string{`"latestPitchVersion" : 2`}, "agents", "images", "list", "--work", "qits-123", "-o", "json"); !slices.Equal(got, []string{"GET /workspaces/agent/qits-123/images"}) {
		t.Errorf("--work asked %v", got)
	}

	// Empty list prints Nothing to show. on stderr.
	out, errs, exit = r.run("", "agents", "images", "list", otherUUID)
	if exit != 0 || out != "" || !strings.Contains(errs, "Nothing to show.") {
		t.Errorf("empty list: exit=%d out=%q errs=%q", exit, out, errs)
	}

	// Default from QITS_AGENT_ID when not Handed.
	r.extraEnv = map[string]string{"QITS_AGENT_ID": agentUUID}
	if got := r.want("", 0, []string{img1}, "agents", "images", "list"); !slices.Equal(got, []string{"GET /workspaces/agent/" + agentUUID + "/images"}) {
		t.Errorf("QITS_AGENT_ID default asked %v", got)
	}

	// MCP Handed mode: ignores QITS_AGENT_ID in Env and uses token's agent claim.
	r.extraEnv = map[string]string{"QITS_AGENT_ID": agentUUID}
	r.handed = testJWTWithAgent(otherUUID)
	if got := r.want("", 0, []string{`"images" : [ ]`}, "agents", "images", "list", "-o", "json"); !slices.Equal(got, []string{"GET /workspaces/agent/" + otherUUID + "/images"}) {
		t.Errorf("MCP token claim default asked %v", got)
	}

	// MCP Handed mode without agent claim requires explicit agent or --work.
	r.handed = testJWTWithAgent("")
	r.want("", 2, []string{"Name the agent"}, "agents", "images", "list")

	// Mutual exclusion.
	r.handed = ""
	r.want("", 2, []string{"not both"}, "agents", "images", "list", agentUUID, "--work", "qits-123")
}

func TestAgentsImagesPitchCLIAndMCP(t *testing.T) {
	const (
		agentUUID = "00000000-0000-4000-8000-0000000000a1"
		otherUUID = "00000000-0000-4000-8000-0000000000a2"
		imgPNG    = "019c0000-0000-7000-8000-000000000001.png"
		imgJPG    = "019c0000-0000-7000-8000-000000000002.jpg"
	)
	pitchResp := `201 {
		"version": 1,
		"note": "Tighter padding",
		"hasHtml": true,
		"width": 640,
		"height": 320,
		"imageSize": 4096,
		"htmlBytes": 24,
		"createdAt": "2026-12-31T19:35:00Z",
		"imagePath": "/var/tmp/qits-agent-images/` + agentUUID + `/019c0000-0000-7000-8000-000000000001.pitches/v1.png",
		"htmlPath": "/var/tmp/qits-agent-images/` + agentUUID + `/019c0000-0000-7000-8000-000000000001.pitches/v1.html"
	}`

	s := testkit.NewServices(t,
		"POST /workspaces/agent/"+agentUUID+"/images/"+imgPNG+"/pitches", pitchResp,
		"POST /workspaces/agent/"+agentUUID+"/images/"+imgJPG+"/pitches", pitchResp,
		"POST /workspaces/agent/"+otherUUID+"/images/"+imgPNG+"/pitches", `403 {"message":"You may only reach your own agent."}`,
	)
	r := &imageRun{t: t, services: s}

	dir := t.TempDir()
	htmlPath := filepath.Join(dir, "pitch.html")
	if err := os.WriteFile(htmlPath, []byte("<div>Tighter card</div>"), 0o600); err != nil {
		t.Fatal(err)
	}
	pngBytes := testPNGBytes(t)
	pngPath := filepath.Join(dir, "pitch.png")
	if err := os.WriteFile(pngPath, pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	badPNGPath := filepath.Join(dir, "not-a-png.png")
	if err := os.WriteFile(badPNGPath, []byte("not png data"), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. CLI with --html file, metadata overrides, and QITS_AGENT_ID default.
	r.extraEnv = map[string]string{"QITS_AGENT_ID": agentUUID}
	s.Asked()
	out, errs, exit := r.run("", "agents", "images", "pitch", "--image", imgPNG, "--html", htmlPath,
		"--note", "Tighter padding", "--width", "640", "--height", "320", "--backdrop", "#111111", "--color-scheme", "dark")
	if exit != 0 || errs != "" {
		t.Fatalf("pitch --html failed: exit=%d errs=%q out=%q", exit, errs, out)
	}
	for _, want := range []string{"version", "v1", "640x320", "hasHtml", "yes", "v1.png", "v1.html", "Tighter padding"} {
		if !strings.Contains(out, want) {
			t.Errorf("pitch output missing %q:\n%s", want, out)
		}
	}
	parseAskedBody := func(got []string, wantPrefix string) map[string]any {
		t.Helper()
		if len(got) != 1 || !strings.HasPrefix(got[0], wantPrefix+" ") {
			t.Fatalf("asked = %v, want prefix %q", got, wantPrefix)
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(strings.TrimPrefix(got[0], wantPrefix+" ")), &m); err != nil {
			t.Fatalf("unmarshal body: %v (%s)", err, got[0])
		}
		return m
	}
	gotBody := parseAskedBody(s.Asked(), "POST /workspaces/agent/"+agentUUID+"/images/"+imgPNG+"/pitches")
	if gotBody["html"] != "<div>Tighter card</div>" || gotBody["note"] != "Tighter padding" ||
		gotBody["width"] != float64(640) || gotBody["height"] != float64(320) ||
		gotBody["backdropColor"] != "#111111" || gotBody["colorScheme"] != "dark" {
		t.Errorf("unexpected pitch request body: %+v", gotBody)
	}

	// 2. Full container path in --image extracts basename and --html-stdin reads stdin.
	fullPath := "/var/tmp/qits-agent-images/" + agentUUID + "/" + imgJPG
	got := r.want("<section>From stdin</section>", 0, []string{`"version" : 1`},
		"agents", "images", "pitch", "--image", fullPath, "--html-stdin", "-o", "json")
	gotBody = parseAskedBody(got, "POST /workspaces/agent/"+agentUUID+"/images/"+imgJPG+"/pitches")
	if gotBody["html"] != "<section>From stdin</section>" {
		t.Errorf("stdin body mismatch: %+v", gotBody)
	}

	// --html-stdin on a TTY is refused.
	r.terminal = true
	r.want("", 2, []string{"needs HTML piped"}, "agents", "images", "pitch", "--image", imgPNG, "--html-stdin")
	r.terminal = false

	// 3. CLI with --png file encodes base64 PNG.
	got = r.want("", 0, []string{"v1"}, "agents", "images", "pitch", agentUUID, "--image", imgPNG, "--png", pngPath)
	gotBody = parseAskedBody(got, "POST /workspaces/agent/"+agentUUID+"/images/"+imgPNG+"/pitches")
	if gotBody["imageBase64"] != base64.StdEncoding.EncodeToString(pngBytes) {
		t.Errorf("--png body mismatch: %+v", gotBody)
	}

	// 4. 403 refusal for another agent does not falsely blame read-only qits:agent role.
	out, errs, exit = r.run("", "agents", "images", "pitch", "--agent", otherUUID, "--image", imgPNG, "--html-content", "<p>x</p>")
	if exit != 1 || !strings.Contains(errs, "only reach your own agent") || strings.Contains(errs, "reads but does not write") {
		t.Errorf("403 handling: exit=%d out=%q errs=%q", exit, out, errs)
	}

	// 5. MCP Handed mode: blocks local filesystem/stdin flags, accepts inline --html-content and --image-base64, resolves agent from JWT.
	r.extraEnv = map[string]string{"QITS_AGENT_ID": otherUUID} // must be ignored in Handed mode
	r.handed = testJWTWithAgent(agentUUID)
	r.want("", 2, []string{"not available on the MCP server"}, "agents", "images", "pitch", "--image", imgPNG, "--html", htmlPath)
	r.want("<p>x</p>", 2, []string{"not available on the MCP server"}, "agents", "images", "pitch", "--image", imgPNG, "--html-stdin")
	r.want("", 2, []string{"not available on the MCP server"}, "agents", "images", "pitch", "--image", imgPNG, "--png", pngPath)

	b64 := base64.StdEncoding.EncodeToString(pngBytes)
	got = r.want("", 0, []string{`"version" : 1`},
		"agents", "images", "pitch", "--image", imgPNG, "--html-content", "<p>MCP</p>", "--image-base64", b64, "-o", "json")
	gotBody = parseAskedBody(got, "POST /workspaces/agent/"+agentUUID+"/images/"+imgPNG+"/pitches")
	if gotBody["html"] != "<p>MCP</p>" || gotBody["imageBase64"] != b64 {
		t.Errorf("MCP inline body mismatch: %+v", gotBody)
	}

	// 6. Input validation errors (exit 2).
	r.handed = ""
	r.extraEnv = map[string]string{"QITS_AGENT_ID": agentUUID}
	r.want("", 2, []string{"Give HTML"}, "agents", "images", "pitch", "--image", imgPNG)
	r.want("", 2, []string{"not a valid capture id"}, "agents", "images", "pitch", "--image", "../bad.png", "--html-content", "<p>x</p>")
	r.want("", 2, []string{"not a valid capture id"}, "agents", "images", "pitch", "--image", "not-a-uuid.png", "--html-content", "<p>x</p>")
	r.want("", 2, []string{"at most one"}, "agents", "images", "pitch", "--image", imgPNG, "--html", htmlPath, "--html-content", "<p>x</p>")
	r.want("", 2, []string{"at most one"}, "agents", "images", "pitch", "--image", imgPNG, "--png", pngPath, "--image-base64", b64)
	r.want("", 2, []string{"not a PNG"}, "agents", "images", "pitch", "--image", imgPNG, "--png", badPNGPath)
	r.want("", 2, []string{"is a directory"}, "agents", "images", "pitch", "--image", imgPNG, "--png", dir)
	r.want("", 2, []string{"not valid base64"}, "agents", "images", "pitch", "--image", imgPNG, "--image-base64", "not!!!base64")
	r.want("", 2, []string{"does not contain a PNG"}, "agents", "images", "pitch", "--image", imgPNG, "--image-base64", base64.StdEncoding.EncodeToString([]byte("nope")))
	r.want("", 2, []string{"between 16 and 2048"}, "agents", "images", "pitch", "--image", imgPNG, "--html-content", "<p>x</p>", "--width", "8")
	r.want("", 2, []string{"between 16 and 2048"}, "agents", "images", "pitch", "--image", imgPNG, "--html-content", "<p>x</p>", "--height", "9999")
}
