package platform

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/session"
)

var publicDomain = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// companion sends calls to the platform's hosts through the network-access
// companion, which `qits network-access up` runs on a workstation. When it
// does not answer, calls go directly and stderr says so once.
type companion struct {
	proxy  *url.URL
	suffix string // .qits.<domain>
	node   bool   // the agent of this computer's node serves it
	err    io.Writer

	mu        sync.Mutex
	checked   time.Time
	answering bool
	warned    bool
}

// companionOf is nil when no companion is set up. QITS_NETWORK_ACCESS_PROXY
// names one, or switches it off.
func companionOf(env Env, err io.Writer) *companion {
	stated := env.get("QITS_NETWORK_ACCESS_PROXY")
	// A workspace names its companion itself; the files are a workstation's.
	inWorkspace := env.Mode() == WorkspaceToken && strings.TrimSpace(stated) != ""
	if env.Mode() != Workstation && !inWorkspace || strings.EqualFold(stated, "off") {
		return nil
	}
	store := session.StoreOf(env)
	var access struct{ Proxy, Domain, Node string }
	if raw, failed := os.ReadFile(filepath.Join(store.Dir, "access.json")); failed == nil {
		_ = json.Unmarshal(raw, &access) // unreadable is none
	}
	if stated == "" {
		stated = strings.TrimSpace(access.Proxy)
	}
	if stated == "" {
		return nil
	}
	if !strings.Contains(stated, "://") {
		stated = "http://" + stated
	}
	proxy, failed := url.Parse(stated)
	if failed != nil || proxy.Hostname() == "" {
		return nil
	}
	if proxy.Port() == "" {
		proxy.Host += ":47813"
	}
	c := &companion{proxy: &url.URL{Scheme: "http", Host: proxy.Host}, node: access.Node != "", err: err}
	if inWorkspace {
		if domain, failed := env.domain(); failed == nil {
			c.suffix = ".qits." + strings.ToLower(domain)
		}
	} else if signedIn, failed := store.Read(); failed == nil && signedIn != nil {
		if idp, failed := url.Parse(strings.TrimSpace(signedIn.IdpURL)); failed == nil {
			if rest, ok := strings.CutPrefix(strings.ToLower(idp.Hostname()), "idp."); ok && strings.Contains(rest, ".") {
				c.suffix = "." + rest
			}
		}
	} else if domain := strings.ToLower(strings.TrimSpace(access.Domain)); publicDomain.MatchString(domain) {
		c.suffix = ".qits." + domain
	}
	if c.suffix == "" {
		return nil
	}
	return c
}

// serves says whether the name is one of the platform's: a name under
// qits.<domain>, or exactly nodes.<domain>. A name under that is a node.
func (c *companion) serves(name string) bool {
	return strings.HasSuffix(name, c.suffix) || name != "" && name == host(Nodes, strings.TrimPrefix(c.suffix, "."))
}

// choose is the http.Transport's Proxy: https to a platform host only.
func (c *companion) choose(request *http.Request) (*url.URL, error) {
	name := strings.ToLower(strings.TrimSuffix(request.URL.Hostname(), "."))
	if request.URL.Scheme != "https" || !c.serves(name) ||
		strings.HasSuffix(name, ".localhost") || !c.answers() {
		return nil, nil
	}
	return c.proxy, nil
}

// answers asks the companion at most every 30 s.
func (c *companion) answers() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Since(c.checked) > 30*time.Second {
		connection, err := net.DialTimeout("tcp", c.proxy.Host, time.Second)
		c.answering = err == nil
		if err == nil {
			connection.Close()
		}
		c.checked = time.Now()
	}
	if !c.answering && !c.warned {
		c.warned = true
		if c.node {
			fmt.Fprintln(c.err, "the proxy of this computer's node does not answer, so calls go direct; `sudo nodes-agent status` says why")
			return false
		}
		fmt.Fprintln(c.err, "the network-access companion does not answer; run `qits network-access up`")
	}
	return c.answering
}
