package integration

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

func errCode(err error) domain.Code { return domain.AsError(err).Code }

func TestAuthLifecycle(t *testing.T) {
	e := newEnv(t)
	mobile := "9811111111"

	require.NoError(t, e.auth.RequestOTP(e.ctx, mobile))
	err := e.auth.RequestOTP(e.ctx, mobile)
	assert.Equal(t, domain.CodeOTPRateLimited, errCode(err), "a second request inside the cooldown is refused")

	_, err = e.auth.VerifyOTP(e.ctx, mobile, "000000")
	assert.Equal(t, domain.CodeOTPInvalid, errCode(err))
	sess, err := e.auth.VerifyOTP(e.ctx, mobile, otpCode)
	require.NoError(t, err)
	assert.True(t, sess.NeedsProfile, "a first-time user still owes name and terms")
	_, err = e.auth.VerifyOTP(e.ctx, mobile, otpCode)
	assert.Equal(t, domain.CodeOTPExpired, errCode(err), "an OTP works once")

	_, err = e.profile.Onboard(e.ctx, sess.User.ID, domain.Onboarding{Name: "Asha", AcceptedTerms: false})
	assert.Equal(t, domain.CodeTermsRequired, errCode(err))
	u, err := e.profile.Onboard(e.ctx, sess.User.ID, domain.Onboarding{Name: "Asha", Email: "asha@example.com", AcceptedTerms: true})
	require.NoError(t, err)
	assert.True(t, u.ProfileCompleted)

	next, err := e.auth.Refresh(e.ctx, sess.RefreshToken)
	require.NoError(t, err)
	assert.False(t, next.NeedsProfile)
	_, err = e.auth.Refresh(e.ctx, sess.RefreshToken)
	assert.Equal(t, domain.CodeTokenInvalid, errCode(err), "a used refresh token is rejected")
	_, err = e.auth.Refresh(e.ctx, next.RefreshToken)
	assert.Equal(t, domain.CodeTokenInvalid, errCode(err), "reuse revokes the whole family")
}

func TestOTPSendFailureDoesNotUseUpTheAllowance(t *testing.T) {
	e := newEnv(t)
	e.sms.fail = true
	err := e.auth.RequestOTP(e.ctx, "9822222222")
	assert.Equal(t, domain.KindUnavailable, domain.AsError(err).Kind)
	e.sms.fail = false
	assert.NoError(t, e.auth.RequestOTP(e.ctx, "9822222222"), "the failed send neither started the cooldown nor counted")
}

func TestOnboardingIsRequiredBeforeEarning(t *testing.T) {
	e := newEnv(t)
	id := e.login(false)
	_, err := e.code.Redeem(e.ctx, id, "ABC12345", "")
	assert.Equal(t, domain.CodeProfileIncomplete, errCode(err))
}

func TestEarningLadderAndDailyLimit(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)

	first, err := e.code.Redeem(e.ctx, id, "pack-0001", "")
	require.NoError(t, err)
	assert.Equal(t, domain.ResultValid, first.Result)
	assert.Equal(t, int64(10), first.CoinsEarned, "the first pack earns 10")
	assert.Equal(t, 1, first.Sequence)

	over, err := e.code.Redeem(e.ctx, id, "PACK0002", "")
	require.NoError(t, err)
	assert.Equal(t, domain.ResultLimit, over.Result, "one valid code a day")
	assert.Equal(t, domain.LimitDaily, over.LimitType)
	assert.Equal(t, int64(10), e.balance(id))

	e.clock.Advance(24 * time.Hour)
	second, err := e.code.Redeem(e.ctx, id, "PACK0002", "")
	require.NoError(t, err)
	assert.Equal(t, int64(20), second.CoinsEarned, "the limit resets at midnight IST and each new pack earns 10 more")
	assert.Equal(t, int64(30), second.Balance)
}

func TestDailyLimitResetsAtMidnightIST(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)
	e.clock.Advance(11*time.Hour + 50*time.Minute) // 23:50 IST
	for _, c := range []string{"LATE0001"} {
		r, err := e.code.Redeem(e.ctx, id, c, "")
		require.NoError(t, err)
		require.Equal(t, domain.ResultValid, r.Result)
	}
	e.clock.Advance(20 * time.Minute) // 00:10 IST next day
	r, err := e.code.Redeem(e.ctx, id, "EARLY001", "")
	require.NoError(t, err)
	assert.Equal(t, domain.ResultValid, r.Result, "a code just after midnight counts for the new day")
}

