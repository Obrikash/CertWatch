package domain

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrNotFound  = errors.New("service not found")
	ErrDuplicate = errors.New("this host and port are already registered")
	ErrArchived  = errors.New("service is archived")
	ErrBusy      = errors.New("service is being updated; try again")
)

type Certificate struct {
	ID           int64     `json:"id"`
	Fingerprint  string    `json:"fingerprint_sha256"`
	SerialNumber string    `json:"serial_number"`
	Subject      string    `json:"subject"`
	Issuer       string    `json:"issuer"`
	DNSNames     []string  `json:"dns_names"`
	IPAddresses  []string  `json:"ip_addresses"`
	NotBefore    time.Time `json:"not_before"`
	NotAfter     time.Time `json:"not_after"`
	FirstSeenAt  time.Time `json:"first_seen_at"`
}

type Check struct {
	ID            int64     `json:"id"`
	CheckedAt     time.Time `json:"checked_at"`
	Success       bool      `json:"success"`
	Error         string    `json:"error"`
	Source        string    `json:"source"`
	CertificateID *int64    `json:"certificate_id"`
}

type Event struct {
	ID                    int64     `json:"id"`
	Kind                  string    `json:"kind"`
	Note                  string    `json:"note"`
	CreatedAt             time.Time `json:"created_at"`
	PreviousCertificateID *int64    `json:"previous_certificate_id"`
	CertificateID         *int64    `json:"certificate_id"`
}

type Service struct {
	ID                 int64        `json:"id"`
	Name               string       `json:"name"`
	Host               string       `json:"host"`
	Port               int          `json:"port"`
	Owner              string       `json:"owner"`
	Notes              string       `json:"notes"`
	CreatedAt          time.Time    `json:"created_at"`
	UpdatedAt          time.Time    `json:"updated_at"`
	ArchivedAt         *time.Time   `json:"archived_at"`
	RenewalInProgress  bool         `json:"renewal_in_progress"`
	RenewalNote        string       `json:"renewal_note"`
	CurrentCertificate *Certificate `json:"current_certificate"`
	LastCheck          *Check       `json:"last_check"`
	LastSuccessAt      *time.Time   `json:"last_success_at"`
	Validity           string       `json:"validity"`
	CheckStatus        string       `json:"check_status"`
}

// Validity describes dates only, never certificate trust or reachability.
func Validity(cert *Certificate, now time.Time) string {
	if cert == nil {
		return "unknown"
	}
	if now.Before(cert.NotBefore) {
		return "not_yet_valid"
	}
	if !now.Before(cert.NotAfter) {
		return "expired"
	}
	remaining := cert.NotAfter.Sub(now)
	if remaining <= 7*24*time.Hour {
		return "critical"
	}
	if remaining <= 30*24*time.Hour {
		return "expiring"
	}
	return "valid"
}

func (s *Service) Evaluate(now time.Time) {
	s.Validity = Validity(s.CurrentCertificate, now)
	s.CheckStatus = "never_checked"
	if s.LastCheck != nil {
		s.CheckStatus = "error"
		if s.LastCheck.Success {
			s.CheckStatus = "success"
		}
	}
}

type CreateService struct {
	Name  string `json:"name"`
	Host  string `json:"host"`
	Port  *int   `json:"port"`
	Owner string `json:"owner"`
	Notes string `json:"notes"`
}

func (in CreateService) Validate() (Service, error) {
	s := Service{Name: strings.TrimSpace(in.Name), Host: strings.ToLower(strings.TrimSuffix(strings.TrimSpace(in.Host), ".")), Port: 443, Owner: strings.TrimSpace(in.Owner), Notes: strings.TrimSpace(in.Notes)}
	if in.Port != nil {
		s.Port = *in.Port
	}
	if err := ValidateText(s.Name, s.Owner, s.Notes); err != nil {
		return s, err
	}
	if s.Port < 1 || s.Port > 65535 {
		return s, errors.New("port must be between 1 and 65535")
	}
	if addr, err := netip.ParseAddr(s.Host); err == nil {
		if addr.Zone() != "" || addr.IsUnspecified() || addr.IsMulticast() {
			return s, errors.New("host must be a unicast IP address or DNS name")
		}
		s.Host = addr.Unmap().String()
		return s, nil
	}
	if len(s.Host) == 0 || len(s.Host) > 253 {
		return s, errors.New("host must be a DNS name or IP address, without a scheme, path, or port")
	}
	for _, label := range strings.Split(s.Host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return s, errors.New("host contains an invalid DNS label")
		}
		for _, c := range label {
			if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-') {
				return s, errors.New("host must be an ASCII DNS name (use punycode for international names) or IP address")
			}
		}
	}
	return s, nil
}

func ValidateText(name, owner, notes string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("name is required")
	}
	for _, field := range []struct {
		name, value string
		limit       int
	}{{"name", name, 200}, {"owner", owner, 200}, {"notes", notes, 4000}} {
		if !utf8.ValidString(field.value) || strings.ContainsRune(field.value, 0) || utf8.RuneCountInString(field.value) > field.limit {
			return fmt.Errorf("%s must be valid text with at most %d characters and no NUL", field.name, field.limit)
		}
	}
	return nil
}
