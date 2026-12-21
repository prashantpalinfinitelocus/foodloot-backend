package integration

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

const feedURL = "https://api.dominos.example/vouchers"

func feedJSON(e *env, codes ...string) string {
	exp := e.clock.Now().Add(domain.CouponValidity).In(domain.IST).Format("2006-01-02")
	items := make([]string, len(codes))
	for i, c := range codes {
		items[i] = fmt.Sprintf(`{"code":%q,"expiry":%q}`, c, exp)
	}
	return "[" + strings.Join(items, ",") + "]"
}

func TestFeedSyncAddsNewVouchersOnceAndRecordsLastSynced(t *testing.T) {
	e := newEnv(t)
	c := e.seedCatalog()
	feed, err := e.feeds.Register(e.ctx, e.admin, app.FeedInput{PartnerID: c.partner.ID, RewardID: c.bite.ID, Name: "Domino's API", URL: feedURL, AccessKey: "s3cret-key"})
	require.NoError(t, err)
	assert.Nil(t, feed.LastSyncedAt)

	e.feedAPI.serve(feedURL, "feed.json", feedJSON(e, "FEEDCODE01", "FEEDCODE02"))
	synced, failed := e.feeds.SyncAll(e.ctx)
	assert.Equal(t, 1, synced)
	assert.Zero(t, failed)
	assert.Equal(t, "s3cret-key", e.feedAPI.lastKey, "the client is given the decrypted key")

	stock, err := e.store.Repos().Coupons.StockByReward(e.ctx, []string{c.bite.ID}, e.clock.Now())
	require.NoError(t, err)
	assert.Equal(t, 2, stock[c.bite.ID], "good rows from the feed go live without review")

	// The same payload again, plus one new code: only the new one is added; nothing is an error.
	e.clock.Advance(time.Hour)
	e.feedAPI.serve(feedURL, "feed.json", feedJSON(e, "FEEDCODE01", "FEEDCODE02", "FEEDCODE03"))
	e.feeds.SyncAll(e.ctx)
	stock, _ = e.store.Repos().Coupons.StockByReward(e.ctx, []string{c.bite.ID}, e.clock.Now())
	assert.Equal(t, 3, stock[c.bite.ID])

	e.clock.Advance(time.Hour)
	e.feeds.SyncAll(e.ctx)
	stock, _ = e.store.Repos().Coupons.StockByReward(e.ctx, []string{c.bite.ID}, e.clock.Now())
	assert.Equal(t, 3, stock[c.bite.ID], "re-running a sync is idempotent")
	batches, total, err := e.coupons.ListBatches(e.ctx, e.admin, c.bite.ID, port.Page{Limit: 10})
	require.NoError(t, err)
	assert.EqualValues(t, 2, total, "no empty batch for the run that found nothing new")
	assert.Equal(t, domain.SourceAPI, batches[0].Source)
	assert.Empty(t, batches[0].UploadedBy)

	feeds, err := e.feeds.List(e.ctx, e.admin)
	require.NoError(t, err)
	require.Len(t, feeds, 1)
	require.NotNil(t, feeds[0].LastSyncedAt)
	assert.True(t, feeds[0].LastSyncedAt.Equal(e.clock.Now()))
	assert.Empty(t, feeds[0].LastError)
	assert.NotContains(t, feeds[0].AccessKeySealed, "s3cret-key", "stored sealed")
}

func TestFeedFailureKeepsStockAndAgesTheFeed(t *testing.T) {
	e := newEnv(t)
	c := e.seedCatalog()
	e.stock(c.bite, "BITEOLD", 2)
	f, err := e.feeds.Register(e.ctx, e.admin, app.FeedInput{PartnerID: c.partner.ID, RewardID: c.bite.ID, URL: feedURL, AccessKey: "k"})
	require.NoError(t, err)

	e.feedAPI.serve(feedURL, "feed.json", feedJSON(e, "FEEDCODE01"))
	e.feeds.SyncAll(e.ctx)
	e.clock.Advance(26 * time.Hour)
	e.feedAPI.fail(feedURL, fmt.Errorf("feed answered HTTP 502"))
	synced, failed := e.feeds.SyncAll(e.ctx)
	assert.Zero(t, synced)
	assert.Equal(t, 1, failed)

	got, err := e.store.Repos().Feeds.Get(e.ctx, f.ID)
	require.NoError(t, err)
	assert.Contains(t, got.LastError, "502")
	assert.InDelta(t, 26, got.SyncAge(e.clock.Now()).Hours(), 0.1, "last_synced_at did not move")
	stock, _ := e.store.Repos().Coupons.StockByReward(e.ctx, []string{c.bite.ID}, e.clock.Now())
	assert.Equal(t, 3, stock[c.bite.ID], "existing stock stays live when the API is down")
}

func TestFeedWithOnlyBadRowsReportsWhyAndAddsNothing(t *testing.T) {
	e := newEnv(t)
	c := e.seedCatalog()
	f, err := e.feeds.Register(e.ctx, e.admin, app.FeedInput{PartnerID: c.partner.ID, RewardID: c.bite.ID, URL: feedURL, AccessKey: "k"})
	require.NoError(t, err)
	e.feedAPI.serve(feedURL, "feed.json", `[{"code":"SHORT"}]`)
	e.feeds.SyncAll(e.ctx)
	got, _ := e.store.Repos().Feeds.Get(e.ctx, f.ID)
	assert.Contains(t, got.LastError, "8 to 12")
	assert.Nil(t, got.LastSyncedAt)
}

func TestFeedAPIKeyIsNeverReturnedAndURLIsRedacted(t *testing.T) {
	e := newEnv(t)
	admin := e.adminClient()
	c := e.seedCatalog()
	res := admin.do("POST", "/admin/voucher-feeds", map[string]any{
		"partner_id": c.partner.ID, "reward_id": c.bite.ID, "name": "API", "url": feedURL + "?token=abc", "access_key": "super-secret-key",
	})
	require.Equal(t, 201, res.Status, string(res.Body))
	assert.NotContains(t, string(res.Body), "super-secret-key")
	assert.NotContains(t, string(res.Body), "token=abc")
	created := data[map[string]any](t, res)
	assert.Equal(t, true, created["has_access_key"])

	list := admin.do("GET", "/admin/voucher-feeds", nil)
	assert.NotContains(t, string(list.Body), "super-secret-key")
	assert.NotContains(t, string(list.Body), "sealed")
	assert.Len(t, data[[]map[string]any](t, list), 1)

	e.feedAPI.serve(feedURL+"?token=abc", "feed.json", feedJSON(e, "FEEDCODE09"))
	synced := data[map[string]any](t, admin.do("POST", "/admin/voucher-feeds/"+created["id"].(string)+"/sync", nil))
	assert.NotEmpty(t, synced["last_synced_at"])

	assert.Equal(t, 400, admin.do("POST", "/admin/voucher-feeds", map[string]any{"partner_id": c.partner.ID, "url": "http://insecure.example/x", "access_key": "k"}).Status, "https only")
	assert.Equal(t, 200, admin.do("POST", "/admin/voucher-feeds/"+created["id"].(string)+"/delete", nil).Status)
	assert.Equal(t, 404, admin.do("POST", "/admin/voucher-feeds/"+created["id"].(string)+"/delete", nil).Status)
	assert.Len(t, data[[]map[string]any](t, admin.do("GET", "/admin/voucher-feeds", nil)), 0)
}
