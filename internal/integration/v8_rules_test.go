package integration

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

const orderURL = "https://www.burgerhub.example/order"

func TestAdminOptionsExposeTierCostBands(t *testing.T) {
	e := newEnv(t)
	opts := data[struct {
		Tiers []struct {
			Key          string `json:"key"`
			UnlockPoints int64  `json:"unlock_points"`
			MinPoints    int64  `json:"min_points"`
			MaxPoints    int64  `json:"max_points"`
		} `json:"tiers"`
		RewardStatuses []struct{ Value, Label string } `json:"reward_statuses"`
	}](t, e.adminClient().do("GET", "/admin/options", nil))
	type band struct{ unlock, min, max int64 }
	got := map[string]band{}
	for _, tr := range opts.Tiers {
		got[tr.Key] = band{tr.UnlockPoints, tr.MinPoints, tr.MaxPoints}
	}
	assert.Equal(t, map[string]band{"treat": {30, 30, 99}, "bite": {100, 100, 279}, "feast": {280, 280, 54599}, "loot": {54600, 54600, 54600}}, got)
	var statuses []string
	for _, s := range opts.RewardStatuses {
		statuses = append(statuses, s.Value)
	}
	assert.Equal(t, []string{"live", "paused", "sold_out", "scheduled", "ended"}, statuses)

	cfg := data[struct {
		Tiers []struct {
			Key          string `json:"key"`
			UnlockPoints int64  `json:"unlock_points"`
		} `json:"tiers"`
	}](t, (&client{t: t, handler: e.router()}).do("GET", "/config", nil))
	require.Len(t, cfg.Tiers, 4)
	assert.EqualValues(t, 30, cfg.Tiers[0].UnlockPoints)
	assert.EqualValues(t, 280, cfg.Tiers[2].UnlockPoints)
}

func TestAdminRewardCostBandIsEnforcedOnCreateAndUpdate(t *testing.T) {
	e := newEnv(t)
	admin := e.adminClient()
	p := data[map[string]any](t, admin.do("POST", "/admin/partners", map[string]any{"slug": "band", "name": "Band", "active": true}))
	now := e.clock.Now()
	body := func(tier string, cost int64) map[string]any {
		return map[string]any{"partner_id": p["id"], "name": "Rs 50 off", "tier": tier, "offer_text": "x", "face_value_inr": 50, "coupons_per_claim": 1,
			"coin_cost": cost, "starts_at": now.Add(-time.Hour), "ends_at": now.AddDate(1, 0, 0)}
	}
	r := admin.do("POST", "/admin/rewards", body("bite", 600))
	assert.Equal(t, 400, r.Status)
	assert.Contains(t, string(r.Body), "bite reward must cost 100 to 279 Points")
	assert.Equal(t, 400, admin.do("POST", "/admin/rewards", body("treat", 100)).Status)
	assert.Equal(t, 400, admin.do("POST", "/admin/rewards", body("feast", 279)).Status)
	rw := data[map[string]any](t, admin.do("POST", "/admin/rewards", body("treat", 30)))
	assert.Equal(t, 200, admin.do("PUT", "/admin/rewards/"+rw["id"].(string), body("treat", 99)).Status)
	assert.Equal(t, 400, admin.do("PUT", "/admin/rewards/"+rw["id"].(string), body("treat", 100)).Status)
}

