package claude

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

func (c *claude) panesFile() string { return filepath.Join(filepath.Dir(c.done), "panes.json") }

// SetPane keeps what the session with that id wrote.
func (c *client) SetPane(ctx context.Context, id string, news session.PaneNews) error {
	rows, err := c.c.list(ctx)
	if err != nil {
		return err
	}
	known := false
	for _, r := range rows {
		known = known || r.id == id
	}
	if id == "" || !known {
		return errors.New("Ask Shalom doesn't show this session")
	}
	c.c.mu.Lock()
	defer c.c.mu.Unlock()
	return here.SetPane(c.c.panesFile(), id, news)
}
