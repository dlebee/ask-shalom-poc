// Package kevasostub is a stand-in session service: it serves the session routes from memory, on
// localhost in the agent, until the real one (session/service) is ready. It runs no program: a
// started session is "idle", text sent to it is echoed into its output.
package kevasostub

import (
	"encoding/json"
	"net/http"
	"os"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
)

type stub struct {
	mu       sync.Mutex
	sessions map[string]*entry
}

type entry struct {
	s     session.Session
	lines []string
}

// Handler serves the session routes.
func Handler() http.Handler {
	st := &stub{sessions: map[string]*entry{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+session.RouteHealth, func(w http.ResponseWriter, r *http.Request) {
		write(w, http.StatusOK, session.Health{OK: true, Program: os.Getenv("ASKSHALOM_PROGRAM"), Login: "unknown"})
	})
	mux.HandleFunc("GET "+session.RouteSessions, func(w http.ResponseWriter, r *http.Request) {
		write(w, http.StatusOK, st.list())
	})
	mux.HandleFunc("POST "+session.RouteSessions, func(w http.ResponseWriter, r *http.Request) {
		var req session.StartRequest
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Name == "" {
			write(w, http.StatusBadRequest, map[string]string{"error": "want {name, prompt}"})
			return
		}
		st.mu.Lock()
		defer st.mu.Unlock()
		if _, ok := st.sessions[req.Name]; ok {
			write(w, http.StatusConflict, map[string]string{"error": "session exists"})
			return
		}
		e := &entry{s: session.Session{Name: req.Name, State: "idle", Started: time.Now().UTC()}}
		if req.Prompt != "" {
			e.lines = append(e.lines, "> "+req.Prompt, "(stub) no program runs here yet")
		}
		st.sessions[req.Name] = e
		write(w, http.StatusCreated, e.s)
	})
	mux.HandleFunc("GET "+session.RouteSession, func(w http.ResponseWriter, r *http.Request) {
		st.with(w, r, func(e *entry) { write(w, http.StatusOK, e.s) })
	})
	mux.HandleFunc("DELETE "+session.RouteSession, func(w http.ResponseWriter, r *http.Request) {
		st.mu.Lock()
		delete(st.sessions, r.PathValue("name"))
		st.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST "+session.RouteSend, func(w http.ResponseWriter, r *http.Request) {
		var req session.SendRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		st.with(w, r, func(e *entry) {
			e.lines = append(e.lines, "> "+req.Text, "(stub) "+req.Text)
			w.WriteHeader(http.StatusNoContent)
		})
	})
	mux.HandleFunc("GET "+session.RouteOutput, func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("lines"))
		st.with(w, r, func(e *entry) {
			l := e.lines
			if n > 0 && len(l) > n {
				l = l[len(l)-n:]
			}
			write(w, http.StatusOK, session.Output{Lines: append([]string{}, l...)})
		})
	})
	mux.HandleFunc("POST "+session.RouteAnswer, func(w http.ResponseWriter, r *http.Request) {
		st.with(w, r, func(e *entry) {
			if e.s.State != "needs-you" {
				write(w, http.StatusConflict, map[string]string{"error": "nothing to answer"})
				return
			}
			e.s.State, e.s.Ask = "running", ""
			w.WriteHeader(http.StatusNoContent)
		})
	})
	mux.HandleFunc("GET "+session.RoutePanes, func(w http.ResponseWriter, r *http.Request) {
		var out []session.Pane
		for _, s := range st.list() {
			out = append(out, session.Pane{Name: s.Name, State: s.State, Title: s.Name})
		}
		write(w, http.StatusOK, out)
	})
	return mux
}

func (st *stub) list() []session.Session {
	st.mu.Lock()
	defer st.mu.Unlock()
	out := []session.Session{}
	for _, e := range st.sessions {
		out = append(out, e.s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (st *stub) with(w http.ResponseWriter, r *http.Request, f func(*entry)) {
	st.mu.Lock()
	defer st.mu.Unlock()
	e, ok := st.sessions[r.PathValue("name")]
	if !ok {
		write(w, http.StatusNotFound, map[string]string{"error": "no such session"})
		return
	}
	f(e)
}

func write(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
