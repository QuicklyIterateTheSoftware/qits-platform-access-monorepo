package platform

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

func TestWho(t *testing.T) {
	home := testkit.SignIn(t, "https://idp.qits.example.org/idp", -time.Minute, time.Hour)
	p := &Platform{Env: Env{"XDG_CONFIG_HOME": home}}
	if got := p.Home() + ", " + p.Who(); got != "qits.example.org, signed in" {
		t.Error(got) // access-0 says nothing
	}
	file := filepath.Join(home, "qits", "t.json")
	raw, _ := os.ReadFile(file)
	for claims, want := range map[string]string{
		`{"sub":"1","name":"Jan","preferred_username":"jan"}`: "signed in as jan",
		`{"sub":"1"}`: "signed in as 1",
	} {
		token := "h." + base64.RawURLEncoding.EncodeToString([]byte(claims)) + ".s"
		if err := os.WriteFile(file, []byte(strings.Replace(string(raw), "access-0", token, 1)), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := p.Who(); got != want {
			t.Errorf("%s: %s", claims, got)
		}
	}
	p.Now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	if got := p.Who(); got != "not signed in" {
		t.Error("the session ended:", got)
	}
	if got := (&Platform{Env: Env{"QITS_TOKEN": "x", "QITS_TOKEN_SUBJECT": "ws-1"}}).Who(); got != "agent (qits:agent) via token ws-1" {
		t.Error(got)
	}
	admin := "h." + base64.RawURLEncoding.EncodeToString([]byte(`{"groups":["qits:agent","qits:admin-agent"]}`)) + ".s"
	if got := (&Platform{Env: Env{"QITS_TOKEN": admin}}).Who(); got != "admin agent (qits:admin-agent) via token workspace" {
		t.Error(got)
	}
}
