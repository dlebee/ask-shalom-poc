package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dlebee/ask-shalom-poc/app/internal/localvoice"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom"
	"github.com/dlebee/ask-shalom-poc/shalom/models"
)

// brains are the models that can work out what was meant, those the app offers for Shalom.
type brains struct {
	mu    sync.Mutex
	all   []session.Model
	first string // what the app uses now
}

func (b *brains) load(real string) {
	var s struct{ Shalom struct{ Model string } }
	if f, err := os.ReadFile(filepath.Join(real, "settings.json")); err == nil {
		_ = json.Unmarshal(f, &s)
	}
	b.first = s.Shalom.Model
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		all := slices.DeleteFunc(models.List(ctx), func(m session.Model) bool { // Cursor alone has a hundred
			return strings.HasPrefix(m.ID, "cursor") && !strings.Contains(m.ID, "composer") && !strings.Contains(m.ID, "grok")
		})
		b.mu.Lock()
		b.all = all
		b.mu.Unlock()
	}()
}

func (b *brains) list() any {
	b.mu.Lock()
	defer b.mu.Unlock()
	return map[string]any{"all": b.all, "first": b.first}
}

// The AI's whole job here. The words are the ones the app already gives its speech model.
const system = `You are Shalom, a voice assistant for a software developer. The developer talks, and a speech-to-text program writes it down. That program gets words wrong, above all words that sound like another word, names, and the first word or two, which may be missing.

For each USER message, work out what they most likely really said, from the sentence, the conversation so far, and how words sound. Then answer that.
- Change only what was probably misheard. Keep their own wording, also when it is informal or not good grammar. When the text makes sense as it is, repeat it exactly.
- A word you put in must sound close to the word it replaces: "pain" can be "pane", but not "menu". If nothing that sounds close fits, leave the word.
- Leave abbreviations as they were heard, also ones you don't know.
- They talk about: coding agents and their sessions, a window with a left menu, a chat, and panes they open, close and resize, agents running in silos on Kevaso or in Kubernetes pods, kubeconfig, git commits and pull requests, tests, files and logs. Names: Shalom, Kevaso, Claude, Grok, Composer.
- Words software people say, and what speech-to-text often makes of them: pane (pain), cache (cash), commit (comment, come it), node (note), route (root), root (route), Claude (cloud, clod), test (text), pod (pot, part), port (part), repo (report, reaper), branch (brunch), merge (march, merch), main (mean, Maine), deploy (the ploy), token (talking), log (lock, lug), push (bush), pull (pool), queue (cue), sync (sink), async (a sink), shell (shall), bash (batch, bash), byte (bite), kernel (colonel), Git (get), GitHub (get hub), JSON (Jason), YAML (yammer), SQL (sequel), kubectl (cube control, cube cuddle), kubeconfig (cube config, Cuba config), Docker (doctor), Helm (home, helm), Postgres (post grass), Redis (ready's), nginx (engine X), cron (crown), daemon (demon), regex (rejects), schema (scheme a), endpoint (end point), localhost (local host), silo (solo), Kevaso (Cavaso, Cavazo), Grok (rock, Grock). They also use the everyday words, so let the sentence decide.
- Abbreviations: PR, CI, API, CLI, SSH, DNS, TLS, URL, UI, UX, LLM, MCP, VM, PDB, PVC, PV, CRD, RBAC, npm.
- A message that begins with the words of the one before replaces it: they went on talking.
- When two readings are about as likely, set sure to false and ask which one they meant.
- This conversation is only for talking: you can't open, run or change anything, so never say you did. Don't bring that up unless they ask why nothing happened.
- In the answer, don't repeat what they said or how you understood it: they see that on the screen.`

var understood = shalom.Tool{Name: "understood", Description: "What they really said, and your answer.", Parameters: map[string]any{
	"type": "object", "required": []string{"meant", "sure", "answer"}, "properties": map[string]any{
		"meant":  map[string]any{"type": "string", "description": "the words they really said"},
		"sure":   map[string]any{"type": "boolean"},
		"answer": map[string]any{"type": "string", "description": "one or two short sentences, to be spoken"},
	}}}

// brain is one conversation with one model.
type brain struct {
	k    *kept // Claude, kept open; else m
	m    shalom.Model
	msgs []shalom.Message
}

