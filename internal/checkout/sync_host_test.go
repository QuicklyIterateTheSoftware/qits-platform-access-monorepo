package checkout

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/testkit"
)

// newClone is a person's clone of the wrapper from a git host, every repository
// on main (qits-5080). Its ssh does not connect: it writes down whom it was to
// call.
func newClone(t *testing.T) *hosts {
	h := newHosts(t)
	h.write("ssh", "#!/bin/sh\necho \"$@\" >>'"+h.path("called")+"'\nexit 255\n")
	os.Chmod(h.path("ssh"), 0o755)
	h.env["GIT_SSH_COMMAND"] = h.path("ssh")
	h.onMain()
	return h
}

func (h *hosts) onMain() {
	for _, dir := range []string{"work/parts/svc", nested} {
		h.git(dir, "switch", "-q", "main")
	}
}

func (h *hosts) sync() (out string, exit int) {
	h.t.Helper()
	var o, e testkit.Log
	exit = h.app(&o, &e).Run(context.Background(), []string{"checkout", "sync", "--path", h.path("work")})
	h.t.Logf("exit %d\n%s%s", exit, o.String(), e.String())
	if strings.Contains(o.String()+e.String(), containerToken) {
		h.t.Error("it printed the token")
	}
	return o.String(), exit
}

// wantNobody is wantNobodyElse for a foreign host over ssh too.
func (h *hosts) wantNobody() {
	h.t.Helper()
	h.wantNobodyElse()
	if called, _ := os.ReadFile(h.path("called")); len(called) > 0 {
		h.t.Errorf("ssh was started: %s", called)
	}
	if _, err := os.Stat(h.path("ran")); err == nil {
		h.t.Error("the command of an ext:: address ran")
	}
}

// configs are the settings of the clone and of its submodules' clones.
func (h *hosts) configs() string {
	out := ""
	for _, file := range []string{"config", "modules/svc/config", "modules/svc/modules/webui/config"} {
		text, _ := os.ReadFile(h.path("work/.git/" + file))
		out += file + "\n" + string(text)
	}
	return out
}

func hostOf(address string) string {
	at, _ := url.Parse(address)
	return at.Host
}

const (
	svc   = "parts/svc"
	webui = "parts/svc/src/webui"
)

func (h *hosts) forgetSvc()   { h.forget("work", svc, "svc") }
func (h *hosts) forgetWebui() { h.forget("work/parts/svc", "src/webui", "svc/modules/webui") }

