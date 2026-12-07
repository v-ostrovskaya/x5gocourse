package main

import (
	"errors"
	"fmt"
	"strconv"
	"time"
)

type config struct {
	dsn, addr                                       string
	maxOpen, maxIdle                                int
	startupTimeout, requestTimeout, shutdownTimeout time.Duration
}

// loadConfig validates all settings before opening any resources.
func loadConfig(getenv func(string) string) (config, error) {
	c := config{dsn: getenv("DB_DSN"), addr: getenv("HTTP_ADDR")}
	if c.dsn == "" {
		return config{}, errors.New("DB_DSN is required")
	}
	if c.addr == "" {
		c.addr = ":8080"
	}
	var err error
	if c.maxOpen, err = intSetting(getenv, "DB_MAX_OPEN_CONNS", 20, 1, 200); err != nil {
		return config{}, err
	}
	if c.maxIdle, err = intSetting(getenv, "DB_MAX_IDLE_CONNS", min(10, c.maxOpen), 0, c.maxOpen); err != nil {
		return config{}, err
	}
	if c.startupTimeout, err = durationSetting(getenv, "DB_STARTUP_TIMEOUT", 5*time.Second, 60*time.Second); err != nil {
		return config{}, err
	}
	if c.requestTimeout, err = durationSetting(getenv, "REQUEST_TIMEOUT", 10*time.Second, 60*time.Second); err != nil {
		return config{}, err
	}
	if c.shutdownTimeout, err = durationSetting(getenv, "SHUTDOWN_TIMEOUT", 15*time.Second, 120*time.Second); err != nil {
		return config{}, err
	}
	if c.shutdownTimeout < c.requestTimeout {
		return config{}, errors.New("SHUTDOWN_TIMEOUT must be at least REQUEST_TIMEOUT")
	}
	return c, nil
}

func intSetting(getenv func(string) string, key string, fallback, min, max int) (int, error) {
	raw := getenv(key)
	n := fallback
	if raw != "" {
		var err error
		n, err = strconv.Atoi(raw)
		if err != nil {
			return 0, fmt.Errorf("%s must be an integer", key)
		}
	}
	if n < min || n > max {
		return 0, fmt.Errorf("%s must be between %d and %d", key, min, max)
	}
	return n, nil
}

func durationSetting(getenv func(string) string, key string, fallback, max time.Duration) (time.Duration, error) {
	d := fallback
	if raw := getenv(key); raw != "" {
		var err error
		d, err = time.ParseDuration(raw)
		if err != nil {
			return 0, fmt.Errorf("%s must be a Go duration (e.g. 10s)", key)
		}
	}
	if d <= 0 || d > max {
		return 0, fmt.Errorf("%s must be positive and at most %s", key, max)
	}
	return d, nil
}