type meaning struct {
	Meant, Answer string
	Sure          bool
}

func newBrain(ai string) (*brain, func(), error) {
	if model, ok := strings.CutPrefix(ai, "claude:"); ok {
		k, err := keepClaude(model, system+asJSON)
		if err != nil {
			return nil, nil, err
		}
		go k.ask(context.Background(), "(The microphone is on. They haven't said anything yet.)") // its first answer is a slow one
		return &brain{k: k}, k.close, nil
	}
	m, stop, err := models.Pick(session.ModelPick{Model: ai})
	if err != nil {
		return nil, nil, err
	}
	return &brain{m: m, msgs: []shalom.Message{{Role: "system", Content: system + "\nAlways answer with the tool \"understood\", never with a plain reply."}}}, stop, nil
}

// understand adds a turn to the conversation, unless ctx ends first.
func (b *brain) understand(ctx context.Context, heard string) (meaning, error) {
	if b.k != nil {
		s, err := b.k.ask(ctx, heard)
		if err != nil {
			return meaning{}, err
		}
		return readMeaning(s, heard), nil
	}
	msgs := append(b.msgs[:len(b.msgs):len(b.msgs)], shalom.Message{Role: "user", Content: heard})
	a, err := b.m.Chat(ctx, msgs, []shalom.Tool{understood})
	if err != nil {
		return meaning{}, err
	}
	if len(a.ToolCalls) == 0 { // it only answered: then it took the words as they are
		b.msgs = append(msgs, a)
		return meaning{Meant: heard, Answer: a.Content, Sure: true}, nil
	}
	args := a.ToolCalls[0].Arguments
	str := func(k string) string { s, _ := args[k].(string); return strings.TrimSpace(s) }
	r := meaning{Meant: str("meant"), Answer: str("answer"), Sure: args["sure"] != false}
	if r.Meant == "" {
		r.Meant = heard
	}
	b.msgs = append(msgs, a)
	return r, nil
}

// turn is one thing you said. Truth is what you say you really said.
type turn struct {
	ID         int    `json:"id"`
	Heard      string `json:"heard"`
	Meant      string `json:"meant"`
	Sure       bool   `json:"sure"`
	Answer     string `json:"answer"`
	Error      string `json:"error,omitempty"`
	Truth      string `json:"truth"`
	Ms         int64  `json:"ms"` // of the AI
	Done       bool   `json:"done"`
	Steps      []word `json:"steps"` // from heard to meant
	Words      int    `json:"words"`
	WrongHeard int    `json:"wrongHeard"`
	WrongMeant int    `json:"wrongMeant"`
}

func (t *turn) score() {
	t.Steps, _, _ = compare(t.Heard, t.Meant)
	t.Words, t.WrongHeard, t.WrongMeant = 0, 0, 0
	if t.Truth != "" {
		_, t.WrongHeard, t.Words = compare(t.Truth, t.Heard)
		_, t.WrongMeant, _ = compare(t.Truth, t.Meant)
	}
}

// live is a conversation: you talk, one speech model writes it down, and an AI says what you meant.
type live struct {
	mu      sync.Mutex
	path    string // without its ending
	ID      string
	STT, AI string
	On      bool
	Phase   string // opening, listening, hearing, thinking, speaking, ended
	Partial string
	Problem string
	Level   float64
	Turns   []*turn
	Dropped []string // said by somebody else, or by us
	stop    context.CancelFunc

	// Of calls with GPT.
	phone   *phone // once ready
	Ring    int    // counts the calls: the page makes one when it grows
	Calling bool
	thread  string    // Codex's name for the call
	active  time.Time // when anything was last said
	loud    time.Time // when GPT was last heard: its text is ahead of its voice
	spoke   time.Time // when the owner last was
	bye     time.Time // when to hang up after a goodbye
	since   time.Time // when the present call was connected
	secs    float64   // of the earlier ones
}

