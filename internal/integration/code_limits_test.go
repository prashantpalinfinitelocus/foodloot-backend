package integration

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// redeemAll enters each code once and returns the results in order.
func (e *env) redeemAll(id string, codes ...string) []domain.CodeResult {
	e.t.Helper()
	out := make([]domain.CodeResult, len(codes))
	for i, c := range codes {
		r, err := e.code.Redeem(e.ctx, id, c, "")
		require.NoError(e.t, err, c)
		out[i] = r.Result
	}
	return out
}

func (e *env) attemptCount(id string) int64 {
	var n int64
	require.NoError(e.t, e.db.Table("code_redemptions").Where("user_id = ?", id).Count(&n).Error)
	return n
}

func TestFiveRejectedCodesBlockEntryFor24Hours(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)

	for i := 1; i <= domain.DailyInvalidAttemptLimit; i++ {
		r, err := e.code.Redeem(e.ctx, id, fmt.Sprintf("INVALID%02d", i), "")
		require.NoError(t, err)
		assert.Equal(t, domain.ResultInvalid, r.Result)
		assert.Equal(t, domain.DailyInvalidAttemptLimit-i, r.TriesLeft, "tries left count down; zero on the fifth")
		if i < domain.DailyInvalidAttemptLimit {
			assert.True(t, r.BlockedUntil.IsZero(), "no block before the fifth")
		} else {
			assert.WithinDuration(t, e.clock.Now().Add(24*time.Hour), r.BlockedUntil, time.Millisecond, "the fifth starts the 24 hours")
		}
	}

	r, err := e.code.Redeem(e.ctx, id, "PACK0001", "")
	require.NoError(t, err)
	assert.Equal(t, domain.ResultLocked, r.Result, "even a good code is refused while blocked")
	assert.Zero(t, e.balance(id))
	assert.False(t, r.BlockedUntil.IsZero())

	e.clock.Advance(13 * time.Hour) // past midnight IST, but only 13 hours into the block
	r, err = e.code.Redeem(e.ctx, id, "PACK0001", "")
	require.NoError(t, err)
	assert.Equal(t, domain.ResultLocked, r.Result, "midnight does not lift the block")

	e.clock.Advance(11*time.Hour - time.Second)
	r, _ = e.code.Redeem(e.ctx, id, "PACK0001", "")
	assert.Equal(t, domain.ResultLocked, r.Result, "one second short of 24 hours")

	e.clock.Advance(time.Second)
	r, err = e.code.Redeem(e.ctx, id, "PACK0001", "")
	require.NoError(t, err)
	assert.Equal(t, domain.ResultValid, r.Result, "entry reopens 24 hours after the fifth attempt")
}

func TestBlockedAttemptsAreNotStoredOrForwarded(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)
	e.redeemAll(id, "INVALID01", "INVALID02", "INVALID03", "INVALID04", "INVALID05")
	before := e.attemptCount(id)
	for i := 0; i < 5; i++ {
		r, _ := e.code.Redeem(e.ctx, id, fmt.Sprintf("INVALID1%d", i), "")
		assert.Equal(t, domain.ResultLocked, r.Result)
	}
	assert.Equal(t, before, e.attemptCount(id), "a blocked attempt never reaches Mix Code and is not recorded")
}

func TestEveryMixCodeRejectionCountsAsInvalid(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)
	// wrong, already used (Mix Code), not part of Food Loot (expired / other programme), wrong again, used again
	got := e.redeemAll(id, "INVALID01", "USED0001", "NOTELIG1", "INVALID02")
	assert.Equal(t, []domain.CodeResult{domain.ResultInvalid, domain.ResultUsed, domain.ResultIneligible, domain.ResultInvalid}, got)
	r, err := e.code.Redeem(e.ctx, id, "USED0002", "")
	require.NoError(t, err)
	assert.Equal(t, domain.ResultUsed, r.Result)
	assert.Equal(t, 0, r.TriesLeft, "five rejections of different kinds used all five tries")
	r, _ = e.code.Redeem(e.ctx, id, "PACK0001", "")
	assert.Equal(t, domain.ResultLocked, r.Result)
}

