package domain

import (
	"testing"
	"time"
)

func TestDefaultThresholdsEvaluateHealthy(t *testing.T) {
	th := Thresholds{VoltageWarn: 850, VoltageCrit: 900, TempWarn: 45, TempCrit: 55, SOCWarn: 30, SOCCrit: 15}
	r := BatteryReading{Voltage: 700, Temp: 30, SOC: 80}
	if alerts := th.Evaluate(r); len(alerts) != 0 {
		t.Fatalf("expected no alerts, got %v", alerts)
	}
}

func TestThresholdsEvaluateVoltageLevels(t *testing.T) {
	th := Thresholds{VoltageWarn: 850, VoltageCrit: 900, TempWarn: 45, TempCrit: 55, SOCWarn: 30, SOCCrit: 15}
	warn := th.Evaluate(BatteryReading{Voltage: 850, Temp: 25, SOC: 80})
	if len(warn) != 1 || warn[0].Level != "warning" {
		t.Fatalf("expected voltage warning, got %v", warn)
	}
	crit := th.Evaluate(BatteryReading{Voltage: 900, Temp: 25, SOC: 80})
	if len(crit) != 1 || crit[0].Level != "critical" {
		t.Fatalf("expected voltage critical, got %v", crit)
	}
}

func TestThresholdsEvaluateSOCLow(t *testing.T) {
	th := Thresholds{VoltageWarn: 850, VoltageCrit: 900, TempWarn: 45, TempCrit: 55, SOCWarn: 30, SOCCrit: 15}
	warn := th.Evaluate(BatteryReading{Voltage: 700, Temp: 25, SOC: 30})
	if len(warn) != 1 || warn[0].Field != "soc" || warn[0].Level != "warning" {
		t.Fatalf("expected soc warning, got %v", warn)
	}
	crit := th.Evaluate(BatteryReading{Voltage: 700, Temp: 25, SOC: 10})
	if len(crit) != 1 || crit[0].Level != "critical" {
		t.Fatalf("expected soc critical, got %v", crit)
	}
}

func TestTaskValidateOK(t *testing.T) {
	task := Task{
		ID: "t1", Team: "team-1", Cabin: "cabin-A", PowerKW: 5,
		Deadline: time.Now().Add(time.Hour).UTC(),
	}
	if err := task.Validate([]string{"team-1"}, []string{"cabin-A"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if task.Status != StatusPending {
		t.Errorf("expected default status pending, got %q", task.Status)
	}
	if task.CreatedAt.IsZero() || task.UpdatedAt.IsZero() {
		t.Error("expected timestamps to be populated")
	}
}

func TestTaskValidateErrors(t *testing.T) {
	teams := []string{"team-1"}
	cabins := []string{"cabin-A"}
	deadline := time.Now().Add(time.Hour).UTC()
	cases := []struct {
		name string
		task Task
	}{
		{"missing id", Task{Team: "team-1", Cabin: "cabin-A", PowerKW: 1, Deadline: deadline}},
		{"missing team", Task{ID: "t", Cabin: "cabin-A", PowerKW: 1, Deadline: deadline}},
		{"missing cabin", Task{ID: "t", Team: "team-1", PowerKW: 1, Deadline: deadline}},
		{"unknown team", Task{ID: "t", Team: "team-9", Cabin: "cabin-A", PowerKW: 1, Deadline: deadline}},
		{"unknown cabin", Task{ID: "t", Team: "team-1", Cabin: "cabin-Z", PowerKW: 1, Deadline: deadline}},
		{"zero power", Task{ID: "t", Team: "team-1", Cabin: "cabin-A", PowerKW: 0, Deadline: deadline}},
		{"negative power", Task{ID: "t", Team: "team-1", Cabin: "cabin-A", PowerKW: -1, Deadline: deadline}},
		{"missing deadline", Task{ID: "t", Team: "team-1", Cabin: "cabin-A", PowerKW: 1}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := c.task.Validate(teams, cabins); err == nil {
				t.Fatal("expected validation error, got nil")
			}
		})
	}
}
