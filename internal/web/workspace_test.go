package web

import (
	"net/http"
	"strings"
	"testing"

	"github.com/panos-zamos/doone/internal/doone"
)

// addTaskTo puts one task on a named list and returns its id. It reads the id
// back from the store rather than the reply, because the reply carries only the
// list on screen and the task may have gone to the other one.
func addTaskTo(t *testing.T, s *Server, text, workspace string) string {
	t.Helper()
	code, _ := do(t, s, "POST", "/api/tasks",
		map[string]string{"text": text, "workspace": workspace})
	if code != http.StatusOK {
		t.Fatalf("add %q to %s: status %d", text, workspace, code)
	}
	state, err := s.store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	for i := len(state.Tasks) - 1; i >= 0; i-- {
		if state.Tasks[i].Text == text {
			return state.Tasks[i].ID
		}
	}
	t.Fatalf("add %q: the task is not in the store", text)
	return ""
}

// TestOneListAtATime is the feature. Work and personal never share a screen.
func TestOneListAtATime(t *testing.T) {
	s, _ := newTestServer(t)
	addTaskTo(t, s, "Cut slide 4 down to one sentence", doone.WorkspaceWork)
	addTaskTo(t, s, "Book the dentist", doone.WorkspacePersonal)

	code, view := do(t, s, "GET", "/api/state", nil)
	if code != http.StatusOK {
		t.Fatalf("state: status %d", code)
	}
	if view.Workspace != doone.WorkspaceWork {
		t.Errorf("Workspace = %q, want %q", view.Workspace, doone.WorkspaceWork)
	}
	if len(view.Tasks) != 1 || view.Tasks[0].Text != "Cut slide 4 down to one sentence" {
		t.Fatalf("the work list carried %+v", view.Tasks)
	}
	// Nothing about the other list travels — not its tasks, and not how many
	// of them there are.
	if raw := marshal(t, view); strings.Contains(raw, "Book the dentist") {
		t.Error("the work list payload mentions a personal task")
	}

	code, view = do(t, s, "POST", "/api/workspace",
		map[string]string{"workspace": doone.WorkspacePersonal})
	if code != http.StatusOK {
		t.Fatalf("switch: status %d", code)
	}
	if len(view.Tasks) != 1 || view.Tasks[0].Text != "Book the dentist" {
		t.Fatalf("the personal list carried %+v", view.Tasks)
	}
	if raw := marshal(t, view); strings.Contains(raw, "Cut slide 4") {
		t.Error("the personal list payload mentions a work task")
	}
}

// TestOneSessionAcrossBothLists is why the lists live in one store. Two store
// files would each hold a session, and doone exists to stop two at once.
func TestOneSessionAcrossBothLists(t *testing.T) {
	s, _ := newTestServer(t)
	work := addTaskTo(t, s, "Cut slide 4 down to one sentence", doone.WorkspaceWork)
	personal := addTaskTo(t, s, "Book the dentist", doone.WorkspacePersonal)

	if code, _ := do(t, s, "POST", "/api/session/start",
		map[string]any{"task_id": work, "minutes": 15}); code != http.StatusOK {
		t.Fatal("the work session did not start")
	}

	code, message := errorMessage(t, s, "POST", "/api/session/start",
		map[string]any{"task_id": personal, "minutes": 15})
	if code != http.StatusConflict {
		t.Errorf("status = %d, want %d — a personal task started a second session",
			code, http.StatusConflict)
	}
	if !strings.Contains(message, "already running") {
		t.Errorf("message = %q", message)
	}
}

