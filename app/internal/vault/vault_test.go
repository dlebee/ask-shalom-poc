package vault

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestMain also plays credential-vault's helper, as the tests' own process.
func TestMain(m *testing.M) {
	if answer := os.Getenv("FAKE_CV"); answer != "" {
		if os.Args[1] == "status" {
			os.Stdout.WriteString(`{"version":"0.17.0","vaults":[{"name":"dev","state":"open"},{"name":"prod","state":"locked"}]}`)
			return
		}
		s := mcp.NewServer(&mcp.Implementation{Name: "cv", Version: "1"}, nil)
		mcp.AddTool(s, &mcp.Tool{Name: "unlock_vault"}, func(_ context.Context, _ *mcp.CallToolRequest, in struct {
			Vault  string `json:"vault"`
			Reason string `json:"reason"`
		}) (*mcp.CallToolResult, any, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: `{"vault":"` + in.Vault + `","result":"` + answer + `","message":"` + in.Reason + `"}`}}}, nil, nil
		})
		_ = s.Run(context.Background(), &mcp.StdioTransport{})
		return
	}
	os.Exit(m.Run())
}

func TestKeeper(t *testing.T) {
	self, err := exec.LookPath(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_CV", "unlocked")
	k := &Keeper{helper: self, code: filepath.Join(t.TempDir(), "code")}
	s := k.State(t.Context())
	if !s.Installed || !s.Running || s.Paired || len(s.Vaults) != 2 || !s.Vaults[0].Open || s.Vaults[1].Open {
		t.Fatalf("%+v", s)
	}
	if err := k.Open(t.Context(), "prod", "reach it"); err == nil || !strings.Contains(err.Error(), "pairing") {
		t.Fatal(err)
	}
	if err := os.WriteFile(k.code, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := k.Open(t.Context(), "prod", "reach it"); err != nil || !k.State(t.Context()).Paired {
		t.Fatal(err)
	}
	for answer, want := range map[string]string{"denied": "wasn't approved", "paused": "reach it paused"} {
		t.Setenv("FAKE_CV", answer)
		if err := k.Open(t.Context(), "prod", "reach it"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", answer, err)
		}
	}
	if s := (&Keeper{}).State(t.Context()); s.Installed || s.Vaults == nil {
		t.Fatalf("%+v", s)
	}
}
