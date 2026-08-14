package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/panos-zamos/doone/internal/doone"
)

var base = time.Date(2026, 8, 11, 9, 0, 0, 0, time.UTC)

func tempStore(t *testing.T) *Store {
	t.Helper()
	return New(filepath.Join(t.TempDir(), "store.json"))
}

func TestLoadMissingFileIsAnEmptyStore(t *testing.T) {
	s := tempStore(t)
	state, err := s.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(state.Tasks) != 0 {
		t.Errorf("a fresh store has %d tasks, want 0", len(state.Tasks))
	}
	if state.Version != doone.Version {
		t.Errorf("Version = %d, want %d", state.Version, doone.Version)
	}
	if _, err := os.Stat(s.Path()); err == nil {
		t.Error("Load created the file; it must only read")
	}
}

func TestUpdateRoundTrip(t *testing.T) {
	s := tempStore(t)

	saved, err := s.Update(func(st *doone.State) error {
		if _, err := st.AddTask("t1", "Write the pricing paragraphs", "", base); err != nil {
			return err
		}
		return st.Start("t1", 30, base)
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if saved.Active == nil {
		t.Fatal("Update returned a state with no active session")
	}

	// Read it back through a second Store, so nothing is served from memory.
	reloaded, err := New(s.Path()).Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(reloaded.Tasks) != 1 || reloaded.Tasks[0].Text != "Write the pricing paragraphs" {
		t.Errorf("tasks did not survive the round trip: %+v", reloaded.Tasks)
	}
	if reloaded.Active == nil {
		t.Fatal("the active session did not survive the round trip")
	}
	if reloaded.Active.Minutes != 30 {
		t.Errorf("Minutes = %d, want 30", reloaded.Active.Minutes)
	}
	if !reloaded.Active.StartedAt.Equal(base) {
		t.Errorf("StartedAt = %v, want %v", reloaded.Active.StartedAt, base)
	}
}

// TestStoreStaysReadable guards the promise that a person can open the file and
// understand it. A time.Duration would have written 1800000000000 here.
func TestStoreStaysReadable(t *testing.T) {
	s := tempStore(t)
	if _, err := s.Update(func(st *doone.State) error {
		if _, err := st.AddTask("t1", "Reply to Mira", "", base); err != nil {
			return err
		}
		return st.Start("t1", 30, base)
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}

	data, err := os.ReadFile(s.Path())
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	text := string(data)

	for _, want := range []string{`"minutes": 30`, `"text": "Reply to Mira"`, "\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("the store does not contain %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "1800000000000") {
		t.Error("the session length was written as a nanosecond count")
	}
}

// TestLoadUpgradesAStoreWithoutWorkspaces covers the one file a user already
// has: a version 1 store, written before doone kept two lists. It must open
// without a migration step, and every task must still be reachable.
func TestLoadUpgradesAStoreWithoutWorkspaces(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.json")
	old := `{
	  "version": 1,
	  "tasks": [
	    {"id": "t1", "text": "Reply to Mira", "carry_count": 0, "created_at": "2026-08-11T09:00:00Z"},
	    {"id": "t2", "text": "Book the dentist", "carry_count": 2, "created_at": "2026-08-11T09:00:00Z"}
	  ]
	}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	state, err := New(path).Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if state.Version != doone.Version {
		t.Errorf("Version = %d, want %d", state.Version, doone.Version)
	}
	if state.Workspace != doone.DefaultWorkspace {
		t.Errorf("Workspace = %q, want %q", state.Workspace, doone.DefaultWorkspace)
	}
	if got := len(state.OpenTasks()); got != 2 {
		t.Errorf("%d of the old tasks are on the list, want 2", got)
	}
	// The rest of the task survived the upgrade untouched.
	if state.Tasks[1].CarryCount != 2 {
		t.Errorf("CarryCount = %d, want 2", state.Tasks[1].CarryCount)
	}
}

func TestUpdateLeavesTheStoreAloneWhenTheChangeFails(t *testing.T) {
	s := tempStore(t)
	if _, err := s.Update(func(st *doone.State) error {
		_, err := st.AddTask("t1", "keep me", "", base)
		return err
	}); err != nil {
		t.Fatalf("first Update: %v", err)
	}

	wantErr := errors.New("no")
	if _, err := s.Update(func(st *doone.State) error {
		st.Tasks = nil // a change that must not reach the disk
		return wantErr
	}); !errors.Is(err, wantErr) {
		t.Fatalf("err = %v, want %v", err, wantErr)
	}

	state, err := s.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(state.Tasks) != 1 {
		t.Errorf("the failed update was saved anyway: %+v", state.Tasks)
	}
}

func TestLoadRejections(t *testing.T) {
	tests := []struct {
		name    string
		content string
		wantErr error
		wantIn  string
	}{
		{
			name:    "a corrupt file names itself",
			content: "{ this is not json",
			wantIn:  "store.json",
		},
		{
			name:    "a newer schema is refused",
			content: `{"version": 99, "tasks": []}`,
			wantErr: ErrUnsupportedVersion,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "store.json")
			if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
				t.Fatalf("WriteFile: %v", err)
			}
			_, err := New(path).Load()
			if err == nil {
				t.Fatal("Load accepted the file")
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Errorf("err = %v, want %v", err, tc.wantErr)
			}
			if tc.wantIn != "" && !strings.Contains(err.Error(), tc.wantIn) {
				t.Errorf("err = %q, want it to mention %q", err, tc.wantIn)
			}
		})
	}
}

// TestUpdateIsSerialised checks the mutex actually orders concurrent writers.
// Run with -race to make it meaningful.
func TestUpdateIsSerialised(t *testing.T) {
	s := tempStore(t)
	const writers = 20

	var wg sync.WaitGroup
	wg.Add(writers)
	for range writers {
		go func() {
			defer wg.Done()
			_, _ = s.Update(func(st *doone.State) error {
				_, err := st.AddTask(doone.NewID(), "task", "", base)
				return err
			})
		}()
	}
	wg.Wait()

	state, err := s.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(state.Tasks) != writers {
		t.Errorf("stored %d tasks, want %d; a write was lost", len(state.Tasks), writers)
	}
}

func TestDefaultPath(t *testing.T) {
	t.Run("the environment variable wins", func(t *testing.T) {
		t.Setenv(EnvPath, "/tmp/somewhere/store.json")
		t.Setenv("XDG_DATA_HOME", "/tmp/xdg")
		got, err := DefaultPath()
		if err != nil {
			t.Fatalf("DefaultPath: %v", err)
		}
		if got != "/tmp/somewhere/store.json" {
			t.Errorf("DefaultPath = %q", got)
		}
	})

	t.Run("XDG_DATA_HOME comes next", func(t *testing.T) {
		t.Setenv(EnvPath, "")
		t.Setenv("XDG_DATA_HOME", "/tmp/xdg")
		got, err := DefaultPath()
		if err != nil {
			t.Fatalf("DefaultPath: %v", err)
		}
		if want := filepath.Join("/tmp/xdg", "doone", "store.json"); got != want {
			t.Errorf("DefaultPath = %q, want %q", got, want)
		}
	})

	t.Run("the home directory is the fallback", func(t *testing.T) {
		t.Setenv(EnvPath, "")
		t.Setenv("XDG_DATA_HOME", "")
		got, err := DefaultPath()
		if err != nil {
			t.Fatalf("DefaultPath: %v", err)
		}
		if !strings.HasSuffix(got, filepath.Join(".local", "share", "doone", "store.json")) {
			t.Errorf("DefaultPath = %q", got)
		}
	})
}