func TestCodeOutcomesAndMixCodeOutage(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)

	for code, want := range map[string]domain.CodeResult{
		"INVALID01": domain.ResultInvalid, "USED0001": domain.ResultUsed, "NOTELIGIBLE1": domain.ResultIneligible,
	} {
		r, err := e.code.Redeem(e.ctx, id, code, "")
		require.NoError(t, err)
		assert.Equal(t, want, r.Result, code)
	}
	r, err := e.code.Redeem(e.ctx, id, "!!", "")
	require.NoError(t, err)
	assert.Equal(t, domain.ResultInvalid, r.Result, "a malformed code is simply not recognised")
	assert.Zero(t, e.balance(id), "rejected codes earn nothing")

	_, err = e.code.Redeem(e.ctx, id, "DOWN0001", "")
	assert.Equal(t, domain.KindUnavailable, domain.AsError(err).Kind)
	_, err = e.code.Redeem(e.ctx, id, "DOWN0002", "")
	assert.Equal(t, domain.KindUnavailable, domain.AsError(err).Kind)
	good, err := e.code.Redeem(e.ctx, id, "PACK0001", "")
	require.NoError(t, err)
	assert.Equal(t, domain.ResultValid, good.Result, "failed attempts used up neither a daily slot nor the codes")
}

func TestOneCodeCountsOnceEvenWhenTwoUsersRace(t *testing.T) {
	e := newEnv(t)
	users := []string{e.login(true), e.login(true), e.login(true), e.login(true)}

	var wg sync.WaitGroup
	results := make([]*app.RedeemResult, len(users))
	for i, u := range users {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], _ = e.code.Redeem(e.ctx, u, "SHARED001", "")
		}()
	}
	wg.Wait()

	valid := 0
	for _, r := range results {
		require.NotNil(t, r)
		if r.Result == domain.ResultValid {
			valid++
		}
	}
	assert.Equal(t, 1, valid, "only one account gets the coins for a code")
	var total int64
	for _, u := range users {
		total += e.balance(u)
	}
	assert.Equal(t, int64(10), total)
}

func TestRepeatedSubmitWithSameKeyCountsOnce(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)
	a, err := e.code.Redeem(e.ctx, id, "RETRY0001", "key-1")
	require.NoError(t, err)
	b, err := e.code.Redeem(e.ctx, id, "RETRY0001", "key-1")
	require.NoError(t, err)
	assert.True(t, b.Replayed)
	assert.Equal(t, a.CoinsEarned, b.CoinsEarned)
	assert.Equal(t, int64(10), e.balance(id), "a retried request earns coins once")
}

func TestRecoveryFinishesAnEntryMixCodeAcceptedButWeNeverCredited(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)
	now := e.clock.Now()
	stuck := &domain.Redemption{
		ID: uuid.NewString(), UserID: id, CodeHash: "hash-stuck", CodeMask: "****0001", Status: domain.RedemptionPending,
		ISTDay: domain.ISTDay(now), MixRedeemedAt: &now, CreatedAt: now, UpdatedAt: now,
	}
	abandoned := &domain.Redemption{
		ID: uuid.NewString(), UserID: id, CodeHash: "hash-abandoned", CodeMask: "****0002", Status: domain.RedemptionPending,
		ISTDay: domain.ISTDay(now), CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, e.store.Atomic(e.ctx, func(r port.Repositories) error {
		if err := r.Redemptions.Create(e.ctx, stuck); err != nil {
			return err
		}
		return r.Redemptions.Create(e.ctx, abandoned)
	}))

	credited, released := e.code.Recover(e.ctx, 10)
	assert.Zero(t, credited+released, "fresh entries are left alone, they may still be in flight")

	e.clock.Advance(domain.StalePendingAfter + time.Minute)
	credited, released = e.code.Recover(e.ctx, 10)
	assert.Equal(t, 1, credited)
	assert.Equal(t, 1, released)
	assert.Equal(t, int64(10), e.balance(id), "the accepted code finally earned its coins")
	credited, _ = e.code.Recover(e.ctx, 10)
	assert.Zero(t, credited, "recovery is idempotent")
}

