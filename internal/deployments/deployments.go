// Package deployments has the commands of `qits deployments` that
// qits-deployments' spec cannot state.
package deployments

import (
	"context"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
)

const app = "deployments"

// Commands are all of this package.
func Commands() []handwritten.Command {
	set := operation.Command(app, settingsSetText, nil, nil)
	set.Run = setSetting
	return []handwritten.Command{set}
}

// setSetting stores a value from stdin. Neither the value nor what the
// service says of it is printed: the output lands in transcripts.
func setSetting(ctx context.Context, call *handwritten.Call) error {
	v, err := operation.Ask(ctx, call, app)
	if err != nil {
		return err
	}
	if v.At("value") != nil {
		v.Set("value", nil)
	}
	return call.Print(v, func() {
		call.Table([]string{"APPLICATION", "ENVIRONMENT", "KEY", "VALUE", "UPDATED BY"},
			[][]string{{v.Cell("application"), v.Cell("environment"), v.Cell("key"), mask, v.Cell("updatedBy")}})
	})
}

const mask = "********"
