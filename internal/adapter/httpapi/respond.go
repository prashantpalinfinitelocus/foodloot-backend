// Package httpapi is the inbound HTTP adapter: it translates requests into use-case calls and results into JSON.
package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/httpapi/dto"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/httpapi/middleware"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

func ok(c *gin.Context, data any) { c.JSON(http.StatusOK, dto.Envelope{Success: true, Data: data}) }

func created(c *gin.Context, data any) {
	c.JSON(http.StatusCreated, dto.Envelope{Success: true, Data: data})
}

func message(c *gin.Context, msg string) { ok(c, dto.Message{Message: msg}) }

func statusFor(k domain.Kind) int {
	switch k {
	case domain.KindValidation:
		return http.StatusBadRequest
	case domain.KindUnauthorized:
		return http.StatusUnauthorized
	case domain.KindForbidden:
		return http.StatusForbidden
	case domain.KindNotFound:
		return http.StatusNotFound
	case domain.KindConflict:
		return http.StatusConflict
	case domain.KindRateLimited:
		return http.StatusTooManyRequests
	case domain.KindUnavailable:
		return http.StatusServiceUnavailable
	}
	return http.StatusInternalServerError
}

// fail renders any error. Unexpected ones are logged with the request ID and shown to the client only as a generic message.
func fail(c *gin.Context, err error) {
	de := domain.AsError(err)
	msg := de.Message
	if de.Kind == domain.KindInternal {
		slog.ErrorContext(c.Request.Context(), "request failed", "request_id", domain.LogSafe(middleware.RequestID(c)), "path", domain.LogSafe(c.FullPath()), "error", domain.LogSafe(err.Error()))
		msg = "Something went wrong. Please try again."
	}
	body := &dto.ErrorBody{Code: string(de.Code), Message: msg, AttemptsLeft: de.AttemptsLeft}
	if de.RetryAfter > 0 {
		body.RetryAfterSeconds = int(math.Ceil(de.RetryAfter.Seconds()))
		c.Header("Retry-After", strconv.Itoa(body.RetryAfterSeconds))
	}
	c.AbortWithStatusJSON(statusFor(de.Kind), dto.Envelope{Error: body})
}

// bind decodes and validates a JSON body, answering 400 itself on failure (413 when the body is over the size limit).
// It is strict on purpose: a field the request type does not have, or anything after the JSON value, is an error rather
// than silently ignored, so a client typo or a probe with extra fields does not look like a success.
func bind(c *gin.Context, req any) bool {
	dec := json.NewDecoder(c.Request.Body)
	dec.DisallowUnknownFields()
	err := dec.Decode(req)
	if err == nil && dec.Decode(&json.RawMessage{}) != io.EOF {
		err = errTrailingData // a second value, or junk such as a stray "}" after the first
	}
	if err == nil {
		err = binding.Validator.ValidateStruct(req)
	}
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			middleware.AbortPayloadTooLarge(c)
			return false
		}
		fail(c, domain.Validation(domain.CodeInvalidInput, describeBindError(err)))
		return false
	}
	return true
}

var errTrailingData = errors.New("unexpected data after the JSON body")

const unknownFieldPrefix = "json: unknown field"

func describeBindError(err error) string {
	var verrs validator.ValidationErrors
	if errors.As(err, &verrs) && len(verrs) > 0 {
		parts := make([]string, 0, len(verrs))
		for _, fe := range verrs {
			parts = append(parts, fmt.Sprintf("%s is invalid (%s)", strings.ToLower(fe.Field()), fe.Tag()))
		}
		return strings.Join(parts, "; ")
	}
	if errors.Is(err, errTrailingData) || strings.HasPrefix(err.Error(), unknownFieldPrefix) {
		return "the request body has a field that is not accepted"
	}
	return "the request body is not valid JSON"
}

func userID(c *gin.Context) string { return middleware.UserID(c) }

func actor(c *gin.Context) app.Actor {
	a := middleware.Admin(c)
	return app.Actor{ID: a.ID, Email: a.Email, Role: a.Role}
}

// idempotencyKey reads the header; required makes a missing or oversized key a client error.
func idempotencyKey(c *gin.Context, required bool) (string, bool) {
	key := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	switch {
	case key == "" && required:
		fail(c, domain.Validation(domain.CodeIdempotencyMissing, "an Idempotency-Key header is required"))
		return "", false
	case len(key) > 100:
		fail(c, domain.Validation(domain.CodeInvalidInput, "Idempotency-Key must be at most 100 characters"))
		return "", false
	}
	return key, true
}

const defaultPageSize = 50

// pageParams reads page (1-based) and page_size; the repository layer clamps page_size.
func pageParams(c *gin.Context) (port.Page, int, int) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("page_size", strconv.Itoa(defaultPageSize)))
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 200 {
		size = defaultPageSize
	}
	return port.Page{Limit: size, Offset: (page - 1) * size}, page, size
}

func pageOf(items any, total int64, page, size int) dto.Page {
	return dto.Page{Items: items, Total: total, Page: page, PageSize: size}
}

func mapSlice[S, D any](in []S, f func(S) D) []D {
	out := make([]D, len(in))
	for i, v := range in {
		out[i] = f(v)
	}
	return out
}

func notFoundErr() error { return domain.NotFound("route") }

// firstNonEmpty returns the first argument that is not blank, for query parameters with an alias.
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
