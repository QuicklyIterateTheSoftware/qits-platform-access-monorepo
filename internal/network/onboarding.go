package network

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"golang.org/x/term"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/access"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

var (
	kinds = []any{"PERSON", "DEVICE", "WORKSTATION", "TARGET"}
	token = regexp.MustCompile(`^qits_onb_[pdwt]_[A-Za-z0-9_-]{43}$`)
)

var onboarding = handwritten.Command{NoMCP: onThisMachine, Behaves: handwritten.Local, Run: join, Command: index.Command{
	Command: "onboarding",
	Summary: "Joins this workstation to the platform's private network with a one-time onboarding token, and manages those tokens.",
	Notes: []string{
		"Bare, `qits onboarding` redeems the token (no sign-in needed) and brings the network-access companion up on the new device, exactly as `qits network-access up` does: the companion's key is made on this machine and never leaves it. Then sign in with `qits login`.",
		"The token comes from --token, else QITS_ONBOARDING_TOKEN, else a prompt that does not echo it. Prefer the latter two: a command line is visible to every user of this machine. A device, workstation or person token works here; a target joins with its install line.",
		"Needs Docker, checked before the token is spent: a token is single-use. It is used only after Docker, the companion's image and its key are ready; a refusal leaves nothing installed.",
		"The companion's image: --companion-image when given (an image already in Docker); else the one network-access names, when a session can ask it; else the newest one on the public host, downloaded, held to its sha256 and size, and loaded into Docker unless Docker has it already.",
		"The public address is QITS_ONBOARDING_PUBLIC_BASE, else https://public.qits.<QITS_DOMAIN>/onboarding.",
		"tokens mint, list and revoke and audit are the admin's: they need a sign-in.",
	},
	Examples: []string{"QITS_ONBOARDING_TOKEN=<token> qits onboarding", "qits onboarding --name laptop", "qits onboarding --companion-image <image>:<version>"},
	ExitCodes: []string{"Joined: the companion is up and healthy.",
		"The token was refused, the name is taken, the platform is busy (try again), docker failed, or the companion did not become healthy.",
		"Used wrongly: no token, not a token, a target token, no public address, or not on a workstation, or joined already.", noDocker},
	NoOutput: true, Args: []index.Arg{
		{Key: "token", Options: []string{"--token"}, Type: "string", Label: "token", Description: "The onboarding token. Default: QITS_ONBOARDING_TOKEN, else asked for on the terminal."},
		nameOption,
		{Key: "companion-image", Options: []string{"--companion-image"}, Type: "string", Label: "image:version", Description: "The companion's image, already in Docker, instead of the one network-access or the public host names."},
	},
}}

