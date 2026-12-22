package main

import (
	"io"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The real program: it serves until a signal, and only with a bearer.
func TestMCP(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "qits")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("%s %v", out, err)
	}
	missing := exec.Command(binary, "mcp")
	missing.Env = []string{}
	if out, _ := missing.CombinedOutput(); string(out) != "QITS_DOMAIN must name the platform.\n" || missing.ProcessState.ExitCode() != 2 {
		t.Errorf("%s %v", out, missing.ProcessState)
	}

	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := free.Addr().String()
	free.Close()
	server := exec.Command(binary, "mcp")
	server.Env = []string{"QITS_DOMAIN=example.invalid", "QITS_HTTP_ADDR=" + address, "QITS_TOKEN=x"}
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	defer server.Process.Kill()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if response, err := http.Get("http://" + address + "/q/health/ready"); err == nil {
			body, _ := io.ReadAll(response.Body)
			response.Body.Close()
			if response.StatusCode != 200 || !strings.Contains(string(body), `"UP"`) {
				t.Errorf("%d %s", response.StatusCode, body)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("it does not answer")
		}
	}
	response, err := http.Post("http://"+address+"/mcp", "application/json", strings.NewReader(`{}`))
	if err != nil || response.StatusCode != 401 {
		t.Error(response, err)
	}
	server.Process.Signal(syscall.SIGTERM)
	if err := server.Wait(); err != nil {
		t.Error(err)
	}
}
