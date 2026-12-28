package registry

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/access"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// Margin is how long a token in a file must still be good: npm and Maven read
// it once, when they start.
const Margin = 5 * time.Minute

// State is registries.json: what `registry-login --configure` set up. While it
// is there, the session daemon writes each new token into the files it names.
// It holds no token. Java writes the same file.
type State struct {
	Npmrc         string   `json:"npmrc,omitempty"`
	MavenSettings string   `json:"mavenSettings,omitempty"`
	NpmRegistries []string `json:"npmRegistries"` // //registry.x/artifacts/npm/npm/
	MavenURL      string   `json:"mavenUrl"`
	DockerConfig  string   `json:"dockerConfig,omitempty"`
	GoEnv         string   `json:"goEnv,omitempty"`
	Netrc         string   `json:"netrc,omitempty"`
	GoProxy       string   `json:"goProxy,omitempty"`
	GoNoSumDB     string   `json:"goNoSumDb,omitempty"`
}

// Go says whether Go is set up.
func (s State) Go() bool {
	return s.GoEnv != "" && s.Netrc != "" && s.GoProxy != "" && s.GoNoSumDB != ""
}

// What goes into the files comes from the platform, from registries.json and
// from the environment. A line break in it would add settings, so nothing with
// a blank or another odd character is written.
var (
	repositoryName = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	addressText    = regexp.MustCompile(`^[A-Za-z0-9._~:/%@,|\[\]+=&?-]*$`)
	tokenText      = regexp.MustCompile(`^[A-Za-z0-9._~+/=-]+$`)
)

func (s State) check(token string) error {
	if !tokenText.MatchString(token) {
		return errors.New("the token of the session has characters that no token has")
	}
	for _, value := range append([]string{s.MavenURL, s.GoProxy, s.GoNoSumDB}, s.NpmRegistries...) {
		if !addressText.MatchString(value) {
			return fmt.Errorf("'%s' is not the address of a registry", safetext.Line(value))
		}
	}
	return nil
}

// goHosts are the hosts of GOPROXY, each once.
func (s State) goHosts() []string {
	var hosts []string
	for _, entry := range strings.FieldsFunc(s.GoProxy, func(r rune) bool { return r == ',' || r == '|' }) {
		if at, err := url.Parse(strip(entry)); err == nil && at.Hostname() != "" && !slices.Contains(hosts, at.Hostname()) {
			hosts = append(hosts, at.Hostname())
		}
	}
	return hosts
}

// Logins are the files of this workstation that hold a login. Dir is the
// folder of the session.
type Logins struct{ Dir string }

func (l Logins) path() string { return filepath.Join(l.Dir, "registries.json") }

// Configured says whether `registry-login --configure` ran here.
func (l Logins) Configured() bool {
	_, err := os.Stat(l.path())
	return err == nil
}

// State is what is set up, or nil.
func (l Logins) State() (*State, error) {
	raw, err := os.ReadFile(l.path())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var s State
	if err != nil || json.Unmarshal(raw, &s) != nil || s.Npmrc == "" || s.MavenSettings == "" || s.NpmRegistries == nil || s.MavenURL == "" {
		return nil, fmt.Errorf("%s is not valid; run `qits registry-login --configure`", l.path())
	}
	return &s, nil
}

func (l Logins) save(s State) error {
	return l.locked(func() error {
		raw, err := json.MarshalIndent(s, "", "  ")
		if err != nil {
			return err
		}
		return private.Write(l.path(), raw)
	})
}

func (l Logins) locked(do func() error) error {
	if err := private.Folder(l.Dir); err != nil {
		return err
	}
	lock, err := private.Acquire(l.path() + ".lock")
	if err != nil {
		return err
	}
	defer lock.Release()
	return do()
}

// proxy is the companion's address that the blocks name now, or "": also on a
// node.
func (l Logins) proxy() string { return proxyURL(access.Quietly(l.Dir).ForAll()) }

// Change is what happened to one file, or with a dry run would.
type Change struct {
	Path     string
	Changed  bool
	Diff     string // for a dry run; holds no secret
	Warnings []string
}