func TestPartnerOrderURLReachesEveryPublicPartnerObject(t *testing.T) {
	e := newEnv(t)
	admin := e.adminClient()
	for _, bad := range []string{"http://x.example/o", "javascript:alert(1)", "/order"} {
		assert.Equal(t, 400, admin.do("POST", "/admin/partners", map[string]any{"slug": "b", "name": "B", "order_url": bad, "active": true}).Status, bad)
	}
	p := data[map[string]any](t, admin.do("POST", "/admin/partners", map[string]any{"slug": "burger", "name": "Burger Hub", "order_url": orderURL, "active": true}))
	assert.Equal(t, orderURL, p["order_url"])
	pid := p["id"].(string)
	now := e.clock.Now()
	mk := func(name, tier string, face int64, per int, cost int64) string {
		rw := data[map[string]any](t, admin.do("POST", "/admin/rewards", map[string]any{"partner_id": pid, "name": name, "tier": tier, "offer_text": name,
			"face_value_inr": face, "coupons_per_claim": per, "coin_cost": cost, "starts_at": now.Add(-time.Hour), "ends_at": now.AddDate(1, 0, 0)}))
		return rw["id"].(string)
	}
	bite := mk("Bite", "bite", 50, 1, 100)
	loot := mk("Loot", "loot", 3333, 3, domain.LootCoinThreshold)
	publishFor := func(rid, prefix string, n int) {
		var csv = "code,expiry\n"
		for i := 0; i < n; i++ {
			csv += prefix + string(rune('A'+i)) + "XYZQRST,2027-08-30\n"
		}
		up := postFile(admin, "/admin/coupon-batches", "file", prefix+".csv", []byte(csv), map[string]string{"reward_id": rid})
		require.Equal(t, 201, up.Status, string(up.Body))
		require.Equal(t, 200, admin.do("POST", "/admin/coupon-batches/"+data[map[string]any](t, up)["id"].(string)+"/publish", nil).Status)
	}
	publishFor(bite, "BIT", 2)

	u := e.apiUser(&client{t: t, handler: e.router()}, "9866666666")
	e.fund(userIDFromToken(t, e, u.token), 200)

	type partner struct {
		OrderURL string `json:"order_url"`
	}
	list := data[struct {
		Rewards []struct {
			Partner partner `json:"partner"`
		} `json:"rewards"`
	}](t, u.do("GET", "/rewards", nil))
	require.NotEmpty(t, list.Rewards)
	assert.Equal(t, orderURL, list.Rewards[0].Partner.OrderURL)

	home := data[[]struct {
		Partner partner `json:"partner"`
		Offers  []struct {
			Partner partner `json:"partner"`
		} `json:"offers"`
	}](t, u.do("GET", "/home/partners", nil))
	require.NotEmpty(t, home)
	assert.Equal(t, orderURL, home[0].Partner.OrderURL)
	assert.Equal(t, orderURL, home[0].Offers[0].Partner.OrderURL)

	one := data[struct {
		Partner partner `json:"partner"`
	}](t, u.do("GET", "/rewards/"+bite, nil))
	assert.Equal(t, orderURL, one.Partner.OrderURL)

	claim := data[struct {
		Reward struct {
			Partner partner `json:"partner"`
		} `json:"reward"`
	}](t, u.do("POST", "/rewards/"+bite+"/claim", nil, "Idempotency-Key", "o1"))
	assert.Equal(t, orderURL, claim.Reward.Partner.OrderURL)

	wins := data[struct {
		Items []struct {
			PartnerOrderURL string `json:"partner_order_url"`
		} `json:"items"`
	}](t, u.do("GET", "/wins", nil))
	require.Len(t, wins.Items, 1)
	assert.Equal(t, orderURL, wins.Items[0].PartnerOrderURL)

	lootView := data[struct {
		Options []struct {
			Partner partner `json:"partner"`
		} `json:"options"`
	}](t, u.do("GET", "/loot", nil))
	require.Len(t, lootView.Options, 1)
	assert.Equal(t, orderURL, lootView.Options[0].Partner.OrderURL)
	_ = loot
}

