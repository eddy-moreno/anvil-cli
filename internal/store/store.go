// Package store keeps triage results and status overrides on disk.
// The file is JSON under the config directory and contains no secrets.
package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/eddy-moreno/anvil-cli/internal/config"
	"github.com/eddy-moreno/anvil-cli/internal/model"
)

// Record is the local overlay for one item.
type Record struct {
	Status         string    `json:"status,omitempty"`
	StatusOverride bool      `json:"status_override,omitempty"`
	Priority       string    `json:"priority,omitempty"`
	Category       string    `json:"category,omitempty"`
	Reason         string    `json:"reason,omitempty"`
	TriagedAt      time.Time `json:"triaged_at,omitempty"`
}

// State is the whole file.
type State struct {
	Items map[string]Record `json:"items"`
}

// Store is a JSON file guarded by a mutex.
type Store struct {
	mu    sync.Mutex
	path  string
	state State
}

// Open loads dir/state.json, creating the directory if needed.
func Open(dir string) (*Store, error) {
	if dir == "" {
		var err error
		dir, err = config.Dir()
		if err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{
		path:  filepath.Join(dir, "state.json"),
		state: State{Items: map[string]Record{}},
	}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if len(b) == 0 {
		return s, nil
	}
	if err := json.Unmarshal(b, &s.state); err != nil {
		return nil, err
	}
	if s.state.Items == nil {
		s.state.Items = map[string]Record{}
	}
	return s, nil
}

// Apply copies a saved override onto it.
func (s *Store) Apply(it *model.Item) {
	if s == nil || it == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.state.Items[it.ID]
	if !ok {
		return
	}
	if rec.StatusOverride && rec.Status != "" {
		it.Status = model.Status(rec.Status)
	}
	if rec.Priority != "" {
		it.Priority = rec.Priority
	}
	if rec.Category != "" {
		it.Category = rec.Category
	}
}

// SetStatus records a local status override.
func (s *Store) SetStatus(id string, st model.Status) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec := s.state.Items[id]
	rec.Status = string(st)
	rec.StatusOverride = true
	s.state.Items[id] = rec
	return s.save()
}

// SaveTriage records an accepted priority and category.
func (s *Store) SaveTriage(id string, sug model.Suggestion, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec := s.state.Items[id]
	rec.Priority = sug.Priority
	rec.Category = sug.Category
	rec.Reason = sug.Reason
	rec.TriagedAt = at.UTC()
	s.state.Items[id] = rec
	return s.save()
}

func (s *Store) save() error {
	if s.state.Items == nil {
		s.state.Items = map[string]Record{}
	}
	b, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return atomicWrite(s.path, b)
}

func atomicWrite(path string, data []byte) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".state-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		// Windows cannot replace an existing file with Rename.
		_ = os.Remove(path)
		if err2 := os.Rename(tmp, path); err2 != nil {
			os.Remove(tmp)
			return err2
		}
	}
	return nil
}
