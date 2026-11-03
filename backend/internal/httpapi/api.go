package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"startup-kursach/backend/internal/config"
	"startup-kursach/backend/internal/domain"
	"startup-kursach/backend/internal/monitor"
	"startup-kursach/backend/internal/store"
)

type API struct {
	store   *store.Store
	monitor *monitor.Monitor
	auth    *auth
	logger  *slog.Logger
}

func New(db *store.Store, m *monitor.Monitor, c config.Config, logger *slog.Logger) (http.Handler, error) {
	a, err := newAuth(c)
	if err != nil {
		return nil, err
	}
	api := &API{store: db, monitor: m, auth: a, logger: logger}
	private := http.NewServeMux()
	private.HandleFunc("POST /api/v1/auth/logout", api.logout)
	private.HandleFunc("GET /api/v1/auth/me", func(w http.ResponseWriter, r *http.Request) {
		respond(w, 200, map[string]string{"username": a.username})
	})
	private.HandleFunc("GET /api/v1/services", api.list)
	private.HandleFunc("POST /api/v1/services", api.create)
	private.HandleFunc("GET /api/v1/services/{id}", api.get)
	private.HandleFunc("PATCH /api/v1/services/{id}", api.update)
	private.HandleFunc("POST /api/v1/services/{id}/check", api.check)
	private.HandleFunc("POST /api/v1/services/{id}/archive", api.archive)
	private.HandleFunc("PUT /api/v1/services/{id}/renewal", api.renewal)
	private.HandleFunc("GET /api/v1/services/{id}/checks", api.history("checks"))
	private.HandleFunc("GET /api/v1/services/{id}/certificates", api.history("certificates"))
	private.HandleFunc("GET /api/v1/services/{id}/events", api.history("events"))
	private.HandleFunc("GET /api/v1/dashboard", api.dashboard)
	private.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { failure(w, 404, "not_found", "endpoint not found") })
	public := http.NewServeMux()
	public.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { respond(w, 200, map[string]string{"status": "ok"}) })
	public.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := db.Pool.Ping(ctx); err != nil {
			failure(w, 503, "unavailable", "database is not ready")
			return
		}
		respond(w, 200, map[string]string{"status": "ready"})
	})
	public.HandleFunc("POST /api/v1/auth/login", api.login)
	public.Handle("/api/v1/", api.requireAuth(private))
	public.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { failure(w, 404, "not_found", "endpoint not found") })
	csrf := http.NewCrossOriginProtection()
	csrf.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		failure(w, 403, "cross_origin_request", "cross-origin mutations are not allowed")
	}))
	return api.middleware(csrf.Handler(public)), nil
}

func (api *API) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		defer func() {
			if recovered := recover(); recovered != nil {
				api.logger.Error("request panic", "panic", recovered)
				failure(w, 500, "internal_error", "request failed")
			}
		}()
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (api *API) create(w http.ResponseWriter, r *http.Request) {
	var input domain.CreateService
	if !decode(w, r, &input) {
		return
	}
	s, err := input.Validate()
	if err != nil {
		failure(w, 400, "validation_error", err.Error())
		return
	}
	s, err = api.store.Create(r.Context(), s)
	if err != nil {
		api.storeError(w, err)
		return
	}
	// The registry entry persists even if the remote endpoint cannot be reached.
	// Network failures are normal check results; persistence failures are errors.
	if err = api.monitor.Check(r.Context(), s.ID, "initial"); err != nil {
		api.logger.Error("initial check could not be saved", "service_id", s.ID, "error", err)
		w.Header().Set("Location", "/api/v1/services/"+strconv.FormatInt(s.ID, 10))
		respond(w, 201, map[string]any{"service": s, "warning": "Service saved; initial check could not be saved. Retry using the check endpoint."})
		return
	}
	s, err = api.store.Get(r.Context(), s.ID)
	if err != nil {
		api.storeError(w, err)
		return
	}
	w.Header().Set("Location", "/api/v1/services/"+strconv.FormatInt(s.ID, 10))
	respond(w, 201, map[string]any{"service": s})
}

