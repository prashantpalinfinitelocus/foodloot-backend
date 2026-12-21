package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/httpapi/middleware"
)

type bindReq struct {
	Mobile string `json:"mobile" binding:"required,len=10"`
}

func bindEngine() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.BodyLimit(64))
	r.POST("/x", func(c *gin.Context) {
		var req bindReq
		if bind(c, &req) {
			c.JSON(http.StatusOK, gin.H{"mobile": req.Mobile})
		}
	})
	return r
}

func TestBindIsStrict(t *testing.T) {
	long := `{"mobile":"9876543210","pad":"` + strings.Repeat("a", 100) + `"}`
	for _, tc := range []struct {
		name, body string
		want       int
	}{
		{"exact fields", `{"mobile":"9876543210"}`, 200},
		{"trailing whitespace", "{\"mobile\":\"9876543210\"}\n  ", 200},
		{"unknown field", `{"mobile":"9876543210","extra":1}`, 400},
		{"trailing second object", `{"mobile":"9876543210"}{"mobile":"1234567890"}`, 400},
		{"trailing junk", `{"mobile":"9876543210"}}`, 400},
		{"validation still applies", `{"mobile":"123"}`, 400},
		{"not JSON", `mobile=1`, 400},
		{"empty body", ``, 400},
		{"over the body limit", long, 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/x", strings.NewReader(tc.body))
			req.ContentLength = -1 // let the reader, not a declared length, hit the limit
			w := httptest.NewRecorder()
			bindEngine().ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("got %d want %d (%s)", w.Code, tc.want, w.Body.String())
			}
			if tc.want == 413 && !strings.Contains(w.Body.String(), "PAYLOAD_TOO_LARGE") {
				t.Errorf("not the standard envelope: %s", w.Body.String())
			}
		})
	}
}

func TestDescribeBindErrorForUnknownField(t *testing.T) {
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/x", strings.NewReader(`{"mobile":"9876543210","extra":1}`))
	bindEngine().ServeHTTP(w, req)
	if !strings.Contains(w.Body.String(), "not accepted") {
		t.Errorf("unhelpful message: %s", w.Body.String())
	}
}
