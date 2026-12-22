package network

import (
	"context"
	"io"
	"net/http"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

func config(ctx context.Context, call *handwritten.Call) error {
	form := "config"
	if call.On("app") {
		form = "app-config"
	}
	response, err := call.Platform.Do(ctx, platform.Request{App: "network-access", Method: http.MethodGet,
		Path: answer.Path("/network-access/api/peers/{}/", call.Text("peer")) + form, Header: http.Header{"Accept": {"text/plain"}}})
	if err != nil {
		return unreached(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		return failure.Failedf("The answer of %s ended early: %v", response.Request.URL, err)
	}
	for _, line := range strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n") {
		call.Println(safetext.Line(strings.TrimSuffix(line, "\r")))
	}
	return nil
}
