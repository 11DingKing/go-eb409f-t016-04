package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"microgrid-dispatch/internal/domain"
)

func newTask(id string, status domain.TaskStatus) domain.Task {
	now := time.Now().UTC()
	return domain.Task{
		ID: id, Team: "team-1", Cabin: "cabin-A", PowerKW: 1,
		CreatedAt: now, Deadline: now.Add(time.Hour),
		Status: status, UpdatedAt: now,
	}
}

func TestStoreCreateGetList(t *testing.T) {
	s, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	task := newTask("t1", domain.StatusPending)
	if err := s.Create(ctx, task); err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := s.Get(ctx, "t1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Team != "team-1" {
		t.Errorf("unexpected task: %+v", got)
	}
	list, err := s.List(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("expected 1 task, got %d", len(list))
	}
}

func TestStoreCreateConflict(t *testing.T) {
	s, _ := New("")
	ctx := context.Background()
	task := newTask("dup", domain.StatusPending)
	if err := s.Create(ctx, task); err != nil {
		t.Fatal(err)
	}
	err := s.Create(ctx, task)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got %v", err)
	}
}

func TestStoreGetNotFound(t *testing.T) {
	s, _ := New("")
	_, err := s.Get(context.Background(), "missing")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestStoreUpdateNotFound(t *testing.T) {
	s, _ := New("")
	err := s.Update(context.Background(), newTask("missing", domain.StatusPending))
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestStoreUpdateStampsTime(t *testing.T) {
	s, _ := New("")
	ctx := context.Background()
	task := newTask("t", domain.StatusPending)
	task.UpdatedAt = time.Time{}
	_ = s.Create(ctx, task)
	got, _ := s.Get(ctx, "t")
	got.Status = domain.StatusCompleted
	before := time.Now().UTC()
	if err := s.Update(ctx, got); err != nil {
		t.Fatal(err)
	}
	updated, _ := s.Get(ctx, "t")
	if !updated.UpdatedAt.After(before.Add(-time.Second)) {
		t.Error("expected UpdatedAt to be refreshed by Update")
	}
	if updated.Status != domain.StatusCompleted {
		t.Errorf("expected completed, got %q", updated.Status)
	}
}

func TestStoreListByStatus(t *testing.T) {
	s, _ := New("")
	ctx := context.Background()
	_ = s.Create(ctx, newTask("a", domain.StatusPending))
	_ = s.Create(ctx, newTask("b", domain.StatusCompleted))
	_ = s.Create(ctx, newTask("c", domain.StatusPending))
	pending, err := s.ListByStatus(ctx, domain.StatusPending)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 2 {
		t.Fatalf("expected 2 pending, got %d", len(pending))
	}
	if pending[0].ID != "a" || pending[1].ID != "c" {
		t.Errorf("expected sorted ids a,c, got %s,%s", pending[0].ID, pending[1].ID)
	}
	multi, _ := s.ListByStatus(ctx, domain.StatusPending, domain.StatusCompleted)
	if len(multi) != 3 {
		t.Fatalf("expected 3 across statuses, got %d", len(multi))
	}
}

func TestStoreSnapshotRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "store.json")
	s1, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	_ = s1.Create(ctx, newTask("persist", domain.StatusDispatched))
	if err := s1.Snapshot(); err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("snapshot file not created: %v", err)
	}
	s2, err := New(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	got, err := s2.Get(ctx, "persist")
	if err != nil {
		t.Fatalf("get after reload: %v", err)
	}
	if got.Status != domain.StatusDispatched {
		t.Errorf("expected dispatched, got %q", got.Status)
	}
}
