package registry

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/access"
)

// The blocks of qits in ~/.npmrc, settings.xml, the go env file and ~/.netrc:
// text in, text out. What is outside a block stays, byte for byte, unless
// removeStale asks to drop the entries that a block replaces. A proxy of the
// person's own is never dropped. Java's ManagedBlocks writes the same.
const (
	begin = ">>> qits registry-login: managed by the qits CLI, edits here are replaced >>>"
	end   = "<<< qits registry-login <<<"

	mirrorID     = "qits-maven-host"     // the mirror the poms' repository resolves through
	repositoryID = "qits-maven"          // the repository the poms declare
	proxyID      = "qits-network-access" // the companion in Maven

	// Loopback stays direct: a build's own servers, and the companion.
	npmNoProxy   = "localhost,127.0.0.1,::1"
	mavenNoProxy = "localhost|127.0.0.1|[::1]"

	// staleHost ends the names of the old registries.
	staleHost = ".dev.localhost"
)

// edited is a file's new text and what to tell the person.
type edited struct {
	text     string
	warnings []string
}

func (e *edited) warn(format string, args ...any) {
	if text := fmt.Sprintf(format, args...); !slices.Contains(e.warnings, text) {
		e.warnings = append(e.warnings, text)
	}
}

// proxyURL is the companion's address as npm takes it, or "".
func proxyURL(proxy string) string {
	proxy = strip(proxy)
	if host, _ := access.Host(proxy); host == "" || !addressText.MatchString(proxy) {
		return ""
	}
	if !strings.Contains(proxy, "://") {
		proxy = "http://" + proxy
	}
	return proxy
}

// blockAt is the place of the block between # comments, or -1.
func blockAt(all []string) (first, last int) {
	first = -1
	for i, line := range all {
		switch line = strip(line); {
		case first < 0 && line == "# "+begin:
			first = i
		case first >= 0 && line == "# "+end:
			return first, i
		}
	}
	return -1, -1
}

// lineBlock puts the block where it is, or at the end. drop is asked about
// each line outside.
func lineBlock(text string, block []string, drop func(line string, number int, after bool) bool) string {
	all := lines(text)
	first, last := blockAt(all)
	block = append(append([]string{"# " + begin}, block...), "# "+end)
	var out []string
	for i, line := range all {
		switch {
		case first >= 0 && i == first:
			out = append(out, block...)
		case first >= 0 && i > first && i <= last:
		case !drop(line, i+1, first >= 0 && i > last):
			out = append(out, line)
		}
	}
	if first < 0 {
		if len(out) > 0 && !isBlank(out[len(out)-1]) {
			out = append(out, "")
		}
		out = append(out, block...)
	}
	return joined(out)
}

// withoutLineBlock is the text without the block, and without the blank line
// before one that ended the file.
func withoutLineBlock(text string) string {
	all := lines(text)
	first, last := blockAt(all)
	if first < 0 {
		return text
	}
	out := append(slices.Clone(all[:first]), all[last+1:]...)
	if last == len(all)-1 {
		for len(out) > 0 && isBlank(out[len(out)-1]) {
			out = out[:len(out)-1]
		}
	}
	if len(out) == 0 {
		return ""
	}
	return joined(out)
}

var npmProxyKey = regexp.MustCompile(`(?i)^(https[-_]proxy|proxy|no[-_]?proxy)[\s\v]*=`)