func TestBadlyFormattedCodeCountsWithoutReachingMixCode(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)
	for i, junk := range []string{"x", "!!!!", "ABC", "no way", "ÄÖÜÄÖÜÄÖ"} {
		r, err := e.code.Redeem(e.ctx, id, junk, "")
		require.NoError(t, err)
		assert.Equal(t, domain.ResultInvalid, r.Result, junk)
		assert.Equal(t, domain.DailyInvalidAttemptLimit-1-i, r.TriesLeft, junk)
	}
	r, _ := e.code.Redeem(e.ctx, id, "PACK0001", "")
	assert.Equal(t, domain.ResultLocked, r.Result, "five malformed entries block like any other five")
}

func TestReenteringYourOwnRedeemedCodeCountsOnce(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)
	first, err := e.code.Redeem(e.ctx, id, "OWN00001", "")
	require.NoError(t, err)
	require.Equal(t, domain.ResultValid, first.Result)

	e.clock.Advance(24 * time.Hour) // the same day it would stop at the daily limit before the duplicate check
	again, err := e.code.Redeem(e.ctx, id, "OWN00001", "")
	require.NoError(t, err)
	assert.Equal(t, domain.ResultUsed, again.Result, "your own redeemed code is a duplicate")
	assert.Equal(t, 4, again.TriesLeft, "and uses one rejected attempt")
	assert.Equal(t, int64(10), e.balance(id), "no second credit")
}

func TestCodeUsedByAnotherUserCounts(t *testing.T) {
	e := newEnv(t)
	a, b := e.login(true), e.login(true)
	r, _ := e.code.Redeem(e.ctx, a, "SHARED01", "")
	require.Equal(t, domain.ResultValid, r.Result)
	r, err := e.code.Redeem(e.ctx, b, "SHARED01", "")
	require.NoError(t, err)
	assert.Equal(t, domain.ResultUsed, r.Result)
	assert.Equal(t, 4, r.TriesLeft)
}

func TestSameRequestTwiceCountsOnce(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)
	first, err := e.code.Redeem(e.ctx, id, "INVALID01", "dup-key")
	require.NoError(t, err)
	assert.Equal(t, 4, first.TriesLeft)
	for i := 0; i < 3; i++ {
		again, err := e.code.Redeem(e.ctx, id, "INVALID01", "dup-key")
		require.NoError(t, err)
		assert.Equal(t, domain.ResultInvalid, again.Result)
		assert.True(t, again.Replayed)
		assert.Equal(t, 4, again.TriesLeft, "replays do not use tries")
	}
	assert.Equal(t, int64(1), e.attemptCount(id))
}

func TestServiceErrorsAndConfirmingDoNotCount(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)
	for i := 0; i < 8; i++ {
		_, err := e.code.Redeem(e.ctx, id, fmt.Sprintf("DOWN%04d", i), "")
		require.Error(t, err, "Mix Code outage is a 503, not a verdict")
	}
	r, err := e.code.Redeem(e.ctx, id, "INVALID01", "")
	require.NoError(t, err)
	assert.Equal(t, 4, r.TriesLeft, "eight outages used no tries")
	a, err := e.code.Allowance(e.ctx, id)
	require.NoError(t, err)
	assert.Equal(t, 4, a.TriesLeft)
	assert.Zero(t, a.ValidUsed)

	// a pending entry (Mix Code still answering) holds a slot but is not a rejection
	g := &gatedMix{release: make(chan struct{}), outcome: domain.OutcomeNotFound}
	svc := e.slowCodeService(g)
	res, err := svc.Redeem(e.ctx, id, "SLOW0001", "slow")
	require.NoError(t, err)
	assert.Equal(t, domain.ResultConfirming, res.Result)
	a, _ = e.code.Allowance(e.ctx, id)
	assert.Equal(t, 4, a.TriesLeft, "confirming does not count")
	close(g.release)
	svc.Drain(e.ctx)
	a, _ = e.code.Allowance(e.ctx, id)
	assert.Equal(t, 3, a.TriesLeft, "it counts once Mix Code has rejected it")
}

