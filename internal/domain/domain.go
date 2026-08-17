// Package domain defines the core business entities for the microgrid
// dispatch service: dispatch tasks, battery telemetry, thresholds, and
// the alerting rules derived from them.
package domain

import (
	"errors"
	"fmt"
	"time"
)

// TaskStatus represents the lifecycle stage of a dispatch task.
type TaskStatus string

const (
	// StatusPending means a task has been created but not yet dispatched.
	StatusPending TaskStatus = "pending"
	// StatusDispatched means the task has been handed off to the dispatcher.
	StatusDispatched TaskStatus = "dispatched"
	// StatusCompleted means the dispatch finished successfully.
	StatusCompleted TaskStatus = "completed"
	// StatusFailed means the last dispatch attempt errored and may be retried.
	StatusFailed TaskStatus = "failed"
	// StatusOverdue means the task exceeded its deadline past the grace period.
	StatusOverdue TaskStatus = "overdue"
)

// Thresholds define warning and critical limits for battery telemetry.
// Voltage and temperature warnings trigger when values rise at or above the
// limit; state-of-charge warnings trigger when the value drops at or below the
// limit (a low charge is the dangerous condition).
type Thresholds struct {
	VoltageWarn float64 `json:"voltage_warn"`
	VoltageCrit float64 `json:"voltage_crit"`
	TempWarn    float64 `json:"temp_warn"`
	TempCrit    float64 `json:"temp_crit"`
	SOCWarn     float64 `json:"soc_warn"`
	SOCCrit     float64 `json:"soc_crit"`
}

// Alert describes a single telemetry threshold breach.
type Alert struct {
	Level string  `json:"level"`
	Field string  `json:"field"`
	Value float64 `json:"value"`
}

// Evaluate checks a battery reading against the thresholds and returns any
// alerts. A critical breach takes precedence over a warning for the same
// field. An empty (nil) result means the reading is healthy.
func (t Thresholds) Evaluate(r BatteryReading) []Alert {
	var alerts []Alert
	if r.Voltage >= t.VoltageCrit {
		alerts = append(alerts, Alert{Level: "critical", Field: "voltage", Value: r.Voltage})
	} else if r.Voltage >= t.VoltageWarn {
		alerts = append(alerts, Alert{Level: "warning", Field: "voltage", Value: r.Voltage})
	}
	if r.Temp >= t.TempCrit {
		alerts = append(alerts, Alert{Level: "critical", Field: "temp", Value: r.Temp})
	} else if r.Temp >= t.TempWarn {
		alerts = append(alerts, Alert{Level: "warning", Field: "temp", Value: r.Temp})
	}
	if r.SOC <= t.SOCCrit {
		alerts = append(alerts, Alert{Level: "critical", Field: "soc", Value: r.SOC})
	} else if r.SOC <= t.SOCWarn {
		alerts = append(alerts, Alert{Level: "warning", Field: "soc", Value: r.SOC})
	}
	return alerts
}

// BatteryReading is a point-in-time snapshot of battery telemetry.
type BatteryReading struct {
	Voltage    float64   `json:"voltage"`
	Temp       float64   `json:"temp"`
	SOC        float64   `json:"soc"`
	CapturedAt time.Time `json:"captured_at"`
}

// Task is a unit of dispatch work assigned to a team and cabin.
type Task struct {
	ID        string     `json:"id"`
	Team      string     `json:"team"`
	Cabin     string     `json:"cabin"`
	PowerKW   float64    `json:"power_kw"`
	CreatedAt time.Time  `json:"created_at"`
	Deadline  time.Time  `json:"deadline"`
	Status    TaskStatus `json:"status"`
	Attempts  int        `json:"attempts"`
	LastError string     `json:"last_error,omitempty"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// Validate checks the task for required fields and sensible values. On success
// it fills in defaults (Created/Status/Updated timestamps) so the caller can
// persist the task directly. It returns an error without mutating on failure.
func (t *Task) Validate(allowedTeams, allowedCabins []string) error {
	if t.ID == "" {
		return errors.New("task id is required")
	}
	if t.Team == "" {
		return errors.New("task team is required")
	}
	if t.Cabin == "" {
		return errors.New("task cabin is required")
	}
	if !contains(allowedTeams, t.Team) {
		return fmt.Errorf("unknown team %q", t.Team)
	}
	if !contains(allowedCabins, t.Cabin) {
		return fmt.Errorf("unknown cabin %q", t.Cabin)
	}
	if t.PowerKW <= 0 {
		return errors.New("task power_kw must be positive")
	}
	if t.Deadline.IsZero() {
		return errors.New("task deadline is required")
	}
	if t.CreatedAt.IsZero() {
		t.CreatedAt = time.Now().UTC()
	}
	if t.Status == "" {
		t.Status = StatusPending
	}
	t.UpdatedAt = time.Now().UTC()
	return nil
}

// contains reports whether ss contains s.
func contains(ss []string, s string) bool {
	for _, v := range ss {
		if v == s {
			return true
		}
	}
	return false
}
