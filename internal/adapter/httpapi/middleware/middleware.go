// Package middleware holds the cross-cutting HTTP concerns: request IDs, logging, recovery, CORS, security headers,
// authentication and rate limiting.
package middleware

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/httpapi/dto"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

const (
	requestIDKey = "request_id"
	userIDKey    = "user_id"
	adminKey     = "admin"
)

func RequestID(c *gin.Context) string { return c.GetString(requestIDKey) }

func UserID(c *gin.Context) string { return c.GetString(userIDKey) }

type AdminIdentity struct {
	ID    string
	Email string
	Role  domain.Role
}

func Admin(c *gin.Context) AdminIdentity {
	a, _ := c.Get(adminKey)
	id, _ := a.(AdminIdentity)
	return id
}

// WithRequestID accepts a sane inbound X-Request-ID (the load balancer's) or mints one, and echoes it back.
func WithRequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader("X-Request-ID")
		if l := len(id); l < 8 || l > 64 {
			b := make([]byte, 8)
			_, _ = rand.Read(b)
			id = hex.EncodeToString(b)
		}
		c.Set(requestIDKey, id)
		c.Header("X-Request-ID", id)
		c.Next()
	}
}

// AccessLog writes one structured line per request. It logs the route pattern, never the query string or body.
func AccessLog() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		route := c.FullPath()
		if route == "" {
			route = "unmatched"
		}
		level := slog.LevelInfo
		if c.Writer.Status() >= 500 {
			level = slog.LevelError
		}
		slog.Log(c.Request.Context(), level, "http", "method", domain.LogSafe(c.Request.Method), "route", domain.LogSafe(route), "status", c.Writer.Status(),
			"ms", time.Since(start).Milliseconds(), "ip", domain.LogSafe(ClientIP(c)), "request_id", domain.LogSafe(RequestID(c)))
	}
}

// Recover turns a panic into a 500 that leaks nothing.
func Recover() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if r := recover(); r != nil {
				slog.ErrorContext(c.Request.Context(), "panic", "panic", domain.LogSafe(fmt.Sprint(r)), "request_id", domain.LogSafe(RequestID(c)), "route", domain.LogSafe(c.FullPath()))
				c.AbortWithStatusJSON(http.StatusInternalServerError, dto.Envelope{Error: &dto.ErrorBody{Code: string(domain.CodeInternal), Message: "Something went wrong. Please try again."}})
			}
		}()
		c.Next()
	}
}

func SecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		c.Next()
	}
}

// CORS allows only the listed origins; credentials are not used, tokens travel in the Authorization header.
func CORS(allowed []string) gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin != "" && (slices.Contains(allowed, origin) || slices.Contains(allowed, "*")) {
			h := c.Writer.Header()
			h.Set("Access-Control-Allow-Origin", origin)
			h.Set("Vary", "Origin")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key, X-Request-ID")
			h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			h.Set("Access-Control-Expose-Headers", "X-Request-ID, Retry-After")
			h.Set("Access-Control-Max-Age", "600")
		}
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

func unauthorized(c *gin.Context, msg string) {
	c.AbortWithStatusJSON(http.StatusUnauthorized, dto.Envelope{Error: &dto.ErrorBody{Code: string(domain.CodeUnauthorized), Message: msg}})
}

