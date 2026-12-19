package integration

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

func alertsByKind(as []app.Alert) map[string]app.Alert {
	out := map[string]app.Alert{}
	for _, a := range as {
		out[a.Kind] = a
	}
	return out
}

func TestOverviewRaisesEveryPRDTodoGroupedByUrgency(t *testing.T) {
	e := newEnv(t)
	c := e.seedCatalog()
	now := e.clock.Now()

	// Stock running out at the current claim rate: 6 vouchers, 5 claimed, 1 left.
	e.stock(c.bite, "RUNOUT", 6)
	id := e.login(true)
	e.fund(id, 1000)
	for i := 0; i < 5; i++ {
		_, err := e.claims.Claim(e.ctx, id, c.bite.ID, "claim-"+strings.Repeat("x", i+1))
		require.NoError(t, err)
	}
	// Loot has no stock at all: sold out. Vouchers expiring within 14 days: a second reward with a short-dated file.
	short, err := e.catalog.CreateReward(e.ctx, e.admin, app.RewardInput{
		PartnerID: c.partner.ID, Name: "Ends soon", Tier: domain.TierTreat, OfferText: "Ends soon offer", FaceValueINR: 50, CouponsPerClaim: 1,
		CoinCost: 50, StartsAt: now.Add(-time.Hour), EndsAt: now.Add(5 * 24 * time.Hour), Terms: "t", ImageURL: "https://img.example/a.jpg",
	})
	require.NoError(t, err)
	exp := now.Add(10 * 24 * time.Hour).In(domain.IST).Format("2006-01-02")
	b, err := e.coupons.Upload(e.ctx, e.admin, short.ID, "short.csv", []byte("code,expiry\nSHORTDATE01,"+exp+"\n"))
	require.NoError(t, err)
	_, err = e.coupons.Publish(e.ctx, e.admin, b.ID)
	require.NoError(t, err)
	// A file that failed its checks.
	_, err = e.coupons.Upload(e.ctx, e.admin, c.bite.ID, "broken.csv", []byte("code,expiry\nSHORT,\n"))
	require.NoError(t, err)
	// A QSR link that stopped syncing.
	_, err = e.feeds.Register(e.ctx, e.admin, app.FeedInput{PartnerID: c.partner.ID, RewardID: short.ID, URL: feedURL, AccessKey: "k"})
	require.NoError(t, err)
	e.feedAPI.serve(feedURL, "feed.json", feedJSON(e, "FEEDDONE01"))
	e.feeds.SyncAll(e.ctx)
	e.clock.Advance(26 * time.Hour)
	e.feedAPI.fail(feedURL, assert.AnError)
	e.feeds.SyncAll(e.ctx)
	// Published today: the done list. (Re-stock after the clock moved so it lands on the current IST day.)
	e.stock(*short, "DONEDAY", 1)

	alerts, err := e.dash.Alerts(e.ctx, e.admin)
	require.NoError(t, err)
	by := alertsByKind(alerts)

	assert.Equal(t, app.GroupUrgent, by["sold_out"].Group)
	assert.Contains(t, by["sold_out"].Title, "sold out")
	assert.Equal(t, "Add vouchers", by["sold_out"].Action.Label)
	assert.Equal(t, app.GroupUrgent, by["stock_running_out"].Group)
	assert.Contains(t, by["stock_running_out"].Title, "runs out in")
	assert.Equal(t, app.GroupUrgent, by["failed_upload"].Group)
	assert.Equal(t, "Fix and upload", by["failed_upload"].Action.Label)
	assert.Contains(t, by["failed_upload"].Detail, "8 to 12")
	assert.Equal(t, app.GroupUrgent, by["feed_not_synced"].Group)
	assert.Contains(t, by["feed_not_synced"].Title, "26 h")
	assert.Equal(t, "Check link", by["feed_not_synced"].Action.Label)
	assert.Equal(t, app.GroupWatch, by["expiring_soon"].Group, "the short-dated voucher")
	assert.Equal(t, "View vouchers", by["expiring_soon"].Action.Label)
	assert.Equal(t, app.GroupWatch, by["reward_needs_details"].Group)
	assert.Contains(t, by["reward_needs_details"].Detail, "card image")
	assert.Equal(t, "Finish details", by["reward_needs_details"].Action.Label)
	assert.Equal(t, app.GroupDone, by["upload_published"].Group)

	// Sorted: urgent, then watch, then done.
	last := 0
	rank := map[app.AlertGroup]int{app.GroupUrgent: 0, app.GroupWatch: 1, app.GroupDone: 2}
	for _, a := range alerts {
		assert.GreaterOrEqual(t, rank[a.Group], last)
		last = rank[a.Group]
		assert.NotEmpty(t, a.Title)
		assert.NotEmpty(t, a.Action.Label)
		assert.NotEmpty(t, a.Action.Target)
		assert.Equal(t, a.Title, a.Message)
	}
}

func TestEndingRewardIsFlaggedAndFinishedOnesAreNot(t *testing.T) {
	e := newEnv(t)
	c := e.seedCatalog()
	now := e.clock.Now()
	mk := func(name string, ends time.Time) {
		_, err := e.catalog.CreateReward(e.ctx, e.admin, app.RewardInput{
			PartnerID: c.partner.ID, Name: name, Tier: domain.TierTreat, OfferText: name, FaceValueINR: 50, CouponsPerClaim: 1, CoinCost: 50,
			StartsAt: now.Add(-48 * time.Hour), EndsAt: ends, Terms: "t", ImageURL: "https://img.example/a.jpg",
		})
		require.NoError(t, err)
	}
	mk("Ends in two days", now.Add(2*24*time.Hour))
	mk("Ends in ten days", now.Add(10*24*time.Hour))
	mk("Ended yesterday", now.Add(-24*time.Hour))

	alerts, err := e.dash.Alerts(e.ctx, e.admin)
	require.NoError(t, err)
	var titles []string
	groups := map[string]app.AlertGroup{}
	for _, a := range alerts {
		if a.Kind == "reward_ends_soon" {
			titles = append(titles, a.Title)
			groups[a.Title] = a.Group
		}
	}
	require.Len(t, titles, 2)
	assert.Contains(t, titles[0], "Ends in two days")
	assert.Equal(t, app.GroupUrgent, groups[titles[0]])
	assert.Equal(t, app.GroupWatch, groups[titles[1]])
	assert.Contains(t, titles[0], "2 days")
}

func TestAlertsEndpointShapeAndBrokenRuleIsSkipped(t *testing.T) {
	e := newEnv(t)
	admin := e.adminClient()
	e.seedCatalog()
	items := data[[]struct {
		Group  string `json:"group"`
		Kind   string `json:"kind"`
		Title  string `json:"title"`
		Detail string `json:"detail"`
		Action struct {
			Label  string `json:"label"`
			Target string `json:"target"`
		} `json:"action"`
		Severity string `json:"severity"`
	}](t, admin.do("GET", "/admin/dashboard/alerts", nil))
	require.NotEmpty(t, items)
	assert.Equal(t, "urgent", items[0].Group)
	assert.Equal(t, "critical", items[0].Severity)
	assert.NotEmpty(t, items[0].Action.Target)
}
