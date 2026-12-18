// Package config reads the server settings from BITFAMINE_* environment variables.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Settings struct {
	DBPath            string
	BaseURL           string
	SecureCookies     bool
	SessionDays       int
	SchedulerEnabled  bool
	SchedulerInterval time.Duration
}

func FromEnv() (Settings, error) {
	s := Settings{
		DBPath:  envString("BITFAMINE_DB_PATH", "data/bitfamine.sqlite3"),
		BaseURL: strings.TrimRight(envString("BITFAMINE_BASE_URL", "http://localhost:8000"), "/"),
	}
	var err error
	if s.SecureCookies, err = envBool("BITFAMINE_SECURE_COOKIES", true); err != nil {
		return s, err
	}
	if s.SessionDays, err = envInt("BITFAMINE_SESSION_DAYS", 30); err != nil {
		return s, err
	}
	if s.SchedulerEnabled, err = envBool("BITFAMINE_SCHEDULER", true); err != nil {
		return s, err
	}
	seconds, err := envInt("BITFAMINE_SCHEDULER_INTERVAL", 10)
	if err != nil {
		return s, err
	}
	s.SchedulerInterval = time.Duration(seconds) * time.Second
	return s, nil
}

func envString(name, fallback string) string {
	if value, ok := os.LookupEnv(name); ok {
		return value
	}
	return fallback
}

func envBool(name string, fallback bool) (bool, error) {
	value, ok := os.LookupEnv(name)
	if !ok {
		return fallback, nil
	}
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true, nil
	case "0", "false", "no", "off", "":
		return false, nil
	}
	return false, fmt.Errorf("%s: %q is not a boolean", name, value)
}

func envInt(name string, fallback int) (int, error) {
	value, ok := os.LookupEnv(name)
	if !ok {
		return fallback, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || n < 1 {
		return 0, fmt.Errorf("%s: %q is not a positive number", name, value)
	}
	return n, nil
}
