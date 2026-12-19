package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRequireUUIDQuery(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/x", RequireUUIDQuery("batch_id", "actor_id"), func(c *gin.Context) { c.Status(http.StatusOK) })
	for query, want := range map[string]int{
		"":           http.StatusOK,
		"?batch_id=": http.StatusOK,
		"?batch_id=28f39e67-6838-42bb-8bca-cae2317ce36b":                  http.StatusOK,
		"?batch_id=pariatur":                                              http.StatusBadRequest,
		"?actor_id=aliquid&batch_id=28f39e67-6838-42bb-8bca-cae2317ce36b": http.StatusBadRequest,
		"?other=anything":                                                 http.StatusOK,
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x"+query, nil))
		if w.Code != want {
			t.Errorf("%q: got %d want %d", query, w.Code, want)
		}
	}
}
