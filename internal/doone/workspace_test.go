package doone

import (
	"errors"
	"testing"
	"time"
)

// bothLists returns a state holding one task on each list, with work live.
func bothLists() *State {
	s := NewState()
	_, _ = s.AddTask("w1", "Cut slide 4 down to one sentence", WorkspaceWork, base)
	_, _ = s.AddTask("p1", "Book the dentist", WorkspacePersonal, base)
	return s
}

// TestOpenTasksShowOneListOnly is the point of the whole feature. The pick
// screen carries one decision, and the other list is not part of it.
func TestOpenTasksShowOneListOnly(t *testing.T) {
	s := bothLists()

	open := s.OpenTasks()
	if len(open) != 1 || open[0].ID != "w1" {
		t.Fatalf("the work list holds %+v, want only w1", open)
	}

	if err := s.SetWorkspace(WorkspacePersonal); err != nil {
		t.Fatalf("SetWorkspace: %v", err)
	}
	open = s.OpenTasks()
	if len(open) != 1 || open[0].ID != "p1" {
		t.Fatalf("the personal list holds %+v, want only p1", open)
	}

	// Nothing was thrown away to achieve that.
	if len(s.Tasks) != 2 {
		t.Errorf("the store holds %d tasks, want 2", len(s.Tasks))
	}
}

// TestOneSessionAcrossAllLists guards the reason workspaces are a field in one
// state rather than a second store file. Two stores would each carry a session
// of their own, and two sessions at once is the failure doone exists to stop.
func TestOneSessionAcrossAllLists(t *testing.T) {
	s := bothLists()
	if err := s.Start("w1", 15, base); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := s.Start("p1", 15, base); !errors.Is(err, ErrSessionActive) {
		t.Fatalf("a task on the other list started a second session: err = %v", err)
	}
}

func TestSetWorkspace(t *testing.T) {
	tests := []struct {
		name    string
		build   func() *State
		to      string
		wantErr error
		want    string
	}{
		{
			name: "switch to the other list", build: bothLists,
			to: WorkspacePersonal, want: WorkspacePersonal,
		},
		{
			name: "an unknown list is refused", build: bothLists,
			to: "garden", wantErr: ErrUnknownWorkspace, want: WorkspaceWork,
		},
		{
			name: "switching is refused while a session runs",
			build: func() *State {
				s := bothLists()
				_ = s.Start("w1", 15, base)
				return s
			},
			to: WorkspacePersonal, wantErr: ErrSessionActive, want: WorkspaceWork,
		},
		{
			// Asking for the list you are already on is not a switch, so a
			// running session is no reason to refuse it.
			name: "staying put during a session is not an error",
			build: func() *State {
				s := bothLists()
				_ = s.Start("w1", 15, base)
				return s
			},
			to: WorkspaceWork, want: WorkspaceWork,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.build()
			err := s.SetWorkspace(tc.to)
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr == nil && err != nil {
				t.Fatalf("SetWorkspace: %v", err)
			}
			if s.Workspace != tc.want {
				t.Errorf("Workspace = %q, want %q", s.Workspace, tc.want)
			}
		})
	}
}

func TestAddTaskChoosesAList(t *testing.T) {
	tests := []struct {
		name      string
		workspace string
		want      string
		wantErr   error
	}{
		{
			// This is what a caller written before workspaces existed sends.
			name:      "no list named means the list on screen",
			workspace: "", want: WorkspaceWork,
		},
		{name: "a named list is used", workspace: WorkspacePersonal, want: WorkspacePersonal},
		{name: "an unknown list is refused", workspace: "garden", wantErr: ErrUnknownWorkspace},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := NewState()
			got, err := s.AddTask("t1", "Reply to Mira", tc.workspace, base)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				if len(s.Tasks) != 0 {
					t.Error("a refused task was still stored")
				}
				return
			}
			if err != nil {
				t.Fatalf("AddTask: %v", err)
			}
			if got.Workspace != tc.want {
				t.Errorf("Workspace = %q, want %q", got.Workspace, tc.want)
			}
		})
	}
}

