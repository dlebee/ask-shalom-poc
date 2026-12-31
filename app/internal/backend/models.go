package backend

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/dlebee/ask-shalom-poc/program"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom"
	"github.com/dlebee/ask-shalom-poc/target"
)

// ---- Shalom's own model ----

func (b *Backend) shalom() shalom.Model {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.model
}

// firstModel takes the model from the settings; one that can't be had now leaves the default.
func (b *Backend) firstModel() {
	p := b.st.get().Shalom
	if at := b.st.get().Ollama; at != "" && b.w.Ollama != nil {
		if err := b.w.Ollama(context.Background(), at, false); err != nil {
			log.Printf("Ollama: %v; using this Mac's", err)
		}
	}
	if p.Model == "" || b.w.NewModel == nil {
		b.roomToRemember()
		return
	}
	m, release, err := b.w.NewModel(p)
	if err != nil {
		log.Printf("Shalom's model %s: %v; using %s", p.Model, err, b.model.Name())
		return
	}
	b.model, b.release = m, release
	b.roomToRemember()
}

// roomToRemember lets a model with more context keep more of the conversation word for word.
func (b *Backend) roomToRemember() {
	if m, ok := b.w.Memory.(interface{ SetKeep(int) }); ok {
		m.SetKeep(min(max(10, b.model.Capabilities().ContextTokens/800), 80))
	}
}

func (b *Backend) ShalomModels() []session.Model {
	if b.w.Choices == nil {
		return []session.Model{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return b.w.Choices(ctx)
}

// SetShalomModel switches Shalom to another model once that one has answered. The conversation stays.
func (b *Backend) SetShalomModel(p session.ModelPick) (AppInfo, error) {
	if b.w.NewModel == nil {
		return b.Info(), errors.New("the model can't be changed here")
	}
	m, release, err := b.w.NewModel(p)
	if err != nil {
		return b.Info(), err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if _, err := m.Chat(ctx, []shalom.Message{{Role: "system", Content: "Answer with one word."}, {Role: "user", Content: "Ready?"}}, nil); err != nil {
		release()
		return b.Info(), fmt.Errorf("it didn't answer: %w", err)
	}
	if _, err := b.st.update(func(s *Settings) { s.Shalom = p }); err != nil {
		release()
		return b.Info(), err
	}
	b.mu.Lock()
	old := b.release
	b.model, b.release, b.tokens = m, release, 0
	b.roomToRemember()
	b.mu.Unlock()
	old()
	b.router()
	b.emit(EventContext, b.ShalomContext())
	return b.Info(), nil
}

// SetOllama has the local models run on another machine; empty: this Mac.
func (b *Backend) SetOllama(addr string) (AppInfo, error) {
	if b.w.Ollama == nil {
		return b.Info(), errors.New("this can't be changed here")
	}
	addr = strings.TrimSpace(addr)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := b.w.Ollama(ctx, addr, true); err != nil {
		return b.Info(), err
	}
	if _, err := b.st.update(func(s *Settings) { s.Ollama = addr }); err != nil {
		return b.Info(), err
	}
	b.router().Warm()
	return b.Info(), nil
}

// ---- agents ----

// AgentModels is what an agent's program can run.
func (b *Backend) AgentModels(p PaneRef) ([]session.Model, error) {
	sc, err := b.sessions(p)
	if err != nil {
		return nil, err
	}
	defer sc.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return sc.Models(ctx)
}

// ProgramModels is for an agent that doesn't exist yet: what another agent with the same program offers,
// else what the program says by itself, which can be nothing.
func (b *Backend) ProgramModels(kind string) []session.Model {
	for _, a := range b.Agents() {
		if a.Program != kind {
			continue
		}
		if ms, err := b.AgentModels(PaneRef{Target: a.Target, Namespace: a.Namespace, Agent: a.Name}); err == nil && len(ms) > 0 {
			return ms
		}
	}
	if p, ok := program.Get(kind); ok {
		if ms := p.ParseModels(""); ms != nil {
			return ms
		}
	}
	return []session.Model{}
}

// SetSessionModel goes on with one session on another model.
func (b *Backend) SetSessionModel(p PaneRef, pick session.ModelPick) error {
	sc, err := b.sessions(p)
	if err != nil {
		return err
	}
	defer sc.Close()
	err = sc.SetModel(context.Background(), p.Session, pick)
	go b.refresh(context.Background())
	return err
}

// SetSessionAsks changes how much one session asks before it does something.
func (b *Backend) SetSessionAsks(p PaneRef, asks string) error {
	sc, err := b.sessions(p)
	if err != nil {
		return err
	}
	defer sc.Close()
	a, ok := sc.(target.Asker)
	if !ok {
		return fmt.Errorf("%s has no choice in that", p.Agent)
	}
	err = a.SetAsks(context.Background(), p.Session, asks)
	go b.refresh(context.Background())
	return err
}

// SetSessionRemote has a session be within reach of the user's other computers, or no longer.
func (b *Backend) SetSessionRemote(p PaneRef, on bool) error {
	sc, err := b.sessions(p)
	if err != nil {
		return err
	}
	defer sc.Close()
	r, ok := sc.(target.Remoter)
	if !ok {
		return fmt.Errorf("%s can't do that", p.Agent)
	}
	err = r.SetRemote(context.Background(), p.Session, on)
	go b.refresh(context.Background())
	return err
}
