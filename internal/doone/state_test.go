package doone

import (
	"errors"
	"testing"
	"time"
)

func TestAddTask(t *testing.T) {
	tests := []struct {
		name    string
		text    string
		want    string
		wantErr error
	}{
		{name: "plain text", text: "Reply to Mira", want: "Reply to Mira"},
		{name: "surrounding space is trimmed", text: "  Reply to Mira \n", want: "Reply to Mira"},
		{name: "empty text is refused", text: "", wantErr: ErrEmptyText},
		{name: "space-only text is refused", text: "   ", wantErr: ErrEmptyText},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := NewState()
			got, err := s.AddTask("t1", tc.text, "", base)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				if len(s.Tasks) != 0 {
					t.Errorf("a refused task was still stored")
				}
				return
			}
			if err != nil {
				t.Fatalf("AddTask: %v", err)
			}
			if got.Text != tc.want {
				t.Errorf("Text = %q, want %q", got.Text, tc.want)
			}
		})
	}
}

func TestStart(t *testing.T) {
	tests := []struct {
		name    string
		build   func() *State
		taskID  string
		minutes int
		wantErr error
	}{
		{name: "fifteen minutes", build: withTask, taskID: "t1", minutes: 15},
		{name: "thirty minutes", build: withTask, taskID: "t1", minutes: 30},
		{name: "forty-five minutes", build: withTask, taskID: "t1", minutes: 45},
		{
			name: "an unknown length is refused", build: withTask,
			taskID: "t1", minutes: 25, wantErr: ErrInvalidLength,
		},
		{
			name: "an unknown task is refused", build: withTask,
			taskID: "nope", minutes: 15, wantErr: ErrTaskNotFound,
		},
		{
			name:   "a second session is refused while one runs",
			build:  started,
			taskID: "t1", minutes: 15, wantErr: ErrSessionActive,
		},
		{
			name: "a completed task cannot be started",
			build: func() *State {
				s := withTask()
				_ = s.Start("t1", 15, base)
				_ = s.End(OutcomeDone, at(time.Minute))
				return s
			},
			taskID: "t1", minutes: 15, wantErr: ErrTaskDone,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.build()
			err := s.Start(tc.taskID, tc.minutes, base)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Start: %v", err)
			}
			if s.Active == nil {
				t.Fatal("no active session after Start")
			}
			if s.Active.Minutes != tc.minutes {
				t.Errorf("Minutes = %d, want %d", s.Active.Minutes, tc.minutes)
			}
		})
	}
}

func withTask() *State {
	s := NewState()
	_, _ = s.AddTask("t1", "Write the pricing paragraphs", "", base)
	return s
}

func TestEndOutcomes(t *testing.T) {
	tests := []struct {
		name           string
		outcome        Outcome
		wantDone       bool
		wantCarryCount int
		wantOnList     bool
	}{
		{
			name:     "done marks the task complete and takes it off the list",
			outcome:  OutcomeDone,
			wantDone: true, wantOnList: false,
		},
		{
			name:           "carry increments the count and keeps the task on the list",
			outcome:        OutcomeCarry,
			wantCarryCount: 1, wantOnList: true,
		},
		{
			name:    "abandon leaves the task untouched",
			outcome: OutcomeAbandon, wantOnList: true,
		},
		{
			name:    "switch leaves the task untouched",
			outcome: OutcomeSwitch, wantOnList: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := started()
			end := at(10 * time.Minute)
			if err := s.End(tc.outcome, end); err != nil {
				t.Fatalf("End: %v", err)
			}

			if s.Active != nil {
				t.Error("session still active after End")
			}
			if got := s.Phase(end); got != PhasePick {
				t.Errorf("Phase = %q, want %q", got, PhasePick)
			}

			task, err := s.Task("t1")
			if err != nil {
				t.Fatalf("Task: %v", err)
			}
			if task.Done() != tc.wantDone {
				t.Errorf("Done = %v, want %v", task.Done(), tc.wantDone)
			}
			if task.CarryCount != tc.wantCarryCount {
				t.Errorf("CarryCount = %d, want %d", task.CarryCount, tc.wantCarryCount)
			}
			if onList := len(s.OpenTasks()) == 1; onList != tc.wantOnList {
				t.Errorf("on the list = %v, want %v", onList, tc.wantOnList)
			}

			// Every outcome is recorded, so abandon and switch stay tellable
			// apart later.
			if len(s.History) != 1 {
				t.Fatalf("history has %d sessions, want 1", len(s.History))
			}
			if got := s.History[0].Outcome; got != tc.outcome {
				t.Errorf("recorded outcome = %q, want %q", got, tc.outcome)
			}
			if s.History[0].EndedAt == nil || !s.History[0].EndedAt.Equal(end) {
				t.Errorf("EndedAt = %v, want %v", s.History[0].EndedAt, end)
			}
		})
	}
}

func TestEndRejections(t *testing.T) {
	tests := []struct {
		name    string
		build   func() *State
		outcome Outcome
		wantErr error
	}{
		{
			name:  "no session to end",
			build: NewState, outcome: OutcomeDone, wantErr: ErrNoActiveSession,
		},
		{
			name:  "an unrecognised outcome is refused",
			build: started, outcome: Outcome("maybe"), wantErr: ErrInvalidOutcome,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.build().End(tc.outcome, base)
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("err = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

// TestEndWhilePausedClosesTheInterval keeps the recorded pause total honest, so
// a later question about breaks has real data to work from.
func TestEndWhilePausedClosesTheInterval(t *testing.T) {
	s := started()
	if err := s.SetPaused(true, at(4*time.Minute)); err != nil {
		t.Fatalf("SetPaused: %v", err)
	}
	end := at(9 * time.Minute)
	if err := s.End(OutcomeAbandon, end); err != nil {
		t.Fatalf("End: %v", err)
	}

	rec := s.History[0]
	if rec.Paused() {
		t.Error("the recorded session still has an open pause")
	}
	if got := rec.PausedTotal(end); got != 5*time.Minute {
		t.Errorf("PausedTotal = %v, want 5m", got)
	}
}

// TestSetPausedRejections covers the two states where pausing makes no sense.
func TestSetPausedRejections(t *testing.T) {
	t.Run("no session to pause", func(t *testing.T) {
		if err := NewState().SetPaused(true, base); !errors.Is(err, ErrNoActiveSession) {
			t.Errorf("err = %v, want %v", err, ErrNoActiveSession)
		}
	})
	t.Run("an ended session cannot be paused", func(t *testing.T) {
		err := started().SetPaused(true, at(20*time.Minute))
		if !errors.Is(err, ErrSessionEnding) {
			t.Errorf("err = %v, want %v", err, ErrSessionEnding)
		}
	})
}

func TestOpenTasksKeepsOrder(t *testing.T) {
	s := NewState()
	for _, tt := range []struct{ id, text string }{
		{"t1", "first"}, {"t2", "second"}, {"t3", "third"},
	} {
		if _, err := s.AddTask(tt.id, tt.text, "", base); err != nil {
			t.Fatalf("AddTask %s: %v", tt.id, err)
		}
	}
	// Complete the middle one.
	if err := s.Start("t2", 15, base); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := s.End(OutcomeDone, at(time.Minute)); err != nil {
		t.Fatalf("End: %v", err)
	}

	open := s.OpenTasks()
	if len(open) != 2 {
		t.Fatalf("OpenTasks returned %d tasks, want 2", len(open))
	}
	if open[0].ID != "t1" || open[1].ID != "t3" {
		t.Errorf("OpenTasks = %q, %q; want t1, t3", open[0].ID, open[1].ID)
	}
}
