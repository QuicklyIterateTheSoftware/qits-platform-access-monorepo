package checkout

import (
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// hosts are a git host that wants the container's token, over HTTP, and a
// foreign one that must never hear of the checkout (qits-5078).
type hosts struct {
	*world
	base    string // the project's repositories on the git host
	foreign string // the same on the foreign host
	climb   string // a relative submodule URL that leads to foreign
	suffix  bool   // the git host knows its repositories with ".git" only, as others do
	moved   string // a repository that the git host redirects to the foreign one

	served, hits, leaks int
}

const containerToken = "the-container-token"

func newHosts(t *testing.T) *hosts {
	h := &hosts{world: newWorld(t)}
	backend := &cgi.Handler{Path: filepath.Join(h.git(".", "--exec-path"), "git-http-backend"), Root: "/git",
		Env: []string{"GIT_PROJECT_ROOT=" + h.path("git"), "GIT_HTTP_EXPORT_ALL=1", "GIT_CONFIG_NOSYSTEM=1"}}
	serve := func(rw http.ResponseWriter, r *http.Request) {
		r.URL.Path = strings.Replace(r.URL.Path, ".git/", "/", 1)
		backend.ServeHTTP(rw, r)
	}
	// It asks for a login, so that git offers the one it has.
	foreign := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		h.hits++
		_, said, _ := r.BasicAuth()
		if said != "" || strings.Contains(r.Header.Get("Authorization"), containerToken) {
			h.leaks++
		}
		h.mu.Unlock()
		if said == "" {
			rw.Header().Set("WWW-Authenticate", `Basic realm="foreign"`)
			rw.WriteHeader(401)
			return
		}
		serve(rw, r)
	}))
	t.Cleanup(foreign.Close)
	host := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if _, token, _ := r.BasicAuth(); token != containerToken {
			rw.Header().Set("WWW-Authenticate", `Basic realm="git"`)
			rw.WriteHeader(401)
			return
		}
		h.mu.Lock()
		h.served++
		suffix, moved := h.suffix, h.moved
		h.mu.Unlock()
		if name := strings.Split(r.URL.Path, "/")[3]; moved != "" && strings.TrimSuffix(name, ".git") == moved {
			http.Redirect(rw, r, foreign.URL+r.URL.RequestURI(), http.StatusFound)
			return
		} else if suffix && !strings.HasSuffix(name, ".git") {
			http.NotFound(rw, r)
			return
		}
		serve(rw, r)
	}))
	t.Cleanup(host.Close)
	h.base, h.foreign = host.URL+"/git/p/", foreign.URL+"/git/p/"
	h.climb = "../../../../" + strings.TrimPrefix(h.foreign, "http://")

	// The helper of the container's image: it answers for one host.
	h.write("helper", "#!/bin/sh\n[ \"$1\" = get ] || exit 0\nwhile IFS= read -r line && [ -n \"$line\" ]; do\n"+
		"  case \"$line\" in host=*) host=${line#host=} ;; esac\ndone\n"+
		"[ \"$host\" = '"+strings.TrimPrefix(host.URL, "http://")+"' ] || exit 0\n"+
		"printf 'username=oauth2\\npassword="+containerToken+"\\n\\n'\n")
	os.Chmod(h.path("helper"), 0o755)
	h.git(".", "config", "--global", "credential.helper", h.path("helper"))
	h.git(".", "config", "--global", "http.receivepack", "false")
	h.clone("wrap")
	return h
}

func (h *hosts) clone(name string) {
	os.RemoveAll(h.path("work"))
	h.git(".", "clone", "-q", "--recurse-submodules", h.base+name, "work")
}

// forget removes the clone of a submodule, so that git clones it again.
func (h *hosts) forget(parent, path, store string) {
	h.git(parent, "submodule", "--quiet", "deinit", "-f", path)
	if err := os.RemoveAll(h.path("work/.git/modules/" + store)); err != nil {
		h.t.Fatal(err)
	}
}