// npmrc: keys are registries without a scheme, //registry.x/artifacts/npm/npm/.
func npmrc(text string, keys []string, token, proxy string, removeStale bool) edited {
	var out edited
	var block []string
	for _, key := range keys {
		block = append(block, key+":_authToken="+token)
	}
	companion := proxyURL(proxy)
	if companion != "" {
		// npm takes the last of two equal keys, so these come last.
		block = append(block, "https-proxy="+companion, "noproxy="+npmNoProxy)
	}
	out.text = lineBlock(text, block, func(line string, number int, after bool) bool {
		line = strip(line)
		if strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			return false
		}
		stale := strings.Contains(line, staleHost)
		ours := slices.ContainsFunc(keys, func(key string) bool { return strings.HasPrefix(line, key) })
		if removeStale && (stale || ours) {
			return true
		}
		if found := npmProxyKey.FindStringSubmatch(line); found != nil {
			out.warn("%s", npmProxyWarning(strings.ToLower(found[1]), number, after, companion != ""))
		}
		if stale {
			out.warn("~/.npmrc has a line for an old *.dev.localhost registry; --remove-stale drops it.")
		} else if ours {
			out.warn("~/.npmrc has a line outside the qits block for a registry the block sets; --remove-stale drops it.")
		}
		return false
	})
	return out
}

func npmProxyWarning(key string, line int, after, companion bool) string {
	where := fmt.Sprintf("~/.npmrc has `%s` on line %d, outside the qits block", key, line)
	switch {
	case !companion:
		return where + ": npm uses it as it is. It stays; the block names a proxy only while the network-access companion runs."
	case key == "proxy":
		return where + ": npm sends plain-http requests through it. It stays; the block sets only https-proxy and noproxy, to the network-access companion."
	case after:
		return where + ": npm takes the last value in the file, so it wins over the block's network-access companion. It stays; delete it, or move it above the block, to let the block's win."
	}
	return where + ": the block's, later in the file, wins while the network-access companion runs. It stays."
}

// goEnv is the go env file. The platform's modules are not in the public
// checksum database, and the token reaches go through netrc.
func goEnv(text, goProxy, noSumDB string, removeStale bool) edited {
	var out edited
	block := []string{"GOPROXY=" + goProxy, "GONOSUMDB=" + noSumDB, "GOAUTH=netrc"}
	out.text = lineBlock(text, block, func(line string, _ int, after bool) bool {
		key, _, is := strings.Cut(line, "=")
		if key = strip(key); !is || strings.HasPrefix(strip(line), "#") || !slices.Contains([]string{"GOPROXY", "GONOSUMDB", "GOAUTH"}, key) {
			return false
		}
		uses := ", before it, so go uses the block's"
		if after {
			uses = ", after it, so go uses that one"
		}
		out.warn("The go env file sets %s outside the qits block%s; --remove-stale drops it.", key, uses)
		return removeStale
	})
	return out
}

// netrc has a line for each registry; go sends it as HTTP Basic.
func netrc(text string, hosts []string, token string, removeStale bool) edited {
	var out edited
	var block []string
	for _, host := range hosts {
		block = append(block, "machine "+host+" login oauth2 password "+token)
	}
	out.text = lineBlock(text, block, func(line string, _ int, _ bool) bool {
		words := strings.Fields(line)
		at := slices.Index(words, "machine")
		if strings.HasPrefix(strip(line), "#") || at < 0 || at+1 >= len(words) || !slices.Contains(hosts, words[at+1]) {
			return false
		}
		out.warn("~/.netrc has an entry for %s outside the qits block; --remove-stale drops it.", words[at+1])
		return removeStale
	})
	return out
}

// --- Maven

const lineEnd = `(?:\r\n|[\n\v\f\r\x{85}\x{2028}\x{2029}])?`

var (
	mirrorElement = regexp.MustCompile(`(?s)[ \t]*<mirror>.*?</mirror>[ \t]*` + lineEnd)
	serverElement = regexp.MustCompile(`(?s)[ \t]*<server>.*?</server>[ \t]*` + lineEnd)
	proxyElement  = regexp.MustCompile(`(?s)[ \t]*<proxy>.*?</proxy>[ \t]*` + lineEnd)
	emptyProxies  = regexp.MustCompile(`[ \t]*<proxies>[\s\v]*</proxies>[ \t]*` + lineEnd)
	idElement     = regexp.MustCompile(`<id>[\s\v]*([^<]*?)[\s\v]*</id>`)
	urlElement    = regexp.MustCompile(`<url>[\s\v]*([^<]*?)[\s\v]*</url>`)
	activeElement = regexp.MustCompile(`<active>[\s\v]*([^<]*?)[\s\v]*</active>`)
	settingsStart = regexp.MustCompile(`<settings[\s\v>]`)
	settingsEnd   = regexp.MustCompile(`</settings[\s\v]*>`)
	xmlBlock      = regexp.MustCompile(`(?s)[ \t]*<!-- ` + regexp.QuoteMeta(begin) + ` -->(.*?)<!-- ` + regexp.QuoteMeta(end) + ` -->[ \t]*` + lineEnd)
)