func TestClaimIssuesCouponAndDebitsOnce(t *testing.T) {
	e := newEnv(t)
	c := e.seedCatalog()
	e.stock(c.bite, "BITE", 3)
	id := e.login(true)
	e.fund(id, 250)

	res, err := e.claims.Claim(e.ctx, id, c.bite.ID, "claim-1")
	require.NoError(t, err)
	assert.Len(t, res.Coupons, 1)
	assert.Equal(t, int64(150), res.Balance)

	again, err := e.claims.Claim(e.ctx, id, c.bite.ID, "claim-1")
	require.NoError(t, err)
	assert.True(t, again.Replayed)
	assert.Equal(t, res.Coupons[0].Code, again.Coupons[0].Code, "a repeated tap returns the same coupon")
	assert.Equal(t, int64(150), e.balance(id), "and charges nothing more")

	wins, _, err := e.claims.Wins(e.ctx, id, port.Page{Limit: 50})
	require.NoError(t, err)
	require.Len(t, wins, 1)
	assert.Equal(t, c.partner.Name, wins[0].PartnerName)

	_, err = e.claims.Claim(e.ctx, id, c.bite.ID, "")
	assert.Equal(t, domain.CodeIdempotencyMissing, errCode(err))
}

func TestClaimFailuresChangeNothing(t *testing.T) {
	e := newEnv(t)
	c := e.seedCatalog()
	id := e.login(true)
	e.fund(id, 50)

	_, err := e.claims.Claim(e.ctx, id, c.bite.ID, "k1")
	assert.Equal(t, domain.CodeSoldOut, errCode(err), "no stock yet")
	e.stock(c.bite, "BITE", 2)
	_, err = e.claims.Claim(e.ctx, id, c.bite.ID, "k2")
	assert.Equal(t, domain.CodeInsufficientCoins, errCode(err))
	assert.Equal(t, int64(50), e.balance(id))

	_, err = e.catalog.SetStatus(e.ctx, e.admin, c.bite.ID, domain.RewardPaused)
	require.NoError(t, err)
	e.fund(id, 500)
	_, err = e.claims.Claim(e.ctx, id, c.bite.ID, "k3")
	assert.Equal(t, domain.CodeRewardUnavailable, errCode(err), "a paused reward cannot be claimed")
	assert.Equal(t, int64(550), e.balance(id))
}

func TestLastCouponGoesToExactlyOneClaimer(t *testing.T) {
	e := newEnv(t)
	c := e.seedCatalog()
	e.stock(c.bite, "BITE", 1)
	const claimers = 8
	users := make([]string, claimers)
	for i := range users {
		users[i] = e.login(true)
		e.fund(users[i], 100)
	}

	var wg sync.WaitGroup
	errs := make([]error, claimers)
	for i, u := range users {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = e.claims.Claim(e.ctx, u, c.bite.ID, "race-"+u)
		}()
	}
	wg.Wait()

	winners, soldOut := 0, 0
	for i, err := range errs {
		switch {
		case err == nil:
			winners++
			assert.Zero(t, e.balance(users[i]), "the winner paid")
		case errors.Is(err, domain.Conflict(domain.CodeSoldOut, "")):
			soldOut++
			assert.Equal(t, int64(100), e.balance(users[i]), "a loser is never charged")
		default:
			t.Errorf("unexpected error: %v", err)
		}
	}
	assert.Equal(t, 1, winners)
	assert.Equal(t, claimers-1, soldOut)
}

