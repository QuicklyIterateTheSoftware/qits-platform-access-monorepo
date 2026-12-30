package users

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
)

const (
	mintRoute = "POST /idp/api/register-tokens"
	linked    = `201 {"id":"7","token":"secret-token","expiresAt":"2026-12-30T08:00:00Z","privateUrl":"https://idp.x/idp/join/#t=secret-token","publicUrl":"https://public.x/connect/?k=key#t=secret-token","publicOpen":`
)

func TestInvitePrintsALinkThatConnects(t *testing.T) {
	w := clitest.New(t, Commands, mintRoute, linked+"true}", mintRoute, linked+"false}", mintRoute, `201 {"id":"7","token":"secret-token"}`, mintRoute, linked+"true}")
	asked := w.Want("", "users invite", 0, "https://public.x/connect/?k=key#t=secret-token\n", "until 2026-12-30T08:00:00Z", "worth an admin account", "one person only", "qits users invitations revoke 7", "!did not open")
	if asked[0] != mintRoute+` {"connect":true}` {
		t.Error(asked)
	}
	w.Want("", "users invite", 0, "https://idp.x/idp/join/#t=secret-token\n", "!public.x", "already reaches the private network")
	w.Want("", "users invite", 0, "secret-token\n", "older than this qits")
	// The secret is on stdout alone, and stdout holds nothing else.
	out, notes, _ := w.Run("", "users invite")
	if out != "https://public.x/connect/?k=key#t=secret-token\n" || strings.Contains(notes, "secret-token") {
		t.Error(out, notes)
	}
}