const emptySettings = `<?xml version="1.0" encoding="UTF-8"?>
<settings xmlns="http://maven.apache.org/SETTINGS/1.2.0">
</settings>
`

// mavenSettings is settings.xml with the mirror, the servers and, for a
// companion, the proxy.
func mavenSettings(text, url, token, proxy string, removeStale bool) (edited, error) {
	var out edited
	if isBlank(text) {
		text = emptySettings
	}
	if !settingsStart.MatchString(masked(text)) {
		return out, errors.New("it has no <settings> element")
	}
	hadProxy := hasProxyBlock(text)
	text = xmlBlock.ReplaceAllLiteralString(text, "")

	ours := func(id string) bool { return id == mirrorID || id == repositoryID }
	var staleMirrors []string
	text = filter(text, mirrorElement, func(element string) bool {
		id := first(idElement, element)
		stale, old := strings.Contains(first(urlElement, element), staleHost), ""
		if stale {
			staleMirrors, old = append(staleMirrors, id), " for an old *.dev.localhost registry"
		}
		if (stale || ours(id)) && !removeStale {
			out.warn("~/.m2/settings.xml has a mirror `%s` outside the qits block%s; --remove-stale drops it.", id, old)
		}
		return removeStale && (stale || ours(id))
	})
	text = filter(text, serverElement, func(element string) bool {
		id := first(idElement, element)
		drop := ours(id) || slices.Contains(staleMirrors, id)
		if drop && !removeStale {
			out.warn("~/.m2/settings.xml has a server `%s` outside the qits block; --remove-stale drops it.", id)
		}
		return removeStale && drop
	})
	host, port := "", ""
	if proxyURL(proxy) != "" {
		host, port = access.Host(proxy)
	}
	text = filter(text, proxyElement, func(element string) bool {
		id := first(idElement, element)
		if id == proxyID {
			if !removeStale {
				out.warn("~/.m2/settings.xml has a proxy `%s` outside the qits block; --remove-stale drops it.", id)
			}
			return removeStale
		}
		if !strings.EqualFold(first(activeElement, element), "false") {
			which := ": Maven uses it as it is. It stays; the block names a proxy only while the network-access companion runs."
			if host != "" {
				which = ": Maven takes the first active proxy for a protocol, and the block's, to the network-access companion, comes first. It stays."
			}
			out.warn("~/.m2/settings.xml has an active proxy `%s` outside the qits block%s", id, which)
		}
		return false
	})

	mirror := fmt.Sprintf(`<mirror>
  <id>%s</id>
  <mirrorOf>%s</mirrorOf>
  <url>%s</url>
</mirror>
`, mirrorID, repositoryID, xml(url))
	servers := ""
	for _, id := range []string{mirrorID, repositoryID} { // both, for a build without the mirror
		servers += fmt.Sprintf(`<server>
  <id>%s</id>
  <configuration>
    <httpHeaders>
      <property>
        <name>Authorization</name>
        <value>Bearer %s</value>
      </property>
    </httpHeaders>
  </configuration>
</server>
`, id, xml(token))
	}
	text, err := insert(text, "mirrors", mirror)
	if err != nil {
		return out, err
	}
	text, _ = insert(text, "servers", servers)
	if host != "" {
		text, _ = insert(text, "proxies", fmt.Sprintf(`<proxy>
  <id>%s</id>
  <active>true</active>
  <protocol>https</protocol>
  <host>%s</host>
  <port>%s</port>
  <nonProxyHosts>%s</nonProxyHosts>
</proxy>
`, proxyID, xml(host), port, mavenNoProxy))
	} else if hadProxy {
		text = dropEmptyProxies(text)
	}
	out.text = text
	return out, nil
}

