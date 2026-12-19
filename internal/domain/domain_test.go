package domain_test

import (
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

func TestCoinsFollowTheTenTwentyThirtyLadder(t *testing.T) {
	assert.Equal(t, int64(10), domain.CoinsForSequence(1))
	assert.Equal(t, int64(20), domain.CoinsForSequence(2))
	assert.Equal(t, int64(1040), domain.CoinsForSequence(104))
	assert.Zero(t, domain.CoinsForSequence(0))
}

func TestLootThresholdIsExactlyOneHundredFourPacks(t *testing.T) {
	assert.Equal(t, domain.LootCoinThreshold, domain.CoinsAfterPacks(104))
	assert.Less(t, domain.CoinsAfterPacks(103), domain.LootCoinThreshold)
}

func TestParseMobile(t *testing.T) {
	cases := map[string]string{
		"9876543210":      "9876543210",
		"+91 98765-43210": "9876543210",
		"919876543210":    "9876543210",
		"09876543210":     "9876543210",
	}
	for in, want := range cases {
		got, err := domain.ParseMobile(in)
		require.NoError(t, err, in)
		assert.Equal(t, want, got.String())
	}
	for _, bad := range []string{"", "12345", "5876543210", "98765432101", "abcdefghij"} {
		_, err := domain.ParseMobile(bad)
		assert.Error(t, err, bad)
	}
	m, _ := domain.ParseMobile("9876543210")
	assert.Equal(t, "98XXXXXX10", m.Masked())
	assert.Equal(t, "+919876543210", m.E164())
}

func TestNormalizeCode(t *testing.T) {
	got, err := domain.NormalizeCode(" ab-12 cd34 ", 0)
	require.NoError(t, err)
	assert.Equal(t, "AB12CD34", got)
	_, err = domain.NormalizeCode("ab!", 0)
	assert.Error(t, err)

	fixed, err := domain.NormalizeCode("ab12-cd34-ef", 10)
	require.NoError(t, err)
	assert.Equal(t, "AB12CD34EF", fixed)
	_, err = domain.NormalizeCode("AB12CD34", 10)
	assert.Error(t, err, "a configured length is exact")
	_, err = domain.NormalizeCode("AB12CD34EFG", 10)
	assert.Error(t, err)
	assert.Equal(t, "****CD34", domain.MaskCode("AB12CD34"))
	assert.NotEqual(t, domain.HashCode("a", "X1Y2Z3"), domain.HashCode("b", "X1Y2Z3"))
}

func TestWalletCreditAndDebit(t *testing.T) {
	now := time.Now()
	w := domain.Wallet{UserID: "u1"}
	e := w.Credit(100, domain.ReasonCodeRedeemed, "redemption", "r1", now)
	assert.Equal(t, int64(100), e.BalanceAfter)

	_, err := w.Debit(150, domain.ReasonRewardClaim, "claim", "c1", now)
	require.Error(t, err)
	assert.Equal(t, int64(100), w.Balance, "a failed debit must not change the balance")

	e, err = w.Debit(40, domain.ReasonRewardClaim, "claim", "c1", now)
	require.NoError(t, err)
	assert.Equal(t, int64(60), e.BalanceAfter)
	assert.Equal(t, int64(100), w.TotalEarned, "spending never resets earning")
	assert.Equal(t, int64(40), w.TotalSpent)
}

func TestStreakBuildsBreaksAndAwardsMilestones(t *testing.T) {
	s := domain.Streak{UserID: "u1"}
	day := func(n int) string {
		base, _ := domain.ParseISTDay("2027-01-01")
		return domain.ISTDay(base.AddDate(0, 0, n))
	}

	for i := 0; i < 6; i++ {
		assert.Nil(t, s.Register(day(i)))
	}
	award := s.Register(day(6))
	require.NotNil(t, award)
	assert.Equal(t, 7, award.Milestone)
	assert.Equal(t, int64(70), award.Bonus)

	assert.Nil(t, s.Register(day(6)), "a second code on the same day is not a new streak day")
	assert.Equal(t, 7, s.Current)

	assert.Nil(t, s.Register(day(9)))
	assert.Equal(t, 1, s.Current, "a missed day starts a new run")
	assert.Equal(t, 7, s.Longest)
	assert.Equal(t, 2, s.RunID)
}

func TestRewardValidateEnforcesLootInvariants(t *testing.T) {
	now := time.Now()
	loot := domain.Reward{
		Name: "Domino's Loot", Tier: domain.TierLoot, OfferText: "Rs 9,999 of pizza", FaceValueINR: 3333, CouponsPerClaim: 3,
		CoinCost: domain.LootCoinThreshold, StartsAt: now, EndsAt: now.Add(time.Hour),
	}
	require.NoError(t, loot.Validate())

	loot.FaceValueINR = 3000
	err := loot.Validate()
	require.Error(t, err)
	assert.Equal(t, domain.CodeLootSetInvalid, domain.AsError(err).Code)

	loot.FaceValueINR, loot.CoinCost = 3333, 1000
	assert.Error(t, loot.Validate())
}

func TestEligibilityIsDecidedInUserFacingOrder(t *testing.T) {
	now := time.Date(2027, 3, 1, 12, 0, 0, 0, domain.IST)
	one := 1
	r := domain.Reward{
		Tier: domain.TierBite, CouponsPerClaim: 1, CoinCost: 100, DailyLimit: &one,
		StartsAt: now.Add(-time.Hour), EndsAt: now.Add(time.Hour), Status: domain.RewardActive,
	}
	cases := []struct {
		name   string
		mutate func(*domain.Reward)
		stand  domain.Standing
		reason domain.Reason
		needs  int64
	}{
		{"eligible", func(*domain.Reward) {}, domain.Standing{Balance: 100, Stock: 5}, domain.ReasonNone, 0},
		{"paused", func(r *domain.Reward) { r.Status = domain.RewardPaused }, domain.Standing{Balance: 100, Stock: 5}, domain.ReasonPaused, 0},
		{"sold out beats coins", func(*domain.Reward) {}, domain.Standing{Balance: 5, Stock: 0}, domain.ReasonSoldOut, 0},
		{"daily limit", func(*domain.Reward) {}, domain.Standing{Balance: 500, Stock: 5, ClaimedToday: 1}, domain.ReasonLimitReached, 0},
		{"needs coins", func(*domain.Reward) {}, domain.Standing{Balance: 60, Stock: 5}, domain.ReasonNeedMoreCoins, 40},
		{"not started", func(r *domain.Reward) { r.StartsAt = now.Add(time.Minute) }, domain.Standing{Balance: 100, Stock: 5}, domain.ReasonNotStarted, 0},
		{"ended", func(r *domain.Reward) { r.EndsAt = now }, domain.Standing{Balance: 100, Stock: 5}, domain.ReasonEnded, 0},
		{"loot already claimed", func(r *domain.Reward) { r.Tier = domain.TierLoot }, domain.Standing{Balance: 99999, Stock: 5, LootClaimed: true}, domain.ReasonLootClaimed, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rr := r
			c.mutate(&rr)
			got := rr.EligibilityFor(c.stand, now)
			assert.Equal(t, c.reason, got.Reason)
			assert.Equal(t, c.reason == domain.ReasonNone, got.Eligible)
			assert.Equal(t, c.needs, got.CoinsNeeded)
		})
	}
}

