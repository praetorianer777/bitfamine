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
	LLM               LLM
	Ntfy              Ntfy
}

// Ntfy is the server push notifications are published to. An empty URL turns
// them off. Players subscribe at the same URL.
type Ntfy struct {
	URL   string
	Token string
}

// LLM configures the llama.cpp server. An empty URL turns the LLM off.
type LLM struct {
	URL       string
	Key       string
	Model     string
	Slots     int
	FreeSlots int
	Timeout   time.Duration
	Retries   int
	// Thinking lists the LLM job kinds that may reason before answering.
	Thinking []string
	// Backends are further LLM servers by name, for LLM players that play on
	// a model of their own; each is configured like the main one with the
	// name in the variables, as BITFAMINE_LLM_<NAME>_URL.
	Backends map[string]LLM
}

func FromEnv() (Settings, error) {
	s := Settings{
		DBPath:  envString("BITFAMINE_DB_PATH", "data/bitfamine.sqlite3"),
		BaseURL: strings.TrimRight(envString("BITFAMINE_BASE_URL", "http://localhost:8000"), "/"),
		Ntfy: Ntfy{URL: strings.TrimRight(strings.TrimSpace(envString("BITFAMINE_NTFY_URL", "")), "/"),
			Token: envString("BITFAMINE_NTFY_TOKEN", "")},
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

	if s.LLM, err = llmFromEnv("BITFAMINE_LLM_"); err != nil {
		return s, err
	}
	for _, name := range strings.Split(envString("BITFAMINE_LLM_BACKENDS", ""), ",") {
		if name = strings.ToLower(strings.TrimSpace(name)); name == "" {
			continue
		}
		backend, err := llmFromEnv("BITFAMINE_LLM_" + strings.ToUpper(name) + "_")
		if err != nil {
			return s, err
		}
		if backend.URL == "" {
			return s, fmt.Errorf("LLM backend %s has no URL", name)
		}
		if s.LLM.Backends == nil {
			s.LLM.Backends = map[string]LLM{}
		}
		s.LLM.Backends[name] = backend
	}
	return s, nil
}

func llmFromEnv(prefix string) (LLM, error) {
	l := LLM{
		URL:   strings.TrimSpace(envString(prefix+"URL", "")),
		Key:   envString(prefix+"KEY", ""),
		Model: envString(prefix+"MODEL", ""),
	}
	var err error
	if l.Slots, err = envInt(prefix+"SLOTS", 1); err != nil {
		return l, err
	}
	if l.FreeSlots, err = envCount(prefix+"FREE_SLOTS", 1); err != nil {
		return l, err
	}
	seconds, err := envInt(prefix+"TIMEOUT", 120)
	if err != nil {
		return l, err
	}
	l.Timeout = time.Duration(seconds) * time.Second
	for _, kind := range strings.Split(envString(prefix+"THINKING", ""), ",") {
		if kind = strings.TrimSpace(kind); kind != "" {
			l.Thinking = append(l.Thinking, kind)
		}
	}
	l.Retries, err = envCount(prefix+"RETRIES", 3)
	return l, err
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

func envCount(name string, fallback int) (int, error) {
	value, ok := os.LookupEnv(name)
	if !ok {
		return fallback, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%s: %q is not zero or a positive number", name, value)
	}
	return n, nil
}
