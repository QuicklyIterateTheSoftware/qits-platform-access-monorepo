// Package pact records what `qits egress secrets set` asks qits-egress-goservice.
// It is a package of its own because it links the native pact library.
package pact

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	egressgm "qits.wohlben.eu/qits-egress-golden-masters"
	"qits.wohlben.eu/qits-integrations-golib/contracts"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/cli"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/egress"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

const consumer = "qits-platform-access-monorepo"

// TestOwnPacts writes the pact with QITS_GOLDEN_UPDATE=true, else it compares it.
func TestOwnPacts(t *testing.T) {
	contracts.MustReadGoldenMasters(t, egressgm.FS, "qits-egress-service").Pact(t, consumer, nil,
		contracts.GoldenRow{
			Trigger:        contracts.Trigger{Kind: "command", Key: "command", Value: "qits egress secrets set"},
			State:          "egress secrets are tracked",
			OperationID:    "listEgressSecrets",
			RequestHeaders: map[string]string{"Authorization": "{authorization}"},
			Consumes:       []string{"secrets[].name", "secrets[].description", "secrets[].createTokenUrl", "secrets[].createTokenNote"},
			KeepsElements:  []string{"secrets"},
			Call: func(ctx context.Context, base string, recorded contracts.Operation) error {
				token := strings.TrimPrefix(recorded.Params["authorization"], "Bearer ")
				// Run with --skip-test on a terminal so it fetches GET /egress/api/secrets
				// for the creation link + note, then stores via a local deployments stub.
				deployments := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"application":"qits-egress-goservice","environment":"dev","key":"QITS_EGRESS_SECRET_HETZNER_DNS","secret":true,"value":null,"updatedBy":"jordan"}`))
				}))
				defer deployments.Close()
				return runSet(ctx, token, base, deployments.URL, true, "HETZNER_DNS", "--skip-test")
			},
		},
		contracts.GoldenRow{
			Trigger:        contracts.Trigger{Kind: "command", Key: "command", Value: "qits egress secrets set"},
			State:          "egress secrets are tracked",
			OperationID:    "testEgressSecret",
			RequestHeaders: map[string]string{"Authorization": "{authorization}"},
			Body:           []byte(`{"value":"contract-candidate-secret"}`),
			BodyType:       "application/json",
			Consumes:       []string{"accepted", "status", "target", "detail", "expiresAt"},
			Call: func(ctx context.Context, base string, recorded contracts.Operation) error {
				token := strings.TrimPrefix(recorded.Params["authorization"], "Bearer ")
				deployments := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"application":"qits-egress-goservice","environment":"dev","key":"QITS_EGRESS_SECRET_HETZNER_DNS","secret":true,"value":null,"updatedBy":"jordan"}`))
				}))
				defer deployments.Close()
				return runSet(ctx, token, base, deployments.URL, false, "HETZNER_DNS")
			},
		},
	).Run(t)
}

func runSet(ctx context.Context, token, egressURL, deploymentsURL string, terminal bool, args ...string) error {
	var out, errs strings.Builder
	p := &platform.Platform{
		Env: platform.Env{
			"QITS_TOKEN":           token,
			"QITS_EGRESS_URL":      egressURL,
			"QITS_DEPLOYMENTS_URL": deploymentsURL,
		},
		Err: &errs,
	}
	app := &cli.App{
		In:          strings.NewReader("contract-candidate-secret\n"),
		Terminal:    terminal,
		Out:         &out,
		Err:         &errs,
		Platform:    p,
		HandWritten: egress.Commands(),
		Store:       &index.Store{Platform: p},
	}
	if exit := app.Run(ctx, append([]string{"egress", "secrets", "set"}, args...)); exit != 0 {
		return errors.New(errs.String())
	}
	return nil
}
