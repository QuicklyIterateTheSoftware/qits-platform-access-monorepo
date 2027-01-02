package platform

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

func failed(t *testing.T, err error, message string, exit int) {
	t.Helper()
	var f *failure.Error
	if !errors.As(err, &f) || !strings.Contains(f.Message, message) || f.Exit != exit {
		t.Errorf("got %#v, want %q and exit %d", err, message, exit)
	}
}

func TestMode(t *testing.T) {
	for _, c := range []struct {
		env  Env
		want Mode
	}{
		{Env{}, Workstation},
		{Env{"QITS_PLATFORM": "false"}, Workstation},
		{Env{"QITS_PLATFORM": " TRUE "}, InPlatform},
		{Env{"QITS_PLATFORM": "true", "QITS_TOKEN": "x"}, WorkspaceToken},
		{Env{"QITS_TOKEN": " ", "QITS_TOKEN_FILE": "/f"}, WorkspaceToken},
	} {
		if got := c.env.Mode(); got != c.want {
			t.Errorf("%v: %v", c.env, got)
		}
	}
}

func TestBase(t *testing.T) {
	home := func(idp string) string { return testkit.SignIn(t, idp, time.Hour, time.Hour) }
	for name, c := range map[string]struct {
		app  string
		env  Env
		want string
	}{
		"session":            {"projects", Env{"XDG_CONFIG_HOME": home("https://idp.qits.example.org/idp")}, "https://projects.qits.example.org"},
		"port":               {"projects", Env{"XDG_CONFIG_HOME": home("http://idp.dev.localhost:8080/idp")}, "http://projects.dev.localhost:8080"},
		"domain":             {"network-access", Env{"QITS_TOKEN": "x", "QITS_DOMAIN": "example.org."}, "https://network-access.qits.example.org"},
		"in platform":        {"registry", Env{"QITS_PLATFORM": "true", "QITS_DOMAIN": "example.org"}, "https://registry.qits.example.org"},
		"variable":           {"network-access", Env{"QITS_NETWORK_ACCESS_URL": " http://h:1// "}, "http://h:1"},
		"artifacts":          {"registry", Env{"QITS_ARTIFACTS_URL": "http://h:1"}, "http://h:1"},
		"nodes, session":     {"nodes", Env{"XDG_CONFIG_HOME": home("https://idp.qits.example.org/idp")}, "https://nodes.example.org"},
		"nodes, domain":      {"nodes", Env{"QITS_TOKEN": "x", "QITS_DOMAIN": "example.org."}, "https://nodes.example.org"},
		"nodes, in platform": {"nodes", Env{"QITS_PLATFORM": "true", "QITS_DOMAIN": "example.org"}, "https://nodes.example.org"},
		"nodes, variable":    {"nodes", Env{"QITS_NODES_URL": "http://h:1"}, "http://h:1"},
		"other variable":     {"projects", Env{"QITS_URL_PROJECTS": "http://h:2"}, "http://h:2"},
	} {
		got, err := (&Platform{Env: c.env}).Base(c.app)
		if err != nil || got != c.want {
			t.Errorf("%s: %s %v", name, got, err)
		}
	}
	for message, env := range map[string]Env{
		"Not signed in": {"XDG_CONFIG_HOME": t.TempDir()},
		"QITS_DOMAIN is not set, which is not a platform domain.":                                    {"QITS_TOKEN": "x"},
		"QITS_DOMAIN is 'a.localhost'":                                                               {"QITS_TOKEN": "x", "QITS_DOMAIN": "a.localhost"},
		"Cannot tell the projects address from the idp address http://x/idp. Set QITS_PROJECTS_URL.": {"XDG_CONFIG_HOME": home("http://x/idp")},
	} {
		_, err := (&Platform{Env: env}).Base("projects")
		failed(t, err, message, 2)
	}
	_, err := (&Platform{Env: Env{"XDG_CONFIG_HOME": home("https://idp.example.org/idp")}}).Base("nodes")
	failed(t, err, "Cannot tell the nodes address from the idp address https://idp.example.org/idp. Set QITS_NODES_URL.", 2)
}

