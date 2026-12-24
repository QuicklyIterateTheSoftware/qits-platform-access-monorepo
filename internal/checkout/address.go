package checkout

import (
	"cmp"
	"maps"
	"regexp"
	"strconv"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/safetext"
)

// address is whom git asks for a URL. Without a kind it cannot be told.
type address struct{ kind, host, port string }

const local = "file"

var (
	usualPort = map[string]string{"http": "80", "https": "443", "ssh": "22", "git": "9418"}
	helper    = regexp.MustCompile(`^[A-Za-z0-9+.-]*::`)
	scheme    = regexp.MustCompile(`^([a-z+]+)://([^/]*)`)
	// Strict, because git, curl and ssh each read an odd one in their own way.
	authority = regexp.MustCompile(`^(?:([^@/?#\\\[\]]*)@)?([A-Za-z0-9][A-Za-z0-9._-]*|\[[0-9A-Fa-f:.]+\])(?::([0-9]*))?$`)
	shortSSH  = regexp.MustCompile(`^((?:[^@/?#\\\[\]:]*@)?(?:[A-Za-z0-9][A-Za-z0-9._-]*|\[[0-9A-Fa-f:]+\])):`)
)

// addressOf reads a URL as git does. The URL is the one after the person's
// url.<base>.insteadOf.
func addressOf(url string) address {
	if strings.ContainsFunc(url, func(r rune) bool { return r < ' ' || r == 0x7f }) || strings.HasPrefix(url, "-") || helper.MatchString(url) {
		return address{}
	}
	if path, ok := strings.CutPrefix(url, "file://"); ok {
		url = "/" + path
	}
	if at := scheme.FindStringSubmatch(url); at != nil {
		kind := at[1]
		if kind == "git+ssh" || kind == "ssh+git" {
			kind = "ssh"
		}
		parts := authority.FindStringSubmatch(at[2])
		// Outside of HTTP git decodes a "%2F" before it looks for the host.
		if usualPort[kind] == "" || parts == nil || kind != "http" && kind != "https" && strings.Contains(at[2], "%") {
			return address{}
		}
		return address{kind, strings.ToLower(parts[2]), cmp.Or(parts[3], usualPort[kind])}
	}
	if strings.Contains(url, "://") {
		return address{}
	}
	colon, slash := strings.Index(url, ":"), strings.Index(url, "/")
	if slash >= 0 && (colon < 0 || slash < colon) {
		return address{kind: local}
	}
	if at := shortSSH.FindStringSubmatch(url); at != nil {
		return address{"ssh", strings.ToLower(authority.FindStringSubmatch(at[1])[2]), usualPort["ssh"]}
	}
	return address{}
}

// allows says whether a submodule of a wrapper from a may be at b: on the same
// host, by the same protocol and port, or by HTTPS or SSH at their usual ports.
// So a wrapper cloned by HTTPS can have a submodule that is pushed by SSH, but
// none that is read in the clear.
func (a address) allows(b address) bool {
	return a.kind != "" && (a == b || a.host != "" && a.host == b.host && a.kind != b.kind &&
		(b.kind == "https" || b.kind == "ssh") && b.port == usualPort[b.kind])
}

func (a address) String() string {
	switch {
	case a.kind == "":
		return "an address that names no host qits can check"
	case a.kind == local:
		return "a folder on this machine"
	case a.port == usualPort[a.kind]:
		return a.kind + "://" + a.host
	}
	return a.kind + "://" + a.host + ":" + a.port
}

// said is the address for a person. It never has the login of the URL.
func said(url string) string {
	if kind := helper.FindString(url); kind != "" {
		return "an address of the kind " + safetext.Line(kind) + ", which names no host qits can check"
	}
	return addressOf(url).String()
}

// beside is a relative submodule URL ("./", "../") made whole, as git makes it
// from the URL of the parent's origin. "" is one that leads out of that URL.
func beside(origin, url string) string {
	if !strings.HasPrefix(url, "./") && !strings.HasPrefix(url, "../") {
		return url
	}
	origin = strings.TrimSuffix(origin, "/")
	if !strings.HasPrefix(origin, "/") && !strings.HasPrefix(origin, ".") && !strings.Contains(origin, ":") {
		origin = "./" + origin
	}
	between := "/"
	for {
		if rest, ok := strings.CutPrefix(url, "./"); ok {
			url = rest
			continue
		}
		rest, ok := strings.CutPrefix(url, "../")
		if !ok {
			break
		}
		url = rest
		if cut := strings.LastIndex(origin, "/"); cut >= 0 {
			origin = origin[:cut]
		} else if cut := strings.LastIndex(origin, ":"); cut >= 0 {
			origin, between = origin[:cut], ":"
		} else {
			return ""
		}
	}
	return strings.TrimSuffix(origin+between+url, "/")
}

// settings are the environment with more settings for git and what it starts:
// key, value, and so on. Unlike -c this takes a URL with "=", and shows no
// login in the list of processes. Git knows it since 2.31.
func settings(env map[string]string, more ...string) map[string]string {
	env = maps.Clone(env)
	n, _ := strconv.Atoi(env["GIT_CONFIG_COUNT"])
	for i := 0; i+1 < len(more); i += 2 {
		env["GIT_CONFIG_KEY_"+strconv.Itoa(n)], env["GIT_CONFIG_VALUE_"+strconv.Itoa(n)] = more[i], more[i+1]
		n++
	}
	env["GIT_CONFIG_COUNT"] = strconv.Itoa(n)
	return env
}

// straight is the setting that forbids a redirect for this very URL. It wins
// over one that the person has for the host.
func straight(url string) []string {
	if at := addressOf(url); at.kind != "http" && at.kind != "https" {
		return nil
	}
	return []string{"http." + url[:strings.IndexAny(url+"?", "?#")] + ".followRedirects", "false"}
}
