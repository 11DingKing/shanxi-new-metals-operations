package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	HTTPAddress          string
	DatabasePath         string
	ShutdownTimeout      time.Duration
	SessionTTL           time.Duration
	WorkerPollInterval   time.Duration
	WorkerLeaseDuration  time.Duration
	WorkerMaxAttempts    int
	LogLevel             string
	BootstrapUsername    string
	BootstrapPassword    string
	BootstrapDisplayName string
}

func Load() (Config, error) {
	cfg := Config{
		HTTPAddress:          env("HTTP_ADDRESS", ":8080"),
		DatabasePath:         env("DATABASE_PATH", "./data/operations.db"),
		ShutdownTimeout:      duration("SHUTDOWN_TIMEOUT", 15*time.Second),
		SessionTTL:           duration("SESSION_TTL", 12*time.Hour),
		WorkerPollInterval:   duration("WORKER_POLL_INTERVAL", 500*time.Millisecond),
		WorkerLeaseDuration:  duration("WORKER_LEASE_DURATION", 30*time.Second),
		WorkerMaxAttempts:    integer("WORKER_MAX_ATTEMPTS", 5),
		LogLevel:             strings.ToLower(env("LOG_LEVEL", "info")),
		BootstrapUsername:    env("BOOTSTRAP_USERNAME", "quality-admin"),
		BootstrapPassword:    os.Getenv("BOOTSTRAP_PASSWORD"),
		BootstrapDisplayName: env("BOOTSTRAP_DISPLAY_NAME", "Quality Administrator"),
	}
	return cfg, cfg.Validate()
}

func (c Config) Validate() error {
	var problems []error
	if strings.TrimSpace(c.HTTPAddress) == "" {
		problems = append(problems, errors.New("HTTP_ADDRESS is required"))
	}
	if strings.TrimSpace(c.DatabasePath) == "" {
		problems = append(problems, errors.New("DATABASE_PATH is required"))
	}
	if c.ShutdownTimeout <= 0 {
		problems = append(problems, errors.New("SHUTDOWN_TIMEOUT must be positive"))
	}
	if c.SessionTTL < time.Minute {
		problems = append(problems, errors.New("SESSION_TTL must be at least one minute"))
	}
	if c.WorkerPollInterval <= 0 {
		problems = append(problems, errors.New("WORKER_POLL_INTERVAL must be positive"))
	}
	if c.WorkerLeaseDuration <= c.WorkerPollInterval {
		problems = append(problems, errors.New("WORKER_LEASE_DURATION must exceed poll interval"))
	}
	if c.WorkerMaxAttempts < 1 || c.WorkerMaxAttempts > 50 {
		problems = append(problems, errors.New("WORKER_MAX_ATTEMPTS must be between 1 and 50"))
	}
	if c.LogLevel != "debug" && c.LogLevel != "info" && c.LogLevel != "warn" && c.LogLevel != "error" {
		problems = append(problems, fmt.Errorf("unsupported LOG_LEVEL %q", c.LogLevel))
	}
	if len(c.BootstrapUsername) < 3 {
		problems = append(problems, errors.New("BOOTSTRAP_USERNAME must contain at least three characters"))
	}
	return errors.Join(problems...)
}

func env(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func duration(name string, fallback time.Duration) time.Duration {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return -1
	}
	return parsed
}

func integer(name string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return -1
	}
	return parsed
}
