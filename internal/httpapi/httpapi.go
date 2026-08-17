// Package httpapi exposes the microgrid dispatch service over HTTP using only
// the standard library. It provides task management and battery alerting.
package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"microgrid-dispatch/internal/domain"
	"microgrid-dispatch/internal/store"
)

// Config holds the collaborators and policy values required by the server.
type Config struct {
	Teams         []string
	Cabins        []string
	Thresholds    domain.Thresholds
	FreezeLeadSec int
}

// Server bundles HTTP handlers with their dependencies.
type Server struct {
	cfg   Config
	store *store.Store
}

// New returns a Server backed by the given store and config.
func New(cfg Config, s *store.Store) *Server {
	return &Server{cfg: cfg, store: s}
}

// Routes returns the HTTP handler serving all endpoints.
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("POST /tasks", s.handleCreateTask)
	mux.HandleFunc("GET /tasks", s.handleListTasks)
	mux.HandleFunc("GET /tasks/{id}", s.handleGetTask)
	mux.HandleFunc("POST /tasks/{id}/complete", s.handleCompleteTask)
	mux.HandleFunc("POST /battery", s.handleBattery)
	return mux
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type createTaskRequest struct {
	ID       string  `json:"id,omitempty"`
	Team     string  `json:"team"`
	Cabin    string  `json:"cabin"`
	PowerKW  float64 `json:"power_kw"`
	Deadline string  `json:"deadline"`
}

func (s *Server) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	var req createTaskRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}
	deadline, err := time.Parse(time.RFC3339, req.Deadline)
	if err != nil {
		writeError(w, http.StatusBadRequest, "deadline must be RFC3339: "+err.Error())
		return
	}
	if req.ID == "" {
		req.ID = newID()
	}
	task := domain.Task{
		ID:       req.ID,
		Team:     req.Team,
		Cabin:    req.Cabin,
		PowerKW:  req.PowerKW,
		Deadline: deadline,
	}
	if err := task.Validate(s.cfg.Teams, s.cfg.Cabins); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if lead := time.Duration(s.cfg.FreezeLeadSec) * time.Second; lead > 0 && time.Until(deadline) < lead {
		writeError(w, http.StatusUnprocessableEntity, "task deadline within freeze window")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := s.store.Create(ctx, task); err != nil {
		if errors.Is(err, store.ErrConflict) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, task)
}

func (s *Server) handleListTasks(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	tasks, err := s.store.List(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if tasks == nil {
		tasks = []domain.Task{}
	}
	writeJSON(w, http.StatusOK, tasks)
}

func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request) {
	task, err := s.fetchTask(r, r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) handleCompleteTask(w http.ResponseWriter, r *http.Request) {
	task, err := s.fetchTask(r, r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	task.Status = domain.StatusCompleted
	task.LastError = ""
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := s.store.Update(ctx, task); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, task)
}

type batteryRequest struct {
	Voltage float64 `json:"voltage"`
	Temp    float64 `json:"temp"`
	SOC     float64 `json:"soc"`
}

func (s *Server) handleBattery(w http.ResponseWriter, r *http.Request) {
	var req batteryRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}
	reading := domain.BatteryReading{
		Voltage:    req.Voltage,
		Temp:       req.Temp,
		SOC:        req.SOC,
		CapturedAt: time.Now().UTC(),
	}
	alerts := s.cfg.Thresholds.Evaluate(reading)
	if alerts == nil {
		alerts = []domain.Alert{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"alerts":  alerts,
		"healthy": len(alerts) == 0,
	})
}

// fetchTask loads a task by id from the store.
func (s *Server) fetchTask(r *http.Request, id string) (domain.Task, error) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	return s.store.Get(ctx, id)
}

func writeStoreError(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeError(w, http.StatusInternalServerError, err.Error())
}

func decodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// newID generates a short unique task id.
func newID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return "task-" + time.Now().UTC().Format("20060102") + "-" + hex.EncodeToString(b)
}
