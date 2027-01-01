package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	librespot "github.com/devgianlu/go-librespot"

	"github.com/tenebraemiles/tenebraefy/internal/fsutil"
)

// fileStateStore persists the daemon state, including the stored login
// credentials, as JSON using atomic 0600 file replacement.
type fileStateStore struct {
	path string
}

func (s *fileStateStore) Load() (*librespot.AppState, error) {
	state := &librespot.AppState{}

	content, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return state, nil
	case err != nil:
		return nil, fmt.Errorf("reading state file: %w", err)
	}

	if err := json.Unmarshal(content, state); err != nil {
		return nil, fmt.Errorf("parsing state file: %w", err)
	}
	return state, nil
}

func (s *fileStateStore) Save(state *librespot.AppState) error {
	state.Lock()
	data, err := json.Marshal(state)
	state.Unlock()
	if err != nil {
		return fmt.Errorf("encoding state file: %w", err)
	}
	if err := fsutil.WriteFileAtomic(s.path, append(data, '\n')); err != nil {
		return fmt.Errorf("saving state file: %w", err)
	}
	return nil
}
