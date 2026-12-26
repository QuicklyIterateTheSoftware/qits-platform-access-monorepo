package platform

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
)

func TestSocket(t *testing.T) {
	status := 101
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer x" {
			t.Error("no token")
		}
		if r.Header.Get("User-Agent") != "qits/unknown" {
			t.Error(r.Header.Get("User-Agent"))
		}
		if status != 101 {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"message":"why"}`))
			return
		}
		if socket, err := websocket.Accept(w, r, nil); err == nil {
			_ = socket.Close(websocket.StatusNormalClosure, "")
		}
	}))
	defer server.Close()
	p := &Platform{Env: Env{"QITS_TOKEN": "x", "QITS_DNS_URL": server.URL, "QITS_EVENTS_URL": "http://127.0.0.1:1", "QITS_IDP_URL": "ftp://x"}}
	open := func(app string) error {
		socket, err := p.Socket(context.Background(), Request{App: app, Path: "/s"})
		if err == nil {
			_ = socket.CloseNow()
		}
		return err
	}
	if err := open("dns"); err != nil {
		t.Error(err)
	}
	for _, c := range []struct {
		status    int
		want      string
		transient bool
	}{{200, "answered HTTP 200: why, not a WebSocket upgrade", false}, {403, agentIsReadOnly + "\nYour roles do not allow this (HTTP 403)", false},
		{503, "answered HTTP 503: why", true}} {
		status = c.status
		if err := open("dns"); err == nil || !strings.Contains(err.Error(), c.want) || Transient(err) != c.transient {
			t.Error(c.status, err)
		}
	}
	if err := open("events"); err == nil || !strings.HasPrefix(err.Error(), "Cannot reach http://127.0.0.1:1/s: ") || !Transient(err) {
		t.Error(err)
	}
	if err := p.Ready(context.Background(), "dns"); err != nil {
		t.Error(err)
	}
	var refused *failure.Error
	if err := p.Ready(context.Background(), "idp"); !errors.As(err, &refused) || refused.Exit != failure.Usage || Transient(err) {
		t.Error(err)
	}
	if err := (&Platform{Env: Env{"QITS_PLATFORM": "true"}}).Ready(context.Background(), "dns"); err == nil || Transient(err) {
		t.Error(err)
	}
	if Transient(errors.New("x")) {
		t.Error("an unknown error is not transient")
	}
}
