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

func TestOTPBypassNumbersLogInWithoutSMS(t *testing.T) {
	e := newEnv(t)
	bypass, err := domain.ParseOTPBypass("9999222200:808080,9999222201:808080")
	require.NoError(t, err)
	auth := app.NewAuthService(e.store, e.sms, e.tokens, security.Secrets{}, e.clock, security.UUIDGenerator{}, e.fraud, e.metrics,
		app.AuthConfig{OTPPepper: "otp-pepper", AccessTTL: time.Hour, RefreshTTL: 24 * time.Hour}, app.WithOTPBypass(bypass))

	for _, mobile := range []string{"9999222200", "9999222201"} {
		require.NoError(t, auth.RequestOTP(e.ctx, mobile))
		_, err := auth.VerifyOTP(e.ctx, mobile, "000000")
		assert.Equal(t, domain.CodeOTPInvalid, domain.AsError(err).Code, "a wrong OTP is rejected for bypass numbers")
		sess, err := auth.VerifyOTP(e.ctx, mobile, "808080")
		require.NoError(t, err)
		assert.Equal(t, mobile, sess.User.Mobile.String())
	}
	assert.Empty(t, e.sms.sent, "bypass numbers never trigger an SMS")

	require.NoError(t, auth.RequestOTP(e.ctx, "9811111111"))
	assert.Equal(t, []string{"9811111111"}, e.sms.sent, "other numbers still get a real OTP")
	_, err = auth.VerifyOTP(e.ctx, "9811111111", "808080")
	assert.Error(t, err, "the bypass OTP only works for bypass numbers")
}