func TestSyncAsksNoOtherHost(t *testing.T) {
	declared := func(address func(*hosts) string) func(*hosts) {
		return func(h *hosts) {
			h.declare("wrap", "submodule.svc.url", address(h))
			h.forgetSvc()
		}
	}
	origin := func(dir string, address func(*hosts) string) func(*hosts) {
		return func(h *hosts) { h.git(dir, "remote", "set-url", "origin", address(h)) }
	}
	is := func(address string) func(*hosts) string { return func(*hosts) string { return address } }
	ext := func(h *hosts) string { return "ext::sh -c touch% " + h.path("ran") }

	for name, c := range map[string]struct {
		scene  func(*hosts)
		label  string // the submodule that is left alone
		reason string // "" is the foreign host
	}{
		"new, absolute":              {declared(func(h *hosts) string { return h.foreign + "svc" }), svc, ""},
		"new, relative":              {declared(func(h *hosts) string { return h.climb + "svc" }), svc, ""},
		"new, ssh":                   {declared(is("ssh://git@evil.invalid/svc")), svc, "evil.invalid"},
		"new, ssh in the short form": {declared(is("git@evil.invalid:svc")), svc, "evil.invalid"},
		"new, ext":                   {declared(ext), svc, "ext"},
		"new, file":                  {declared(func(h *hosts) string { return "file://" + h.path("git/p/svc") }), svc, "on this machine"},
		"new, git":                   {declared(is("git://127.0.0.1:1/svc")), svc, "git://"},
		"new and nested, absolute": {func(h *hosts) {
			h.declare("svc", "submodule.webui.url", h.foreign+"webui")
			h.forgetWebui()
		}, webui, ""},
		"new and nested, relative": {func(h *hosts) {
			h.declare("svc", "submodule.webui.url", h.climb+"webui")
			h.forgetWebui()
		}, webui, ""},
		"new and nested, in a new one": {func(h *hosts) {
			h.declare("svc", "submodule.webui.url", h.climb+"webui")
			h.forgetSvc()
			h.git("seed/wrap/parts/svc", "pull", "-q", "origin", "main")
			h.commit("wrap")
		}, webui, ""},
		"new, under a second name": {func(h *hosts) {
			h.git("seed/wrap", "config", "-f", ".gitmodules", "submodule.other.path", svc)
			h.declare("wrap", "submodule.other.url", h.climb+"svc")
			h.forgetSvc()
		}, svc, ""},
		"new, below an entry for the folder": {func(h *hosts) {
			h.git("seed/wrap", "config", "-f", ".gitmodules", "--remove-section", "submodule.svc")
			for _, set := range [][2]string{{"all.path", "parts"}, {"all.url", "../svc"}, {"glob.path", "parts/*"}, {"glob.url", "../svc"}, {"svc.path", svc}, {"svc.url", h.climb + "svc"}} {
				h.git("seed/wrap", "config", "-f", ".gitmodules", "submodule."+set[0], set[1])
			}
			h.commit("wrap")
			h.forgetSvc()
		}, svc, ""},
		"the stored address of a new one": {func(h *hosts) {
			h.forgetWebui()
			h.git("work/parts/svc", "config", "submodule.webui.url", h.foreign+"webui")
		}, webui, ""},
		"the origin":             {origin("work/parts/svc", func(h *hosts) string { return h.foreign + "svc" }), svc, ""},
		"the origin of a nested": {origin(nested, func(h *hosts) string { return h.foreign + "webui" }), webui, ""},
		"the origin, ssh":        {origin("work/parts/svc", is("git@evil.invalid:svc")), svc, "evil.invalid"},
		"the origin, ext":        {origin("work/parts/svc", ext), svc, "ext"},
		"the origin, file":       {origin("work/parts/svc", func(h *hosts) string { return h.path("git/p/svc") }), svc, "on this machine"},
		"the origin of one that is not checked out": {func(h *hosts) {
			h.git("work/parts/svc", "remote", "set-url", "origin", h.foreign+"svc")
			h.git("work", "submodule", "--quiet", "deinit", "-f", svc)
			h.write("seed/svc/file", "2")
			h.commit("svc")
			h.git("seed/wrap/parts/svc", "pull", "-q", "origin", "main")
			h.commit("wrap")
		}, svc, ""},
		"a person's rule that leads away": {func(h *hosts) {
			h.git(".", "config", "--global", "url."+h.foreign+"svc.insteadOf", h.base+"svc")
		}, svc, ""},
		"a redirect": {func(h *hosts) { h.moved = "svc" }, svc, "redirects"},
		"a redirect of a new one": {func(h *hosts) {
			h.moved = "webui"
			h.forgetWebui()
		}, webui, "redirects"},
		"a redirect that the person allows for the host": {func(h *hosts) {
			h.moved = "webui"
			h.git(".", "config", "--global", "http."+h.base+".followRedirects", "true")
			h.forgetWebui()
		}, webui, "redirects"},
		"a redirect, with the login in the origin": {func(h *hosts) {
			h.moved = "svc"
			h.git("work/parts/svc", "remote", "set-url", "origin", strings.Replace(h.base, "://", "://oauth2:"+containerToken+"@", 1)+"svc")
		}, svc, "redirects"},
		"the origin, with a header for every host": {func(h *hosts) {
			h.git(".", "config", "--global", "http.extraHeader", "Authorization: Bearer "+containerToken)
			h.git("work/parts/svc", "remote", "set-url", "origin", h.foreign+"svc")
			h.git(".", "config", "--global", "http."+h.base+".extraHeader", "")
		}, svc, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newClone(t)
			// It has something new, which goes on whatever a submodule says.
			h.write("seed/wrap/file", "2")
			h.commit("wrap")
			c.scene(h)
			before := h.configs()
			out, exit := h.sync()
			h.wantNobody()
			if exit != 1 {
				t.Errorf("exit %d", exit)
			}
			if !strings.Contains(out, ".  +") {
				t.Error("the root was not moved")
			}
			if c.reason == "" {
				c.reason = hostOf(h.foreign)
			}
			found := false
			for _, line := range strings.Split(out, "\n") {
				found = found || strings.HasPrefix(line, c.label+"  skipped: ") && strings.Contains(line, c.reason)
			}
			if !found {
				t.Errorf("no line names %s and %q", c.label, c.reason)
			}
			if after := h.configs(); c.reason != "redirects" && !strings.Contains(name, "in a new one") && after != before {
				t.Errorf("the settings were\n%s\nand are\n%s", before, after)
			}
		})
	}
}

