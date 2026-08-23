package config_test

import (
	"os"
	"testing"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/config"
)

func TestLoadDefaultsAndValidate(t *testing.T) {
	for _, key := range []string{"HTTP_ADDRESS", "DATABASE_PATH", "SHUTDOWN_TIMEOUT", "SESSION_TTL", "WORKER_POLL_INTERVAL", "WORKER_LEASE_DURATION", "WORKER_MAX_ATTEMPTS", "LOG_LEVEL", "BOOTSTRAP_USERNAME", "BOOTSTRAP_PASSWORD", "BOOTSTRAP_DISPLAY_NAME"} {
		t.Setenv(key, "")
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddress != ":8080" || cfg.DatabasePath == "" || cfg.SessionTTL != 12*time.Hour {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}

func TestLoadRejectsInvalidDurationsAndLevels(t *testing.T) {
	t.Setenv("SHUTDOWN_TIMEOUT", "garbage")
	t.Setenv("SESSION_TTL", "10s")
	t.Setenv("WORKER_POLL_INTERVAL", "0s")
	t.Setenv("WORKER_LEASE_DURATION", "1s")
	t.Setenv("WORKER_MAX_ATTEMPTS", "0")
	t.Setenv("LOG_LEVEL", "trace")
	if _, err := config.Load(); err == nil {
		t.Fatal("invalid configuration accepted")
	}
}

func TestLoadReadsConfiguredValues(t *testing.T) {
	t.Setenv("HTTP_ADDRESS", "127.0.0.1:9091")
	t.Setenv("DATABASE_PATH", "/data/a.db")
	t.Setenv("SESSION_TTL", "2h")
	t.Setenv("WORKER_POLL_INTERVAL", "2s")
	t.Setenv("WORKER_LEASE_DURATION", "10s")
	t.Setenv("WORKER_MAX_ATTEMPTS", "9")
	t.Setenv("LOG_LEVEL", "debug")
	t.Setenv("BOOTSTRAP_USERNAME", "ops")
	t.Setenv("BOOTSTRAP_PASSWORD", "StrongPass!2026")
	t.Setenv("BOOTSTRAP_DISPLAY_NAME", "Ops")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddress != "127.0.0.1:9091" || cfg.WorkerMaxAttempts != 9 || cfg.LogLevel != "debug" {
		t.Fatalf("configured values lost: %+v", cfg)
	}
	_ = os.ErrNotExist
}
