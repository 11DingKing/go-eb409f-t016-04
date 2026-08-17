package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"microgrid-dispatch/internal/config"
)

// testConfig returns a configuration bound to an ephemeral local port with
// short background intervals so the loops actually tick during a test.
func testConfig() config.Config {
	cfg := config.Default()
	cfg.HTTPAddr = "127.0.0.1:0"
	cfg.OverdueScanSec = 1
	cfg.RetryIntervalSec = 1
	return cfg
}

// TestRunReturnsAfterContextCancel checks that cancelling the context passed to
// Run makes Run return promptly with no error, which is what lets the process
// exit on SIGINT/SIGTERM.
func TestRunReturnsAfterContextCancel(t *testing.T) {
	a, err := New(testConfig())
	if err != nil {
		t.Fatalf("new app: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx) }()

	time.Sleep(500 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned an error after cancellation: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("Run did not return within 20s after its context was cancelled")
	}
}

// TestRunReturnsAfterDeadlineExceeded covers the same shutdown path when the
// context expires on its own instead of being cancelled explicitly. Reporting
// context.DeadlineExceeded is fine here; blocking is not.
func TestRunReturnsAfterDeadlineExceeded(t *testing.T) {
	a, err := New(testConfig())
	if err != nil {
		t.Fatalf("new app: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx) }()

	select {
	case err := <-done:
		if err != nil && !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Run returned an unexpected error after its deadline: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("Run did not return within 20s after its context deadline passed")
	}
}

// TestHandlerServesHealthz is a smoke check that the assembled routes work.
func TestHandlerServesHealthz(t *testing.T) {
	a, err := New(testConfig())
	if err != nil {
		t.Fatalf("new app: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 from /healthz, got %d", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body["status"] != "ok" {
		t.Fatalf("unexpected health body: %v", body)
	}
}
