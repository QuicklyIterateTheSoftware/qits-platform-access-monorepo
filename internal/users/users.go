// Package users has the commands on the idp's users that are not generated:
// they print a secret.
package users

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/idp"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/operation"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/signin"
)

const secret = "it prints a secret, which would land in a transcript"

// Commands are `users invite` and `users register`.
var Commands = []handwritten.Command{
	{NoMCP: secret, Behaves: handwritten.Local, Run: invite, Command: index.Command{
		Command: "users invite",
		Summary: "Invites one new user: prints a link that connects their first device and registers them.",
		Notes: []string{
			"THE LINK IS WORTH AN ADMIN ACCOUNT: it registers one user, once, with the platform's bootstrap roles, which include qits:admin, and it connects one device to the private network before that. Give it to one person only, privately. It is printed alone on stdout and nowhere else.",
			"The person opens the link on their device, or scans or pastes it in the qits app for Android. It ends after --ttl. Lost or in the wrong hands, take it back with `qits users invitations revoke <id>` and invite again. Needs qits:admin or qits:admin-agent.",
			"--no-connect mints a bare register token instead, for a person whose device is in the network already: they run `qits users register`.",
			"-o json prints the idp's answer: the token's id, the token, its links, when it was minted and when it ends.",
		},
		Examples: []string{"qits users invite", "qits users invite --ttl 7d", "qits users invite --no-connect", "qits users invite -o json"},
		Args: []index.Arg{
			{Key: "no-connect", Options: []string{"--no-connect"}, Type: "boolean", Description: "Print a token that only registers, and connects no device."},
			{Key: "ttl", Options: []string{"--ttl"}, Type: "string", Label: "duration", Description: "How long the token lasts, at most 7d (e.g. 2h, 3d). Default: the service's, 24h."},
		},
	}},
	{NoMCP: secret, Behaves: handwritten.Local, Run: register, Command: index.Command{
		Command: "users register",
		Summary: "Spends a register token on a new username, and prints the password the idp generated for it.",
		Notes: []string{
			"THE PASSWORD IS SHOWN ONLY THIS ONCE: it is printed alone on stdout, never written to a file or a log, and nobody can show it again. Store it before you do anything else.",
			"Needs no sign-in: the token is the credential. A refused username leaves the token unspent. The platform is the one of the session, else the one `qits login` uses.",
			"A token can also have connected a device to the private network, and somebody else may have used the link first. qits then shows the device and asks whether it is yours. Without a yes, or without a terminal and --keep-device, it is disconnected after the registration.",
			"-o json prints {\"username\": ..., \"password\": ...}. Then sign in with `qits login`.",
		},
		Examples: []string{"qits users register --token <token> jan", "qits users register --token <token> --keep-device jan", "qits users register --token <token> jan -o json"},
		ExitCodes: []string{"Done.",
			"The idp refused the token (unknown, spent, expired or revoked) or the username (taken, or not a valid one), or cannot be reached.",
			"Used wrongly."},
		Args: []index.Arg{
			{Key: "username", Type: "string", Position: 1, Required: true, Label: "username", Description: "The new user's name."},
			{Key: "token", Options: []string{"--token"}, Type: "string", Required: true, Label: "token", Description: "What `qits users invite` printed: the whole link, or the bare token. This call spends it."},
			{Key: "keep-device", Options: []string{"--keep-device"}, Type: "boolean", Description: "The device that was connected with this token is yours: keep it, and do not ask."},
		},
	}},
}

