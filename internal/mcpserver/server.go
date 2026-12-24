// Package mcpserver is `qits mcp`: the commands as MCP tools over Streamable
// HTTP. Each call runs as its caller. The server keeps no session and nothing
// of a caller: only the index, which it reads with a credential of its own.
package mcpserver

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"qits.wohlben.eu/qits-platform-access-monorepo/internal/cli"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/command"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/failure"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/handwritten"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/index"
	"qits.wohlben.eu/qits-platform-access-monorepo/internal/platform"
)

const (
	bodyLimit   = 10 << 20 // of a request, as Quarkus has it
	answerLimit = 4 << 20  // of a service
	maxCalls    = 64       // at once
	// callTimeout is for a whole call, on top of what its command waits for
	// the answer to begin.
	callTimeout = time.Minute
	// recheck: a 404 reads a service's spec again at most this often.
	recheck = 10 * time.Second
)

// slotTimeout is how long a call waits for one of the maxCalls.
var slotTimeout = 10 * time.Second

// server serves the tools of the index.
type server struct {
	name, version string
	// env is what the commands see: no token, no home.
	env  platform.Env
	hand []handwritten.Command
	// own is the server's own token, for the index only. Nil keeps the
	// shipped index.
	own   func(context.Context) (string, error)
	log   *slog.Logger
	slots chan struct{}

	offer atomic.Pointer[offer]

	// shipped is the index of this release. The live parts replace it in offer.
	shipped index.Index
	// drifts is how the live parts differ from it. Nil until all services were
	// refreshed once. The exporter reads it.
	drifts atomic.Pointer[[]index.Drift]

	// refreshing guards what is below.
	refreshing sync.Mutex
	checked    map[string]time.Time
	logged     string // the differences last logged
}

// offer is what one state of the index serves.
type offer struct {
	parts []index.Part
	tree  *command.Node
	// reads is for read-only connections.
	all, reads *mcp.Server
}

func newServer(name, version string, env platform.Env, shipped index.Index, hand []handwritten.Command, log *slog.Logger) *server {
	s := &server{name: name, version: version, env: env, hand: hand, log: log, shipped: shipped,
		slots: make(chan struct{}, maxCalls), checked: map[string]time.Time{}}
	s.serve(shipped.Services)
	return s
}

// serve offers the tools of these parts from now on.
func (s *server) serve(parts []index.Part) {
	earlier := index.Index{Services: parts}
	if now := s.offer.Load(); now != nil {
		earlier.Services = now.parts
	}
	commands, clashes := index.Commands(parts, earlier)
	for _, clash := range clashes {
		s.log.Warn(clash.String())
	}
	for _, c := range s.hand {
		commands = append(commands, c.Command) // the last of a name wins
	}
	next := &offer{parts: parts, tree: command.NewTree(commands, parts)}
	tools, excluded := toolsOf(next.tree, s.hand)
	next.all, next.reads = s.mcp(excluded), s.mcp(excluded)
	for _, t := range tools {
		made := &mcp.Tool{Name: t.name, Description: t.description, InputSchema: t.schema}
		handler := func(ctx context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return s.call(ctx, next.tree, &t, request), nil
		}
		next.all.AddTool(made, handler)
		if t.reads {
			next.reads.AddTool(made, handler)
		}
	}
	s.offer.Store(next)
	s.log.Info("serving tools", "tools", len(tools), "commands not served", len(excluded))
}

func (s *server) mcp(excluded []string) *mcp.Server {
	return mcp.NewServer(&mcp.Implementation{Name: s.name, Title: s.name, Version: s.version}, &mcp.ServerOptions{
		Instructions: instructions(excluded),
		// Without a session no client can be told of a change.
		Capabilities: &mcp.ServerCapabilities{Logging: &mcp.LoggingCapabilities{}, Tools: &mcp.ToolCapabilities{}},
		PageSize:     10000, // one page: some clients read no second one
		// No proxy may give one caller's answer to another.
		SetCacheable: func(_ context.Context, _ mcp.Request, c *mcp.Cacheable) { c.CacheScope = "private" },
	})
}

// handler answers /mcp. The credential must have been checked, and the
// Authorization header must hold the caller's JWT.
func (s *server) handler() http.Handler {
	return mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		if readOnly(r.URL) {
			return s.offer.Load().reads
		}
		return s.offer.Load().all
	}, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, MaxRequestBodyBytes: bodyLimit})
}

