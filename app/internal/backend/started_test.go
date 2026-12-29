package backend

import (
	"testing"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
)

func TestHasStarted(t *testing.T) {
	b := &Backend{starting: map[string]time.Time{}}
	a := AgentView{Target: "t", Namespace: "n", Name: "x", Phase: string(v1.PhaseReady), Login: "missing"}
	if b.hasStarted(a) {
		t.Fatal("an agent that was there already has not just started")
	}
	a.Phase, a.Login = string(v1.PhasePending), ""
	if b.hasStarted(a) {
		t.Fatal("still starting")
	}
	a.Phase = string(v1.PhaseReady)
	if b.hasStarted(a) {
		t.Fatal("it isn't known yet whether it is signed in")
	}
	a.Login = "missing"
	if !b.hasStarted(a) || b.hasStarted(a) {
		t.Fatal("said once, and only once")
	}
}

func TestStartedChat(t *testing.T) {
	b := &Backend{emit: func(string, any) {}, voice: &voiceRun{mode: "call", news: make(chan string, 1)}}
	b.started(AgentView{Name: "x", ProgramLabel: "Claude Code", Login: "missing"})
	want := "x has started. It needs you to sign in to Claude Code."
	if got := <-b.voice.news; got != want || b.chat[0].Text != want || b.chat[0].Ask.Question != "sign in: Claude Code" {
		t.Fatalf("%q %+v", got, b.chat[0])
	}
	b.started(AgentView{Name: "y", Login: "valid"})
	if b.chat[1].Ask != nil || b.chat[1].Text != "y has started." {
		t.Fatalf("%+v", b.chat[1])
	}
}
