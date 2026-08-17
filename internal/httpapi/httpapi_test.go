package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"microgrid-dispatch/internal/domain"
	"microgrid-dispatch/internal/store"
)

func newServer(t *testing.T) (*Server, *store.Store) {
	t.Helper()
	s, err := store.New("")
	if err != nil {
		t.Fatal(err)
	}
	srv := New(Config{
		Teams:         []string{"team-1", "team-2"},
		Cabins:        []string{"cabin-A", "cabin-B"},
		Thresholds:    domain.Thresholds{VoltageWarn: 850, VoltageCrit: 900, TempWarn: 45, TempCrit: 55, SOCWarn: 30, SOCCrit: 15},
		FreezeLeadSec: 60,
	}, s)
	return srv, s
}

func do(t *testing.T, h http.Handler, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, target, &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHealthz(t *testing.T) {
	srv, _ := newServer(t)
	rec := do(t, srv.Routes(), http.MethodGet, "/healthz", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
}

func TestCreateTaskSuccess(t *testing.T) {
	srv, _ := newServer(t)
	rec := do(t, srv.Routes(), http.MethodPost, "/tasks", createTaskRequest{
		ID: "t1", Team: "team-1", Cabin: "cabin-A", PowerKW: 10,
		Deadline: "2099-01-01T00:00:00Z",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var got domain.Task
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ID != "t1" || got.Status != domain.StatusPending {
		t.Errorf("unexpected task: %+v", got)
	}
}

func TestCreateTaskValidationFails(t *testing.T) {
	srv, _ := newServer(t)
	rec := do(t, srv.Routes(), http.MethodPost, "/tasks", createTaskRequest{
		ID: "t1", Team: "team-9", Cabin: "cabin-A", PowerKW: 10,
		Deadline: "2099-01-01T00:00:00Z",
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestCreateTaskFreezeWindow(t *testing.T) {
	srv, _ := newServer(t)
	rec := do(t, srv.Routes(), http.MethodPost, "/tasks", createTaskRequest{
		ID: "t1", Team: "team-1", Cabin: "cabin-A", PowerKW: 10,
		Deadline: "2000-01-01T00:00:00Z",
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for past deadline, got %d", rec.Code)
	}
}

func TestCreateTaskBadJSON(t *testing.T) {
	srv, _ := newServer(t)
	rec := do(t, srv.Routes(), http.MethodPost, "/tasks", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty body, got %d", rec.Code)
	}
}

func TestCreateTaskConflict(t *testing.T) {
	srv, st := newServer(t)
	req := createTaskRequest{ID: "dup", Team: "team-1", Cabin: "cabin-A", PowerKW: 1, Deadline: "2099-01-01T00:00:00Z"}
	if do(t, srv.Routes(), http.MethodPost, "/tasks", req).Code != http.StatusCreated {
		t.Fatal("first create failed")
	}
	rec := do(t, srv.Routes(), http.MethodPost, "/tasks", req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d", rec.Code)
	}
	_ = st
}

func TestGetTaskNotFound(t *testing.T) {
	srv, _ := newServer(t)
	rec := do(t, srv.Routes(), http.MethodGet, "/tasks/missing", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestListTasksEmpty(t *testing.T) {
	srv, _ := newServer(t)
	rec := do(t, srv.Routes(), http.MethodGet, "/tasks", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var tasks []domain.Task
	if err := json.Unmarshal(rec.Body.Bytes(), &tasks); err != nil {
		t.Fatal(err)
	}
	if tasks == nil {
		t.Error("expected non-nil slice for empty list")
	}
}

func TestCompleteTask(t *testing.T) {
	srv, _ := newServer(t)
	do(t, srv.Routes(), http.MethodPost, "/tasks", createTaskRequest{
		ID: "c1", Team: "team-1", Cabin: "cabin-A", PowerKW: 2, Deadline: "2099-01-01T00:00:00Z",
	})
	rec := do(t, srv.Routes(), http.MethodPost, "/tasks/c1/complete", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var got domain.Task
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if got.Status != domain.StatusCompleted {
		t.Errorf("expected completed, got %q", got.Status)
	}
}

func TestBatteryHealthy(t *testing.T) {
	srv, _ := newServer(t)
	rec := do(t, srv.Routes(), http.MethodPost, "/battery", batteryRequest{Voltage: 700, Temp: 30, SOC: 80})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var resp struct {
		Alerts  []domain.Alert `json:"alerts"`
		Healthy bool           `json:"healthy"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if !resp.Healthy || len(resp.Alerts) != 0 {
		t.Errorf("expected healthy, got %+v", resp)
	}
}

func TestBatteryCritical(t *testing.T) {
	srv, _ := newServer(t)
	rec := do(t, srv.Routes(), http.MethodPost, "/battery", batteryRequest{Voltage: 950, Temp: 60, SOC: 10})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var resp struct {
		Alerts  []domain.Alert `json:"alerts"`
		Healthy bool           `json:"healthy"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Healthy {
		t.Error("expected not healthy")
	}
	if len(resp.Alerts) != 3 {
		t.Errorf("expected 3 critical alerts, got %d", len(resp.Alerts))
	}
	for _, a := range resp.Alerts {
		if a.Level != "critical" {
			t.Errorf("expected all critical, got %v", a)
		}
	}
}

func TestCtxCancelRejected(t *testing.T) {
	srv, _ := newServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	task := domain.Task{ID: "x", Team: "team-1", Cabin: "cabin-A", PowerKW: 1, Deadline: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)}
	if err := srv.store.Create(ctx, task); err == nil {
		t.Error("expected error on cancelled context")
	}
}