// withoutMavenBlocks is settings.xml without the blocks, and without a
// <proxies> that held nothing else.
func withoutMavenBlocks(text string) string {
	without := xmlBlock.ReplaceAllLiteralString(text, "")
	if hasProxyBlock(text) {
		return dropEmptyProxies(without)
	}
	return without
}

func hasProxyBlock(text string) bool {
	return slices.ContainsFunc(xmlBlock.FindAllStringSubmatch(text, -1), func(block []string) bool {
		return strings.Contains(block[1], "<proxy>")
	})
}

func dropEmptyProxies(text string) string {
	hidden := masked(text)
	for _, at := range emptyProxies.FindAllStringIndex(text, -1) {
		if hidden[at[0]:at[1]] == text[at[0]:at[1]] { // not in a comment
			return text[:at[0]] + text[at[1]:]
		}
	}
	return text
}

// insert puts the body first inside the section, and makes a missing section.
func insert(text, section, body string) (string, error) {
	hidden := masked(text)
	if at := regexp.MustCompile(`<` + section + `[\s\v]*(/?)>`).FindStringSubmatchIndex(hidden); at != nil {
		indent := indentAt(text, at[0])
		block := "\n" + wrapped(body, indent+"  ")
		if at[2] < at[3] { // <mirrors/>
			return text[:at[0]] + "<" + section + ">" + block + indent + "</" + section + ">" + text[at[1]:], nil
		}
		if rest := strings.IndexByte(text[at[1]:], '\n'); rest >= 0 && isBlank(text[at[1]:at[1]+rest]) {
			return text[:at[1]+rest] + strings.TrimSuffix(block, "\n") + text[at[1]+rest:], nil
		}
		return text[:at[1]] + block + text[at[1]:], nil
	}
	at := settingsEnd.FindStringIndex(hidden)
	if at == nil {
		return "", errors.New("it has no </settings> end tag")
	}
	start := strings.LastIndexByte(text[:at[0]], '\n') + 1
	made := "  <" + section + ">\n" + wrapped(body, "    ") + "  </" + section + ">\n"
	if isBlank(text[start:at[0]]) {
		return text[:start] + made + text[start:], nil
	}
	return text[:at[0]] + "\n" + made + text[at[0]:], nil
}

func wrapped(body, indent string) string {
	out := indent + "<!-- " + begin + " -->\n"
	for _, line := range lines(body) {
		out += indent + line + "\n"
	}
	return out + indent + "<!-- " + end + " -->\n"
}

func indentAt(text string, at int) string {
	before := text[strings.LastIndexByte(text[:at], '\n')+1 : at]
	if isBlank(before) {
		return before
	}
	return "  "
}

// filter removes the elements that drop names. It sees none in a comment.
func filter(text string, element *regexp.Regexp, drop func(string) bool) string {
	var out strings.Builder
	last := 0
	for _, at := range element.FindAllStringIndex(masked(text), -1) {
		if drop(text[at[0]:at[1]]) {
			out.WriteString(text[last:at[0]])
			last = at[1]
		}
	}
	return out.String() + text[last:]
}

func first(pattern *regexp.Regexp, element string) string {
	if found := pattern.FindStringSubmatch(element); found != nil {
		return found[1]
	}
	return ""
}

// masked is the text with blanks in place of comments, so that a place in it
// is the same place in the text.
func masked(text string) string {
	out := []byte(text)
	for from := 0; ; {
		start := strings.Index(text[from:], "<!--")
		if start < 0 {
			return string(out)
		}
		start += from
		stop := len(text)
		if start+4 <= len(text) {
			if found := strings.Index(text[start+4:], "-->"); found >= 0 {
				stop = start + 4 + found + 3
			}
		}
		for i := start; i < stop; i++ {
			if out[i] != '\n' {
				out[i] = ' '
			}
		}
		from = stop
	}
}