func TestDoubleTapOnOwnPendingCodeCountsNothing(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)
	g := &gatedMix{release: make(chan struct{}), outcome: domain.OutcomeAccepted}
	svc := e.slowCodeService(g)
	first, err := svc.Redeem(e.ctx, id, "TAP00001", "k1")
	require.NoError(t, err)
	require.Equal(t, domain.ResultConfirming, first.Result)
	second, err := svc.Redeem(e.ctx, id, "TAP00001", "k2") // same code, new key, while the first is in flight
	require.NoError(t, err)
	assert.Equal(t, domain.ResultConfirming, second.Result)
	close(g.release)
	svc.Drain(e.ctx)
	a, _ := e.code.Allowance(e.ctx, id)
	assert.Equal(t, 5, a.TriesLeft)
	assert.Equal(t, 1, a.ValidUsed)
}

func TestOneValidCodePerDayThenLimitBeforeMixCode(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)
	got := e.redeemAll(id, "GOOD0001", "GOOD0002", "INVALID01", "GOOD0003")
	assert.Equal(t, []domain.CodeResult{domain.ResultValid, domain.ResultLimit, domain.ResultLimit, domain.ResultLimit}, got)
	assert.Equal(t, int64(1), e.attemptCount(id), "blocked attempts are not stored, so they cannot use up tries")
	assert.False(t, e.mix.WasUsed("GOOD0002"), "the second code never reached Mix Code and stays usable tomorrow")

	r, err := e.code.Redeem(e.ctx, id, "GOOD0004", "")
	require.NoError(t, err)
	assert.Equal(t, domain.LimitDaily, r.LimitType, "the limit says which cap it is")

	e.clock.Advance(24 * time.Hour)
	r, err = e.code.Redeem(e.ctx, id, "GOOD0002", "")
	require.NoError(t, err)
	assert.Equal(t, domain.ResultValid, r.Result)
}

func TestNineValidCodesAMonthThenMonthlyLimit(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)
	start := e.clock.Now()
	monthEnd := domain.StartOfISTMonth(start).AddDate(0, 1, 0)
	if monthEnd.Sub(start) < 10*24*time.Hour { // keep all ten days inside one IST month
		e.clock.Advance(monthEnd.Sub(start) + time.Hour)
	}
	for i := 1; i <= domain.MonthlyValidCodeLimit; i++ {
		r, err := e.code.Redeem(e.ctx, id, fmt.Sprintf("MONTH%03d", i), "")
		require.NoError(t, err)
		require.Equal(t, domain.ResultValid, r.Result, "code %d", i)
		e.clock.Advance(24 * time.Hour)
	}
	tenth, err := e.code.Redeem(e.ctx, id, "MONTH010", "")
	require.NoError(t, err)
	assert.Equal(t, domain.ResultLimit, tenth.Result, "the tenth code of the month")
	assert.Equal(t, domain.LimitMonthly, tenth.LimitType)
	assert.False(t, e.mix.WasUsed("MONTH010"), "stopped before Mix Code")

	a, err := e.code.Allowance(e.ctx, id)
	require.NoError(t, err)
	assert.Equal(t, 9, a.MonthlyUsed)
	assert.Equal(t, 9, a.MonthlyLimit)

	_, err = e.reset.ResetDaily(e.ctx, e.mobileOf(id))
	require.NoError(t, err)
	r, err := e.code.Redeem(e.ctx, id, "MONTH010", "")
	require.NoError(t, err)
	assert.Equal(t, domain.LimitMonthly, r.LimitType, "the ops daily reset does not lift the monthly cap")

	e.clock.Advance(domain.StartOfISTMonth(e.clock.Now()).AddDate(0, 1, 0).Sub(e.clock.Now()) + time.Hour)
	r, err = e.code.Redeem(e.ctx, id, "MONTH010", "")
	require.NoError(t, err)
	assert.Equal(t, domain.ResultValid, r.Result, "a new IST month opens nine more")
}