// What a person set stays, and works, as long as it is on the origin's host.
func TestSyncKeepsAnOwnOrigin(t *testing.T) {
	for name, scene := range map[string]func(*hosts){
		"another repository of the host": func(h *hosts) {
			h.git(".", "clone", "-q", "--bare", "git/p/webui", "git/p/fork")
			h.git(nested, "remote", "set-url", "origin", h.base+"fork")
		},
		"another folder of the host": func(h *hosts) {
			h.git(".", "clone", "-q", "--bare", "git/p/webui", "git/q/webui")
			h.git(nested, "remote", "set-url", "origin", strings.Replace(h.base, "/p/", "/q/", 1)+"webui")
		},
		"with a login": func(h *hosts) {
			h.git(nested, "remote", "set-url", "origin", strings.Replace(h.base, "://", "://me@", 1)+"webui")
		},
		"a rule that leads to the host": func(h *hosts) {
			h.git(".", "config", "--global", "url."+h.base+".insteadOf", "ours:")
			h.git(nested, "remote", "set-url", "origin", "ours:webui")
		},
		"a rule for the whole host": func(h *hosts) {
			h.git(".", "config", "--global", "url."+h.base+".insteadOf", "https://git.example/p/")
			h.git("work", "remote", "set-url", "origin", "https://git.example/p/wrap")
		},
		"a second remote elsewhere": func(h *hosts) {
			h.git(nested, "remote", "add", "elsewhere", h.foreign+"webui")
			h.git(nested, "config", "branch.main.remote", "elsewhere")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newClone(t)
			scene(h)
			before := h.configs()
			if out, exit := h.sync(); exit != 0 || !strings.Contains(out, "0 skipped, 3 up to date") {
				t.Errorf("exit %d", exit)
			}
			if after := h.configs(); after != before {
				t.Errorf("the settings were\n%s\nand are\n%s", before, after)
			}
			h.wantNobody()
		})
	}
}

// New ones, as they are declared: beside the origin, elsewhere on its host, and
// by the person's rules.
func TestSyncMakesNewOnes(t *testing.T) {
	for name, scene := range map[string]func(*hosts){
		"relative": func(h *hosts) { h.forgetSvc() },
		"relative, on a host that wants .git": func(h *hosts) {
			h.declare("svc", "submodule.webui.url", "../webui.git")
			h.git("seed/wrap/parts/svc", "pull", "-q", "origin", "main")
			h.declare("wrap", "submodule.svc.url", "../svc.git")
			h.suffix = true
			h.git("work", "remote", "set-url", "origin", h.base+"wrap.git")
			h.forgetSvc()
		},
		"absolute, in another folder": func(h *hosts) {
			h.git(".", "clone", "-q", "--bare", "git/p/svc", "git/q/lib")
			h.git(".", "clone", "-q", "--bare", "git/p/webui", "git/q/webui")
			h.declare("wrap", "submodule.svc.url", strings.Replace(h.base, "/p/", "/q/", 1)+"lib")
			h.forgetSvc()
		},
		"its clone is there, and is behind": func(h *hosts) {
			h.git("work", "submodule", "--quiet", "deinit", "-f", svc)
			h.write("seed/svc/file", "2")
			h.commit("svc")
			h.git("seed/wrap/parts/svc", "pull", "-q", "origin", "main")
			h.commit("wrap")
			h.git(".", "--git-dir="+h.path("work/.git/modules/svc"), "config", "remote.elsewhere.url", h.foreign+"svc")
			h.git(".", "--git-dir="+h.path("work/.git/modules/svc"), "config", "branch.main.remote", "elsewhere")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newClone(t)
			scene(h)
			if out, exit := h.sync(); exit != 0 || !strings.Contains(out, svc+"  new") {
				t.Errorf("exit %d", exit)
			}
			for _, dir := range []string{"work/parts/svc", nested} {
				if at := h.git(dir, "branch", "--show-current"); at != "main" {
					t.Errorf("%s is on %q", dir, at)
				}
			}
			h.wantNobody()
			if out, exit := h.sync(); exit != 0 || !strings.Contains(out, "0 new, 0 skipped") {
				t.Errorf("the second time: exit %d", exit)
			}
			h.wantNobody()
		})
	}
}

// A rule in the settings of the wrapper's clone alone. Git does not read them
// when it clones a submodule, and would go to the address as it is declared.
func TestSyncAndARuleOfTheCloneAlone(t *testing.T) {
	h := newClone(t)
	h.declare("wrap", "submodule.svc.url", h.foreign+"svc")
	h.git("work", "config", "url."+h.base+".insteadOf", h.foreign)
	h.forgetSvc()
	if out, _ := h.sync(); !strings.Contains(out, svc+"  new") {
		t.Error("it is not there")
	}
	h.wantNobody()
	// The submodule itself does not have the rule.
	if out, exit := h.sync(); exit != 1 || !strings.Contains(out, svc+"  skipped: its origin is "+strings.TrimSuffix(h.foreign, "/git/p/")) {
		t.Errorf("exit %d", exit)
	}
	h.wantNobody()
}

