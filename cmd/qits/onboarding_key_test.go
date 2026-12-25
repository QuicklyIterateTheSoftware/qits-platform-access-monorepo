package main

import (
	"crypto/ed25519"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-integrations-golib/downloadkey"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/machine"
)

// keyedToken is a token of the new shape, the way qits-onboarding mints one,
// and its download key.
func keyedToken(kind string, n byte) (token, key string) {
	seed := make([]byte, ed25519.SeedSize)
	id := [16]byte{n}
	key = downloadkey.Issue(ed25519.NewKeyFromSeed(seed), id, time.Unix(4102444800, 0))
	return "qits_onb_" + kind + "_" + key + "~" + strings.Repeat("x", 43), key
}

// The three requests to the public host, in the order they are made.
var publicCalls = []string{"GET /artifacts/public/companion/latest.json", "GET /artifacts/public/companion/latest ", "POST /onboarding/redeem"}

// onboardingCalls are the requests of one `qits onboarding` to the public host,
// in their order.
func onboardingCalls(t *testing.T, program string, setup func(*machine.Machine)) []string {
	t.Helper()
	m := machine.New(t, program)
	onboard(m)
	m.Write("state/docker.inspect.once", "1\n", 0o644) // the companion is not in Docker yet
	setup(m)
	result := m.Run("", "onboarding", "--name", "lap")
	if result.Exit != 0 {
		t.Fatalf("exit %d\n%s%s", result.Exit, result.Out, result.Err)
	}
	if strings.Contains(result.Out+result.Err, "qk1.") {
		t.Errorf("onboarding prints the download key:\n%s%s", result.Out, result.Err)
	}
	var calls []string
	for _, request := range result.Requests {
		for _, call := range publicCalls {
			if strings.HasPrefix(request+" ", call) {
				calls = append(calls, request)
			}
		}
	}
	if len(calls) != len(publicCalls) {
		t.Fatalf("the requests to the public host are %q\nall: %q\nstarted: %q\n%s", calls, result.Requests, result.Started, result.Err)
	}
	for i, call := range publicCalls {
		if !strings.HasPrefix(calls[i]+" ", call) {
			t.Errorf("request %d is %q, want %s: every download comes before the redeem", i+1, calls[i], call)
		}
	}
	return calls
}

// Every request to the public host carries the token's download key, the
// companion's downloads before the redeem (qits-5197).
func TestOnboardingSendsTheDownloadKey(t *testing.T) {
	program := goBinary(t)
	token, key := keyedToken("d", 1)
	_, other := keyedToken("d", 2)
	cases := []struct {
		name  string
		setup func(*machine.Machine)
		want  string // the header on each, "" for none
	}{
		{"a token with its key", func(m *machine.Machine) { m.Env["QITS_ONBOARDING_TOKEN"] = token }, key},
		{"the token's key wins over the script's", func(m *machine.Machine) {
			m.Env["QITS_ONBOARDING_TOKEN"] = token
			m.Env["QITS_ONBOARDING_KEY"] = other
		}, key},
		{"an old token sends none", func(*machine.Machine) {}, ""},
		{"an old token with the script's key", func(m *machine.Machine) { m.Env["QITS_ONBOARDING_KEY"] = key }, key},
		{"no key of a wrong form", func(m *machine.Machine) { m.Env["QITS_ONBOARDING_KEY"] = "qk1.nonsense" }, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			for _, call := range onboardingCalls(t, program, c.setup) {
				if got := strings.Contains(call, "[Qits-Key "); got != (c.want != "") || c.want != "" && !strings.Contains(call, "[Qits-Key "+c.want+"]") {
					t.Errorf("%s: want the key %v", strings.SplitN(call, " [", 2)[0], c.want != "")
				}
			}
		})
	}
}

// The hint to join again shows the line a mint answers, with the key's place.
func TestOffboardingHintNamesTheKey(t *testing.T) {
	scene := machineScene{setup: everything, steps: []machineStep{{"", "offboarding --yes", 0,
		"curl -fsSL -H 'Qits-Key: <key>' https://public.qits.example.test/onboarding | QITS_ONBOARDING_TOKEN=<token> sh"}}}
	playMachine(t, goBinary(t), scene)
}
