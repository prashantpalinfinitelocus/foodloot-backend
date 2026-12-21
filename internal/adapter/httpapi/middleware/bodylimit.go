package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/httpapi/dto"
)

// MaxJSONBody is the largest JSON request the API reads. Every JSON body here is a handful of fields; the multipart
// upload routes set their own, larger limits in their handlers and are exempt.
const MaxJSONBody = 1 << 20

const codePayloadTooLarge = "PAYLOAD_TOO_LARGE"

// AbortPayloadTooLarge answers 413 in the standard error envelope.
func AbortPayloadTooLarge(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, dto.Envelope{Error: &dto.ErrorBody{Code: codePayloadTooLarge, Message: "the request body is too large"}})
}

// BodyLimit caps request bodies at max bytes, except on the routes (c.FullPath()) that read their own larger uploads.
// A declared Content-Length over the cap is refused before anything is read; for the rest the body reader fails with
// *http.MaxBytesError, which the JSON decoder turns into the same 413.
func BodyLimit(max int64, exempt ...string) gin.HandlerFunc {
	skip := routeSet(exempt)
	return func(c *gin.Context) {
		if skip[c.FullPath()] {
			c.Next()
			return
		}
		if c.Request.ContentLength > max {
			AbortPayloadTooLarge(c)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, max)
		c.Next()
	}
}

func routeSet(routes []string) map[string]bool {
	set := make(map[string]bool, len(routes))
	for _, r := range routes {
		set[r] = true
	}
	return set
}
