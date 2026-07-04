// Package config loads runtime configuration from environment variables.
package config

import (
	"os"
	"strconv"
	"time"
)

// Config holds all runtime settings.
type Config struct {
	Port           string
	DatabaseURL    string // if empty, SQLite is used
	SQLitePath     string
	TickerInterval time.Duration
	SeedInstances  int
	WebDir         string
	Passwords      map[string]string
}

// Load reads configuration from the environment with sensible defaults.
func Load() Config {
	return Config{
		Port:           env("PORT", "8080"),
		DatabaseURL:    env("DATABASE_URL", ""),
		SQLitePath:     env("SQLITE_PATH", "scheduler.db"),
		TickerInterval: time.Duration(envInt("TICKER_INTERVAL_SEC", 15)) * time.Second,
		SeedInstances:  envInt("SEED_INSTANCES", 6),
		WebDir:         env("WEB_DIR", "web"),
		Passwords: map[string]string{
			"admin":    env("ADMIN_PASSWORD", ""),
			"operator": env("OPERATOR_PASSWORD", ""),
			"viewer":   env("VIEWER_PASSWORD", ""),
		},
	}
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}
