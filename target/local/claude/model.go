package claude

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

// The model of a session that Ask Shalom goes on with. Claude Desktop runs the ones that are open there with what is
// picked there, and its records stay its own: ours are in a file of the app's.

// picked is the user's choice here. It holds until something else is picked in Claude Desktop.
type picked struct {
	Model  string    `json:"model"`
	Effort string    `json:"effort,omitempty"`
	Over   string    `json:"over"` // what Claude Desktop had for it then
	At     time.Time `json:"at"`
}

// shown is what the session goes on with, by its last answer: that one can still be from before, since an effort
// counts from the next message. "opus" is then the very one that answered.
func (p picked) shown(last string) string {
	id, _, _ := strings.Cut(last, " (")
	switch {
	case p.Model == "default" && p.Effort == "":
		return last
	case p.Model == "default" || strings.Contains(id, p.Model):
		if p.Effort == "" {
			return last
		}
		return modelName(id, p.Effort)
	}
	return modelName(p.Model, p.Effort)
}

func (c *claude) picksFile() string { return filepath.Join(filepath.Dir(c.done), "models.json") }

func (c *claude) picks() map[string]picked {
	out := map[string]picked{}
	if b, err := os.ReadFile(c.picksFile()); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

// Models are what the owner's account can use. How much context they get is up to Claude and the user's plan.
func (c *client) Models(ctx context.Context) ([]session.Model, error) {
	all := c.c.models(ctx)
	for i := range all {
		all[i].Windows = nil
	}
	return all, nil
}

// fit is a pick that its model can do, given the ones there are; now is what the session has, which can be one that isn't
// listed.
func fit(all []session.Model, pick session.ModelPick, now ...string) (session.ModelPick, error) {
	i := slices.IndexFunc(all, func(m session.Model) bool { return m.ID == pick.Model })
	if i < 0 && pick.Model != "" && slices.Contains(now, pick.Model) {
		if i = slices.IndexFunc(all, func(m session.Model) bool { return m.Is == pick.Model }); i < 0 {
			i = 0
		}
	}
	if i < 0 {
		return pick, fmt.Errorf("there is no model %q to pick here", pick.Model)
	}
	if e := all[i].Efforts; len(e) == 0 {
		pick.Effort = ""
	} else if pick.Effort != "" && !slices.Contains(e, pick.Effort) {
		return pick, fmt.Errorf("effort is one of %s", strings.Join(e, ", "))
	}
	return pick, nil
}

// SetModel goes on with a session on another model: at its next step when it is at work, else from the next message. An effort
// always counts from the next message: Claude Code goes through with what it is at.
func (c *client) SetModel(ctx context.Context, name string, pick session.ModelPick) error {
	r, err := c.c.find(ctx, name)
	if err != nil {
		return err
	}
	if err := c.c.free(&r); err != nil {
		return err
	}
	if !r.ours && r.State != session.Asleep {
		if r.Owner == session.InTerminal {
			return fmt.Errorf("%s is open in a terminal: take it over first, or change its model there, with /model", r.Name)
		}
		return fmt.Errorf("%s is open in Claude Desktop: change its model there, or take it over first", r.Name)
	}
	now, _, _ := strings.Cut(r.Model, " (")
	models, _ := c.Models(ctx)
	if pick, err = fit(models, pick, now, r.model); err != nil {
		return err
	}
	c.c.mu.Lock()
	var live func(model, effort string) error
	if t := c.c.turns[r.id]; t.atWork() && !t.left {
		live = t.run.model
	}
	c.c.mu.Unlock()
	if live != nil { // not under the lock: it waits for Claude's answer
		if err := live(pick.Model, pick.Effort); err != nil && !errors.Is(err, errEnding) {
			return fmt.Errorf("%s didn't change its model: %w", r.Name, err)
		}
	}
	c.c.mu.Lock()
	defer c.c.mu.Unlock()
	all := c.c.picks()
	for s := range all {
		if s != r.id && c.c.paths[s] == "" { // its conversation is gone
			delete(all, s)
		}
	}
	all[r.id] = picked{Model: pick.Model, Effort: pick.Effort, Over: r.over, At: c.c.now()}
	c.c.at = time.Time{} // list anew
	return here.Keep(c.c.picksFile(), all)
}
