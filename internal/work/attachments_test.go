package work

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/commandtest"
)

func TestHumanSize(t *testing.T) {
	for n, want := range map[int64]string{
		0:          "0 B",
		512:        "512 B",
		1024:       "1.0 KiB",
		1536:       "1.5 KiB",
		65536:      "64.0 KiB",
		1048576:    "1.0 MiB",
		2621440:    "2.5 MiB",
		1073741824: "1.0 GiB",
	} {
		if got := humanSize(n); got != want {
			t.Errorf("humanSize(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestDetailsAttachments(t *testing.T) {
	const smallAtt = `{"id":"att-1","filename":"shot.png","mimeType":"image/png","size":2048,"sha256":"aaa","large":false,"path":"/projects/api/work/qits-1/attachments/att-1/content","url":"https://projects.qits.example.test/projects/api/work/qits-1/attachments/att-1/content"}`
	const largeAtt = `{"id":"att-2","filename":"capture\u001b[31m.html","mimeType":"text/html","size":131072,"sha256":"bbb","large":true,"path":"/projects/api/work/qits-1/attachments/att-2/content","url":"https://projects.qits.example.test/projects/api/work/qits-1/attachments/att-2/content"}`

	w := clitest.New(t, Commands,
		"GET "+one, `{"id":"u1","qualifiedId":"qits-1","archetype":"TICKET","status":"IMPLEMENTING","title":"With files","attachments":[`+smallAtt+`,`+largeAtt+`]}`,
		"GET "+one+"/comments", `{}`,
		"GET "+one+"/children", `{}`)

	w.Want("", "work details --entity qits-1", 0,
		"Attachments (2):\n",
		"  att-1  shot.png  image/png  2.0 KiB\n",
		"    download: qits work attachments download --entity qits-1 --attachment att-1 --output <file>\n",
		"  att-2  capture.html  text/html  128.0 KiB  [large — search in it or read parts, do not read whole]\n",
		"    download: qits work attachments download --entity qits-1 --attachment att-2 --output <file>\n",
		"!\x1b",
	)

	out, _, exit := w.Run("", "work details --entity qits-1 -o json")
	if exit != 0 {
		t.Fatalf("exit %d: %s", exit, out)
	}
	for _, want := range []string{`"attachments"`, `"att-1"`, `"shot.png"`, `"large" : true`} {
		if !strings.Contains(out, want) {
			t.Errorf("json output missing %q:\n%s", want, out)
		}
	}
}

func TestAttachmentsAdd(t *testing.T) {
	const resp = `{"id":"att-1","filename":"shot.png","mimeType":"image/png","size":4,"sha256":"abcd","uploadedBy":"u1","uploadedByName":"dana","createdAt":"2026-12-29T12:00:00Z","large":false,"path":"/projects/api/work/qits-1/attachments/att-1/content","url":"https://projects.qits.example.test/projects/api/work/qits-1/attachments/att-1/content"}`
	s := testkit.NewServices(t, "POST "+one+"/attachments", "201 "+resp)
	file := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(file, []byte("\x89PNG"), 0o600); err != nil {
		t.Fatal(err)
	}

	got := commandtest.Run(Commands, s.Env(), "", "work", "attachments", "add", "--entity", "qits-1", "--file", file)
	if got.Exit != 0 || got.Err != "" || !strings.Contains(got.Out, "att-1") || !strings.Contains(got.Out, "shot.png") || !strings.Contains(got.Out, "4 B") {
		t.Fatalf("unexpected outcome: %+v", got)
	}
	asked := s.Asked()
	if len(asked) != 1 {
		t.Fatalf("expected 1 request, got %q", asked)
	}
	_, raw, _ := strings.Cut(asked[0], " {")
	var sent map[string]any
	if err := json.Unmarshal([]byte("{"+raw), &sent); err != nil {
		t.Fatalf("%q: %v", asked[0], err)
	}
	if sent["filename"] != "shot.png" || sent["dataBase64"] != base64.StdEncoding.EncodeToString([]byte("\x89PNG")) || sent["mimeType"] != nil {
		t.Errorf("unexpected payload: %+v", sent)
	}

	got = commandtest.Run(Commands, s.Env(), "", "work", "attachments", "add", "--entity", "qits-1", "--file", file, "--name", "custom.html", "--type", "text/html", "-o", "json")
	if got.Exit != 0 || !strings.Contains(got.Out, `"id" : "att-1"`) {
		t.Fatalf("unexpected json outcome: %+v", got)
	}
	asked = s.Asked()
	_, raw, _ = strings.Cut(asked[0], " {")
	sent = nil
	if err := json.Unmarshal([]byte("{"+raw), &sent); err != nil {
		t.Fatalf("%q: %v", asked[0], err)
	}
	if sent["filename"] != "custom.html" || sent["mimeType"] != "text/html" {
		t.Errorf("unexpected override payload: %+v", sent)
	}
}

func TestAttachmentsAddRefusals(t *testing.T) {
	s := testkit.NewServices(t)
	dir := t.TempDir()

	empty := filepath.Join(dir, "empty.txt")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	tooBig := filepath.Join(dir, "big.bin")
	if err := os.WriteFile(tooBig, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(tooBig, maxAttachmentBytes+1); err != nil {
		t.Fatal(err)
	}

	for path, want := range map[string]struct {
		exit int
		err  string
	}{
		filepath.Join(dir, "missing.txt"): {2, "Cannot read"},
		dir:                               {2, "is a directory"},
		empty:                             {1, "is empty (0 bytes). Nothing was sent."},
		tooBig:                            {1, "The file is larger than 10 MiB (10485760 bytes): it has 10485761 bytes. Nothing was sent."},
	} {
		got := commandtest.Run(Commands, s.Env(), "", "work", "attachments", "add", "--entity", "qits-1", "--file", path)
		if got.Exit != want.exit || !strings.Contains(got.Err, want.err) || got.Out != "" {
			t.Errorf("%s: got %+v, want exit %d containing %q", path, got, want.exit, want.err)
		}
	}
	if asked := s.Asked(); len(asked) != 0 {
		t.Errorf("expected no requests sent, got %q", asked)
	}

	// Missing required flags.
	if got := commandtest.Run(Commands, s.Env(), "", "work", "attachments", "add", "--entity", "qits-1"); got.Exit != 2 || !strings.Contains(got.Err, "--file") {
		t.Errorf("missing --file: %+v", got)
	}
}

func TestAttachmentsDownload(t *testing.T) {
	payload := []byte("<html><body>secret-attachment-bytes</body></html>")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case one + "/attachments/att-1/content":
			w.Header().Set("Content-Type", "text/html")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			_, _ = w.Write(payload)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"No such attachment"}`))
		}
	}))
	defer server.Close()
	env := map[string]string{
		"QITS_URL_PROJECTS": server.URL,
		"QITS_TOKEN":        "test-token",
	}

	dir := t.TempDir()
	dest := filepath.Join(dir, "capture.html")
	got := commandtest.Run(Commands, env, "", "work", "attachments", "download", "--entity", "qits-1", "--attachment", "att-1", "--output", dest)
	if got.Exit != 0 || got.Err != "" {
		t.Fatalf("download failed: %+v", got)
	}
	if strings.Contains(got.Out, "secret-attachment-bytes") {
		t.Fatalf("stdout must never contain attachment bytes, got %q", got.Out)
	}
	if strings.TrimSpace(got.Out) != dest {
		t.Errorf("stdout = %q, want %q", got.Out, dest)
	}
	written, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if string(written) != string(payload) {
		t.Errorf("file content = %q, want %q", written, payload)
	}

	// --output is required.
	if got := commandtest.Run(Commands, env, "", "work", "attachments", "download", "--entity", "qits-1", "--attachment", "att-1"); got.Exit != 2 || !strings.Contains(got.Err, "--output") {
		t.Errorf("missing --output: %+v", got)
	}
	// Directory --output is refused.
	if got := commandtest.Run(Commands, env, "", "work", "attachments", "download", "--entity", "qits-1", "--attachment", "att-1", "--output", dir); got.Exit != 2 || !strings.Contains(got.Err, "is a directory") {
		t.Errorf("directory --output: %+v", got)
	}
	// 404 is reported with exit 1.
	if got := commandtest.Run(Commands, env, "", "work", "attachments", "download", "--entity", "qits-1", "--attachment", "missing", "--output", filepath.Join(dir, "x")); got.Exit != 1 || !strings.Contains(got.Err, "404") {
		t.Errorf("404 download: %+v", got)
	}
}

func TestAttachmentsGeneratedCommands(t *testing.T) {
	const att = `{"id":"att-1","filename":"shot.png","mimeType":"image/png","size":2048,"sha256":"aaa","large":false,"createdAt":"2026-12-29T12:00:00Z","path":"/projects/api/work/qits-1/attachments/att-1/content","url":"https://projects.qits.example.test/projects/api/work/qits-1/attachments/att-1/content"}`
	w := clitest.New(t, Commands,
		"GET "+one+"/attachments", `{"attachments":[`+att+`]}`,
		"GET "+one+"/attachments/att-1", att,
		"DELETE "+one+"/attachments/att-1", "204 ",
	)
	w.Shipped = true

	asked(t, w, "", "work attachments list --entity qits-1", []string{"GET " + one + "/attachments"}, "att-1", "shot.png", "image/png")
	asked(t, w, "", "work attachments show --entity qits-1 --attachment att-1", []string{"GET " + one + "/attachments/att-1"}, "att-1", "shot.png", "https://projects.qits.example.test/projects/api/work/qits-1/attachments/att-1/content")
	asked(t, w, "", "work attachments delete --entity qits-1 --attachment att-1", []string{"DELETE " + one + "/attachments/att-1"})
}
