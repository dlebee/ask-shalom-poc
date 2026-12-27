package service

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
)

// PaneOutput is where session panes go: pushed to the Kevaso silo (Kevaso), or kept for
// GET /v1/panes (Kubernetes sidecar, local). Publish gets every session's pane on each poll.
type PaneOutput interface {
	Publish(ctx context.Context, panes []session.Pane) error
}

// Served keeps the latest panes; the HTTP handler serves them on /v1/panes.
type Served struct {
	mu    sync.Mutex
	panes []session.Pane
}

func (o *Served) Publish(_ context.Context, panes []session.Pane) error {
	o.mu.Lock()
	o.panes = panes
	o.mu.Unlock()
	return nil
}

// Kevaso pushes status panes to the silo's pane endpoint (Kevaso ADR 0014; E008, E009):
// at most 3 panes a push and 3 pushes a second for the whole silo (Kevaso allows 4), changed panes
// first, each pane refreshed every 20 s inside a 45 s TTL so a dead agent shows stale, a new
// connection every push (idle connections get EOF on OpenShell), gone sessions pushed once as done.
type Kevaso struct {
	BaseURL string // http://169.254.42.1, or https://10.66.0.1:15443 on OpenShell
	Token   string // KEVASO_TOKEN, sent on OpenShell
	Client  *http.Client

	mu      sync.Mutex
	sent    map[string]sentPane
	lastPut time.Time
}

type sentPane struct {
	key string
	at  time.Time
}

// NewKevasoFromEnv picks the endpoint the way E008/E009 did.
func NewKevasoFromEnv() *Kevaso {
	k := &Kevaso{BaseURL: "http://169.254.42.1", Token: os.Getenv("KEVASO_TOKEN")}
	if strings.HasPrefix(k.Token, "openshell:") {
		k.BaseURL = "https://10.66.0.1:15443"
	}
	if u := os.Getenv("ASK_SHALOM_KEVASO_URL"); u != "" {
		k.BaseURL = u
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DisableKeepAlives = true
	if os.Getenv("ASK_SHALOM_KEVASO_INSECURE") == "1" {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}
	k.Client = &http.Client{Timeout: 5 * time.Second, Transport: tr}
	return k
}

type kevasoPane struct {
	Pane    string `json:"pane"`
	Kind    string `json:"kind"`
	State   string `json:"state"`
	Title   string `json:"title,omitempty"`
	Message string `json:"message,omitempty"`
	TTL     string `json:"ttl"`
}

func (k *Kevaso) Publish(ctx context.Context, panes []session.Pane) error {
	k.mu.Lock()
	if k.sent == nil {
		k.sent = map[string]sentPane{}
	}
	if time.Since(k.lastPut) < 340*time.Millisecond {
		k.mu.Unlock()
		return nil
	}
	type due struct {
		p       kevasoPane
		key     string
		changed bool
	}
	var list []due
	live := map[string]bool{}
	for _, p := range panes {
		live[p.Name] = true
		key := p.State + "\x00" + p.Title + "\x00" + p.Message
		old, ok := k.sent[p.Name]
		if ok && old.key == key && time.Since(old.at) < 20*time.Second {
			continue
		}
		list = append(list, due{kevasoPane{p.Name, "status", p.State, p.Title, p.Message, "45s"}, key, !ok || old.key != key})
	}
	for name, old := range k.sent { // a stopped session: say so once, short TTL
		if !live[name] && old.key != "gone" {
			list = append(list, due{kevasoPane{name, "status", "done", name, "session stopped", "1m"}, "gone", true})
		}
	}
	k.mu.Unlock()
	if len(list) == 0 {
		return nil
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].changed && !list[j].changed })
	if len(list) > 3 {
		list = list[:3]
	}
	body := struct {
		Panes []kevasoPane `json:"panes"`
	}{}
	for _, d := range list {
		body.Panes = append(body.Panes, d.p)
	}
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, k.BaseURL+"/v1/panes", bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Kevaso-Local", "1")
	if k.Token != "" {
		req.Header.Set("Kevaso-Token", k.Token)
	}
	k.mu.Lock()
	k.lastPut = time.Now()
	k.mu.Unlock()
	resp, err := k.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("kevaso panes: %d %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	k.mu.Lock()
	for _, d := range list {
		if d.key == "gone" {
			k.sent[d.p.Pane] = sentPane{key: "gone", at: time.Now()}
		} else {
			k.sent[d.p.Pane] = sentPane{key: d.key, at: time.Now()}
		}
	}
	k.mu.Unlock()
	return nil
}
