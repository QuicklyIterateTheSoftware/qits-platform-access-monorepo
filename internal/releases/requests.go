// Package releases is what `qits release-request` and `qits signing-keys` have
// written in Go: a step with its log, the test report, the review threads, the key's export.
package releases

import (
	"context"
	"errors"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// body is what a call sends.
type body map[string]any

func get(ctx context.Context, call *handwritten.Call, path string) (*answer.Value, error) {
	return answer.Get(ctx, call.Platform, "release", path)
}

// send writes to the release service.
func send(ctx context.Context, call *handwritten.Call, method, path string, with any) (*answer.Value, error) {
	return answer.Call(ctx, call.Platform, platform.Request{App: "release", Method: method, Path: path}, with)
}

func status(err error) int {
	var refused *failure.Error
	if errors.As(err, &refused) {
		return refused.Status
	}
	return 0
}
