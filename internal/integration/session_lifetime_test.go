package integration

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/security"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// Access token 15 minutes; a refresh token survives 20 idle minutes; no login outlives 24 hours.
func lifetimeAuth(t *testing.T, e *env) *app.AuthService {
	t.Helper()
	bypass, err := domain.ParseOTPBypass("9999222200:808080")
	require.NoError(t, err)
	return app.NewAuthService(e.store, e.sms, e.tokens, security.Secrets{}, e.clock, security.UUIDGenerator{}, e.fraud, e.metrics,
		app.AuthConfig{OTPPepper: "otp-pepper", AccessTTL: 15 * time.Minute, RefreshTTL: 24 * time.Hour, RefreshIdleTTL: 20 * time.Minute},
		app.WithOTPBypass(bypass))
}

func TestRefreshTokenEndsAfterIdleWindow(t *testing.T) {
	e := newEnv(t)
	auth := lifetimeAuth(t, e)
	sess, err := auth.VerifyOTP(e.ctx, "9999222200", "808080")
	require.NoError(t, err)
	assert.Equal(t, 15*time.Minute, sess.AccessExpiresAt.Sub(e.clock.Now()))
	assert.Equal(t, 20*time.Minute, sess.RefreshExpiresAt.Sub(e.clock.Now()), "idle window")

	e.clock.Advance(21 * time.Minute)
	_, err = auth.Refresh(e.ctx, sess.RefreshToken)
	assert.Equal(t, domain.CodeTokenInvalid, domain.AsError(err).Code, "unused for longer than the idle window")
}

func TestActiveLoginIsCutOffAfter24Hours(t *testing.T) {
	e := newEnv(t)
	auth := lifetimeAuth(t, e)
	start := e.clock.Now()
	sess, err := auth.VerifyOTP(e.ctx, "9999222200", "808080")
	require.NoError(t, err)

	// refreshed every 14 minutes, as a user who keeps the site open would be
	for e.clock.Now().Add(14 * time.Minute).Before(start.Add(24 * time.Hour)) {
		e.clock.Advance(14 * time.Minute)
		sess, err = auth.Refresh(e.ctx, sess.RefreshToken)
		require.NoError(t, err, "an active session is kept until the 24 hour limit (at %s)", e.clock.Now().Sub(start))
		assert.False(t, sess.RefreshExpiresAt.After(start.Add(24*time.Hour)), "no refresh token outlives the login limit")
	}
	e.clock.Advance(14 * time.Minute)
	_, err = auth.Refresh(e.ctx, sess.RefreshToken)
	assert.Equal(t, domain.CodeTokenInvalid, domain.AsError(err).Code, "past 24 hours the user must log in again")
}
