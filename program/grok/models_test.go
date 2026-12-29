package grok

import (
	"reflect"
	"testing"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/program"
	"github.com/dlebee/ask-shalom-poc/session"
)

// As grok 2.0.25 prints them, shortened.
const modelsOut = `You are logged in with cursor.com.

Default model: grok-4.7

Available models:
  - default
  * grok-4.7 (default)
  - composer-2.5
  - brand-new
====
{"id":"default","name":"Auto","p":[]}
{"id":"grok-4.7","name":"Grok 4.7","p":[{"id":"context","v":[{"value":"256k","cost":false},{"value":"500k","cost":true}]},{"id":"reasoning_effort","v":[{"value":"low","cost":false},{"value":"high","cost":false}]},{"id":"fast","v":[]}]}
{"id":"composer-2.5","name":"Composer 2.5","p":[{"id":"fast","v":[]}]}
{"id":"not-for-you","name":"Hidden","p":[]}
`

func TestModels(t *testing.T) {
	want := []session.Model{
		{ID: "default", Name: "Auto"},
		{ID: "grok-4.7", Name: "Grok 4.7", Default: true, Windows: []session.Window{{Size: "256k"}, {Size: "500k", Costly: true}}, Efforts: []string{"low", "high"}},
		{ID: "composer-2.5", Name: "Composer 2.5"},
		{ID: "brand-new", Name: "brand-new"},
	}
	if got := (Program{}).ParseModels(modelsOut); !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
	// Signed out: nothing to choose from, and nothing the session service would keep for a while.
	if got := (Program{}).ParseModels("You are not authenticated.\n\nDefault model: default\n\nAvailable models:\n  * default (default)\n====\n"); got != nil {
		t.Fatalf("%+v", got)
	}
}

func TestPick(t *testing.T) {
	p := session.ModelPick{Model: "grok-4.7", Window: "500k", Effort: "low"}
	spec := (Program{}).Use(v1.ProgramSpec{Kind: "grok", Grok: &v1.GrokOptions{Model: "x", AutoApprove: true}}, p)
	if got := (Program{}).SessionCommand(spec, "n", "ID", "go"); !reflect.DeepEqual(got, []string{"grok", "--trust", "--session-id", "ID", "--allow", program.PaneRule, "--rules", program.Briefing("n"), "--model", "grok-4.7[context=500k]", "--reasoning-effort", "low", "--always-approve", "--", "go"}) {
		t.Errorf("%q", got)
	}
	if got := (Program{}).Switch(session.ModelPick{Model: "composer-2.5"}); got[0] != "/model composer-2.5" {
		t.Errorf("%q", got)
	}
	for l, ok := range map[string]bool{
		"     Switched to Claude Opus 5.6 (high effort)":                        true,
		"     Unknown model: second zzz":                                        false,
		"     unknown context window '200k'; use one of: 300k, 1m":              false,
		"     Couldn't switch model: Invalid params: \"Cannot use this model\"": false,
	} {
		if said, done := (Program{}).Switched([]string{l, "", "  Shift+Tab:mode"}); done != ok || said == "" {
			t.Errorf("%q: %q %v", l, said, done)
		}
	}
	if said, done := (Program{}).Switched([]string{"hello"}); done || said != "" {
		t.Error("answered too soon")
	}
	if m := (Program{}).ModelOn([]string{"  ╰───────── Grok 4.7 (high) · always-approve ─╯", "  Shift+Tab:mode"}, ""); m != "Grok 4.7 (high)" {
		t.Errorf("%q", m)
	}
}
