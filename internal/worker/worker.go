// Package worker runs the background loops that drive dispatch: overdue
// scanning, initial dispatch of pending tasks, and bounded retry of failed
// tasks.
package worker

import (
	"context"
	"log"
	"time"

	"microgrid-dispatch/internal/domain"
	"microgrid-dispatch/internal/store"
)

// Dispatcher performs the actual handoff of a task to a downstream system.
// Returning nil marks the task completed; returning an error marks it failed.
// Callers inject a concrete implementation at construction time.
type Dispatcher func(ctx context.Context, task domain.Task) error

// Config tunes the worker loops.
type Config struct {
	OverdueScanSec      int
	OverdueThresholdSec int
	RetryMaxAttempts    int
	RetryIntervalSec    int
}

// Worker runs the overdue and dispatch loops until its context is cancelled.
type Worker struct {
	cfg      Config
	store    *store.Store
	dispatch Dispatcher
}

// New returns a Worker. A nil Dispatcher is replaced with a no-op that always
// succeeds, which is useful for tests and as the default integration point.
func New(cfg Config, s *store.Store, dispatch Dispatcher) *Worker {
	if dispatch == nil {
		dispatch = func(context.Context, domain.Task) error { return nil }
	}
	return &Worker{cfg: cfg, store: s, dispatch: dispatch}
}

// Run blocks until ctx is cancelled, periodically scanning for overdue tasks
// and processing pending/failed dispatches.
func (w *Worker) Run(ctx context.Context) error {
	overdueTicker := time.NewTicker(w.overdueInterval())
	defer overdueTicker.Stop()
	dispatchTicker := time.NewTicker(w.dispatchInterval())
	defer dispatchTicker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-overdueTicker.C:
			if n, err := w.ScanOverdue(ctx); err != nil {
				log.Printf("overdue scan: %v", err)
			} else if n > 0 {
				log.Printf("overdue scan: marked %d task(s)", n)
			}
		case <-dispatchTicker.C:
			if err := w.DispatchPending(ctx); err != nil {
				log.Printf("dispatch pending: %v", err)
			}
			if err := w.RetryFailed(ctx); err != nil {
				log.Printf("retry failed: %v", err)
			}
		}
	}
}

func (w *Worker) overdueInterval() time.Duration {
	if w.cfg.OverdueScanSec <= 0 {
		return 30 * time.Second
	}
	return time.Duration(w.cfg.OverdueScanSec) * time.Second
}

func (w *Worker) dispatchInterval() time.Duration {
	if w.cfg.RetryIntervalSec <= 0 {
		return 5 * time.Second
	}
	return time.Duration(w.cfg.RetryIntervalSec) * time.Second
}

func (w *Worker) maxAttempts() int {
	if w.cfg.RetryMaxAttempts <= 0 {
		return 3
	}
	return w.cfg.RetryMaxAttempts
}

// ScanOverdue marks active tasks whose deadline is past the configured grace
// period as overdue. It returns the number of tasks marked.
func (w *Worker) ScanOverdue(ctx context.Context) (int, error) {
	threshold := time.Duration(w.cfg.OverdueThresholdSec) * time.Second
	now := time.Now().UTC()
	active, err := w.store.ListByStatus(ctx, domain.StatusPending, domain.StatusDispatched)
	if err != nil {
		return 0, err
	}
	marked := 0
	for _, t := range active {
		if err := ctx.Err(); err != nil {
			return marked, err
		}
		if now.Sub(t.Deadline) > threshold {
			t.Status = domain.StatusOverdue
			t.LastError = "deadline exceeded"
			if err := w.store.Update(ctx, t); err != nil {
				return marked, err
			}
			marked++
		}
	}
	return marked, nil
}

// DispatchPending hands every pending task to the dispatcher. On success the
// task is completed; on error it is marked failed for later retry.
func (w *Worker) DispatchPending(ctx context.Context) error {
	pending, err := w.store.ListByStatus(ctx, domain.StatusPending)
	if err != nil {
		return err
	}
	for _, t := range pending {
		if err := ctx.Err(); err != nil {
			return err
		}
		t.Status = domain.StatusDispatched
		t.Attempts++
		if err := w.store.Update(ctx, t); err != nil {
			return err
		}
		if err := w.dispatch(ctx, t); err != nil {
			t.Status = domain.StatusFailed
			t.LastError = err.Error()
			_ = w.store.Update(ctx, t)
			continue
		}
		t.Status = domain.StatusCompleted
		t.LastError = ""
		_ = w.store.Update(ctx, t)
	}
	return nil
}

// RetryFailed retries failed tasks that have not exhausted their attempt
// budget. Tasks at or above the budget are left as terminal failures.
func (w *Worker) RetryFailed(ctx context.Context) error {
	max := w.maxAttempts()
	failed, err := w.store.ListByStatus(ctx, domain.StatusFailed)
	if err != nil {
		return err
	}
	for _, t := range failed {
		if err := ctx.Err(); err != nil {
			return err
		}
		if t.Attempts >= max {
			continue
		}
		t.Attempts++
		if err := w.dispatch(ctx, t); err != nil {
			t.LastError = err.Error()
			_ = w.store.Update(ctx, t)
			continue
		}
		t.Status = domain.StatusCompleted
		t.LastError = ""
		_ = w.store.Update(ctx, t)
	}
	return nil
}