// Without an origin of the wrapper nobody can say which host is its own.
func TestSyncWithoutAnOrigin(t *testing.T) {
	h := newClone(t)
	h.git("work", "remote", "remove", "origin")
	served := h.served
	if out, exit := h.sync(); exit != 1 || !strings.Contains(out, svc+"  skipped: its origin is ") || h.served != served {
		t.Errorf("exit %d, %d requests", exit, h.served-served)
	}
}

func TestAddresses(t *testing.T) {
	for url, want := range map[string]address{
		"https://github.com/o/r.git":        {"https", "github.com", "443"},
		"https://me:a%40b@GitHub.com:443/o": {"https", "github.com", "443"},
		"http://h:8080":                     {"http", "h", "8080"},
		"git@github.com:o/r":                {"ssh", "github.com", "22"},
		"github-work:o/r":                   {"ssh", "github-work", "22"},
		"ssh://git@h:2222/r":                {"ssh", "h", "2222"},
		"git+ssh://h/r":                     {"ssh", "h", "22"},
		"ssh://[::1]:22/r":                  {"ssh", "[::1]", "22"},
		"/srv/r":                            {kind: local},
		"../r":                              {kind: local},
		"/srv/a:b":                          {kind: local},
		"file:///srv/r":                     {kind: local},
		"":                                  {},
		"origin":                            {},
		"-x/y":                              {},
		"ext::sh -c x":                      {},
		"http::http://h/r":                  {},
		"ftp://h/r":                         {},
		"HTTPS://h/r":                       {},
		"https://h?@good/r":                 {},
		"https://evil\\@good/r":             {},
		"https://evil#@good/r":              {},
		"https://a@b@good/r":                {},
		"https://good%2F.evil/r":            {},
		"ssh://evil%2F@good/r":              {},
		"https://good\n.evil/r":             {},
		"x/y://h/r":                         {},
		"https:///r":                        {},
	} {
		if got := addressOf(url); got != want {
			t.Errorf("%q: %+v, want %+v", url, got, want)
		}
	}
	for _, c := range []struct {
		own, other string
		want       bool
	}{
		{"https://h/a", "https://h/b", true},
		{"https://h/a", "git@h:b", true},
		{"git@h:a", "https://h/b", true},
		{"http://h/a", "https://h/b", true},
		{"https://h:8443/a", "ssh://h/b", true},
		{"/srv/a", "file:///srv/b", true},
		{"https://h/a", "http://h/b", false},
		{"https://h/a", "git://h/b", false},
		{"https://h/a", "https://h:8443/b", false},
		{"https://h/a", "ssh://h:2222/b", false},
		{"https://h/a", "https://g.h/b", false},
		{"https://h/a", "/srv/b", false},
		{"/srv/a", "https://h/b", false},
		{"ext::a", "ext::a", false},
	} {
		if got := addressOf(c.own).allows(addressOf(c.other)); got != c.want {
			t.Errorf("%s from %s: %t", c.other, c.own, got)
		}
	}
	if text := said("https://me:secret@evil/r"); text != "https://evil" {
		t.Error(text)
	}
}

// A relative address becomes what git itself makes of it.
func TestBesideIsGits(t *testing.T) {
	w := newWorld(t)
	for _, c := range [][2]string{
		{"https://h/git/p/wrap", "../svc.git"}, {"https://h/git/p/wrap/", "./sub"}, {"https://h/git/p/wrap.git", "../../q/svc/"},
		{"https://h/git/p/wrap", "../../../../evil/svc"}, {"https://h/git/p/wrap", "../../../../../evil:svc"}, {"https://h/w", ".././../x"},
		{"git@h:o/wrap", "../svc"}, {"git@h:wrap", "../svc"}, {"git@h:o/wrap", "../../q/svc"}, {"/srv/git/wrap", "../svc"},
		{"file:///srv/wrap", "../svc"}, {"https://h/wrap", "https://x/y"},
	} {
		w.git("work", "remote", "set-url", "origin", c[0])
		w.git("work", "config", "-f", ".gitmodules", "submodule.svc.url", c[1])
		w.git("work", "config", "--unset", "submodule.svc.url")
		w.git("work", "submodule", "--quiet", "init")
		if got, want := beside(c[0], c[1]), w.git("work", "config", "submodule.svc.url"); got != want {
			t.Errorf("%s from %s: %s, git makes %s", c[1], c[0], got, want)
		}
	}
	if got := beside("git@h:wrap", "../../svc"); got != "" {
		t.Error(got)
	}
}
