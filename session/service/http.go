package service

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/dlebee/ask-shalom-poc/session"
)

// Handler serves every route of session/api.go.
func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+session.RouteSessions, func(w http.ResponseWriter, r *http.Request) {
		ss, err := s.List(r.Context())
		reply(w, ss, err)
	})
	mux.HandleFunc("POST "+session.RouteSessions, func(w http.ResponseWriter, r *http.Request) {
		var req session.StartRequest
		if !decode(w, r, &req) {
			return
		}
		ss, err := s.Start(r.Context(), req)
		if err != nil {
			reply(w, nil, err)
			return
		}
		writeJSON(w, http.StatusCreated, ss)
	})
	mux.HandleFunc("GET "+session.RouteSession, func(w http.ResponseWriter, r *http.Request) {
		ss, err := s.Get(r.Context(), r.PathValue("name"))
		reply(w, ss, err)
	})
	mux.HandleFunc("DELETE "+session.RouteSession, func(w http.ResponseWriter, r *http.Request) {
		reply(w, nil, s.Stop(r.Context(), r.PathValue("name")))
	})
	mux.HandleFunc("POST "+session.RouteSend, func(w http.ResponseWriter, r *http.Request) {
		var req session.SendRequest
		if !decode(w, r, &req) {
			return
		}
		reply(w, nil, s.Send(r.Context(), r.PathValue("name"), req.Text))
	})
	mux.HandleFunc("GET "+session.RouteOutput, func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("lines"))
		out, err := s.Output(r.Context(), r.PathValue("name"), n)
		reply(w, out, err)
	})
	mux.HandleFunc("GET "+session.RouteChat, func(w http.ResponseWriter, r *http.Request) {
		c, err := s.Chat(r.Context(), r.PathValue("name"))
		reply(w, c, err)
	})
	mux.HandleFunc("POST "+session.RouteAnswer, func(w http.ResponseWriter, r *http.Request) {
		var req session.AnswerRequest
		if !decode(w, r, &req) {
			return
		}
		reply(w, nil, s.Answer(r.Context(), r.PathValue("name"), req.Approve))
	})
	mux.HandleFunc("GET "+session.RouteModels, func(w http.ResponseWriter, r *http.Request) {
		ms, err := s.Models(r.Context())
		reply(w, ms, err)
	})
	mux.HandleFunc("POST "+session.RouteModel, func(w http.ResponseWriter, r *http.Request) {
		var req session.ModelPick
		if !decode(w, r, &req) {
			return
		}
		reply(w, nil, s.SetModel(r.Context(), r.PathValue("name"), req))
	})
	mux.HandleFunc("GET "+session.RouteWorkspaces, func(w http.ResponseWriter, r *http.Request) {
		ws, err := s.Workspaces(r.Context())
		reply(w, ws, err)
	})
	mux.HandleFunc("POST "+session.RouteWorkspaces, func(w http.ResponseWriter, r *http.Request) {
		var req session.WorkspaceRequest
		if !decode(w, r, &req) {
			return
		}
		ws, err := s.AddWorkspace(r.Context(), req)
		if err != nil {
			reply(w, nil, err)
			return
		}
		writeJSON(w, http.StatusCreated, ws)
	})
	mux.HandleFunc("GET "+session.RoutePanes, func(w http.ResponseWriter, r *http.Request) {
		reply(w, s.Panes(), nil)
	})
	mux.HandleFunc("GET "+session.RouteStatus, s.ServeStatus)
	mux.HandleFunc("GET "+session.RouteHealth, func(w http.ResponseWriter, r *http.Request) {
		reply(w, s.Health(r.Context()), nil)
	})
	return mux
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad JSON: " + err.Error()})
		return false
	}
	return true
}

func reply(w http.ResponseWriter, v any, err error) {
	switch {
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrNoWorkspace):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
	case errors.Is(err, ErrExists), errors.Is(err, ErrWorkspaceExists):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
	case errors.Is(err, ErrBadName), errors.Is(err, ErrBadWorkspace):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
	case v == nil:
		w.WriteHeader(http.StatusNoContent)
	default:
		writeJSON(w, 0, v)
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	if code != 0 {
		w.WriteHeader(code)
	}
	_ = json.NewEncoder(w).Encode(v)
}

// ServeStatus answers RouteStatus: login state and session states from the last poll (no tmux call),
// for the status listener a controller reads.
func (s *Service) ServeStatus(w http.ResponseWriter, r *http.Request) {
	st := session.Status{Program: s.cfg.Program.Kind(), Login: s.Health(r.Context()).Login, Sessions: []session.BriefStatus{}}
	for _, p := range s.Panes() {
		st.Sessions = append(st.Sessions, session.BriefStatus{Name: p.Name, State: p.State})
	}
	writeJSON(w, 0, st)
}