func TestInvitePrintsCLIDownloadSHA256OnStderr(t *testing.T) {
	const withCLI = `201 {"id":"7","token":"secret-token","expiresAt":"2026-12-30T08:00:00Z","privateUrl":"https://idp.x/idp/join/#t=secret-token","publicUrl":"https://public.x/connect/?k=key#t=secret-token","publicOpen":true,"cliDownloads":[{"platform":"linux-amd64","version":"2026.1230.120000","sha256":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}]}`
	w := clitest.New(t, Commands, mintRoute, withCLI, mintRoute, withCLI)
	w.Want("", "users invite", 0, "https://public.x/connect/?k=key#t=secret-token\n", "CLI SHA-256 (linux-amd64 2026.1230.120000): 0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	// stdout stays strictly the link; hash is on stderr only.
	out, notes, _ := w.Run("", "users invite")
	if out != "https://public.x/connect/?k=key#t=secret-token\n" || !strings.Contains(notes, "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef") {
		t.Error(out, notes)
	}
}

func TestInviteWithoutALink(t *testing.T) {
	w := clitest.New(t, Commands, mintRoute, `201 {"id":"7","token":"secret-token"}`)
	if asked := w.Want("", "users invite --no-connect", 0, "secret-token\n", "worth an admin account", "one person only", "!older than"); asked[0] != mintRoute+" {}" {
		t.Error(asked)
	}
}

// A person pastes what they were given: the link, or the token in it.
func TestRegisterTakesTheWholeLink(t *testing.T) {
	const register, device = "POST /idp/api/auth/register", "POST /idp/api/auth/register-device"
	w := clitest.New(t, Commands, device, "{}", register, `{"username":"jan","password":"pw"}`)
	for _, given := range []string{"https://public.x/connect/?k=key#t=qits_idp_key~s", "https://idp.x/idp/register#token=qits_idp_key~s", "qits_idp_key~s"} {
		if asked := w.Want("", "users register --token "+given+" jan", 0, "pw\n"); len(asked) != 2 || asked[1] != register+` {"token":"qits_idp_key~s","username":"jan"}` {
			t.Error(given, asked)
		}
	}
}

func TestInviteSaysHowLongTheTokenLasts(t *testing.T) {
	w := clitest.New(t, Commands, mintRoute, linked+"true}", mintRoute, `201 {"id":"7","token":"secret-token"}`,
		mintRoute, `201 {"id":"7","token":"secret-token"}`, mintRoute, `400 {"error":"invalid_request","error_description":"ttl must be between 1m and 168h (7 days)"}`)
	if asked := w.Want("", "users invite --ttl 3d", 0, "until 2026-12-30T08:00:00Z", "!ignored"); asked[0] != mintRoute+` {"connect":true,"ttl":"72h0m0s"}` {
		t.Error(asked)
	}
	w.Want("", "users invite", 0, "secret-token\n", "!until", "!ignored it")
	w.Want("", "users invite --ttl 2h", 0, "secret-token\n", "older than --ttl and ignored it")
	w.Want("", "users invite --ttl 8d", 1, "between 1m and 168h")
	if asked := w.Want("", "users invite --ttl soon", 2, "is not a duration"); len(asked) != 0 {
		t.Error(asked)
	}
}

func TestInviteAndRegister(t *testing.T) {
	const invite, register, device = "POST /idp/api/register-tokens", "POST /idp/api/auth/register", "POST /idp/api/auth/register-device"
	w := clitest.New(t, Commands, invite, `201 {"id":"7","token":"secret-token"}`, invite, `{}`, invite, "403 {}", device, "404 page not found",
		register, `201 {"username":"jan","password":"pw"}`, register, `201 {"password":"pw"}`, register, `{"passwort":"pw"}`,
		register, `401 {"error":"spent","error_description":"used"}`, register, `409 {"message":"taken"}`, register, `400 {"error_description":"x"}`, register, "502 no")
	w.Want("", "users invite", 0, "secret-token\n", "Register token 7")
	w.Want("", "users invite", 1, "carries none")
	w.Want("", "users invite", 1, "HTTP 403")
	const line = "users register --token t jan"
	if asked := w.Want("", line, 0, "pw\n", "Registered jan", "not know the question. If one was, it is not kept"); len(asked) != 2 || asked[0] != device+` {"token":"t"}` || asked[1] != register+` {"token":"t","username":"jan"}` {
		t.Error(asked)
	}
	w.Want("", line+" -o json", 0, "{\n  \"username\" : \"jan\",\n  \"password\" : \"pw\"\n}\n")
	w.Want("", line, 1, "carries no password", "!pw")
	w.Want("", line, 1, "refused the register token (HTTP 401: spent, used)")
	w.Want("", line, 1, "The token was not spent", ": taken")
	w.Want("", line, 1, "HTTP 400: x")
	w.Want("", line, 1, "answered HTTP 502")
}

// Only a yes keeps the device that joined with the token: somebody else may have used the link first.
func TestRegisterAsksAboutTheDevice(t *testing.T) {
	const register, device = "POST /idp/api/auth/register", "POST /idp/api/auth/register-device"
	const line = "users register --token t jan"
	w := clitest.New(t, Commands, device, `{"name":"pixel-8\u001b[2J","joinedAt":"2026-12-27T08:00:00Z"}`, register, `{"username":"jan","password":"pw"}`)
	kept := func(when string, asked []string, want string) {
		t.Helper()
		if len(asked) != 2 || asked[0] != device+` {"token":"t"}` || asked[1] != register+` {"keepDevice":`+want+`,"token":"t","username":"jan"}` {
			t.Errorf("%s: %v", when, asked)
		}
	}
	const again, question = "connect it again with a new key", "Is it yours?"
	kept("no terminal", w.Want("yes\n", line, 0, "pw\n", "pixel-8", "2026-12-27", "--keep-device", "is not kept", again, "!"+question, "!\x1b"), "false")
	kept("the flag", w.Want("", line+" --keep-device", 0, "pw\n", "pixel-8", "stays connected", "!"+question, "!"+again), "true")
	w.Terminal = true
	for typed, want := range map[string]string{"yes\n": "true", "YES \n": "true", "y\n": "false", "no\n": "false", "\n": "false", "": "false"} {
		texts := []string{"pw\n", "2026-12-27", question, again}
		if want == "true" {
			texts[3] = "stays connected"
		}
		kept(typed, w.Want(typed, line, 0, texts...), want)
	}
	kept("the flag on a terminal", w.Want("no\n", line+" --keep-device", 0, "!"+question), "true")
	// The notes stay out of what a script reads.
	if out, _, _ := w.Run("yes\n", line+" -o json"); out != "{\n  \"username\" : \"jan\",\n  \"password\" : \"pw\"\n}\n" {
		t.Error(out)
	}
}

func TestRegisterWithoutADevice(t *testing.T) {
	const register, device = "POST /idp/api/auth/register", "POST /idp/api/auth/register-device"
	const line = "users register --token t --keep-device jan"
	w := clitest.New(t, Commands, device, "{}", device, `401 {"error":"invalid_credentials"}`, device, "500 {}", register, `{"username":"jan","password":"pw"}`)
	w.Terminal = true
	if asked := w.Want("", line, 0, "pw\n", "!device", "!Cannot ask"); len(asked) != 2 || asked[1] != register+` {"token":"t","username":"jan"}` {
		t.Error(asked)
	}
	for _, text := range []string{"refused the register token (HTTP 401", "answered HTTP 500"} { // nothing is spent
		if asked := w.Want("", line, 1, text); len(asked) != 1 {
			t.Error(asked)
		}
	}
}

// When the question cannot be asked, the person hears of it. Who counts on their device is refused before
// the token is spent.
func TestRegisterCannotAskAboutTheDevice(t *testing.T) {
	const register, device = "POST /idp/api/auth/register", "POST /idp/api/auth/register-device"
	const line = "users register --token t jan"
	for said, why := range map[string]string{
		"404 no":   "does not know the question",
		"200 <!d>": "cannot be read", "200 ": "cannot be read", "200 []": "cannot be read", `200 {"joinedAt":"2026-12-27T08:00:00Z"}`: "cannot be read",
	} {
		w := clitest.New(t, Commands, device, said, register, `{"username":"jan","password":"pw"}`)
		if asked := w.Want("", line, 0, "pw\n", why, "it is not kept"); len(asked) != 2 || asked[1] != register+` {"token":"t","username":"jan"}` {
			t.Error(said, asked)
		}
		if asked := w.Want("", line+" --keep-device", 1, why, "token was not spent", "!pw"); len(asked) != 1 {
			t.Error(said, asked)
		}
	}
	w := clitest.New(t, Commands, device, `400 {"error":"invalid_request","error_description":"malformed json"}`)
	if asked := w.Want("", line, 1, "HTTP 400: invalid_request, malformed json", "token was not spent", "!username"); len(asked) != 1 {
		t.Error(asked)
	}
}

// The idp stops in the middle of its answer: the person is told that the user is there.
func TestRegisterWhoseAnswerStops(t *testing.T) {
	limit := answered
	answered = 200 * time.Millisecond
	t.Cleanup(func() { answered = limit })
	w := clitest.New(t, Commands)
	asked := 0
	w.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/register-device") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.Copy(io.Discard, r.Body)
		asked++
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"username":"jan","pass`))
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	})
	begun := time.Now()
	w.Want("", "users register --token qits_idp_key~s jan", 1, "The idp registered the user, but its answer carries no password this command can read")
	if asked != 1 || time.Since(begun) > 4*time.Second {
		t.Error(asked, time.Since(begun))
	}
}
