package config

import (
	"testing"
	"time"
)

func TestConfigurationValidation(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/test")
	t.Setenv("ADMIN_USERNAME", "admin")
	t.Setenv("ADMIN_PASSWORD", "long-test-password")
	t.Setenv("COOKIE_SECURE", "true")
	t.Setenv("CHECK_TIMEOUT", "10s")
	t.Setenv("CHECK_INTERVAL", "1h")
	t.Setenv("SESSION_TTL", "12h")
	c, err := Load()
	if err != nil || !c.CookieSecure || c.CheckInterval != time.Hour {
		t.Fatalf("bad configuration: %+v %v", c, err)
	}
	for _, tt := range []struct{ key, value string }{{"DATABASE_URL", ""}, {"ADMIN_USERNAME", " "}, {"ADMIN_PASSWORD", "short"}, {"COOKIE_SECURE", "maybe"}, {"CHECK_TIMEOUT", "0s"}, {"CHECK_TIMEOUT", "30s"}, {"CHECK_INTERVAL", "0s"}, {"CHECK_INTERVAL", "never"}, {"SESSION_TTL", "100h0m0sBAD"}} {
		t.Run(tt.key+"="+tt.value, func(t *testing.T) {
			t.Setenv(tt.key, tt.value)
			if _, err := Load(); err == nil {
				t.Fatal("invalid setting accepted")
			}
		})
	}
}
