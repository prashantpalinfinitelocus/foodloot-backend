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

// withMonthlyClaimCap swaps in claim and reward services with the given programme-wide cap, as MONTHLY_CLAIM_LIMIT does.
func (e *env) withMonthlyClaimCap(n int) {
	ids := security.UUIDGenerator{}
	fraud := app.NewFraudService(e.store, e.clock, ids, app.NewAuditService(e.store, e.clock, ids))
	campaign := domain.CampaignWindow{End: time.Date(2027, 12, 31, 23, 59, 59, 0, domain.IST)}
	e.claims = app.NewClaimService(e.store, e.clock, ids, e.metrics, fraud, app.WithClaimCampaign(campaign), app.WithMonthlyClaimCap(n))
	e.rewards = app.NewRewardService(e.store, e.clock, app.WithRewardMonthlyClaimCap(n))
}

func TestMonthlyClaimCapAppliesAcrossRewards(t *testing.T) {
	e := newEnv(t)
	e.withMonthlyClaimCap(3)
	c := e.seedCatalog()
	e.stock(c.bite, "CAPB", 6)
	now := e.clock.Now()
	treat, err := e.catalog.CreateReward(e.ctx, e.admin, app.RewardInput{PartnerID: c.partner.ID, Name: "Treat", Tier: domain.TierTreat, OfferText: "t",
		FaceValueINR: 20, CouponsPerClaim: 1, CoinCost: 30, StartsAt: now.Add(-time.Hour), EndsAt: now.AddDate(1, 0, 0)})
	require.NoError(t, err)
	e.stock(*treat, "CAPT", 6)
	id := e.login(true)
	e.fund(id, 5000)

	for i, rw := range []string{c.bite.ID, treat.ID, c.bite.ID} {
		_, err := e.claims.Claim(e.ctx, id, rw, "cap-"+string(rune('a'+i)))
		require.NoError(t, err, "claim %d", i+1)
	}
	_, err = e.claims.Claim(e.ctx, id, treat.ID, "cap-d")
	assert.Equal(t, domain.CodeClaimLimitReached, errCode(err), "a fourth claim is refused even on a different reward")

	view, err := e.rewards.Get(e.ctx, id, treat.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.ReasonLimitReached, view.Eligibility.Reason, "the tile reads Limit reached")

	e.clock.Advance(32 * 24 * time.Hour)
	_, err = e.claims.Claim(e.ctx, id, treat.ID, "cap-e")
	assert.NoError(t, err, "the count starts again with the IST month")
}

func TestZeroMonthlyClaimCapMeansNoCap(t *testing.T) {
	e := newEnv(t)
	e.withMonthlyClaimCap(0)
	c := e.seedCatalog()
	e.stock(c.bite, "NOCAP", 4)
	id := e.login(true)
	e.fund(id, 5000)
	for i := 0; i < 4; i++ {
		_, err := e.claims.Claim(e.ctx, id, c.bite.ID, "nc-"+string(rune('a'+i)))
		require.NoError(t, err)
	}
}
