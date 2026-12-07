package main

import (
	"strings"
	"testing"
	"time"
)

func TestConfigDefaults(t *testing.T) {
	c, err := loadConfig(func(k string) string {
		if k == "DB_DSN" {
			return "test-dsn"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.dsn != "test-dsn" || c.addr != ":8080" || c.maxOpen != 20 || c.maxIdle != 10 || c.startupTimeout != 5*time.Second || c.requestTimeout != 10*time.Second || c.shutdownTimeout != 15*time.Second {
		t.Fatalf("unexpected defaults: %+v", c)
	}
}

func TestConfigOverrides(t *testing.T) {
	env := map[string]string{"DB_DSN": "test-dsn", "HTTP_ADDR": ":9000", "DB_MAX_OPEN_CONNS": "3", "DB_MAX_IDLE_CONNS": "0", "DB_STARTUP_TIMEOUT": "2s", "REQUEST_TIMEOUT": "4s", "SHUTDOWN_TIMEOUT": "8s"}
	c, err := loadConfig(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	if c.addr != ":9000" || c.maxOpen != 3 || c.maxIdle != 0 || c.startupTimeout != 2*time.Second || c.requestTimeout != 4*time.Second || c.shutdownTimeout != 8*time.Second {
		t.Fatalf("unexpected overrides: %+v", c)
	}
	delete(env, "DB_MAX_IDLE_CONNS")
	c, err = loadConfig(func(k string) string { return env[k] })
	if err != nil || c.maxIdle != 3 {
		t.Fatalf("adaptive idle limit: %+v %v", c, err)
	}
}

func TestConfigRejectsInvalidSettings(t *testing.T) {
	cases := []struct{ key, value, want string }{
		{"DB_DSN", "", "DB_DSN"}, {"DB_MAX_OPEN_CONNS", "0", "DB_MAX_OPEN_CONNS"}, {"DB_MAX_OPEN_CONNS", "abc", "DB_MAX_OPEN_CONNS"}, {"DB_MAX_OPEN_CONNS", "201", "DB_MAX_OPEN_CONNS"}, {"DB_MAX_IDLE_CONNS", "-1", "DB_MAX_IDLE_CONNS"}, {"DB_MAX_IDLE_CONNS", "21", "DB_MAX_IDLE_CONNS"}, {"DB_STARTUP_TIMEOUT", "bad", "DB_STARTUP_TIMEOUT"}, {"REQUEST_TIMEOUT", "0s", "REQUEST_TIMEOUT"}, {"REQUEST_TIMEOUT", "61s", "REQUEST_TIMEOUT"}, {"SHUTDOWN_TIMEOUT", "1s", "SHUTDOWN_TIMEOUT"}, {"SHUTDOWN_TIMEOUT", "121s", "SHUTDOWN_TIMEOUT"},
	}
	for _, tc := range cases {
		t.Run(tc.key+"/"+tc.value, func(t *testing.T) {
			env := map[string]string{"DB_DSN": "test-dsn"}
			env[tc.key] = tc.value
			_, err := loadConfig(func(k string) string { return env[k] })
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error for %s; got %v", tc.want, err)
			}
		})
	}
}
