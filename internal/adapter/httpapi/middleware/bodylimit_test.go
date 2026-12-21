package middleware

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestBodyLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(BodyLimit(10, "/upload"))
	read := func(c *gin.Context) {
		if _, err := io.ReadAll(c.Request.Body); err != nil {
			c.Status(http.StatusRequestEntityTooLarge)
			return
		}
		c.Status(http.StatusOK)
	}
	r.POST("/x", read)
	r.POST("/upload", read)
	for _, tc := range []struct {
		name, path string
		size       int64 // declared length; -1 = chunked
		want       int
	}{
		{"small body", "/x", 5, 200},
		{"declared too large", "/x", 11, 413},
		{"chunked body over the cap fails while reading", "/x", -1, 413},
		{"exempt route keeps its own limit", "/upload", 11, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := strings.Repeat("a", 11)
			if tc.size == 5 {
				body = "aaaaa"
			}
			req := httptest.NewRequest("POST", tc.path, strings.NewReader(body))
			req.ContentLength = tc.size
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("got %d want %d", w.Code, tc.want)
			}
			if tc.name == "declared too large" && !strings.Contains(w.Body.String(), "PAYLOAD_TOO_LARGE") {
				t.Errorf("not the standard envelope: %s", w.Body.String())
			}
		})
	}
}