func TestMonthlyLimitWinsWhenBothAreFull(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)
	start := e.clock.Now()
	monthEnd := domain.StartOfISTMonth(start).AddDate(0, 1, 0)
	if monthEnd.Sub(start) < 10*24*time.Hour {
		e.clock.Advance(monthEnd.Sub(start) + time.Hour)
	}
	for i := 1; i < domain.MonthlyValidCodeLimit; i++ {
		e.redeemAll(id, fmt.Sprintf("BOTH%04d", i))
		e.clock.Advance(24 * time.Hour)
	}
	e.redeemAll(id, "BOTH0009") // ninth of the month and first of the day: both caps are now full
	r, err := e.code.Redeem(e.ctx, id, "BOTH0010", "")
	require.NoError(t, err)
	assert.Equal(t, domain.LimitMonthly, r.LimitType, "tomorrow would not help, so the month is the message")
}

// "At most 6 attempts a day (1 valid + 5 invalid)" is a ceiling: five rejected attempts block entry and one valid
// code closes it, so no sequence stores more than six, and the most a user can do is four rejected attempts plus the
// one valid code before the day is closed.
func TestNoSequenceOfAttemptsGoesPastSixADay(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)
	got := e.redeemAll(id, "INVALID01", "INVALID02", "INVALID03", "INVALID04", "GOOD0001", "INVALID05", "GOOD0002")
	assert.Equal(t, []domain.CodeResult{
		domain.ResultInvalid, domain.ResultInvalid, domain.ResultInvalid, domain.ResultInvalid,
		domain.ResultValid, domain.ResultLimit, domain.ResultLimit,
	}, got, "after the valid code everything is stopped before Mix Code")
	assert.Equal(t, int64(5), e.attemptCount(id))

	other := e.login(true)
	e.redeemAll(other, "INVALID01", "INVALID02", "INVALID03", "INVALID04", "INVALID05", "GOOD0010", "GOOD0011")
	assert.Equal(t, int64(5), e.attemptCount(other), "five rejected attempts close entry before any valid code")
}

func TestInvalidAttemptsResetAtMidnightWhenFourOrFewer(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)
	e.redeemAll(id, "INVALID01", "INVALID02", "INVALID03", "INVALID04")
	e.clock.Advance(13 * time.Hour) // next IST day
	r, err := e.code.Redeem(e.ctx, id, "INVALID05", "")
	require.NoError(t, err)
	assert.Equal(t, 4, r.TriesLeft, "a new IST day has a fresh five")
}

func TestLimitsArePerUser(t *testing.T) {
	e := newEnv(t)
	a, b := e.login(true), e.login(true)
	e.redeemAll(a, "INVALID01", "INVALID02", "INVALID03", "INVALID04", "INVALID05")
	r, err := e.code.Redeem(e.ctx, b, "FINE0001", "")
	require.NoError(t, err)
	assert.Equal(t, domain.ResultValid, r.Result, "another user is unaffected by a block")
}

func TestParallelGuessesCannotSlipPastTheValidLimit(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)
	var wg sync.WaitGroup
	results := make([]domain.CodeResult, 10)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := e.code.Redeem(e.ctx, id, fmt.Sprintf("PARA%04d", i), "")
			if err == nil {
				results[i] = r.Result
			}
		}()
	}
	wg.Wait()
	valid := 0
	for _, r := range results {
		if r == domain.ResultValid {
			valid++
		}
	}
	assert.Equal(t, 1, valid, "ten simultaneous good codes still earn exactly one")
	assert.Equal(t, int64(10), e.balance(id), "10, no more")
}

