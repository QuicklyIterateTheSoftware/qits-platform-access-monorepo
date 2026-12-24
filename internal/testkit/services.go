package testkit

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/coder/websocket"
)

// Services answers for every service of the platform.
type Services struct {
	*httptest.Server
	mu sync.Mutex
	// answers by "GET /path?query", or without the query. A text that begins
	// with a status, as in "404 {}", answers with it.
	answers map[string][]string
	asked   []string
	sockets map[string]func(*websocket.Conn)
}

// Handle gives a WebSocket at the path to f, and closes it after that.
func (s *Services) Handle(path string, f func(*websocket.Conn)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sockets == nil {
		s.sockets = map[string]func(*websocket.Conn){}
	}
	s.sockets[path] = f
}

// Socket is a WebSocket that says the text and ends well.
func (s *Services) Socket(path, text string) {
	s.Handle(path, func(c *websocket.Conn) {
		_ = c.Write(context.Background(), websocket.MessageText, []byte(text))
		_ = c.Close(websocket.StatusNormalClosure, "")
	})
}

// NewServices takes the answers in pairs: request, answer. A request named
// twice gets its answers in turn, then the last one again.
func NewServices(t *testing.T, answers ...string) *Services {
	s := &Services{answers: map[string][]string{}}
	for i := 0; i+1 < len(answers); i += 2 {
		s.answers[answers[i]] = append(s.answers[answers[i]], answers[i+1])
	}
	s.Server = httptest.NewServer(s)
	t.Cleanup(s.Close)
	return s
}

func (s *Services) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	socket := s.sockets[r.URL.Path]
	s.mu.Unlock()
	if socket != nil {
		if c, err := websocket.Accept(w, r, nil); err == nil {
			socket(c)
			_ = c.CloseNow()
		}
		return
	}
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	defer s.mu.Unlock()
	request := r.Method + " " + r.URL.RequestURI()
	s.asked = append(s.asked, strings.TrimSpace(request+" "+string(body)))
	key := request
	if _, known := s.answers[key]; !known {
		key, _, _ = strings.Cut(request, "?")
	}
	list := s.answers[key]
	if len(list) == 0 {
		w.WriteHeader(http.StatusNotImplemented)
		return
	}
	if len(list) > 1 {
		s.answers[key] = list[1:]
	}
	status, text := http.StatusOK, list[0]
	if code, rest, _ := strings.Cut(text, " "); len(code) == 3 && code[0] >= '2' && code[0] <= '5' {
		status, text = int(code[0]-'0')*100+int(code[1]-'0')*10+int(code[2]-'0'), rest
	}
	w.WriteHeader(status)
	_, _ = io.WriteString(w, text)
}

// Asked are the requests since the last call: method, address and body.
func (s *Services) Asked() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	asked := s.asked
	s.asked = nil
	return asked
}

// Env is an environment in which every service is this one.
func (s *Services) Env() map[string]string {
	env := map[string]string{"QITS_TOKEN": "made-up"}
	for _, app := range []string{"PROJECTS", "GITHOST", "RELEASE", "SYSTEM", "WORKSPACES", "MAINTENANCE", "ARTIFACTS",
		"EVENTS", "IDP", "DEPLOYMENTS", "DNS", "OBSERVABILITY", "ORCHESTRATOR", "EGRESS", "TOGGLES", "NETWORK_ACCESS", "CERTIFICATES", "NODES"} {
		env["QITS_"+app+"_URL"] = s.URL
	}
	return env
}
