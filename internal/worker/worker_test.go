package worker

import (
	"context"
	"errors"
	"testing"
	"time"

	"microgrid-dispatch/internal/domain"
	"microgrid-dispatch/internal/store"
)

func mustStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.New("")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func seed(t *testing.T, s *store.Store, id string, status domain.TaskStatus, deadline time.Time, attempts int) {
	t.Helper()
	now := time.Now().UTC()
	task := domain.Task{
		ID: id, Team: "team-1", Cabin: "cabin-A", PowerKW: 1,
		CreatedAt: now, Deadline: deadline, Status: status,
		Attempts: attempts, UpdatedAt: now,
	}
	if err := s.Create(context.Background(), task); err != nil {
		t.Fatal(err)
	}
}

func TestScanOverdueMarksPastDeadline(t *testing.T) {
	s := mustStore(t)
	seed(t, s, "old", domain.StatusPending, time.Now().UTC().Add(-2*time.Hour), 0)
	seed(t, s, "future", domain.StatusPending, time.Now().UTC().Add(time.Hour), 0)
	w := New(Config{OverdueThresholdSec: 0, OverdueScanSec: 1}, s, nil)
	n, err := w.ScanOverdue(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("expected 1 overdue, got %d", n)
	}
	got, _ := s.Get(context.Background(), "old")
	if got.Status != domain.StatusOverdue {
		t.Errorf("expected overdue, got %q", got.Status)
	}
}

func TestScanOverdueRespectsGrace(t *testing.T) {
	s := mustStore(t)
	// Deadline 1 minute ago; grace period is 1 hour -> not yet overdue.
	seed(t, s, "grace", domain.StatusPending, time.Now().UTC().Add(-time.Minute), 0)
	w := New(Config{OverdueThresholdSec: 3600, OverdueScanSec: 1}, s, nil)
	n, err := w.ScanOverdue(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("expected 0 overdue within grace, got %d", n)
	}
}

func TestDispatchPendingCompletesOnSuccess(t *testing.T) {
	s := mustStore(t)
	seed(t, s, "p1", domain.StatusPending, time.Now().UTC().Add(time.Hour), 0)
	dispatched := 0
	w := New(Config{RetryMaxAttempts: 3, RetryIntervalSec: 1}, s, func(ctx context.Context, _ domain.Task) error {
		dispatched++
		return nil
	})
	if err := w.DispatchPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	if dispatched != 1 {
		t.Fatalf("expected 1 dispatch, got %d", dispatched)
	}
	got, _ := s.Get(context.Background(), "p1")
	if got.Status != domain.StatusCompleted {
		t.Errorf("expected completed, got %q", got.Status)
	}
	if got.Attempts != 1 {
		t.Errorf("expected 1 attempt, got %d", got.Attempts)
	}
}

func TestDispatchPendingFailsAndMarksFailed(t *testing.T) {
	s := mustStore(t)
	seed(t, s, "p2", domain.StatusPending, time.Now().UTC().Add(time.Hour), 0)
	w := New(Config{RetryMaxAttempts: 3, RetryIntervalSec: 1}, s, func(context.Context, domain.Task) error {
		return errors.New("boom")
	})
	if err := w.DispatchPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(context.Background(), "p2")
	if got.Status != domain.StatusFailed {
		t.Errorf("expected failed, got %q", got.Status)
	}
	if got.Attempts != 1 {
		t.Errorf("expected 1 attempt, got %d", got.Attempts)
	}
}

func TestRetryFailedWithinBudget(t *testing.T) {
	s := mustStore(t)
	// Failed with 1 prior attempt; budget 3 -> retried twice more (2 and 3),
	// then terminal. Use a dispatcher that fails until the 3rd attempt.
	seed(t, s, "r1", domain.StatusFailed, time.Now().UTC().Add(time.Hour), 1)
	w := New(Config{RetryMaxAttempts: 3, RetryIntervalSec: 1}, s, func(ctx context.Context, task domain.Task) error {
		if task.Attempts < 3 {
			return errors.New("still failing")
		}
		return nil
	})
	if err := w.RetryFailed(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(context.Background(), "r1")
	if got.Status != domain.StatusFailed || got.Attempts != 2 {
		t.Fatalf("expected failed@2 after first retry, got %q@%d", got.Status, got.Attempts)
	}
	// Second retry cycle -> attempt 3 succeeds.
	if err := w.RetryFailed(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Get(context.Background(), "r1")
	if got.Status != domain.StatusCompleted {
		t.Fatalf("expected completed after retry, got %q@%d", got.Status, got.Attempts)
	}
}

func TestRetryFailedTerminalNotRetried(t *testing.T) {
	s := mustStore(t)
	// At budget already -> must not be retried.
	seed(t, s, "term", domain.StatusFailed, time.Now().UTC().Add(time.Hour), 3)
	calls := 0
	w := New(Config{RetryMaxAttempts: 3, RetryIntervalSec: 1}, s, func(context.Context, domain.Task) error {
		calls++
		return nil
	})
	if err := w.RetryFailed(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatalf("expected no retries for terminal task, got %d", calls)
	}
	got, _ := s.Get(context.Background(), "term")
	if got.Status != domain.StatusFailed {
		t.Errorf("expected to remain failed, got %q", got.Status)
	}
}
