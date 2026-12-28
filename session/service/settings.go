package service

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"
)

// settingsGuard keeps the program's own settings file as it was while a session gets its own model.
// Programs save such a choice for every new session: when it is switched, and Grok also a few seconds
// after a start with a context size or an effort.
type settingsGuard struct {
	file string // under the home; "" when there is nothing to keep
	copy string // the ending of the kept copy, its own for each guard
	run  func(context.Context, []string) (int, string, error)

	mu   sync.Mutex
	held int
}

const (
	keepFile = `f="$HOME/$1"; k="$f.$2"; rm -f "$k"; [ ! -e "$f" ] || cp -p "$f" "$k"`
	putBack  = `f="$HOME/$1"; k="$f.$2"; if [ ! -e "$k" ]; then rm -f "$f"; elif ! cmp -s "$k" "$f"; then cp -p "$k" "$f.new" && mv "$f.new" "$f"; fi`
	dropKept = `; rm -f "$k"`
)

func (g *settingsGuard) sh(ctx context.Context, script string) error {
	rc, _, err := g.run(ctx, []string{"sh", "-c", script, "sh", g.file, g.copy})
	if err == nil && rc != 0 {
		err = fmt.Errorf("exit %d", rc)
	}
	if err != nil {
		return fmt.Errorf("keeping the program's settings: %w", err)
	}
	return nil
}

func (g *settingsGuard) hold(ctx context.Context) error {
	if g.file == "" {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.held == 0 {
		if err := g.sh(ctx, keepFile); err != nil {
			return err
		}
	}
	g.held++
	return nil
}

// release puts the file back.
func (g *settingsGuard) release(ctx context.Context) {
	if g.file == "" {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.held--
	script := putBack
	if g.held == 0 {
		script += dropKept
	}
	if err := g.sh(context.WithoutCancel(ctx), script); err != nil {
		log.Print(err)
	}
}

// releaseLater is for a session that has just been started: it puts the file back whenever the program
// has changed it, for as long as it can take to come up.
func (g *settingsGuard) releaseLater(ctx context.Context) {
	if g.file == "" {
		return
	}
	ctx = context.WithoutCancel(ctx)
	go func() {
		for range 15 {
			time.Sleep(2 * time.Second)
			g.mu.Lock()
			if err := g.sh(ctx, putBack); err != nil {
				log.Print(err)
			}
			g.mu.Unlock()
		}
		g.release(ctx)
	}()
}
