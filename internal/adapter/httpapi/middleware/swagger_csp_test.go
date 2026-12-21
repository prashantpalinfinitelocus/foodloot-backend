package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestSecurityHeadersSwaggerGetsItsOwnCSP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(SecurityHeaders())
	r.GET("/backend/api/v1/swagger/index.html", func(c *gin.Context) { c.String(http.StatusOK, "ui") })
	r.GET("/backend/api/v1/config", func(c *gin.Context) { c.String(http.StatusOK, "x") })

	docs := httptest.NewRecorder()
	r.ServeHTTP(docs, httptest.NewRequest(http.MethodGet, "/backend/api/v1/swagger/index.html", nil))
	csp := docs.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self' 'unsafe-inline'") || strings.Contains(csp, "unsafe-eval") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("swagger CSP = %q", csp)
	}

	api := httptest.NewRecorder()
	r.ServeHTTP(api, httptest.NewRequest(http.MethodGet, "/backend/api/v1/config", nil))
	if got := api.Header().Get("Content-Security-Policy"); !strings.HasPrefix(got, "default-src 'none'") {
		t.Fatalf("API CSP = %q, want the strict policy", got)
	}
}