func join(ctx context.Context, call *handwritten.Call) error {
	m, env := machineOf(call), call.Platform.Env
	secret, err := m.token()
	if err != nil {
		return err
	}
	base := env.Stated("QITS_ONBOARDING_PUBLIC_BASE")
	if base == "" {
		if env.Stated("QITS_DOMAIN") == "" {
			return failure.Usagef("No platform named: set QITS_ONBOARDING_PUBLIC_BASE (https://public.qits.<domain>/onboarding) or QITS_DOMAIN.")
		}
		domain, err := env.Domain()
		if err != nil {
			return err
		}
		base = "https://public.qits." + domain + "/onboarding"
	}
	public, err := url.Parse(base)
	if err != nil || public.Scheme == "" || public.Host == "" {
		return failure.Usagef("'%s' is not a usable public address: set QITS_ONBOARDING_PUBLIC_BASE to https://public.qits.<domain>/onboarding.", safetext.Line(base))
	}
	if err := env.OnWorkstation(elsewhere); err != nil {
		return err
	}
	device, err := m.deviceName()
	if err != nil {
		return err
	}
	state, err := m.state()
	if err != nil {
		return err
	}
	if state != nil && state.PeerID != "" {
		return failure.Usagef("This workstation has joined already, as peer %s (%s): `qits network-access status` keeps it current. To join it anew, run `qits network-access down --revoke` (or `qits offboarding`, which also signs this machine out) first. The token was not used.", safetext.Line(state.PeerID), access.Path(m.dir))
	}

	// All that can fail before the redeem does so first: the token cannot be
	// spent twice.
	d, err := ready(ctx, env)
	if err != nil {
		return err
	}
	c, err := m.joining(ctx, d, public.Scheme+"://"+public.Host)
	if err != nil {
		var known *failure.Error
		if errors.As(err, &known) {
			known.Message += " Nothing was redeemed: the token is still unused."
		}
		return err
	}
	var redeemed *answer.Value
	err = m.connect(ctx, d, c, func(ctx context.Context, key string) (enrolled, error) {
		said, err := m.redeem(ctx, base, secret, key, device)
		if err != nil {
			return enrolled{}, err
		}
		redeemed = said
		tunnel := answer.Of(struct{}{})
		for _, field := range []string{"peerId", "tunnelIp", "edge"} {
			tunnel.Set(field, said.At(field))
		}
		return enrolled{said.Text("peerId"), device, said.Text("tunnelIp"), tunnel}, nil
	})
	if err != nil {
		if redeemed == nil {
			// The key goes with its volume. No such volume is fine.
			_, _ = d.try(ctx, dockerLimit, "", removeVolume...)
			return err
		}
		var known *failure.Error
		if errors.As(err, &known) {
			known.Message += "\nThe token is spent: peer " + safetext.Line(redeemed.Text("peerId")) + " is enrolled. Once the cause above is fixed, `qits network-access up` brings the companion up on it if the companion answers; otherwise ask whoever minted the token to revoke that peer on the network-access page and mint a fresh one."
		}
		return err
	}
	if page := redeemed.Text("next.register"); page != "" {
		m.Printf("Register your account: open %s in a browser whose proxy auto-config URL is set as above, once.\n", safetext.Line(page))
	}
	// access.json names the platform now, so `qits login` finds its idp.
	m.Println("Signed in? Run `qits login` now.")
	return nil
}

// token is the one to redeem, checked for its form. No message shows it.
func (m machine) token() (string, error) {
	given := cmp.Or(m.Text("token"), strings.TrimSpace(m.Platform.Env["QITS_ONBOARDING_TOKEN"]))
	if file, ok := m.In.(*os.File); given == "" && m.Terminal && ok {
		fmt.Fprint(m.Err, "Onboarding token (not shown as you type): ")
		typed, _ := term.ReadPassword(int(file.Fd()))
		fmt.Fprintln(m.Err)
		given = strings.TrimSpace(string(typed))
	}
	switch {
	case given == "":
		return "", failure.Usagef("No onboarding token: pass --token, set QITS_ONBOARDING_TOKEN, or run this in a terminal to be asked for it.")
	case !token.MatchString(given):
		return "", failure.Usagef("That is not an onboarding token: one is qits_onb_, a kind letter, an underscore and 43 more characters (paste the whole token).")
	case strings.HasPrefix(given, "qits_onb_t_"):
		return "", failure.Usagef("That is a target's token: a target joins with its install line (System, Targets), not with `qits onboarding`. The token was not used.")
	}
	return given, nil
}

// joining is the companion for a machine that has not joined.
func (m machine) joining(ctx context.Context, d docker, origin string) (companion, error) {
	if given := m.Text("companion-image"); given != "" {
		c := companion{entrypoint: companionEntrypoint, user: companionUser}
		if c.image, c.version = splitImage(given); c.version == "" || !word.MatchString(given) {
			return c, failure.Usagef("--companion-image must be <image>:<version>, e.g. registry.qits.<domain>/qits/qits-network-access:<version>.")
		}
		return c, nil
	}
	if m.signedIn() {
		named, err := m.ask(ctx, http.MethodGet, "/companion", nil)
		if err == nil {
			return companionOf(named)
		}
		why, _, _ := strings.Cut(err.Error(), "\n")
		m.Warn("network-access does not say which companion to run (%s); taking the public one", safetext.Line(why))
	}
	return d.public(ctx, m.Platform.HTTP(platform.AnswerTimeout), m.Err, origin)
}