func invite(ctx context.Context, call *handwritten.Call) error {
	var body struct {
		Connect bool   `json:"connect,omitempty"`
		TTL     string `json:"ttl,omitempty"`
	}
	body.Connect = !call.On("no-connect")
	if ttl := call.Text("ttl"); ttl != "" {
		lasts, ok := operation.Duration(ttl)
		if !ok {
			return failure.Usagef("--ttl '%s' is not a duration. Write 2h, 1h30m, 3d or ISO-8601 (PT2H).", ttl)
		}
		body.TTL = lasts.String()
	}
	minted, err := answer.Call(ctx, call.Platform, platform.Request{App: "idp", Method: http.MethodPost, Path: "/idp/api/register-tokens"}, body)
	if err != nil {
		return err
	}
	if minted.Text("token") == "" {
		return failure.Failedf("The idp minted a register token, but its answer carries none.")
	}
	return call.Print(minted, func() {
		link, public := minted.Text("privateUrl"), minted.Text("publicOpen") == "true" && minted.Text("publicUrl") != ""
		if public {
			link = minted.Text("publicUrl")
		}
		id, ends := safetext.Line(minted.Text("id")), ""
		if at := minted.Text("expiresAt"); at != "" {
			ends = ", until " + safetext.Line(at)
		}
		if body.Connect && link != "" {
			call.Println(link)
			call.Warn("Invitation %s: one device and one registration, once%s. This link is worth an admin account: give it to one person only, privately. `qits users invitations revoke %s` takes it back.", id, ends, id)
			if !public {
				call.Warn("The public page did not open, so the link works only for a device that already reaches the private network.")
			}
			for _, d := range minted.Items("cliDownloads") {
				sha := safetext.Line(d.Text("sha256"))
				if sha == "" {
					continue
				}
				label := strings.TrimSpace(safetext.Line(d.Text("platform")) + " " + safetext.Line(d.Text("version")))
				if label != "" {
					call.Warn("CLI SHA-256 (%s): %s", label, sha)
				} else {
					call.Warn("CLI SHA-256: %s", sha)
				}
			}
		} else {
			call.Println(minted.Text("token"))
			call.Warn("Register token %s: one registration, once%s. It is worth an admin account: give it to one person only, privately. It is spent by `qits users register --token <token> <username>`. `qits users invitations revoke %s` takes it back.", id, ends, id)
			if body.Connect {
				call.Warn("The idp gave no link: it is older than this qits. The token connects no device.")
			}
		}
		if body.TTL != "" && ends == "" {
			call.Warn("The idp did not say when it ends: it is older than --ttl and ignored it. The token may stay valid for longer than you asked.")
		}
	})
}

func register(ctx context.Context, call *handwritten.Call) error {
	base, err := idpBase(call.Platform)
	if err != nil {
		return err
	}
	name, token := call.Text("username"), bare(call.Text("token"))
	device, keep, err := joinedDevice(ctx, call, base, token)
	if err != nil {
		return err
	}
	body := map[string]any{"username": name, "token": token}
	if device != "" {
		body["keepDevice"] = keep
	}
	address := base + "/api/auth/register"
	status, said, err := post(ctx, call, base, address, body)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return refused(address, status, said)
	}
	switch {
	case device != "" && keep:
		call.Warn("The device %s stays connected and is yours now.", device)
	case device != "":
		call.Warn("The device %s is not kept: it is disconnected in a minute or two. If it is yours, connect it again with a new key on the Network access page.", device)
	}
	password := said.Text("password")
	if password == "" { // the body is not quoted: the password would be in it
		return failure.Failedf("The idp registered the user, but its answer carries no password this command can read (POST %s, HTTP %d).", address, status)
	}
	if registered := said.Text("username"); registered != "" {
		name = registered
	}
	return call.Print(answer.Of(struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}{name, password}), func() {
		call.Println(password)
		call.Warn("Registered %s. The password on stdout is shown only this once: store it now. Then sign in with `qits login`.", safetext.Line(name))
	})
}

// bare is the token of an invitation's link, which has it behind the #, or what was given.
func bare(given string) string {
	link, err := url.Parse(strings.TrimSpace(given))
	if err != nil || link.Host == "" {
		return given
	}
	behind, err := url.ParseQuery(link.Fragment)
	if err != nil {
		return given
	}
	return cmp.Or(behind.Get("t"), behind.Get("token"), given)
}