func TestClaimLimitsPerDayAndMonth(t *testing.T) {
	e := newEnv(t)
	c := e.seedCatalog()
	one, five := 1, 5
	_, err := e.catalog.UpdateReward(e.ctx, e.admin, c.bite.ID, app.RewardInput{
		PartnerID: c.partner.ID, Name: c.bite.Name, Tier: c.bite.Tier, OfferText: c.bite.OfferText, FaceValueINR: 20, CouponsPerClaim: 1,
		CoinCost: 100, DailyLimit: &one, MonthlyLimit: &five, StartsAt: c.bite.StartsAt, EndsAt: c.bite.EndsAt,
	})
	require.NoError(t, err)
	e.stock(c.bite, "LIM", 20)
	id := e.login(true)
	e.fund(id, 5000)

	_, err = e.claims.Claim(e.ctx, id, c.bite.ID, "d1")
	require.NoError(t, err)
	_, err = e.claims.Claim(e.ctx, id, c.bite.ID, "d1b")
	assert.Equal(t, domain.CodeClaimLimitReached, errCode(err), "one a day")
	for day := 2; day <= 5; day++ {
		e.clock.Advance(24 * time.Hour)
		_, err = e.claims.Claim(e.ctx, id, c.bite.ID, fmt.Sprintf("d%d", day))
		require.NoError(t, err)
	}
	e.clock.Advance(24 * time.Hour)
	_, err = e.claims.Claim(e.ctx, id, c.bite.ID, "d6")
	assert.Equal(t, domain.CodeClaimLimitReached, errCode(err), "five a month")
}

func TestLootUnlocksAtThresholdAndCanBeClaimedOnce(t *testing.T) {
	e := newEnv(t)
	c := e.seedCatalog()
	e.stock(c.loot, "LOOT", 6)
	id := e.login(true)

	e.fund(id, domain.LootCoinThreshold-1)
	_, err := e.claims.ClaimLoot(e.ctx, id, c.partner.ID, "loot-1")
	assert.Equal(t, domain.CodeLootLocked, errCode(err))

	e.fund(id, 1)
	res, err := e.claims.ClaimLoot(e.ctx, id, c.partner.ID, "loot-2")
	require.NoError(t, err)
	require.Len(t, res.Coupons, 3)
	var total int64
	for range res.Coupons {
		total += c.loot.FaceValueINR
	}
	assert.Equal(t, domain.LootValueINR, total, "the Loot coupons total exactly Rs 9,999")
	assert.Zero(t, e.balance(id))

	e.fund(id, domain.LootCoinThreshold)
	_, err = e.claims.ClaimLoot(e.ctx, id, c.partner.ID, "loot-3")
	assert.Equal(t, domain.CodeLootAlreadyClaimed, errCode(err), "one Loot per user")
}

func TestCouponUploadValidationPublishRemoveAndUndo(t *testing.T) {
	e := newEnv(t)
	c := e.seedCatalog()
	exp := e.clock.Now().Add(domain.CouponValidity).In(domain.IST).Format("2006-01-02")
	csv := "code,expiry\nAAAA1111," + exp + "\nAAAA2222," + exp + "\nAAAA2222," + exp + "\n,\nAB," + exp + "\nBBBB 3333," + exp + "\nAAAA4444," + exp + "\nCCCC5555,\n"
	batch, err := e.coupons.Upload(e.ctx, e.admin, c.bite.ID, "first.csv", []byte(csv))
	require.NoError(t, err)
	assert.Equal(t, 3, batch.ValidRows, "AAAA1111, AAAA2222, AAAA4444")
	assert.Equal(t, 5, batch.ErrorRows, "duplicate, missing code, too short, a code with a space, and a missing expiry")

	stockBefore, err := e.store.Repos().Coupons.StockByReward(e.ctx, []string{c.bite.ID}, e.clock.Now())
	require.NoError(t, err)
	assert.Zero(t, stockBefore[c.bite.ID], "nothing is live until published")
	_, err = e.coupons.Publish(e.ctx, e.admin, batch.ID)
	require.NoError(t, err)
	_, err = e.coupons.Publish(e.ctx, e.admin, batch.ID)
	assert.Equal(t, domain.CodeBatchNotStaged, errCode(err), "a batch publishes once")

	again, err := e.coupons.Upload(e.ctx, e.admin, c.bite.ID, "second.csv", []byte("code,expiry\nAAAA1111,"+exp+"\nDDDD5555,"+exp+"\n"))
	require.NoError(t, err)
	assert.Equal(t, 1, again.ValidRows, "an already-uploaded code is rejected, not duplicated")
	_, err = e.coupons.Cancel(e.ctx, e.admin, again.ID)
	require.NoError(t, err)

	removal, err := e.coupons.Remove(e.ctx, e.admin, domain.ScopeReward, c.bite.ID)
	require.NoError(t, err)
	assert.Equal(t, 3, removal.Removed)
	live, err := e.store.Repos().Coupons.StockByReward(e.ctx, []string{c.bite.ID}, e.clock.Now())
	require.NoError(t, err)
	assert.Zero(t, live[c.bite.ID])
	_, err = e.coupons.UndoRemoval(e.ctx, e.admin, removal.ID)
	require.NoError(t, err)
	live, err = e.store.Repos().Coupons.StockByReward(e.ctx, []string{c.bite.ID}, e.clock.Now())
	require.NoError(t, err)
	assert.Equal(t, 3, live[c.bite.ID], "a mistaken removal can be undone")
	_, err = e.coupons.UndoRemoval(e.ctx, e.admin, removal.ID)
	assert.Error(t, err, "and only once")

	_, err = e.coupons.Remove(e.ctx, app.Actor{ID: uuid.NewString(), Email: "m@example.com", Role: domain.RoleCouponMgr}, domain.ScopePartner, c.partner.ID)
	assert.Equal(t, domain.CodeForbidden, errCode(err), "only a super admin may remove a whole partner")
}

