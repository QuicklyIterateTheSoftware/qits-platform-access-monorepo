package users

import (
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit/clitest"
)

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
