package answer

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// Get reads a path of an app.
func Get(ctx context.Context, p *platform.Platform, app, path string) (*Value, error) {
	return Call(ctx, p, platform.Request{App: app, Method: http.MethodGet, Path: path}, nil)
}

// Call sends the request with the body as JSON; nil sends none. An answer
// without a body is nil.
func Call(ctx context.Context, p *platform.Platform, r platform.Request, body any) (*Value, error) {
	if body != nil {
		var raw bytes.Buffer
		encoder := json.NewEncoder(&raw)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(body); err != nil {
			return nil, failure.Failedf("cannot write the request body")
		}
		if r.Header == nil {
			r.Header = http.Header{}
		}
		if r.Header.Get("Content-Type") == "" {
			r.Header.Set("Content-Type", "application/json")
		}
		r.Body = bytes.TrimSpace(raw.Bytes())
	}
	response, err := p.Do(ctx, r)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, failure.Failedf("The answer of %s ended early: %v", response.Request.URL, err)
	}
	if len(raw) == 0 {
		return nil, nil
	}
	v, err := Parse(raw)
	if err != nil {
		return nil, failure.Failedf("%s %s answered with a body that is not JSON.", r.Method, response.Request.URL)
	}
	return v, nil
}

// Path fills each {} of the template with the next value, escaped.
func Path(template string, values ...string) string {
	for _, value := range values {
		template = strings.Replace(template, "{}", escape(value), 1)
	}
	return template
}

// Query is ?name=value&... of the pairs, without those whose value is blank.
func Query(pairs ...string) string {
	out := ""
	for i := 0; i+1 < len(pairs); i += 2 {
		if value := strings.TrimSpace(pairs[i+1]); value != "" {
			out += "&" + pairs[i] + "=" + escape(value)
		}
	}
	if out == "" {
		return ""
	}
	return "?" + out[1:]
}

func escape(text string) string { return strings.ReplaceAll(url.QueryEscape(text), "+", "%20") }
