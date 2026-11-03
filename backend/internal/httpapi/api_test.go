package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"startup-kursach/backend/internal/config"
	"startup-kursach/backend/internal/domain"
	"startup-kursach/backend/internal/httpapi"
	"startup-kursach/backend/internal/monitor"
	"startup-kursach/backend/internal/store"
	"startup-kursach/backend/internal/testutil"
)

type response struct {
	Service       domain.Service  `json:"service"`
	Items         json.RawMessage `json:"items"`
	Total         int             `json:"total"`
	HasMore       bool            `json:"has_more"`
	TotalServices int             `json:"total_services"`
	ByValidity    map[string]int  `json:"by_validity"`
	ByCheckStatus map[string]int  `json:"by_check_status"`
	Error         struct {
		Code string `json:"code"`
	} `json:"error"`
}

type client struct {
	t    *testing.T
	http *http.Client
	url  string
}

func (c client) request(method, path, body string, status int, headers ...string) response {
	c.t.Helper()
	req, err := http.NewRequest(method, c.url+path, strings.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		c.t.Fatal(err)
	}
	if res.StatusCode != status {
		c.t.Fatalf("%s %s: status %d, want %d: %s", method, path, res.StatusCode, status, raw)
	}
	var decoded response
	if len(raw) > 0 {
		if err = json.Unmarshal(raw, &decoded); err != nil {
			c.t.Fatalf("invalid response %s: %v", raw, err)
		}
	}
	return decoded
}
func (c client) login() {
	c.request("POST", "/api/v1/auth/login", `{"username":"admin","password":"integration-test-password"}`, 200)
}