type view struct {
	ID      string   `json:"id"`
	STT     string   `json:"stt"`
	AI      string   `json:"ai"`
	On      bool     `json:"on"`
	Phase   string   `json:"phase"`
	Partial string   `json:"partial"`
	Problem string   `json:"problem"`
	Level   float64  `json:"level"`
	Turns   []turn   `json:"turns"`
	Dropped []string `json:"dropped"`
	Ring    int      `json:"ring"`
	Calling bool     `json:"calling"`
	OnCall  float64  `json:"onCall"` // seconds
	Dollars float64  `json:"dollars"`
}

func (v *live) show() *view {
	if v == nil {
		return nil
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.view()
}

func (v *live) view() *view {
	w := &view{v.ID, v.STT, v.AI, v.On, v.Phase, v.Partial, v.Problem, v.Level, []turn{}, append([]string{}, v.Dropped...), v.Ring, v.Calling, v.onCall(), v.onCall() / 60 * perMinute}
	for _, t := range v.Turns {
		w.Turns = append(w.Turns, *t)
	}
	return w
}

func (v *live) save() { // with v.mu held
	b, _ := json.MarshalIndent(v.view(), "", " ")
	if err := os.WriteFile(v.path+".json", b, 0o600); err != nil {
		log.Print(err)
	}
}

func (v *live) end() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.stop()
}

