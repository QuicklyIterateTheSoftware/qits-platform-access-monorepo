package registry

import (
	"context"
	"io"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/answer"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/session"
)

// notFound are the words Docker reads as "no login": it then pulls without one.
const notFound = "credentials not found in native keychain"

// Credential is `qits docker-credential`.
var Credential = handwritten.Command{
	Command: index.Command{
		Command: "docker-credential",
		Summary: "Docker's credential helper for the platform's registry. Docker runs it, through the docker-credential-qits script that `qits registry-login --configure` writes; a person does not.",
		Notes: []string{
			"get reads the registry's address on stdin and, for https://registry.qits.<domain of the session's idp> (or QITS_ARTIFACTS_URL), prints the access token of `qits login` as the password of `oauth2`, and refreshes the session first when it has less than 5 minutes left. store and erase do nothing: the token comes from the session. list prints {}.",
			"For any other registry, without a session, and with QITS_TOKEN or QITS_PLATFORM, get prints `" + notFound + "` and exits 1, which Docker reads as no login, so it pulls without one.",
			"Do not run `get` yourself: it prints a token on stdout, because that is Docker's helper protocol.",
		},
		Examples: []string{"qits registry-login --configure", "printf 'registry.qits.<domain>' | qits docker-credential get"},
		ExitCodes: []string{"Done. get printed the login; store, erase and list always end here.",
			"get has no login for that registry. A session that cannot be refreshed says why on stderr.",
			"No action named, or one Docker does not have."},
		NoOutput: true,
		Args:     []index.Arg{{Key: "action", Type: "string", Position: 1, Required: true, Label: "get|store|erase|list", Description: "What Docker asks for."}},
	},
	NoMCP:   "its answer is a token",
	Behaves: handwritten.Local,
	Run: func(ctx context.Context, call *handwritten.Call) error {
		input, _ := io.ReadAll(call.In)
		switch action := call.Text("action"); action {
		case "get":
			return credential(ctx, call, strip(string(input)))
		case "list":
			call.Println("{}")
		case "store", "erase": // only `qits login` makes the login
		default:
			return failure.Usagef("Unknown action %s: Docker asks for get, store, erase or list.", action)
		}
		return nil
	},
}

func credential(ctx context.Context, call *handwritten.Call, address string) error {
	none := func(why string) error {
		if why != "" {
			call.Warn("%s", safetext.Line(why))
		}
		call.Println(notFound)
		return &failure.Error{Exit: failure.Failed} // it is said
	}
	p := call.Platform
	if p.Env.Mode() != platform.Workstation || address == "" {
		return none("")
	}
	store := p.Store()
	signedIn, err := store.Read()
	if err != nil {
		return none(err.Error())
	}
	if signedIn == nil {
		return none("")
	}
	// The host first: Docker may ask about any registry.
	base, err := p.Base("registry")
	if err != nil {
		return none("")
	}
	registry, err := host(base)
	asked, failed := host(address)
	if err != nil || failed != nil || registry != asked {
		return none("")
	}
	// Docker may push for a while on one login.
	http := p.HTTP(idpAnswer)
	switch outcome := store.RefreshIfDue(ctx, http, p.Time, Margin); outcome.State {
	case session.Retry:
		return none("Cannot refresh the qits session: " + outcome.Why)
	case session.Ended:
		return none("The qits session has ended (" + outcome.Why + "): run `qits login`.")
	case session.Unreadable:
		return none(outcome.Why)
	case session.None:
		return none("")
	default:
		login, err := answer.Of(struct{ ServerURL, Username, Secret string }{address, "oauth2", outcome.Session.AccessToken}).MarshalJSON()
		if err != nil {
			return none("cannot write the answer")
		}
		call.Println(string(login))
		return nil
	}
}