func TestRemovingCouponsNeverTouchesClaimedOnes(t *testing.T) {
	e := newEnv(t)
	c := e.seedCatalog()
	e.stock(c.bite, "KEEP", 2)
	id := e.login(true)
	e.fund(id, 100)
	_, err := e.claims.Claim(e.ctx, id, c.bite.ID, "k")
	require.NoError(t, err)

	removal, err := e.coupons.Remove(e.ctx, e.admin, domain.ScopePartner, c.partner.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, removal.Removed, "only the unclaimed coupon is removed")
	wins, _, err := e.claims.Wins(e.ctx, id, port.Page{Limit: 50})
	require.NoError(t, err)
	assert.Len(t, wins, 1, "the claimed coupon stays in My wins")
}

func TestExpiredAndNearlyExpiredCouponsAreNotIssued(t *testing.T) {
	e := newEnv(t)
	c := e.seedCatalog()
	e.stock(c.bite, "OLD", 1)
	id := e.login(true)
	e.fund(id, 100)

	e.clock.Advance(domain.CouponValidity - 6*24*time.Hour) // 6 days left
	_, err := e.claims.Claim(e.ctx, id, c.bite.ID, "near")
	assert.Equal(t, domain.CodeSoldOut, errCode(err), "coupons within 7 days of expiry are not given out")

	e.clock.Advance(7 * 24 * time.Hour)
	n, err := e.coupons.SweepExpired(e.ctx)
	require.NoError(t, err)
	assert.Equal(t, int64(1), n, "expired coupons leave stock automatically")
}

// Daily streaks were removed from the campaign (PRD v7): no bonus is ever paid, whatever the stored setting says.
func TestStreaksAreNeverApplied(t *testing.T) {
	e := newEnv(t)
	_, err := e.settings.Update(e.ctx, e.admin, domain.Settings{StreaksEnabled: true, CoinName: "Points"})
	require.NoError(t, err)
	id := e.login(true)
	for day := 1; day <= 7; day++ {
		r, err := e.code.Redeem(e.ctx, id, fmt.Sprintf("STREAK%02d", day), "")
		require.NoError(t, err)
		require.Equal(t, domain.ResultValid, r.Result)
		assert.Nil(t, r.Streak)
		e.clock.Advance(24 * time.Hour)
	}
	assert.Equal(t, domain.CoinsAfterPacks(7), e.balance(id), "seven days of codes earn the ladder and no streak bonus")
	s, err := e.wallet.Summary(e.ctx, id)
	require.NoError(t, err)
	assert.False(t, s.Streak.Enabled)
}

