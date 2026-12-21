package middleware

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/httpapi/dto"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// securityHeaders go on every response of the API, errors, 404s, 405s and 429s included. The API only ever answers
// JSON, so the CSP forbids everything.
var securityHeaders = [][2]string{
	{"X-Content-Type-Options", "nosniff"},
	{"X-Frame-Options", "DENY"},
	{"Referrer-Policy", "no-referrer"},
	{"Cache-Control", "no-store, no-cache, must-revalidate, max-age=0"},
	{"Pragma", "no-cache"},
	{"Expires", "0"},
	{"Strict-Transport-Security", "max-age=31536000; includeSubDomains"},
	{"Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'"},
	{"Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=(), interest-cohort=()"},
	{"Cross-Origin-Opener-Policy", "same-origin"},
	{"Cross-Origin-Resource-Policy", "same-site"},
	{"X-Permitted-Cross-Domain-Policies", "none"},
}

// swaggerCSP is for the API docs page only: Swagger UI runs an inline bootstrap script and styles, so those two are allowed
// there, but nothing else is (no eval, no remote scripts, no framing, calls only to this origin).
const swaggerCSP = "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; " +
	"connect-src 'self'; font-src 'self' data:; object-src 'none'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'"

// SecurityHeaders sets the full header set. The Swagger UI page (served only where SWAGGER_ENABLED is on) swaps the strict
// CSP for swaggerCSP, which is the least it needs to work.
func SecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		for _, kv := range securityHeaders {
			h.Set(kv[0], kv[1])
		}
		if strings.Contains(c.Request.URL.Path, "/swagger/") {
			h.Set("Content-Security-Policy", swaggerCSP)
		}
		c.Next()
	}
}

// HostAllowList answers 400 for a Host header that is not one of ours, so a forged Host (or X-Forwarded-Host, which
// is never read) cannot steer links or caches. Loopback is always allowed for health probes. An empty list turns the
// check off (local development).
func HostAllowList(hosts []string) gin.HandlerFunc {
	if len(hosts) == 0 {
		return func(c *gin.Context) { c.Next() }
	}
	allowed := map[string]bool{"localhost": true, "127.0.0.1": true, "::1": true}
	for _, h := range hosts {
		allowed[strings.ToLower(strings.TrimSpace(h))] = true
	}
	return func(c *gin.Context) {
		host := strings.ToLower(c.Request.Host)
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if !allowed[strings.Trim(host, "[]")] {
			c.AbortWithStatusJSON(http.StatusBadRequest, dto.Envelope{Error: &dto.ErrorBody{Code: string(domain.CodeInvalidInput), Message: "invalid host"}})
			return
		}
		c.Next()
	}
}

// MethodNotAllowed answers a known path called with the wrong method (gin sets the Allow header).
func MethodNotAllowed(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusMethodNotAllowed, dto.Envelope{Error: &dto.ErrorBody{Code: "METHOD_NOT_ALLOWED", Message: "method not allowed on this route"}})
}

// RateLimitConfig is the blanket limit every API call counts against: reads (GET, HEAD) and writes (everything else)
// are counted apart, per client and per window.
type RateLimitConfig struct {
	Reads, Writes int
	// InternalReads and InternalWrites are the larger allowance for our own website calling the API on a visitor's behalf
	// (one page view makes many API calls). It applies only to requests that carry the shared internal key.
	InternalReads, InternalWrites int
	Window                        time.Duration
}

func isRead(method string) bool { return method == http.MethodGet || method == http.MethodHead }

// exemptFromBlanket lists the routes that keep their own limits: probes, analytics events and CORS preflights.
func exemptFromBlanket(c *gin.Context) bool {
	if c.Request.Method == http.MethodOptions {
		return true
	}
	p := c.Request.URL.Path
	return strings.HasSuffix(p, "/healthz") || strings.HasSuffix(p, "/readyz") || strings.Contains(p, "/track/") || strings.Contains(p, "/swagger/")
}

// BlanketRateLimit limits every API call by client IP: 90 reads and 10 writes a minute by default. Pair it with
// BlanketRateLimitPerUser after the auth middleware so one signed-in user is limited whatever address it comes from.
func BlanketRateLimit(cfg RateLimitConfig) gin.HandlerFunc {
	return blanket(cfg, func(c *gin.Context) string { return "ip:" + ClientIP(c) })
}

// BlanketRateLimitPerUser is the same limit keyed by the signed-in user (or admin); put it after RequireUser/RequireAdmin.
func BlanketRateLimitPerUser(cfg RateLimitConfig, id func(*gin.Context) string) gin.HandlerFunc {
	return blanket(cfg, func(c *gin.Context) string { return "user:" + id(c) })
}

func blanket(cfg RateLimitConfig, who func(*gin.Context) string) gin.HandlerFunc {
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
		if rateLimitsOff.Load() || exemptFromBlanket(c) || cfg.Reads <= 0 && cfg.Writes <= 0 {
			c.Next()
			return
		}
		reads, writes, tier := cfg.Reads, cfg.Writes, "p"
		if c.GetBool(internalKey) && cfg.InternalReads > 0 && cfg.InternalWrites > 0 {
			reads, writes, tier = cfg.InternalReads, cfg.InternalWrites, "i"
		}
		limit, class := writes, "w"
		if isRead(c.Request.Method) {
			limit, class = reads, "r"
		}
		class += tier
		now := time.Now()
		key := who(c) + "|" + class
		mu.Lock()
		if now.Sub(swept) > cfg.Window {
			for k, b := range buckets {
				if now.After(b.reset) {
					delete(buckets, k)
				}
			}
			swept = now
		}
		b := buckets[key]
		if b == nil || now.After(b.reset) {
			b = &bucket{reset: now.Add(cfg.Window)}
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

// RequireHTTPS sends plain-HTTP requests (the load balancer reports them in X-Forwarded-Proto) to the same address over
// HTTPS. Calls from our own services and from Cloud Run itself arrive as https or without the header and pass through.
func RequireHTTPS() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetHeader("X-Forwarded-Proto") == "http" {
			host := c.Request.Host
			if host == "" || strings.ContainsAny(host, "/\\@ \r\n") {
				c.AbortWithStatus(http.StatusBadRequest)
				return
			}
			c.Redirect(http.StatusPermanentRedirect, "https://"+host+c.Request.URL.RequestURI())
			c.Abort()
			return
		}
		c.Next()
	}
}

const internalKey = "internalCaller"

// InternalCaller marks requests that carry our shared internal key (the website calling the API for a visitor) so the
// blanket limiter gives them the internal allowance. The key is compared as MACs in constant time; an empty configured
// key marks nothing, so an unset key never opens a door.
func InternalCaller(key string) gin.HandlerFunc {
	if key == "" {
		return func(c *gin.Context) { c.Next() }
	}
	macKey := make([]byte, 32)
	if _, err := rand.Read(macKey); err != nil {
		panic("internal caller middleware: no randomness: " + err.Error())
	}
	mac := func(v string) []byte {
		h := hmac.New(sha256.New, macKey)
		h.Write([]byte(v))
		return h.Sum(nil)
	}
	want := mac(key)
	return func(c *gin.Context) {
		if got := c.GetHeader("X-Internal-Key"); got != "" && subtle.ConstantTimeCompare(mac(got), want) == 1 {
			c.Set(internalKey, true)
		}
		c.Next()
	}
}
