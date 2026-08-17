package httpapi

import (
	"log"
	"net/http"
	"time"
)

// statusRecorder wraps an http.ResponseWriter to capture the status code the
// wrapped handler writes, so the logging middleware can report it in its log
// line. It intentionally only intercepts WriteHeader and Write; Header calls
// pass straight through to the underlying writer.
type statusRecorder struct {
	http.ResponseWriter
	status int
	wrote  bool
}

// WriteHeader records the status code and forwards the call once. Subsequent
// calls are dropped, matching net/http's own first-write-wins semantics.
func (r *statusRecorder) WriteHeader(code int) {
	if r.wrote {
		return
	}
	r.status = code
	r.wrote = true
	r.ResponseWriter.WriteHeader(code)
}

// Write captures an implicit 200 OK when the handler writes a body without
// first calling WriteHeader, then forwards the bytes.
func (r *statusRecorder) Write(b []byte) (int, error) {
	if !r.wrote {
		r.status = http.StatusOK
		r.wrote = true
	}
	return r.ResponseWriter.Write(b)
}

// LoggingMiddleware wraps h and writes one structured log line per request
// containing the HTTP method, path, response status code, and elapsed
// duration. A nil logger falls back to the standard logger, which is the
// intended default for production deployments.
func LoggingMiddleware(h http.Handler, logger *log.Logger) http.Handler {
	if logger == nil {
		logger = log.Default()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		h.ServeHTTP(rec, r)
		logger.Printf("http %s %s %d %s", r.Method, r.URL.Path, rec.status, time.Since(start).Round(time.Millisecond))
	})
}