func TestMoveTask(t *testing.T) {
	tests := []struct {
		name  string
		id    string
		to    string
		start string // a session on this task runs before the move
		// skipLists turns off the list assertions, for the case where the move
		// is not the work-to-personal one they are written against.
		skipLists bool
		wantErr   error
	}{
		{name: "move to the other list", id: "w1", to: WorkspacePersonal},
		{name: "an unknown task is refused", id: "nope", to: WorkspacePersonal, wantErr: ErrTaskNotFound},
		{name: "an unknown list is refused", id: "w1", to: "garden", wantErr: ErrUnknownWorkspace},
		{
			// Moving it would end the session on a list without its own task.
			name: "the task of a running session cannot move",
			id:   "w1", to: WorkspacePersonal, start: "w1", wantErr: ErrSessionActive,
		},
		{
			// Another task moving is nobody's business but the list's.
			name: "another task can move while a session runs",
			id:   "p1", to: WorkspaceWork, start: "w1", skipLists: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := bothLists()
			if tc.start != "" {
				if err := s.Start(tc.start, 15, base); err != nil {
					t.Fatalf("Start: %v", err)
				}
			}
			err := s.MoveTask(tc.id, tc.to)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("MoveTask: %v", err)
			}
			if tc.skipLists {
				return
			}
			if len(s.OpenTasksIn(WorkspaceWork)) != 0 {
				t.Error("the moved task is still on the list it left")
			}
			if len(s.OpenTasksIn(WorkspacePersonal)) != 2 {
				t.Error("the moved task did not arrive on the other list")
			}
		})
	}
}

// TestStartFollowsTheTaskList keeps a session and its list together. Through
// the interface they already agree, because you pick from the list you see.
func TestStartFollowsTheTaskList(t *testing.T) {
	s := bothLists()
	if err := s.Start("p1", 15, base); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if s.Workspace != WorkspacePersonal {
		t.Errorf("Workspace = %q, want %q", s.Workspace, WorkspacePersonal)
	}
	if err := s.End(OutcomeCarry, at(20*time.Minute)); err != nil {
		t.Fatalf("End: %v", err)
	}
	open := s.OpenTasks()
	if len(open) != 1 || open[0].ID != "p1" {
		t.Errorf("the session ended on a list without its own task: %+v", open)
	}

	// The session keeps the list it was worked on, so moving the task later
	// cannot rewrite what a past week looked like.
	if got := s.History[0].Workspace; got != WorkspacePersonal {
		t.Errorf("the recorded session is on %q, want %q", got, WorkspacePersonal)
	}
	if err := s.MoveTask("p1", WorkspaceWork); err != nil {
		t.Fatalf("MoveTask: %v", err)
	}
	if got := s.History[0].Workspace; got != WorkspacePersonal {
		t.Errorf("moving the task moved its history to %q", got)
	}
}

// TestNormaliseRepairsAnOlderStore covers the upgrade from a store written
// before workspaces existed. Nothing is lost, and nothing needs a migration
// command.
func TestNormaliseRepairsAnOlderStore(t *testing.T) {
	s := &State{
		Version: 1,
		Tasks: []Task{
			{ID: "t1", Text: "Reply to Mira", CreatedAt: base},
			{ID: "t2", Text: "Book the dentist", Workspace: "garden", CreatedAt: base},
			{ID: "t3", Text: "Book the flights", Workspace: WorkspacePersonal, CreatedAt: base},
		},
	}
	s.Normalise()

	if s.Workspace != DefaultWorkspace {
		t.Errorf("Workspace = %q, want %q", s.Workspace, DefaultWorkspace)
	}
	want := map[string]string{
		"t1": DefaultWorkspace, // named nothing
		"t2": DefaultWorkspace, // named a list doone does not keep
		"t3": WorkspacePersonal,
	}
	for _, task := range s.Tasks {
		if got := task.Workspace; got != want[task.ID] {
			t.Errorf("%s is on %q, want %q", task.ID, got, want[task.ID])
		}
	}
}
