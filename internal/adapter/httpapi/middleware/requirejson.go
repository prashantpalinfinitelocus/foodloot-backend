package middleware

import (
	"mime"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/httpapi/dto"
)

const (
	jsonMediaType        = "application/json"
	codeUnsupportedMedia = "UNSUPPORTED_MEDIA_TYPE"
)

// RequireJSON answers 415 to a POST, PUT or PATCH that carries a body whose Content-Type is not application/json
// (charset and other parameters are ignored), so a text/plain or form body cannot reach a JSON handler. Requests with
// no body pass, and so do the routes (c.FullPath()) in exempt, which take multipart uploads: the exemption is an
// explicit list rather than a looser rule.
func RequireJSON(exempt ...string) gin.HandlerFunc {
	skip := routeSet(exempt)
	return func(c *gin.Context) {
		// An empty FullPath is no route at all: let it reach the 404 instead of judging a body nothing will read.
		if !hasBody(c.Request) || c.FullPath() == "" || skip[c.FullPath()] {
			c.Next()
			return
		}
		if mediaType, _, err := mime.ParseMediaType(c.GetHeader("Content-Type")); err != nil || mediaType != jsonMediaType {
			c.AbortWithStatusJSON(http.StatusUnsupportedMediaType, dto.Envelope{Error: &dto.ErrorBody{Code: codeUnsupportedMedia, Message: "send the body as application/json"}})
			return
		}
		c.Next()
	}
}

// hasBody is true for a write that declares content or streams it chunked (ContentLength -1).
func hasBody(r *http.Request) bool {
	switch r.Method {
	case http.MethodPost, http.MethodPut, http.MethodPatch:
		return r.ContentLength != 0
	}
	return false
}
