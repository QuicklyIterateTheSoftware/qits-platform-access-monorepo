package access

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// Health is what the companion says of itself; Status 0 is no answer.
type Health struct {
	Status int
	Body   string
}

func (h Health) OK() bool { return h.Status == http.StatusOK }

// Node is what the agent of a node says at the same address. The companion
// names no node.
type Node struct{ Name, Domain string }

var domainForm = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// Node is whose proxy answered; ok is false for the companion.
func (h Health) Node() (node Node, ok bool) {
	var said struct{ Node, Domain string }
	if json.Unmarshal([]byte(h.Body), &said) != nil || said.Node == "" {
		return Node{}, false
	}
	if !domainForm.MatchString(said.Domain) {
		said.Domain = ""
	}
	return Node{said.Node, said.Domain}, true
}

// Companion says whether the companion answered: it names its peer. Anything
// else at its port is some program of this machine.
func (h Health) Companion() bool {
	var said struct{ PeerID *string }
	return json.Unmarshal([]byte(h.Body), &said) == nil && said.PeerID != nil
}

const healthTimeout = 3 * time.Second

// Healthy asks the companion's /healthz, on this machine and without a token.
func Healthy(ctx context.Context, proxy string) Health {
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(strings.TrimSpace(proxy), "/")+"/healthz", nil)
	if err != nil {
		return Health{}
	}
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return Health{}
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 2000))
	if err != nil {
		return Health{}
	}
	return Health{response.StatusCode, string(body)}
}
