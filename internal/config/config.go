// Package config loads runtime configuration for the microgrid dispatch
// service from a JSON file, environment variables, or built-in defaults.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"

	"microgrid-dispatch/internal/domain"
)

// Config holds all tunable service parameters.
type Config struct {
	HTTPAddr            string            `json:"http_addr"`
	Port                int               `json:"port"`
	StorePath           string            `json:"store_path"`
	RetryMaxAttempts    int               `json:"retry_max_attempts"`
	RetryIntervalSec    int               `json:"retry_interval_sec"`
	OverdueScanSec      int               `json:"overdue_scan_sec"`
	OverdueThresholdSec int               `json:"overdue_threshold_sec"`
	FreezeLeadSec       int               `json:"freeze_lead_sec"`
	Thresholds          domain.Thresholds `json:"thresholds"`
	Teams               []string          `json:"teams"`
	Cabins              []string          `json:"cabins"`
}

// Default returns a self-contained configuration suitable for production
// without any external file. The service listens on :58393.
func Default() Config {
	return Config{
		HTTPAddr:            ":58393",
		Port:                58393,
		StorePath:           "",
		RetryMaxAttempts:    3,
		RetryIntervalSec:    2,
		OverdueScanSec:      30,
		OverdueThresholdSec: 900,
		FreezeLeadSec:       1800,
		Thresholds: domain.Thresholds{
			VoltageWarn: 850.0,
			VoltageCrit: 900.0,
			TempWarn:    45.0,
			TempCrit:    55.0,
			SOCWarn:     30.0,
			SOCCrit:     15.0,
		},
		Teams:  []string{"team-1", "team-2", "team-3"},
		Cabins: []string{"cabin-A", "cabin-B", "cabin-C"},
	}
}

// Load reads a JSON config file. If the path is empty or the file is absent,
// Default is returned so the service remains self-contained. Invalid JSON is
// an error; a missing file when the path is non-empty is not.
func Load(path string) (Config, error) {
	cfg := Default()
	if path == "" {
		return applyEnv(cfg), nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return applyEnv(cfg), nil
		}
		return cfg, fmt.Errorf("read config %s: %w", path, err)
	}
	// Clear the default address so an explicit http_addr in the file wins, but
	// an omitted one is re-derived from the port below.
	cfg.HTTPAddr = ""
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("parse config %s: %w", path, err)
	}
	if cfg.Port <= 0 {
		cfg.Port = 58393
	}
	if cfg.HTTPAddr == "" {
		cfg.HTTPAddr = fmt.Sprintf(":%d", cfg.Port)
	}
	if cfg.RetryMaxAttempts <= 0 {
		cfg.RetryMaxAttempts = 3
	}
	if cfg.RetryIntervalSec <= 0 {
		cfg.RetryIntervalSec = 2
	}
	if cfg.OverdueScanSec <= 0 {
		cfg.OverdueScanSec = 30
	}
	if cfg.OverdueThresholdSec <= 0 {
		cfg.OverdueThresholdSec = 900
	}
	if cfg.FreezeLeadSec <= 0 {
		cfg.FreezeLeadSec = 1800
	}
	return applyEnv(cfg), nil
}

// applyEnv allows environment overrides without a config file, useful for
// container deployments. Empty variables are ignored.
func applyEnv(cfg Config) Config {
	if v := os.Getenv("MICROGRID_PORT"); v != "" {
		if p, err := strconv.Atoi(v); err == nil && p > 0 {
			cfg.Port = p
			cfg.HTTPAddr = fmt.Sprintf(":%d", p)
		}
	}
	if v := os.Getenv("MICROGRID_STORE_PATH"); v != "" {
		cfg.StorePath = v
	}
	return cfg
}
