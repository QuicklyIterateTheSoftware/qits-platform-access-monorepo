package tapes

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/golden"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/session"
)

// domain is the made-up platform's. The program finds it as a workstation
// finds the real one, through the network-access companion. So its addresses
// on the screen are those of a platform, and never a port that changes.
const domain = "example.test"

// Clock is the time at which every recording plays, near to the times in the
// golden masters. The program under test is built with it.
const Clock = "2026-01-01T12:00:00Z"

// token is nobody's: it has no signature.
var token = "e30." + base64.RawURLEncoding.EncodeToString([]byte(`{"preferred_username":"jordan","groups":["qits:admin"]}`)) + ".none"

// fake is the companion and every service behind it.
type fake struct {
	net.Listener
	server *http.Server

	mu     sync.Mutex
	states []string          // of the golden masters, the first that answers
	own    map[string][]byte // the tape's answers, by method and path
	lines  chan line         // each stream and socket that was opened
	wrong  []string          // what makes the recording worthless
}

func newFake() (*fake, error) {
	identity, err := certificate()
	if err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	f := &fake{Listener: listener, own: map[string][]byte{}, lines: make(chan line, 16)}
	f.server = &http.Server{Handler: f, ErrorLog: log.New(io.Discard, "", 0)}
	go func() {
		_ = f.server.Serve(&tunnels{listener, &tls.Config{Certificates: []tls.Certificate{identity.pair}}})
	}()
	return f, nil
}

func (f *fake) close() { _ = f.server.Close() }

// tunnels gives the server the TLS connections that go through the companion.
type tunnels struct {
	net.Listener
	config *tls.Config
}

func (t *tunnels) Accept() (net.Conn, error) {
	connection, err := t.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &tunnel{Conn: connection, config: t.config}, nil
}

// tunnel answers the CONNECT at its first use, so that Accept waits for nobody.
type tunnel struct {
	net.Conn
	config *tls.Config
	once   sync.Once
	inner  *tls.Conn
	err    error
}

func (t *tunnel) open() (*tls.Conn, error) {
	t.once.Do(func() {
		request, err := http.ReadRequest(bufio.NewReader(t.Conn))
		if err == nil && request.Method != http.MethodConnect {
			err = errors.New("no CONNECT")
		}
		if err == nil {
			_, err = io.WriteString(t.Conn, "HTTP/1.1 200 OK\r\n\r\n")
		}
		t.inner, t.err = tls.Server(t.Conn, t.config), err
	})
	return t.inner, t.err
}

func (t *tunnel) Read(into []byte) (int, error) {
	inner, err := t.open()
	if err != nil {
		return 0, err
	}
	return inner.Read(into)
}

func (t *tunnel) Write(from []byte) (int, error) {
	inner, err := t.open()
	if err != nil {
		return 0, err
	}
	return inner.Write(from)
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasSuffix(r.URL.Path, "/q/openapi") {
		w.WriteHeader(http.StatusNotModified) // the commands are those of this checkout
		return
	}
	f.mu.Lock()
	own := f.own[r.Method+" "+r.URL.Path]
	f.mu.Unlock()
	switch {
	case own != nil:
		_, _ = w.Write(own)
		return
	case r.URL.Path == "/dns/api/records": // for an unknown command: which services are there?
		w.WriteHeader(http.StatusNotFound)
		return
	case r.Header.Get("Upgrade") == "websocket" || r.Header.Get("Accept") == "text/event-stream":
		f.keep(w, r)
		return
	}
	answer, err := f.find(r)
	if err != nil {
		f.mu.Lock()
		f.wrong = append(f.wrong, err.Error())
		f.mu.Unlock()
		w.WriteHeader(http.StatusNotImplemented)
		return
	}
	content, kind := answer.Answer, "application/json"
	var text string
	if json.Unmarshal(content, &text) == nil { // a golden master writes a plain text so
		content, kind = []byte(text), "text/plain"
	}
	w.Header().Set("Content-Type", kind)
	w.WriteHeader(answer.Status)
	_, _ = w.Write(content)
}