func TestAllowanceEndpointData(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)
	a, err := e.code.Allowance(e.ctx, id)
	require.NoError(t, err)
	assert.Equal(t, 0, a.ValidUsed)
	assert.Equal(t, 1, a.ValidLimit)
	assert.Equal(t, 0, a.MonthlyUsed)
	assert.Equal(t, 9, a.MonthlyLimit)
	assert.Equal(t, 5, a.TriesLeft)
	assert.True(t, a.BlockedUntil.IsZero())

	e.redeemAll(id, "GOOD0001")
	a, _ = e.code.Allowance(e.ctx, id)
	assert.Equal(t, 1, a.ValidUsed)
	assert.Equal(t, 1, a.MonthlyUsed)
	assert.Equal(t, 5, a.TriesLeft)

	other := e.login(true) // with the day's one code in, later entries stop at the limit, so block a fresh user
	e.redeemAll(other, "INVALID01", "INVALID02", "INVALID03", "INVALID04", "INVALID05")
	a, _ = e.code.Allowance(e.ctx, other)
	assert.Equal(t, 0, a.TriesLeft)
	assert.False(t, a.BlockedUntil.IsZero())
}

func (e *env) mobileOf(id string) string {
	var m string
	require.NoError(e.t, e.db.Table("users").Select("mobile").Where("id = ?", id).Scan(&m).Error)
	return m
}

func TestOpsResetLiftsTheFiveAttemptBlock(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)
	e.redeemAll(id, "INVALID01", "INVALID02", "INVALID03", "INVALID04", "INVALID05")
	r, _ := e.code.Redeem(e.ctx, id, "PACK0001", "")
	require.Equal(t, domain.ResultLocked, r.Result)

	res, err := e.reset.ResetDaily(e.ctx, e.mobileOf(id))
	require.NoError(t, err)
	assert.EqualValues(t, 5, res.Cleared)
	assert.Equal(t, domain.DailyInvalidAttemptLimit, res.Today.TriesLeft)

	a, err := e.code.Allowance(e.ctx, id)
	require.NoError(t, err)
	assert.Equal(t, domain.DailyInvalidAttemptLimit, a.TriesLeft)
	assert.True(t, a.BlockedUntil.IsZero())
	r, err = e.code.Redeem(e.ctx, id, "PACK0001", "")
	require.NoError(t, err)
	assert.Equal(t, domain.ResultValid, r.Result, "entry works again right after the reset")
	assert.EqualValues(t, 6, e.attemptCount(id), "history is kept: the cleared entries are still on record")
}

func TestOpsResetGivesBackTheDailyValidCode(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)
	require.Equal(t, []domain.CodeResult{domain.ResultValid, domain.ResultLimit}, e.redeemAll(id, "PACK0001", "PACK0002"))
	before := e.balance(id)

	_, err := e.reset.ResetDaily(e.ctx, "+91 "+e.mobileOf(id))
	require.NoError(t, err, "the mobile may be written with a prefix")
	assert.Equal(t, before, e.balance(id), "Points already earned stay")
	assert.Equal(t, []domain.CodeResult{domain.ResultValid, domain.ResultLimit}, e.redeemAll(id, "PACK0004", "PACK0005"), "a fresh day of one")
}

func TestOpsResetTouchesOnlyThatUser(t *testing.T) {
	e := newEnv(t)
	a, b := e.login(true), e.login(true)
	e.redeemAll(a, "INVALID01", "INVALID02", "INVALID03", "INVALID04", "INVALID05")
	e.redeemAll(b, "INVALID11", "INVALID12", "INVALID13", "INVALID14", "INVALID15")

	_, err := e.reset.ResetDaily(e.ctx, e.mobileOf(a))
	require.NoError(t, err)
	stillBlocked, err := e.code.Allowance(e.ctx, b)
	require.NoError(t, err)
	assert.False(t, stillBlocked.BlockedUntil.IsZero(), "the other user keeps their block")
}

func TestOpsResetRejectsUnknownAndMalformedMobiles(t *testing.T) {
	e := newEnv(t)
	_, err := e.reset.ResetDaily(e.ctx, "9000000000")
	assert.ErrorContains(t, err, "not found", "no such user")
	_, err = e.reset.ResetDaily(e.ctx, "12345")
	assert.Error(t, err)
}

func TestOpsResetOnAFreshDayIsHarmless(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)
	res, err := e.reset.ResetDaily(e.ctx, e.mobileOf(id))
	require.NoError(t, err)
	assert.Zero(t, res.Cleared)
}
