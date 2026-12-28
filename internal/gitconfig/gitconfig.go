// Package gitconfig sets up Git for the platform's git host, in the person's
// global Git configuration and for that host only. `git config` makes every
// change, so all else in the file stays.
package gitconfig

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/private"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/program"
)

var errOrigin = errors.New("not an http address")

// Origin is scheme://host[:port] of a git host, in lower case and without a
// default port or a path. A sign-in belongs to one.
func Origin(address string) (string, error) {
	at, err := url.Parse(strings.TrimSpace(address))
	if err != nil || at.Hostname() == "" {
		return "", errOrigin
	}
	scheme, host := strings.ToLower(at.Scheme), strings.ToLower(at.Host)
	switch scheme {
	case "http":
		host = strings.TrimSuffix(host, ":80")
	case "https":
		host = strings.TrimSuffix(host, ":443")
	default:
		return "", errOrigin
	}
	return scheme + "://" + strings.TrimSuffix(host, ":"), nil
}

// Helper are the commands that make Git ask `qits git-credential` for the
// origin. The empty value first clears the list of helpers for it, so a global
// helper stays for all other hosts, and a second run changes nothing.
func Helper(origin, executable string) [][]string {
	key := "credential." + origin + ".helper"
	if !program.Plain(executable) {
		executable = `"` + strings.ReplaceAll(executable, `"`, `\"`) + `"`
	}
	return [][]string{
		{"git", "config", "--global", "--replace-all", key, ""},
		{"git", "config", "--global", "--add", key, "!" + executable + " git-credential"},
	}
}

func proxyKey(origin string) string { return "http." + origin + ".proxy" }

// Proxy is the command that sends Git's calls to the origin through the proxy.
func Proxy(origin, proxy string) []string {
	return []string{"git", "config", "--global", "--replace-all", proxyKey(origin), proxy}
}

func noProxy(origin string) []string {
	return []string{"git", "config", "--global", "--unset-all", proxyKey(origin)}
}

// Run runs the commands.
func Run(ctx context.Context, env map[string]string, commands ...[]string) error {
	// Git replaces the file, which would then be root's.
	if err := private.Allowed(cmp.Or(env["GIT_CONFIG_GLOBAL"], filepath.Join(cmp.Or(env["HOME"], private.Nowhere), ".gitconfig"))); err != nil {
		return failure.Failedf("Cannot set Git up: %v.", err)
	}
	for _, args := range commands {
		ran, err := program.Run(ctx, program.Command{Args: args, Env: env})
		if err != nil {
			return failure.Failedf("Cannot run git: %v", err)
		}
		// 5: the key to unset is not there.
		if !ran.OK() && !(ran.Exit == 5 && slices.Contains(args, "--unset-all")) {
			return failed(args, ran)
		}
	}
	return nil
}

func failed(args []string, ran program.Result) error {
	said := ran.Said()
	if said != "" {
		said = ": " + said
	}
	return failure.Failedf("`%s` failed (exit code %d)%s", program.Line(args...), ran.Exit, said)
}

// values are all of the key in the global configuration.
func values(ctx context.Context, env map[string]string, key string) ([]string, error) {
	args := []string{"git", "config", "--global", "--get-all", key}
	ran, err := program.Run(ctx, program.Command{Args: args, Env: env})
	switch {
	case err != nil:
		return nil, failure.Failedf("%v", err)
	case ran.Exit == 1: // it is not set
		return nil, nil
	case !ran.OK():
		return nil, failed(args, ran)
	}
	return strings.Split(strings.TrimSuffix(ran.Out, "\n"), "\n"), nil
}

// Helped says whether Git asks qits for this origin.
func Helped(ctx context.Context, env map[string]string, origin string) bool {
	lines, err := values(ctx, env, "credential."+origin+".helper")
	return err == nil && ours(lines)
}

func ours(helpers []string) bool {
	return slices.ContainsFunc(helpers, func(line string) bool {
		return strings.HasSuffix(strings.TrimSpace(line), " git-credential")
	})
}

// Follow brings the proxy of the origin in step with the companion: proxy, or
// no line when it is "". It does so only where Git asks qits for this host, so
// another person's configuration is not touched. said is what changed, or "".
func Follow(ctx context.Context, env map[string]string, origin, proxy string) (said string, err error) {
	warn := func(why string) error {
		return failure.Failedf("warning: could not keep Git's proxy for %s in step with the companion: %s", origin, why)
	}
	helpers, failed := values(ctx, env, "credential."+origin+".helper")
	if program.Find(env, "git") == "" {
		return "", warn("git is not on the PATH")
	}
	if failed != nil {
		return "", warn(failed.Error())
	}
	if !ours(helpers) {
		return "", nil
	}
	now, err := values(ctx, env, proxyKey(origin))
	if err != nil {
		return "", warn(err.Error())
	}
	proxy = strings.TrimSpace(proxy)
	change, said := Proxy(origin, proxy), "git: "+origin+" goes through the companion at "+proxy
	if proxy == "" {
		change, said = noProxy(origin), "git: "+origin+" goes direct again"
	}
	if proxy == "" && len(now) == 0 || len(now) == 1 && now[0] == proxy && proxy != "" {
		return "", nil
	}
	if err := Run(ctx, env, change); err != nil {
		return "", warn(err.Error())
	}
	return said, nil
}