func (api *API) get(w http.ResponseWriter, r *http.Request) {
	id, ok := serviceID(w, r)
	if !ok {
		return
	}
	s, err := api.store.Get(r.Context(), id)
	api.serviceResponse(w, s, err)
}
func (api *API) archive(w http.ResponseWriter, r *http.Request) {
	id, ok := serviceID(w, r)
	if !ok {
		return
	}
	s, err := api.store.Archive(r.Context(), id)
	api.serviceResponse(w, s, err)
}
func (api *API) check(w http.ResponseWriter, r *http.Request) {
	id, ok := serviceID(w, r)
	if !ok {
		return
	}
	if err := api.monitor.Check(r.Context(), id, "manual"); err != nil {
		api.storeError(w, err)
		return
	}
	s, err := api.store.Get(r.Context(), id)
	api.serviceResponse(w, s, err)
}
func (api *API) update(w http.ResponseWriter, r *http.Request) {
	id, ok := serviceID(w, r)
	if !ok {
		return
	}
	var input store.Patch
	if !decode(w, r, &input) {
		return
	}
	if input.Name == nil && input.Owner == nil && input.Notes == nil {
		failure(w, 400, "validation_error", "provide name, owner, or notes")
		return
	}
	for _, field := range []*string{input.Name, input.Owner, input.Notes} {
		if field != nil {
			*field = strings.TrimSpace(*field)
		}
	}
	s, err := api.store.Update(r.Context(), id, input)
	api.serviceResponse(w, s, err)
}
func (api *API) renewal(w http.ResponseWriter, r *http.Request) {
	id, ok := serviceID(w, r)
	if !ok {
		return
	}
	var input struct {
		Note string `json:"note"`
	}
	if !decode(w, r, &input) {
		return
	}
	input.Note = strings.TrimSpace(input.Note)
	if err := domain.ValidateText("renewal", "", input.Note); err != nil {
		failure(w, 400, "validation_error", err.Error())
		return
	}
	s, err := api.store.StartRenewal(r.Context(), id, input.Note)
	api.serviceResponse(w, s, err)
}

var validityStates = []string{"unknown", "not_yet_valid", "valid", "expiring", "critical", "expired"}
var checkStates = []string{"never_checked", "success", "error"}

func (api *API) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := pagination(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	search := strings.ToLower(strings.TrimSpace(q.Get("q")))
	if len(search) > 253 {
		failure(w, 400, "validation_error", "q must contain at most 253 bytes")
		return
	}
	validity, checkStatus := q.Get("validity"), q.Get("check_status")
	if validity != "" && !slices.Contains(validityStates, validity) || checkStatus != "" && !slices.Contains(checkStates, checkStatus) {
		failure(w, 400, "validation_error", "invalid validity or check_status filter")
		return
	}
	archived := false
	var err error
	if q.Has("archived") {
		archived, err = strconv.ParseBool(q.Get("archived"))
		if err != nil {
			failure(w, 400, "validation_error", "archived must be true or false")
			return
		}
	}
	var renewal *bool
	if q.Has("renewal_in_progress") {
		parsed, err := strconv.ParseBool(q.Get("renewal_in_progress"))
		if err != nil {
			failure(w, 400, "validation_error", "renewal_in_progress must be true or false")
			return
		}
		renewal = &parsed
	}
	items, err := api.store.List(r.Context())
	if err != nil {
		api.internal(w, err)
		return
	}
	filtered := make([]domain.Service, 0)
	for _, s := range items {
		if (s.ArchivedAt != nil) != archived || (validity != "" && s.Validity != validity) || (checkStatus != "" && s.CheckStatus != checkStatus) || (renewal != nil && s.RenewalInProgress != *renewal) {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(s.Name), search) && !strings.Contains(s.Host, search) {
			continue
		}
		filtered = append(filtered, s)
	}
	total := len(filtered)
	start := min(offset, total)
	end := start + min(limit, total-start)
	respond(w, 200, map[string]any{"items": filtered[start:end], "total": total, "limit": limit, "offset": offset})
}

func (api *API) dashboard(w http.ResponseWriter, r *http.Request) {
	items, err := api.store.List(r.Context())
	if err != nil {
		api.internal(w, err)
		return
	}
	validity := map[string]int{}
	checks := map[string]int{}
	for _, v := range validityStates {
		validity[v] = 0
	}
	for _, v := range checkStates {
		checks[v] = 0
	}
	total, renewal := 0, 0
	for _, s := range items {
		if s.ArchivedAt != nil {
			continue
		}
		total++
		validity[s.Validity]++
		checks[s.CheckStatus]++
		if s.RenewalInProgress {
			renewal++
		}
	}
	respond(w, 200, map[string]any{"total_services": total, "by_validity": validity, "by_check_status": checks, "renewal_in_progress": renewal})
}

