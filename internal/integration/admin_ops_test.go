package integration

import (
	"bytes"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/security"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app"
)

var (
	pngBytes = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{1}, 64)...)
	svgOK    = []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="4" height="4"><rect width="4" height="4"/></svg>`)
)

// postFile sends a multipart upload with the admin's token.
func postFile(c *client, path, field, name string, content []byte, fields map[string]string) reply {
	c.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		require.NoError(c.t, mw.WriteField(k, v))
	}
	fw, err := mw.CreateFormFile(field, name)
	require.NoError(c.t, err)
	_, err = fw.Write(content)
	require.NoError(c.t, err)
	require.NoError(c.t, mw.Close())
	req := httptest.NewRequest("POST", "/backend/api/v1"+path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	return c.serve(req)
}

func TestAdminImageUpload(t *testing.T) {
	e := newEnv(t)
	admin := e.adminClient()

	r := postFile(admin, "/admin/uploads", "file", "../../logo.png", pngBytes, nil)
	require.Equal(t, 201, r.Status, string(r.Body))
	up := data[struct {
		URL         string `json:"url"`
		Name        string `json:"name"`
		ContentType string `json:"content_type"`
		Size        int    `json:"size"`
	}](t, r)
	assert.Equal(t, "logo.png", up.Name, "client paths are stripped")
	assert.Equal(t, "image/png", up.ContentType)
	assert.Equal(t, len(pngBytes), up.Size)
	prefix := "https://media.example/bucket/admin-uploads/2027/"
	require.True(t, strings.HasPrefix(up.URL, prefix), up.URL)
	key := strings.TrimPrefix(up.URL, "https://media.example/bucket/")
	obj, ok := e.media.Get(key)
	require.True(t, ok)
	assert.Equal(t, "image/png", obj.ContentType)
	assert.Contains(t, obj.CacheControl, "max-age")

	assert.Equal(t, 201, postFile(admin, "/admin/uploads", "file", "x.svg", svgOK, nil).Status)

	// the real bytes decide, not the name or the form's declared type
	assert.Equal(t, 400, postFile(admin, "/admin/uploads", "file", "evil.png", []byte("MZ\x90\x00 not an image"), nil).Status)
	assert.Equal(t, 400, postFile(admin, "/admin/uploads", "file", "a.svg", []byte(`<svg onload="x()"></svg>`), nil).Status)
	assert.Equal(t, 400, postFile(admin, "/admin/uploads", "file", "a.svg", []byte(`<svg><script>1</script></svg>`), nil).Status)
	assert.Equal(t, 400, postFile(admin, "/admin/uploads", "file", "big.png", append(append([]byte{}, pngBytes...), make([]byte, 5<<20)...), nil).Status)
	assert.Equal(t, 400, postFile(admin, "/admin/uploads", "other", "a.png", pngBytes, nil).Status, "field must be named file")
	assert.Equal(t, 401, postFile(&client{t: t, handler: e.router()}, "/admin/uploads", "file", "a.png", pngBytes, nil).Status)
	assert.Equal(t, 2, e.media.Len(), "refused files are never stored")

	audit := data[struct {
		Items []map[string]any `json:"items"`
	}](t, admin.do("GET", "/admin/audit-logs?page_size=100", nil))
	var logged int
	for _, it := range audit.Items {
		if it["action"] == "media.upload" {
			logged++
		}
	}
	assert.Equal(t, 2, logged)
}

func TestAdminImageUploadNotConfigured(t *testing.T) {
	e := newEnv(t)
	e.uploads = app.NewUploadService(nil, e.store, e.clock, security.UUIDGenerator{}, e.audit)
	r := postFile(e.adminClient(), "/admin/uploads", "file", "a.png", pngBytes, nil)
	assert.Equal(t, 503, r.Status)
	assert.Contains(t, string(r.Body), "image upload not configured")
}

func TestPartnerAndRewardImageURLs(t *testing.T) {
	e := newEnv(t)
	admin := e.adminClient()
	for _, bad := range []string{"http://x.example/a.png", "javascript:alert(1)", "/relative.png", "https://x.example/" + strings.Repeat("a", 490)} {
		r := admin.do("POST", "/admin/partners", map[string]any{"slug": "bad", "name": "Bad", "logo_url": bad, "active": true})
		assert.Equal(t, 400, r.Status, bad)
	}
	good := "https://media.example/bucket/admin-uploads/2027/a.png"
	p := data[map[string]any](t, admin.do("POST", "/admin/partners", map[string]any{"slug": "ok", "name": "Ok", "logo_url": good, "brand_color": "#E41E2B", "active": true}))
	assert.Equal(t, good, p["logo_url"])
	assert.Equal(t, 400, admin.do("PUT", "/admin/partners/"+p["id"].(string), map[string]any{"slug": "ok", "name": "Ok", "logo_url": "ftp://x/a.png", "active": true}).Status)

	now := e.clock.Now()
	body := map[string]any{
		"partner_id": p["id"], "name": "Bite", "tier": "bite", "offer_text": "Rs 30 off", "face_value_inr": 30, "coupons_per_claim": 1,
		"coin_cost": 100, "starts_at": now.Add(-time.Hour), "ends_at": now.AddDate(1, 0, 0), "image_url": "http://insecure.example/a.jpg",
	}
	assert.Equal(t, 400, admin.do("POST", "/admin/rewards", body).Status)
	body["image_url"] = good
	rw := data[map[string]any](t, admin.do("POST", "/admin/rewards", body))
	assert.Equal(t, good, rw["image_url"])
	body["image_url"] = "https://other.example/b.jpg"
	assert.Equal(t, 200, admin.do("PUT", "/admin/rewards/"+rw["id"].(string), body).Status)
	body["image_url"] = "not a url"
	assert.Equal(t, 400, admin.do("PUT", "/admin/rewards/"+rw["id"].(string), body).Status)
}

// The whole catalogue from the admin panel: partner -> reward -> voucher file -> publish -> user sees and claims it.
func TestAdminCreatedRewardReachesUsers(t *testing.T) {
	e := newEnv(t)
	admin := e.adminClient()
	logo, img := "https://media.example/bucket/admin-uploads/2027/logo.png", "https://media.example/bucket/admin-uploads/2027/card.jpg"

	p := data[map[string]any](t, admin.do("POST", "/admin/partners", map[string]any{
		"slug": "burger-hub", "name": "Burger Hub", "logo_url": logo, "brand_color": "#E41E2B", "show_low_stock": true, "active": true}))
	now := e.clock.Now()
	rw := data[map[string]any](t, admin.do("POST", "/admin/rewards", map[string]any{
		"partner_id": p["id"], "name": "Rs 50 off", "tier": "bite", "offer_text": "Rs 50 off on Rs 299", "subtitle": "+ free fries", "minimum_order": "Rs 299",
		"face_value_inr": 50, "coupons_per_claim": 1, "coin_cost": 100, "terms": "One per order.", "image_url": img, "regions": []string{"all"},
		"starts_at": now.Add(-time.Hour), "ends_at": now.AddDate(1, 0, 0), "low_stock_level": 5}))
	rid := rw["id"].(string)

	// before any voucher is published the reward lists as sold out
	c := &client{t: t, handler: e.router()}
	u := e.apiUser(c, "9844444444")
	e.fund(userIDFromToken(t, e, u.token), 500)
	type card struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Tier    string `json:"tier"`
		Partner struct {
			Name       string `json:"name"`
			LogoURL    string `json:"logo_url"`
			BrandColor string `json:"brand_color"`
		} `json:"partner"`
		ImageURL     string   `json:"image_url"`
		CoinCost     int64    `json:"coin_cost"`
		Regions      []string `json:"regions"`
		Terms        string   `json:"terms"`
		SoldOut      bool     `json:"sold_out"`
		LowStock     bool     `json:"low_stock"`
		StockLeft    *int     `json:"stock_left"`
		Eligible     bool     `json:"eligible"`
		MinimumOrder string   `json:"minimum_order"`
	}
	list := func() []card {
		return data[struct {
			Rewards []card `json:"rewards"`
		}](t, u.do("GET", "/rewards", nil)).Rewards
	}
	before := list()
	require.Len(t, before, 1)
	assert.True(t, before[0].SoldOut)

	up := postFile(admin, "/admin/coupon-batches", "file", "burger.csv", []byte("code,expiry\nBURGER0001,2027-08-30\nBURGER0002,2027-08-30\nBURGER0003,2027-08-30\n"), map[string]string{"reward_id": rid})
	require.Equal(t, 201, up.Status, string(up.Body))
	bid := data[map[string]any](t, up)["id"].(string)
	require.Equal(t, 200, admin.do("POST", "/admin/coupon-batches/"+bid+"/publish", nil).Status)

	after := list()
	require.Len(t, after, 1)
	got := after[0]
	assert.Equal(t, rid, got.ID)
	assert.Equal(t, "Burger Hub", got.Partner.Name)
	assert.Equal(t, logo, got.Partner.LogoURL)
	assert.Equal(t, "#E41E2B", got.Partner.BrandColor)
	assert.Equal(t, img, got.ImageURL)
	assert.Equal(t, "bite", got.Tier)
	assert.EqualValues(t, 100, got.CoinCost)
	assert.Equal(t, []string{"all"}, got.Regions)
	assert.Equal(t, "One per order.", got.Terms)
	assert.False(t, got.SoldOut)
	assert.True(t, got.Eligible)

	claim := u.do("POST", "/rewards/"+rid+"/claim", nil, "Idempotency-Key", "k1")
	require.Equal(t, 200, claim.Status, string(claim.Body))
	claimed := data[struct {
		Coupons []struct{ Code string } `json:"coupons"`
		Reward  struct {
			ImageURL string `json:"image_url"`
		} `json:"reward"`
	}](t, claim)
	require.Len(t, claimed.Coupons, 1)
	assert.Equal(t, img, claimed.Reward.ImageURL)
	left := list()[0]
	assert.True(t, left.LowStock, "2 left is under the low-stock level of 5")
	require.NotNil(t, left.StockLeft)
	assert.Equal(t, 2, *left.StockLeft)
}

// publishedReward builds partner + reward + n published vouchers through the API.
func publishedReward(t *testing.T, e *env, admin *client, slug string, n int) (partnerID, rewardID string) {
	t.Helper()
	p := data[map[string]any](t, admin.do("POST", "/admin/partners", map[string]any{"slug": slug, "name": slug, "active": true}))
	now := e.clock.Now()
	rw := data[map[string]any](t, admin.do("POST", "/admin/rewards", map[string]any{
		"partner_id": p["id"], "name": slug + " bite", "tier": "bite", "offer_text": "Rs 50 off", "face_value_inr": 50, "coupons_per_claim": 1, "coin_cost": 100,
		"starts_at": now.Add(-time.Hour), "ends_at": now.AddDate(1, 0, 0)}))
	var csv strings.Builder
	csv.WriteString("code,expiry\n")
	for i := 0; i < n; i++ {
		csv.WriteString(strings.ToUpper(slug)[:3] + "CODE" + string(rune('A'+i)) + "XYZ,2027-08-30\n")
	}
	up := postFile(admin, "/admin/coupon-batches", "file", slug+".csv", []byte(csv.String()), map[string]string{"reward_id": rw["id"].(string)})
	require.Equal(t, 201, up.Status, string(up.Body))
	require.Equal(t, 200, admin.do("POST", "/admin/coupon-batches/"+data[map[string]any](t, up)["id"].(string)+"/publish", nil).Status)
	return p["id"].(string), rw["id"].(string)
}

func TestDeleteRewardCascadesAndPartnerNeedsNoRewards(t *testing.T) {
	e := newEnv(t)
	admin := e.adminClient()
	pid, rid := publishedReward(t, e, admin, "pizza", 3)
	// a staged, never-published batch of the same reward goes too
	require.Equal(t, 201, postFile(admin, "/admin/coupon-batches", "file", "more.csv", []byte("code,expiry\nPIZZAMORE001,2027-08-30\n"), map[string]string{"reward_id": rid}).Status)

	r := admin.do("POST", "/admin/partners/"+pid+"/delete", nil)
	assert.Equal(t, 409, r.Status, "a partner with rewards is kept")
	assert.Contains(t, string(r.Body), "reward")

	del := data[struct {
		Deleted bool  `json:"deleted"`
		Coupons int64 `json:"coupons_deleted"`
		Batches int64 `json:"batches_deleted"`
	}](t, admin.do("POST", "/admin/rewards/"+rid+"/delete", nil))
	assert.True(t, del.Deleted)
	assert.EqualValues(t, 4, del.Coupons)
	assert.EqualValues(t, 2, del.Batches)
	assert.Equal(t, 404, admin.do("GET", "/admin/rewards/"+rid, nil).Status)
	assert.Equal(t, 404, admin.do("POST", "/admin/rewards/"+rid+"/delete", nil).Status)

	var n int64
	require.NoError(t, e.db.Table("coupons").Where("reward_id = ?", rid).Count(&n).Error)
	assert.Zero(t, n)

	// admin-owned dashboards keep working with the reward gone
	assert.Equal(t, 200, admin.do("GET", "/admin/dashboard/alerts", nil).Status)
	assert.Equal(t, 200, admin.do("GET", "/admin/dashboard/kpis", nil).Status)
	stock := data[[]map[string]any](t, admin.do("GET", "/admin/stock", nil))
	assert.Empty(t, stock)

	pd := data[map[string]any](t, admin.do("POST", "/admin/partners/"+pid+"/delete", nil))
	assert.Equal(t, true, pd["deleted"])
	assert.Equal(t, 404, admin.do("POST", "/admin/partners/"+pid+"/delete", nil).Status)

	audit := data[struct {
		Items []map[string]any `json:"items"`
	}](t, admin.do("GET", "/admin/audit-logs?page_size=100", nil))
	actions := map[any]bool{}
	for _, it := range audit.Items {
		actions[it["action"]] = true
	}
	assert.True(t, actions["reward.delete"])
	assert.True(t, actions["partner.delete"])
}

func TestDeleteRewardRefusedWhileClaimedUnlessForceAllowed(t *testing.T) {
	e := newEnv(t)
	admin := e.adminClient()
	_, rid := publishedReward(t, e, admin, "taco", 2)
	user := e.apiUser(&client{t: t, handler: e.router()}, "9855555555")
	e.fund(userIDFromToken(t, e, user.token), 500)
	require.Equal(t, 200, user.do("POST", "/rewards/"+rid+"/claim", nil, "Idempotency-Key", "c1").Status)

	r := admin.do("POST", "/admin/rewards/"+rid+"/delete", nil)
	assert.Equal(t, 409, r.Status)
	assert.Contains(t, string(r.Body), "already claimed")
	r = admin.do("POST", "/admin/rewards/"+rid+"/delete?force=true", nil)
	assert.Equal(t, 403, r.Status, "force is off unless ALLOW_FORCE_DELETE is set")
	assert.Equal(t, 200, admin.do("GET", "/admin/rewards/"+rid, nil).Status, "nothing was deleted")

	e.catalog = app.NewCatalogAdminService(e.store, e.clock, security.UUIDGenerator{}, e.audit, app.WithForceDelete(true))
	admin = e.adminClient2()
	r = admin.do("POST", "/admin/rewards/"+rid+"/delete", nil)
	assert.Equal(t, 409, r.Status, "force must still be asked for")
	assert.Contains(t, string(r.Body), "force=true")
	del := data[map[string]any](t, admin.do("POST", "/admin/rewards/"+rid+"/delete?force=true", nil))
	assert.EqualValues(t, 2, del["coupons_deleted"])
	assert.EqualValues(t, 1, del["claims_deleted"])

	var n int64
	require.NoError(t, e.db.Table("claims").Where("reward_id = ?", rid).Count(&n).Error)
	assert.Zero(t, n)
	assert.Equal(t, 200, user.do("GET", "/wins", nil).Status, "My wins survives the reward being gone")
	assert.Equal(t, 200, user.do("GET", "/wallet/entries", nil).Status)
}

// adminClient2 logs in again on a rebuilt router; the admin account from adminClient already exists.
func (e *env) adminClient2() *client {
	e.t.Helper()
	c := &client{t: e.t, handler: e.router()}
	login := data[struct {
		AccessToken string `json:"access_token"`
	}](e.t, c.do("POST", "/admin/auth/login", map[string]string{"email": "boss@example.com", "password": "correct-horse-battery-9!"}))
	return c.as(login.AccessToken)
}

func TestDeleteBatchOnlyBeforePublish(t *testing.T) {
	e := newEnv(t)
	admin := e.adminClient()
	_, rid := publishedReward(t, e, admin, "sub", 1)
	live := data[struct {
		Items []map[string]any `json:"items"`
	}](t, admin.do("GET", "/admin/coupon-batches?reward_id="+rid, nil)).Items[0]["id"].(string)
	r := admin.do("POST", "/admin/coupon-batches/"+live+"/delete", nil)
	assert.Equal(t, 409, r.Status, "a published batch stays")

	staged := data[map[string]any](t, postFile(admin, "/admin/coupon-batches", "file", "s.csv", []byte("code,expiry\nSUBSTAGED001,2027-08-30\nSUBSTAGED002,2027-08-30\n"), map[string]string{"reward_id": rid}))["id"].(string)
	del := data[map[string]any](t, admin.do("POST", "/admin/coupon-batches/"+staged+"/delete", nil))
	assert.EqualValues(t, 2, del["coupons_deleted"])
	assert.Equal(t, 404, admin.do("GET", "/admin/coupon-batches/"+staged, nil).Status)

	cancelled := data[map[string]any](t, postFile(admin, "/admin/coupon-batches", "file", "c.csv", []byte("code,expiry\nSUBCANCEL001,2027-08-30\n"), map[string]string{"reward_id": rid}))["id"].(string)
	require.Equal(t, 200, admin.do("POST", "/admin/coupon-batches/"+cancelled+"/cancel", nil).Status)
	assert.Equal(t, 200, admin.do("POST", "/admin/coupon-batches/"+cancelled+"/delete", nil).Status)

	var n int64
	require.NoError(t, e.db.Table("coupons").Where("reward_id = ? AND status = 'available'", rid).Count(&n).Error)
	assert.EqualValues(t, 1, n, "the published voucher is untouched")
}
