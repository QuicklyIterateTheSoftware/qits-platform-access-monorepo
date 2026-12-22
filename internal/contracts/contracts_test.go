// Package contracts checks pacts/, what the commands ask each service.
package contracts

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const consumer = "qits-platform-access-monorepo"

// The Java CLI recorded the pacts, and nothing writes them again. So this
// checks what the release refuses: a file that release.yml does not name, or
// a call without its operation. The platform runs a test of this name when a
// Go repository has pacts, and fails without one.
func TestOwnPacts(t *testing.T) {
	raw, err := os.ReadFile("../../.config/qits/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	var release struct {
		Contracts struct {
			Application string
			Pacts       map[string]any
		}
	}
	if err := yaml.Unmarshal(raw, &release); err != nil {
		t.Fatal(err)
	}
	if release.Contracts.Application != consumer {
		t.Error("the application is", release.Contracts.Application)
	}
	files, err := filepath.Glob("../../pacts/*")
	if err != nil {
		t.Fatal(err)
	}
	var providers []string
	for _, file := range files {
		provider := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(file), consumer+"_"), ".json")
		providers = append(providers, provider)
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		type name struct{ Name string }
		var pact struct {
			Consumer, Provider name
			Interactions       []struct {
				Description string
				Comments    struct {
					References map[string]struct{ OperationID string }
				}
			}
		}
		if err := json.Unmarshal(raw, &pact); err != nil {
			t.Errorf("%s: %v", file, err)
		}
		if pact.Consumer.Name != consumer || pact.Provider.Name != provider || len(pact.Interactions) == 0 {
			t.Errorf("%s: %d calls of %q to %q", file, len(pact.Interactions), pact.Consumer.Name, pact.Provider.Name)
		}
		for _, call := range pact.Interactions {
			if call.Comments.References["qits-call"].OperationID == "" {
				t.Errorf("%s: %q names no operation", file, call.Description)
			}
		}
	}
	if declared := slices.Sorted(maps.Keys(release.Contracts.Pacts)); !slices.Equal(declared, slices.Sorted(slices.Values(providers))) {
		t.Errorf("release.yml names %v, pacts/ has %v", declared, providers)
	}
}