// redeem spends the token on a peer with the key. It enrolls the peer in the
// same call, so it may take a while.
func (m machine) redeem(ctx context.Context, base, secret, key, device string) (*answer.Value, error) {
	body, err := json.Marshal(struct {
		Token     string `json:"token"`
		PublicKey string `json:"publicKey"`
		Name      string `json:"name"`
		Client    string `json:"client"`
	}{secret, key, device, "qits-cli"})
	if err != nil {
		return nil, failure.Failedf("cannot write the request body")
	}
	address := base + "/redeem"
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return nil, failure.Usagef("'%s' is not a usable onboarding public address.", base)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	response, err := m.Platform.HTTP(time.Minute).Do(request)
	if err != nil {
		text := "Nothing was redeemed: the token is still unused."
		var timeout interface{ Timeout() bool }
		if errors.As(err, &timeout) && timeout.Timeout() {
			text = "It may have been redeemed: ask whoever gave you the token whether it is spent."
		}
		return nil, failure.Failedf("Cannot reach %s: %v. %s", address, errors.Unwrap(err), text)
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	said, _ := answer.Parse(raw)
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, notRedeemed(address, response, said)
	}
	if strings.TrimSpace(said.Text("peerId")) == "" || !said.At("edge").Object() {
		return nil, failure.Failedf("The redeem answered HTTP %d without a tunnel this command can read (POST %s).", response.StatusCode, address)
	}
	return said, nil
}

var seconds = regexp.MustCompile(`^\d{1,5}$`)

// notRedeemed says whether the token is spent, and what to do.
func notRedeemed(address string, response *http.Response, said *answer.Value) error {
	why, detail := strings.TrimSpace(safetext.Line(said.Text("error"))), strings.TrimSpace(safetext.Line(said.Text("detail")))
	if why != "" {
		why = ", " + why
	}
	if detail != "" {
		detail = ": " + detail
	}
	status := response.StatusCode
	text := fmt.Sprintf("POST %s answered HTTP %d%s%s.", address, status, why, detail)
	switch status {
	case 400:
		text = fmt.Sprintf("The redeem was refused (HTTP 400%s)%s. The token was not used.", why, detail)
	case 403:
		text = fmt.Sprintf("The onboarding token was refused (HTTP 403%s): it is unknown, already used, expired or revoked. Ask whoever gave it to you for a fresh one.", why)
	case 409:
		text = fmt.Sprintf("The name, or this companion's key, is already an active device (HTTP 409%s). The token was not used: pass another --name and run this again.", why)
	case 503:
		when := "in a minute"
		if after := response.Header.Get("Retry-After"); seconds.MatchString(after) {
			when = "in " + after + " s"
		}
		text = fmt.Sprintf("The platform cannot enroll a device right now (HTTP 503%s): no gateway has reported yet, or a service it needs is down. The token was not used: try again %s.", why, when)
	}
	return &failure.Error{Message: text, Exit: failure.Failed, Status: status}
}

var mint = handwritten.Command{NoMCP: "it prints a secret, which would land in a transcript", Behaves: handwritten.Local, Run: mintToken, Command: index.Command{
	Command: "onboarding tokens mint",
	Summary: "Mints a one-time onboarding token, and prints it with its page and its line, once.",
	Notes: []string{
		"PERSON: someone new, sponsored by you until they register. DEVICE and WORKSTATION: a machine of yours (or of --owner-user-id). TARGET: an execution target qits-system knows (--target-id); its install line from System, Targets carries such a token already.",
		"The token, the page (the token in its #t= fragment) and the line are printed on stdout and nowhere else: hand them over privately. Single use; it expires after --ttl. Needs qits:admin.",
		"-o json prints the service's answer: id, kind, label, state, expiresAt, token, pageUrl, redeemUrl and line.",
	},
	Examples: []string{"qits onboarding tokens mint --kind device --label laptop", "qits onboarding tokens mint --kind person --label jan --ttl 72h",
		"qits onboarding tokens mint --kind target --label lab --target-id <target id>", "qits onboarding tokens mint --kind device --label phone -o json"},
	ExitCodes: []string{"Done.", "The service refused (HTTP 400 names the broken rule, 403: not qits:admin), or cannot be reached.", "Used wrongly, not signed in, or the session ended (run `qits login`)."},
	Args: []index.Arg{
		{Key: "kind", Options: []string{"--kind"}, Type: "string", Required: true, Enum: kinds, Label: "person|device|workstation|target", Description: "Who or what the token is for."},
		{Key: "label", Options: []string{"--label"}, Type: "string", Required: true, Label: "label", Description: "What the token is for, as lists show it: 1 to 64 characters."},
		{Key: "ttl", Options: []string{"--ttl"}, Type: "string", Label: "duration", Description: "How long the token lasts, from 1h to 168h (e.g. 24h). Default: the service's, 24h."},
		{Key: "target-id", Options: []string{"--target-id"}, Type: "string", Label: "id", Description: "TARGET only, and required there: the target the token joins."},
		{Key: "owner-user-id", Options: []string{"--owner-user-id"}, Type: "string", Label: "user id", Description: "DEVICE and WORKSTATION only: whose device it is. Default: yours."},
	},
}}

