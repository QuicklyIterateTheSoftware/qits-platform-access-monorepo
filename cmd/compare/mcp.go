package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

// tool is what an MCP server says of a command.
type tool struct {
	arguments []string // name: type, and whether it is required
	reads     bool
}

// send posts one message to /mcp, with the query of the address.
type send func(query, session, message string) (*http.Response, error)

// tools asks a server for its tools, once as usual and once read-only. It
// calls none.
func tools(post send) (map[string]tool, error) {
	out := map[string]tool{}
	for _, query := range []string{"", "?agentReadOnly=true"} {
		session := ""
		var listed struct {
			Result struct {
				NextCursor string
				Tools      []struct {
					Name        string
					InputSchema struct {
						Properties map[string]struct {
							Type  string
							Enum  []any
							Items struct{ Type string }
						}
						Required []string
					}
				}
			}
		}
		for _, message := range []string{
			`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"compare","version":"1"}}}`,
			`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
			`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		} {
			response, err := post(query, session, message)
			if err != nil {
				return nil, err
			}
			raw, err := io.ReadAll(response.Body)
			response.Body.Close()
			if err != nil || response.StatusCode >= 300 {
				return nil, fmt.Errorf("the MCP server answered HTTP %d (%v)", response.StatusCode, err)
			}
			session = max(session, response.Header.Get("Mcp-Session-Id"))
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &listed); err != nil {
					return nil, fmt.Errorf("the MCP server's answer is not JSON: %w", err)
				}
			}
		}
		if len(listed.Result.Tools) == 0 || listed.Result.NextCursor != "" {
			return nil, errors.New("the MCP server lists no tools, or not all at once")
		}
		for _, t := range listed.Result.Tools {
			if query != "" {
				of := out[t.Name]
				of.reads = true
				out[t.Name] = of
				continue
			}
			var made tool
			for name, p := range t.InputSchema.Properties {
				text := name + ": " + p.Type
				if p.Items.Type != "" {
					text += " of " + p.Items.Type
				}
				if len(p.Enum) > 0 {
					text += " " + fmt.Sprint(p.Enum)
				}
				if slices.Contains(t.InputSchema.Required, name) {
					text += " (required)"
				}
				made.arguments = append(made.arguments, text)
			}
			slices.Sort(made.arguments)
			out[t.Name] = made
		}
	}
	return out, nil
}

// javaTools are those of the platform's MCP service, which is still Java.
func javaTools(p *platform.Platform) (map[string]tool, error) {
	return tools(func(query, session, message string) (*http.Response, error) {
		header := http.Header{"Content-Type": {"application/json"}, "Accept": {"application/json, text/event-stream"}}
		if session != "" {
			header.Set("Mcp-Session-Id", session)
		}
		return p.Send(context.Background(), platform.Request{App: "mcp", Method: http.MethodPost, Path: "/mcp" + query,
			Header: header, Body: []byte(message)})
	})
}

// goTools are those of `qits mcp` of the build that is compared, with an idp
// made up for it.
func goTools(binary string) (map[string]tool, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	var idp *httptest.Server
	idp = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		number := base64.RawURLEncoding.EncodeToString
		var said any = map[string]any{"issuer": idp.URL, "jwks_uri": idp.URL + "/jwks"}
		if r.URL.Path == "/jwks" {
			said = map[string]any{"keys": []any{map[string]any{"kty": "RSA", "kid": "1", "use": "sig",
				"n": number(key.N.Bytes()), "e": number(big.NewInt(int64(key.E)).Bytes())}}}
		}
		_ = json.NewEncoder(w).Encode(said)
	}))
	defer idp.Close()
	made := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{"iss": idp.URL, "sub": "compare", "aud": "qits-platform",
		"groups": []string{"qits:admin"}, "exp": time.Now().Add(time.Hour).Unix()})
	made.Header["kid"] = "1"
	token, err := made.SignedString(key)
	if err != nil {
		return nil, err
	}
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	address := free.Addr().String()
	free.Close()
	var log bytes.Buffer
	server := exec.Command(binary, "mcp")
	server.Env = []string{"QITS_DOMAIN=" + nowhere, "QITS_RESOURCE_IDP_URL=" + idp.URL, "QITS_HTTP_ADDR=" + address}
	server.Dir, server.Stderr = os.TempDir(), &log
	if err := server.Start(); err != nil {
		return nil, err
	}
	defer func() { _ = server.Process.Kill(); _ = server.Wait() }()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if response, err := http.Get("http://" + address + "/q/health/ready"); err == nil {
			response.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			return nil, errors.New("`qits mcp` of the Go build does not start")
		}
	}
	return tools(func(query, session, message string) (*http.Response, error) {
		request, err := http.NewRequest(http.MethodPost, "http://"+address+"/mcp"+query, strings.NewReader(message))
		if err != nil {
			return nil, err
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Accept", "application/json, text/event-stream")
		request.Header.Set("Authorization", "Bearer "+token)
		return http.DefaultClient.Do(request)
	})
}

// catalogues compares a command's tool in both.
func catalogues(command string, ours, theirs map[string]tool) (out []difference) {
	name := strings.ReplaceAll(command, " ", "_")
	a, inGo := ours[name]
	b, inJava := theirs[name]
	add := func(format string, args ...any) {
		out = append(out, difference{kind: "mcp", text: fmt.Sprintf(format, args...)})
	}
	switch {
	case !inGo && !inJava:
		return nil
	case !inGo || !inJava:
		add("only %s offers the tool", map[bool]string{true: "Go", false: "Java"}[inGo])
		return out
	}
	if a.reads != b.reads {
		add("a read is %t in Go, %t in Java", a.reads, b.reads)
	}
	for _, one := range a.arguments {
		if free, ok := strings.CutSuffix(one, " (required)"); ok && slices.Contains(b.arguments, free) {
			add("Go requires %s", free)
		} else if !slices.Contains(b.arguments, one) {
			add("only Go has %s", one)
		}
	}
	for _, one := range b.arguments {
		if !slices.Contains(a.arguments, one) && !slices.Contains(a.arguments, one+" (required)") {
			add("only Java has %s", one)
		}
	}
	return out
}
