package httpapi

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"sync"
	"time"

	"startup-kursach/backend/internal/config"
)

const cookieName = "certificate_monitor_session"

type auth struct {
	username       string
	passwordKey    []byte
	credentialHash [32]byte
	secure         bool
	ttl            time.Duration
	mu             sync.Mutex
	tokens         float64
	lastRefill     time.Time
}

func newAuth(c config.Config) (*auth, error) {
	key, err := passwordKey(c.AdminUsername, c.AdminPassword)
	if err != nil {
		return nil, err
	}
	return &auth{username: c.AdminUsername, passwordKey: key, credentialHash: sha256.Sum256(key), secure: c.CookieSecure, ttl: c.SessionTTL, tokens: 10, lastRefill: time.Now()}, nil
}

func passwordKey(username, password string) ([]byte, error) {
	return pbkdf2.Key(sha256.New, password, []byte("certificate-monitor/admin/v1/"+username), 600000, 32)
}

// A small global budget suits the single-admin MVP and does not trust proxy
// headers. It also bounds the CPU spent on password derivation.
func (a *auth) allowLogin() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	a.tokens = min(10, a.tokens+now.Sub(a.lastRefill).Seconds()/6)
	a.lastRefill = now
	if a.tokens < 1 {
		return false
	}
	a.tokens--
	return true
}

func (api *API) login(w http.ResponseWriter, r *http.Request) {
	if !api.auth.allowLogin() {
		w.Header().Set("Retry-After", "6")
		failure(w, 429, "rate_limited", "too many login attempts; try again shortly")
		return
	}
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decode(w, r, &input) {
		return
	}
	if len(input.Username) > 200 || len(input.Password) > 128 {
		failure(w, 401, "invalid_credentials", "invalid username or password")
		return
	}
	key, err := passwordKey(api.auth.username, input.Password)
	userHash, wantUser := sha256.Sum256([]byte(input.Username)), sha256.Sum256([]byte(api.auth.username))
	if err != nil || subtle.ConstantTimeCompare(key, api.auth.passwordKey)&subtle.ConstantTimeCompare(userHash[:], wantUser[:]) != 1 {
		failure(w, 401, "invalid_credentials", "invalid username or password")
		return
	}
	token := make([]byte, 32)
	if _, err = rand.Read(token); err != nil {
		api.internal(w, err)
		return
	}
	encoded := base64.RawURLEncoding.EncodeToString(token)
	hash := sha256.Sum256(token)
	expires := time.Now().UTC().Add(api.auth.ttl)
	if err = api.store.CreateSession(r.Context(), hash[:], api.auth.credentialHash[:], expires); err != nil {
		api.internal(w, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: encoded, Path: "/api/v1", HttpOnly: true, Secure: api.auth.secure, SameSite: http.SameSiteStrictMode, Expires: expires, MaxAge: int(api.auth.ttl.Seconds())})
	respond(w, 200, map[string]any{"username": api.auth.username, "expires_at": expires})
}

func sessionHash(r *http.Request) ([]byte, bool) {
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return nil, false
	}
	token, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil || len(token) != 32 {
		return nil, false
	}
	hash := sha256.Sum256(token)
	return hash[:], true
}

func (api *API) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hash, ok := sessionHash(r)
		if !ok {
			failure(w, 401, "unauthorized", "sign in to continue")
			return
		}
		valid, err := api.store.SessionValid(r.Context(), hash, api.auth.credentialHash[:])
		if err != nil {
			api.internal(w, err)
			return
		}
		if !valid {
			failure(w, 401, "unauthorized", "session has expired; sign in again")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (api *API) logout(w http.ResponseWriter, r *http.Request) {
	hash, _ := sessionHash(r)
	if err := api.store.DeleteSession(r.Context(), hash); err != nil {
		api.internal(w, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/api/v1", HttpOnly: true, Secure: api.auth.secure, SameSite: http.SameSiteStrictMode, MaxAge: -1, Expires: time.Unix(1, 0)})
	w.WriteHeader(http.StatusNoContent)
}