// The token goes to exactly nodes.<domain>, from each home, and to no node.
func TestTheTokenGoesToNoNode(t *testing.T) {
	for name, env := range map[string]Env{
		"workspace":   {"QITS_TOKEN": "secret-token", "QITS_DOMAIN": "example.org"},
		"in platform": {"QITS_PLATFORM": "true", "QITS_DOMAIN": "example.org"},
		"workstation": {"XDG_CONFIG_HOME": testkit.SignIn(t, "https://idp.qits.example.org/idp", time.Hour, time.Hour)},
	} {
		p := &Platform{Env: env, Handed: "secret-token"}
		if name != "in platform" {
			p.Handed = ""
		}
		request, err := p.request(context.Background(), Request{App: "nodes", Method: "GET", Path: "/nodes/api/nodes"})
		if err != nil || request.URL.String() != "https://nodes.example.org/nodes/api/nodes" || !strings.HasPrefix(request.Header.Get("Authorization"), "Bearer ") {
			t.Errorf("%s: %v", name, err)
		}
		// The path of a spec cannot name another host.
		_, err = p.request(context.Background(), Request{App: "nodes", Method: "GET", Path: ".evil.example/p"})
		failed(t, err, "Your token is not sent to ", 2)
		// A node gets none, even when it is stated as the address.
		for _, node := range []string{"https://laptop.nodes.example.org", "https://public.laptop.nodes.example.org",
			"https://LAPTOP.nodes.example.org.", "https://x@laptop.nodes.example.org", "http://laptop.nodes.example.org:8443"} {
			env["QITS_NODES_URL"] = node
			_, err = p.request(context.Background(), Request{App: "nodes", Method: "GET", Path: "/p"})
			failed(t, err, "Your token is not sent to ", 2)
		}
	}
}

// service answers each request with the function, and is app's address.
func service(t *testing.T, app string, answer http.HandlerFunc) Env {
	server := httptest.NewServer(answer)
	t.Cleanup(server.Close)
	return Env{"QITS_TOKEN": "secret-token", "QITS_DOMAIN": "example.org", Variable(app): server.URL}
}

func get(env Env, app, path string) (string, error) {
	response, err := (&Platform{Env: env}).Do(context.Background(), Request{App: app, Method: "GET", Path: path})
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	return string(body), err
}

func TestDoSendsTheRequest(t *testing.T) {
	env := service(t, "parts", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		fmt.Fprint(w, r.Method, " ", r.RequestURI, " ", r.Header.Get("Authorization"), " ", r.Header.Get("Accept"), " ", r.Header.Get("X-A"), " ", r.Header.Get("User-Agent"), " ", string(body))
	})
	response, err := (&Platform{Env: env}).Do(context.Background(), Request{App: "parts", Method: "PUT", Path: "/a%2Fb?x=1",
		Header: http.Header{"X-A": {"1"}, "Authorization": {"Basic no"}}, Body: []byte("{}")})
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if got, _ := io.ReadAll(response.Body); string(got) != "PUT /a%2Fb?x=1 Bearer secret-token application/json 1 qits/unknown {}" {
		t.Errorf("%s", got)
	}
}

