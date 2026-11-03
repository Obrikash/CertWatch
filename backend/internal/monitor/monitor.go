package monitor

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"time"

	"startup-kursach/backend/internal/domain"
	"startup-kursach/backend/internal/store"
)

type TLSProbe struct{ Timeout time.Duration }

func (p TLSProbe) Probe(ctx context.Context, host string, port int) (domain.Certificate, error) {
	ctx, cancel := context.WithTimeout(ctx, p.Timeout)
	defer cancel()
	dialer := tls.Dialer{NetDialer: &net.Dialer{Timeout: p.Timeout}, Config: &tls.Config{
		ServerName: host,
		MinVersion: tls.VersionTLS12,
		// Observation only: expired, self-signed, and not-yet-valid leaf
		// certificates must remain inspectable. No trust claim is made.
		InsecureSkipVerify: true, // #nosec G402 -- certificate inventory, not an application data channel.
	}}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return domain.Certificate{}, fmt.Errorf("TLS retrieval: %w", err)
	}
	defer conn.Close()
	state := conn.(*tls.Conn).ConnectionState()
	if len(state.PeerCertificates) == 0 {
		return domain.Certificate{}, fmt.Errorf("peer did not present a certificate")
	}
	leaf := state.PeerCertificates[0]
	fingerprint := sha256.Sum256(leaf.Raw)
	ips := make([]string, 0, len(leaf.IPAddresses))
	for _, ip := range leaf.IPAddresses {
		ips = append(ips, ip.String())
	}
	return domain.Certificate{Fingerprint: hex.EncodeToString(fingerprint[:]), SerialNumber: leaf.SerialNumber.Text(16), Subject: leaf.Subject.String(), Issuer: leaf.Issuer.String(), DNSNames: append([]string{}, leaf.DNSNames...), IPAddresses: ips, NotBefore: leaf.NotBefore.UTC(), NotAfter: leaf.NotAfter.UTC()}, nil
}

type Repository interface {
	CheckService(context.Context, int64, string, time.Duration, store.Probe) error
	Due(context.Context, time.Duration) ([]int64, error)
}

type Monitor struct {
	Store    Repository
	Probe    store.Probe
	Interval time.Duration
	Logger   *slog.Logger
}

func (m *Monitor) Check(ctx context.Context, id int64, source string) error {
	return m.Store.CheckService(ctx, id, source, m.Interval, m.Probe)
}

// Run checks overdue services at startup, then polls at most once per minute.
// Each due check re-evaluates its deadline while holding the service row lock.
func (m *Monitor) Run(ctx context.Context) {
	poll := min(m.Interval, time.Minute)
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	for {
		m.sweep(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (m *Monitor) sweep(ctx context.Context) {
	ids, err := m.Store.Due(ctx, m.Interval)
	if err != nil {
		if ctx.Err() == nil {
			m.Logger.Error("list services due for monitoring", "error", err)
		}
		return
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		checkCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err = m.Check(checkCtx, id, "scheduled")
		cancel()
		if err != nil && ctx.Err() == nil {
			m.Logger.Warn("scheduled check could not be saved", "service_id", id, "error", err)
		}
	}
}
