package api

import (
	"crypto/subtle"
	"net/http"
	"strings"
	"sync"
	"time"
)

// AuthConfig configures scoped API key authentication and per-key token-bucket rate limiting.
type AuthConfig struct {
	DevOpenRead     bool
	AdminKey        string
	ReadKeys        map[string]string // key -> service name
	RateLimitPerMin int               // per read key; default 120 when <= 0
	Burst           int               // token bucket burst; default 30 when <= 0
}

type tokenBucket struct {
	tokens float64
	last   time.Time
}

// AuthGuard enforces constant-time scoped key verification and rate limiting.
type AuthGuard struct {
	cfg     AuthConfig
	mu      sync.Mutex
	buckets map[string]*tokenBucket
	rate    float64 // tokens per second
	burst   float64
}

func NewAuthGuard(cfg AuthConfig) *AuthGuard {
	rpm := cfg.RateLimitPerMin
	if rpm <= 0 {
		rpm = 120
	}
	burst := cfg.Burst
	if burst <= 0 {
		burst = 30
	}
	return &AuthGuard{
		cfg:     cfg,
		buckets: make(map[string]*tokenBucket),
		rate:    float64(rpm) / 60.0,
		burst:   float64(burst),
	}
}

func extractAPIKey(r *http.Request) string {
	if k := strings.TrimSpace(r.Header.Get("X-API-Key")); k != "" {
		return k
	}
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	if q := strings.TrimSpace(r.URL.Query().Get("api_key")); q != "" {
		return q
	}
	return ""
}

func constEq(a, b string) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func (g *AuthGuard) matchReadKey(provided string) (string, bool) {
	if provided == "" {
		return "", false
	}
	for k, svc := range g.cfg.ReadKeys {
		if constEq(provided, k) {
			return svc, true
		}
	}
	// Admin key is also accepted for read endpoints.
	if g.cfg.AdminKey != "" && constEq(provided, g.cfg.AdminKey) {
		return "admin", true
	}
	return "", false
}

func (g *AuthGuard) allowRate(bucketID string) bool {
	now := time.Now()
	g.mu.Lock()
	defer g.mu.Unlock()
	b, ok := g.buckets[bucketID]
	if !ok {
		g.buckets[bucketID] = &tokenBucket{tokens: g.burst - 1.0, last: now}
		return true
	}
	elapsed := now.Sub(b.last).Seconds()
	b.last = now
	b.tokens += elapsed * g.rate
	if b.tokens > g.burst {
		b.tokens = g.burst
	}
	if b.tokens < 1.0 {
		return false
	}
	b.tokens -= 1.0
	return true
}

// RequireRead wraps read-only endpoints (allows anonymous when DevOpenRead is true).
func (g *AuthGuard) RequireRead(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		provided := extractAPIKey(r)
		if provided == "" && g.cfg.DevOpenRead {
			w.Header().Set("X-WorldPulse-Service", "dev-open")
			next(w, r)
			return
		}
		svc, ok := g.matchReadKey(provided)
		if !ok {
			if provided == "" {
				writeJSONError(w, http.StatusUnauthorized, "missing API key")
				return
			}
			writeJSONError(w, http.StatusForbidden, "invalid read API key")
			return
		}
		if svc != "admin" && !g.allowRate(svc) {
			w.Header().Set("Retry-After", "5")
			writeJSONError(w, http.StatusTooManyRequests, "rate limit exceeded for service "+svc)
			return
		}
		w.Header().Set("X-WorldPulse-Service", svc)
		next(w, r)
	}
}

// RequireAdmin strictly enforces the Admin Control Key (never bypassed by DevOpenRead).
func (g *AuthGuard) RequireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if g.cfg.AdminKey == "" {
			writeJSONError(w, http.StatusForbidden, "admin API disabled: no admin key configured")
			return
		}
		provided := extractAPIKey(r)
		if provided == "" {
			writeJSONError(w, http.StatusUnauthorized, "missing admin API key")
			return
		}
		if !constEq(provided, g.cfg.AdminKey) {
			writeJSONError(w, http.StatusForbidden, "invalid admin API key")
			return
		}
		w.Header().Set("X-WorldPulse-Service", "admin")
		next(w, r)
	}
}
