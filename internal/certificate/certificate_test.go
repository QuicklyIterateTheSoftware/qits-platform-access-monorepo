package certificate

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/cli"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// ca is qits-certificates. change makes its answer wrong.
type ca struct {
	key    *ecdsa.PrivateKey
	root   *x509.Certificate
	status int
	change func(map[string]string)
}

func newCA(t *testing.T) (*ca, *httptest.Server) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c := &ca{key: key, status: 200}
	c.root = &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "ca"}, NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true}
	server := httptest.NewServer(c)
	t.Cleanup(server.Close)
	return c, server
}

func (c *ca) sign(serial int64, key any) string {
	der, _ := x509.CreateCertificate(rand.Reader, &x509.Certificate{SerialNumber: big.NewInt(serial), NotAfter: time.Now().Add(24 * time.Hour)}, c.root, key, c.key)
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func (c *ca) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var asked struct{ CSR string }
	json.NewDecoder(r.Body).Decode(&asked)
	block, _ := pem.Decode([]byte(asked.CSR))
	if c.status != 200 || block == nil || r.Header.Get("Authorization") != "Bearer made-up" {
		w.WriteHeader(max(c.status, 400))
		return
	}
	request, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil || request.CheckSignature() != nil || request.Subject.String() != "" {
		w.WriteHeader(400)
		return
	}
	leaf := c.sign(0xabc, request.PublicKey)
	answer := map[string]string{"certificate": leaf, "chain": leaf + c.sign(1, &c.key.PublicKey), "principal": "urn:x"}
	if c.change != nil {
		c.change(answer)
	}
	json.NewEncoder(w).Encode(answer)
}

func call(server *httptest.Server, dir string, errs *strings.Builder) *handwritten.Call {
	return &handwritten.Call{Line: &command.Line{}, Err: errs, Out: errs, Platform: &platform.Platform{Err: errs,
		Env: platform.Env{"QITS_TOKEN": "made-up", "QITS_CERTIFICATES_URL": server.URL, "QITS_WORKLOAD_CERT_DIR": dir}}}
}

func TestIssue(t *testing.T) {
	c, server := newCA(t)
	dir := filepath.Join(t.TempDir(), "a", "b")
	run := func() (string, int) {
		var out strings.Builder
		p := call(server, dir, &out).Platform
		app := &cli.App{In: strings.NewReader(""), Out: &out, Err: &out, Platform: p, HandWritten: Commands, Groups: Groups, Store: &index.Store{Platform: p, Dir: t.TempDir()}}
		exit := app.Run(context.Background(), []string{"certificate", "issue"})
		return out.String(), exit
	}
	out, exit := run()
	if exit != 0 || !strings.Contains(out, "principal  urn:x\nserial     abc\n") || strings.Contains(out, "PRIVATE") {
		t.Fatal(exit, out)
	}
	read := func(name string) *pem.Block {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		info, _ := os.Stat(filepath.Join(dir, name))
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatal(name, err, info)
		}
		block, _ := pem.Decode(raw)
		return block
	}
	key, err := x509.ParsePKCS8PrivateKey(read("key.pem").Bytes)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(read("cert.pem").Bytes)
	if err != nil || !key.(*ecdsa.PrivateKey).PublicKey.Equal(leaf.PublicKey) {
		t.Error("the key is not the certificate's", err)
	}
	if read("chain.pem").Type != "CERTIFICATE" {
		t.Error("no chain")
	}

	c.change = func(a map[string]string) { delete(a, "certificate") }
	if out, exit := run(); exit != 0 {
		t.Error("only a chain:", out)
	}
	before, _ := os.ReadFile(filepath.Join(dir, "key.pem"))
	for want, change := range map[string]func(map[string]string){
		"for another key":        func(a map[string]string) { a["certificate"] = c.sign(9, &c.key.PublicKey) },
		"answered no certificat": func(a map[string]string) { a["certificate"], a["chain"] = "", "" },
		"does not parse": func(a map[string]string) {
			a["chain"] = "-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n"
		},
	} {
		c.change = change
		if out, exit := run(); exit != 1 || !strings.Contains(out, want) {
			t.Error(want, exit, out)
		}
	}
	if after, _ := os.ReadFile(filepath.Join(dir, "key.pem")); string(after) != string(before) {
		t.Error("a wrong answer replaced the key")
	}
}

func TestKeep(t *testing.T) {
	c, server := newCA(t)
	var log strings.Builder
	k := keeperOf(call(server, t.TempDir(), &log))
	k.luck = func() float64 { return 0.5 }
	ctx, cancel := context.WithCancel(context.Background())
	var pauses []time.Duration
	k.sleep = func(_ context.Context, d time.Duration) {
		pauses = append(pauses, d)
		switch len(pauses) {
		case 1:
			c.status = 503
		case 7:
			c.status = 200
		case 8:
			cancel()
		}
	}
	if err := k.keep(ctx); err != nil {
		t.Fatal(err)
	}
	if got := pauses[0].Round(time.Minute); got != 16*time.Hour {
		t.Error("renewal", got)
	}
	for i, want := range []time.Duration{30, 60, 120, 240, 480, 600} {
		if pauses[i+1] != want*time.Second {
			t.Error("retry", i, pauses[i+1])
		}
	}
	text := log.String()
	if strings.Count(text, "could not be had") != 1 || !strings.Contains(text, "The files stay; they are valid until") || !strings.Contains(text, "issued again") || !strings.HasSuffix(text, "Stopped.\n") {
		t.Error(text)
	}

	c.status = 403
	if err := k.keep(context.Background()); err == nil || !strings.Contains(err.Error(), "No certificate was written.") {
		t.Error(err)
	}
}

func TestTheFolder(t *testing.T) {
	c := &handwritten.Call{Line: &command.Line{}, Platform: &platform.Platform{}}
	if got := keeperOf(c).dir; got != defaultDir {
		t.Error(got)
	}
}
