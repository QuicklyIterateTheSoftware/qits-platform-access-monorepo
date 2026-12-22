package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSbom(t *testing.T) {
	dir := t.TempDir()
	java, out := filepath.Join(dir, "java.json"), filepath.Join(dir, "out.json")
	os.WriteFile(java, []byte(`{"bomFormat":"CycloneDX","version":1,"metadata":{"component":{"bom-ref":"app"}},
		"components":[{"bom-ref":"a"}],"dependencies":[{"ref":"a"},{"ref":"app","dependsOn":["a"]}]}`), 0o600)
	self, err := os.Executable() // built from the same modules
	if err != nil {
		t.Fatal(err)
	}
	if err := sbom(java, self, out); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(out)
	var got struct {
		BomFormat  string
		Components []struct {
			Ref  string `json:"bom-ref"`
			Purl string
		}
		Dependencies []struct {
			Ref       string
			DependsOn []string
		}
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.BomFormat != "CycloneDX" || got.Components[0].Ref != "a" || len(got.Components) < 2 ||
		!strings.HasPrefix(got.Components[1].Purl, "pkg:golang/std@1.") ||
		len(got.Dependencies) != 2 || len(got.Dependencies[1].DependsOn) != len(got.Components) {
		t.Error(string(raw))
	}

	os.WriteFile(java, []byte(`{}`), 0o600)
	if err := sbom(java, self, out); err == nil {
		t.Error("a document without a program")
	}
	if err := sbom(java, java, out); err == nil {
		t.Error("no Go binary")
	}
}

func TestPackNeedsTheBinary(t *testing.T) {
	if err := pack(filepath.Join(t.TempDir(), "none"), t.TempDir()); err == nil {
		t.Error("packed nothing")
	}
}