// follow releases a new webui and holds it.
func (h *hosts) follow(version string, args ...string) (errs string, exit int) {
	h.t.Helper()
	h.bump(version)
	h.set(changed("wrap", "p", version, "FINALIZED"))
	_, errs, exit = h.once(args...)
	return errs, exit
}

func (h *hosts) moves(version string) {
	h.t.Helper()
	if errs, exit := h.follow(version); exit != 0 {
		h.t.Error(errs)
	} else {
		h.at(version)
	}
}

func (h *hosts) wantNobodyElse() {
	h.t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.hits != 0 {
		h.t.Errorf("the foreign host got %d requests", h.hits)
	}
	if h.leaks != 0 {
		h.t.Errorf("the foreign host got a token %d times", h.leaks)
	}
}

func (h *hosts) declare(name, key, value string) {
	h.git("seed/"+name, "config", "-f", ".gitmodules", key, value)
	h.commit(name)
}

const nested = "work/parts/svc/src/webui"

func TestNoSubmoduleLeadsToAnotherHost(t *testing.T) {
	for name, scene := range map[string]func(*hosts){
		"a new nested one, relative": func(h *hosts) {
			h.declare("svc", "submodule.webui.url", h.climb+"webui")
			h.forget("work/parts/svc", "src/webui", "svc/modules/webui")
		},
		"a new nested one, absolute": func(h *hosts) {
			h.declare("svc", "submodule.webui.url", h.foreign+"webui")
			h.forget("work/parts/svc", "src/webui", "svc/modules/webui")
		},
		"a new one": func(h *hosts) {
			h.declare("wrap", "submodule.svc.url", h.climb+"svc")
			h.forget("work", "parts/svc", "svc")
		},
		"the origin of one": func(h *hosts) { h.git("work/parts/svc", "remote", "set-url", "origin", h.foreign+"svc") },
		"the origin of a nested one": func(h *hosts) {
			h.git(nested, "remote", "set-url", "origin", h.foreign+"webui")
		},
		"the origin of one that is not checked out": func(h *hosts) {
			h.git("work/parts/svc", "remote", "set-url", "origin", h.foreign+"svc")
			h.git("work", "submodule", "--quiet", "deinit", "-f", "parts/svc")
		},
		"the stored url of a nested one": func(h *hosts) {
			h.forget("work/parts/svc", "src/webui", "svc/modules/webui")
			h.git("work/parts/svc", "config", "submodule.webui.url", h.foreign+"webui")
		},
		"under another name for the same path": func(h *hosts) {
			h.git("seed/wrap", "config", "-f", ".gitmodules", "submodule.other.path", "parts/svc")
			h.declare("wrap", "submodule.other.url", h.climb+"svc")
			h.forget("work", "parts/svc", "svc")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHosts(t)
			scene(h)
			h.moves("2026.1.2")
			h.wantNobodyElse()
			h.moves("2026.1.3")
			h.wantNobodyElse()
		})
	}
}

// An entry whose path is a folder makes git update what is below it too.
func TestAnEntryForAFolderSmugglesNoURL(t *testing.T) {
	h := newHosts(t)
	h.git("seed/wrap", "config", "-f", ".gitmodules", "--remove-section", "submodule.svc")
	for _, set := range [][2]string{{"root.path", "."}, {"root.url", "../webui"}, {"all.path", "parts"}, {"all.url", "../svc"},
		{"svc.path", "parts/svc"}, {"svc.url", h.climb + "svc"}} {
		h.git("seed/wrap", "config", "-f", ".gitmodules", "submodule."+set[0], set[1])
	}
	h.commit("wrap")
	h.forget("work", "parts/svc", "svc")
	h.moves("2026.1.2")
	h.wantNobodyElse()
	if at := h.git("work", "config", "--get-all", "remote.origin.url"); at != h.base+"wrap" {
		t.Error("the root's own origin is now", at)
	}
}