// find takes an answer of the tape's states, else any recorded success.
func (f *fake) find(r *http.Request) (*golden.Recording, error) {
	if r.Header.Get("Authorization") != "Bearer "+token {
		return nil, fmt.Errorf("%s %s came without the caller's token", r.Method, r.URL)
	}
	app, _, _ := strings.Cut(r.Host, ".")
	all, err := recordings(app)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", r.Method, r.URL, err)
	}
	f.mu.Lock()
	states := f.states
	f.mu.Unlock()
	path := slot(r.URL.EscapedPath())
	var body any // stays nil when there is none
	_ = json.NewDecoder(r.Body).Decode(&body)
	// /work/archetypes is no /work/{id}.
	if named := slices.DeleteFunc(slices.Clone(all), func(one *golden.Recording) bool { return one.Template != path }); len(named) > 0 {
		all = named
	}
	for _, state := range states {
		if best := in(state, all, r, path, body); best != nil {
			return best, nil
		}
	}
	best := golden.Find(all, r.Method, path, "", r.URL.Query())
	if best == nil {
		return nil, fmt.Errorf("no golden master of %s answers %s %s", app, r.Method, path)
	}
	return best, nil
}

// in is the state's answer, a refusal too, that fits the request best.
func in(state string, all []*golden.Recording, r *http.Request, path string, body any) (best *golden.Recording) {
	most := 0
	for _, one := range all {
		same := golden.Same(one.Path, path)
		if one.State != state || one.Method != r.Method || !same && !golden.Fits(one.Template, path) {
			continue
		}
		points := 1
		if same {
			points += 2
		}
		if one.Query.Encode() == r.URL.Query().Encode() {
			points++
		}
		if body != nil && reflect.DeepEqual(one.Body, body) {
			points++
		}
		if points > most {
			best, most = one, points
		}
	}
	return best
}

// agentProxy is qits-workspaces' way to an agent's daemon, which its golden
// masters do not have. slot is the same call at the daemon in slot 1.
var agentProxy = regexp.MustCompile(`^/workspaces/agent/([^/]+)/(files.*|detection|log)$`)

func slot(path string) string {
	found := agentProxy.FindStringSubmatch(path)
	switch {
	case found == nil:
		return path
	case found[2] == "log":
		return "/workspaces/container/1/commands/00000000-0000-4000-8000-000000000100/log"
	}
	return "/workspaces/container/1/agent-worktrees/" + found[1] + "/" + found[2]
}

// line is an open stream or socket. The tape says what the platform sends.
type line struct {
	send func(text string) error
	end  func()
}

// keep holds a stream or a socket open until the tape or the program ends it.
func (f *fake) keep(w http.ResponseWriter, r *http.Request) {
	ctx, end := context.WithCancel(r.Context())
	defer end()
	// The program may leave on what it just read, before send is done with w. The
	// handler waits for it, or both would use w.
	var sending sync.Mutex
	defer func() { sending.Lock(); sending.Unlock() }() //nolint:staticcheck // it only waits
	if r.Header.Get("Upgrade") == "" {
		w.Header().Set("Content-Type", "text/event-stream")
		out := http.NewResponseController(w)
		_ = out.Flush()
		f.lines <- line{end: end, send: func(text string) error {
			sending.Lock()
			defer sending.Unlock()
			if ctx.Err() != nil {
				return errors.New("the program has left the stream")
			}
			_, err := fmt.Fprintf(w, "data: %s\n\n", text)
			return errors.Join(err, out.Flush())
		}}
		<-ctx.Done()
		return
	}
	socket, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer socket.CloseNow()
	f.lines <- line{send: func(text string) error { return socket.Write(ctx, websocket.MessageText, []byte(text)) },
		end: func() { _ = socket.Close(websocket.StatusNormalClosure, "") }}
	for err == nil { // what the program says is not looked at
		_, _, err = socket.Read(ctx)
	}
}

