package integration

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// PRD v8, edge cases: "Campaign has ended: code entry and claims closed; My wins still open".
func TestCampaignEndClosesCodesAndClaimsButKeepsMyWins(t *testing.T) {
	e := newEnv(t)
	c := e.seedCatalog()
	e.stock(c.bite, "BITE", 4)
	id := e.login(true)
	e.fund(id, 500)

	res, err := e.claims.Claim(e.ctx, id, c.bite.ID, "before-end")
	require.NoError(t, err, "a claim inside the campaign succeeds")

	e.clock.Advance(time.Date(2028, 1, 1, 0, 0, 1, 0, domain.IST).Sub(e.clock.Now()))

	_, err = e.claims.Claim(e.ctx, id, c.bite.ID, "after-end")
	assert.Equal(t, domain.CodeCampaignEnded, errCode(err), "no new claims once the campaign is over")

	_, err = e.code.Redeem(e.ctx, id, "PACK0001", "code-after-end")
	assert.Equal(t, domain.CodeCampaignEnded, errCode(err), "no code entry once the campaign is over")

	again, err := e.claims.Claim(e.ctx, id, c.bite.ID, "before-end")
	require.NoError(t, err, "a retry of a claim made in time still returns it")
	assert.True(t, again.Replayed)
	assert.Equal(t, res.Claim.ID, again.Claim.ID)

	wins, total, err := e.claims.Wins(e.ctx, id, port.Page{Limit: 10})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total, "My wins stays open")
	assert.Len(t, wins, 1)
}
