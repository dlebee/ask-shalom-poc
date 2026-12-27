// Package mcp serves Ask Shalom's tools over MCP (stdio or streamable HTTP), so any MCP client —
// Claude Code, Cursor, the desktop app — can act as Shalom.
package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dlebee/ask-shalom-poc/shalom/tools"
)

const instructions = `Ask Shalom routes your words to coding agents running on remote targets (Kevaso silos, Kubernetes pods).
You are the dispatcher, not the worker: never do the agents' work yourself.
Pick the agent and session (list_agents shows what each agent is for and its sessions), pass the user's words through with send_to_session,
read results with read_output or read_panes, and relay them. Ask the user only when the agent or session is unclear.
Use answer only when the user clearly approves or declines what a session asks.`

// New builds the MCP server over a tool set.
func New(set *tools.Set, version string) *sdk.Server {
	s := sdk.NewServer(&sdk.Implementation{Name: "ask-shalom", Title: "Ask Shalom", Version: version},
		&sdk.ServerOptions{Instructions: instructions})
	for _, t := range set.Tools() {
		s.AddTool(&sdk.Tool{Name: t.Name, Description: t.Description, InputSchema: t.Parameters,
			Annotations: annotations(t)}, handler(t))
	}
	return s
}

func annotations(t tools.Tool) *sdk.ToolAnnotations {
	ro := !t.Terminal || t.Name == "show_pane"
	a := &sdk.ToolAnnotations{ReadOnlyHint: ro}
	if t.Name == "delete_agent" {
		yes := true
		a.DestructiveHint = &yes
	}
	return a
}

func handler(t tools.Tool) sdk.ToolHandler {
	return func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		args := map[string]any{}
		if len(req.Params.Arguments) > 0 {
			if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
				return errResult(fmt.Errorf("bad arguments: %w", err)), nil
			}
		}
		start := time.Now()
		out, err := t.Call(ctx, args)
		log.Printf("mcp tool %s %v in %s err=%v", t.Name, args, time.Since(start).Round(time.Millisecond), err)
		if err != nil {
			// Tool errors go back to the model as content, so it can correct itself or ask the user.
			return errResult(err), nil
		}
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: out}}}, nil
	}
}

func errResult(err error) *sdk.CallToolResult {
	return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: err.Error()}}}
}

// ServeStdio serves one client on stdin/stdout until it disconnects.
func ServeStdio(ctx context.Context, s *sdk.Server) error {
	return s.Run(ctx, &sdk.StdioTransport{})
}

// ServeHTTP serves streamable HTTP at addr, path /mcp. Bind to localhost: there is no auth in the POC.
func ServeHTTP(ctx context.Context, s *sdk.Server, addr string) error {
	h := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return s }, nil)
	mux := http.NewServeMux()
	mux.Handle("/mcp", h)
	srv := &http.Server{Addr: addr, Handler: mux}
	go func() { <-ctx.Done(); srv.Close() }()
	log.Printf("ask-shalom MCP on http://%s/mcp", addr)
	err := srv.ListenAndServe()
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}