func TestRefusals(t *testing.T) {
	var status int
	var body string
	header := http.Header{}
	env := service(t, "parts", func(w http.ResponseWriter, r *http.Request) {
		for name, values := range header {
			w.Header()[name] = values
		}
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	})
	base := env["QITS_PARTS_URL"]
	for _, c := range []struct {
		status int
		body   string
		header http.Header
		want   string
	}{
		{404, `{"message":"no such part"}`, nil, "GET " + base + "/p answered HTTP 404: no such part"},
		{400, `{"errors":[{"field":"a","message":"is blank"},{"message":"bad"}]}`, nil, "HTTP 400: a: is blank; bad"},
		{400, `{"violations":[{"field":"a","message":"is blank"}]}`, nil, "HTTP 400: a: is blank"},
		{409, `{"error":"still-declared","detail":" The wrapper has it. "}`, nil, "HTTP 409: still-declared: The wrapper has it."},
		{409, `{"message":"Cannot graduate idea qits-i-12: pre-checks failed.","failures":[{"qualifiedId":"qits-100","archetype":"EPIC","refusals":[{"gate":"acceptanceCriteria","reason":"At least one criterion is required."},{"gate":"description","reason":"Description is blank."}]},{"qualifiedId":"qits-101","archetype":"TICKET","refusals":[{"gate":"impetus","reason":"Impetus is required."}]}]}`, nil,
			"HTTP 409: Cannot graduate idea qits-i-12: pre-checks failed.\n  - qits-100 (EPIC) [acceptanceCriteria]: At least one criterion is required.\n  - qits-100 (EPIC) [description]: Description is blank.\n  - qits-101 (TICKET) [impetus]: Impetus is required."},
		{409, `{"message":"The idea is archived.","failures":[]}`, nil, "HTTP 409: The idea is archived."},
		{400, `{"error":"invalid_request","error_description":"No."}`, nil, "HTTP 400: invalid_request: No."},
		{409, `{"reason":"busy"}`, nil, "HTTP 409: busy"},
		{500, `{"title":"Broken"}`, nil, "HTTP 500: Broken"},
		{502, `<html>secret</html>`, nil, "answered HTTP 502"},
		{403, `{"message":"Only admins."}`, nil, "403 - this credential is qits:agent, which reads but does not write\n" +
			"Your roles do not allow this (HTTP 403): GET " + base + "/p: Only admins."},
		{401, `{"message":"x"}`, http.Header{"Www-Authenticate": {`Basic realm="x"`, `Bearer error="invalid_token", error_description="Expired."`}},
			tokenDeleted + "\nThe platform refused the token (HTTP 401: invalid_token, Expired.). If this goes on, run `qits login`."},
		{302, ``, http.Header{"Location": {"https://evil.example/"}}, "answered HTTP 302 (a redirect to https://evil.example/)"},
	} {
		status, body, header = c.status, c.body, c.header
		_, err := get(env, "parts", "/p")
		failed(t, err, c.want, 1)
		var f *failure.Error
		if errors.As(err, &f) && (f.Status != c.status || !strings.HasSuffix(f.Message, c.want) || strings.Contains(f.Message, "secret")) {
			t.Errorf("%d: %q", c.status, f.Message)
		}
	}
	// Whoever is refused reads which role is missing (qits-5349).
	status, body, header = 403, "", nil
	for want, roles := range map[string][]string{
		"\nIt takes one of the roles qits:admin, qits:desk-admin.": {"qits:admin", "qits:desk-admin"},
		"\nIt takes the role qits:admin.":                          {"qits:admin"},
		"/p":                                                       nil,
	} {
		_, err := (&Platform{Env: env}).Do(context.Background(), Request{App: "parts", Method: "PUT", Path: "/p", Roles: roles})
		if err == nil || !strings.HasPrefix(err.Error(), agentIsReadOnly) || !strings.HasSuffix(err.Error(), want) {
			t.Errorf("%v: %v", roles, err)
		}
	}
	// An operation agents may call: their role is not why it refused.
	status, body, header = 403, `{"message":"Not this kind."}`, nil
	_, err := (&Platform{Env: env}).Do(context.Background(), Request{App: "parts", Method: "GET", Path: "/p", Roles: []string{"qits:agent"}})
	if err == nil || strings.Contains(err.Error(), "reads but does not write") {
		t.Error(err)
	}
	// Nor is it for an admin agent, which holds qits:agent too and writes (qits-5558).
	admin := "h." + base64.RawURLEncoding.EncodeToString([]byte(`{"groups":["qits:agent","qits:admin-agent"]}`)) + ".s"
	request := Request{App: "parts", Method: "GET", Path: "/p", Roles: []string{"qits:admin"}}
	own := maps.Clone(env)
	own["QITS_TOKEN"] = admin
	for name, p := range map[string]*Platform{"its own token": {Env: own}, "a handed one": {Env: env, Handed: admin}} {
		if _, err := p.Do(context.Background(), request); err == nil || strings.Contains(err.Error(), "does not write") || !strings.Contains(err.Error(), "Not this kind.") {
			t.Error(name, err)
		}
	}
}

