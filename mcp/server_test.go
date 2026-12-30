package mcp_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestStdio builds the real ask-shalom binary and talks to `ask-shalom mcp` over stdio with the Go
// SDK client, against the fake target: list the tools, list the agents, send to a session, read it.
func TestStdio(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "ask-shalom")
	build := exec.Command("go", "build", "-o", bin, "../cmd/ask-shalom")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	cfg := filepath.Join(dir, "targets.json")
	os.WriteFile(cfg, []byte(`{"targets":[{"name":"demo","platform":"fake"}]}`), 0o600)

	cmd := exec.Command(bin, "mcp")
	cmd.Env = append(os.Environ(), "ASK_SHALOM_CONFIG="+cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c := sdk.NewClient(&sdk.Implementation{Name: "stdio-test", Version: "0"}, nil)
	t0 := time.Now()
	cs, err := c.Connect(ctx, &sdk.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	t.Logf("connect+initialize: %s", time.Since(t0))

	tl, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, x := range tl.Tools {
		names = append(names, x.Name)
	}
	want := "add_workspace answer ask_session create_agent delete_agent list_agents list_hosts list_sessions list_targets read_output read_panes resize_agent send_to_session session_status show_file show_pane start_session stop_session" // the SDK lists by name
	if got := strings.Join(names, " "); got != want {
		t.Fatalf("tools:\n got %s\nwant %s", got, want)
	}

	callText := func(name string, args map[string]any) string {
		t.Helper()
		t1 := time.Now()
		r, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		text := r.Content[0].(*sdk.TextContent).Text
		if r.IsError {
			t.Fatalf("%s: tool error: %s", name, text)
		}
		t.Logf("%s %v (%s): %s", name, args, time.Since(t1), text)
		return text
	}
	var agents struct {
		Agents []struct{ ID, Name string } `json:"agents"`
	}
	if err := json.Unmarshal([]byte(callText("list_agents", nil)), &agents); err != nil || len(agents.Agents) != 3 {
		t.Fatalf("agents: %v %+v", err, agents)
	}
	if got := callText("send_to_session", map[string]any{"agent": "builder", "session": "main", "text": "add a health check"}); got != "Sent to builder/main." {
		t.Fatalf("send: %q", got)
	}
	if got := callText("read_output", map[string]any{"agent": "builder", "session": "main", "lines": 2}); !strings.Contains(got, "last message: add a health check") {
		t.Fatalf("output: %q", got)
	}
	// Errors come back as tool errors, not protocol errors.
	r, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "send_to_session", Arguments: map[string]any{"agent": "nobody", "session": "main", "text": "x"}})
	if err != nil || !r.IsError {
		t.Fatalf("want a tool error, got %v %+v", err, r)
	}
}
