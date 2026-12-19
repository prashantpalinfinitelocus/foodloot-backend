package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestDisableRateLimitsPassesEveryRequest(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Cleanup(func() { rateLimitsOff.Store(false) })
	r := gin.New()
	r.GET("/x", RateLimit(1, time.Minute), func(c *gin.Context) { c.Status(http.StatusOK) })
	hit := func() int {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))
		return w.Code
	}
	if hit() != http.StatusOK || hit() != http.StatusTooManyRequests {
		t.Fatal("limiter should reject the second request while enabled")
	}
	DisableRateLimits()
	for i := 0; i < 5; i++ {
		if got := hit(); got != http.StatusOK {
			t.Fatalf("request %d: got %d with limiters off", i, got)
		}
	}
}