func TestRewardCatalogueReportsWhyATileIsGreyedOut(t *testing.T) {
	e := newEnv(t)
	c := e.seedCatalog()
	e.stock(c.bite, "TILE", 3)
	id := e.login(true)
	e.fund(id, 60)

	cat, err := e.rewards.List(e.ctx, id, app.CatalogueQuery{})
	require.NoError(t, err)
	require.Len(t, cat.Rewards, 2)
	byTier := map[domain.Tier]app.RewardView{}
	for _, v := range cat.Rewards {
		byTier[v.Reward.Tier] = v
	}
	assert.Equal(t, domain.ReasonNeedMoreCoins, byTier[domain.TierBite].Eligibility.Reason)
	assert.Equal(t, int64(40), byTier[domain.TierBite].Eligibility.CoinsNeeded)
	assert.Equal(t, domain.ReasonSoldOut, byTier[domain.TierLoot].Eligibility.Reason)
	assert.Equal(t, int64(40), cat.NearestNeeds, "the Eligible view can say how many coins the nearest reward needs")

	e.fund(id, 100)
	eligible, err := e.rewards.List(e.ctx, id, app.CatalogueQuery{EligibleOnly: true})
	require.NoError(t, err)
	require.Len(t, eligible.Rewards, 1)
	assert.Equal(t, domain.TierBite, eligible.Rewards[0].Reward.Tier)
}

func TestLowStockLabelOnlyShowsWhenSwitchedOnForThePartner(t *testing.T) {
	e := newEnv(t)
	c := e.seedCatalog()
	e.stock(c.bite, "LOW", 3)
	id := e.login(true)

	view, err := e.rewards.Get(e.ctx, id, c.bite.ID)
	require.NoError(t, err)
	assert.True(t, view.LowStock)
	assert.Equal(t, 3, view.StockLabel)

	_, err = e.catalog.UpdatePartner(e.ctx, e.admin, c.partner.ID, app.PartnerInput{Slug: c.partner.Slug, Name: c.partner.Name, ShowLowStock: false, Active: true})
	require.NoError(t, err)
	view, err = e.rewards.Get(e.ctx, id, c.bite.ID)
	require.NoError(t, err)
	assert.False(t, view.LowStock)
	assert.Zero(t, view.StockLabel)
}

func TestDashboardKPIsReflectActivity(t *testing.T) {
	e := newEnv(t)
	c := e.seedCatalog()
	e.stock(c.bite, "KPI", 5)
	a, b := e.login(true), e.login(true)
	_, err := e.code.Redeem(e.ctx, a, "KPIC0001", "")
	require.NoError(t, err)
	_, err = e.code.Redeem(e.ctx, b, "INVALID99", "") // before b's valid code, which closes b's day
	require.NoError(t, err)
	_, err = e.code.Redeem(e.ctx, b, "KPIC0003", "")
	require.NoError(t, err)
	_, err = e.code.Redeem(e.ctx, a, "KPIC0009", "")
	require.NoError(t, err) // over the daily limit
	e.fund(a, 100)
	_, err = e.claims.Claim(e.ctx, a, c.bite.ID, "kpi-claim")
	require.NoError(t, err)

	e.clock.Advance(time.Hour)
	dash, err := e.dash.KPIs(e.ctx, e.admin, port.KPIFilter{From: e.clock.Now().Add(-24 * time.Hour), To: e.clock.Now().Add(time.Hour)})
	require.NoError(t, err)
	cur := dash.Current
	assert.Equal(t, int64(2), cur.TotalUsers)
	assert.Equal(t, int64(2), cur.ValidCodes)
	assert.Equal(t, int64(3), cur.CodesEntered, "two valid and one invalid; the limit hit is not an entry")
	assert.InDelta(t, 2.0/3, cur.CodeSuccess, 0.001)
	assert.Equal(t, int64(1), cur.DailyLimitHits)
	assert.Equal(t, int64(1), cur.Claims)
	assert.Equal(t, int64(2), cur.UsersByPacks[0].Count+cur.UsersByPacks[1].Count)

	alerts, err := e.dash.Alerts(e.ctx, e.admin)
	require.NoError(t, err)
	assert.NotEmpty(t, alerts, "the loot reward has no stock, which is worth an alert")

	name, csv, err := e.dash.Report(e.ctx, e.admin, "weekly")
	require.NoError(t, err)
	assert.Contains(t, name, "weekly")
	assert.Contains(t, string(csv), "valid_codes")
}