// Apply writes the token into the files that the state names. A file that would
// not change is not written.
func (l Logins) Apply(s State, token string, removeStale, dryRun bool) ([]Change, error) {
	if err := s.check(token); err != nil {
		return nil, err
	}
	var changes []Change
	err := l.locked(func() error {
		proxy := l.proxy()
		change := func(path string, mask func(string) string, edit func(string) (edited, error)) error {
			if path == "" {
				return nil
			}
			before, err := readText(path)
			if err != nil {
				return err
			}
			after, err := edit(before)
			if err != nil {
				return err
			}
			one := Change{Path: path, Changed: before != after.text, Warnings: after.warnings}
			if dryRun {
				one.Diff = diff(path, before, after.text, mask, blockLines(after.text))
			} else if one.Changed {
				if err := private.Replace(path, []byte(after.text), 0o600); err != nil {
					return err
				}
			}
			changes = append(changes, one)
			return nil
		}
		if err := change(s.Npmrc, maskNpmrc, func(text string) (edited, error) {
			return npmrc(text, s.NpmRegistries, token, proxy, removeStale), nil
		}); err != nil {
			return err
		}
		if err := change(s.MavenSettings, maskSettings, func(text string) (edited, error) {
			after, err := mavenSettings(text, s.MavenURL, token, proxy, removeStale)
			if err != nil {
				err = fmt.Errorf("%s is not a Maven settings file: %w", s.MavenSettings, err)
			}
			return after, err
		}); err != nil {
			return err
		}
		if s.GoProxy == "" || s.GoNoSumDB == "" {
			return nil
		}
		if err := change(s.GoEnv, asItIs, func(text string) (edited, error) {
			return goEnv(text, s.GoProxy, s.GoNoSumDB, removeStale), nil
		}); err != nil {
			return err
		}
		return change(s.Netrc, maskNetrc, func(text string) (edited, error) {
			return netrc(text, s.goHosts(), token, removeStale), nil
		})
	})
	return changes, err
}

// Follow writes the token into the files that are set up. written are those
// that changed.
func (l Logins) Follow(token string) (written []string, err error) {
	s, err := l.State()
	if err != nil || s == nil {
		return nil, err
	}
	changes, err := l.Apply(*s, token, false, false)
	for _, change := range changes {
		if change.Changed {
			written = append(written, change.Path)
		}
	}
	return written, err
}

// Plan is what Remove would do, a line each.
func (l Logins) Plan() []string {
	if !l.Configured() {
		return nil
	}
	var plan []string
	if s, err := l.State(); err == nil && s != nil {
		for _, path := range []string{s.Npmrc, s.MavenSettings, s.GoEnv, s.Netrc} {
			if path != "" {
				plan = append(plan, "take the qits block out of "+path)
			}
		}
		if s.DockerConfig != "" {
			plan = append(plan, "take the qits credential helper out of "+s.DockerConfig)
		}
	}
	return append(plan, "delete "+l.path())
}

// Remove takes the blocks and Docker's entry out and deletes registries.json.
// done are the changes so far, also with an error.
func (l Logins) Remove() (done []string, err error) {
	if !l.Configured() {
		return nil, nil
	}
	err = l.locked(func() error {
		// One that cannot be read names no file; it goes all the same.
		if s, err := l.State(); err == nil && s != nil {
			for _, one := range []struct {
				path    string
				without func(string) string
			}{{s.Npmrc, withoutLineBlock}, {s.MavenSettings, withoutMavenBlocks}, {s.GoEnv, withoutLineBlock}, {s.Netrc, withoutLineBlock}} {
				if one.path == "" {
					continue
				}
				before, err := readText(one.path)
				if err != nil {
					return err
				}
				if after := one.without(before); after != before {
					if err := private.Replace(one.path, []byte(after), 0o600); err != nil {
						return err
					}
					done = append(done, "took the qits block out of "+one.path)
				}
			}
			if s.DockerConfig != "" {
				docker, err := withoutHelper(s.DockerConfig)
				if err != nil {
					return err
				}
				if docker.changed() {
					if err := writeDocker(docker); err != nil {
						return err
					}
					done = append(done, "took the qits credential helper out of "+docker.path)
				}
			}
		}
		if err := os.Remove(l.path()); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		done = append(done, "deleted "+l.path())
		return nil
	})
	return done, err
}

// readText is a file's text; "" when there is none. What is no UTF-8 is an
// error, so such a file is never written.
func readText(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !utf8.Valid(raw) {
		return "", fmt.Errorf("%s is not UTF-8 text", path)
	}
	return string(raw), nil
}
