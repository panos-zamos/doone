package doone

import (
	"fmt"
	"strings"
	"time"
)

// Version is the store schema version.
//
// Version 2 added workspaces. A version 1 file loads without a migration step:
// Normalise puts every task that names no workspace on the default list.
const Version = 2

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
//
// One state holds every workspace, and that is deliberate. The active session
// lives here, so one session at a time holds across all of the lists. Splitting
// the lists into separate files would give each of them a session of its own,
// and two sessions running at once is the failure doone exists to prevent.
type State struct {
	Version int `json:"version"`
	// Workspace is the list on screen. Tasks on the other lists stay in the
	// store and stay out of sight.
	Workspace string   `json:"workspace"`
	Tasks     []Task   `json:"tasks"`
	Active    *Session `json:"active_session,omitempty"`
	// History keeps every finished session, including its pause intervals.
	// Nothing reads it yet. It is recorded so questions about breaks, switches
	// and repeated carry-overs stay answerable without a store migration.
	History []Session `json:"history,omitempty"`
}

// NewState returns an empty store at the current schema version.
func NewState() *State {
	return &State{Version: Version, Workspace: DefaultWorkspace, Tasks: []Task{}}
}

// Normalise fills in what an older store left out. A file written before
// workspaces existed names none, so every task it holds goes on the default
// list and the user moves what belongs elsewhere.
//
// It also repairs a workspace nobody recognises, which is what a hand-edited
// store can produce. Dropping such a task would lose work, so it comes back to
// the default list where the user can see it.
func (s *State) Normalise() {
	if !ValidWorkspace(s.Workspace) {
		s.Workspace = DefaultWorkspace
	}
	for i := range s.Tasks {
		if !ValidWorkspace(s.Tasks[i].Workspace) {
			s.Tasks[i].Workspace = DefaultWorkspace
		}
	}
}

// SetWorkspace puts another list on screen.
//
// It refuses while a session runs. The list is not on screen then, so there is
// nothing to switch, and every way out of a session in doone is a deliberate
// act rather than a side effect of another one.
func (s *State) SetWorkspace(name string) error {
	if !ValidWorkspace(name) {
		return fmt.Errorf("%q: %w", name, ErrUnknownWorkspace)
	}
	if name == s.Workspace {
		return nil
	}
	if s.Active != nil {
		return ErrSessionActive
	}
	s.Workspace = name
	return nil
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

// OpenTasks returns the tasks that belong on the list now, oldest first. That
// is the open tasks of the workspace on screen. Completed tasks stay in the
// store but leave the list, and the other workspace is not on screen at all.
func (s *State) OpenTasks() []Task {
	return s.OpenTasksIn(s.Workspace)
}

// OpenTasksIn returns the open tasks of one workspace, oldest first. The pick
// screen never calls this for anything but the live list. It exists for the
// weekly review, which has to count every list to be honest about the total.
func (s *State) OpenTasksIn(workspace string) []Task {
	open := make([]Task, 0, len(s.Tasks))
	for _, t := range s.Tasks {
		if !t.Done() && t.Workspace == workspace {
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

// AddTask puts a task on a list. The caller supplies the id, so tests can be
// deterministic and the domain needs no source of randomness.
//
// An empty workspace means the list on screen. A caller that has never heard of
// workspaces — an older agent, a script written last month — therefore writes
// to the list the user is looking at, rather than dropping the task behind the
// curtain on a list they are not.
func (s *State) AddTask(id, text, workspace string, now time.Time) (*Task, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, ErrEmptyText
	}
	if workspace == "" {
		workspace = s.Workspace
	}
	if !ValidWorkspace(workspace) {
		return nil, fmt.Errorf("%q: %w", workspace, ErrUnknownWorkspace)
	}
	s.Tasks = append(s.Tasks, Task{ID: id, Text: text, Workspace: workspace, CreatedAt: now})
	return &s.Tasks[len(s.Tasks)-1], nil
}

// MoveTask puts a task on another list. It is how a task written on the wrong
// list, or inherited from a store that had only one, reaches the right one.
//
// The task of a running session cannot move. Start ties the live list to the
// task for a reason, and a move is the other way the two could come apart: the
// session would end on a list that no longer holds the task just worked on, and
// a carried task would appear to have vanished.
func (s *State) MoveTask(id, workspace string) error {
	if !ValidWorkspace(workspace) {
		return fmt.Errorf("%q: %w", workspace, ErrUnknownWorkspace)
	}
	t, err := s.Task(id)
	if err != nil {
		return err
	}
	if s.Active != nil && s.Active.TaskID == t.ID {
		return ErrSessionActive
	}
	t.Workspace = workspace
	return nil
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
	// The task decides the list, not the other way round. Through the interface
	// the two already agree, because you pick from the list you can see. It
	// matters for a caller that names a task on the other list: without this the
	// session would end back on a list that does not hold its own task.
	s.Workspace = t.Workspace
	s.Active = &Session{
		TaskID:    t.ID,
		Workspace: t.Workspace,
		Minutes:   minutes,
		StartedAt: now,
	}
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
