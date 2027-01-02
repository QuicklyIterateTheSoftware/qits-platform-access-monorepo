package mcpserver

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"qits.wohlben.eu/qits-integrations-golib/auth"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

var key = sync.OnceValue(func() *rsa.PrivateKey {
	made, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return made
})

// world is a fake platform with an idp and the service parts, and the server
// in front of it.
type world struct {
	t      *testing.T
	server *server
	http   *httptest.Server
	idp    string

	mu     sync.Mutex
	spec   string
	answer http.HandlerFunc
	calls  []string // subject, method, path and body
	specs  []string // the subjects that read the spec
}

// newWorld serves the commands of testdata/parts.yml.
func newWorld(t *testing.T, hand ...handwritten.Command) *world {
	raw, err := os.ReadFile("../index/testdata/parts.yml")
	if err != nil {
		t.Fatal(err)
	}
	part, _, err := index.FromSpec("parts", raw)
	if err != nil {
		t.Fatal(err)
	}
	w := newWorldOf(t, []index.Part{part}, hand...)
	w.spec = string(raw)
	return w
}

// newWorldOf serves the commands of these services. One server stands for all.
func newWorldOf(t *testing.T, services []index.Part, hand ...handwritten.Command) *world {
	// What a process may hold must not reach a call.
	t.Setenv("QITS_TOKEN", "the process's own")
	w := &world{t: t, answer: func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"id":1}`) }}
	idp := httptest.NewServer(http.HandlerFunc(w.serveIdp))
	t.Cleanup(idp.Close)
	w.idp = idp.URL
	parts := httptest.NewServer(http.HandlerFunc(w.serveParts))
	t.Cleanup(parts.Close)

	process := platform.ProcessEnv()
	process["QITS_PARTS_URL"], process["QITS_SYSTEM_URL"], process["QITS_DNS_URL"] = parts.URL, parts.URL, "http://127.0.0.1:1"
	process["QITS_PROJECTS_URL"], process["QITS_NODES_URL"] = parts.URL, parts.URL
	for _, s := range services {
		if s.Service != "" {
			process[platform.Variable(s.Service)] = parts.URL
		}
	}
	own := &auth.ClientCredentials{TokenURL: idp.URL + "/token", ClientID: "mcp", ClientSecret: "secret"}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	w.server = newServer("test", "1", environment(process), index.Index{Services: services}, hand, log)
	w.server.own = own.Token
	w.http = httptest.NewServer(w.server.routes(&auth.Normalizer{Validator: &auth.Validator{IdpURL: idp.URL}, Client: own, Log: log}))
	t.Cleanup(w.http.Close)
	return w
}

func (w *world) token(subject, audience string) string {
	made := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{"iss": w.idp, "sub": subject, "aud": audience,
		"groups": []string{"qits:admin"}, "exp": time.Now().Add(time.Hour).Unix()})
	made.Header["kid"] = "1"
	signed, err := made.SignedString(key())
	if err != nil {
		w.t.Error(err)
	}
	return signed
}

func (w *world) serveIdp(rw http.ResponseWriter, r *http.Request) {
	number := base64.RawURLEncoding.EncodeToString
	var answer any
	switch r.URL.Path {
	case "/.well-known/openid-configuration":
		answer = map[string]any{"issuer": w.idp, "jwks_uri": w.idp + "/jwks"}
	case "/jwks":
		answer = map[string]any{"keys": []any{map[string]any{"kty": "RSA", "kid": "1", "use": "sig",
			"n": number(key().N.Bytes()), "e": number(big.NewInt(int64(key().E)).Bytes())}}}
	case "/token":
		answer = map[string]any{"access_token": w.token("mcp", "qits-platform"), "expires_in": 3600}
	case "/api/tokens/introspect":
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "qits_tok_good") {
			http.Error(rw, `{"error":"not_found"}`, 404)
			return
		}
		answer = map[string]any{"accessToken": w.token("agent", "qits-platform"), "expiresIn": 3600}
	default:
		rw.WriteHeader(404)
		return
	}
	_ = json.NewEncoder(rw).Encode(answer)
}

func (w *world) serveParts(rw http.ResponseWriter, r *http.Request) {
	subject := "?"
	var claims jwt.RegisteredClaims
	if _, _, err := jwt.NewParser().ParseUnverified(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), &claims); err == nil {
		subject = claims.Subject
	}
	w.mu.Lock()
	if r.URL.Path == "/parts/q/openapi" {
		w.specs = append(w.specs, subject)
		fmt.Fprint(rw, w.spec)
		w.mu.Unlock()
		return
	}
	body, _ := io.ReadAll(r.Body)
	w.calls = append(w.calls, strings.TrimSpace(subject+" "+r.Method+" "+r.RequestURI+" "+string(body)))
	answer := w.answer
	w.mu.Unlock()
	r.Header.Set("Subject", subject)
	answer(rw, r)
}

// seen are the calls since the last time.
func (w *world) seen() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	calls := strings.Join(w.calls, "\n")
	w.calls = nil
	return calls
}

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

// connect is a client of the SDK, at a path such as /mcp.
func (w *world) connect(path, token, version string) *mcp.ClientSession {
	w.t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint: w.http.URL + path, HTTPClient: &http.Client{Transport: bearer(token)}, DisableStandaloneSSE: true},
		&mcp.ClientSessionOptions{ProtocolVersion: version})
	if err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(func() { session.Close() })
	return session
}

func (w *world) alice() *mcp.ClientSession {
	return w.connect("/mcp", w.token("alice", "qits-platform"), "")
}

// call is the texts of the result, each on lines of its own.
func call(t *testing.T, session *mcp.ClientSession, name, arguments string) (string, bool) {
	t.Helper()
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: json.RawMessage(arguments)})
	if err != nil {
		t.Errorf("%s: %v", name, err)
		return "", false
	}
	var texts []string
	for _, content := range result.Content {
		texts = append(texts, content.(*mcp.TextContent).Text)
	}
	return strings.Join(texts, "|"), result.IsError
}