func TestTheTokenStaysOnThePlatform(t *testing.T) {
	reached := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer other.Close()
	env := service(t, "parts", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL, 307) })
	_, err := get(env, "parts", "/p")
	failed(t, err, "answered HTTP 307 (a redirect to "+other.URL+")", 1)

	host := strings.TrimPrefix(other.URL, "http://")
	for _, c := range []struct {
		env  Env
		path string
	}{
		// The path of a spec cannot name another host.
		{env, "@" + host + "/p"},
		{Env{"QITS_TOKEN": "x", "QITS_DOMAIN": "example.org"}, ".evil.example/p"},
		// The public host may be hostile.
		{Env{"QITS_TOKEN": "x", "QITS_DOMAIN": "example.org", "QITS_PUBLIC_URL": "https://public.qits.example.org"}, "/p"},
		// A session of another shape of platform needs the address stated.
		{Env{"XDG_CONFIG_HOME": testkit.SignIn(t, "http://idp."+host+"/idp", time.Hour, time.Hour)}, "/p"},
	} {
		app := "parts"
		if c.env["QITS_PUBLIC_URL"] != "" {
			app = "public"
		}
		_, err := get(c.env, app, c.path)
		failed(t, err, "Your token is not sent to ", 2)
	}
	if reached {
		t.Error("another host was called")
	}
	_, err = get(Env{"QITS_TOKEN": "x", "QITS_PARTS_URL": "http://a b"}, "parts", "/p")
	failed(t, err, "is not a usable parts address", 2)
}

func TestUnreachable(t *testing.T) {
	_, err := get(Env{"QITS_TOKEN": "x", "QITS_PARTS_URL": "http://127.0.0.1:1"}, "parts", "/p?q=1")
	failed(t, err, "Cannot reach http://127.0.0.1:1/p?q=1: ", 1)
	release := make(chan struct{})
	env := service(t, "parts", func(http.ResponseWriter, *http.Request) { <-release })
	defer close(release)
	_, err = (&Platform{Env: env}).Do(context.Background(), Request{App: "parts", Method: "GET", Path: "/p", Timeout: 50 * time.Millisecond})
	failed(t, err, "/p: no answer within 50ms", 1)
}

func TestWorkspaceTokenFile(t *testing.T) {
	env := service(t, "parts", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, r.Header.Get("Authorization")) })
	delete(env, "QITS_TOKEN")
	file := filepath.Join(t.TempDir(), "token")
	env["QITS_TOKEN_FILE"] = file
	_, err := get(env, "parts", "/p")
	failed(t, err, "The workspace token file "+file+" (QITS_TOKEN_FILE) cannot be read: no such file", 2)
	os.WriteFile(file, []byte(" \n"), 0o600)
	_, err = get(env, "parts", "/p")
	failed(t, err, "is empty.", 2)
	os.WriteFile(file, []byte("from-file\n"), 0o600)
	if got, err := get(env, "parts", "/p"); err != nil || got != "Bearer from-file" {
		t.Error(got, err)
	}
	os.Chmod(file, 0)
	_, err = get(env, "parts", "/p")
	failed(t, err, "permission denied", 2)
	env["QITS_TOKEN_FILE"] = t.TempDir()
	_, err = get(env, "parts", "/p")
	failed(t, err, "it is not a readable file", 2)
}

func TestTheSessionIsRefreshedForACall(t *testing.T) {
	idp := testkit.NewIdp(t)
	env := service(t, "parts", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, r.Header.Get("Authorization")) })
	delete(env, "QITS_TOKEN")
	env["XDG_CONFIG_HOME"] = testkit.SignIn(t, idp.URL+"/idp", 0, time.Hour)
	if got, err := get(env, "parts", "/p"); err != nil || got != "Bearer access-1" {
		t.Error(got, err)
	}
}

func TestInPlatform(t *testing.T) {
	status := 403
	env := service(t, "parts", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) })
	delete(env, "QITS_TOKEN")
	env["QITS_PLATFORM"] = "true"
	_, err := get(env, "parts", "/p")
	failed(t, err, "There is no credential in this environment", 2)

	token := func(claims string) string { return "h." + base64.RawURLEncoding.EncodeToString([]byte(claims)) + ".s" }
	call := func(token string) string {
		_, err := (&Platform{Env: env, Handed: token}).Do(context.Background(), Request{App: "parts", Method: "GET", Path: "/p"})
		return err.Error()
	}
	agent := token(`{"groups":["qits:agent"],"aud":["other","qits-platform"]}`)
	if got := call(agent); !strings.HasPrefix(got, agentIsReadOnly) {
		t.Error(got)
	}
	for _, person := range []string{token(`{"groups":"qits:admin","aud":"x"}`), "opaque", "a.!.c"} {
		if got := call(person); !strings.HasPrefix(got, "Your roles do not allow this") {
			t.Error(got)
		}
	}
	status = 401
	if got := call(agent); !strings.HasPrefix(got, "401 - this service did not accept the workspace credential, which asked the idp for the audience qits-platform\n") {
		t.Error(got)
	}
}

