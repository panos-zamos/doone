package web

import (
	"time"

	"github.com/panos-zamos/doone/internal/doone"
)

// View is everything the browser is told. It is deliberately not the store.
//
// The list travels only in the pick phase. During a session the Tasks field is
// empty, so the focus screen cannot show the list, summarise it, or let the
// user glance at it — the data is simply not there. This is the one rule the
// whole application exists to keep, so it is enforced here, in the payload,
// rather than left to the browser to respect.
//
// The workspaces travel on the same terms. Which lists exist, and which one is
// live, is a pick-screen matter. A session is about one task, so the focus
// screen is told nothing about the lists it came from.
type View struct {
	Phase      string       `json:"phase"`
	Tasks      []TaskView   `json:"tasks"`
	Session    *SessionView `json:"session,omitempty"`
	Lengths    []int        `json:"lengths"`
	Workspace  string       `json:"workspace,omitempty"`
	Workspaces []string     `json:"workspaces,omitempty"`
}

// TaskView is one row of the list.
type TaskView struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Carried bool   `json:"carried"`
}

// SessionView is the running session. Times are milliseconds, because the
// browser works in milliseconds and the conversion belongs on one side only.
//
// RemainingMS is the server's answer at the instant of the reply. The browser
// anchors to it and recomputes the display from elapsed real time. It never
// counts the value down step by step, so a slow frame or a sleeping machine
// cannot make the two disagree.
type SessionView struct {
	TaskText    string `json:"task_text"`
	Minutes     int    `json:"minutes"`
	TotalMS     int64  `json:"total_ms"`
	ElapsedMS   int64  `json:"elapsed_ms"`
	RemainingMS int64  `json:"remaining_ms"`
	Paused      bool   `json:"paused"`
}

// newView renders the state for the browser.
func newView(s *doone.State, now time.Time) View {
	phase := s.Phase(now)
	v := View{
		Phase:   string(phase),
		Tasks:   []TaskView{},
		Lengths: doone.Lengths,
	}

	if phase == doone.PhasePick {
		v.Workspace = s.Workspace
		v.Workspaces = doone.Workspaces
		// How many tasks the other list holds does not travel either. A count
		// is not a list, but it is list pressure, and the pick screen carries
		// one decision. The weekly review is where both lists get counted.
		for _, t := range s.OpenTasks() {
			v.Tasks = append(v.Tasks, TaskView{
				ID:      t.ID,
				Text:    t.Text,
				Carried: t.CarryCount > 0,
			})
		}
		return v
	}

	// From here the state has a session, and the list stays behind.
	sess := s.Active
	text := ""
	if t, err := s.Task(sess.TaskID); err == nil {
		text = t.Text
	}
	v.Session = &SessionView{
		TaskText:    text,
		Minutes:     sess.Minutes,
		TotalMS:     sess.Duration().Milliseconds(),
		ElapsedMS:   sess.Elapsed(now).Milliseconds(),
		RemainingMS: sess.Remaining(now).Milliseconds(),
		Paused:      sess.Paused(),
	}
	return v
}
