//go:build javacli

package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// streaming runs a program until stdout or stderr holds the text, does what
// then says, and stops it with Ctrl-C.
func streaming(t *testing.T, path, service, until string, then func(errs string), args ...string) outcome {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, path, args...)
	home := t.TempDir()
	command.Env = []string{"HOME=" + home, "XDG_CACHE_HOME=" + home, "QITS_TOKEN=made-up", "QITS_DOMAIN=example.org", "QITS_NETWORK_ACCESS_PROXY=off", "TZ=UTC",
		"QITS_EVENTS_URL=" + service, "QITS_OBSERVABILITY_URL=" + service, "QITS_EGRESS_URL=" + service, "QITS_ARTIFACTS_URL=" + service, "QITS_MAINTENANCE_URL=" + service}
	out, errs := &strings.Builder{}, &strings.Builder{}
	seen := make(chan struct{}, 100)
	watch := func(into *strings.Builder, from io.Reader, done chan<- struct{}) {
		buffer := make([]byte, 64<<10)
		for {
			n, err := from.Read(buffer)
			into.Write(buffer[:n])
			if until != "" && strings.Contains(into.String(), until) {
				select {
				case seen <- struct{}{}:
				default:
				}
			}
			if err != nil {
				done <- struct{}{}
				return
			}
		}
	}
	stdout, _ := command.StdoutPipe()
	stderr, _ := command.StderrPipe()
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{}, 2)
	go watch(out, stdout, done)
	go watch(errs, stderr, done)
	if until != "" {
		select {
		case <-seen:
			if then != nil {
				then(errs.String())
			}
			_ = command.Process.Signal(syscall.SIGINT)
		case <-ctx.Done():
			t.Errorf("%s: no %q", path, until)
		}
	}
	<-done
	<-done
	_ = command.Wait()
	return outcome{out.String(), errs.String(), command.ProcessState.ExitCode()}
}

var (
	stamp   = regexp.MustCompile(`(?m)^\d{4}-\S+ `)
	details = regexp.MustCompile(`\((IOException|EOF|unexpected EOF|failed to|ConnectionReset)[^\n]*?\);`)
)

// notes are what a stream says, without the times and each language's words
// for a lost connection.
func notes(text, service string) string {
	text = stamp.ReplaceAllString(text, "")
	text = strings.ReplaceAll(strings.ReplaceAll(text, service, "<service>"), "ws"+strings.TrimPrefix(service, "http"), "<service>")
	return regexp.MustCompile(`(dropped|closed the socket) \([^\n]*?\);`).ReplaceAllString(details.ReplaceAllString(text, "(...);"), "$1 (...);")
}

// Both print the same records, connect again after the same losses, and end
// alike on Ctrl-C and on a refusal.
func TestTheStreamsOfJavaAndGo(t *testing.T) {
	javaCLI, goCLI := binaries(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := calls.Add(1)
		if call == 2 {
			w.WriteHeader(503)
			return
		}
		switch {
		case strings.Contains(r.URL.RawQuery, "Refused"):
			w.WriteHeader(403)
		case r.URL.Path == "/events/api/stream":
			fmt.Fprint(w, ": hi\n\ndata: {\"name\":\"A\",\"payload\":\"{\\\"n\\\":[1,2.5,null]}\",\"text\":\"ü <a>\"}\n\n")
			if call > 2 {
				fmt.Fprint(w, "data: last\n\n")
			}
			w.(http.Flusher).Flush()
			if call > 2 {
				<-r.Context().Done()
			}
		case r.URL.Path == "/observability/stream":
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer c.CloseNow()
			_, raw, _ := c.Read(r.Context())
			if strings.Contains(string(raw), "refuse") {
				_ = c.Write(r.Context(), websocket.MessageText, []byte(`{"error":"not so"}`))
				_, _, _ = c.Read(r.Context())
				return
			}
			_ = c.Write(r.Context(), websocket.MessageText, []byte(`{"dropped":2}`))
			_ = c.Write(r.Context(), websocket.MessageText, []byte(`{"kind":"log","filters":`+string(raw)+`,"record":{"epochNanos":1767323045006000000,"severityNumber":9,"body":"x\ty"}}`))
			if call > 2 {
				_ = c.Write(r.Context(), websocket.MessageText, []byte(`{"kind":"span","record":{"name":"last"}}`))
				_, _, _ = c.Read(r.Context())
				return
			}
			_ = c.Close(websocket.StatusGoingAway, "redeploy")
		}
	}))
	defer server.Close()
	for _, c := range []struct {
		until string
		args  []string
	}{
		{`"last"`, []string{"events", "--filter", "A,B"}},
		{"", []string{"events", "--filter", "Refused"}},
		{"last", []string{"observe", "--filter", "kind=log body~\"a b\""}},
		{"last", []string{"observe", "--filter", "*", "-o", "json"}},
		{"", []string{"observe", "--filter", "body=refuse"}},
	} {
		var got [2]outcome
		for i, path := range []string{javaCLI, goCLI} {
			calls.Store(0)
			if c.until == "" {
				calls.Store(2)
			}
			got[i] = streaming(t, path, server.URL, c.until, nil, c.args...)
			got[i].err = notes(got[i].err, server.URL)
		}
		got[1].err = strings.ReplaceAll(got[1].err, "to the observability service", "to <service>/observability/stream")
		if got[0] != got[1] {
			t.Errorf("%s\njava %+v\n  go %+v", c.args, got[0], got[1])
		}
	}
}