func TestClaimErrorsCarryClientCodes(t *testing.T) {
	err := domain.Eligibility{Reason: domain.ReasonNeedMoreCoins}.ClaimError(domain.TierLoot)
	assert.Equal(t, domain.CodeLootLocked, domain.AsError(err).Code)
	err = domain.Eligibility{Reason: domain.ReasonSoldOut}.ClaimError(domain.TierBite)
	assert.Equal(t, domain.CodeSoldOut, domain.AsError(err).Code)
	assert.NoError(t, domain.Eligibility{Eligible: true}.ClaimError(domain.TierBite))
}

func TestOTPLifecycle(t *testing.T) {
	now := time.Now()
	mobile, _ := domain.ParseMobile("9876543210")
	c := domain.OTPChallenge{Mobile: mobile, CodeHash: domain.HashOTP("pepper", mobile, "123456"), ExpiresAt: now.Add(time.Minute)}

	assert.Equal(t, domain.CodeOTPInvalid, domain.AsError(c.Verify("pepper", "000000", now)).Code)
	assert.Equal(t, 1, c.Attempts)
	require.NoError(t, c.Verify("pepper", "123456", now))
	assert.Equal(t, domain.CodeOTPExpired, domain.AsError(c.Verify("pepper", "123456", now)).Code, "an OTP works once")

	expired := domain.OTPChallenge{Mobile: mobile, ExpiresAt: now.Add(-time.Second)}
	assert.Equal(t, domain.CodeOTPExpired, domain.AsError(expired.Verify("pepper", "1", now)).Code)

	locked := domain.OTPChallenge{Mobile: mobile, ExpiresAt: now.Add(time.Minute), Attempts: domain.OTPMaxAttempts}
	err := domain.AsError(locked.Verify("pepper", "1", now))
	assert.Equal(t, domain.CodeOTPBlocked, err.Code)
	assert.Equal(t, domain.OTPBlockDuration, err.RetryAfter)
}