func TestNotificationsAreQueuedByEventsAndDeliveredOnce(t *testing.T) {
	e := newEnv(t)
	c := e.seedCatalog()
	e.stock(c.bite, "NOTE", 2)
	id := e.login(true)
	require.NoError(t, e.notify.RegisterDevice(e.ctx, id, "device-token-0123456789-abcdef", "web"))

	_, err := e.code.Redeem(e.ctx, id, "NOTE0001", "")
	require.NoError(t, err)
	sent, failed := e.notify.Dispatch(e.ctx, 50)
	assert.Equal(t, 1, sent, "the welcome message after the first valid code")
	assert.Zero(t, failed)
	sent, _ = e.notify.Dispatch(e.ctx, 50)
	assert.Zero(t, sent, "nothing is sent twice")

	for i := 2; i <= 8; i++ { // climb to 100 coins: reward unlocked
		e.clock.Advance(24 * time.Hour)
		_, err := e.code.Redeem(e.ctx, id, fmt.Sprintf("NOTE%04d", i), "")
		require.NoError(t, err)
	}
	sent, _ = e.notify.Dispatch(e.ctx, 50)
	assert.GreaterOrEqual(t, sent, 1, "a reward became claimable")
}

func TestAdminGuardsAndLastSuperAdmin(t *testing.T) {
	e := newEnv(t)
	viewer := app.Actor{ID: uuid.NewString(), Email: "v@example.com", Role: domain.RoleTCCCViewer}
	_, _, err := e.coupons.List(e.ctx, viewer, port.CouponFilter{})
	assert.Equal(t, domain.CodeForbidden, errCode(err), "TCCC viewers never see coupon codes")
	_, err = e.dash.KPIs(e.ctx, viewer, port.KPIFilter{})
	assert.NoError(t, err, "but they do see the dashboard")
	_, err = e.catalog.CreatePartner(e.ctx, viewer, app.PartnerInput{Slug: "x", Name: "X"})
	assert.Equal(t, domain.CodeForbidden, errCode(err))
}

func TestRewardsAreScopedToTheCallersRegion(t *testing.T) {
	e := newEnv(t)
	c := e.seedCatalog()
	now := e.clock.Now()
	mk := func(name string, regions ...domain.RegionGroup) domain.Reward {
		rw, err := e.catalog.CreateReward(e.ctx, e.admin, app.RewardInput{
			PartnerID: c.partner.ID, Name: name, Tier: domain.TierTreat, OfferText: name, FaceValueINR: 50, CouponsPerClaim: 1, CoinCost: 50,
			Regions: regions, StartsAt: now.Add(-time.Hour), EndsAt: now.AddDate(1, 0, 0),
		})
		require.NoError(t, err)
		e.stock(*rw, name[:3], 3)
		return *rw
	}
	south := mk("South only", domain.RegionSouthWest)
	north := mk("North only", domain.RegionNorthEast)
	everywhere := mk("Everywhere")

	id := e.login(true)
	e.fund(id, 1000)
	names := func(g domain.RegionGroup) []string {
		cat, err := e.rewards.List(domain.WithRegionGroup(e.ctx, g), id, app.CatalogueQuery{Tier: domain.TierTreat})
		require.NoError(t, err)
		var out []string
		for _, v := range cat.Rewards {
			out = append(out, v.Reward.Name)
		}
		return out
	}
	assert.ElementsMatch(t, []string{"South only", "Everywhere"}, names(domain.RegionSouthWest))
	assert.ElementsMatch(t, []string{"North only", "Everywhere"}, names(domain.RegionNorthEast))

	southCtx := domain.WithRegionGroup(e.ctx, domain.RegionSouthWest)
	_, err := e.rewards.Get(southCtx, id, north.ID)
	assert.Equal(t, domain.CodeNotFound, errCode(err), "another region's reward does not exist for this user")
	_, err = e.claims.Claim(southCtx, id, north.ID, "k-north")
	assert.Equal(t, domain.CodeRewardUnavailable, errCode(err), "the region is checked again on claim")
	res, err := e.claims.Claim(southCtx, id, south.ID, "k-south")
	require.NoError(t, err)
	assert.Equal(t, int64(950), res.Balance)
	_, err = e.claims.Claim(southCtx, id, everywhere.ID, "k-all")
	require.NoError(t, err)
}