func TestRewardOutsideItsDatesIsHiddenAndNotClaimable(t *testing.T) {
	e := newEnv(t)
	admin := e.adminClient()
	c := e.seedCatalog()
	now := e.clock.Now()
	mk := func(name string, from, to time.Time) domain.Reward {
		rw, err := e.catalog.CreateReward(e.ctx, e.admin, app.RewardInput{PartnerID: c.partner.ID, Name: name, Tier: domain.TierTreat, OfferText: name,
			FaceValueINR: 50, CouponsPerClaim: 1, CoinCost: 50, StartsAt: from, EndsAt: to})
		require.NoError(t, err)
		e.stock(*rw, name[:3], 2)
		return *rw
	}
	soon := mk("Soon", now.Add(24*time.Hour), now.AddDate(1, 0, 0))
	gone := mk("Gone", now.AddDate(0, -1, 0), now.Add(-time.Hour))
	liveR := mk("Live", now.Add(-time.Hour), now.AddDate(1, 0, 0))

	u := e.apiUser(&client{t: t, handler: e.router()}, "9877777777")
	e.fund(userIDFromToken(t, e, u.token), 500)
	ids := func(path string) []string {
		var out []string
		for _, r := range data[struct {
			Rewards []struct {
				ID string `json:"id"`
			} `json:"rewards"`
		}](t, u.do("GET", path, nil)).Rewards {
			out = append(out, r.ID)
		}
		return out
	}
	listed := ids("/rewards")
	assert.Contains(t, listed, liveR.ID)
	assert.NotContains(t, listed, soon.ID)
	assert.NotContains(t, listed, gone.ID)
	assert.Equal(t, 404, u.do("GET", "/rewards/"+soon.ID, nil).Status)
	home := data[[]struct {
		Offers []struct {
			ID string `json:"id"`
		} `json:"offers"`
	}](t, u.do("GET", "/home/partners", nil))
	for _, h := range home {
		for _, o := range h.Offers {
			assert.NotContains(t, []string{soon.ID, gone.ID}, o.ID)
		}
	}
	for _, rw := range []domain.Reward{soon, gone} {
		r := u.do("POST", "/rewards/"+rw.ID+"/claim", nil, "Idempotency-Key", "w-"+rw.Name)
		assert.Equal(t, 409, r.Status, rw.Name)
		assert.Equal(t, "REWARD_UNAVAILABLE", r.code(), rw.Name)
	}

	admins := data[[]struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Paused bool   `json:"paused"`
	}](t, admin.do("GET", "/admin/rewards", nil))
	status := map[string]string{}
	for _, a := range admins {
		status[a.ID] = a.Status
	}
	assert.Equal(t, "scheduled", status[soon.ID], "admin lists still show out-of-window rewards")
	assert.Equal(t, "ended", status[gone.ID])
	assert.Equal(t, "live", status[liveR.ID])
	assert.Equal(t, "sold_out", status[c.bite.ID], "no vouchers published for the seed Bite")

	assert.Equal(t, 200, admin.do("POST", "/admin/rewards/"+liveR.ID+"/pause", nil).Status)
	one := data[struct {
		Status string `json:"status"`
		Paused bool   `json:"paused"`
	}](t, admin.do("GET", "/admin/rewards/"+liveR.ID, nil))
	assert.Equal(t, "paused", one.Status)
	assert.True(t, one.Paused)
}

func TestBaseTierMonthlyCapDefaultsToFive(t *testing.T) {
	e := newEnv(t)
	c := e.seedCatalog()
	now := e.clock.Now()
	rw, err := e.catalog.CreateReward(e.ctx, e.admin, app.RewardInput{PartnerID: c.partner.ID, Name: "Treat", Tier: domain.TierTreat, OfferText: "t",
		FaceValueINR: 20, CouponsPerClaim: 1, CoinCost: 30, StartsAt: now.Add(-time.Hour), EndsAt: now.AddDate(1, 0, 0)})
	require.NoError(t, err)
	e.stock(*rw, "TRT", 8)
	id := e.login(true)
	e.fund(id, 1000)
	for i := 0; i < 5; i++ {
		_, err := e.claims.Claim(e.ctx, id, rw.ID, "m-"+string(rune('a'+i)))
		require.NoError(t, err, "claim %d", i+1)
	}
	_, err = e.claims.Claim(e.ctx, id, rw.ID, "m-6")
	assert.Equal(t, domain.CodeClaimLimitReached, errCode(err), "the sixth claim in a month is refused")
	e.clock.Advance(32 * 24 * time.Hour)
	_, err = e.claims.Claim(e.ctx, id, rw.ID, "m-7")
	assert.NoError(t, err, "the cap resets with the IST month")
}

func TestInsufficientPointsMessageSaysPoints(t *testing.T) {
	e := newEnv(t)
	c := e.seedCatalog()
	e.stock(c.bite, "POINTS", 1)
	id := e.login(true)
	_, err := e.claims.Claim(e.ctx, id, c.bite.ID, "p1")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not enough Points")
}