// joinedDevice is the device that somebody connected with the token, or "", and whether the person says
// that it is theirs. Somebody else may have used the link first, so only a yes keeps it.
func joinedDevice(ctx context.Context, call *handwritten.Call, base, token string) (device string, keep bool, err error) {
	address := base + "/api/auth/register-device"
	status, said, err := post(ctx, call, base, address, map[string]any{"token": token})
	switch {
	case err != nil:
		return "", false, err
	case status == http.StatusNotFound: // an idp from before qits-5479, or a rollback to one
		return "", false, unasked(call, "the idp does not know the question")
	case status == http.StatusBadRequest:
		text := failure.Failedf("The idp did not take the question which device was connected with the token (HTTP 400%s). Nothing was registered, and the token was not spent.", reason(said))
		text.Status = status
		return "", false, text
	case status < 200 || status >= 300:
		return "", false, refused(address, status, said)
	case !said.Object() || said.Text("name") == "" && said.Text("joinedAt") != "":
		return "", false, unasked(call, "the idp's answer cannot be read")
	case said.Text("name") == "":
		return "", false, nil
	}
	device = "'" + safetext.Line(said.Text("name")) + "'"
	call.Warn("The device %s was connected with this register token at %s.", device, answer.Line(said.Text("joinedAt")))
	if call.On("keep-device") {
		return device, true, nil
	}
	if !call.Terminal {
		call.Warn("There is no terminal to ask whether it is yours. If it is, pass --keep-device.")
		return device, false, nil
	}
	fmt.Fprint(call.Err, "If you did not connect it, somebody else used your token: say no, and tell an admin.\nIs it yours? Type yes to keep it [no]: ")
	typed, _ := bufio.NewReader(call.In).ReadString('\n')
	return device, strings.EqualFold(strings.TrimSpace(typed), "yes"), nil
}

// unasked goes on without the question, unless the person counts on their device.
func unasked(call *handwritten.Call, why string) error {
	if call.On("keep-device") {
		return failure.Failedf("Cannot keep a device: %s. Nothing was registered, and the token was not spent. Try again later, or leave out --keep-device.", why)
	}
	call.Warn("Cannot ask whether a device was connected with this token: %s. If one was, it is not kept.", why)
	return nil
}

// answered is how long the idp has for its whole answer, which is short.
var answered = time.Minute

// post calls the idp without a sign-in: the register token in the body is the credential.
func post(ctx context.Context, call *handwritten.Call, base, address string, body map[string]any) (int, *answer.Value, error) {
	sent, err := json.Marshal(body)
	if err != nil {
		return 0, nil, failure.Failedf("cannot write the request body")
	}
	ctx, cancel := context.WithTimeout(ctx, answered)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(sent))
	if err != nil || request.URL.Host == "" {
		return 0, nil, failure.Usagef("'%s' is not a usable idp address.", base)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	response, err := call.Platform.HTTP(30 * time.Second).Do(request)
	if err != nil {
		return 0, nil, failure.Failedf("Cannot reach %s: %v", address, errors.Unwrap(err))
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	said, _ := answer.Parse(raw)
	return response.StatusCode, said, nil
}

// idpBase is the idp with /idp. A registration needs no session.
func idpBase(p *platform.Platform) (string, error) {
	if p.Env.Mode() != platform.Workstation {
		base, err := p.Base("idp")
		return base + "/idp", err
	}
	if read, err := p.Store().Read(); err == nil && read != nil {
		return idp.Base(read.IdpURL), nil
	}
	return signin.Idp(p, false)
}

// reason is ": " and what the idp says of a refusal, or "".
func reason(said *answer.Value) string {
	why, more := said.Text("error"), said.Text("error_description")
	switch {
	case why == "" && more == "":
		why = said.Text("message")
	case why == "":
		why = more
	case more != "":
		why += ", " + more
	}
	if why != "" {
		why = ": " + safetext.Line(why)
	}
	return why
}

func refused(address string, status int, said *answer.Value) error {
	why := reason(said)
	text := failure.Failedf("POST %s answered HTTP %d%s", address, status, why)
	switch status {
	case 401, 403:
		text = failure.Failedf("The idp refused the register token (HTTP %d%s). It is unknown, spent, expired or revoked; ask an admin for a new one (`qits users invite`).", status, why)
	case 400, 409:
		text = failure.Failedf("The idp refused the registration (HTTP %d%s). The token was not spent; fix the username and run it again.", status, why)
	}
	text.Status = status
	return text
}