func mintToken(ctx context.Context, call *handwritten.Call) error {
	if (call.Text("kind") == "TARGET") != (call.Text("target-id") != "") {
		return failure.Usagef("--target-id goes with --kind target, and a target token needs one.")
	}
	minted, err := answer.Call(ctx, call.Platform, platform.Request{App: "onboarding", Method: http.MethodPost, Path: "/onboarding/api/tokens"}, struct {
		Kind     string `json:"kind"`
		Label    string `json:"label"`
		TTL      string `json:"ttl,omitempty"`
		TargetID string `json:"targetId,omitempty"`
		Owner    string `json:"ownerUserId,omitempty"`
	}{call.Text("kind"), call.Text("label"), call.Text("ttl"), call.Text("target-id"), call.Text("owner-user-id")})
	if err != nil {
		return err
	}
	if minted.Text("token") == "" {
		return failure.Failedf("The service minted a token, but its answer carries none.")
	}
	return call.Print(minted, func() {
		id := safetext.Line(minted.Text("id"))
		call.Printf("token    %s\npage     %s\nline     %s\nexpires  %s\n", minted.Text("token"), safetext.Line(minted.Text("pageUrl")), safetext.Line(minted.Text("line")), minted.Cell("expiresAt"))
		call.Warn("Onboarding token %s (%s): shown only this once, single use. Hand it over privately; `qits onboarding tokens revoke %s` withdraws it while it is unused.", id, safetext.Line(minted.Text("kind")), id)
	})
}

var (
	fewest, most = 1.0, 1000.0

	tokens = handwritten.Command{Reads: true, Run: listTokens, Command: index.Command{
		Command:  "onboarding tokens list",
		Summary:  "Lists the onboarding tokens, newest first: label, kind, state, who minted it and when, when it expires, and the device it was redeemed for. Never the token itself.",
		Notes:    []string{"Needs qits:admin, qits:system or qits:agent."},
		Examples: []string{"qits onboarding tokens list", "qits onboarding tokens list --state active --kind device", "qits onboarding tokens list -o json"},
		Args: []index.Arg{
			{Key: "state", Options: []string{"--state"}, Type: "string", Enum: []any{"ACTIVE", "REDEEMED", "EXPIRED", "REVOKED"}, Label: "active|redeemed|expired|revoked", Description: "Only the tokens in this state."},
			{Key: "kind", Options: []string{"--kind"}, Type: "string", Enum: kinds, Label: "person|device|workstation|target", Description: "Only the tokens of this kind."},
			{Key: "limit", Options: []string{"--limit"}, Type: "integer", Minimum: &fewest, Maximum: &most, Label: "n", Description: "At most this many. Default: the service's, 100."},
		},
	}}
)

func listTokens(ctx context.Context, call *handwritten.Call) error {
	found, err := answer.Get(ctx, call.Platform, "onboarding", "/onboarding/api/tokens"+
		answer.Query("state", call.Text("state"), "kind", call.Text("kind"), "limit", call.Text("limit")))
	if err != nil {
		return err
	}
	return call.Print(found, func() {
		all := found.Items("tokens")
		if len(all) == 0 {
			call.Println("No onboarding tokens.")
			return
		}
		var rows [][]string
		for _, one := range all {
			var row []string
			for _, field := range []string{"id", "label", "kind", "state", "mintedBy", "mintedAt", "expiresAt", "redeemedAt"} {
				row = append(row, one.Cell(field))
			}
			peer := "peerName"
			if one.Text(peer) == "" {
				peer = "peerId"
			}
			rows = append(rows, append(row, one.Cell(peer)))
		}
		call.Table([]string{"ID", "LABEL", "KIND", "STATE", "MINTED BY", "MINTED", "EXPIRES", "REDEEMED", "PEER"}, rows)
	})
}
