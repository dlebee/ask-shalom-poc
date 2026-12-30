package session

// Tokens are what a model read and wrote. The kinds don't overlap: added up, they are all there were.
type Tokens struct {
	Input   int64 `json:"input"`   // read for the first time, and not kept
	Output  int64 `json:"output"`  // written, thinking included
	Written int64 `json:"written"` // read for the first time, and kept in the model's cache
	Read    int64 `json:"read"`    // read again from that cache: the conversation so far, at each step
}

func (t *Tokens) Add(o Tokens) {
	t.Input, t.Output, t.Written, t.Read = t.Input+o.Input, t.Output+o.Output, t.Written+o.Written, t.Read+o.Read
}

func (t Tokens) All() int64 { return t.Input + t.Output + t.Written + t.Read }

// Used is what was done in some time.
type Used struct {
	Models   map[string]Tokens `json:"models,omitempty"`   // by the program's name for each
	Messages int               `json:"messages,omitempty"` // of the user
	Answers  int               `json:"answers,omitempty"`  // of a model: one for each step it takes, so many for one message
	Tools    map[string]int    `json:"tools,omitempty"`    // how often each was used
	Work     int64             `json:"work,omitempty"`     // ms at work; how that is known is for the program to say
}

func (u *Used) Add(o Used) {
	for m, t := range o.Models {
		u.Spend(m, t)
	}
	for n, c := range o.Tools {
		u.Use(n, c)
	}
	u.Messages, u.Answers, u.Work = u.Messages+o.Messages, u.Answers+o.Answers, u.Work+o.Work
}

func (u *Used) Spend(model string, t Tokens) {
	if u.Models == nil {
		u.Models = map[string]Tokens{}
	}
	t.Add(u.Models[model])
	u.Models[model] = t
}

func (u *Used) Use(tool string, times int) {
	if u.Tools == nil {
		u.Tools = map[string]int{}
	}
	u.Tools[tool] += times
}

// Tokens are those of all models.
func (u Used) Tokens() (t Tokens) {
	for _, m := range u.Models {
		t.Add(m)
	}
	return t
}

// Stats are the numbers of one session: never anything that was said in it.
type Stats struct {
	ID   string `json:"id"` // its program's
	Name string `json:"name"`
	// Listed: Name is that of a Session in the list, else what it was last called.
	Listed    bool   `json:"listed,omitempty"`
	Workspace string `json:"workspace"`
	Path      string `json:"path"`  // the folder's
	First     int64  `json:"first"` // ms
	Last      int64  `json:"last"`
	// Days are by date on this computer's clock, "2026-12-30". Those of its sub-agents are apart, and not in the others.
	Days       map[string]Used `json:"days"`
	HelperDays map[string]Used `json:"helperDays,omitempty"`
	Helpers    int             `json:"helpers,omitempty"` // how many sub-agents it had
}
