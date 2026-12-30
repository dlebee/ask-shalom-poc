package backend

import (
	"context"
	"testing"
	"time"

	"github.com/dlebee/ask-shalom-poc/app/internal/usage"
)

func TestUsage(t *testing.T) {
	asked := 0
	b := &Backend{}
	if v := b.Usage(true); v.Accounts == nil || len(v.Accounts) != 0 {
		t.Fatalf("without a reader: %+v", v)
	}
	b.w.Usage = func(context.Context) []usage.Account {
		if asked++; asked > 1 {
			return []usage.Account{{Name: "Claude", Error: "it didn't answer", Limits: []usage.Limit{}}}
		}
		return []usage.Account{{Name: "Claude", Plan: "Max", Limits: []usage.Limit{{Name: "Week", Percent: 73}}}}
	}
	b.Usage(false)
	b.Usage(true)
	if asked != 1 {
		t.Fatalf("asked %d times", asked)
	}
	b.plans.at = time.Now().Add(-time.Minute)
	if b.Usage(false); asked != 1 {
		t.Fatal("a minute old is new enough by itself")
	}
	v := b.Usage(true)
	if a := v.Accounts[0]; asked != 2 || len(a.Limits) != 1 || a.Plan != "Max" || a.Error == "" {
		t.Fatalf("an account that doesn't answer keeps what it had: %+v", v)
	}
}
