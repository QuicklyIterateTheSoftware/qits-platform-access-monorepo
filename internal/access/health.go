package access

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"
)

// Health is what the companion says of itself; Status 0 is no answer.
type Health struct {
	Status int
	Body   string
}

func (h Health) OK() bool { return h.Status == http.StatusOK }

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
