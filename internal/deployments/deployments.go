// Package deployments has the commands of `qits deployments` that
// qits-deployments' spec cannot state.
package deployments

import (
	"context"
	"fmt"
	"net/http"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/secretinput"
)

const app = "deployments"

// Commands are all of this package.
func Commands() []handwritten.Command {
	set := operation.Command(app, settingsSetText, nil, nil)
	set.Run = setSetting
	return []handwritten.Command{set}
}

// setSetting stores a value from a terminal prompt or piped stdin. Neither the
// value nor what the service says of it is printed: the output lands in
// transcripts.
func setSetting(ctx context.Context, call *handwritten.Call) error {
	secret := call.On("secret")
	// Disable terminal echo before validation or prompt so a secret typed or
	// pasted right after starting the command never appears on screen.
	if call.Terminal && secret {
		restore, err := secretinput.SuppressEcho(call.In)
		if err != nil {
			return failure.Usagef("Cannot hide input on the terminal: %v", err)
		}
		defer restore()
	}
	if call.Line.Missing != nil {
		return call.Line.Missing
	}
	application, environment, key := call.Text("application"), call.Text("environment"), call.Text("key")
	for _, pair := range [][2]string{{"--application", application}, {"--environment", environment}, {"--key", key}} {
		if pair[1] == "" || pair[1] == "." || pair[1] == ".." {
			return failure.Usagef("%s cannot be '%s'.", pair[0], pair[1])
		}
	}
	prompt := fmt.Sprintf("Enter value for %s: ", key)
	if secret {
		prompt = fmt.Sprintf("Enter secret value for %s (input hidden): ", key)
	}
	value, err := secretinput.Read(call.In, call.Err, call.Terminal, secret, prompt, "qits deployments settings set")
	if err != nil {
		return err
	}
	v, err := answer.Call(ctx, call.Platform, platform.Request{
		App:    app,
		Method: http.MethodPut,
		Path:   answer.Path("/deployments/api/settings/{}/{}/{}", application, environment, key),
		Roles:  settingsSetText.Roles,
	}, map[string]any{"secret": secret, "value": value})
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
