// Package store keeps doone's state in one JSON file.
//
// Writes replace the file atomically, so an interrupted write never leaves a
// truncated store. All access goes through Update, which is the single seam
// where a cross-process file lock belongs once a second front end exists.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/panos-zamos/doone/internal/doone"
)

// EnvPath names the environment variable that overrides the store location.
const EnvPath = "DOONE_STORE"

// ErrUnsupportedVersion reports a store written by a later version of doone.
var ErrUnsupportedVersion = errors.New("unsupported store version")

// Store is a JSON file holding one State.
//
// A mutex is enough while the web server is the only writer, because every
// browser tab reaches the same process. Adding task commands to the CLI creates
// a second writer, and that is the moment to take an advisory lock on a sidecar
// file inside Update.
type Store struct {
	path string
	mu   sync.Mutex
}

// New returns a store backed by the file at path.
func New(path string) *Store { return &Store{path: path} }

// Path reports where the store lives.
func (s *Store) Path() string { return s.path }

// DefaultPath resolves the store location. DOONE_STORE wins, then
// XDG_DATA_HOME, then ~/.local/share.
func DefaultPath() (string, error) {
	if p := os.Getenv(EnvPath); p != "" {
		return p, nil
	}
	if dir := os.Getenv("XDG_DATA_HOME"); dir != "" {
		return filepath.Join(dir, "doone", "store.json"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find the home directory: %w", err)
	}
	return filepath.Join(home, ".local", "share", "doone", "store.json"), nil
}

// Load reads the state. A file that does not exist yet is an empty store, not
// an error, so the first run needs no setup step.
func (s *Store) Load() (*doone.State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

func (s *Store) load() (*doone.State, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return doone.NewState(), nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", s.path, err)
	}

	var state doone.State
	if err := json.Unmarshal(data, &state); err != nil {
		// Say where the file is. A corrupt store is something the user must
		// look at, so the message has to lead them to it.
		return nil, fmt.Errorf("parse %s: %w", s.path, err)
	}
	if state.Version > doone.Version {
		return nil, fmt.Errorf("%s is version %d, this doone reads %d: %w",
			s.path, state.Version, doone.Version, ErrUnsupportedVersion)
	}
	if state.Tasks == nil {
		state.Tasks = []doone.Task{}
	}
	// A store written before workspaces existed names none. Normalise puts its
	// tasks on the default list, which is why an older file needs no migration
	// step and no separate upgrade command.
	state.Normalise()
	state.Version = doone.Version
	return &state, nil
}

// Update applies fn to the state and saves the result. The state fn receives is
// the only copy in play, and it is written back only when fn returns nil.
//
// Update returns the saved state so callers can render it without a second
// read.
func (s *Store) Update(fn func(*doone.State) error) (*doone.State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return nil, err
	}
	if err := fn(state); err != nil {
		return nil, err
	}
	if err := s.save(state); err != nil {
		return nil, err
	}
	return state, nil
}

// save writes the state through a temporary file in the same directory, then
// renames it over the target. Rename within one directory is atomic, so a
// reader sees either the old file or the new one and never a partial write.
func (s *Store) save(state *doone.State) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}

	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode the store: %w", err)
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".store-*.json")
	if err != nil {
		return fmt.Errorf("create a temporary file in %s: %w", dir, err)
	}
	tmpName := tmp.Name()
	// Remove the temporary file on any path that does not reach the rename.
	defer func() { _ = os.Remove(tmpName) }()

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write %s: %w", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("flush %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close %s: %w", tmpName, err)
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		return fmt.Errorf("set permissions on %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("replace %s: %w", s.path, err)
	}
	return nil
}
