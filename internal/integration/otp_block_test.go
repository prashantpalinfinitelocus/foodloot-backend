package integration

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// Five wrong codes lock the number out for two hours: no new OTP, no verification, not even the right code.
func TestOTPFiveWrongTriesBlockTheNumberForTwoHours(t *testing.T) {
	e := newEnv(t)
	const mobile = "9812345670"
	require.NoError(t, e.auth.RequestOTP(e.ctx, mobile))

	for left := domain.OTPMaxAttempts - 1; left >= 1; left-- {
		_, err := e.auth.VerifyOTP(e.ctx, mobile, "000000")
		de := domain.AsError(err)
		assert.Equal(t, domain.CodeOTPInvalid, de.Code)
		require.NotNil(t, de.AttemptsLeft)
		assert.Equal(t, left, *de.AttemptsLeft)
	}
	_, err := e.auth.VerifyOTP(e.ctx, mobile, "000000")
	de := domain.AsError(err)
	assert.Equal(t, domain.CodeOTPBlocked, de.Code)
	assert.Equal(t, 2*time.Hour, de.RetryAfter)

	// Blocked: the right code, and a fresh OTP request after the resend gap, are both refused.
	_, err = e.auth.VerifyOTP(e.ctx, mobile, otpCode)
	assert.Equal(t, domain.CodeOTPBlocked, domain.AsError(err).Code)
	e.clock.Advance(time.Minute)
	assert.Equal(t, domain.CodeOTPBlocked, domain.AsError(e.auth.RequestOTP(e.ctx, mobile)).Code)
	e.clock.Advance(time.Hour + 58*time.Minute)
	assert.Equal(t, domain.CodeOTPBlocked, domain.AsError(e.auth.RequestOTP(e.ctx, mobile)).Code, "still blocked just before two hours")

	// Two hours after the last wrong try the number can start again.
	e.clock.Advance(3 * time.Minute)
	require.NoError(t, e.auth.RequestOTP(e.ctx, mobile))
	sess, err := e.auth.VerifyOTP(e.ctx, mobile, otpCode)
	require.NoError(t, err)
	assert.Equal(t, mobile, sess.User.Mobile.String())
}

// The block belongs to the number: another number is unaffected.
func TestOTPBlockDoesNotAffectOtherNumbers(t *testing.T) {
	e := newEnv(t)
	require.NoError(t, e.auth.RequestOTP(e.ctx, "9812345671"))
	for i := 0; i < domain.OTPMaxAttempts; i++ {
		_, _ = e.auth.VerifyOTP(e.ctx, "9812345671", "000000")
	}
	require.NoError(t, e.auth.RequestOTP(e.ctx, "9812345672"))
	_, err := e.auth.VerifyOTP(e.ctx, "9812345672", otpCode)
	require.NoError(t, err)
}

// A code is good for five minutes only.
func TestOTPExpiresAfterFiveMinutes(t *testing.T) {
	e := newEnv(t)
	const mobile = "9812345673"
	require.NoError(t, e.auth.RequestOTP(e.ctx, mobile))
	e.clock.Advance(5*time.Minute + time.Second)
	_, err := e.auth.VerifyOTP(e.ctx, mobile, otpCode)
	assert.Equal(t, domain.CodeOTPExpired, domain.AsError(err).Code)
}

// Resend cooldown and the hourly cap still hold.
func TestOTPRequestRateLimits(t *testing.T) {
	e := newEnv(t)
	const mobile = "9812345674"
	require.NoError(t, e.auth.RequestOTP(e.ctx, mobile))
	assert.Equal(t, domain.CodeOTPRateLimited, domain.AsError(e.auth.RequestOTP(e.ctx, mobile)).Code, "30s resend gap")
	for i := 1; i < domain.OTPMaxPerHour; i++ {
		e.clock.Advance(domain.OTPResendCooldown + time.Second)
		require.NoError(t, e.auth.RequestOTP(e.ctx, mobile))
	}
	e.clock.Advance(domain.OTPResendCooldown + time.Second)
	assert.Equal(t, domain.CodeOTPRateLimited, domain.AsError(e.auth.RequestOTP(e.ctx, mobile)).Code, "five per hour")
}

// Over HTTP the client gets what it needs to show the right message: tries left, then the wait.
func TestOTPErrorsOverHTTPCarryAttemptsLeftAndRetryAfter(t *testing.T) {
	e := newEnv(t)
	c := &client{t: t, handler: e.router()}
	const mobile = "9812345675"
	require.Equal(t, 200, c.do("POST", "/auth/otp/request", map[string]string{"mobile": mobile}).Status)

	r := c.do("POST", "/auth/otp/verify", map[string]string{"mobile": mobile, "otp": "000000"})
	assert.Equal(t, 400, r.Status)
	assert.Equal(t, "OTP_INVALID", r.code())
	var wrong struct {
		Error struct {
			AttemptsLeft *int `json:"attempts_left"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(r.Body, &wrong))
	require.NotNil(t, wrong.Error.AttemptsLeft)
	assert.Equal(t, domain.OTPMaxAttempts-1, *wrong.Error.AttemptsLeft)

	for i := 1; i < domain.OTPMaxAttempts; i++ {
		r = c.do("POST", "/auth/otp/verify", map[string]string{"mobile": mobile, "otp": "000000"})
	}
	assert.Equal(t, 429, r.Status)
	assert.Equal(t, "OTP_BLOCKED", r.code())
	assert.Equal(t, "7200", r.Header.Get("Retry-After"))
	var blocked struct {
		Error struct {
			RetryAfterSeconds int `json:"retry_after_seconds"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(r.Body, &blocked))
	assert.Equal(t, 7200, blocked.Error.RetryAfterSeconds)

	assert.Equal(t, 429, c.do("POST", "/auth/otp/request", map[string]string{"mobile": mobile}).Status, "no new OTP while blocked")
}