func (api *API) history(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := serviceID(w, r)
		if !ok {
			return
		}
		limit, offset, ok := pagination(w, r)
		if !ok {
			return
		}
		if _, err := api.store.Get(r.Context(), id); err != nil {
			api.storeError(w, err)
			return
		}
		var items any
		var err error
		switch kind {
		case "checks":
			items, err = api.store.Checks(r.Context(), id, limit+1, offset)
		case "certificates":
			items, err = api.store.Certificates(r.Context(), id, limit+1, offset)
		case "events":
			items, err = api.store.Events(r.Context(), id, limit+1, offset)
		}
		if err != nil {
			api.internal(w, err)
			return
		}
		var more bool
		switch v := items.(type) {
		case []domain.Check:
			more = len(v) > limit
			items = v[:min(len(v), limit)]
		case []domain.Certificate:
			more = len(v) > limit
			items = v[:min(len(v), limit)]
		case []domain.Event:
			more = len(v) > limit
			items = v[:min(len(v), limit)]
		}
		respond(w, 200, map[string]any{"items": items, "limit": limit, "offset": offset, "has_more": more})
	}
}

func (api *API) serviceResponse(w http.ResponseWriter, s domain.Service, err error) {
	if err != nil {
		api.storeError(w, err)
		return
	}
	respond(w, 200, map[string]any{"service": s})
}
func serviceID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		failure(w, 400, "validation_error", "id must be a positive integer")
		return 0, false
	}
	return id, true
}
func pagination(w http.ResponseWriter, r *http.Request) (int, int, bool) {
	limit, offset := 50, 0
	var err error
	if r.URL.Query().Has("limit") {
		limit, err = strconv.Atoi(r.URL.Query().Get("limit"))
		if err != nil || limit < 1 || limit > 100 {
			failure(w, 400, "validation_error", "limit must be between 1 and 100")
			return 0, 0, false
		}
	}
	if r.URL.Query().Has("offset") {
		offset, err = strconv.Atoi(r.URL.Query().Get("offset"))
		if err != nil || offset < 0 {
			failure(w, 400, "validation_error", "offset must be a nonnegative integer")
			return 0, 0, false
		}
	}
	return limit, offset, true
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		failure(w, 415, "unsupported_media_type", "Content-Type must be application/json")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	d := json.NewDecoder(r.Body)
	var raw json.RawMessage
	if err = d.Decode(&raw); err != nil {
		failure(w, 400, "invalid_json", "provide a JSON object with supported fields (maximum 16 KiB)")
		return false
	}
	if err = d.Decode(&struct{}{}); err != io.EOF {
		failure(w, 400, "invalid_json", "body must contain exactly one JSON object")
		return false
	}
	if len(raw) == 0 || raw[0] != '{' {
		failure(w, 400, "invalid_json", "body must be a JSON object")
		return false
	}
	object := json.NewDecoder(bytes.NewReader(raw))
	object.DisallowUnknownFields()
	if err = object.Decode(dst); err != nil {
		failure(w, 400, "invalid_json", "provide a JSON object with supported fields")
		return false
	}
	return true
}

func (api *API) storeError(w http.ResponseWriter, err error) {
	var validation *store.ValidationError
	switch {
	case errors.Is(err, domain.ErrNotFound):
		failure(w, 404, "not_found", err.Error())
	case errors.Is(err, domain.ErrDuplicate):
		failure(w, 409, "duplicate_service", err.Error())
	case errors.Is(err, domain.ErrArchived):
		failure(w, 409, "archived_service", err.Error())
	case errors.Is(err, domain.ErrBusy):
		failure(w, 409, "service_busy", err.Error())
	case errors.As(err, &validation):
		failure(w, 400, "validation_error", validation.Error())
	default:
		api.internal(w, err)
	}
}
func (api *API) internal(w http.ResponseWriter, err error) {
	api.logger.Error("API operation failed", "error", err)
	failure(w, 500, "internal_error", "the operation could not be completed")
}
func failure(w http.ResponseWriter, status int, code, message string) {
	respond(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}
func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
