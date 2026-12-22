package testkit

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// Remote is a service with a terminal behind a WebSocket.
type Remote struct {
	*httptest.Server
	t *testing.T
	// Refuse, when set, answers in place of the terminal.
	Refuse http.HandlerFunc
	opened chan *websocket.Conn
	Path   string // of the last connection
}

func NewRemote(t *testing.T) *Remote {
	r := &Remote{t: t, opened: make(chan *websocket.Conn, 16)}
	done := make(chan struct{})
	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if r.Refuse != nil {
			r.Refuse(w, q)
			return
		}
		if q.Header.Get("Authorization") != "Bearer made-up" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		r.Path = q.URL.Path
		socket, err := websocket.Accept(w, q, nil)
		if err != nil {
			t.Error(err)
			return
		}
		r.opened <- socket
		<-done // the connection lives as long as its handler
	}))
	t.Cleanup(r.Close)
	t.Cleanup(func() { close(done) })
	return r
}

// Connection is one attachment, as the service sees it.
type Connection struct {
	*websocket.Conn
	t *testing.T
}

// Next is the next connection that is opened.
func (r *Remote) Next() Connection {
	r.t.Helper()
	select {
	case socket := <-r.opened:
		return Connection{socket, r.t}
	case <-time.After(20 * time.Second):
		r.t.Fatal("no connection came")
	}
	return Connection{}
}

// Print sends the terminal's text.
func (c Connection) Print(text string) {
	c.t.Helper()
	if err := c.Write(context.Background(), websocket.MessageText, []byte(text)); err != nil {
		c.t.Fatal(err)
	}
}

// Message is what the attached side sends.
type Message struct {
	Type, Data string
	Cols, Rows int
}

// Get is the next message.
func (c Connection) Get() (m Message) {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, raw, err := c.Read(ctx)
	if err != nil {
		c.t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		c.t.Fatal(err)
	}
	return m
}

// Left waits for the close of the attached side, and is its code.
func (c Connection) Left() websocket.StatusCode {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for {
		if _, _, err := c.Read(ctx); err != nil {
			return websocket.CloseStatus(err)
		}
	}
}