// TestSwitchingListsIsRefusedDuringASession keeps every way out of a session a
// deliberate act.
func TestSwitchingListsIsRefusedDuringASession(t *testing.T) {
	s, _ := newTestServer(t)
	id := addTask(t, s, "Cut slide 4 down to one sentence")
	if code, _ := do(t, s, "POST", "/api/session/start",
		map[string]any{"task_id": id, "minutes": 15}); code != http.StatusOK {
		t.Fatal("the session did not start")
	}

	code, _ := errorMessage(t, s, "POST", "/api/workspace",
		map[string]string{"workspace": doone.WorkspacePersonal})
	if code != http.StatusConflict {
		t.Errorf("status = %d, want %d", code, http.StatusConflict)
	}

	// Moving the task out from under the session is the same divergence by
	// another route: the session would end on a list without its own task.
	code, _ = errorMessage(t, s, "POST", "/api/tasks/"+id+"/workspace",
		map[string]string{"workspace": doone.WorkspacePersonal})
	if code != http.StatusConflict {
		t.Errorf("moving the running task: status = %d, want %d", code, http.StatusConflict)
	}
}

func TestMoveTaskBetweenLists(t *testing.T) {
	s, _ := newTestServer(t)
	id := addTask(t, s, "Book the dentist")

	code, view := do(t, s, "POST", "/api/tasks/"+id+"/workspace",
		map[string]string{"workspace": doone.WorkspacePersonal})
	if code != http.StatusOK {
		t.Fatalf("move: status %d", code)
	}
	if len(view.Tasks) != 0 {
		t.Errorf("the moved task is still on the work list: %+v", view.Tasks)
	}

	if code, view = do(t, s, "POST", "/api/workspace",
		map[string]string{"workspace": doone.WorkspacePersonal}); code != http.StatusOK {
		t.Fatalf("switch: status %d", code)
	}
	if len(view.Tasks) != 1 || view.Tasks[0].Text != "Book the dentist" {
		t.Errorf("the moved task did not arrive: %+v", view.Tasks)
	}
}

// TestAddWithoutNamingAListUsesTheOneOnScreen covers the caller that has never
// heard of workspaces — an older agent, or a script written last month.
func TestAddWithoutNamingAListUsesTheOneOnScreen(t *testing.T) {
	s, _ := newTestServer(t)
	if code, _ := do(t, s, "POST", "/api/workspace",
		map[string]string{"workspace": doone.WorkspacePersonal}); code != http.StatusOK {
		t.Fatal("the switch failed")
	}

	code, view := do(t, s, "POST", "/api/tasks", map[string]string{"text": "Book the dentist"})
	if code != http.StatusOK {
		t.Fatalf("add: status %d", code)
	}
	if len(view.Tasks) != 1 {
		t.Fatalf("the task did not land where the user is looking: %+v", view.Tasks)
	}
}

func TestUnknownListIsRefused(t *testing.T) {
	tests := []struct {
		name string
		path string
		body any
	}{
		{
			name: "switching to one", path: "/api/workspace",
			body: map[string]string{"workspace": "garden"},
		},
		{
			name: "adding to one", path: "/api/tasks",
			body: map[string]string{"text": "Water the beds", "workspace": "garden"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := newTestServer(t)
			code, message := errorMessage(t, s, "POST", tc.path, tc.body)
			if code != http.StatusBadRequest {
				t.Errorf("status = %d, want %d", code, http.StatusBadRequest)
			}
			if !strings.Contains(message, "work or personal") {
				t.Errorf("message = %q, want it to name the lists doone keeps", message)
			}
		})
	}

	t.Run("moving a task to one", func(t *testing.T) {
		s, _ := newTestServer(t)
		id := addTask(t, s, "Water the beds")
		code, _ := errorMessage(t, s, "POST", "/api/tasks/"+id+"/workspace",
			map[string]string{"workspace": "garden"})
		if code != http.StatusBadRequest {
			t.Errorf("status = %d, want %d", code, http.StatusBadRequest)
		}
	})

	t.Run("moving a task that is not there", func(t *testing.T) {
		s, _ := newTestServer(t)
		code, _ := errorMessage(t, s, "POST", "/api/tasks/nope/workspace",
			map[string]string{"workspace": doone.WorkspacePersonal})
		if code != http.StatusNotFound {
			t.Errorf("status = %d, want %d", code, http.StatusNotFound)
		}
	})
}
