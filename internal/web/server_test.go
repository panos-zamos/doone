package web

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/panos-zamos/doone/internal/store"
)

var base = time.Date(2026, 8, 11, 9, 0, 0, 0, time.UTC)

// clock is a hand-wound clock. Tests move it instead of sleeping.
type clock struct {
	mu  sync.Mutex
	now time.Time
}

func newClock() *clock { return &clock{now: base} }

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func newTestServer(t *testing.T) (*Server, *clock) {
	t.Helper()
	c := newClock()
	st := store.New(filepath.Join(t.TempDir(), "store.json"))
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(st, WithClock(c.Now), WithLogger(quiet)), c
}

// do sends a request and returns the status and the decoded view.
func do(t *testing.T, s *Server, method, path string, body any) (int, View) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)

	var view View
	_ = json.Unmarshal(rec.Body.Bytes(), &view)
	return rec.Code, view
}

func errorMessage(t *testing.T, s *Server, method, path string, body any) (int, string) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)

	var payload struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &payload)
	return rec.Code, payload.Error
}

// addTask puts one task on the list and returns its id.
func addTask(t *testing.T, s *Server, text string) string {
	t.Helper()
	code, view := do(t, s, "POST", "/api/tasks", map[string]string{"text": text})
	if code != http.StatusOK {
		t.Fatalf("add %q: status %d", text, code)
	}
	if len(view.Tasks) == 0 {
		t.Fatalf("add %q: no tasks came back", text)
	}
	return view.Tasks[len(view.Tasks)-1].ID
}

// TestFocusNeverCarriesTheList is the test that matters most.
//
// The whole application exists to stop a list sitting beside a running timer.
// The server enforces that by not sending the list at all once a session
// starts, so no change in the browser can put it back.
func TestFocusNeverCarriesTheList(t *testing.T) {
	s, c := newTestServer(t)
	addTask(t, s, "Write the pricing paragraphs")
	addTask(t, s, "Reply to Mira with the revised dates")
	id := addTask(t, s, "Cut slide 4 down to one sentence")

	if code, _ := do(t, s, "POST", "/api/session/start",
		map[string]any{"task_id": id, "minutes": 15}); code != http.StatusOK {
		t.Fatalf("start: status %d", code)
	}

	phases := []struct {
		name    string
		advance time.Duration
		pause   *bool
	}{
		{name: "running", advance: time.Minute},
		{name: "paused", pause: boolPtr(true)},
		{name: "resumed", pause: boolPtr(false)},
		{name: "ending", advance: 20 * time.Minute},
	}

	for _, tc := range phases {
		t.Run(tc.name, func(t *testing.T) {
			c.Advance(tc.advance)
			if tc.pause != nil {
				code, _ := do(t, s, "POST", "/api/session/pause",
					map[string]any{"paused": *tc.pause})
				if code != http.StatusOK {
					t.Fatalf("pause: status %d", code)
				}
			}

			code, view := do(t, s, "GET", "/api/state", nil)
			if code != http.StatusOK {
				t.Fatalf("state: status %d", code)
			}
			if view.Phase == "pick" {
				t.Fatalf("phase fell back to pick")
			}
			if len(view.Tasks) != 0 {
				t.Errorf("the focus payload carried %d tasks; it must carry none",
					len(view.Tasks))
			}
			// Which lists exist, and which one is live, is a pick-screen
			// matter. A session is about one task and needs none of it.
			if view.Workspace != "" || len(view.Workspaces) != 0 {
				t.Errorf("the focus payload carried the lists: %q, %v",
					view.Workspace, view.Workspaces)
			}

			// Nothing that could be used to reconstruct or summarise the list
			// may travel either. Only the one task's own text is allowed.
			raw := marshal(t, view)
			for _, forbidden := range []string{
				"Write the pricing paragraphs",
				"Reply to Mira with the revised dates",
			} {
				if strings.Contains(raw, forbidden) {
					t.Errorf("the focus payload mentions another task: %q", forbidden)
				}
			}
			if !strings.Contains(raw, "Cut slide 4 down to one sentence") {
				t.Error("the focus payload is missing the active task")
			}
		})
	}
}

func boolPtr(b bool) *bool { return &b }

func marshal(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(raw)
}

