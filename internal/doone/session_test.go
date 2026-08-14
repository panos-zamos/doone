package doone

import (
	"testing"
	"time"
)

// base is a fixed instant. Every test works in offsets from it, so no test
// needs a sleep and none depends on the wall clock.
var base = time.Date(2026, 8, 11, 9, 0, 0, 0, time.UTC)

func at(d time.Duration) time.Time { return base.Add(d) }

func ptr(t time.Time) *time.Time { return &t }

func TestSessionRemaining(t *testing.T) {
	tests := []struct {
		name    string
		session Session
		now     time.Duration
		want    time.Duration
	}{
		{
			name:    "fresh session has its full length",
			session: Session{Minutes: 15, StartedAt: base},
			now:     0,
			want:    15 * time.Minute,
		},
		{
			name:    "running session loses wall time",
			session: Session{Minutes: 15, StartedAt: base},
			now:     5 * time.Minute,
			want:    10 * time.Minute,
		},
		{
			name: "closed pause interval does not count against the session",
			session: Session{Minutes: 15, StartedAt: base, Pauses: []Pause{
				{At: at(2 * time.Minute), ResumedAt: ptr(at(6 * time.Minute))},
			}},
			now:  8 * time.Minute,
			want: 11 * time.Minute, // 8 minutes passed, 4 of them paused
		},
		{
			name: "an open pause keeps growing, so remaining time stands still",
			session: Session{Minutes: 15, StartedAt: base, Pauses: []Pause{
				{At: at(3 * time.Minute)},
			}},
			now:  90 * time.Minute, // paused and left overnight
			want: 12 * time.Minute,
		},
		{
			name: "several pauses accumulate",
			session: Session{Minutes: 30, StartedAt: base, Pauses: []Pause{
				{At: at(1 * time.Minute), ResumedAt: ptr(at(3 * time.Minute))},
				{At: at(5 * time.Minute), ResumedAt: ptr(at(10 * time.Minute))},
			}},
			now:  20 * time.Minute,
			want: 17 * time.Minute, // 20 passed, 7 paused, 13 worked
		},
		{
			name:    "remaining never goes below zero",
			session: Session{Minutes: 15, StartedAt: base},
			now:     3 * time.Hour,
			want:    0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.session.Remaining(at(tc.now))
			if got != tc.want {
				t.Errorf("Remaining = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestSessionSurvivesAClosedTab is the case the whole timing design exists for.
// The browser goes away for longer than the session lasts, and on return the
// state must be "ending", not a stale countdown.
func TestSessionSurvivesAClosedTab(t *testing.T) {
	s := NewState()
	if _, err := s.AddTask("t1", "Write the pricing paragraphs", "", base); err != nil {
		t.Fatalf("AddTask: %v", err)
	}
	if err := s.Start("t1", 15, base); err != nil {
		t.Fatalf("Start: %v", err)
	}

	if got := s.Phase(at(1 * time.Minute)); got != PhaseRunning {
		t.Fatalf("one minute in, phase = %q, want %q", got, PhaseRunning)
	}

	// The tab is closed here and reopened twenty minutes later.
	if got := s.Phase(at(20 * time.Minute)); got != PhaseEnding {
		t.Errorf("after twenty minutes, phase = %q, want %q", got, PhaseEnding)
	}
	if got := s.Active.Remaining(at(20 * time.Minute)); got != 0 {
		t.Errorf("Remaining = %v, want 0", got)
	}
}

// TestPausedSessionSurvivesAClosedTab is the mirror case. A paused session left
// alone must lose no time at all.
func TestPausedSessionSurvivesAClosedTab(t *testing.T) {
	s := NewState()
	if _, err := s.AddTask("t1", "Reply to Mira", "", base); err != nil {
		t.Fatalf("AddTask: %v", err)
	}
	if err := s.Start("t1", 15, base); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := s.SetPaused(true, at(5*time.Minute)); err != nil {
		t.Fatalf("SetPaused: %v", err)
	}

	// Twelve hours pass with the session paused.
	late := at(12 * time.Hour)
	if got := s.Phase(late); got != PhasePaused {
		t.Errorf("phase = %q, want %q", got, PhasePaused)
	}
	if got := s.Active.Remaining(late); got != 10*time.Minute {
		t.Errorf("Remaining = %v, want 10m", got)
	}

	// Resuming picks up exactly where it stopped.
	if err := s.SetPaused(false, late); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if got := s.Active.Remaining(late.Add(4 * time.Minute)); got != 6*time.Minute {
		t.Errorf("four minutes after resume, Remaining = %v, want 6m", got)
	}
}

func TestPhase(t *testing.T) {
	tests := []struct {
		name  string
		build func() *State
		now   time.Duration
		want  Phase
	}{
		{
			name:  "no session shows the list",
			build: func() *State { return NewState() },
			want:  PhasePick,
		},
		{
			name:  "a started session runs",
			build: started,
			now:   time.Minute,
			want:  PhaseRunning,
		},
		{
			name: "a paused session is paused",
			build: func() *State {
				s := started()
				_ = s.SetPaused(true, at(time.Minute))
				return s
			},
			now:  2 * time.Minute,
			want: PhasePaused,
		},
		{
			name:  "an expired session is ending",
			build: started,
			now:   16 * time.Minute,
			want:  PhaseEnding,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.build().Phase(at(tc.now)); got != tc.want {
				t.Errorf("Phase = %q, want %q", got, tc.want)
			}
		})
	}
}

// started returns a state with one task and a fifteen-minute session running.
func started() *State {
	s := NewState()
	_, _ = s.AddTask("t1", "Cut slide 4 down to one sentence", "", base)
	_ = s.Start("t1", 15, base)
	return s
}

func TestSetPausedIsIdempotent(t *testing.T) {
	s := started()
	if err := s.SetPaused(true, at(time.Minute)); err != nil {
		t.Fatalf("first pause: %v", err)
	}
	if err := s.SetPaused(true, at(2*time.Minute)); err != nil {
		t.Fatalf("second pause: %v", err)
	}
	if got := len(s.Active.Pauses); got != 1 {
		t.Errorf("pausing twice recorded %d intervals, want 1", got)
	}
	// Resuming twice must not close an interval that is not open.
	if err := s.SetPaused(false, at(3*time.Minute)); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if err := s.SetPaused(false, at(4*time.Minute)); err != nil {
		t.Fatalf("second resume: %v", err)
	}
	if got := len(s.Active.Pauses); got != 1 {
		t.Errorf("after two resumes there are %d intervals, want 1", got)
	}
	if got := *s.Active.Pauses[0].ResumedAt; !got.Equal(at(3 * time.Minute)) {
		t.Errorf("resumed at %v, want the first resume instant", got)
	}
}
