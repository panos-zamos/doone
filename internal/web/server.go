// Package web serves the doone interface and its JSON API on the local
// machine.
package web

import (
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/panos-zamos/doone/internal/doone"
	"github.com/panos-zamos/doone/internal/store"
)

//go:embed assets
var assetsFS embed.FS

// Server answers requests against one store.
type Server struct {
	store *store.Store
	now   func() time.Time
	log   *slog.Logger
	mux   *http.ServeMux
}

// Option adjusts a Server.
type Option func(*Server)

// WithClock replaces the source of the current time. Tests use it to move the
// clock without waiting.
func WithClock(now func() time.Time) Option {
	return func(s *Server) { s.now = now }
}

// WithLogger replaces the logger.
func WithLogger(l *slog.Logger) Option {
	return func(s *Server) { s.log = l }
}

// New returns a Server backed by st.
func New(st *store.Store, opts ...Option) *Server {
	s := &Server{
		store: st,
		now:   time.Now,
		log:   slog.Default(),
		mux:   http.NewServeMux(),
	}
	for _, opt := range opts {
		opt(s)
	}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	static, err := fs.Sub(assetsFS, "assets")
	if err != nil {
		// The directory is embedded at build time, so this cannot fail in a
		// built binary.
		panic("web: embedded assets are missing: " + err.Error())
	}
	files := http.FileServerFS(static)

	s.mux.HandleFunc("GET /{$}", s.handleIndex(static))
	s.mux.Handle("GET /app.css", files)
	s.mux.Handle("GET /app.js", files)
	s.mux.Handle("GET /favicon.svg", files)
	// index.html names the SVG, so a browser that reads the link never asks for
	// this. One that asks anyway gets an empty answer rather than a 404 in the
	// log on every page load.
	s.mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("POST /api/tasks", s.handleAddTask)
	s.mux.HandleFunc("POST /api/tasks/{id}/workspace", s.handleMoveTask)
	s.mux.HandleFunc("POST /api/workspace", s.handleWorkspace)
	s.mux.HandleFunc("POST /api/session/start", s.handleStart)
	s.mux.HandleFunc("POST /api/session/pause", s.handlePause)
	s.mux.HandleFunc("POST /api/session/end", s.handleEnd)
}

func (s *Server) handleIndex(static fs.FS) http.HandlerFunc {
	page, err := fs.ReadFile(static, "index.html")
	if err != nil {
		panic("web: index.html is missing from the embedded assets")
	}
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		// The store changes underneath the page, so a cached shell would show
		// a session that has already ended.
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(page)
	}
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	state, err := s.store.Load()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.respond(w, r, state)
}

// handleAddTask puts a task on a list. Workspace is optional, and an empty one
// means the list on screen, so a caller written before workspaces existed keeps
// working and writes where the user is looking.
func (s *Server) handleAddTask(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text      string `json:"text"`
		Workspace string `json:"workspace"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	s.update(w, r, func(st *doone.State) error {
		_, err := st.AddTask(doone.NewID(), body.Text, body.Workspace, s.now())
		return err
	})
}

func (s *Server) handleMoveTask(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Workspace string `json:"workspace"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	id := r.PathValue("id")
	s.update(w, r, func(st *doone.State) error {
		return st.MoveTask(id, body.Workspace)
	})
}

func (s *Server) handleWorkspace(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Workspace string `json:"workspace"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	s.update(w, r, func(st *doone.State) error {
		return st.SetWorkspace(body.Workspace)
	})
}

func (s *Server) handleStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TaskID  string `json:"task_id"`
		Minutes int    `json:"minutes"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	s.update(w, r, func(st *doone.State) error {
		return st.Start(body.TaskID, body.Minutes, s.now())
	})
}

func (s *Server) handlePause(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Paused bool `json:"paused"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	s.update(w, r, func(st *doone.State) error {
		return st.SetPaused(body.Paused, s.now())
	})
}

func (s *Server) handleEnd(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Outcome doone.Outcome `json:"outcome"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	s.update(w, r, func(st *doone.State) error {
		return st.End(body.Outcome, s.now())
	})
}

// update applies a change and answers with the new view, so the browser never
// has to reconcile a partial update against what it already holds.
func (s *Server) update(w http.ResponseWriter, r *http.Request, fn func(*doone.State) error) {
	state, err := s.store.Update(fn)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.respond(w, r, state)
}

func (s *Server) respond(w http.ResponseWriter, r *http.Request, state *doone.State) {
	writeJSON(w, http.StatusOK, newView(state, s.now()))
}

func (s *Server) decode(w http.ResponseWriter, r *http.Request, into any) bool {
	defer r.Body.Close()
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		writeError(w, http.StatusBadRequest, "the request body could not be read")
		return false
	}
	return true
}

// fail turns a domain error into a status code. Internal error chains stop
// here: the client is told what it did wrong, never how the store is built.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, doone.ErrTaskNotFound):
		writeError(w, http.StatusNotFound, "that task is not on the list")

	case errors.Is(err, doone.ErrSessionActive):
		writeError(w, http.StatusConflict, "a session is already running")
	case errors.Is(err, doone.ErrNoActiveSession):
		writeError(w, http.StatusConflict, "no session is running")
	case errors.Is(err, doone.ErrSessionEnding):
		writeError(w, http.StatusConflict, "the session has ended")
	case errors.Is(err, doone.ErrTaskDone):
		writeError(w, http.StatusConflict, "that task is already done")

	case errors.Is(err, doone.ErrEmptyText):
		writeError(w, http.StatusBadRequest, "a task needs some text")
	case errors.Is(err, doone.ErrInvalidLength):
		writeError(w, http.StatusBadRequest, "a session is 15, 30 or 45 minutes")
	case errors.Is(err, doone.ErrInvalidOutcome):
		writeError(w, http.StatusBadRequest, "unknown outcome")
	case errors.Is(err, doone.ErrUnknownWorkspace):
		writeError(w, http.StatusBadRequest,
			"a workspace is "+strings.Join(doone.Workspaces, " or "))

	default:
		s.log.Error("request failed",
			"method", r.Method, "path", r.URL.Path, "error", err)
		writeError(w, http.StatusInternalServerError, "doone could not read or write its store")
	}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
