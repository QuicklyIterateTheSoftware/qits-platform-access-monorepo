package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"qits.wohlben.eu/qits-integrations-golib/trust"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
)

const (
	connectTimeout = 10 * time.Second
	// AnswerTimeout: a service has this long to begin its answer, and the
	// answer may bring nothing for this long.
	AnswerTimeout = 30 * time.Second
	refusalLimit  = 64 << 10
)

var dialer = net.Dialer{Timeout: connectTimeout}

// Version is this program's; main sets it.
var Version = "unknown"

// named tells the services which qits asks, so that they can tell an old one.
type named struct{ http.RoundTripper }

func (n named) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Header.Get("User-Agent") == "" {
		r = r.Clone(r.Context())
		r.Header.Set("User-Agent", "qits/"+Version)
	}
	return n.RoundTripper.RoundTrip(r)
}

// Platform is one caller's view of the platform.
type Platform struct {
	Env Env
	// Err gets the companion's warning.
	Err io.Writer
	// Handed is the token of the caller this process runs for, else "".
	Handed string
	// AnswerLimit is the most bytes of an answer; 0 is no limit.
	AnswerLimit int64
	// Silence is how long an answer may bring nothing before it counts as cut
	// short; 0 is AnswerTimeout. Tests shorten it.
	Silence time.Duration
	// Now is the clock; nil is the real one.
	Now func() time.Time

	once      sync.Once
	companion *companion
}

func (p *Platform) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

// client follows no redirect: a redirect is a refusal that names its target,
// and so neither token ever reaches another host.
func (p *Platform) client(answer time.Duration) *http.Client {
	return clientOf(p.transport(answer))
}

