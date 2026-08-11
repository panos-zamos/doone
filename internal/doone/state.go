package doone

import (
	"fmt"
	"strings"
	"time"
)

// Version is the store schema version.
const Version = 1

// Phase is what the interface shows. It has four values. The design also has
// "entering" and "leaving", but those exist only to drive a cross-fade and stay
// in the browser.
type Phase string

const (
	// PhasePick shows the list. It is a decision point.
	PhasePick Phase = "pick"
	// PhaseRunning shows one task and a running timer.
	PhaseRunning Phase = "running"
	// PhasePaused shows one task and a stopped timer.
	PhasePaused Phase = "paused"
	// PhaseEnding shows the choice between done and carry.
	PhaseEnding Phase = "ending"
)

// State is everything doone keeps.
type State struct {
	Version int      `json:"version"`
	Tasks   []Task   `json:"tasks"`
	Active  *Session `json:"active_session,omitempty"`
	// History keeps every finished session, including its pause intervals.
	// Nothing reads it yet. It is recorded so questions about breaks, switches
	// and repeated carry-overs stay answerable without a store migration.
	History []Session `json:"history,omitempty"`
}

// NewState returns an empty store at the current schema version.
func NewState() *State {
	return &State{Version: Version, Tasks: []Task{}}
}

// Phase reports which screen the state calls for.
func (s *State) Phase(now time.Time) Phase {
	switch {
	case s.Active == nil:
		return PhasePick
	case s.Active.Expired(now):
		return PhaseEnding
	case s.Active.Paused():
		return PhasePaused
	default:
		return PhaseRunning
	}
}

// OpenTasks returns the tasks that belong on the list, oldest first. Completed
// tasks stay in the store but leave the list.
func (s *State) OpenTasks() []Task {
	open := make([]Task, 0, len(s.Tasks))
	for _, t := range s.Tasks {
		if !t.Done() {
			open = append(open, t)
		}
	}
	return open
}

// Task returns the task with the given id.
func (s *State) Task(id string) (*Task, error) {
	for i := range s.Tasks {
		if s.Tasks[i].ID == id {
			return &s.Tasks[i], nil
		}
	}
	return nil, fmt.Errorf("task %q: %w", id, ErrTaskNotFound)
}

// AddTask puts a task on the list. The caller supplies the id, so tests can be
// deterministic and the domain needs no source of randomness.
func (s *State) AddTask(id, text string, now time.Time) (*Task, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, ErrEmptyText
	}
	s.Tasks = append(s.Tasks, Task{ID: id, Text: text, CreatedAt: now})
	return &s.Tasks[len(s.Tasks)-1], nil
}

// Start begins a session on one task. It refuses while another session runs,
// because running two at once is the failure mode doone exists to prevent.
func (s *State) Start(taskID string, minutes int, now time.Time) error {
	if s.Active != nil {
		return ErrSessionActive
	}
	if !ValidLength(minutes) {
		return fmt.Errorf("%d minutes: %w", minutes, ErrInvalidLength)
	}
	t, err := s.Task(taskID)
	if err != nil {
		return err
	}
	if t.Done() {
		return fmt.Errorf("task %q: %w", taskID, ErrTaskDone)
	}
	s.Active = &Session{TaskID: t.ID, Minutes: minutes, StartedAt: now}
	return nil
}

// SetPaused pauses or resumes the running session. It is idempotent: asking for
// the state the session is already in changes nothing and reports no error.
func (s *State) SetPaused(paused bool, now time.Time) error {
	if s.Active == nil {
		return ErrNoActiveSession
	}
	if s.Active.Expired(now) {
		return ErrSessionEnding
	}
	if paused == s.Active.Paused() {
		return nil
	}
	if paused {
		s.Active.Pauses = append(s.Active.Pauses, Pause{At: now})
		return nil
	}
	last := &s.Active.Pauses[len(s.Active.Pauses)-1]
	last.ResumedAt = &now
	return nil
}

// End closes the running session and applies the outcome to the task.
//
//	done    marks the task complete
//	carry   increments the carry count and leaves the task on the list
//	abandon leaves the task untouched
//	switch  leaves the task untouched, and is recorded separately from abandon
func (s *State) End(outcome Outcome, now time.Time) error {
	if s.Active == nil {
		return ErrNoActiveSession
	}
	if !ValidOutcome(outcome) {
		return fmt.Errorf("%q: %w", outcome, ErrInvalidOutcome)
	}

	// A session that ends while paused closes the open interval first, so the
	// recorded pause total reflects the time actually spent stopped.
	if s.Active.Paused() {
		last := &s.Active.Pauses[len(s.Active.Pauses)-1]
		last.ResumedAt = &now
	}

	if t, err := s.Task(s.Active.TaskID); err == nil {
		switch outcome {
		case OutcomeDone:
			t.DoneAt = &now
		case OutcomeCarry:
			t.CarryCount++
		}
	}
	// A missing task is not an error here. The session still ends, and
	// refusing to close it would strand the interface on the focus screen.

	done := *s.Active
	done.EndedAt = &now
	done.Outcome = outcome
	s.History = append(s.History, done)
	s.Active = nil
	return nil
}
