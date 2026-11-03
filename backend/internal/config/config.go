package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	HTTPAddr, DatabaseURL, AdminUsername, AdminPassword string
	CookieSecure                                        bool
	CheckTimeout, CheckInterval, SessionTTL             time.Duration
}

func Load() (Config, error) {
	c := Config{HTTPAddr: value("HTTP_ADDR", ":8080"), DatabaseURL: os.Getenv("DATABASE_URL"), AdminUsername: value("ADMIN_USERNAME", "admin"), AdminPassword: os.Getenv("ADMIN_PASSWORD")}
	if c.DatabaseURL == "" {
		return c, fmt.Errorf("DATABASE_URL is required")
	}
	if len(c.AdminPassword) < 12 || len(c.AdminPassword) > 128 {
		return c, fmt.Errorf("ADMIN_PASSWORD must contain between 12 and 128 bytes")
	}
	if strings.TrimSpace(c.AdminUsername) == "" || len(c.AdminUsername) > 200 {
		return c, fmt.Errorf("ADMIN_USERNAME must contain 1–200 bytes")
	}
	var err error
	c.CookieSecure, err = strconv.ParseBool(value("COOKIE_SECURE", "true"))
	if err != nil {
		return c, fmt.Errorf("COOKIE_SECURE: %w", err)
	}
	for _, setting := range []struct {
		key, fallback string
		dst           *time.Duration
		min, max      time.Duration
	}{
		{"CHECK_TIMEOUT", "10s", &c.CheckTimeout, time.Second, 20 * time.Second},
		{"CHECK_INTERVAL", "1h", &c.CheckInterval, time.Second, 24 * time.Hour},
		{"SESSION_TTL", "12h", &c.SessionTTL, time.Minute, 7 * 24 * time.Hour},
	} {
		*setting.dst, err = time.ParseDuration(value(setting.key, setting.fallback))
		if err != nil || *setting.dst < setting.min || *setting.dst > setting.max {
			return c, fmt.Errorf("%s must be a duration between %s and %s", setting.key, setting.min, setting.max)
		}
	}
	return c, nil
}

func value(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return fallback
}
