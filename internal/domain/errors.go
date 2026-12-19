package domain

import (
	"errors"
	"time"
)

// Kind classifies a failure so adapters can map it to a transport status without knowing business rules.
type Kind int

const (
	KindInternal Kind = iota
	KindValidation
	KindUnauthorized
	KindForbidden
	KindNotFound
	KindConflict
	KindRateLimited
	KindUnavailable
)

// Code is the stable, machine-readable reason the web client switches on.
type Code string

const (
	CodeInternal           Code = "INTERNAL_ERROR"
	CodeInvalidInput       Code = "INVALID_INPUT"
	CodeUnauthorized       Code = "UNAUTHORIZED"
	CodeForbidden          Code = "FORBIDDEN"
	CodeNotFound           Code = "NOT_FOUND"
	CodeConflict           Code = "CONFLICT"
	CodeTooManyRequests    Code = "TOO_MANY_REQUESTS"
	CodeServiceUnavailable Code = "SERVICE_UNAVAILABLE"

	CodeOTPInvalid         Code = "OTP_INVALID"
	CodeOTPExpired         Code = "OTP_EXPIRED"
	CodeOTPTooManyAttempts Code = "OTP_TOO_MANY_ATTEMPTS"
	CodeOTPRateLimited     Code = "OTP_RATE_LIMITED"
	CodeOTPBlocked         Code = "OTP_BLOCKED"
	CodeTermsRequired      Code = "TERMS_REQUIRED"
	CodeProfileIncomplete  Code = "PROFILE_INCOMPLETE"
	CodeAccountBlocked     Code = "ACCOUNT_BLOCKED"
	CodeTokenInvalid       Code = "TOKEN_INVALID"

	CodeRewardUnavailable  Code = "REWARD_UNAVAILABLE"
	CodeSoldOut            Code = "SOLD_OUT"
	CodeClaimLimitReached  Code = "CLAIM_LIMIT_REACHED"
	CodeInsufficientCoins  Code = "INSUFFICIENT_COINS"
	CodeLootLocked         Code = "LOOT_LOCKED"
	CodeLootAlreadyClaimed Code = "LOOT_ALREADY_CLAIMED"
	CodeCampaignEnded      Code = "CAMPAIGN_ENDED"
	CodeIdempotencyMissing Code = "IDEMPOTENCY_KEY_REQUIRED"

	CodeBatchNotStaged    Code = "BATCH_NOT_STAGED"
	CodeBatchHasNoRows    Code = "BATCH_HAS_NO_VALID_ROWS"
	CodeRemovalExpired    Code = "REMOVAL_UNDO_EXPIRED"
	CodeLootSetInvalid    Code = "LOOT_SET_INVALID"
	CodeEmailTaken        Code = "EMAIL_TAKEN"
	CodeInvalidCredential Code = "INVALID_CREDENTIALS" // #nosec G101 -- an error code name, not a credential
)

// Error is the only error type that crosses the use-case boundary on purpose.
type Error struct {
	Kind    Kind
	Code    Code
	Message string
	cause   error
	// RetryAfter is how long the client must wait (rate limits and blocks); zero when it does not apply.
	RetryAfter time.Duration
	// AttemptsLeft is how many tries remain after a wrong answer; nil when it does not apply.
	AttemptsLeft *int
}

func (e *Error) Error() string {
	if e.cause != nil {
		return string(e.Code) + ": " + e.Message + ": " + e.cause.Error()
	}
	return string(e.Code) + ": " + e.Message
}

func (e *Error) Unwrap() error { return e.cause }

// WithRetryAfter tells the client how long to wait before trying again.
func (e *Error) WithRetryAfter(d time.Duration) *Error {
	e.RetryAfter = d
	return e
}

// WithAttemptsLeft tells the client how many tries remain.
func (e *Error) WithAttemptsLeft(n int) *Error {
	e.AttemptsLeft = &n
	return e
}

// Is lets errors.Is match two Errors by code, so sentinels compare cleanly after wrapping.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code
}

func newError(kind Kind, code Code, msg string) *Error {
	return &Error{Kind: kind, Code: code, Message: msg}
}

func Validation(code Code, msg string) *Error { return newError(KindValidation, code, msg) }
func Unauthorized(code Code, msg string) *Error {
	return newError(KindUnauthorized, code, msg)
}
func Forbidden(code Code, msg string) *Error   { return newError(KindForbidden, code, msg) }
func NotFound(what string) *Error              { return newError(KindNotFound, CodeNotFound, what+" not found") }
func Conflict(code Code, msg string) *Error    { return newError(KindConflict, code, msg) }
func RateLimited(code Code, msg string) *Error { return newError(KindRateLimited, code, msg) }
func Unavailable(msg string) *Error {
	return newError(KindUnavailable, CodeServiceUnavailable, msg)
}

// Internal wraps an unexpected failure; the cause is logged, never shown to the client.
func Internal(msg string, cause error) *Error {
	return &Error{Kind: KindInternal, Code: CodeInternal, Message: msg, cause: cause}
}

// AsError returns the domain error inside err, or wraps it as an internal one.
func AsError(err error) *Error {
	var de *Error
	if errors.As(err, &de) {
		return de
	}
	return Internal("unexpected error", err)
}
