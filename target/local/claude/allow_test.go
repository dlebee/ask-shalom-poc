package claude

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dlebee/ask-shalom-poc/session"
)

func TestRulesFor(t *testing.T) {
	for _, x := range []struct{ command, only, like string }{
		{"gh pr merge 100 --repo a/b --squash", "Bash(gh pr merge 100 --repo a/b --squash)", "Bash(gh pr merge *)"},
		{"cd /x && git push origin v0.1.0 2>&1 | tail -3", "Bash(git push origin v0.1.0)", "Bash(git push *)"},
		{"git tag v1; git push origin v1", "Bash(git tag v1)|Bash(git push origin v1)", "Bash(git tag *)|Bash(git push *)"},
		{`git commit -m "a && b; c"`, `Bash(git commit -m "a && b; c")`, "Bash(git commit *)"},
		{"git -C /x push", "Bash(git -C /x push)", ""}, // what it does isn't in its first words
		{"rm -rf build", "Bash(rm -rf build)", ""},
		{"kubectl exec pod -- sh", "Bash(kubectl exec pod -- sh)", ""},
		{"git push && ./deploy.sh", "Bash(git push)|Bash(./deploy.sh)", ""},
		{"gh api -X DELETE /repos/a/b", "Bash(gh api -X DELETE /repos/a/b)", ""},
		{"git push $(cat x)", "", ""},
		{"git push `cat x`", "", ""},
		{"rm *.txt", "", ""}, // a star means anything in a rule
		{"cat <<E\nx\nE", "", ""},
		{"for i in 1 2; do git push; done", "", ""},
		{"FOO=1 git push", "", ""},
		{"git log > out", "", ""},
		{`git commit -m "open`, "", ""},
		{"", "", ""},
	} {
		only, like := rulesFor(x.command)
		if strings.Join(only, "|") != x.only || strings.Join(like, "|") != x.like {
			t.Errorf("%q: %q %q", x.command, only, like)
		}
	}
}

func TestAddRules(t *testing.T) {
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	rules := []string{"Bash(git push origin a&b)"}
	for range 2 {
		if err := addRules(dir, rules); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := os.ReadFile(rulesFile(dir))
	if strings.Count(string(b), "git push origin a&b") != 1 {
		t.Fatal(string(b))
	}
	if out, _ := exec.Command("git", "-C", dir, "status", "--porcelain").Output(); len(out) != 0 {
		t.Fatalf("git sees it: %s", out)
	}
	// What else is in there stays.
	if err := os.WriteFile(rulesFile(dir), []byte(`{"model":"opus","permissions":{"deny":["Bash(rm *)"],"allow":["Read"]},"env":{"A":"<1>"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := addRules(dir, rules); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(rulesFile(dir))
	for _, s := range []string{`"opus"`, `"Bash(rm *)"`, `"Read"`, `"<1>"`, rules[0]} {
		if !strings.Contains(string(b), s) {
			t.Errorf("%s is gone: %s", s, b)
		}
	}
	// A file that can't be read is left as it is.
	for _, bad := range []string{`{"a":1,}`, `{"permissions":[]}`, `{"permissions":{"allow":"x"}}`} {
		_ = os.WriteFile(rulesFile(dir), []byte(bad), 0o600)
		if err := addRules(dir, rules); err == nil {
			t.Error("no error for", bad)
		}
		if b, _ = os.ReadFile(rulesFile(dir)); string(b) != bad {
			t.Errorf("changed: %s", b)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".claude", ".settings-*")); len(left) != 0 {
		t.Error(left)
	}
}

func TestStopped(t *testing.T) {
	msgs, _, err := said(bufio.NewReader(strings.NewReader(`{"type":"assistant","uuid":"a","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"gh pr merge 1"}},{"type":"tool_use","id":"t2","name":"Bash","input":{"command":"ls"}},{"type":"tool_use","id":"t3","name":"mcp__x__send","input":{}}]}}
{"type":"user","uuid":"b","toolDenialKind":"automode-blocked","message":{"content":[{"type":"tool_result","tool_use_id":"t1","is_error":true,"content":"Permission was denied. Reason: [Unwanted Actions]. More."}]}}
{"type":"user","uuid":"c","message":{"content":[{"type":"tool_result","tool_use_id":"t2","content":"Reason: [Not this]"}]}}
{"type":"user","uuid":"d","toolDenialKind":"automode-blocked","message":{"content":[{"type":"tool_result","tool_use_id":"t3","is_error":true,"content":"denied"}]}}`)))
	if err != nil {
		t.Fatal(err)
	}
	msgs = slices.DeleteFunc(msgs, func(m session.Message) bool { return m.Role != session.RoleBlocked })
	if len(msgs) != 2 || msgs[0].Blocked.Command != "gh pr merge 1" || msgs[0].Blocked.Reason != "Unwanted Actions" || msgs[1].Blocked.Alike[0] != "mcp__x__send" {
		t.Fatalf("%+v", msgs)
	}
	dir, chat := t.TempDir(), session.Chat{Messages: msgs}
	if allowed(chat, dir).Messages[0].Blocked.Allowed {
		t.Fatal("allowed before any rule")
	}
	if err := addRules(dir, []string{"Bash(gh pr merge *)"}); err != nil {
		t.Fatal(err)
	}
	now := allowed(chat, dir).Messages
	if !now[0].Blocked.Allowed || now[1].Blocked.Allowed || msgs[0].Blocked.Allowed {
		t.Fatalf("%+v %+v", now[0].Blocked, now[1].Blocked)
	}
}
