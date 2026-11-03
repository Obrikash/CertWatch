package monitor_test

import (
	"context"
	"io"
	"log/slog"
	"net"
	"strconv"
	"testing"
	"time"

	"startup-kursach/backend/internal/monitor"
	"startup-kursach/backend/internal/store"
	"startup-kursach/backend/internal/testutil"
)

func TestProbeObservesUntrustedAndExpiredCertificate(t *testing.T) {
	now := time.Now().UTC()
	server := testutil.TLS(t, testutil.Certificate(t, now.Add(-48*time.Hour), now.Add(-time.Hour)))
	probe := monitor.TLSProbe{Timeout: time.Second}
	cert, err := probe.Probe(context.Background(), server.Host, server.Port)
	if err != nil {
		t.Fatal(err)
	}
	if len(cert.Fingerprint) != 64 || cert.SerialNumber == "" || len(cert.DNSNames) != 2 || len(cert.IPAddresses) != 1 || !cert.NotAfter.Before(now) {
		t.Fatalf("incomplete certificate: %+v", cert)
	}
	server.Replace(testutil.Certificate(t, now.Add(time.Hour), now.Add(30*24*time.Hour)))
	next, err := probe.Probe(context.Background(), server.Host, server.Port)
	if err != nil {
		t.Fatal(err)
	}
	if cert.Fingerprint == next.Fingerprint || !next.NotBefore.After(now) {
		t.Fatalf("replacement not observed: %+v", next)
	}
}

func TestProbeTimeout(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	done := make(chan struct{})
	defer close(done)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		<-done
	}()
	host, port, _ := net.SplitHostPort(listener.Addr().String())
	p, _ := strconv.Atoi(port)
	start := time.Now()
	_, err = (monitor.TLSProbe{Timeout: 100 * time.Millisecond}).Probe(context.Background(), host, p)
	if err == nil || time.Since(start) > time.Second {
		t.Fatalf("timeout not enforced: %v (%s)", err, time.Since(start))
	}
}

type fakeRepository struct{ checked chan string }

func (f *fakeRepository) Due(context.Context, time.Duration) ([]int64, error) {
	return []int64{42}, nil
}
func (f *fakeRepository) CheckService(ctx context.Context, id int64, source string, interval time.Duration, probe store.Probe) error {
	f.checked <- source
	return nil
}
func TestSchedulerRunsImmediatelyAndStops(t *testing.T) {
	repo := &fakeRepository{checked: make(chan string, 1)}
	m := &monitor.Monitor{Store: repo, Interval: time.Hour, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); m.Run(ctx) }()
	select {
	case source := <-repo.checked:
		if source != "scheduled" {
			t.Fatal(source)
		}
	case <-time.After(time.Second):
		t.Fatal("startup sweep did not run")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("scheduler did not stop")
	}
}
