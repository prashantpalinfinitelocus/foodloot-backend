package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func limitedRouter(userOf func(*http.Request) string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set(userIDKey, userOf(c.Request)) })
	r.POST("/redeem", RateLimitPerUser(3, time.Minute), func(c *gin.Context) { c.Status(http.StatusOK) })
	return r
}

func hit(r http.Handler, ip string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/redeem", nil)
	req.RemoteAddr = ip + ":1234"
	r.ServeHTTP(w, req)
	return w
}

func TestRateLimitPerUserCountsTheUserNotTheIP(t *testing.T) {
	r := limitedRouter(func(req *http.Request) string { return req.Header.Get("X-Test-User") })
	do := func(user, ip string) int {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/redeem", nil)
		req.Header.Set("X-Test-User", user)
		req.RemoteAddr = ip + ":1"
		r.ServeHTTP(w, req)
		return w.Code
	}
	for i := 0; i < 3; i++ {
		assert.Equal(t, http.StatusOK, do("alice", "10.0.0.1"))
	}
	assert.Equal(t, http.StatusTooManyRequests, do("alice", "10.0.0.1"), "the fourth in a minute is refused")
	assert.Equal(t, http.StatusTooManyRequests, do("alice", "10.0.0.2"), "changing IP does not reset a user's allowance")
	assert.Equal(t, http.StatusOK, do("bob", "10.0.0.1"), "another user on the same IP is untouched")
}

func TestRateLimitPerUserSendsRetryAfter(t *testing.T) {
	r := limitedRouter(func(*http.Request) string { return "carol" })
	for i := 0; i < 3; i++ {
		hit(r, "10.0.0.9")
	}
	w := hit(r, "10.0.0.9")
	assert.Equal(t, http.StatusTooManyRequests, w.Code)
	assert.NotEmpty(t, w.Header().Get("Retry-After"))
}

func TestRequireAPIKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	build := func(key string) *gin.Engine {
		r := gin.New()
		r.POST("/ops", RequireAPIKey(key), func(c *gin.Context) { c.Status(http.StatusOK) })
		return r
	}
	call := func(r *gin.Engine, header string) int {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/ops", nil)
		if header != "" {
			req.Header.Set(APIKeyHeader, header)
		}
		r.ServeHTTP(w, req)
		return w.Code
	}
	r := build("correct-horse-battery-staple-key")
	assert.Equal(t, http.StatusOK, call(r, "correct-horse-battery-staple-key"))
	assert.Equal(t, http.StatusUnauthorized, call(r, ""), "no key")
	assert.Equal(t, http.StatusUnauthorized, call(r, "correct-horse-battery-staple-ke"), "a prefix of the key")
	assert.Equal(t, http.StatusUnauthorized, call(r, "wrong"))
	assert.Equal(t, http.StatusUnauthorized, call(build(""), ""), "an unset key never admits anyone")
}
