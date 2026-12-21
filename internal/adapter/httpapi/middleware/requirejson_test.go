package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func jsonEngine() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RequireJSON("/upload"))
	ok := func(c *gin.Context) { c.Status(http.StatusOK) }
	r.POST("/x", ok)
	r.PUT("/x", ok)
	r.PATCH("/x", ok)
	r.GET("/x", ok)
	r.POST("/upload", ok)
	return r
}

func TestRequireJSON(t *testing.T) {
	for _, tc := range []struct {
		name, method, path, contentType, body string
		want                                  int
	}{
		{"text/plain with a JSON body", "POST", "/x", "text/plain", `{"a":1}`, 415},
		{"no content type with a body", "POST", "/x", "", `{"a":1}`, 415},
		{"form body", "PUT", "/x", "application/x-www-form-urlencoded", "a=1", 415},
		{"multipart outside the allow-list", "PATCH", "/x", "multipart/form-data; boundary=b", "x", 415},
		{"junk content type", "POST", "/x", "json", "{}", 415},
		{"look-alike type", "POST", "/x", "application/jsonp", "{}", 415},
		{"plain JSON", "POST", "/x", "application/json", `{"a":1}`, 200},
		{"JSON with charset", "POST", "/x", "application/json; charset=utf-8", `{"a":1}`, 200},
		{"mixed case type", "PUT", "/x", "Application/JSON", `{"a":1}`, 200},
		{"empty body, any type", "POST", "/x", "text/plain", "", 200},
		{"GET is never checked", "GET", "/x", "text/plain", "", 200},
		{"allow-listed upload route", "POST", "/upload", "multipart/form-data; boundary=b", "x", 200},
		{"unknown route reaches the 404", "POST", "/nope", "text/plain", "x", 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			if tc.contentType != "" {
				req.Header.Set("Content-Type", tc.contentType)
			}
			w := httptest.NewRecorder()
			jsonEngine().ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("got %d want %d (%s)", w.Code, tc.want, w.Body.String())
			}
			if tc.want == 415 && !strings.Contains(w.Body.String(), "UNSUPPORTED_MEDIA_TYPE") {
				t.Errorf("not the standard error envelope: %s", w.Body.String())
			}
		})
	}
}

func TestRequireJSONChunkedBody(t *testing.T) {
	req := httptest.NewRequest("POST", "/x", strings.NewReader(`{"a":1}`))
	req.ContentLength = -1 // chunked: length unknown
	req.Header.Set("Content-Type", "text/plain")
	w := httptest.NewRecorder()
	jsonEngine().ServeHTTP(w, req)
	if w.Code != 415 {
		t.Fatalf("chunked text/plain: got %d want 415", w.Code)
	}
}
