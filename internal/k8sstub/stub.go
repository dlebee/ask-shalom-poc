// Package k8sstub is a stand-in for the Ask Shalom sidecar until the real one (session/service)
// lands: it serves every session route with in-memory sessions and no program behind them, so the
// Kubernetes path (pod, port-forward, target) can be exercised end to end.
package k8sstub

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
)

type stub struct {
	program string
	mu      sync.Mutex
	order   []string
	byName  map[string]*stubSession
}

type stubSession struct {
	session.Session
	lines []string
}

// Handler serves the session routes for an agent running program.
func Handler(program string) http.Handler {
	s := &stub{program: program, byName: map[string]*stubSession{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+session.RouteHealth, s.health)
	mux.HandleFunc("GET "+session.RouteSessions, s.list)
	mux.HandleFunc("POST "+session.RouteSessions, s.start)
	mux.HandleFunc("GET "+session.RouteSession, s.get)
	mux.HandleFunc("DELETE "+session.RouteSession, s.stop)
	mux.HandleFunc("POST "+session.RouteSend, s.send)
	mux.HandleFunc("GET "+session.RouteOutput, s.output)
	mux.HandleFunc("POST "+session.RouteAnswer, s.answer)
	mux.HandleFunc("GET "+session.RoutePanes, s.panes)
	return mux
}

func (s *stub) health(w http.ResponseWriter, _ *http.Request) {
	reply(w, session.Health{OK: true, Program: s.program, Login: "unknown"})
}

func (s *stub) list(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []session.Session{}
	for _, n := range s.order {
		out = append(out, s.byName[n].Session)
	}
	reply(w, out)
}

func (s *stub) start(w http.ResponseWriter, r *http.Request) {
	var req session.StartRequest
	if json.NewDecoder(r.Body).Decode(&req) != nil || req.Name == "" {
		http.Error(w, "body must be {name, prompt}", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.byName[req.Name]; ok {
		http.Error(w, "session exists: "+req.Name, http.StatusConflict)
		return
	}
	ss := &stubSession{Session: session.Session{Name: req.Name, State: string(v1.SessionIdle), Started: time.Now().UTC()}}
	ss.lines = append(ss.lines, "[stub "+s.program+"] session "+req.Name+" started")
	if req.Prompt != "" {
		ss.lines = append(ss.lines, "> "+req.Prompt)
	}
	s.byName[req.Name] = ss
	s.order = append(s.order, req.Name)
	reply(w, ss.Session)
}

func (s *stub) get(w http.ResponseWriter, r *http.Request) {
	s.with(w, r, func(ss *stubSession) { reply(w, ss.Session) })
}

func (s *stub) stop(w http.ResponseWriter, r *http.Request) {
	s.with(w, r, func(ss *stubSession) {
		delete(s.byName, ss.Name)
		s.order = slices.DeleteFunc(s.order, func(n string) bool { return n == ss.Name })
		w.WriteHeader(http.StatusNoContent)
	})
}

func (s *stub) send(w http.ResponseWriter, r *http.Request) {
	var req session.SendRequest
	if json.NewDecoder(r.Body).Decode(&req) != nil {
		http.Error(w, "body must be {text}", http.StatusBadRequest)
		return
	}
	s.with(w, r, func(ss *stubSession) {
		ss.lines = append(ss.lines, "> "+req.Text, "[stub] got it")
		w.WriteHeader(http.StatusNoContent)
	})
}

func (s *stub) output(w http.ResponseWriter, r *http.Request) {
	n, _ := strconv.Atoi(r.URL.Query().Get("lines"))
	s.with(w, r, func(ss *stubSession) {
		lines := ss.lines
		if n > 0 && n < len(lines) {
			lines = lines[len(lines)-n:]
		}
		reply(w, session.Output{Lines: lines})
	})
}

func (s *stub) answer(w http.ResponseWriter, r *http.Request) {
	var req session.AnswerRequest
	if json.NewDecoder(r.Body).Decode(&req) != nil {
		http.Error(w, "body must be {approve}", http.StatusBadRequest)
		return
	}
	s.with(w, r, func(ss *stubSession) {
		ss.lines = append(ss.lines, "[stub] answer approve="+strconv.FormatBool(req.Approve))
		w.WriteHeader(http.StatusNoContent)
	})
}

func (s *stub) panes(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []session.Pane{}
	for _, n := range s.order {
		ss := s.byName[n]
		out = append(out, session.Pane{Name: ss.Name, State: ss.State, Title: ss.Title})
	}
	reply(w, out)
}

// with runs f on the session named in the path, under the lock; 404 if there is none.
func (s *stub) with(w http.ResponseWriter, r *http.Request, f func(*stubSession)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ss, ok := s.byName[r.PathValue("name")]
	if !ok {
		http.Error(w, "no session "+r.PathValue("name"), http.StatusNotFound)
		return
	}
	f(ss)
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
