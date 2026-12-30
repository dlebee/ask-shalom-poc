package backend

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom"
	"github.com/dlebee/ask-shalom-poc/shalom/background"
)

// What sessions want from the user: one waits for something, or it finished and the user hasn't seen that yet. Claude Desktop
// notes the first for the sessions it runs itself. For the others the background model reads their last answer, once.

// recently is how far back that is looked at.
const recently = 24 * time.Hour

// verdict is what was found in the answer given at At (ms).
type verdict struct {
	At      int64     `json:"at"`
	Waiting string    `json:"waiting,omitempty"`
	tried   time.Time // it couldn't be found out then
}

func (b *Backend) verdictsFile() string {
	return filepath.Join(filepath.Dir(b.st.path), "waiting.json")
}

func (b *Backend) readVerdicts() {
	b.verdicts = map[string]verdict{}
	if f, err := os.ReadFile(b.verdictsFile()); err == nil {
		_ = json.Unmarshal(f, &b.verdicts)
	}
	b.reminded.at = time.Now()
}

func stopped(state string) bool {
	return state == string(v1.SessionIdle) || state == string(v1.SessionDone) || state == session.Asleep
}

// standing sets what a session that stopped wants.
func (b *Backend) standing(st Settings, key string, computer bool, s *SessionView) {
	if !computer && stopped(s.State) { // there it is always given its work by the user
		s.answered = s.Active
	}
	if s.answered == 0 || s.Archived || s.Done || !stopped(s.State) || len(s.WaitsOn) > 0 || len(s.Helpers) > 0 {
		return
	}
	if s.Waiting == "" && !s.judged {
		b.mu.Lock()
		if v := b.verdicts[key]; v.At == s.answered {
			s.Waiting = v.Waiting
		}
		b.mu.Unlock()
	}
	s.Unseen = s.Waiting == "" && (st.Seen[key] == notSeen || s.answered > max(st.SeenFrom, st.Seen[key], s.seen))
}

// notSeen in Settings.Seen: however long ago it finished, the user is to look at it.
const notSeen = -1

// waitsFor is what was found out for one session.
func (b *Backend) waitsFor(p PaneRef) string {
	b.fl.mu.Lock()
	defer b.fl.mu.Unlock()
	for _, a := range b.fl.seen {
		if a.Target != p.Target || a.Namespace != p.Namespace || a.Name != p.Agent {
			continue
		}
		for _, s := range a.Sessions {
			if s.Name == p.Session {
				return s.Waiting
			}
		}
	}
	return ""
}

// Seen: the user has the session's last answer before them, or heard it.
func (b *Backend) Seen(p PaneRef) {
	if _, err := b.st.update(func(s *Settings) { s.Seen = marked(s.Seen, p, true) }); err != nil {
		return
	}
	go func() { b.emit(EventAgents, b.agents(context.Background())) }()
}

// background is the model picked for one of the small jobs; nil: it isn't to be done, or not with a model.
func (b *Backend) background(job string) (shalom.Model, error) {
	if b.w.Background == nil {
		return nil, nil
	}
	st := b.st.get()
	p, own := st.Background.Each[job]
	if !own {
		p = st.Background.Model
	}
	if p.Model == OffModel {
		return nil, nil
	}
	return b.w.Background(p, st.Shalom)
}

// SetBackground picks the models for the small jobs.
func (b *Backend) SetBackground(m BackgroundModels) (Settings, error) {
	for job := range m.Each {
		if !slices.Contains(background.Jobs, job) {
			return b.st.get(), fmt.Errorf("no such job: %s", job)
		}
	}
	if m.Every < 0 || m.Every > 3600 {
		return b.st.get(), fmt.Errorf("every %d seconds: it can be up to an hour", m.Every)
	}
	if m.Follow != 0 && (m.Follow < 5 || m.Follow > 3600) {
		return b.st.get(), fmt.Errorf("every %d seconds: it can be from 5 seconds to an hour", m.Follow)
	}
	return b.st.update(func(s *Settings) { s.Background = m })
}