func TestOTPWrongAttemptsCountDownThenBlockForTwoHours(t *testing.T) {
	now := time.Now()
	mobile, _ := domain.ParseMobile("9876543210")
	c := domain.OTPChallenge{Mobile: mobile, CodeHash: domain.HashOTP("pepper", mobile, "123456"), ExpiresAt: now.Add(domain.OTPTTL)}

	for want := domain.OTPMaxAttempts - 1; want >= 1; want-- {
		err := domain.AsError(c.Verify("pepper", "000000", now))
		assert.Equal(t, domain.CodeOTPInvalid, err.Code)
		require.NotNil(t, err.AttemptsLeft)
		assert.Equal(t, want, *err.AttemptsLeft, "the client is told how many tries remain")
		assert.Nil(t, c.BlockedUntil)
	}
	err := domain.AsError(c.Verify("pepper", "000000", now))
	assert.Equal(t, domain.CodeOTPBlocked, err.Code, "the fifth wrong try blocks")
	assert.Equal(t, domain.KindRateLimited, err.Kind)
	assert.Equal(t, 2*time.Hour, err.RetryAfter)
	require.NotNil(t, c.BlockedUntil)
	assert.Equal(t, now.Add(2*time.Hour), *c.BlockedUntil)

	// Even the right code is refused once the attempts are gone.
	assert.Equal(t, domain.CodeOTPBlocked, domain.AsError(c.Verify("pepper", "123456", now.Add(time.Minute))).Code)
}

func TestOTPFifthTryCanStillSucceed(t *testing.T) {
	now := time.Now()
	mobile, _ := domain.ParseMobile("9876543210")
	c := domain.OTPChallenge{Mobile: mobile, CodeHash: domain.HashOTP("pepper", mobile, "123456"), ExpiresAt: now.Add(domain.OTPTTL)}
	for i := 0; i < domain.OTPMaxAttempts-1; i++ {
		assert.Equal(t, domain.CodeOTPInvalid, domain.AsError(c.Verify("pepper", "000000", now)).Code)
	}
	require.NoError(t, c.Verify("pepper", "123456", now))
	assert.Nil(t, c.BlockedUntil)
}

func TestOTPResendRules(t *testing.T) {
	now := time.Now()
	recent := &domain.OTPChallenge{CreatedAt: now.Add(-5 * time.Second)}
	assert.Error(t, domain.CheckResend(recent, 1, now))
	old := &domain.OTPChallenge{CreatedAt: now.Add(-time.Minute)}
	assert.NoError(t, domain.CheckResend(old, 1, now))
	assert.Error(t, domain.CheckResend(old, domain.OTPMaxPerHour, now))
	assert.NoError(t, domain.CheckResend(nil, 0, now))
}

func TestOnboardingRequiresTermsAndName(t *testing.T) {
	now := time.Now()
	u := domain.User{}
	err := u.Complete(domain.Onboarding{Name: "Asha", AcceptedTerms: false}, now)
	assert.Equal(t, domain.CodeTermsRequired, domain.AsError(err).Code)
	assert.Error(t, u.Complete(domain.Onboarding{Name: "A", AcceptedTerms: true}, now))
	assert.Error(t, u.Complete(domain.Onboarding{Name: "Asha", Email: "nope", AcceptedTerms: true}, now))
	require.NoError(t, u.Complete(domain.Onboarding{Name: " Asha ", Email: "ASHA@Example.com", AcceptedTerms: true}, now))
	assert.True(t, u.ProfileCompleted)
	assert.Equal(t, "Asha", u.Name)
	assert.Equal(t, "asha@example.com", u.Email)
}

func TestRolePermissionsFollowThePRDMatrix(t *testing.T) {
	assert.True(t, domain.RoleSuperAdmin.Can(domain.PermRemovePartner))
	assert.False(t, domain.RoleCouponMgr.Can(domain.PermRemovePartner))
	assert.True(t, domain.RoleCouponMgr.Can(domain.PermManageCoupons))
	assert.False(t, domain.RoleTCCCViewer.Can(domain.PermViewCouponCodes), "TCCC viewers never see coupon codes")
	assert.True(t, domain.RoleTCCCViewer.Can(domain.PermViewDashboard))
	assert.True(t, domain.RoleFraudReview.Can(domain.PermReviewFraud))
}

func TestRemovalUndoWindow(t *testing.T) {
	now := time.Now()
	r := domain.CouponRemoval{CreatedAt: now.Add(-6 * 24 * time.Hour)}
	assert.NoError(t, r.CanUndo(now))
	r.CreatedAt = now.Add(-8 * 24 * time.Hour)
	assert.Equal(t, domain.CodeRemovalExpired, domain.AsError(r.CanUndo(now)).Code)
	undone := now
	assert.Error(t, domain.CouponRemoval{CreatedAt: now, UndoneAt: &undone}.CanUndo(now))
}

func TestISTDayBoundary(t *testing.T) {
	justBeforeMidnight := time.Date(2027, 1, 1, 18, 29, 0, 0, time.UTC) // 23:59 IST
	justAfter := time.Date(2027, 1, 1, 18, 31, 0, 0, time.UTC)          // 00:01 IST next day
	assert.Equal(t, "2027-01-01", domain.ISTDay(justBeforeMidnight))
	assert.Equal(t, "2027-01-02", domain.ISTDay(justAfter))
}

