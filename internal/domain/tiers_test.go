package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// PRD v8: the tiers unlock after 2, 4, 7 and 104 packs of earning 10, 20, 30...
func TestTierUnlockPointsMatchPacksOfEarning(t *testing.T) {
	want := map[Tier]int{TierTreat: 2, TierBite: 4, TierFeast: 7, TierLoot: 104}
	values := map[Tier]int64{TierTreat: 30, TierBite: 100, TierFeast: 280, TierLoot: 54_600}
	for tier, packs := range want {
		assert.Equal(t, values[tier], TierUnlockPoints[tier], tier)
		assert.Equal(t, TierUnlockPoints[tier], CoinsAfterPacks(packs), "%s unlocks after %d packs", tier, packs)
	}
	for n := 2; n <= 104; n++ {
		assert.Equal(t, CoinStep, CoinsForSequence(n)-CoinsForSequence(n-1), "each code earns 10 more than the last")
	}
}

func TestTierCostBands(t *testing.T) {
	tests := []struct {
		tier     Tier
		min, max int64
	}{
		{TierTreat, 30, 99}, {TierBite, 100, 279}, {TierFeast, 280, 54_599}, {TierLoot, 54_600, 54_600},
	}
	for _, tc := range tests {
		lo, hi := TierCostBand(tc.tier)
		assert.Equal(t, tc.min, lo, tc.tier)
		assert.Equal(t, tc.max, hi, tc.tier)
	}
}

func TestRewardCostMustSitInItsTierBand(t *testing.T) {
	base := func(tier Tier, cost int64) Reward {
		r := Reward{Name: "Rs 50 off", OfferText: "x", Tier: tier, FaceValueINR: 50, CouponsPerClaim: 1, CoinCost: cost,
			StartsAt: time.Now(), EndsAt: time.Now().Add(time.Hour)}
		if tier == TierLoot {
			r.FaceValueINR, r.CouponsPerClaim = 3333, 3
		}
		return r
	}
	for _, tc := range []struct {
		tier Tier
		cost int64
		ok   bool
	}{
		{TierTreat, 29, false}, {TierTreat, 30, true}, {TierTreat, 99, true}, {TierTreat, 100, false},
		{TierBite, 99, false}, {TierBite, 100, true}, {TierBite, 279, true}, {TierBite, 280, false},
		{TierFeast, 279, false}, {TierFeast, 280, true}, {TierFeast, 54_599, true}, {TierFeast, 54_600, false},
		{TierLoot, 54_599, false}, {TierLoot, 54_600, true}, {TierLoot, 54_601, false},
	} {
		err := base(tc.tier, tc.cost).Validate()
		if tc.ok {
			assert.NoError(t, err, "%s at %d", tc.tier, tc.cost)
			continue
		}
		require.Error(t, err, "%s at %d", tc.tier, tc.cost)
		assert.Contains(t, err.Error(), "must cost")
	}
	err := base(TierBite, 600).Validate()
	assert.Contains(t, err.Error(), "bite reward must cost 100 to 279 Points")
	assert.Contains(t, base(TierLoot, 1000).Validate().Error(), "exactly 54,600 Points")
}

func TestAdminStatusPriority(t *testing.T) {
	now := time.Date(2027, 3, 1, 12, 0, 0, 0, IST)
	live := Reward{CouponsPerClaim: 1, StartsAt: now.Add(-time.Hour), EndsAt: now.Add(time.Hour)}
	with := func(f func(*Reward)) Reward { r := live; f(&r); return r }
	tests := []struct {
		name  string
		r     Reward
		stock int
		want  AdminRewardStatus
	}{
		{"live", live, 5, AdminLive},
		{"sold out", live, 0, AdminSoldOut},
		{"paused beats everything", with(func(r *Reward) { r.Status = RewardPaused; r.EndsAt = now.Add(-time.Minute) }), 0, AdminPaused},
		{"ended beats sold out", with(func(r *Reward) { r.EndsAt = now }), 0, AdminEnded},
		{"scheduled beats sold out", with(func(r *Reward) { r.StartsAt = now.Add(time.Minute) }), 0, AdminScheduled},
		{"multi-coupon claim needs full stock", with(func(r *Reward) { r.CouponsPerClaim = 3 }), 2, AdminSoldOut},
	}
	for _, tc := range tests {
		assert.Equal(t, tc.want, tc.r.AdminStatus(tc.stock, now), tc.name)
	}
}

func TestBaseTiersGetADefaultMonthlyCap(t *testing.T) {
	ten := 10
	assert.Equal(t, 5, Reward{Tier: TierTreat}.EffectiveMonthlyLimit())
	assert.Equal(t, 5, Reward{Tier: TierBite}.EffectiveMonthlyLimit())
	assert.Equal(t, 10, Reward{Tier: TierBite, MonthlyLimit: &ten}.EffectiveMonthlyLimit())
	assert.Greater(t, Reward{Tier: TierFeast}.EffectiveMonthlyLimit(), 1_000_000)
}
