package platform

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
)

// Socket opens a WebSocket with the caller's token. A refusal is that of Do.
// The caller closes it.
func (p *Platform) Socket(ctx context.Context, r Request) (*websocket.Conn, error) {
	r.Method = http.MethodGet
	request, err := p.request(ctx, r)
	if err != nil {
		return nil, err
	}
	timeout := AnswerTimeout
	socket, response, err := websocket.Dial(ctx, request.URL.String(), &websocket.DialOptions{
		HTTPClient: p.client(timeout), HTTPHeader: http.Header{"Authorization": request.Header["Authorization"]}})
	switch {
	case err == nil:
		return socket, nil
	case response == nil || response.StatusCode == http.StatusSwitchingProtocols:
		return nil, unreachable(request.URL, timeout, err)
	}
	text, _ := io.ReadAll(response.Body) // the library keeps the first bytes
	refused := refusal(r.Method, request.URL, response, text)
	refused.Message += needed(response.StatusCode, r.Roles)
	if said := p.explain(response.StatusCode, r.Roles); said != "" {
		refused.Message = said + "\n" + refused.Message
	}
	if response.StatusCode < 300 {
		refused.Message += ", not a WebSocket upgrade"
	}
	return nil, refused
}

// Ready says why no call to the app can be made: there is no credential or
// no address.
func (p *Platform) Ready(ctx context.Context, app string) error {
	request, err := p.request(ctx, Request{App: app, Method: http.MethodGet, Path: "/"})
	if err == nil && request.URL.Scheme != "https" && request.URL.Scheme != "http" {
		err = failure.Usagef("'%s' is not a usable %s address. Give an http or https URL.", request.URL, app)
	}
	return err
}

// Transient says whether the same call may work later: nothing answered, or
// the service failed.
func Transient(err error) bool {
	var refused *failure.Error
	return errors.As(err, &refused) && refused.Exit == failure.Failed && (refused.Status == 0 || refused.Status >= 500)
}