// judge has the background model read the last answers that nobody has judged yet, one after another, as often as the settings say.
func (b *Backend) judge(ctx context.Context, agents []AgentView) {
	type job struct {
		p  PaneRef
		at int64
	}
	var jobs []job
	b.mu.Lock()
	for _, a := range agents {
		for _, s := range a.Sessions {
			p := PaneRef{Target: a.Target, Namespace: a.Namespace, Agent: a.Name, Session: s.Name}
			age := time.Since(time.UnixMilli(s.answered))
			if s.answered == 0 || s.judged || s.Archived || s.Done || !stopped(s.State) || len(s.WaitsOn) > 0 || len(s.Helpers) > 0 || age < 3*time.Second || age > recently {
				continue
			}
			if v := b.verdicts[p.key()]; v.At != s.answered || !v.tried.IsZero() && time.Since(v.tried) > 5*time.Minute {
				jobs = append(jobs, job{p, s.answered})
			}
		}
	}
	b.mu.Unlock()
	if len(jobs) == 0 || !b.judging.CompareAndSwap(false, true) {
		return
	}
	if time.Since(b.round) < time.Duration(b.st.get().Background.Every)*time.Second {
		b.judging.Store(false)
		return
	}
	b.round = time.Now()
	go func() {
		defer b.judging.Store(false)
		for _, j := range jobs {
			if ctx.Err() != nil {
				return
			}
			c := b.Conversation(j.p)
			if c.Error != "" || !stopped(c.State) {
				continue
			}
			v := verdict{At: j.at, Waiting: background.Asks(c.Messages)}
			m, err := b.background(background.Waiting)
			if m != nil {
				mctx, cancel := context.WithTimeout(ctx, time.Minute)
				var waits string
				if waits, err = background.Waits(mctx, m, c.Messages); err == nil {
					v.Waiting = waits
				}
				cancel()
			}
			if err != nil { // the question it ended with has to do meanwhile
				v.tried = time.Now()
			}
			b.mu.Lock()
			b.verdicts[j.p.key()] = v
			b.mu.Unlock()
		}
		b.keepVerdicts()
		b.emit(EventAgents, b.agents(ctx))
	}()
}

func (b *Backend) keepVerdicts() {
	b.mu.Lock()
	keep := map[string]verdict{}
	for k, v := range b.verdicts {
		if time.Since(time.UnixMilli(v.At)) > 2*recently {
			delete(b.verdicts, k)
		} else if v.tried.IsZero() {
			keep[k] = v
		}
	}
	b.mu.Unlock()
	if f, err := json.Marshal(keep); err == nil && os.WriteFile(b.verdictsFile()+".tmp", f, 0o600) == nil {
		_ = os.Rename(b.verdictsFile()+".tmp", b.verdictsFile())
	}
}

// ---- reminders ----

type reminder struct {
	at    time.Time // the last one, or when there was nothing to say
	about string    // who that was about
	id    string    // its entry in the chat
}

// remind tells every so often what waits for the user, aloud, also outside a call. When they are not there it waits until they are.
func (b *Backend) remind(agents []AgentView) {
	every := time.Duration(b.st.get().Voice.Remind) * time.Minute
	text, about := b.waitingWords(agents, false)
	b.mu.Lock()
	defer b.mu.Unlock()
	if every <= 0 || text == "" {
		b.reminded.at = time.Now()
		return
	}
	onCall := b.voice != nil && b.voice.mode == "call"
	if time.Since(b.reminded.at) < every || b.speak != nil || b.voice != nil && !onCall || b.w.Elsewhere != nil && b.w.Elsewhere(onCall) {
		return
	}
	again := about == b.reminded.about
	b.reminded.at, b.reminded.about = time.Now(), about
	go func() {
		b.mu.Lock()
		id := b.reminded.id
		b.mu.Unlock()
		if again {
			text, _ = b.waitingWords(agents, true)
		} else { // the chat has each of them once
			e := b.entry("shalom", text, nil, nil)
			id = e.ID
			b.mu.Lock()
			b.reminded.id = id
			b.mu.Unlock()
			b.emit(EventChat, e)
		}
		if onCall {
			b.tell(id, text)
			return
		}
		b.loud.Lock() // after what is being read, not over it
		defer b.loud.Unlock()
		_ = b.ReadAloud(id, spoken(text))
	}()
}

