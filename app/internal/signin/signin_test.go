package signin

import (
	"slices"
	"testing"
)

func TestSignInURL(t *testing.T) {
	for in, want := range map[string]string{
		"  https://cursor.com/api/auth/login?a=b": "https://cursor.com/api/auth/login?a=b",
		"go to https://auth.x.ai/oauth now":       "https://auth.x.ai/oauth",
		"https://cursor.com.evil.example/login":   "",
		"https://evilx.ai/":                       "",
		"http://cursor.com/":                      "",
		"Waiting for the sign-in to finish...":    "",
	} {
		if got := signInURL(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestEnv(t *testing.T) {
	t.Setenv("XAI_API_KEY", "x")
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "x")
	e := env("HOME=/tmp/h")
	for _, bad := range []string{"XAI_API_KEY=x", "CLAUDE_CODE_OAUTH_TOKEN=x"} {
		if slices.Contains(e, bad) {
			t.Errorf("%s leaked in", bad)
		}
	}
	if !slices.Contains(e, "HOME=/tmp/h") {
		t.Error("HOME not set")
	}
}

func TestClaudeToken(t *testing.T) {
	tok := "sk-ant-oat01-abcdefghijABCDEFGHIJ0123456789_-abcdefghijABCDEFGHIJ"
	if got := claudeToken.FindString("\x1b[33m" + tok + "\x1b[39m\r\n"); got != tok {
		t.Fatal(got)
	}
}