func TestAPILifecycle(t *testing.T) {
	db := testutil.Database(t)
	ctx := context.Background()
	if err := store.Migrate(ctx, db.Pool); err != nil {
		t.Fatalf("migration not idempotent: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := &monitor.Monitor{Store: db, Probe: monitor.TLSProbe{Timeout: time.Second}.Probe, Interval: time.Hour, Logger: logger}
	cfg := config.Config{AdminUsername: "admin", AdminPassword: "integration-test-password", SessionTTL: time.Hour}
	handler, err := httpapi.New(db, m, cfg, logger)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	c := client{t: t, http: &http.Client{Jar: jar, Timeout: 10 * time.Second}, url: server.URL}
	c.request("GET", "/healthz", "", 200)
	c.request("GET", "/readyz", "", 200)
	for _, route := range []struct{ method, path string }{{"GET", "/services"}, {"POST", "/services"}, {"GET", "/services/1"}, {"PATCH", "/services/1"}, {"POST", "/services/1/check"}, {"POST", "/services/1/archive"}, {"PUT", "/services/1/renewal"}, {"GET", "/services/1/checks"}, {"GET", "/services/1/certificates"}, {"GET", "/services/1/events"}, {"GET", "/dashboard"}, {"GET", "/auth/me"}} {
		c.request(route.method, "/api/v1"+route.path, "", 401)
	}
	c.request("POST", "/api/v1/auth/login", `{"username":"admin","password":"wrong"}`, 401)
	c.request("POST", "/api/v1/auth/login", `{"username":"admin","password":"integration-test-password"}`, 403, "Origin", "https://untrusted.example")
	c.login()
	c.request("GET", "/api/v1/auth/me", "", 200)
	c.request("GET", "/api/v1/services", "", 200)
	c.request("POST", "/api/v1/services", `{"name":"bad","host":"https://example.org"}`, 400)
	c.request("POST", "/api/v1/services", `{"name":"bad","host":"example.org","port":0}`, 400)
	c.request("POST", "/api/v1/services", `{"name":"bad","host":"example.org","unknown":true}`, 400)
	c.request("POST", "/api/v1/services", `{} {}`, 400)
	c.request("POST", "/api/v1/services", `null`, 400)
	c.request("POST", "/api/v1/services", `[]`, 400)
	c.request("POST", "/api/v1/services", `{}`, 415, "Content-Type", "text/plain")
	c.request("POST", "/api/v1/services", `{"notes":"`+strings.Repeat("x", 17000)+`"}`, 400)
	c.request("GET", "/api/v1/services?limit=0", "", 400)
	c.request("GET", "/api/v1/services?offset=-1", "", 400)
	c.request("GET", "/api/v1/services?validity=broken", "", 400)
	c.request("GET", "/api/v1/services/nope", "", 400)
	c.request("GET", "/api/v1/services/99999", "", 404)
	now := time.Now().UTC()
	certA := testutil.Certificate(t, now.Add(-time.Hour), now.Add(90*24*time.Hour))
	endpoint := testutil.TLS(t, certA)
	body := fmt.Sprintf(`{"name":"Primary site","host":%q,"port":%d,"owner":"Team","notes":"Demo"}`, endpoint.Host, endpoint.Port)
	created := c.request("POST", "/api/v1/services", body, 201).Service
	if created.CurrentCertificate == nil || created.LastCheck == nil || created.Validity != "valid" || created.CheckStatus != "success" || created.LastCheck.Source != "initial" {
		t.Fatalf("initial check missing: %+v", created)
	}
	path := fmt.Sprintf("/api/v1/services/%d", created.ID)
	aID := created.CurrentCertificate.ID
	c.request("POST", "/api/v1/services", body, 409)
	c.request("PATCH", path, `{"host":"other.example"}`, 400)
	c.request("PATCH", path, `{"name":" "}`, 400)
	updated := c.request("PATCH", path, `{"name":" Production ","notes":"","owner":"Operations"}`, 200).Service
	if updated.Name != "Production" || updated.Notes != "" || updated.Owner != "Operations" || updated.Host != created.Host {
		t.Fatalf("bad edit: %+v", updated)
	}
	if c.request("GET", "/api/v1/services?q=PROD&validity=valid&check_status=success", "", 200).Total != 1 {
		t.Fatal("search/filter failed")
	}
	if c.request("GET", "/api/v1/services?validity=expired", "", 200).Total != 0 {
		t.Fatal("validity filter failed")
	}
	c.request("POST", path+"/check", "", 403, "Origin", "https://untrusted.example")
	c.request("PUT", path+"/renewal", `{"note":"Ticket 123"}`, 200)
	unchanged := c.request("POST", path+"/check", "", 200).Service
	if !unchanged.RenewalInProgress || unchanged.CurrentCertificate.ID != aID {
		t.Fatalf("same certificate cleared renewal: %+v", unchanged)
	}
	endpoint.Replace(testutil.Certificate(t, now.Add(-time.Hour), now.Add(2*24*time.Hour)))
	replaced := c.request("POST", path+"/check", "", 200).Service
	if replaced.RenewalInProgress || replaced.RenewalNote != "" || replaced.Validity != "critical" || replaced.CurrentCertificate.ID == aID {
		t.Fatalf("bad replacement state: %+v", replaced)
	}
	bID := replaced.CurrentCertificate.ID
	dashboard := c.request("GET", "/api/v1/dashboard", "", 200)
	if dashboard.TotalServices != 1 || dashboard.ByValidity["critical"] != 1 || dashboard.ByCheckStatus["success"] != 1 {
		t.Fatalf("bad dashboard: %+v", dashboard)
	}
	endpoint.Replace(certA)
	rolledBack := c.request("POST", path+"/check", "", 200).Service
	if rolledBack.CurrentCertificate.ID != aID || !rolledBack.CurrentCertificate.FirstSeenAt.Equal(created.CurrentCertificate.FirstSeenAt) {
		t.Fatal("rollback duplicated certificate version")
	}
	endpoint.Close()
	c.request("PUT", path+"/renewal", `{"note":"Investigating connection"}`, 200)
	failed := c.request("POST", path+"/check", "", 200).Service
	if failed.CheckStatus != "error" || failed.LastCheck.Error == "" || failed.CurrentCertificate.ID != aID || failed.Validity != "valid" || !failed.LastSuccessAt.Equal(*rolledBack.LastSuccessAt) || !failed.RenewalInProgress {
		t.Fatalf("failed check damaged prior state: %+v", failed)
	}
	var certs []domain.Certificate
	if err = json.Unmarshal(c.request("GET", path+"/certificates", "", 200).Items, &certs); err != nil {
		t.Fatal(err)
	}
	if len(certs) != 2 {
		t.Fatalf("want 2 unique versions, got %d", len(certs))
	}
	var events []domain.Event
	if err = json.Unmarshal(c.request("GET", path+"/events", "", 200).Items, &events); err != nil {
		t.Fatal(err)
	}
	replacements := 0
	for _, event := range events {
		if event.Kind == "certificate_replaced" {
			replacements++
			if event.PreviousCertificateID == nil || event.CertificateID == nil {
				t.Fatal("replacement references missing")
			}
			if *event.CertificateID == bID && (*event.PreviousCertificateID != aID || event.Note != "Ticket 123") {
				t.Fatalf("lost renewal history: %+v", event)
			}
		}
	}
	if replacements != 2 {
		t.Fatalf("want two transitions including rollback, got %d", replacements)
	}
	page := c.request("GET", path+"/checks?limit=2", "", 200)
	var checks []domain.Check
	if err = json.Unmarshal(page.Items, &checks); err != nil {
		t.Fatal(err)
	}
	if !page.HasMore || len(checks) != 2 || checks[0].Success {
		t.Fatal("check history pagination/order incorrect")
	}
	if c.request("GET", path+"/checks?offset=9999", "", 200).HasMore {
		t.Fatal("empty page has_more")
	}
	ids, err := db.Due(ctx, time.Hour)
	if err != nil || len(ids) != 0 {
		t.Fatalf("recent manual check still due: %v %v", ids, err)
	}
	if err = m.Check(ctx, created.ID, "scheduled"); err != nil {
		t.Fatal(err)
	}
	afterSkip, err := db.Get(ctx, created.ID)
	if err != nil || afterSkip.LastCheck.ID != failed.LastCheck.ID {
		t.Fatal("scheduled check ignored due time")
	}
	if _, err = db.Pool.Exec(ctx, `UPDATE checks SET checked_at=now()-interval '2 hours' WHERE id=$1`, failed.LastCheck.ID); err != nil {
		t.Fatal(err)
	}
	ids, err = db.Due(ctx, time.Hour)
	if err != nil || len(ids) != 1 {
		t.Fatalf("overdue service not selected: %v %v", ids, err)
	}
	if err = m.Check(ctx, created.ID, "scheduled"); err != nil {
		t.Fatal(err)
	}
	afterSchedule, err := db.Get(ctx, created.ID)
	if err != nil || afterSchedule.LastCheck.Source != "scheduled" {
		t.Fatal("scheduled check was not saved")
	}
	archived := c.request("POST", path+"/archive", "", 200).Service
	if archived.ArchivedAt == nil {
		t.Fatal("archive missing")
	}
	c.request("POST", path+"/archive", "", 200)
	c.request("POST", path+"/check", "", 409)
	c.request("PUT", path+"/renewal", `{"note":"x"}`, 409)
	c.request("PATCH", path, `{"name":"x"}`, 409)
	c.request("POST", "/api/v1/services", body, 409)
	if c.request("GET", "/api/v1/services", "", 200).Total != 0 || c.request("GET", "/api/v1/services?archived=true", "", 200).Total != 1 || c.request("GET", "/api/v1/dashboard", "", 200).TotalServices != 0 {
		t.Fatal("archive filters incorrect")
	}
	ids, err = db.Due(ctx, 0)
	if err != nil || len(ids) != 0 {
		t.Fatal("archived service still scheduled")
	}
	c.request("GET", path+"/events", "", 200)
	c.request("GET", path+"/certificates", "", 200)

	// Creating an unreachable service still records the failed initial check.
	otherBody := fmt.Sprintf(`{"name":"Offline","host":"localhost","port":%d}`, endpoint.Port)
	offline := c.request("POST", "/api/v1/services", otherBody, 201).Service
	if offline.CurrentCertificate != nil || offline.Validity != "unknown" || offline.CheckStatus != "error" {
		t.Fatalf("offline service state incorrect: %+v", offline)
	}
	c.request("POST", "/api/v1/auth/logout", "", 204)
	c.request("GET", "/api/v1/services", "", 401)
	c.login()
	if _, err = db.Pool.Exec(ctx, `UPDATE sessions SET expires_at=now()-interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	c.request("GET", "/api/v1/services", "", 401)
	c.login()
	cfg.AdminPassword = "a-different-admin-password"
	changed, err := httpapi.New(db, m, cfg, logger)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("GET", "http://example.test/api/v1/auth/me", nil)
	res, err := c.http.Get(server.URL + "/api/v1/auth/me")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	for _, cookie := range jar.Cookies(res.Request.URL) {
		request.AddCookie(cookie)
	}
	recorder := httptest.NewRecorder()
	changed.ServeHTTP(recorder, request)
	if recorder.Code != 401 {
		t.Fatal("credential change did not revoke sessions")
	}
}

func TestLoginRateLimit(t *testing.T) {
	// Invalid logins and CSRF checks never need a database connection.
	cfg := config.Config{AdminUsername: "admin", AdminPassword: "integration-test-password", SessionTTL: time.Hour, CookieSecure: true}
	handler, err := httpapi.New(nil, nil, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 11; i++ {
		// Rejected length avoids slow password derivation replenishing the bucket
		// under the race detector, keeping this an actual burst of requests.
		r := httptest.NewRequest("POST", "http://localhost/api/v1/auth/login", bytes.NewBufferString(`{"username":"admin","password":"`+strings.Repeat("x", 129)+`"}`))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		want := 401
		if i == 10 {
			want = 429
		}
		if w.Code != want {
			t.Fatalf("attempt %d: %d, want %d", i, w.Code, want)
		}
	}
}
