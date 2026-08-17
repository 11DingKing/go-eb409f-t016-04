// Package store provides a concurrency-safe persistence layer for dispatch
// tasks, backed by an in-memory map with optional JSON file snapshots.
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"sync"
	"time"

	"microgrid-dispatch/internal/domain"
)

var (
	// ErrNotFound is returned when a task lookup misses.
	ErrNotFound = errors.New("task not found")
	// ErrConflict is returned when a task with the given ID already exists.
	ErrConflict = errors.New("task already exists")
)

// Store is a concurrency-safe in-memory task store with optional file
// persistence. It is safe for concurrent use by multiple goroutines.
type Store struct {
	mu    sync.RWMutex
	tasks map[string]domain.Task
	path  string
}

// New returns a store. If path is non-empty and a snapshot file exists, it is
// loaded into memory; subsequent calls to Snapshot persist the current state.
func New(path string) (*Store, error) {
	s := &Store{
		tasks: make(map[string]domain.Task),
		path:  path,
	}
	if path == "" {
		return s, nil
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) load() error {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read store %s: %w", s.path, err)
	}
	var tasks []domain.Task
	if err := json.Unmarshal(data, &tasks); err != nil {
		return fmt.Errorf("parse store %s: %w", s.path, err)
	}
	s.mu.Lock()
	for _, t := range tasks {
		s.tasks[t.ID] = t
	}
	s.mu.Unlock()
	return nil
}

// Snapshot atomically writes the current task set to the configured file. It
// is a no-op when no path was configured.
func (s *Store) Snapshot() error {
	if s.path == "" {
		return nil
	}
	s.mu.RLock()
	tasks := s.snapshotLocked()
	s.mu.RUnlock()
	data, err := json.MarshalIndent(tasks, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal store: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write store %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return fmt.Errorf("rename store %s: %w", s.path, err)
	}
	return nil
}

func (s *Store) snapshotLocked() []domain.Task {
	tasks := make([]domain.Task, 0, len(s.tasks))
	for _, t := range s.tasks {
		tasks = append(tasks, t)
	}
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].ID < tasks[j].ID })
	return tasks
}

// Create stores a new task. It returns ErrConflict if the ID already exists.
func (s *Store) Create(ctx context.Context, task domain.Task) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.tasks[task.ID]; ok {
		return ErrConflict
	}
	s.tasks[task.ID] = task
	return nil
}

// Get returns a copy of the task with the given ID.
func (s *Store) Get(ctx context.Context, id string) (domain.Task, error) {
	if err := ctx.Err(); err != nil {
		return domain.Task{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.tasks[id]
	if !ok {
		return domain.Task{}, ErrNotFound
	}
	return t, nil
}

// List returns all tasks ordered by ID.
func (s *Store) List(ctx context.Context) ([]domain.Task, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snapshotLocked(), nil
}

// ListByStatus returns tasks whose status is in the given set, ordered by ID.
func (s *Store) ListByStatus(ctx context.Context, statuses ...domain.TaskStatus) ([]domain.Task, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	wanted := make(map[domain.TaskStatus]struct{}, len(statuses))
	for _, st := range statuses {
		wanted[st] = struct{}{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	tasks := make([]domain.Task, 0)
	for _, t := range s.tasks {
		if _, ok := wanted[t.Status]; ok {
			tasks = append(tasks, t)
		}
	}
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].ID < tasks[j].ID })
	return tasks, nil
}

// Update replaces an existing task, returning ErrNotFound otherwise. It stamps
// UpdatedAt so callers do not need to.
func (s *Store) Update(ctx context.Context, task domain.Task) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.tasks[task.ID]; !ok {
		return ErrNotFound
	}
	task.UpdatedAt = time.Now().UTC()
	s.tasks[task.ID] = task
	return nil
}