// readOnly: any agentReadOnly but false asks for it, and so does a query that
// cannot be read.
func readOnly(address *url.URL) bool {
	query, err := url.ParseQuery(address.RawQuery)
	if err != nil {
		return true
	}
	for _, value := range query["agentReadOnly"] {
		if !strings.EqualFold(strings.TrimSpace(value), "false") {
			return true
		}
	}
	return false
}

// call runs one command as the caller whose bearer the request carries.
func (s *server) call(ctx context.Context, tree *command.Node, t *tool, request *mcp.CallToolRequest) (result *mcp.CallToolResult) {
	started, exit := time.Now(), failure.Failed
	var out, errs bytes.Buffer
	defer func() {
		if crash := recover(); crash != nil {
			s.log.ErrorContext(ctx, "a command crashed", "tool", t.name, "error", crash)
			exit = failure.Failed
			fmt.Fprintln(&errs, "The command failed: it crashed.")
		}
		s.log.InfoContext(ctx, "call", "tool", t.name, "exit", exit, "duration", time.Since(started))
		result = answer(exit, out.String(), errs.String())
	}()
	token, ok := strings.CutPrefix(request.Extra.Header.Get("Authorization"), "Bearer ")
	if !ok || token == "" {
		errs.WriteString("This call carried no bearer; nothing was run.")
		return
	}
	args, stdin, err := t.commandLine(request.Params.Arguments)
	if err != nil {
		errs.WriteString(err.Error())
		exit = failure.Usage
		return
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-time.After(slotTimeout):
		fmt.Fprintf(&errs, "The server is busy with %d calls. Nothing was run; try again.", maxCalls)
		return
	}
	line, err := tree.Parse(args)
	if err == nil {
		limited, cancel := context.WithTimeout(ctx, callTimeout+max(platform.AnswerTimeout, line.Node.Command.Timeout()))
		defer cancel()
		app := &cli.App{In: bytes.NewReader(stdin), Out: &out, Err: &errs, Version: s.version, HandWritten: s.hand, Refresh: s.refreshOne,
			Platform: &platform.Platform{Env: s.env, Err: &errs, Handed: token, AnswerLimit: answerLimit}}
		err = app.Do(limited, line)
	}
	exit = 0
	if err != nil {
		var message string
		message, exit = cli.Explain(err)
		fmt.Fprintln(&errs, message)
	}
	return
}

// answer is stdout, and stderr when it says something. A failure is stderr,
// the exit code, and stdout when it says something.
func answer(exit int, out, errs string) *mcp.CallToolResult {
	texts := []string{out}
	if exit != 0 {
		texts = []string{errs, fmt.Sprintf("exit %d", exit)}
		errs = out
	}
	if strings.TrimSpace(errs) != "" {
		texts = append(texts, errs)
	}
	result := &mcp.CallToolResult{IsError: exit != 0}
	for _, text := range texts {
		result.Content = append(result.Content, &mcp.TextContent{Text: text})
	}
	return result
}

// store reads specs with the server's own token, never with a caller's. It
// has no cache folder, and starts from what is served now.
func (s *server) store(ctx context.Context) (*index.Store, error) {
	if s.own == nil {
		return nil, errors.New("the server has no credential of its own")
	}
	token, err := s.own(ctx)
	if err != nil {
		return nil, err
	}
	return &index.Store{Platform: &platform.Platform{Env: s.env, Handed: token},
		Shipped: index.Index{Services: s.offer.Load().parts}}, nil
}

func (s *server) refreshAll(ctx context.Context) {
	s.refreshing.Lock()
	defer s.refreshing.Unlock()
	store, err := s.store(ctx)
	if err != nil {
		s.log.Warn("the index is not refreshed", "error", err)
		return
	}
	s.serve(store.RefreshAll(ctx))
	s.compare()
}

// refreshOne reads one service's spec again, after a 404.
func (s *server) refreshOne(ctx context.Context, service string) (index.Part, error) {
	if !s.refreshing.TryLock() {
		return index.Part{}, errors.New("a refresh is running")
	}
	defer s.refreshing.Unlock()
	store, err := s.store(ctx)
	if err != nil {
		return index.Part{}, err
	}
	parts := append([]index.Part{}, store.Shipped.Services...)
	for i, part := range parts {
		if part.Service != service {
			continue
		}
		if time.Since(s.checked[service]) < recheck {
			return part, nil
		}
		s.checked[service] = time.Now()
		fresh, _, err := store.Refresh(ctx, service)
		if err == nil && (fresh.ETag != part.ETag || fresh.ETag == "") {
			parts[i] = fresh
			s.serve(parts)
			if s.drifts.Load() != nil {
				s.compare()
			}
		}
		return fresh, err
	}
	return index.Part{}, errors.New("no such service")
}
