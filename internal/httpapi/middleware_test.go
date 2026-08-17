package httpapi

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestLoggingMiddlewarePassesStatusAndBody verifies the middleware does not
// alter the response and that it logs the method, path, and status code.
func TestLoggingMiddlewarePassesStatusAndBody(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	var buf bytes.Buffer
	h := LoggingMiddleware(inner, log.New(&buf, "", 0))

	req := httptest.NewRequest(http.MethodPost, "/tasks", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusTeapot {
		t.Fatalf("expected status 418 to pass through, got %d", rec.Code)
	}
	if rec.Body.String() != `{"ok":true}` {
		t.Fatalf("expected body to pass through unchanged, got %q", rec.Body.String())
	}
	logged := buf.String()
	if !strings.Contains(logged, "POST") || !strings.Contains(logged, "/tasks") || !strings.Contains(logged, "418") {
		t.Fatalf("expected log line with method/path/status, got %q", logged)
	}
}

// TestLoggingMiddlewareDefaultsStatusOK checks that a handler which only
// writes a body (no WriteHeader) is recorded as 200 and logged accordingly.
func TestLoggingMiddlewareDefaultsStatusOK(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("hi"))
	})
	var buf bytes.Buffer
	h := LoggingMiddleware(inner, log.New(&buf, "", 0))

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected implicit 200, got %d", rec.Code)
	}
	if !strings.Contains(buf.String(), "GET /healthz 200") {
		t.Fatalf("expected default status 200 in log, got %q", buf.String())
	}
}

// TestLoggingMiddlewareNilLoggerFallsBack ensures a nil logger does not panic
// and the request is still served correctly.
func TestLoggingMiddlewareNilLoggerFallsBack(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	h := LoggingMiddleware(inner, nil)

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req) // must not panic
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
}