func (v *live) truth(id, text string) error {
	if v == nil {
		return errors.New("no conversation yet")
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	i, err := strconv.Atoi(id)
	if err != nil || i < 0 || i >= len(v.Turns) {
		return errors.New("no such turn")
	}
	v.Turns[i].Truth = strings.TrimSpace(text)
	v.Turns[i].score()
	v.save()
	return nil
}

// tap passes the microphone on, measures it and keeps a copy.
type tap struct {
	src   localvoice.Source
	heard func(frame []float32)
}

func (t tap) Open(ctx context.Context) (<-chan []float32, error) {
	in, err := t.src.Open(ctx)
	if err != nil {
		return nil, err
	}
	out := make(chan []float32, 1500)
	go func() {
		defer close(out)
		for f := range in {
			t.heard(f)
			select {
			case out <- f:
			default:
			}
		}
	}()
	return out, nil
}

const keepAudio = 30 * 60 * localvoice.Rate // half an hour

// ears is a folder with the app's models and a copy of the owner's voice, which listening adds to.
func (l *lab) ears() (dir string, knows bool, err error) {
	home := filepath.Join(l.dir, "ears")
	if err := os.MkdirAll(home, 0o700); err != nil {
		return "", false, err
	}
	dir = filepath.Join(home, "models")
	if _, err := os.Lstat(dir); err != nil {
		if err := os.Symlink(filepath.Join(l.real, "models"), dir); err != nil {
			return "", false, err
		}
	}
	b, err := os.ReadFile(filepath.Join(l.real, "my-voice.json"))
	if err != nil {
		os.Remove(filepath.Join(home, "my-voice.json"))
		return dir, false, nil
	}
	return dir, true, os.WriteFile(filepath.Join(home, "my-voice.json"), b, 0o600)
}

func (l *lab) startLive(stt, ai string, speak, only, wake bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.now != nil || l.busy || l.live != nil && l.live.On {
		return errors.New("still busy with the last one")
	}
	dir := filepath.Join(l.dir, "live")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	id := time.Now().Format("20060102-150405")
	if stt == "codex" {
		ctx, cancel := context.WithCancel(context.Background())
		l.live = &live{ID: id, path: filepath.Join(dir, id), STT: stt, On: true, Phase: "opening", stop: cancel}
		go l.live.talk(ctx, l, only, wake)
		return nil
	}
	var e *engine
	for i := range l.engines {
		if l.engines[i].ID == stt {
			e = &l.engines[i]
		}
	}
	if e == nil {
		return errors.New("pick a speech model")
	}
	b, closeModel, err := newBrain(ai)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	v := &live{ID: id, path: filepath.Join(dir, id), STT: stt, AI: ai, On: true, Phase: "opening", stop: cancel}
	l.live = v
	go func() {
		defer closeModel()
		v.run(ctx, l, e, b, speak, only)
	}()
	return nil
}

func (v *live) set(f func()) {
	v.mu.Lock()
	defer v.mu.Unlock()
	f()
}

func (v *live) run(ctx context.Context, l *lab, e *engine, b *brain, speak, only bool) {
	var audio []float32 // only read once listening is over
	opened := false
	src := tap{l.open(false), func(f []float32) {
		if len(audio) < keepAudio {
			audio = append(audio, f...)
		}
		var sum float64
		for _, s := range f {
			sum += float64(s) * float64(s)
		}
		v.set(func() {
			if !opened {
				opened, v.Phase = true, "listening"
			}
			v.Level = max(v.Level*0.8, math.Sqrt(sum/float64(len(f))))
		})
	}}
	dir, knows, err := l.ears()
	if err != nil {
		v.set(func() { v.On, v.Phase, v.Problem = false, "ended", err.Error(); v.stop() })
		return
	}
	voice := localvoice.New(dir, src, l.player)
	defer voice.Close()
	voice.HearWith(func(_ context.Context, a []float32) (string, error) { return e.text("", a, false) })
	var s struct{ Voice struct{ Speaker string } }
	if f, err := os.ReadFile(filepath.Join(l.real, "settings.json")); err == nil {
		_ = json.Unmarshal(f, &s)
	}
	voice.Tune(shalom.VoiceOptions{Speaker: s.Voice.Speaker, OnlyMe: only && knows})
	defer v.set(func() { v.On, v.Phase, v.Partial = false, "ended", ""; v.save() })
	in, err := voice.Listen(ctx)
	if err != nil {
		v.set(func() {
			v.Problem = strings.ReplaceAll(err.Error(), "for Ask Shalom", "for Shalom Voice Lab")
			v.stop()
		})
		return
	}
	// One thing at a time: work on the last turn, which more words or an interruption stop.
	cancel, done := context.CancelFunc(func() {}), make(chan struct{})
	close(done)
	var now *turn
	var tctx context.Context // now's
	for tr := range in {
		if tr.Dropped != "" {
			v.set(func() {
				if v.Dropped = append(v.Dropped, tr.Dropped); v.Phase == "hearing" {
					v.Phase = "listening"
				}
			})
			continue
		}
		if !tr.Final {
			v.set(func() {
				if v.Partial = tr.Text; v.Phase == "listening" || tr.Text != "" {
					v.Phase = "hearing"
				}
			})
			if tr.Text != "" { // words, not a bump: you talk, it listens, also when it was speaking
				cancel()
			}
			continue
		}
		if tr.Text == "" { // it was nothing: go on with what it broke off, if anything
			v.set(func() {
				if v.Partial = ""; v.Phase == "hearing" {
					v.Phase = "listening"
				}
			})
			if tctx == nil || tctx.Err() == nil || now.Done {
				continue
			}
		}
		cancel()
		<-done
		v.set(func() {
			v.Partial = ""
			if now != nil && !now.Done { // you went on before it had an answer: the same thing
				now.Heard = strings.TrimSpace(now.Heard + " " + tr.Text)
			} else {
				now = &turn{ID: len(v.Turns), Heard: tr.Text}
				v.Turns = append(v.Turns, now)
			}
			v.Phase = "thinking"
		})
		tctx, cancel = context.WithCancel(ctx)
		done = make(chan struct{})
		go func(tctx context.Context, t *turn, heard string, done chan struct{}) {
			defer close(done)
			at := time.Now()
			r, err := b.understand(tctx, heard)
			if tctx.Err() != nil {
				return
			}
			v.set(func() {
				t.Done, t.Ms = true, time.Since(at).Milliseconds()
				if err != nil {
					t.Meant, t.Error = heard, err.Error()
				} else {
					t.Meant, t.Answer, t.Sure = r.Meant, r.Answer, r.Sure
				}
				t.score()
				v.save()
				if speak && r.Answer != "" {
					v.Phase = "speaking"
				} else {
					v.Phase = "listening"
				}
			})
			if speak && r.Answer != "" {
				if err := voice.Speak(tctx, r.Answer); err != nil && tctx.Err() == nil {
					v.set(func() { v.Problem = "It can't speak: " + err.Error() })
				}
				if tctx.Err() == nil {
					v.set(func() { v.Phase = "listening" })
				}
			}
		}(tctx, now, now.Heard, done)
	}
	cancel()
	<-done
	if len(audio) > 0 {
		if err := os.WriteFile(v.path+".wav", localvoice.WAV(audio), 0o600); err != nil {
			log.Print(err)
		}
	}
}
