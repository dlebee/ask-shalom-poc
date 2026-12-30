package cli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/dlebee/ask-shalom-poc/program/claude"
	"github.com/dlebee/ask-shalom-poc/session"
)

var claudes struct {
	sync.Mutex
	list []session.Model
	at   time.Time
	busy bool
}

// ClaudeModels is what the owner's Claude account can use, as Claude Code says. That takes a second, so it is kept, and
// asked again in the background now and then. When it doesn't say, it is the latest of each kind.
func ClaudeModels(ctx context.Context) []session.Model {
	c := &claudes
	c.Lock()
	defer c.Unlock()
	if len(c.list) == 0 {
		if c.list = askClaude(ctx); len(c.list) == 0 {
			return claude.Program{}.ParseModels("")
		}
		c.at = time.Now()
	} else if time.Since(c.at) > 10*time.Minute && !c.busy {
		c.busy = true
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			ms := askClaude(ctx)
			c.Lock()
			defer c.Unlock()
			if c.busy, c.at = false, time.Now(); len(ms) > 0 {
				c.list = ms
			}
		}()
	}
	return append([]session.Model(nil), c.list...)
}

// askClaude is nil without an answer.
func askClaude(ctx context.Context) []session.Model {
	bin, err := Find("claude")
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	argv := claude.Program{}.Models()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir, cmd.WaitDelay = os.TempDir(), time.Second
	for _, e := range os.Environ() { // the app may itself have been started from a Claude session
		if !strings.HasPrefix(e, "CLAUDE") || strings.HasPrefix(e, "CLAUDE_CONFIG_DIR=") {
			cmd.Env = append(cmd.Env, e)
		}
	}
	cmd.Env = append(cmd.Env, "PATH="+filepath.Dir(bin)+":"+os.Getenv("PATH"))
	out, _ := cmd.Output()
	if !strings.Contains(string(out), `"control_response"`) {
		return nil
	}
	return claude.Program{}.ParseModels(string(out))
}
