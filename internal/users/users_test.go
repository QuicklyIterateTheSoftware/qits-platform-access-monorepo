package users

import (
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
)

func TestInviteSaysHowLongTheTokenLasts(t *testing.T) {
	const invite = "POST /idp/api/register-tokens"
	w := clitest.New(t, Commands, invite, `201 {"id":"7","token":"secret-token","expiresAt":"2026-12-30T08:00:00Z"}`, invite, `201 {"id":"7","token":"secret-token"}`,
		invite, `201 {"id":"7","token":"secret-token"}`, invite, `400 {"error":"invalid_request","error_description":"ttl must be between 1m and 168h (7 days)"}`)
	if asked := w.Want("", "users invite --ttl 3d", 0, "secret-token\n", "until 2026-12-30T08:00:00Z", "!ignored", "qits users invitations revoke 7"); asked[0] != invite+` {"ttl":"72h0m0s"}` {
		t.Error(asked)
	}
	if asked := w.Want("", "users invite", 0, "secret-token\n", "!until", "!ignored"); asked[0] != invite {
		t.Error("without --ttl the service decides:", asked)
	}
	w.Want("", "users invite --ttl 2h", 0, "secret-token\n", "older than --ttl and ignored it")
	w.Want("", "users invite --ttl 8d", 1, "between 1m and 168h")
	if asked := w.Want("", "users invite --ttl soon", 2, "is not a duration"); len(asked) != 0 {
		t.Error(asked)
	}
}

func TestInviteAndRegister(t *testing.T) {
	const invite, register = "POST /idp/api/register-tokens", "POST /idp/api/auth/register"
	w := clitest.New(t, Commands, invite, `201 {"id":"7","token":"secret-token"}`, invite, `{}`, invite, "403 {}",
		register, `201 {"username":"jan","password":"pw"}`, register, `201 {"password":"pw"}`, register, `{"passwort":"pw"}`,
		register, `401 {"error":"spent","error_description":"used"}`, register, `409 {"message":"taken"}`, register, `400 {"error_description":"x"}`, register, "502 no")
	w.Want("", "users invite", 0, "secret-token\n", "Register token 7")
	w.Want("", "users invite", 1, "carries none")
	w.Want("", "users invite", 1, "HTTP 403")
	const line = "users register --token t jan"
	if asked := w.Want("", line, 0, "pw\n", "Registered jan"); asked[0] != register+` {"token":"t","username":"jan"}` {
		t.Error(asked)
	}
	w.Want("", line+" -o json", 0, "{\n  \"username\" : \"jan\",\n  \"password\" : \"pw\"\n}\n")
	w.Want("", line, 1, "carries no password", "!pw")
	w.Want("", line, 1, "refused the register token (HTTP 401: spent, used)")
	w.Want("", line, 1, "The token was not spent", ": taken")
	w.Want("", line, 1, "HTTP 400: x")
	w.Want("", line, 1, "answered HTTP 502")
}