func bearer(c *gin.Context) string {
	h := c.GetHeader("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// RequireUser admits only valid, unexpired user tokens.
func RequireUser(tokens port.TokenIssuer) gin.HandlerFunc {
	return func(c *gin.Context) {
		claims, err := tokens.Parse(bearer(c))
		if err != nil || claims.Kind != port.TokenUser {
			unauthorized(c, "please log in again")
			return
		}
		c.Set(userIDKey, claims.Subject)
		c.Next()
	}
}

// AdminLookup resolves an admin by ID so the role and active flag are always current, never trusted from the token.
type AdminLookup func(ctx context.Context, id string) (AdminIdentity, bool)

// RequireAdmin admits only admin tokens for an admin who is still active, and records who is acting.
func RequireAdmin(tokens port.TokenIssuer, lookup AdminLookup) gin.HandlerFunc {
	return func(c *gin.Context) {
		claims, err := tokens.Parse(bearer(c))
		if err != nil || claims.Kind != port.TokenAdmin {
			unauthorized(c, "admin login required")
			return
		}
		admin, active := lookup(c.Request.Context(), claims.Subject)
		if !active {
			unauthorized(c, "admin login required")
			return
		}
		c.Set(adminKey, admin)
		c.Next()
	}
}

// RequireUUIDQuery answers 400 when one of the named query parameters is present but not a UUID. These filters feed uuid
// columns, and a malformed value would otherwise reach the database and come back as a 500.
func RequireUUIDQuery(names ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		q := c.Request.URL.Query()
		for _, name := range names {
			if v := q.Get(name); v != "" {
				if _, err := uuid.Parse(v); err != nil {
					c.AbortWithStatusJSON(http.StatusBadRequest, dto.Envelope{Error: &dto.ErrorBody{Code: string(domain.CodeInvalidInput), Message: name + " must be a valid ID"}})
					return
				}
			}
		}
		c.Next()
	}
}

// RateLimit allows limit requests per client IP per window on the routes it wraps. State is per process: it blunts
// abuse on a single instance, while the OTP rules in the domain bound abuse across instances.
// rateLimitsOff turns every limiter into a pass-through. It exists for throwaway test stacks (DAST scans send tens of
// thousands of requests from one IP); config refuses it in production.
var rateLimitsOff atomic.Bool

// DisableRateLimits switches the per-route limiters off for this process.
func DisableRateLimits() { rateLimitsOff.Store(true) }

func RateLimit(limit int, window time.Duration) gin.HandlerFunc {
	return rateLimitBy(limit, window, func(c *gin.Context) string { return ClientIP(c) })
}

// RateLimitPerUser limits by the signed-in user, so it must run after the auth middleware.
func RateLimitPerUser(limit int, window time.Duration) gin.HandlerFunc {
	return rateLimitBy(limit, window, func(c *gin.Context) string { return "user:" + UserID(c) })
}

func rateLimitBy(limit int, window time.Duration, who func(*gin.Context) string) gin.HandlerFunc {
	type bucket struct {
		n     int
		reset time.Time
	}
	var (
		mu      sync.Mutex
		buckets = map[string]*bucket{}
		swept   = time.Now()
	)
	return func(c *gin.Context) {
		if rateLimitsOff.Load() {
			c.Next()
			return
		}
		now := time.Now()
		key := who(c) + "|" + c.FullPath()
		mu.Lock()
		if now.Sub(swept) > window {
			for k, b := range buckets {
				if now.After(b.reset) {
					delete(buckets, k)
				}
			}
			swept = now
		}
		b := buckets[key]
		if b == nil || now.After(b.reset) {
			b = &bucket{reset: now.Add(window)}
			buckets[key] = b
		}
		b.n++
		over, wait := b.n > limit, time.Until(b.reset)
		mu.Unlock()
		if over {
			c.Header("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
			c.AbortWithStatusJSON(http.StatusTooManyRequests, dto.Envelope{Error: &dto.ErrorBody{Code: string(domain.CodeTooManyRequests), Message: "too many requests, please slow down"}})
			return
		}
		c.Next()
	}
}

// APIKeyHeader carries the key that protects operations endpoints.
const APIKeyHeader = "X-API-Key" // #nosec G101 -- the name of an HTTP header, not a key

// RequireAPIKey admits only requests that present the configured key in X-API-Key. Both sides are hashed first so the comparison
// takes the same time whatever the key's length or how much of it matches.
func RequireAPIKey(key string) gin.HandlerFunc {
	// Both sides are MACed with a random per-process key, so the comparison takes the same time whatever the
	// header's length. Nothing is stored or reversible: the key never leaves memory.
	macKey := make([]byte, 32)
	if _, err := rand.Read(macKey); err != nil {
		panic("api key middleware: no randomness: " + err.Error())
	}
	mac := func(v string) []byte {
		h := hmac.New(sha256.New, macKey)
		h.Write([]byte(v))
		return h.Sum(nil)
	}
	want := mac(key)
	return func(c *gin.Context) {
		got := mac(c.GetHeader(APIKeyHeader))
		if key == "" || subtle.ConstantTimeCompare(got, want) != 1 {
			unauthorized(c, "a valid X-API-Key is required")
			return
		}
		c.Next()
	}
}