func TestStateStartsEmpty(t *testing.T) {
	s, _ := newTestServer(t)
	code, view := do(t, s, "GET", "/api/state", nil)
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	if view.Phase != "pick" {
		t.Errorf("Phase = %q, want pick", view.Phase)
	}
	if len(view.Tasks) != 0 {
		t.Errorf("a fresh doone has %d tasks, want 0", len(view.Tasks))
	}
	if len(view.Lengths) != 3 {
		t.Errorf("Lengths = %v, want three choices", view.Lengths)
	}
}

// TestSessionLifecycle walks one session from the list and back again.
func TestSessionLifecycle(t *testing.T) {
	s, c := newTestServer(t)
	id := addTask(t, s, "Write the pricing paragraphs")

	code, view := do(t, s, "POST", "/api/session/start",
		map[string]any{"task_id": id, "minutes": 15})
	if code != http.StatusOK {
		t.Fatalf("start: status %d", code)
	}
	if view.Phase != "running" {
		t.Fatalf("Phase = %q, want running", view.Phase)
	}
	if view.Session.RemainingMS != (15 * time.Minute).Milliseconds() {
		t.Errorf("RemainingMS = %d, want a full fifteen minutes", view.Session.RemainingMS)
	}

	// Five minutes of work.
	c.Advance(5 * time.Minute)
	_, view = do(t, s, "GET", "/api/state", nil)
	if got, want := view.Session.RemainingMS, (10 * time.Minute).Milliseconds(); got != want {
		t.Errorf("RemainingMS = %d, want %d", got, want)
	}

	// Pause, then leave the machine alone for an hour.
	if code, _ := do(t, s, "POST", "/api/session/pause",
		map[string]any{"paused": true}); code != http.StatusOK {
		t.Fatalf("pause: status %d", code)
	}
	c.Advance(time.Hour)
	_, view = do(t, s, "GET", "/api/state", nil)
	if view.Phase != "paused" {
		t.Errorf("Phase = %q, want paused", view.Phase)
	}
	if got, want := view.Session.RemainingMS, (10 * time.Minute).Milliseconds(); got != want {
		t.Errorf("a paused hour cost %d ms; RemainingMS = %d, want %d",
			want-got, got, want)
	}

	// Resume and run past the end.
	if code, _ := do(t, s, "POST", "/api/session/pause",
		map[string]any{"paused": false}); code != http.StatusOK {
		t.Fatalf("resume: status %d", code)
	}
	c.Advance(11 * time.Minute)
	_, view = do(t, s, "GET", "/api/state", nil)
	if view.Phase != "ending" {
		t.Errorf("Phase = %q, want ending", view.Phase)
	}
	if view.Session.RemainingMS != 0 {
		t.Errorf("RemainingMS = %d, want 0", view.Session.RemainingMS)
	}

	// Carry it over and land back on the list.
	code, view = do(t, s, "POST", "/api/session/end", map[string]string{"outcome": "carry"})
	if code != http.StatusOK {
		t.Fatalf("end: status %d", code)
	}
	if view.Phase != "pick" {
		t.Errorf("Phase = %q, want pick", view.Phase)
	}
	if len(view.Tasks) != 1 || !view.Tasks[0].Carried {
		t.Errorf("the carried task is missing its badge: %+v", view.Tasks)
	}
}

func TestDoneLeavesTheList(t *testing.T) {
	s, c := newTestServer(t)
	id := addTask(t, s, "Reply to Mira")

	if code, _ := do(t, s, "POST", "/api/session/start",
		map[string]any{"task_id": id, "minutes": 30}); code != http.StatusOK {
		t.Fatal("start failed")
	}
	c.Advance(4 * time.Minute)

	code, view := do(t, s, "POST", "/api/session/end", map[string]string{"outcome": "done"})
	if code != http.StatusOK {
		t.Fatalf("end: status %d", code)
	}
	if len(view.Tasks) != 0 {
		t.Errorf("the completed task is still on the list: %+v", view.Tasks)
	}
}

