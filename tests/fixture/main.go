// This executable serves disposable certificates for Compose acceptance tests.
// Its control API is exposed only on loopback by tests/compose.yaml.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"sync/atomic"
	"time"
)

type endpoint struct {
	certificate atomic.Pointer[tls.Certificate]
	unavailable atomic.Bool
}

func certificate(profile string) (*tls.Certificate, error) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	before, after := now.Add(-24*time.Hour), now.Add(90*24*time.Hour)
	switch profile {
	case "expiring":
		after = now.Add(20 * 24 * time.Hour)
	case "critical":
		after = now.Add(3 * 24 * time.Hour)
	case "expired":
		before, after = now.Add(-90*24*time.Hour), now.Add(-24*time.Hour)
	case "not_yet_valid":
		before = now.Add(24 * time.Hour)
	}
	template := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: "Compose fixture: " + profile},
		DNSNames:  []string{"fixture", "localhost"},
		NotBefore: before, NotAfter: after,
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, public, private)
	if err != nil {
		return nil, err
	}
	return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: private}, nil
}

func serve(port int, profile string) (*endpoint, error) {
	cert, err := certificate(profile)
	if err != nil {
		return nil, err
	}
	e := &endpoint{}
	e.certificate.Store(cert)
	listener, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return nil, err
	}
	config := &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		if e.unavailable.Load() {
			return nil, fmt.Errorf("fixture is intentionally unavailable")
		}
		return e.certificate.Load(), nil
	}}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
				_ = tls.Server(conn, config).Handshake()
			}()
		}
	}()
	return e, nil
}

func main() {
	profiles := []string{"valid", "expiring", "critical", "expired", "not_yet_valid", "rotating"}
	var rotating *endpoint
	for i, profile := range profiles {
		e, err := serve(8443+i, profile)
		if err != nil {
			log.Fatal(err)
		}
		if profile == "rotating" {
			rotating = e
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ready"})
	})
	mux.HandleFunc("POST /rotate", func(w http.ResponseWriter, r *http.Request) {
		cert, err := certificate("critical")
		if err != nil {
			http.Error(w, "certificate generation failed", 500)
			return
		}
		rotating.certificate.Store(cert)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /fail", func(w http.ResponseWriter, r *http.Request) {
		rotating.unavailable.Store(true)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /restore", func(w http.ResponseWriter, r *http.Request) {
		rotating.unavailable.Store(false)
		w.WriteHeader(http.StatusNoContent)
	})
	server := &http.Server{Addr: ":8081", Handler: mux, ReadHeaderTimeout: 3 * time.Second}
	log.Fatal(server.ListenAndServe())
}
