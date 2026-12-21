package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func engine(mw ...gin.HandlerFunc) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.HandleMethodNotAllowed = true
	r.Use(append([]gin.HandlerFunc{SecurityHeaders()}, mw...)...)
	r.NoMethod(MethodNotAllowed)
	r.GET("/x", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.POST("/x", func(c *gin.Context) { c.Status(http.StatusOK) })
	return r
}

func do(r *gin.Engine, method, path, host string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if host != "" {
		req.Host = host
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestSecurityHeadersOnEveryResponse(t *testing.T) {
	r := engine()
	for _, tc := range []struct {
		method, path string
		code         int
	}{{"GET", "/x", 200}, {"GET", "/missing", 404}, {"DELETE", "/x", 405}} {
		w := do(r, tc.method, tc.path, "")
		if w.Code != tc.code {
			t.Fatalf("%s %s: got %d want %d", tc.method, tc.path, w.Code, tc.code)
		}
		for _, h := range []string{"Content-Security-Policy", "Strict-Transport-Security", "X-Frame-Options", "X-Content-Type-Options", "Cache-Control", "Referrer-Policy", "Permissions-Policy", "Cross-Origin-Opener-Policy", "Cross-Origin-Resource-Policy"} {
			if w.Header().Get(h) == "" {
				t.Errorf("%s %s (%d): missing %s", tc.method, tc.path, w.Code, h)
			}
		}
	}
	if allow := do(r, "DELETE", "/x", "").Header().Get("Allow"); allow == "" {
		t.Error("405 without an Allow header")
	}
}

func TestHostAllowList(t *testing.T) {
	r := engine(HostAllowList([]string{"host1.example.com", "host2.example.com"}))
	for host, want := range map[string]int{
		"host1.example.com": 200, "host1.example.com:443": 200, "host2.example.com": 200, "localhost:8080": 200,
		"evil.example": 400, "host1.example.com.evil.com": 400,
	} {
		if got := do(r, "GET", "/x", host).Code; got != want {
			t.Errorf("host %q: got %d want %d", host, got, want)
		}
	}
	open := engine(HostAllowList(nil))
	if do(open, "GET", "/x", "anything.example").Code != 200 {
		t.Error("an empty list should allow any host")
	}
}

func TestBlanketRateLimitCountsReadsAndWritesApart(t *testing.T) {
	r := engine(BlanketRateLimit(RateLimitConfig{Reads: 3, Writes: 2, Window: time.Minute}))
	for i, want := range []int{200, 200, 200, 429} {
		if got := do(r, "GET", "/x", "").Code; got != want {
			t.Errorf("read %d: got %d want %d", i+1, got, want)
		}
	}
	for i, want := range []int{200, 200, 429} {
		w := do(r, "POST", "/x", "")
		if w.Code != want {
			t.Errorf("write %d: got %d want %d", i+1, w.Code, want)
		}
		if want == 429 && w.Header().Get("Retry-After") == "" {
			t.Error("429 without Retry-After")
		}
	}
	if w := do(r, "GET", "/x", ""); w.Header().Get("Content-Security-Policy") == "" {
		t.Error("a 429 must still carry the security headers")
	}
}

func TestRequireHTTPSRedirectsOnlyPlainHTTP(t *testing.T) {
	r := engine(HostAllowList([]string{"host1.example.com"}), RequireHTTPS())
	req := httptest.NewRequest("GET", "/x?a=1", nil)
	req.Host = "host1.example.com"
	req.Header.Set("X-Forwarded-Proto", "http")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 308 || w.Header().Get("Location") != "https://host1.example.com/x?a=1" {
		t.Fatalf("got %d %q", w.Code, w.Header().Get("Location"))
	}
	if w.Header().Get("Strict-Transport-Security") == "" {
		t.Error("the redirect still carries the security headers")
	}
	req2 := httptest.NewRequest("GET", "/x", nil)
	req2.Host = "host1.example.com"
	req2.Header.Set("X-Forwarded-Proto", "https")
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req2)
	if w2.Code != 200 {
		t.Fatalf("https request got %d", w2.Code)
	}
}

func TestInternalKeyGetsTheLargerAllowanceAndNoOneElseDoes(t *testing.T) {
	cfg := RateLimitConfig{Reads: 2, Writes: 1, InternalReads: 5, InternalWrites: 3, Window: time.Minute}
	r := engine(InternalCaller("shared-secret"), BlanketRateLimit(cfg))
	get := func(key string) int {
		req := httptest.NewRequest("GET", "/x", nil)
		if key != "" {
			req.Header.Set("X-Internal-Key", key)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code
	}
	for i := 0; i < 5; i++ {
		if got := get("shared-secret"); got != 200 {
			t.Fatalf("internal read %d: got %d", i+1, got)
		}
	}
	if get("shared-secret") != 429 {
		t.Error("the internal allowance is still a limit")
	}
	// Another visitor bucket is not needed: a wrong or missing key gets the public allowance (the same IP key is already spent
	// on the internal class, so use a fresh engine).
	r = engine(InternalCaller("shared-secret"), BlanketRateLimit(cfg))
	for i, want := range []int{200, 200, 429} {
		if got := get("wrong-key"); got != want {
			t.Errorf("wrong key read %d: got %d want %d", i+1, got, want)
		}
	}
	r = engine(InternalCaller(""), BlanketRateLimit(cfg))
	for i, want := range []int{200, 200, 429} {
		if got := get("shared-secret"); got != want {
			t.Errorf("no key configured, read %d: got %d want %d", i+1, got, want)
		}
	}
}
