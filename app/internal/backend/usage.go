package backend

import (
	"context"
	"sync"
	"time"

	"github.com/dlebee/ask-shalom-poc/app/internal/usage"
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