func TestErrorsMatchByCodeAfterWrapping(t *testing.T) {
	err := domain.Conflict(domain.CodeSoldOut, "gone")
	wrapped := errors.Join(errors.New("ctx"), err)
	assert.True(t, errors.Is(wrapped, domain.Conflict(domain.CodeSoldOut, "different text")))
	assert.Equal(t, domain.KindInternal, domain.AsError(errors.New("boom")).Kind)
}

func TestParseOTPBypass(t *testing.T) {
	b, err := domain.ParseOTPBypass(" 9999222200:808080 , +91 9999222201:111111 ")
	require.NoError(t, err)
	assert.True(t, b.Matches("9999222200", "808080"))
	assert.False(t, b.Matches("9999222200", "111111"))
	assert.True(t, b.Matches("9999222201", "111111"))
	_, ok := b.Code("9811111111")
	assert.False(t, ok)
	masked := b.Masked()
	sort.Strings(masked)
	assert.Len(t, masked, 2)
	assert.NotContains(t, masked[0], "9999222200")

	empty, err := domain.ParseOTPBypass("")
	require.NoError(t, err)
	assert.Empty(t, empty)

	for _, bad := range []string{"9999222200", "9999222200:12", "123:808080", "9999222200:abcdef"} {
		_, err := domain.ParseOTPBypass(bad)
		assert.Error(t, err, bad)
	}
}

func TestProfileNameAllowsOnlyLettersSpacesAndNamePunctuation(t *testing.T) {
	cases := []struct {
		name string
		ok   bool
	}{
		{"Asha", true}, {"Asha Rao", true}, {"Dr. A. P. J. Abdul", true}, {"D'Souza", true}, {"Anne-Marie", true}, {"O\u2019Neil", true},
		{"\u0905\u0936\u094b\u0915 \u0915\u0941\u092e\u093e\u0930", true}, {"Jos\u00e9", true},
		{"Asha1", false}, {"R2D2", false}, {"Asha@Rao", false}, {"Asha_Rao", false}, {"Asha!", false}, {"12", false}, {"Asha\U0001F600", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u := domain.User{}
			err := u.UpdateProfile(tc.name, "")
			if tc.ok {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Equal(t, domain.CodeInvalidInput, domain.AsError(err).Code)
			assert.Contains(t, domain.AsError(err).Message, "letters")
		})
	}
}

func TestBaseTiersDefaultToFiveClaimsAMonth(t *testing.T) {
	two := 2
	cases := []struct {
		name string
		r    domain.Reward
		want *int
	}{
		{"treat default", domain.Reward{Tier: domain.TierTreat}, ptr(5)},
		{"bite default", domain.Reward{Tier: domain.TierBite}, ptr(5)},
		{"bite own limit", domain.Reward{Tier: domain.TierBite, MonthlyLimit: &two}, &two},
		{"feast has none", domain.Reward{Tier: domain.TierFeast}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, tc.r.MonthlyCap())
			assert.Equal(t, tc.want, tc.r.WithDefaultLimits().MonthlyLimit)
		})
	}
	now := time.Now()
	r := domain.Reward{Tier: domain.TierTreat, CoinCost: 50, CouponsPerClaim: 1, StartsAt: now.Add(-time.Hour), EndsAt: now.Add(time.Hour)}
	assert.Equal(t, domain.ReasonLimitReached, r.EligibilityFor(domain.Standing{Balance: 999, Stock: 9, ClaimedThisMonth: 5}, now).Reason)
	assert.True(t, r.EligibilityFor(domain.Standing{Balance: 999, Stock: 9, ClaimedThisMonth: 4}, now).Eligible)
}

func ptr(n int) *int { return &n }

func TestRewardChangesToReportsOnlyWhatChanged(t *testing.T) {
	two := 2
	before := domain.Reward{Name: "10% off", Tier: domain.TierBite, CoinCost: 150, MonthlyLimit: &two, Terms: strings.Repeat("t", 300)}
	after := before
	after.CoinCost, after.MonthlyLimit, after.Terms = 200, nil, strings.Repeat("u", 300)

	got := before.ChangesTo(after)
	assert.Len(t, got, 3, "name and tier did not change")
	assert.Equal(t, map[string]any{"from": int64(150), "to": int64(200)}, got["coin_cost"])
	assert.Equal(t, map[string]any{"from": 2, "to": "none"}, got["monthly_limit"])
	assert.Equal(t, map[string]any{"from": "(300 characters)", "to": "(300 characters)"}, got["terms"], "long text is not copied into the log")
	assert.Empty(t, before.ChangesTo(before))
}
