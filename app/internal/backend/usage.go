package backend

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dlebee/ask-shalom-poc/app/internal/signin"
	"github.com/dlebee/ask-shalom-poc/app/internal/usage"
	"github.com/dlebee/ask-shalom-poc/target"
	"github.com/dlebee/ask-shalom-poc/target/local"
)

// How old what is shown may get: by itself, and when the user opens it.
const (
	usageFor  = 5 * time.Minute
	usageOpen = 30 * time.Second
)

type plans struct {
	mu   sync.Mutex // held while asking, so that two don't
	at   time.Time
	last UsageView
}

// UsageView is how much of the user's plans is used, as of At (ms).
type UsageView struct {
	At       int64           `json:"at"`
	Accounts []usage.Account `json:"accounts"`
}

// Usage: opened, the user looks at it, and it should be new. An account that doesn't answer keeps what it had.
func (b *Backend) Usage(opened bool) UsageView {
	v := b.usage(opened)
	v.Accounts = slices.Clone(v.Accounts)
	for i, a := range v.Accounts {
		v.Accounts[i].Add = b.w.Mode == "real" && a.Name == usage.Grok && !a.SignIn && len(a.Limits) > 0 && !b.showsHere("grok")
	}
	return v
}

// showsHere: the sessions of that program on this computer are shown.
func (b *Backend) showsHere(kind string) bool {
	return slices.ContainsFunc(b.st.get().Targets, func(r target.Ref) bool { return isComputer(r) && slices.Contains(local.Shown(r), kind) })
}

// AddHere shows the sessions of a program the user has signed in to.
func (b *Backend) AddHere(kind string) error {
	s, err := b.ShowProgram(kind, true)
	if err == nil {
		b.emit(EventSettings, s)
		b.emit(EventAgents, b.agents(context.Background()))
	}
	return err
}

func (b *Backend) usage(opened bool) UsageView {
	b.plans.mu.Lock()
	defer b.plans.mu.Unlock()
	if b.w.Usage == nil {
		return UsageView{Accounts: []usage.Account{}}
	}
	most := usageFor
	if opened {
		most = usageOpen
	}
	if time.Since(b.plans.at) < most {
		return b.plans.last
	}
	now := b.w.Usage(context.Background())
	for i, a := range now {
		for _, was := range b.plans.last.Accounts {
			if a.Error != "" && was.Name == a.Name && len(was.Limits) > 0 {
				now[i].Limits, now[i].Plan = was.Limits, was.Plan
			}
		}
	}
	b.plans.at = time.Now()
	b.plans.last = UsageView{At: b.plans.at.UnixMilli(), Accounts: now}
	return b.plans.last
}

// SignInHere signs in to the program of an account on this computer, in a terminal of the app: the user does it, in
// the browser it opens.
func (b *Backend) SignInHere(name string) error {
	if name != usage.Grok {
		return errors.New("there is no sign-in for " + name + " here")
	}
	if b.w.Mode != "real" { // made-up data doesn't sign anybody in
		return errors.New("there is no sign-in with demo data")
	}
	bin := signin.GrokHere()
	if bin == "" {
		return errors.New("Grok Build isn't on this Mac")
	}
	for _, t := range b.Terminals() {
		if t.Session == name+" sign-in" {
			return errors.New("the sign-in is open already, in the terminal below")
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	id, err := b.runs.Start(home, "GROK_REMOTE_CONTROL=0 '"+strings.ReplaceAll(bin, "'", `'\''`)+"' login", 88, 6)
	if err != nil {
		return err
	}
	b.mu.Lock()
	b.terminals = append(b.terminals, Terminal{ID: id, Session: name + " sign-in", Command: "grok login"})
	b.mu.Unlock()
	b.emit(EventTerminals, b.Terminals())
	go func() {
		for at := int64(0); ; {
			c, err := b.runs.Read(context.Background(), id, at)
			if err != nil || c.Over {
				b.plans.mu.Lock()
				b.plans.at = time.Time{} // ask anew
				b.plans.mu.Unlock()
				if err == nil && c.Code == 0 { // signed in to use it
					_ = b.AddHere("grok")
				}
				return
			}
			at = c.At
		}
	}()
	return nil
}
