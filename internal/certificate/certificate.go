// Package certificate is `qits certificate`: this workload's client
// certificate from qits-certificates, written to files. The key is made here
// and never leaves the machine; only a request for the certificate does.
package certificate

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	mrand "math/rand/v2"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

const defaultDir = "/run/qits/workload"

var dirOption = index.Arg{Key: "dir", Options: []string{"--dir"}, Type: "string", Label: "dir",
	Description: "Where key.pem, cert.pem and chain.pem go. Default: $QITS_WORKLOAD_CERT_DIR, else " + defaultDir + "."}

// Groups are the texts of the group.
var Groups = map[string]index.Group{"certificate": {
	Summary: "This workload's client certificate from qits-certificates (mTLS): issue one into a directory, or keep one there, renewed.",
	Notes: []string{
		"The key is an EC P-256 key made on this machine; only a certificate request (CSR) leaves it, to POST /certificates/api/workload-certificates, with the caller's bearer (QITS_TOKEN in a workspace, the session on a workstation).",
		"Who the certificate names comes from the bearer alone, never from the CSR: urn:qits:principal:application:<app> for a service client, urn:qits:principal:agent:<id> (and urn:qits:project:<id>) for a workspace agent, urn:qits:principal:project:<id> for a project agent or desk token. A person's token and an exchanged token get none (HTTP 403).",
		"The files: key.pem (0600), cert.pem and chain.pem (the certificate, then the CA that signed it) in --dir, which is 0700. Each is replaced in one step, the key first.",
		"A certificate lives one day. It is never printed, and neither is the key.",
	},
}}

// Commands are the group's.
var Commands = []handwritten.Command{
	{NoMCP: "it writes files on your machine", Behaves: handwritten.Local, Run: func(ctx context.Context, call *handwritten.Call) error {
		k := keeperOf(call)
		issued, err := k.issue(ctx)
		if err != nil {
			return err
		}
		call.Printf("principal  %s\nserial     %s\nnotAfter   %s\nfiles      %s, cert.pem, chain.pem\n",
			issued.principal, issued.serial, instant(issued.until), filepath.Join(k.dir, "key.pem"))
		return nil
	}, Command: index.Command{
		Command:  "certificate issue",
		Summary:  "Issues one workload certificate for the caller's principal into --dir, and stops.",
		Notes:    []string{"It prints the principal, the serial and notAfter, never the key."},
		Examples: []string{"qits certificate issue", "qits certificate issue --dir /tmp/workload"},
		NoOutput: true, Args: []index.Arg{dirOption},
	}},
	{NoMCP: "it runs until it is stopped", Behaves: handwritten.Streaming, Run: func(ctx context.Context, call *handwritten.Call) error {
		ctx, stop := signal.NotifyContext(ctx, syscall.SIGTERM, os.Interrupt)
		defer stop()
		return keeperOf(call).keep(ctx)
	}, Command: index.Command{
		Command: "certificate keep",
		Summary: "Issues a workload certificate into --dir, then renews it at 2/3 of its life (about every 16 hours, give or take 10%) until SIGTERM or SIGINT. Each renewal makes a new key.",
		Notes: []string{
			"A failed renewal keeps the files and tries again after 30 s, doubling up to 10 min. It logs one line per certificate and one per failure streak to stderr.",
			"A refusal the service would repeat every time (400, 401, 403: a person's or an exchanged token, say) stops it with exit 1; the files already written stay.",
		},
		Examples:  []string{"qits certificate keep &", "qits certificate keep --dir /run/qits/workload"},
		ExitCodes: []string{"Stopped by SIGTERM or SIGINT.", "The certificates service refuses this token, or a certificate cannot be written.", "Used wrongly, not signed in, or the session ended (run `qits login`)."},
		NoOutput:  true, Args: []index.Arg{dirOption},
	}},
}

type keeper struct {
	*handwritten.Call
	dir string
	// A test has its own.
	sleep func(context.Context, time.Duration)
	luck  func() float64 // 0 to 1
}

func keeperOf(call *handwritten.Call) *keeper {
	k := &keeper{Call: call, dir: call.Text("dir"), luck: mrand.Float64, sleep: func(ctx context.Context, d time.Duration) {
		select {
		case <-ctx.Done():
		case <-time.After(d):
		}
	}}
	if k.dir == "" {
		k.dir = strings.TrimSpace(call.Platform.Env["QITS_WORKLOAD_CERT_DIR"])
	}
	if k.dir == "" {
		k.dir = defaultDir
	}
	return k
}

type issued struct {
	principal, serial string
	until             time.Time
}

func instant(at time.Time) string { return at.UTC().Format(time.RFC3339) }

