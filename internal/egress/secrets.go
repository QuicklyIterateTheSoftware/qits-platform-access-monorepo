package egress

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/secretinput"
)

const (
	egressApplication = "qits-egress-goservice"
	secretKeyPrefix   = "QITS_EGRESS_SECRET_"
	mask              = "********"
)

var (
	secretNameRe  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_]*$`)
	projectSlugRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
)

// resolveSecretName turns <SECRET> plus an optional --project <slug> into the
// canonical egress secret name (e.g. PROJECT_QITS_GITHUB_BACKUP or HETZNER_DNS)
// and its deployments setting key (QITS_EGRESS_SECRET_<NAME>).
func resolveSecretName(rawSecret, rawProject string) (fullName, settingKey string, err error) {
	secret := strings.TrimSpace(rawSecret)
	secret = strings.TrimPrefix(secret, secretKeyPrefix)
	if !secretNameRe.MatchString(secret) {
		return "", "", failure.Usagef("SECRET must contain only letters, digits and underscores, not '%s'.", rawSecret)
	}
	secret = strings.ToUpper(secret)

	project := strings.TrimSpace(rawProject)
	if project != "" {
		if !projectSlugRe.MatchString(project) {
			return "", "", failure.Usagef("--project must be a project slug, not '%s'.", rawProject)
		}
		prefix := "PROJECT_" + strings.ToUpper(strings.ReplaceAll(project, "-", "_")) + "_"
		switch {
		case strings.HasPrefix(secret, prefix):
			if len(secret) == len(prefix) {
				return "", "", failure.Usagef("SECRET '%s' is missing the secret name after %s.", rawSecret, prefix)
			}
			fullName = secret
		case strings.HasPrefix(secret, "PROJECT_"):
			return "", "", failure.Usagef("SECRET '%s' does not match --project %s.", rawSecret, project)
		default:
			fullName = prefix + secret
		}
	} else {
		fullName = secret
	}
	return fullName, secretKeyPrefix + fullName, nil
}

func setSecret(ctx context.Context, call *handwritten.Call) error {
	// Disable terminal echo before any platform query or prompt so a token
	// typed or pasted early never appears on screen.
	if call.Terminal {
		restore, err := secretinput.SuppressEcho(call.In)
		if err != nil {
			return failure.Usagef("Cannot hide input on the terminal: %v", err)
		}
		defer restore()
	}

	rawSecret := call.Text("secret")
	project := call.Text("project")
	env := call.Text("environment")
	if env == "" {
		env = "dev"
	}
	if env == "." || env == ".." || strings.ContainsAny(env, "/\\ \t\r\n") {
		return failure.Usagef("--environment cannot be '%s'.", env)
	}
	fullName, settingKey, err := resolveSecretName(rawSecret, project)
	if err != nil {
		return err
	}

	if call.Terminal {
		showSecretHint(ctx, call, fullName)
	}

	prompt := fmt.Sprintf("Enter value for %s (input hidden): ", fullName)
	cmdHint := "qits egress secrets set " + rawSecret
	if project != "" {
		cmdHint += " --project " + project
	}
	value, err := secretinput.Read(call.In, call.Err, call.Terminal, true, prompt, cmdHint)
	if err != nil {
		return err
	}

	skipTest := call.On("skip-test")
	var (
		accepted  *bool
		status    any
		target    string
		expiresAt string
	)
	if !skipTest {
		tested, err := answer.Call(ctx, call.Platform, platform.Request{
			App:    app,
			Method: http.MethodPost,
			Path:   answer.Path("/egress/api/secrets/{}/test", fullName),
			Roles:  secretsSetText.Roles,
		}, map[string]any{"value": value})
		if err != nil {
			return testError(fullName, err)
		}
		target = safetext.Line(tested.Text("target"))
		statusText := safetext.Line(tested.Text("status"))
		detail := safetext.Line(tested.Text("detail"))
		expiresAt = safetext.Line(tested.Text("expiresAt"))
		if !tested.True("accepted") {
			return refusalError(target, statusText, detail)
		}
		ok := true
		accepted = &ok
		if v := tested.At("status"); v != nil {
			status = v
		}
	}

	stored, err := answer.Call(ctx, call.Platform, platform.Request{
		App:    "deployments",
		Method: http.MethodPut,
		Path:   answer.Path("/deployments/api/settings/{}/{}/{}", egressApplication, env, settingKey),
		Roles:  secretsSetText.Roles,
	}, map[string]any{"secret": true, "value": value})
	if err != nil {
		return err
	}

	var expiresVal any
	if expiresAt != "" {
		expiresVal = expiresAt
	}
	var targetVal any
	if target != "" {
		targetVal = target
	}
	var updatedBy any
	if by := stored.Text("updatedBy"); by != "" {
		updatedBy = by
	}
	summary := answer.Of(map[string]any{
		"secret":      fullName,
		"settingKey":  settingKey,
		"application": egressApplication,
		"environment": env,
		"tested":      !skipTest,
		"accepted":    accepted,
		"status":      status,
		"target":      targetVal,
		"expiresAt":   expiresVal,
		"stored":      true,
		"updatedBy":   updatedBy,
	})
	return call.Print(summary, func() {
		if skipTest {
			call.Println("Skipped target test (--skip-test).")
		} else {
			line := fmt.Sprintf("Accepted by %s (HTTP %s)", target, summary.Cell("status"))
			if target == "" {
				line = fmt.Sprintf("Accepted (HTTP %s)", summary.Cell("status"))
			}
			if expiresAt != "" {
				line += ", expires " + expiresAt
			}
			call.Println(line + ".")
		}
		call.Printf("Stored %s for %s (%s) as %s.\n", settingKey, egressApplication, env, mask)
		call.Println("qits-deployments redeploys qits-egress-goservice automatically with the new secret.")
	})
}

// showSecretHint fetches GET /egress/api/secrets best-effort and prints any
// token creation link and note for fullName to stderr before prompting.
func showSecretHint(ctx context.Context, call *handwritten.Call, fullName string) {
	list, err := answer.Get(ctx, call.Platform, app, "/egress/api/secrets")
	if err != nil {
		return
	}
	for _, item := range list.Items("secrets") {
		if item.Text("name") != fullName {
			continue
		}
		if desc := safetext.Line(item.Text("description")); desc != "" {
			call.Warn("%s", desc)
		}
		if link := safetext.Line(item.Text("createTokenUrl")); link != "" {
			call.Warn("Create a token: %s", link)
		}
		if note := safetext.Line(item.Text("createTokenNote")); note != "" {
			call.Warn("Note: %s", note)
		}
		return
	}
}

func testError(fullName string, err error) error {
	var refused *failure.Error
	if !errors.As(err, &refused) {
		return failure.Failedf("Could not test secret %s: %v. Nothing was stored.", fullName, err)
	}
	if refused.Exit == failure.Usage {
		return refused
	}
	switch refused.Status {
	case http.StatusNotFound:
		return failure.Failedf("Secret %s is not declared in qits-egress's grant table (HTTP 404). Nothing was stored. Pass --skip-test to store it anyway.", fullName)
	case http.StatusBadGateway:
		return failure.Failedf("Could not reach the target for %s to test the secret (%s). Nothing was stored. Pass --skip-test to store it anyway.", fullName, safetext.Line(refused.Message))
	default:
		return &failure.Error{Exit: refused.Exit, Status: refused.Status, Message: safetext.Line(refused.Message) + " Nothing was stored."}
	}
}

func refusalError(target, status, detail string) error {
	where := "The target"
	if target != "" {
		where = "The target " + target
	}
	switch {
	case status != "" && detail != "":
		return failure.Failedf("%s refused the secret (HTTP %s: %s). Nothing was stored.", where, status, detail)
	case status != "":
		return failure.Failedf("%s refused the secret (HTTP %s). Nothing was stored.", where, status)
	case detail != "":
		return failure.Failedf("%s refused the secret (%s). Nothing was stored.", where, detail)
	default:
		return failure.Failedf("%s refused the secret. Nothing was stored.", where)
	}
}
