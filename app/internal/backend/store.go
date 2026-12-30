package backend

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target"
)

// Settings is everything the app keeps on this machine: which target contexts you picked, the
// theme, and how you talk to Shalom. Credentials stay in the kvo config / kubeconfig.
type Settings struct {
	Targets []target.Ref  `json:"targets"`
	Theme   string        `json:"theme"` // system, light, dark
	Voice   VoiceSettings `json:"voice"`
	// Shalom is the model picked for Shalom itself; empty: the default.
	Shalom session.ModelPick `json:"shalom"`
	// Ollama is where the local models run; empty: this Mac.
	Ollama string `json:"ollama,omitempty"`
	// Current is the session that Shalom takes "it" for: the one the user wrote to or asked about last, or picked since. Without a
	// session, they name one each time.
	Current *PaneRef `json:"current,omitempty"`
	// Archived are the sessions put away in this app only, by target/namespace/agent/session, and when (ms). One
	// that is used after that is shown again.
	Archived map[string]int64 `json:"archived,omitempty"`
	// Done are those the user is done with for now, the same way.
	Done map[string]int64 `json:"done,omitempty"`
	// Snoozed are those the user put off, and until when (ms). One stays in here until the user was told that it is back.
	Snoozed map[string]int64 `json:"snoozed,omitempty"`
	// Seen are those whose last answer the user has seen here, the same way. What was finished before SeenFrom doesn't count.
	Seen     map[string]int64 `json:"seen,omitempty"`
	SeenFrom int64            `json:"seenFrom,omitempty"`
	// Background are the models for what nobody waits for.
	Background BackgroundModels `json:"background"`
}

// BackgroundModels: Model is for all jobs of shalom/background, Each has the jobs with one of their own. An empty Model is the
// small one on this Mac, OffModel none.
type BackgroundModels struct {
	Model  session.ModelPick            `json:"model"`
	Each   map[string]session.ModelPick `json:"each,omitempty"`
	Every  int                          `json:"every"`  // seconds between two rounds of reading new answers; 0: as soon as there is one
	Follow int                          `json:"follow"` // seconds between two looks at how far those at work are; 0 is 30
}

const OffModel = "off"

type VoiceSettings struct {
	Engine     string  `json:"engine"` // who you are on a call with: gpt-live, else this Mac
	Wake       bool    `json:"wake"`   // GPT Live waits for "Shalom" when a call has gone quiet
	Quiet      int     `json:"quiet"`  // seconds of silence before GPT Live hangs up; 0 is a minute
	Word       bool    `json:"word"`   // a call on this Mac does nothing until it hears "Shalom"
	Awake      int     `json:"awake"`  // seconds of quiet until that is needed again; 0 is 20, less is every time
	PushToTalk bool    `json:"pushToTalk"`
	LiveCall   bool    `json:"liveCall"`
	ReadAloud  bool    `json:"readAloud"` // speak every answer, not only in a call
	OnlyMe     bool    `json:"onlyMe"`    // hear the learned voice alone
	Speaker    string  `json:"speaker"`   // who speaks: "" is the Mac's own voice
	Speed      float64 `json:"speed"`     // how fast: 1 is as it is, 0 the same
	Remind     int     `json:"remind"`    // minutes between telling what waits for you; 0: never
}

func defaultSettings() Settings {
	return Settings{
		Theme: "system",
		Voice: VoiceSettings{Engine: "local-parts", Wake: true, PushToTalk: true, LiveCall: true, Remind: 15},
	}
}

type store struct {
	mu   sync.Mutex
	path string
	s    Settings
}

func openStore(path string) (*store, error) {
	st := &store{path: path, s: defaultSettings()}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &st.s); err != nil {
		return nil, err
	}
	if st.s.Shalom.Model == "" { // where the choice was kept before
		var old struct{ Voice struct{ Model string } }
		if json.Unmarshal(b, &old) == nil {
			st.s.Shalom.Model = old.Voice.Model
		}
	}
	return st, nil
}

func (st *store) get() Settings {
	st.mu.Lock()
	defer st.mu.Unlock()
	s := st.s
	s.Targets = append([]target.Ref(nil), st.s.Targets...)
	return s
}

func (st *store) update(f func(*Settings)) (Settings, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	f(&st.s)
	if err := os.MkdirAll(filepath.Dir(st.path), 0o700); err != nil {
		return st.s, err
	}
	b, _ := json.MarshalIndent(st.s, "", "  ")
	tmp := st.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return st.s, err
	}
	return st.s, os.Rename(tmp, st.path)
}