func TestCompanion(t *testing.T) {
	proxy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer proxy.Close()
	address := proxy.Addr().String()
	signedIn := testkit.SignIn(t, "https://idp.qits.example.org/idp", time.Hour, time.Hour)
	joined := t.TempDir()
	for home, domain := range map[string]string{signedIn: "", joined: "Example.org"} {
		os.MkdirAll(filepath.Join(home, "qits"), 0o700)
		os.WriteFile(filepath.Join(home, "qits", "access.json"), []byte(`{"proxy":"http://`+address+`","domain":"`+domain+`"}`), 0o600)
	}
	chosen := func(c *companion, raw string) string {
		request, _ := http.NewRequest("GET", raw, nil)
		to, _ := c.choose(request)
		if to == nil {
			return ""
		}
		return to.String()
	}
	for _, home := range []string{signedIn, joined} {
		c := companionOf(Env{"XDG_CONFIG_HOME": home}, io.Discard)
		for raw, want := range map[string]string{
			"https://projects.qits.example.org/x": "http://" + address,
			"http://projects.qits.example.org/x":  "",
			"https://nodes.example.org/x":         "http://" + address,
			"http://nodes.example.org/x":          "",
			"https://laptop.nodes.example.org/":   "",
			"https://xnodes.example.org/":         "",
			"https://nodes.example.org.evil.org/": "",
			"https://qits.example.org.evil.org/":  "",
			"https://127.0.0.1/":                  "",
		} {
			if got := chosen(c, raw); got != want {
				t.Errorf("%s: %q", raw, got)
			}
		}
	}
	none := t.TempDir()
	for name, env := range map[string]Env{
		"off":        {"XDG_CONFIG_HOME": signedIn, "QITS_NETWORK_ACCESS_PROXY": "off"},
		"token":      {"XDG_CONFIG_HOME": signedIn, "QITS_TOKEN": "x"},
		"no file":    {"XDG_CONFIG_HOME": none},
		"no session": {"XDG_CONFIG_HOME": none, "QITS_NETWORK_ACCESS_PROXY": "127.0.0.1"},
		"no address": {"XDG_CONFIG_HOME": signedIn, "QITS_NETWORK_ACCESS_PROXY": "http://"},
	} {
		if companionOf(env, io.Discard) != nil {
			t.Errorf("%s: a companion", name)
		}
	}
	var said strings.Builder
	c := companionOf(Env{"XDG_CONFIG_HOME": signedIn, "QITS_NETWORK_ACCESS_PROXY": "127.0.0.1:1"}, &said)
	for range 2 {
		if got := chosen(c, "https://projects.qits.example.org/x"); got != "" {
			t.Error(got)
		}
	}
	if strings.Count(said.String(), "does not answer") != 1 {
		t.Error(said.String())
	}
	if c := companionOf(Env{"XDG_CONFIG_HOME": signedIn, "QITS_NETWORK_ACCESS_PROXY": "127.0.0.1"}, io.Discard); c.proxy.Host != "127.0.0.1:47813" {
		t.Error(c.proxy)
	}
	// A workspace is told its companion, and reads no file of a workstation.
	workspace := Env{"XDG_CONFIG_HOME": signedIn, "QITS_TOKEN": "x", "QITS_DOMAIN": "Example.com", "QITS_NETWORK_ACCESS_PROXY": address}
	c = companionOf(workspace, io.Discard)
	for raw, want := range map[string]string{
		"https://projects.qits.example.com/x": "http://" + address,
		"https://nodes.example.com/x":         "http://" + address,
		"https://nodes.example.org/x":         "",
		"https://projects.qits.example.org/x": "",
	} {
		if got := chosen(c, raw); got != want {
			t.Errorf("workspace: %s: %q", raw, got)
		}
	}
	for name, value := range map[string]string{"QITS_DOMAIN": "", "QITS_NETWORK_ACCESS_PROXY": "off"} {
		env := maps.Clone(workspace)
		env[name] = value
		if companionOf(env, io.Discard) != nil {
			t.Errorf("workspace with %s=%q: a companion", name, value)
		}
	}
}

func TestProcessEnv(t *testing.T) {
	t.Setenv("QITS_X", "a=b")
	if got := ProcessEnv()["QITS_X"]; got != "a=b" {
		t.Error(got)
	}
}
