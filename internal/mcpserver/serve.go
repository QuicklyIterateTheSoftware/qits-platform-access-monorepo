package mcpserver

import (
	"cmp"
	"context"
	"log/slog"
	"net/http"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"go.opentelemetry.io/otel"
	"qits.wohlben.eu/qits-integrations-golib/auth"
	"qits.wohlben.eu/qits-integrations-golib/cors"
	"qits.wohlben.eu/qits-integrations-golib/health"
	"qits.wohlben.eu/qits-integrations-golib/httpx"
	"qits.wohlben.eu/qits-integrations-golib/tlsserve"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// firstRefresh is what the start waits for the index at most.
const firstRefresh = 10 * time.Second

// telemetry starts the exporters. Only a build with the tag telemetry has
// them: they would make every start of the CLI slower.
var telemetry = func(context.Context, *auth.ClientCredentials) (*slog.Logger, func(context.Context) error, error) {
	return slog.Default(), func(context.Context) error { return nil }, nil
}

// Command is `qits mcp`. hand are the other commands written in Go.
func Command(shipped index.Index, hand []handwritten.Command) handwritten.Command {
	return handwritten.Command{
		Command: index.Command{
			Command: "mcp",
			Summary: "Serves the commands as MCP tools over Streamable HTTP at /mcp, until stopped.",
			Notes: []string{
				"Each request needs a bearer of the platform, and each call runs with that bearer only: never with the session or the token of this process.",
				"?agentReadOnly=true offers only the commands that change nothing.",
				"QITS_DOMAIN names the platform. It listens on QITS_HTTP_ADDR (default :8080), and with QITS_TLS_CERT_FILE and QITS_TLS_KEY_FILE also on QITS_TLS_ADDR (default :443).",
				"With QITS_RESOURCE_IDP_CLIENT_ID and QITS_RESOURCE_IDP_CLIENT_SECRET it takes qits_tok_ tokens too, and keeps its tools up to date from the services' specs.",
			},
			Examples:  []string{"QITS_DOMAIN=example.org QITS_HTTP_ADDR=127.0.0.1:8080 qits mcp"},
			ExitCodes: []string{"Stopped by a signal.", "It cannot listen, or a certificate cannot be read.", "Used wrongly, or QITS_DOMAIN is missing."},
			NoOutput:  true,
		},
		NoMCP: "runs until stopped",
		NoTUI: "runs until stopped",
		Run: func(ctx context.Context, call *handwritten.Call) error {
			hand := append(hand[:len(hand):len(hand)], Command(shipped, nil)) // for the list of what is not served
			return serve(ctx, call, shipped, hand)
		},
	}
}

func serve(ctx context.Context, call *handwritten.Call, shipped index.Index, hand []handwritten.Command) error {
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	process := call.Platform.Env
	env := environment(process)
	if _, err := (&platform.Platform{Env: env}).Base("idp"); err != nil {
		return failure.Usagef("QITS_DOMAIN must name the platform.")
	}
	own, err := auth.FromEnv()
	log, flush, failed := telemetry(ctx, own)
	if failed != nil {
		return failed
	}
	defer func() { _ = flush(context.Background()) }()
	slog.SetDefault(log)

	s := newServer(cmp.Or(process["QITS_APPLICATION"], "qits"), call.Version, env, shipped, hand, log)
	if err := s.measure(otel.Meter("qits-mcp"), time.Now); err != nil {
		return err
	}
	if err != nil {
		log.Warn("no client of its own: the tools stay as shipped, and a qits_tok_ is refused", "error", err)
	} else {
		s.own = own.Token
		first, cancel := context.WithTimeout(ctx, firstRefresh)
		s.refreshAll(first)
		cancel()
		go func() {
			for tick := time.NewTicker(index.TTL); ; {
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
					limited, cancel := context.WithTimeout(ctx, time.Minute)
					s.refreshAll(limited)
					cancel()
				}
			}
		}()
	}
	certificate, err := tlsserve.FileSourceFromEnv()
	if err != nil {
		return err
	}
	return tlsserve.Serve(ctx, s.routes(&auth.Normalizer{Validator: auth.NewValidator(), Client: own, Log: log}), tlsserve.Options{
		Source: certificate, PlainAddr: process["QITS_HTTP_ADDR"], TLSAddr: process["QITS_TLS_ADDR"], Log: log})
}

// routes are /mcp behind the gate, and the probes. The gate turns every
// credential into the caller's JWT, or answers 401.
func (s *server) routes(gate *auth.Normalizer) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/mcp", s.handler())
	(&health.Registry{}).Register(mux)
	gate.HealthPaths = []string{health.AllPath, health.LivePath, health.ReadyPath}
	return cors.Middleware("")(gate.Middleware(httpx.Middleware(mux)))
}

// environment is what the commands see of the process's: the platform, and
// the addresses a test states. No token, no home, so no session.
func environment(process platform.Env) platform.Env {
	env := platform.Env{"QITS_PLATFORM": "true"}
	for name, value := range process {
		address := strings.HasPrefix(name, "QITS_") && strings.HasSuffix(name, "_URL") || strings.HasPrefix(name, "QITS_URL_")
		if address || name == "QITS_DOMAIN" {
			env[name] = value
		}
	}
	return env
}
