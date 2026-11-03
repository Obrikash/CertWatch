package domain

import (
	"strings"
	"testing"
	"time"
)

func TestValidityBoundaries(t *testing.T) {
	now := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		name          string
		before, after time.Duration
		want          string
	}{
		{"future", time.Hour, 90 * 24 * time.Hour, "not_yet_valid"},
		{"before start", time.Nanosecond, 90 * 24 * time.Hour, "not_yet_valid"},
		{"exact start", 0, 90 * 24 * time.Hour, "valid"},
		{"healthy", -time.Hour, 30*24*time.Hour + time.Nanosecond, "valid"},
		{"30 days", -time.Hour, 30 * 24 * time.Hour, "expiring"},
		{"above 7 days", -time.Hour, 7*24*time.Hour + time.Nanosecond, "expiring"},
		{"7 days", -time.Hour, 7 * 24 * time.Hour, "critical"},
		{"just valid", -time.Hour, time.Nanosecond, "critical"},
		{"exact expiry", -time.Hour, 0, "expired"},
		{"expired", -48 * time.Hour, -time.Hour, "expired"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := &Certificate{NotBefore: now.Add(tt.before), NotAfter: now.Add(tt.after)}
			if got := Validity(c, now); got != tt.want {
				t.Fatalf("got %s, want %s", got, tt.want)
			}
		})
	}
	if got := Validity(nil, now); got != "unknown" {
		t.Fatal(got)
	}
	s := Service{CurrentCertificate: &Certificate{NotBefore: now.Add(-time.Hour), NotAfter: now.Add(90 * 24 * time.Hour)}, LastCheck: &Check{Success: false}, RenewalInProgress: true}
	s.Evaluate(now)
	if s.Validity != "valid" || s.CheckStatus != "error" || !s.RenewalInProgress {
		t.Fatalf("independent states changed: %+v", s)
	}
}

func TestHostValidation(t *testing.T) {
	for _, tt := range []struct{ host, want string }{{" EXAMPLE.org. ", "example.org"}, {"localhost", "localhost"}, {"127.0.0.1", "127.0.0.1"}, {"2001:0db8::1", "2001:db8::1"}, {"::ffff:127.0.0.1", "127.0.0.1"}, {"xn--e1afmkfd.xn--p1ai", "xn--e1afmkfd.xn--p1ai"}} {
		s, err := (CreateService{Name: "Example", Host: tt.host}).Validate()
		if err != nil || s.Host != tt.want || s.Port != 443 {
			t.Errorf("%q: %+v, %v", tt.host, s, err)
		}
	}
	for _, host := range []string{"", "https://example.org", "example.org:443", "example.org/path", "user@example.org", "a..org", "-a.org", "a-.org", "[::1]", "fe80::1%lo0", "0.0.0.0", "224.0.0.1", "пример.рф", strings.Repeat("a", 64) + ".org"} {
		if _, err := (CreateService{Name: "Example", Host: host}).Validate(); err == nil {
			t.Errorf("accepted invalid host %q", host)
		}
	}
	for _, port := range []int{0, -1, 65536} {
		if _, err := (CreateService{Name: "Example", Host: "localhost", Port: &port}).Validate(); err == nil {
			t.Errorf("accepted port %d", port)
		}
	}
	if _, err := (CreateService{Name: "\x00", Host: "localhost"}).Validate(); err == nil {
		t.Error("accepted NUL name")
	}
}
