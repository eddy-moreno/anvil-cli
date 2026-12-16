// Package store keeps triage results and status overrides on disk.
// The file is JSON under the config directory and contains no secrets.
package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/eddy-moreno/anvil-cli/internal/config"
	"github.com/eddy-moreno/anvil-cli/internal/model"
)

// Record is the local overlay for one item.
type Record struct {
	Status         string    `json:"status,omitempty"`
	StatusOverride bool      `json:"status_override,omitempty"`
	SourceStatus   string    `json:"source_status,omitempty"`
	Priority       string    `json:"priority,omitempty"`
	Category       string    `json:"category,omitempty"`
	Reason         string    `json:"reason,omitempty"`
	TriagedAt      time.Time `json:"triaged_at,omitempty"`
}

// State is the whole file.
type State struct {
	Items map[string]Record `json:"items"`
}

const (
	dirtyStatus = 1
	dirtyTriage = 2
)

// Store is a JSON file guarded by a mutex and a lock file.
type Store struct {
	mu    sync.Mutex
	path  string
	state State
	dirty map[string]int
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
		if rec.SourceStatus != "" && it.SourceStatus != "" && rec.SourceStatus != string(it.SourceStatus) {
			// The source moved on after the override was saved.
		} else {
			it.Status = model.Status(rec.Status)
		}
	}
	if rec.Priority != "" {
		it.Priority = rec.Priority
	}
	if rec.Category != "" {
		it.Category = rec.Category
	}
}

// SetStatus records a local status override. source is the status the source
// reported when the override was saved.
func (s *Store) SetStatus(id string, st, source model.Status) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec := s.state.Items[id]
	rec.Status = string(st)
	rec.StatusOverride = true
	if source != "" {
		rec.SourceStatus = string(source)
	}
	s.state.Items[id] = rec
	s.mark(id, dirtyStatus)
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
	s.mark(id, dirtyTriage)
	return s.save()
}

func (s *Store) mark(id string, bit int) {
	if s.dirty == nil {
		s.dirty = map[string]int{}
	}
	s.dirty[id] |= bit
}

func (s *Store) save() error {
	unlock, err := lockPath(s.path + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	disk, err := readState(s.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if disk.Items == nil {
		disk.Items = map[string]Record{}
	}
	merged := State{Items: map[string]Record{}}
	for id, rec := range disk.Items {
		merged.Items[id] = rec
	}
	for id, bits := range s.dirty {
		base := merged.Items[id]
		ours := s.state.Items[id]
		if bits&dirtyStatus != 0 {
			base.Status = ours.Status
			base.StatusOverride = ours.StatusOverride
			base.SourceStatus = ours.SourceStatus
		}
		if bits&dirtyTriage != 0 {
			base.Priority = ours.Priority
			base.Category = ours.Category
			base.Reason = ours.Reason
			base.TriagedAt = ours.TriagedAt
		}
		merged.Items[id] = base
	}
	s.state = merged
	s.dirty = map[string]int{}
	b, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return atomicWrite(s.path, b)
}

func readState(path string) (State, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return State{}, err
	}
	if len(strings.TrimSpace(string(b))) == 0 {
		return State{Items: map[string]Record{}}, nil
	}
	var st State
	if err := json.Unmarshal(b, &st); err != nil {
		return State{}, err
	}
	if st.Items == nil {
		st.Items = map[string]Record{}
	}
	return st, nil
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
	err = renameIntoPlace(tmp, path)
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// renameIntoPlace puts data at path without deleting path first. A failed
// rename leaves the previous file where it was.
func renameIntoPlace(tmp, path string) error {
	var err error
	for i := 0; i < 5; i++ {
		err = renameFile(tmp, path)
		if err == nil {
			return nil
		}
		if i < 4 {
			time.Sleep(time.Duration(i+1) * 10 * time.Millisecond)
		}
	}
	if _, statErr := os.Stat(path); statErr != nil {
		return err
	}
	bak := path + ".bak"
	_ = os.Remove(bak)
	if err2 := renameFile(path, bak); err2 != nil {
		return err
	}
	if err2 := renameFile(tmp, path); err2 != nil {
		_ = renameFile(bak, path)
		return err2
	}
	_ = os.Remove(bak)
	return nil
}

var renameFile = os.Rename
