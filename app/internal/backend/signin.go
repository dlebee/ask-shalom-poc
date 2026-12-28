package backend

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/dlebee/ask-shalom-poc/app/internal/signin"
	"github.com/dlebee/ask-shalom-poc/program"
	"github.com/dlebee/ask-shalom-poc/target"
)

// SignInState is where one agent's sign-in stands.
type SignInState struct {
	Target    string `json:"target"`
	Namespace string `json:"namespace"`
	Agent     string `json:"agent"`
	Phase     string `json:"phase"` // signin's phases; "" when cancelled
	Error     string `json:"error,omitempty"`
}

// SignIn signs in to the agent's program on this Mac, in the browser, and gives the login to the
// target as the agent's secret. Progress goes out as events; one sign-in runs at a time.
func (b *Backend) SignIn(p PaneRef) error {
	ref, ok := b.ref(p.Target)
	if !ok {
		return errors.New("no target " + p.Target)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	t, err := b.fl.get(ctx, ref)
	if err != nil {
		cancel()
		return err
	}
	ar := target.AgentRef{Namespace: p.Namespace, Name: p.Agent}
	a, err := t.GetAgent(ctx, ar)
	if err != nil {
		cancel()
		return err
	}
	prog, ok := program.Get(a.Spec.Program.Kind)
	if !ok || prog.Login().Key == "" {
		cancel()
		return errors.New("Ask Shalom can't sign in to " + a.Spec.Program.Kind)
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		cancel()
		return err
	}
	b.CancelSignIn()
	b.mu.Lock()
	b.signIn = cancel
	b.mu.Unlock()
	say := func(phase, msg string) {
		b.emit(EventSignIn, SignInState{Target: p.Target, Namespace: p.Namespace, Agent: p.Agent, Phase: phase, Error: msg})
	}
	go func() {
		defer cancel()
		login, err := signin.Run(ctx, prog.Kind(), signin.Options{
			Tools: filepath.Join(dir, "Ask Shalom", "tools"),
			Open:  func(u string) error { return application.Get().Browser.OpenURL(u) },
			Phase: func(ph string) { say(ph, "") },
		})
		if err == nil {
			say(signin.Saving, "")
			err = t.SetLogin(ctx, ar, prog.Login().Key, login)
		}
		switch {
		case errors.Is(err, context.Canceled):
			say("", "")
		case errors.Is(err, context.DeadlineExceeded):
			say(signin.Failed, "it took more than 15 minutes; try again")
		case err != nil:
			say(signin.Failed, err.Error())
		default:
			say(signin.Done, "")
		}
	}()
	return nil
}

func (b *Backend) CancelSignIn() {
	b.mu.Lock()
	c := b.signIn
	b.signIn = nil
	b.mu.Unlock()
	if c != nil {
		c()
	}
}
