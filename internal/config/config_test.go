package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultPortAndAddr(t *testing.T) {
	cfg := Default()
	if cfg.Port != 58393 {
		t.Errorf("expected port 58393, got %d", cfg.Port)
	}
	if cfg.HTTPAddr != ":58393" {
		t.Errorf("expected addr :58393, got %q", cfg.HTTPAddr)
	}
	if cfg.RetryMaxAttempts <= 0 || cfg.OverdueThresholdSec <= 0 {
		t.Error("expected positive tuning defaults")
	}
	if cfg.Thresholds.VoltageCrit <= cfg.Thresholds.VoltageWarn {
		t.Error("critical voltage should exceed warning")
	}
}

func TestLoadMissingPathReturnsDefault(t *testing.T) {
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Port != 58393 {
		t.Errorf("expected default port 58393, got %d", cfg.Port)
	}
}

func TestLoadMissingFileReturnsDefault(t *testing.T) {
	cfg, err := Load("/nonexistent/config.json")
	if err != nil {
		t.Fatalf("missing file should not error: %v", err)
	}
	if cfg.Port != 58393 {
		t.Errorf("expected default port, got %d", cfg.Port)
	}
}

func TestLoadJSONFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	data := `{"port": 9090, "teams": ["alpha"], "thresholds": {"voltage_warn": 100}}`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Port != 9090 {
		t.Errorf("expected port 9090, got %d", cfg.Port)
	}
	if cfg.HTTPAddr != ":9090" {
		t.Errorf("expected addr :9090 derived from port, got %q", cfg.HTTPAddr)
	}
	if len(cfg.Teams) != 1 || cfg.Teams[0] != "alpha" {
		t.Errorf("unexpected teams: %v", cfg.Teams)
	}
	if cfg.Thresholds.VoltageWarn != 100 {
		t.Errorf("expected voltage_warn 100, got %v", cfg.Thresholds.VoltageWarn)
	}
}

func TestLoadInvalidJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestEnvOverridePort(t *testing.T) {
	t.Setenv("MICROGRID_PORT", "7777")
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Port != 7777 {
		t.Errorf("expected port 7777 from env, got %d", cfg.Port)
	}
	if cfg.HTTPAddr != ":7777" {
		t.Errorf("expected addr :7777 from env, got %q", cfg.HTTPAddr)
	}
}

func TestEnvOverrideInvalidPortIgnored(t *testing.T) {
	t.Setenv("MICROGRID_PORT", "not-a-number")
	cfg, _ := Load("")
	if cfg.Port != 58393 {
		t.Errorf("expected default port retained, got %d", cfg.Port)
	}
}
