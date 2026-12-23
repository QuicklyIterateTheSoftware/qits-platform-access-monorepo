//go:build telemetry

package mcpserver

import (
	"context"
	"errors"
	"log/slog"

	"qits.wohlben.eu/qits-integrations-golib/auth"
	exporters "qits.wohlben.eu/qits-integrations-golib/telemetry"
)

func init() {
	telemetry = func(ctx context.Context, own *auth.ClientCredentials) (*slog.Logger, func(context.Context) error, error) {
		if own == nil { // nothing may be exported without a bearer
			return slog.Default(), func(context.Context) error { return nil }, nil
		}
		flush, err := exporters.Setup(ctx, exporters.Options{Tokens: own})
		if errors.Is(err, exporters.ErrNoEndpoint) {
			return slog.Default(), flush, nil
		}
		return exporters.Logger("qits-mcp"), flush, err
	}
}