func TestRejections(t *testing.T) {
	tests := []struct {
		name     string
		setup    func(*testing.T, *Server) // runs before the request
		path     string
		body     any
		want     int
		wantText string
	}{
		{
			name: "an empty task is refused",
			path: "/api/tasks", body: map[string]string{"text": "   "},
			want: http.StatusBadRequest, wantText: "text",
		},
		{
			name: "an unknown task cannot be started",
			path: "/api/session/start",
			body: map[string]any{"task_id": "nope", "minutes": 15},
			want: http.StatusNotFound,
		},
		{
			name: "an unoffered length is refused",
			setup: func(t *testing.T, s *Server) {
				addTask(t, s, "a task")
			},
			path: "/api/session/start",
			body: map[string]any{"task_id": "", "minutes": 25},
			want: http.StatusBadRequest, wantText: "15, 30 or 45",
		},
		{
			name: "pausing without a session is refused",
			path: "/api/session/pause", body: map[string]any{"paused": true},
			want: http.StatusConflict,
		},
		{
			name: "ending without a session is refused",
			path: "/api/session/end", body: map[string]string{"outcome": "done"},
			want: http.StatusConflict,
		},
		{
			name: "an unknown outcome is refused",
			setup: func(t *testing.T, s *Server) {
				id := addTask(t, s, "a task")
				do(t, s, "POST", "/api/session/start",
					map[string]any{"task_id": id, "minutes": 15})
			},
			path: "/api/session/end", body: map[string]string{"outcome": "maybe"},
			want: http.StatusBadRequest,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := newTestServer(t)
			if tc.setup != nil {
				tc.setup(t, s)
			}
			code, message := errorMessage(t, s, "POST", tc.path, tc.body)
			if code != tc.want {
				t.Errorf("status = %d, want %d (message %q)", code, tc.want, message)
			}
			if tc.wantText != "" && !strings.Contains(message, tc.wantText) {
				t.Errorf("message = %q, want it to mention %q", message, tc.wantText)
			}
		})
	}
}

// TestSecondSessionIsRefused guards the rule doone is built on: one task at a
// time, never two.
func TestSecondSessionIsRefused(t *testing.T) {
	s, _ := newTestServer(t)
	first := addTask(t, s, "Write the pricing paragraphs")
	second := addTask(t, s, "Reply to Mira")

	if code, _ := do(t, s, "POST", "/api/session/start",
		map[string]any{"task_id": first, "minutes": 15}); code != http.StatusOK {
		t.Fatal("the first session did not start")
	}

	code, message := errorMessage(t, s, "POST", "/api/session/start",
		map[string]any{"task_id": second, "minutes": 15})
	if code != http.StatusConflict {
		t.Errorf("status = %d, want %d", code, http.StatusConflict)
	}
	if !strings.Contains(message, "already running") {
		t.Errorf("message = %q", message)
	}
}

func TestErrorsDoNotLeakInternals(t *testing.T) {
	s, _ := newTestServer(t)
	_, message := errorMessage(t, s, "POST", "/api/session/start",
		map[string]any{"task_id": "nope", "minutes": 15})

	for _, leak := range []string{"store.json", "doone.Err", "/home/", "*doone."} {
		if strings.Contains(message, leak) {
			t.Errorf("the client was told %q, which leaks internals: %q", leak, message)
		}
	}
}

func TestPageAndAssetsAreServed(t *testing.T) {
	s, _ := newTestServer(t)
	tests := []struct {
		path     string
		wantType string
		wantIn   string
	}{
		{path: "/", wantType: "text/html", wantIn: "<title>doone</title>"},
		{path: "/app.css", wantType: "text/css", wantIn: "--accent"},
		{path: "/app.js", wantType: "javascript", wantIn: "remainingNow"},
	}

	for _, tc := range tests {
		t.Run(tc.path, func(t *testing.T) {
			req := httptest.NewRequest("GET", tc.path, nil)
			rec := httptest.NewRecorder()
			s.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d", rec.Code)
			}
			if got := rec.Header().Get("Content-Type"); !strings.Contains(got, tc.wantType) {
				t.Errorf("Content-Type = %q, want it to contain %q", got, tc.wantType)
			}
			if !strings.Contains(rec.Body.String(), tc.wantIn) {
				t.Errorf("the body does not contain %q", tc.wantIn)
			}
		})
	}
}

// TestPageCarriesNoTasks confirms the served page is an empty shell. Everything
// on screen arrives later, through the API, which is what lets the focus screen
// be genuinely list-free.
func TestPageCarriesNoTasks(t *testing.T) {
	s, _ := newTestServer(t)
	addTask(t, s, "Write the pricing paragraphs")

	req := httptest.NewRequest("GET", "/", nil)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)

	if strings.Contains(rec.Body.String(), "Write the pricing paragraphs") {
		t.Error("the page was served with a task baked into it")
	}
}