func xml(value string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(value)
}

// --- what is shown of a file

var (
	npmSecretKey = regexp.MustCompile(`(?i)(_auth[\s\v]*$|token|secret|password|username|cert|key)`)
	xmlSecret    = regexp.MustCompile(`(?s)(<password(?:[\s\v][^>]*)?>)(.*?)(</password[\s\v]*>)` +
		`|(<passphrase(?:[\s\v][^>]*)?>)(.*?)(</passphrase[\s\v]*>)` +
		`|(<privateKey(?:[\s\v][^>]*)?>)(.*?)(</privateKey[\s\v]*>)` +
		`|(<username(?:[\s\v][^>]*)?>)(.*?)(</username[\s\v]*>)`)
	httpHeaders   = regexp.MustCompile(`(?s)<httpHeaders\b.*?</httpHeaders[\s\v]*>`)
	headerValue   = regexp.MustCompile(`(?s)(<value(?:[\s\v][^>]*)?>)(.*?)(</value[\s\v]*>)`)
	headerScheme  = regexp.MustCompile(`(?s)^([\s\v]*(?:Bearer|Basic)[\s\v]+)([^\s\v].*)$`)
	netrcPassword = regexp.MustCompile(`(\bpassword[\s\v]+)[^\s\v]+`)
	secrets       = regexp.MustCompile(`(?i)(_authToken[\s\v]*=[\s\v]*|_auth[\s\v]*=[\s\v]*|_password[\s\v]*=[\s\v]*)[^\s\v]+` +
		`|((?:Bearer|Basic)[\s\v]+)[^\s\v<"']+|(<password>)[^<]*|(\bpassword[\s\v]+)[^\s\v<]+`)
)

// The masks keep the number of lines.

func maskNpmrc(text string) string {
	all := strings.Split(text, "\n")
	for i, line := range all {
		key, _, is := strings.Cut(line, "=")
		trimmed := strip(line)
		if is && key != "" && !strings.HasPrefix(trimmed, "#") && !strings.HasPrefix(trimmed, ";") && npmSecretKey.MatchString(key) {
			all[i] = key + "=<token>"
		}
	}
	return strings.Join(all, "\n")
}

func maskSettings(text string) string {
	text = replace(text, xmlSecret, func(m []string) string {
		for i := 1; i < len(m); i += 3 {
			if m[i] != "" {
				return m[i] + hidden(m[i+1]) + m[i+2]
			}
		}
		return m[0]
	})
	return httpHeaders.ReplaceAllStringFunc(text, func(headers string) string {
		return replace(headers, headerValue, func(m []string) string {
			value := hidden(m[2])
			if scheme := headerScheme.FindStringSubmatch(m[2]); scheme != nil {
				value = scheme[1] + hidden(scheme[2])
			}
			return m[1] + value + m[3]
		})
	})
}

func maskNetrc(text string) string { return netrcPassword.ReplaceAllString(text, "${1}<token>") }

func hidden(content string) string {
	if isBlank(content) {
		return content
	}
	return regexp.MustCompile(`[^\n]+`).ReplaceAllLiteralString(content, "<token>")
}

func replace(text string, pattern *regexp.Regexp, with func([]string) string) string {
	return pattern.ReplaceAllStringFunc(text, func(found string) string {
		return with(pattern.FindStringSubmatch(found))
	})
}

// redact is the last look at a printed line.
func redact(line string) string {
	return secrets.ReplaceAllString(line, "${1}${2}${3}${4}<token>")
}

// blockLines are the lines of the blocks, their markers included.
func blockLines(text string) map[int]bool {
	own, inside := map[int]bool{}, false
	for i, line := range lines(text) {
		inside = inside || strings.Contains(line, begin)
		if inside {
			own[i] = true
		}
		if strings.Contains(line, end) {
			inside = false
		}
	}
	return own
}
