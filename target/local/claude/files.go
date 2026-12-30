package claude

import (
	"context"

	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

// ReadHere reads a file for the owner to look at. Whoever calls it has checked that the session mentions it.
func (c *client) ReadHere(ctx context.Context, name, path string, limit int) (string, []byte, error) {
	r, err := c.c.find(ctx, name)
	if err != nil {
		return "", nil, err
	}
	return here.Read(c.c.home, []string{r.cwd, r.dir}, path, limit)
}