// waitingWords says what waits for the user and what they haven't seen yet; short is for the second time.
func (b *Backend) waitingWords(agents []AgentView, short bool) (text, about string) {
	type one struct {
		name, what string
		at         int64
	}
	var waits, news []one
	var keys []string
	for _, a := range agents {
		for _, s := range a.Sessions {
			if s.Archived || s.Done || s.Snoozed > 0 || time.Since(time.UnixMilli(s.Active)) > recently {
				continue
			}
			p := PaneRef{Target: a.Target, Namespace: a.Namespace, Agent: a.Name, Session: s.Name}
			o := one{name: b.called(p), at: s.Active}
			if !a.Computer && len(a.Sessions) > 1 {
				o.name += ", " + s.Name
			}
			switch {
			case s.State == string(v1.SessionNeedsYou):
				o.what = session.Aloud(strings.TrimPrefix(s.Ask, signIn))
				waits = append(waits, o)
			case s.Waiting != "":
				o.what = s.Waiting
				waits = append(waits, o)
			case s.Unseen:
				news = append(news, o)
			default:
				continue
			}
			keys = append(keys, p.key()+fmt.Sprint(s.answered)+o.what)
		}
	}
	slices.Sort(keys)
	about = strings.Join(keys, "\n")
	latest := func(x, y one) int { return int(y.at/1000 - x.at/1000) }
	slices.SortStableFunc(waits, latest)
	slices.SortStableFunc(news, latest)
	names := func(l []one) string {
		var n []string
		for _, o := range l[:min(len(l), 3)] {
			n = append(n, o.name)
		}
		if more := len(l) - len(n); more > 0 {
			n = append(n, fmt.Sprintf("%d more", more))
		}
		if len(n) > 1 {
			n = append(n[:len(n)-2], n[len(n)-2]+" and "+n[len(n)-1])
		}
		return strings.Join(n, "; ")
	}
	var out []string
	switch {
	case len(waits) == 0:
	case short:
		out = append(out, "Still waiting for you: "+names(waits)+".")
	default:
		first := fmt.Sprintf("%d sessions are waiting for you.", len(waits))
		if len(waits) == 1 {
			first = "One session is waiting for you."
		}
		out = append(out, first)
		for _, o := range waits[:min(len(waits), 3)] {
			what := []rune(strings.Join(strings.Fields(o.what), " "))
			if len(what) > 140 {
				what = append(what[:140], '…')
			}
			out = append(out, o.name+": "+strings.TrimRight(string(what), ". ")+".")
		}
		if more := len(waits) - 3; more > 0 {
			out = append(out, fmt.Sprintf("And %d more.", more))
		}
	}
	if len(news) > 0 {
		out = append(out, "Finished, and you haven't seen it yet: "+names(news)+".")
	}
	return strings.ReplaceAll(strings.Join(out, " "), "?.", "?"), about
}

// setReminder is Shalom's set_reminder.
func (b *Backend) setReminder(minutes int) (string, error) {
	minutes = max(0, min(minutes, 24*60))
	s, err := b.voiceSetting(func(v *VoiceSettings) { v.Remind = minutes })
	if err != nil {
		return "", err
	}
	b.emit(EventSettings, s)
	switch minutes {
	case 0:
		return "I won't remind you anymore. Say so when you want it again.", nil
	case 1:
		return "I'll tell you every minute what is waiting for you.", nil
	}
	return fmt.Sprintf("I'll tell you every %d minutes what is waiting for you.", minutes), nil
}