func TestSiblings(t *testing.T) {
	for _, c := range [][3]string{
		{"https://h/git/p/wrap", "../svc.git", "https://h/git/p/svc.git"},
		{"https://h/git/p/wrap/", "../../../../evil/svc", "https://h/git/p/svc"},
		{"https://github.com/o/wrap.git", "https://evil/x/svc/", "https://github.com/o/svc"},
		{"git@github.com:o/wrap.git", "../svc.git", "git@github.com:o/svc.git"},
		{"git@h:wrap.git", "git@evil:svc.git", "git@h:svc.git"},
		{"ssh://git@h:22/wrap", "../svc", "ssh://git@h:22/svc"},
		{"https://h:1", "../evil", "https://h:1/evil"},
		{"https://h/wrap", "", "https://h/name"},
		{"/srv/git/wrap", "../svc", "/srv/git/svc"},
	} {
		if got := (origin{parent: parentOf(c[0])}).sibling(c[1], "name"); got != c[2] {
			t.Errorf("%s from %s: %s, want %s", c[1], c[0], got, c[2])
		}
	}
}

func TestNoRedirectIsFollowed(t *testing.T) {
	h := newHosts(t)
	h.moved = "webui"
	if errs, exit := h.follow("2026.1.2"); exit != 1 {
		t.Errorf("exit %d\n%s", exit, errs)
	}
	h.wantNobodyElse()
	// Nothing was moved, and it follows when the repository is back.
	if at := h.git("work", "describe", "--tags"); at != "2026.1.1" {
		t.Error(at)
	}
	// Nor by the clone of a new one.
	h.forget("work/parts/svc", "src/webui", "svc/modules/webui")
	if errs, exit := h.follow("2026.1.3"); exit != 1 {
		t.Errorf("exit %d\n%s", exit, errs)
	}
	h.wantNobodyElse()
	h.moved = ""
	h.moves("2026.1.4")
}

// The URLs of a checkout that is in order stay as they are.
func TestAGoodURLStays(t *testing.T) {
	h := newHosts(t)
	h.git("work/parts/svc", "remote", "set-url", "origin", h.base+"svc.git")
	before := h.git("work/parts/svc", "config", "--local", "--list") + h.git(nested, "config", "--local", "--list")
	h.moves("2026.1.2")
	if after := h.git("work/parts/svc", "config", "--local", "--list") + h.git(nested, "config", "--local", "--list"); after != before {
		t.Errorf("was\n%s\nis\n%s", before, after)
	}
	h.wantNobodyElse()
}

// Work in the checkout stops the move, whatever its URLs are, and a URL that is
// set right is no work.
func TestSetURLsAreNoChange(t *testing.T) {
	h := newHosts(t)
	h.git(nested, "remote", "set-url", "origin", h.foreign+"webui")
	h.write(nested+"/file", "mine")
	if errs, exit := h.follow("2026.1.2"); exit != 1 || !strings.Contains(errs, "parts/svc/src/webui (changes in the submodule)") {
		t.Errorf("exit %d\n%s", exit, errs)
	}
	if got, _ := os.ReadFile(h.path(nested + "/file")); string(got) != "mine" || h.git("work", "describe", "--tags") != "2026.1.1" {
		t.Error("it was touched")
	}
	h.git(nested, "checkout", "-q", "file")
	h.moves("2026.1.3")
	h.wantNobodyElse()
}

// Another host than the platform's: it knows a repository by its name with
// ".git" only, and a submodule's name in .gitmodules is not the repository's.
func TestACheckoutFromAnotherHost(t *testing.T) {
	h := newHosts(t)
	h.suffix = true
	h.git("seed/wrap", "config", "-f", ".gitmodules", "--rename-section", "submodule.svc", "submodule.parts/svc")
	h.declare("wrap", "submodule.parts/svc.url", "../svc.git")
	h.declare("svc", "submodule.webui.url", "../webui.git")
	h.bump("2026.1.2")
	h.clone("wrap.git")
	h.git("work", "checkout", "-q", "--detach")
	h.forget("work", "parts/svc", "parts/svc")
	if errs, exit := h.follow("2026.1.3", "--repository", "wrap"); exit != 0 {
		t.Error(errs)
	} else {
		h.at("2026.1.3")
	}
	h.wantNobodyElse()
}
