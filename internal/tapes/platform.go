package tapes

import (
	"bufio"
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
	"strings"
	"sync"
	"time"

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

	mu    sync.Mutex
	state string   // of the golden masters
	wrong []string // what makes the recording worthless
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
	f := &fake{Listener: listener}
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
	if r.URL.Path == "/dns/api/records" { // for an unknown command: which services are there? qits-dns has no golden masters
		w.WriteHeader(http.StatusNotFound)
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
	kind, body := "application/json", answer.Answer
	var text string // a golden master holds a text as a JSON string
	if r.Header.Get("Accept") == "text/plain" && json.Unmarshal(body, &text) == nil {
		kind, body = "text/plain", []byte(text)
	}
	w.Header().Set("Content-Type", kind)
	w.WriteHeader(answer.Status)
	_, _ = w.Write(body)
}

// find takes an answer of the tape's state, a refusal too, else any recorded
// success.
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
	state := f.state
	f.mu.Unlock()
	path := r.URL.EscapedPath()
	var body any // stays nil when there is none
	_ = json.NewDecoder(r.Body).Decode(&body)
	var best *golden.Recording
	most := 0
	for _, one := range all {
		if one.State != state || one.Method != r.Method || !golden.Fits(one.Template, path) {
			continue
		}
		points := 1
		if one.Path == path {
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
	if best == nil {
		best = golden.Find(all, r.Method, path, "", r.URL.Query())
	}
	if best == nil {
		return nil, fmt.Errorf("no golden master of %s answers %s %s", app, r.Method, path)
	}
	return best, nil
}

func (f *fake) be(state string) error {
	for app := range masters {
		all, err := recordings(app)
		if err != nil {
			return err
		}
		for _, one := range all {
			if one.State == state {
				f.mu.Lock()
				f.state = state
				f.mu.Unlock()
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
	of := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "tapes"}, DNSNames: []string{"*.qits." + domain},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour), IsCA: true, BasicConstraintsValid: true}
	raw, err := x509.CreateCertificate(rand.Reader, of, of, key.Public(), key)
	if err != nil {
		return nil, err
	}
	return &identity{tls.Certificate{Certificate: [][]byte{raw}, PrivateKey: key},
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: raw})}, nil
})
