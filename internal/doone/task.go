// Package doone holds the domain model: tasks, sessions and the rules that
// move between them.
//
// The package computes session timing from timestamps. It never counts a timer
// down. A session records when it started and when it was paused, so the time
// that remains is a function of the current instant. This is what lets a
// session survive a closed browser tab, a sleeping machine or a second front
// end.
package doone

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"slices"
	"time"
)

// Errors the domain returns. Callers identify them with errors.Is.
var (
	ErrTaskNotFound     = errors.New("task not found")
	ErrNoActiveSession  = errors.New("no active session")
	ErrSessionActive    = errors.New("a session is already running")
	ErrSessionEnding    = errors.New("the session has ended")
	ErrInvalidLength    = errors.New("invalid session length")
	ErrInvalidOutcome   = errors.New("invalid session outcome")
	ErrEmptyText        = errors.New("task text is empty")
	ErrTaskDone         = errors.New("task is already done")
	ErrUnknownWorkspace = errors.New("unknown workspace")
)

// Lengths are the session lengths doone offers, in minutes.
var Lengths = []int{15, 30, 45}

// ValidLength reports whether m is one of the offered session lengths.
func ValidLength(m int) bool { return slices.Contains(Lengths, m) }

// A workspace is one flat list. It is not a tag, a project or a folder: a task
// belongs to exactly one workspace, workspaces do not nest, and only one is on
// screen at a time. The split exists because deciding what to do next is a
// different decision at your desk and at home, and one list holding both makes
// the pick screen twice as long as either decision needs.
//
// The set is fixed in code, exactly as Lengths is. Making it configurable later
// means touching the domain, the API and the interface together.
const (
	WorkspaceWork     = "work"
	WorkspacePersonal = "personal"
)

// Workspaces are the lists doone keeps, in the order the interface offers them.
// The first is the default, and it is where a store written before workspaces
// existed finds all of its tasks.
var Workspaces = []string{WorkspaceWork, WorkspacePersonal}

// DefaultWorkspace is the list doone opens on.
const DefaultWorkspace = WorkspaceWork

// ValidWorkspace reports whether w is one of the lists doone keeps.
func ValidWorkspace(w string) bool { return slices.Contains(Workspaces, w) }

// NewID returns a short random identifier. It is short enough to stay readable
// when someone opens the store file.
func NewID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand does not fail on the platforms doone runs on. If it
		// somehow does, a timestamp still gives a usable unique value.
		return hex.EncodeToString([]byte(time.Now().UTC().Format("150405.000000")))
	}
	return hex.EncodeToString(b[:])
}

// Task is one small item on the list.
type Task struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	// Workspace names the list this task sits on. It is never empty in a
	// loaded state, because Normalise fills it.
	Workspace string `json:"workspace"`
	// CarryCount counts how many sessions ended with this task carried over.
	// The interface shows a badge when it is above zero. The count itself
	// exists so doone can later notice a task that keeps coming back.
	CarryCount int        `json:"carry_count"`
	CreatedAt  time.Time  `json:"created_at"`
	DoneAt     *time.Time `json:"done_at,omitempty"`
}

// Done reports whether the task is complete.
func (t Task) Done() bool { return t.DoneAt != nil }

// Pause is one interval during which a session did not advance. An interval
// with no ResumedAt is still open.
type Pause struct {
	At        time.Time  `json:"at"`
	ResumedAt *time.Time `json:"resumed_at,omitempty"`
}

// Open reports whether the pause is still running.
func (p Pause) Open() bool { return p.ResumedAt == nil }

// Elapsed returns how long the pause has lasted as of now. An open pause keeps
// growing, which is why a paused session left alone overnight loses no time.
func (p Pause) Elapsed(now time.Time) time.Duration {
	if p.ResumedAt != nil {
		return p.ResumedAt.Sub(p.At)
	}
	d := now.Sub(p.At)
	if d < 0 {
		return 0
	}
	return d
}

// Outcome is how a session finished.
type Outcome string

const (
	OutcomeDone    Outcome = "done"
	OutcomeCarry   Outcome = "carry"
	OutcomeAbandon Outcome = "abandon"
	// OutcomeSwitch leaves the task untouched, exactly as OutcomeAbandon
	// does. The two stay distinct in the history so doone can later show how
	// often a session ends because attention moved elsewhere.
	OutcomeSwitch Outcome = "switch"
)

// ValidOutcome reports whether o is a recognised outcome.
func ValidOutcome(o Outcome) bool {
	switch o {
	case OutcomeDone, OutcomeCarry, OutcomeAbandon, OutcomeSwitch:
		return true
	}
	return false
}

// Session is one stretch of work on one task.
type Session struct {
	TaskID string `json:"task_id"`
	// Workspace records the list the session belonged to, rather than leaving
	// it to be looked up from the task. A task moved to the other list later
	// would otherwise carry every session it ever had across with it, and the
	// weekly review would report a week that never happened.
	Workspace string `json:"workspace"`
	// Minutes holds the session length rather than a time.Duration, because a
	// duration marshals to a nanosecond count and the store must stay readable.
	Minutes   int        `json:"minutes"`
	StartedAt time.Time  `json:"started_at"`
	Pauses    []Pause    `json:"pauses,omitempty"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
	Outcome   Outcome    `json:"outcome,omitempty"`
}

// Duration returns the session length.
func (s Session) Duration() time.Duration {
	return time.Duration(s.Minutes) * time.Minute
}

// Paused reports whether the session is paused right now.
func (s Session) Paused() bool {
	n := len(s.Pauses)
	return n > 0 && s.Pauses[n-1].Open()
}

// PausedTotal returns the total time the session has spent paused.
func (s Session) PausedTotal(now time.Time) time.Duration {
	var total time.Duration
	for _, p := range s.Pauses {
		total += p.Elapsed(now)
	}
	return total
}

// Elapsed returns the working time the session has accumulated.
func (s Session) Elapsed(now time.Time) time.Duration {
	e := now.Sub(s.StartedAt) - s.PausedTotal(now)
	if e < 0 {
		return 0
	}
	return e
}

// Remaining returns the working time left, and never goes below zero.
func (s Session) Remaining(now time.Time) time.Duration {
	r := s.Duration() - s.Elapsed(now)
	if r < 0 {
		return 0
	}
	return r
}

// Expired reports whether the session has run its length.
func (s Session) Expired(now time.Time) bool {
	return s.Remaining(now) <= 0
}
