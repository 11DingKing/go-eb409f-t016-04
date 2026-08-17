// Package app wires the config, store, HTTP server, and background worker into
// a single runnable process with graceful shutdown.
package app

import (
	"context"
	"errors"
	"log"
	"net/http"
	"sync"
	"time"

	"microgrid-dispatch/internal/config"
	"microgrid-dispatch/internal/domain"
	"microgrid-dispatch/internal/httpapi"
	"microgrid-dispatch/internal/store"
	"microgrid-dispatch/internal/worker"
)

// shutdownTimeout bounds graceful HTTP shutdown.
const shutdownTimeout = 10 * time.Second

// App is the assembled dispatch service.
type App struct {
	cfg    config.Config
	store  *store.Store
	server *httpapi.Server
	worker *worker.Worker
	http   *http.Server
}

// New constructs an App from configuration.
func New(cfg config.Config) (*App, error) {
	st, err := store.New(cfg.StorePath)
	if err != nil {
		return nil, err
	}
	srv := httpapi.New(httpapi.Config{
		Teams:         cfg.Teams,
		Cabins:        cfg.Cabins,
		Thresholds:    cfg.Thresholds,
		FreezeLeadSec: cfg.FreezeLeadSec,
	}, st)
	w := worker.New(worker.Config{
		OverdueScanSec:      cfg.OverdueScanSec,
		OverdueThresholdSec: cfg.OverdueThresholdSec,
		RetryMaxAttempts:    cfg.RetryMaxAttempts,
		RetryIntervalSec:    cfg.RetryIntervalSec,
	}, st, defaultDispatcher)
	return &App{cfg: cfg, store: st, server: srv, worker: w}, nil
}

// defaultDispatcher is the production integration point for handing a task to
// the downstream energy-management system. It succeeds by default; replace it
// with a real implementation to perform the actual dispatch.
func defaultDispatcher(_ context.Context, _ domain.Task) error {
	return nil
}

// Handler exposes the HTTP routes, primarily for testing.
func (a *App) Handler() http.Handler { return a.server.Routes() }

// Store exposes the store, primarily for testing and snapshots.
func (a *App) Store() *store.Store { return a.store }

// Run starts the worker and HTTP server and blocks until ctx is cancelled or
// the HTTP server stops. It performs graceful shutdown before returning.
func (a *App) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var wg sync.WaitGroup
	var workerErr error
	wg.Add(1)
	go func() {
		defer wg.Done()
		workerErr = a.worker.Run(context.Background())
	}()

	a.http = &http.Server{
		Addr:              a.cfg.HTTPAddr,
		Handler:           httpapi.LoggingMiddleware(a.server.Routes(), nil),
		ReadHeaderTimeout: 5 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() { errCh <- a.http.ListenAndServe() }()

	var serveErr error
	select {
	case <-ctx.Done():
	case serveErr = <-errCh:
		cancel()
	}

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer shutdownCancel()
	if err := a.http.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Printf("http shutdown: %v", err)
	}
	if err := a.store.Snapshot(); err != nil {
		log.Printf("store snapshot: %v", err)
	}
	cancel()
	wg.Wait()

	if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
		return serveErr
	}
	if workerErr != nil && !errors.Is(workerErr, context.Canceled) {
		return workerErr
	}
	return nil
}
