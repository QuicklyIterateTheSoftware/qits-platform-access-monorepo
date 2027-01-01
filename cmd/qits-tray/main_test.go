package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/tray"
)

func TestCrossCompileWindowsGUI(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "qits-tray.exe")
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags", "-s -w -H=windowsgui -X main.version=2027.101.120000", "-o", outPath, ".")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=windows", "GOARCH=amd64")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("GOOS=windows cross-compile failed: %v\n%s", err, out)
	}
	if err := tray.ValidatePE32PlusGUIFile(outPath); err != nil {
		t.Fatalf("cross-compiled binary failed PE32+ GUI check: %v", err)
	}
}
