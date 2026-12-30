package backend

import (
	"strings"
	"testing"

	"github.com/dlebee/ask-shalom-poc/program/claude"
	"github.com/dlebee/ask-shalom-poc/session"
	basefake "github.com/dlebee/ask-shalom-poc/target/fake"
)

func TestAsksModel(t *testing.T) {
	for text, want := range map[string]string{
		"Switch to Sonnet.": "sonnet/",
		"Shalom, can you switch it to Opus with high effort?": "opus/high",
		"Switch to Mythos":                          "mythos/",
		"Use Haiku for now":                         "haiku/",
		"Change the model to Opus 5.6, low effort.": "opus 5.6/low",
		"Set the effort to extra high":              "/extra high",
		"Use max effort please":                     "/max",
		"Turn the effort down to low":               "/low",
		// Work for the session.
		"Use Sonnet in the config file":            "/",
		"Change the model to use a foreign key":    "/",
		"Switch to the main branch":                "/",
		"Set the effort field to high in the YAML": "/",
		"Don't switch to Sonnet":                   "/",
		"Why do you use Opus?":                     "/",
	} {
		if m, e := asksModel(text); m+"/"+e != want {
			t.Errorf("%q: %q", text, m+"/"+e)
		}
	}
}

func TestChoose(t *testing.T) {
	mac := claude.Program{}.ParseModels("")
	e := []string{"low", "medium", "high"}
	real := []session.Model{{ID: "default", Name: "Default, Opus 5.6", Is: "claude-opus-5-6", Default: true, Efforts: e}, {ID: "opus", Name: "Opus 5.6", Is: "claude-opus-5-6", Efforts: e}, {ID: "claude-mythos-5-2", Name: "Mythos 5.2", Efforts: e},
		{ID: "claude-opus-5-5", Name: "Opus 5.5", Efforts: e}, {ID: "claude-mythos-5-1", Name: "Mythos 5.1", Efforts: e}, {ID: "claude-haiku-4-5-20251001", Name: "Haiku 4.5"}}
	for _, x := range []struct {
		of                       []session.Model
		now, model, effort, want string
	}{
		{mac, "claude-opus-5-6 (medium)", "sonnet", "", "sonnet medium, the latest Sonnet"},
		{mac, "claude-opus-5-6 (medium)", "", "high", "claude-opus-5-6 high, Opus 5.6"},
		{mac, "claude-opus-5-6 (medium)", "opus 5.6", "low", "claude-opus-5-6 low, Opus 5.6"},
		{mac, "claude-opus-5-5 (medium)", "Opus", "", "opus medium, the latest Opus"},
		{mac, "claude-opus-5-6 (medium)", "haiku", "", "haiku medium, the latest Haiku"},
		{real, "claude-opus-5-6 (medium)", "mythos", "", "claude-mythos-5-2 medium, Mythos 5.2"},
		{real, "claude-opus-5-6 (medium)", "mythos 5.1", "", "claude-mythos-5-1 medium, Mythos 5.1"},
		{real, "claude-opus-5-6 (medium)", "opus 5.5", "high", "claude-opus-5-5 high, Opus 5.5"},
		{real, "claude-mythos-5-2", "opus", "", "opus , Opus 5.6"},
		{real, "claude-opus-5-6", "haiku 4.5", "high", "no effort"},
		{mac, "claude-opus-5-6", "opus 4.1", "", "there is no opus 4.1"},
		{mac, "claude-opus-5-6", "", "huge", "can be low"},
		{mac, "", "", "high", "Say the model too"},
		{basefake.SampleModels, "Grok 4.7 (high)", "", "low", "grok-4.7 low, Grok 4.7"},
		{basefake.SampleModels, "Grok 4.7 (high)", "opus", "extra high", "claude-opus-5-6 xhigh, Claude Opus 5.6"},
	} {
		p, name, err := choose(x.of, x.now, x.model, x.effort)
		got := p.Model + " " + p.Effort + ", " + modelAloud(name)
		if err != nil {
			got = err.Error()
		}
		if got != x.want && (err == nil || !strings.Contains(got, x.want)) {
			t.Errorf("%s, %q %q: %s", x.now, x.model, x.effort, got)
		}
	}
}