// issue gets one certificate for a new key and writes the files, the key first.
func (k *keeper) issue(ctx context.Context) (issued, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return issued{}, failure.Failedf("No key could be made on this machine.")
	}
	// No subject: the CA names the certificate from the bearer.
	request, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{SignatureAlgorithm: x509.ECDSAWithSHA256}, key)
	if err != nil {
		return issued{}, failure.Failedf("No key could be made on this machine.")
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return issued{}, failure.Failedf("No key could be made on this machine.")
	}
	got, err := answer.Call(ctx, k.Platform, platform.Request{App: "certificates", Method: http.MethodPost, Path: "/certificates/api/workload-certificates"},
		map[string]string{"csr": block("CERTIFICATE REQUEST", request)})
	if err != nil {
		return issued{}, err
	}
	leafPEM, chainPEM := got.Text("certificate"), got.Text("chain")
	if leafPEM == "" {
		leafPEM = chainPEM
	}
	if chainPEM == "" {
		chainPEM = leafPEM
	}
	leaf, err := first(leafPEM)
	if err == nil {
		_, err = first(chainPEM)
	}
	if err != nil {
		return issued{}, err
	}
	if !key.PublicKey.Equal(leaf.PublicKey) {
		return issued{}, failure.Failedf("The certificates service answered a certificate for another key.")
	}
	if got.Text("certificate") == "" { // else it is written as it came
		leafPEM = block("CERTIFICATE", leaf.Raw)
	}
	// Not private.Write: in a container the folder may be a volume of another user.
	err = os.MkdirAll(k.dir, 0o700)
	if err == nil {
		err = os.Chmod(k.dir, 0o700)
	}
	if err != nil {
		return issued{}, failure.Failedf("Cannot write the certificate into %s: %v", k.dir, err)
	}
	for _, file := range [][2]string{{"key.pem", block("PRIVATE KEY", der)}, {"cert.pem", leafPEM}, {"chain.pem", chainPEM}} {
		if err := private.Swap(filepath.Join(k.dir, file[0]), []byte(file[1]), 0o600); err != nil {
			return issued{}, failure.Failedf("Cannot write the certificate into %s: %v", k.dir, err)
		}
	}
	one := issued{safetext.Line(got.Text("principal")), leaf.SerialNumber.Text(16), leaf.NotAfter}
	k.Warn("Workload certificate for %s written to %s: serial %s, notAfter %s", one.principal, k.dir, one.serial, instant(one.until))
	return one, nil
}

func block(kind string, der []byte) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}))
}

// first is the first certificate of the text; all others must parse too.
func first(text string) (*x509.Certificate, error) {
	var found *x509.Certificate
	for rest := []byte(text); ; {
		var next *pem.Block
		if next, rest = pem.Decode(rest); next == nil {
			break
		}
		one, err := x509.ParseCertificate(next.Bytes)
		if err != nil {
			return nil, failure.Failedf("The certificates service answered a certificate that does not parse.")
		}
		if found == nil {
			found = one
		}
	}
	if found == nil {
		return nil, failure.Failedf("The certificates service answered no certificate.")
	}
	return found, nil
}

const (
	firstRetry = 30 * time.Second
	mostRetry  = 10 * time.Minute
)

// keep issues and renews until ctx ends, or the service refuses for good.
func (k *keeper) keep(ctx context.Context) error {
	var held time.Time
	pause := firstRetry
	for failures := 0; ctx.Err() == nil; {
		one, err := k.issue(ctx)
		if ctx.Err() != nil {
			break
		}
		if err == nil {
			if failures > 0 {
				k.Warn("Workload certificates are issued again.")
			}
			failures, held, pause = 0, one.until, firstRetry
			k.sleep(ctx, k.renewal(one.until))
			continue
		}
		if permanent(err) {
			files := "No certificate was written."
			if !held.IsZero() {
				files = fmt.Sprintf("The files stay until %s.", instant(held))
			}
			return failure.Failedf("%v\nThe certificates service will refuse this token every time; stopping. %s", err, files)
		}
		if failures++; failures == 1 {
			files := "No valid certificate is on disk."
			if held.After(k.Platform.Time()) {
				files = fmt.Sprintf("The files stay; they are valid until %s.", instant(held))
			}
			k.Warn("A workload certificate could not be had: %v %s Retrying in %d s; said once until it works again.", err, files, int(pause.Seconds()))
		}
		k.sleep(ctx, pause)
		pause = min(2*pause, mostRetry)
	}
	k.Warn("Stopped.")
	return nil
}

// renewal is at 2/3 of what is left of the life, give or take a tenth.
func (k *keeper) renewal(until time.Time) time.Duration {
	left := until.Sub(k.Platform.Time())
	return max(time.Duration(float64(left)*2/3*(1+0.1*(2*k.luck()-1))), time.Second)
}

// permanent: the service refuses the request or the token every time.
func permanent(err error) bool {
	var refused *failure.Error
	return errors.As(err, &refused) && (refused.Exit == failure.Usage || slices.Contains([]int{400, 401, 403}, refused.Status))
}