// The same bytes go both ways through the listener.
func TestTheForwardOfJavaAndGo(t *testing.T) {
	javaCLI, goCLI := binaries(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		remote := websocket.NetConn(r.Context(), c, websocket.MessageBinary)
		_, _ = io.Copy(remote, remote)
	}))
	defer server.Close()
	big := strings.Repeat("0123456789", 50_000)
	for _, path := range []string{javaCLI, goCLI} {
		got := streaming(t, path, server.URL, "listening on", func(errs string) {
			address := regexp.MustCompile(`listening on ([^, ]+)`).FindStringSubmatch(errs)
			c, err := net.Dial("tcp", address[1])
			if err != nil {
				t.Error(err)
				return
			}
			defer c.Close()
			_ = c.SetDeadline(time.Now().Add(20 * time.Second))
			go func() { _, _ = io.WriteString(c, big) }()
			back := make([]byte, len(big))
			if _, err := io.ReadFull(c, back); err != nil || string(back) != big {
				t.Errorf("%s: other bytes came back: %v", path, err)
			}
		}, "egress", "forward", "--listen", "127.0.0.1:0")
		if got.exit != 0 || !strings.HasSuffix(got.err, "stopped\n") {
			t.Errorf("%s: %+v", path, got)
		}
	}
}

// Both write the same files and say the same.
func TestTheDownloadsOfJavaAndGo(t *testing.T) {
	javaCLI, goCLI := binaries(t)
	var jar bytes.Buffer
	z := zip.NewWriter(&jar)
	for _, name := range []string{"pacts/c_p.json", "pacts/x/c_p.json", "pacts/c_q.json"} {
		file, _ := z.Create(name)
		_, _ = io.WriteString(file, name)
	}
	_ = z.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/artifacts/api/repositories/apk/apks/a/versions":
			fmt.Fprintf(w, `{"versions":[{"version":"2","digest":"sha256:%x"},{"version":"1","digest":"sha256:%064d"}]}`, sha256.Sum256([]byte("APK")), 0)
		case "/artifacts/apk/a/2", "/artifacts/apk/a/1":
			fmt.Fprint(w, "APK")
		case "/maintenance/api/deployed-pacts":
			fmt.Fprint(w, `{"provider":"p","pacts":[{"consumerRepository":"c","groupId":"eu.x","artifactId":"c-pacts","pactVersion":"1","deployedVersions":["2","3"]}]}`)
		case "/artifacts/maven/maven/eu/x/c-pacts/1/c-pacts-1.jar":
			_, _ = w.Write(jar.Bytes())
		default:
			t.Error(r.URL)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	for _, args := range [][]string{
		{"artifacts", "apk", "download", "--name", "a"},
		{"artifacts", "apk", "download", "--name", "a", "--version", "1"},
		{"artifacts", "apk", "download", "--name", "a", "--version", "3"},
		{"artifacts", "fetch", "deployed-pacts", "--provider", "p"},
		{"artifacts", "fetch", "deployed-pacts", "--provider", "p", "-o", "json"},
		{"artifacts", "fetch", "deployed-pacts", "--provider", "q/r"},
	} {
		var got [2]outcome
		var files [2]string
		for i, path := range []string{javaCLI, goCLI} {
			folder := t.TempDir()
			got[i] = streaming(t, path, server.URL, "", nil, append(args, "--out", folder)...)
			got[i].out, got[i].err = strings.ReplaceAll(got[i].out, folder, "<out>"), strings.ReplaceAll(got[i].err, folder, "<out>")
			_ = filepath.Walk(folder, func(file string, info os.FileInfo, _ error) error {
				if info != nil && !info.IsDir() {
					text, _ := os.ReadFile(file)
					files[i] += strings.TrimPrefix(file, folder) + "=" + string(text) + "\n"
				}
				return nil
			})
		}
		if got[0] != got[1] || files[0] != files[1] {
			t.Errorf("%s\njava %+v %s\n  go %+v %s", args, got[0], files[0], got[1], files[1])
		}
	}
}
