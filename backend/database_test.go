package main

import (
	"strings"
	"testing"
	"time"
)

func TestPostgresConfigFromEnvironment(t *testing.T) {
	const password = `dev @:/?#%$'\ password`
	t.Setenv("PGHOST", "db")
	t.Setenv("PGPORT", "5433")
	t.Setenv("PGDATABASE", "auction_test")
	t.Setenv("PGUSER", "auction_user")
	t.Setenv("PGPASSWORD", password)
	t.Setenv("PGSSLMODE", "disable")
	t.Setenv("PGSERVICE", "")
	t.Setenv("PGCONNECT_TIMEOUT", "60")

	config, err := postgresConfig()
	if err != nil {
		t.Fatal(err)
	}
	conn := config.ConnConfig
	if conn.Host != "db" || conn.Port != 5433 || conn.Database != "auction_test" || conn.User != "auction_user" {
		t.Error("PostgreSQL address or identity differs from the environment")
	}
	if conn.Password != password {
		t.Error("PostgreSQL password did not preserve its literal characters")
	}
	if conn.TLSConfig != nil {
		t.Error("PGSSLMODE=disable must disable TLS")
	}
	if conn.ConnectTimeout <= 0 || conn.ConnectTimeout > 5*time.Second {
		t.Errorf("connect timeout = %s, want a positive timeout of at most five seconds", conn.ConnectTimeout)
	}
}

func TestPostgresConfigRedactsInvalidSettings(t *testing.T) {
	const privateValue = "private-test-value"
	t.Setenv("PGHOST", "db")
	t.Setenv("PGPORT", privateValue)
	t.Setenv("PGPASSWORD", privateValue)
	t.Setenv("PGSSLMODE", "disable")
	t.Setenv("PGSERVICE", "")
	t.Setenv("PGCONNECT_TIMEOUT", "")

	if _, err := postgresConfig(); err == nil {
		t.Fatal("invalid port must fail configuration")
	} else if strings.Contains(err.Error(), privateValue) {
		t.Error("configuration error exposed a private value")
	}
}