// answer is for what no golden master has. text is "GET /path {...}", or the
// name of a file in place of the JSON.
func (f *fake) answer(folder, text string) error {
	parts := strings.SplitN(text, " ", 3)
	if len(parts) < 3 {
		return errors.New("say the method, the path and the JSON or its file")
	}
	app := strings.Split(parts[1]+"/", "/")[1]
	if app == "artifacts" {
		app = "registry"
	}
	if masters[app] != nil {
		all, err := recordings(app)
		if err != nil {
			return err
		}
		if found := golden.Find(all, parts[0], parts[1], "", nil); found != nil && len(found.Answer) > 0 {
			return errors.New("a golden master answers this: take its state")
		}
	}
	content := []byte(parts[2])
	if !json.Valid(content) {
		var err error
		if content, err = os.ReadFile(filepath.Join(folder, "answers", parts[2])); err != nil {
			return err
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.own[parts[0]+" "+parts[1]] = content
	return nil
}

// be takes the names of one or more states, with " + " between them.
func (f *fake) be(names string) error {
	states := strings.Split(names, " + ")
	for _, state := range states {
		if err := known(state); err != nil {
			return err
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.states = states
	return nil
}

func known(state string) error {
	for app := range masters {
		all, err := recordings(app)
		if err != nil {
			return err
		}
		for _, one := range all {
			if one.State == state {
				return nil
			}
		}
	}
	return fmt.Errorf("no golden master has the state %q", state)
}

func (f *fake) faults() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.wrong) == 0 {
		return nil
	}
	return errors.New(strings.Join(f.wrong, "\n"))
}

// environment signs a person in at the fake, in a home of their own. Nothing
// of the caller's environment is passed on. bin has the program.
func (f *fake) environment(home, bin string) ([]string, error) {
	identity, err := certificate()
	if err != nil {
		return nil, err
	}
	now, err := time.Parse(time.RFC3339, Clock)
	if err != nil {
		return nil, err
	}
	signedIn, err := json.Marshal(session.Session{IdpURL: "https://idp.qits." + domain, ClientID: "qits-cli",
		AccessToken: token, AccessExpiresAt: now.Add(time.Hour), RefreshToken: "none", RefreshExpiresAt: now.Add(2 * time.Hour)})
	if err != nil {
		return nil, err
	}
	folder, trusted, temporary := filepath.Join(home, ".config", "qits"), filepath.Join(home, ".certificate"), filepath.Join(home, ".tmp")
	if err := errors.Join(os.MkdirAll(folder, 0o700), os.Mkdir(temporary, 0o700), os.WriteFile(trusted, identity.pem, 0o600),
		os.WriteFile(filepath.Join(folder, "t.json"), signedIn, 0o600)); err != nil {
		return nil, err
	}
	return []string{"HOME=" + home, "PATH=" + bin + ":/usr/local/bin:/usr/bin:/bin", "TMPDIR=" + temporary, "SHELL=/bin/sh",
		"TERM=xterm-256color", "LANG=C.UTF-8", "TZ=UTC", "PAGER=cat", "GIT_PAGER=cat", "GIT_CONFIG_NOSYSTEM=1",
		"SSL_CERT_FILE=" + trusted, "QITS_NETWORK_ACCESS_PROXY=" + f.Addr().String(), "QITS_AUTO_UPDATE=off",
		"XDG_CACHE_HOME=/dev/null/none"}, nil // no cache: it would replace the commands
}

type identity struct {
	pair tls.Certificate
	pem  []byte
}

// certificate is for the made-up platform. All tapes of a run share it.
var certificate = sync.OnceValues(func() (*identity, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	of := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "tapes"}, DNSNames: []string{"*.qits." + domain, "nodes." + domain},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour), IsCA: true, BasicConstraintsValid: true}
	raw, err := x509.CreateCertificate(rand.Reader, of, of, key.Public(), key)
	if err != nil {
		return nil, err
	}
	return &identity{tls.Certificate{Certificate: [][]byte{raw}, PrivateKey: key},
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: raw})}, nil
})
