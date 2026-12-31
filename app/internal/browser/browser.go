// Package browser shows web pages inside the app's window, each in a web view of its own that lies over the app's. A page there
// is a stranger: its view knows nothing of the app. It has no way to call Go, none of the app's own addresses, no files, and
// cookies of its own that are gone when the app closes.
package browser

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"unsafe"
)

// State is how a page stands.
type State struct {
	ID      string `json:"id"`
	URL     string `json:"url"`
	Title   string `json:"title"`
	Loading bool   `json:"loading"`
	Back    bool   `json:"back"` // there is a page to go back to
	Forward bool   `json:"forward"`
	Error   string `json:"error,omitempty"`
}

// Place is where a page goes, in the measure of the app's own page, which is as large as Across and Down say.
type Place struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	Across float64 `json:"across"`
	Down   float64 `json:"down"`
}

// view is a native web view. All is called on the main thread.
type view interface {
	load(url string)
	do(what string)
	place(Place)
	hide()
	close()
}

type page struct {
	n     int
	v     view
	state State
}

// Browser is all pages of the app.
type Browser struct {
	window func() unsafe.Pointer // the app's, nil while there is none
	onMain func(func())
	tell   func(State)

	mu     sync.Mutex
	n      int
	pages  map[string]*page
	stores map[string]int // whose pages share cookies -> the number of their store
}

// ErrNone is for where there is no such window.
var ErrNone = errors.New("the browser is only there in the app's own window on a Mac")

// New is a browser in that window. onMain runs something on the main thread and waits for it; tell hears what changes.
func New(window func() unsafe.Pointer, onMain func(func()), tell func(State)) *Browser {
	return &Browser{window: window, onMain: onMain, tell: tell, pages: map[string]*page{}, stores: map[string]int{}}
}

// Open makes an empty page. Those of one owner share their cookies.
func (b *Browser) Open(owner string) (string, error) {
	if b.window == nil {
		return "", ErrNone
	}
	b.mu.Lock()
	b.n++
	n := b.n
	store, ok := b.stores[owner]
	if !ok {
		store = len(b.stores) + 1
		b.stores[owner] = store
	}
	b.mu.Unlock()
	p := &page{n: n, state: State{ID: fmt.Sprintf("page-%d", n)}}
	var err error
	b.onMain(func() { p.v, err = open(b.window(), n, store, b) })
	if err != nil {
		return "", err
	}
	b.mu.Lock()
	b.pages[p.state.ID] = p
	b.mu.Unlock()
	return p.state.ID, nil
}

// Renamed: an owner has another name now.
func (b *Browser) Renamed(from, to string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if n, ok := b.stores[from]; ok {
		b.stores[to] = n
		b.stores[from] = -len(b.stores) // whoever has the old name next gets none of its cookies
	}
}

func (b *Browser) get(id string) (*page, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if p := b.pages[id]; p != nil {
		return p, nil
	}
	return nil, errors.New("that page is gone")
}

// State is how a page stands now.
func (b *Browser) State(id string) (State, error) {
	p, err := b.get(id)
	if err != nil {
		return State{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return p.state, nil
}

// Go goes to what was typed as an address.
func (b *Browser) Go(id, typed string) error {
	p, err := b.get(id)
	if err != nil {
		return err
	}
	to, err := Address(typed)
	if err != nil {
		return err
	}
	b.onMain(func() { p.v.load(to) })
	return nil
}

// Do is back, forward, reload or stop.
func (b *Browser) Do(id, what string) error {
	p, err := b.get(id)
	if err != nil {
		return err
	}
	switch what {
	case "back", "forward", "reload", "stop":
		b.onMain(func() { p.v.do(what) })
		return nil
	}
	return fmt.Errorf("a page can't %q", what)
}

// Show puts a page there, and all others away.
func (b *Browser) Show(id string, at Place) error {
	p, err := b.get(id)
	if err != nil {
		return err
	}
	if at.Width < 1 || at.Height < 1 || at.Across < 1 || at.Down < 1 {
		b.Hide()
		return nil
	}
	b.put(p, at)
	return nil
}

// Hide puts all pages out of sight. They go on.
func (b *Browser) Hide() { b.put(nil, Place{}) }

func (b *Browser) put(p *page, at Place) {
	if b.window == nil {
		return
	}
	b.mu.Lock()
	var others []view
	for _, x := range b.pages {
		if x != p {
			others = append(others, x.v)
		}
	}
	b.mu.Unlock()
	if p == nil && len(others) == 0 {
		return
	}
	b.onMain(func() {
		for _, v := range others {
			v.hide()
		}
		if p != nil {
			p.v.place(at)
		}
	})
}

// Close ends a page.
func (b *Browser) Close(id string) {
	b.mu.Lock()
	p := b.pages[id]
	delete(b.pages, id)
	b.mu.Unlock()
	if p != nil {
		b.onMain(p.v.close)
	}
}

// heard is what a view says of its page.
func (b *Browser) heard(n int, change func(*State)) {
	b.mu.Lock()
	p := b.pages[fmt.Sprintf("page-%d", n)]
	if p == nil {
		b.mu.Unlock()
		return
	}
	had := p.state
	change(&p.state)
	now := p.state
	b.mu.Unlock()
	if now != had {
		b.tell(now)
	}
}

var (
	port   = regexp.MustCompile(`^:?\d{2,5}(/.*)?$`)
	scheme = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)
	named  = regexp.MustCompile(`^[^/?#]*:\d+([/?#]|$)`) // localhost:3000 is no scheme
)

// Address makes a full address of what was typed: "3000" is this computer's port, and one on this computer or its network
// has no https.
func Address(typed string) (string, error) {
	s := strings.TrimSpace(typed)
	bad := errors.New("that isn't a web address")
	if s == "" || len(s) > 8000 || strings.ContainsAny(s, " \t\n") {
		return "", bad
	}
	switch {
	case port.MatchString(s):
		s = "http://localhost:" + strings.TrimPrefix(s, ":")
	case strings.HasPrefix(s, "//"):
		s = "https:" + s
	case !scheme.MatchString(s) || named.MatchString(s):
		s = "https://" + s
		if u, err := url.Parse(s); err == nil && near(u.Hostname()) {
			u.Scheme = "http"
			s = u.String()
		}
	}
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" || u.Scheme != "http" && u.Scheme != "https" {
		return "", bad
	}
	if h := u.Hostname(); !near(h) && !strings.Contains(h, ".") {
		return "", bad
	}
	return u.String(), nil
}

func near(host string) bool {
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
	}
	return host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local")
}

// may says where a page may go by itself: on the web, and no further. Not to files, not to the app's own addresses, and not to
// other programs. Inside a page a part of it may also be made by the page itself.
func may(to string, part bool) bool {
	u, err := url.Parse(to)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return u.Host != ""
	case "about":
		return u.Opaque == "blank" || part && u.Opaque == "srcdoc"
	case "blob":
		return strings.HasPrefix(u.Opaque, "http://") || strings.HasPrefix(u.Opaque, "https://") || part && strings.HasPrefix(u.Opaque, "null/")
	case "data":
		return part
	}
	return false
}