func clientOf(t *http.Transport) *http.Client {
	return &http.Client{Transport: named{t}, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
}

func (p *Platform) transport(answer time.Duration) *http.Transport {
	p.once.Do(func() {
		errs := p.Err
		if errs == nil {
			errs = os.Stderr
		}
		p.companion = companionOf(p.Env, errs)
	})
	transport := &http.Transport{
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   connectTimeout,
		ResponseHeaderTimeout: answer,
		DisableKeepAlives:     true, // one call each; an idle connection would stay open
	}
	if p.companion != nil {
		transport.Proxy = p.companion.choose
	}
	return transport
}

// Request is one call to an app.
type Request struct {
	App    string // the host name, such as orchestrator
	Method string
	Path   string // escaped, with the query
	Header http.Header
	Body   []byte // nil sends none
	// Timeout for the answer to begin; 0 is the default.
	Timeout time.Duration
	// Stream: the answer is a stream or a download. It may bring nothing for
	// as long as its reader allows. Any other that brings nothing for
	// AnswerTimeout, or for Timeout when that is longer, is cut short.
	Stream bool
	// Roles the operation takes, as far as they are known.
	Roles []string
}

// Do is Send, but an answer that is not 2xx is a *failure.Error.
func (p *Platform) Do(ctx context.Context, r Request) (*http.Response, error) {
	response, w, err := p.send(ctx, r)
	if err != nil {
		return nil, err
	}
	well := response.StatusCode >= 200 && response.StatusCode < 300
	if !r.Stream || !well { // a refusal is no stream
		limit := p.Silence
		if limit == 0 {
			limit = AnswerTimeout
		}
		w.limit.Store(int64(max(limit, r.Timeout)))
	}
	if well {
		if p.AnswerLimit > 0 {
			response.Body = &limited{response.Body, p.AnswerLimit}
		}
		return response, nil
	}
	defer response.Body.Close()
	text, _ := io.ReadAll(io.LimitReader(response.Body, refusalLimit))
	refused := refusal(r.Method, response.Request.URL, response, text)
	refused.Message += needed(response.StatusCode, r.Roles)
	if said := p.explain(response.StatusCode, r.Roles); said != "" {
		refused.Message = said + "\n" + refused.Message
	}
	return nil, refused
}

// Send sends the request with the caller's token, and returns any answer. The
// caller closes the body. It may bring nothing for any time.
func (p *Platform) Send(ctx context.Context, r Request) (*http.Response, error) {
	response, _, err := p.send(ctx, r)
	return response, err
}

func (p *Platform) send(ctx context.Context, r Request) (*http.Response, *watch, error) {
	request, err := p.request(ctx, r)
	if err != nil {
		return nil, nil, err
	}
	if r.Timeout == 0 {
		r.Timeout = AnswerTimeout
	}
	transport, w := p.transport(r.Timeout), &watch{}
	transport.DialContext = w.dial
	response, err := clientOf(transport).Do(request)
	if err != nil {
		return nil, nil, unreachable(request.URL, r.Timeout, err)
	}
	response.Body = &answered{response.Body, w, request.Method, response.StatusCode}
	return response, w, nil
}

// request has the caller's token, and so goes to the platform only.
func (p *Platform) request(ctx context.Context, r Request) (*http.Request, error) {
	token, err := p.bearer(ctx)
	if err != nil {
		return nil, err
	}
	base, err := p.Base(r.App)
	if err != nil {
		return nil, err
	}
	var body io.Reader
	if r.Body != nil {
		body = bytes.NewReader(r.Body)
	}
	request, err := http.NewRequestWithContext(ctx, r.Method, base+r.Path, body)
	if err != nil || request.URL.Host == "" {
		return nil, failure.Usagef("'%s' is not a usable %s address.", base, r.App)
	}
	// The address the environment states for this app is allowed besides the
	// platform's hosts, for tests.
	var stated []string
	if override := p.Env.override(r.App); override != "" {
		stated = append(stated, override)
	}
	if !trust.BearerAllowed(request.URL, p.bearerDomain(), stated) {
		return nil, failure.Usagef("Your token is not sent to %s://%s: it is no address of the platform.",
			request.URL.Scheme, request.URL.Host)
	}
	for name, values := range r.Header {
		request.Header[name] = values
	}
	if request.Header.Get("Accept") == "" {
		request.Header.Set("Accept", "application/json")
	}
	request.Header.Set("Authorization", "Bearer "+token)
	return request, nil
}

// limited fails a body that is longer than what is left.
type limited struct {
	io.ReadCloser
	left int64
}

func (l *limited) Read(into []byte) (int, error) {
	n, err := l.ReadCloser.Read(into)
	if l.left -= int64(n); l.left < 0 {
		return 0, errors.New("it is too long")
	}
	return n, err
}

func unreachable(address *url.URL, timeout time.Duration, err error) error {
	var wrapped *url.Error
	if errors.As(err, &wrapped) {
		err = wrapped.Err
	}
	var network net.Error
	if errors.As(err, &network) && network.Timeout() && !strings.HasPrefix(err.Error(), "dial") {
		return failure.Failedf("Cannot reach %s: no answer within %s", address, timeout)
	}
	return failure.Failedf("Cannot reach %s: %v", address, err)
}

func refusal(method string, address *url.URL, response *http.Response, body []byte) *failure.Error {
	status := response.StatusCode
	said := serviceMessage(body)
	message := fmt.Sprintf("%s %s answered HTTP %d", method, address, status)
	switch status {
	case 401:
		message = "The platform refused the token (HTTP 401"
		for _, challenge := range response.Header.Values("WWW-Authenticate") {
			if detail := challengeError(challenge); detail != "" {
				message += ": " + detail
				break
			}
		}
		message += "). If this goes on, run `qits login`."
		said = ""
	case 403:
		message = fmt.Sprintf("Your roles do not allow this (HTTP 403): %s %s", method, address)
	}
	if said != "" {
		message += ": " + said
	}
	code := serviceCode(body)
	if said != "" && (code == AssigneeChanged || code == AssigneeHeld) {
		message = said // whole sentences, with what to do
	}
	if to := response.Header.Get("Location"); to != "" && status >= 300 && status < 400 {
		message += " (a redirect to " + to + ")"
	}
	return &failure.Error{Message: message, Exit: failure.Failed, Status: status, Code: code}
}

// needed names the roles that a refused call takes, so that whoever reads a
// 403 knows whom to ask. It is "" when the spec does not name them.
func needed(status int, roles []string) string {
	switch {
	case status != http.StatusForbidden || len(roles) == 0:
		return ""
	case len(roles) == 1:
		return "\nIt takes the role " + roles[0] + "."
	}
	return "\nIt takes one of the roles " + strings.Join(roles, ", ") + "."
}

// The projects service's words for a write that would take an item from its
// holder: the holder it states is another one, or it states none.
const (
	AssigneeChanged = "ASSIGNEE_CHANGED"
	AssigneeHeld    = "ASSIGNEE_HELD"
)

// serviceCode is the service's own word for a refusal: the code field, or one
// of the words above, which that service puts into error.
func serviceCode(raw []byte) string {
	var body struct{ Code, Error string }
	_ = json.Unmarshal(raw, &body) // none, or no text
	if body.Code == "" && (body.Error == AssigneeChanged || body.Error == AssigneeHeld) {
		return body.Error
	}
	return body.Code
}

var authParam = regexp.MustCompile(`(error|error_description)="([^"]*)"`)

// challengeError is the error and error_description of a bearer challenge.
func challengeError(challenge string) string {
	found := map[string]string{}
	for _, param := range authParam.FindAllStringSubmatch(challenge, -1) {
		found[param[1]] = param[2]
	}
	return joined(", ", found["error"], found["error_description"])
}

// serviceMessage is the service's own words in a refusal's body, in each of
// the shapes the services use. A body that is no JSON object is not quoted.
func serviceMessage(raw []byte) string {
	var body map[string]any
	if json.Unmarshal(raw, &body) != nil {
		return ""
	}
	text := func(of map[string]any, name string) string {
		value, _ := of[name].(string)
		return strings.TrimSpace(value)
	}
	var messages []string
	if message := text(body, "message"); message != "" {
		messages = append(messages, message)
	}
	for _, name := range []string{"errors", "violations"} {
		entries, _ := body[name].([]any)
		for _, entry := range entries {
			of, _ := entry.(map[string]any)
			if message := text(of, "message"); message != "" {
				messages = append(messages, joined(": ", text(of, "field"), message))
			}
		}
	}
	if failures := failureLines(body["failures"], text); len(failures) > 0 {
		if len(messages) > 0 {
			return strings.Join(messages, "; ") + "\n" + strings.Join(failures, "\n")
		}
		return strings.Join(failures, "\n")
	}
	if len(messages) > 0 {
		return strings.Join(messages, "; ")
	}
	description := text(body, "error_description")
	if description == "" && text(body, "error") != "" {
		description = text(body, "detail")
	}
	for _, message := range []string{joined(": ", text(body, "error"), description), text(body, "reason"), text(body, "title")} {
		if message != "" {
			return message
		}
	}
	return ""
}

// failureLines formats per-item refusal lists such as IdeaGraduationRefusal
// ({qualifiedId, archetype, refusals: [{gate, reason}]}).
func failureLines(raw any, text func(map[string]any, string) string) []string {
	entries, _ := raw.([]any)
	var lines []string
	for _, entry := range entries {
		of, _ := entry.(map[string]any)
		if of == nil {
			continue
		}
		label := text(of, "qualifiedId")
		if archetype := text(of, "archetype"); archetype != "" {
			if label != "" {
				label += " (" + archetype + ")"
			} else {
				label = archetype
			}
		}
		refusals, _ := of["refusals"].([]any)
		added := false
		for _, r := range refusals {
			ref, _ := r.(map[string]any)
			if ref == nil {
				continue
			}
			gate, reason := text(ref, "gate"), text(ref, "reason")
			detail := reason
			if gate != "" && reason != "" {
				detail = "[" + gate + "]: " + reason
			} else if gate != "" {
				detail = "[" + gate + "]"
			}
			if detail == "" {
				continue
			}
			if label != "" {
				lines = append(lines, "  - "+label+" "+detail)
			} else {
				lines = append(lines, "  - "+detail)
			}
			added = true
		}
		if !added && label != "" {
			lines = append(lines, "  - "+label)
		}
	}
	return lines
}

func joined(by, a, b string) string {
	if a == "" || b == "" {
		return a + b
	}
	return a + by + b
}
