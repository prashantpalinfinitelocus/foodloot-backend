package integration

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// FL-063: the offer page's "valid till" is the expiry of the voucher the user receives, not the reward's own end date.
func TestOfferValidityIsTheVouchersExpiry(t *testing.T) {
	e := newEnv(t)
	c := e.seedCatalog()
	id := e.login(true)
	e.fund(id, 500)

	view, err := e.rewards.Get(e.ctx, id, c.bite.ID)
	require.NoError(t, err)
	assert.Equal(t, c.bite.EndsAt.Unix(), view.ValidTill().Unix(), "no stock yet: the reward's end date is all there is")

	e.stock(c.bite, "VAL", 3)
	view, err = e.rewards.Get(e.ctx, id, c.bite.ID)
	require.NoError(t, err)
	assert.NotEqual(t, c.bite.EndsAt.Unix(), view.ValidTill().Unix())

	won, err := e.claims.Claim(e.ctx, id, c.bite.ID, "val-1")
	require.NoError(t, err)
	assert.Equal(t, won.Coupons[0].ExpiresAt.Unix(), view.ValidTill().Unix(), "the offer promised exactly what the voucher says")
}

// FL-144: every reward and voucher change is on the audit log, with who and what; one reward's history can be pulled up.
func TestAuditLogShowsWhoChangedWhat(t *testing.T) {
	e := newEnv(t)
	c := e.seedCatalog()
	_, err := e.catalog.UpdateReward(e.ctx, e.admin, c.bite.ID, app.RewardInput{
		PartnerID: c.partner.ID, Name: c.bite.Name, Tier: c.bite.Tier, OfferText: c.bite.OfferText, FaceValueINR: 20, CouponsPerClaim: 1,
		CoinCost: 150, StartsAt: c.bite.StartsAt, EndsAt: c.bite.EndsAt, LowStockLevel: c.bite.LowStockLevel,
	})
	require.NoError(t, err)
	e.stock(c.bite, "AUD", 2)

	entries, total, err := e.audit.List(e.ctx, e.admin, port.AuditFilter{EntityType: "reward", EntityID: c.bite.ID, Page: port.Page{Limit: 20}})
	require.NoError(t, err)
	require.EqualValues(t, 2, total, "this reward's create and update, nobody else's")
	var update *domain.AuditEntry
	for i := range entries {
		if entries[i].Action == "reward.update" {
			update = &entries[i]
		}
	}
	require.NotNil(t, update, "the edit is on the log")
	assert.NotEmpty(t, update.ActorEmail, "who")
	changes, ok := update.Metadata["changes"].(map[string]any)
	require.True(t, ok, "what")
	assert.Contains(t, changes, "coin_cost")

	batches, _, err := e.audit.List(e.ctx, e.admin, port.AuditFilter{EntityType: "coupon_batch", Page: port.Page{Limit: 20}})
	require.NoError(t, err)
	assert.GreaterOrEqual(t, len(batches), 2, "voucher uploads and publishes are logged too")
}
