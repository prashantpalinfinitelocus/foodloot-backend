package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// client drives the real router in-process and decodes the {success,data,error} envelope.
type client struct {
	t       *testing.T
	handler http.Handler
	token   string
}

type reply struct {
	Status int
	Header http.Header
	Body   []byte
	Env    struct {
		Success bool            `json:"success"`
		Data    json.RawMessage `json:"data"`
		Error   *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
}

func (r reply) code() string {
	if r.Env.Error == nil {
		return ""
	}
	return r.Env.Error.Code
}

func (c *client) do(method, path string, body any, headers ...string) reply {
	c.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		require.NoError(c.t, json.NewEncoder(&buf).Encode(body))
	}
	req := httptest.NewRequest(method, "/backend/api/v1"+path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	return c.serve(req)
}

func (c *client) serve(req *http.Request) reply {
	c.t.Helper()
	rec := httptest.NewRecorder()
	c.handler.ServeHTTP(rec, req)
	r := reply{Status: rec.Code, Header: rec.Header(), Body: rec.Body.Bytes()}
	_ = json.Unmarshal(r.Body, &r.Env)
	return r
}

func (c *client) as(token string) *client { return &client{t: c.t, handler: c.handler, token: token} }

func data[T any](t *testing.T, r reply) T {
	t.Helper()
	require.True(t, r.Env.Success, "request failed (%d): %s", r.Status, r.Body)
	var out T
	require.NoError(t, json.Unmarshal(r.Env.Data, &out))
	return out
}

type session struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	NeedsProfile bool   `json:"needs_profile"`
}

func (e *env) apiUser(c *client, mobile string) *client {
	e.t.Helper()
	e.clock.Advance(time.Minute)
	require.Equal(e.t, 200, c.do("POST", "/auth/otp/request", map[string]string{"mobile": mobile}).Status)
	s := data[session](e.t, c.do("POST", "/auth/otp/verify", map[string]string{"mobile": mobile, "otp": otpCode}))
	u := c.as(s.AccessToken)
	r := u.do("POST", "/me/onboarding", map[string]any{"name": "Asha Rao", "accepted_terms": true})
	require.Equal(e.t, 200, r.Status, string(r.Body))
	return u
}

func TestAPIPublicEndpointsAndErrorShape(t *testing.T) {
	e := newEnv(t)
	c := &client{t: t, handler: e.router()}

	assert.Equal(t, 200, c.do("GET", "/config", nil).Status)
	cfg := data[map[string]any](t, c.do("GET", "/config", nil))
	assert.Equal(t, "Points", cfg["coin_name"])
	assert.EqualValues(t, 54600, cfg["loot_threshold"])
	assert.Len(t, cfg["tiers"], 4, "treat, bite, feast and loot, lowest first")
	assert.Equal(t, "treat", cfg["tiers"].([]any)[0].(map[string]any)["key"])
	assert.Equal(t, map[string]any{"group": "north_east", "label": "North & East"}, cfg["region"], "no edge headers: the default group")
	assert.NotContains(t, cfg, "coin_step", "the earning formula is never exposed")

	all := c.do("GET", "/content", nil)
	assert.Contains(t, all.Header.Get("Cache-Control"), "no-store")
	blocks := data[map[string]any](t, all)
	assert.Equal(t, map[string]any{"name": "Food Loot"}, blocks["campaign"])
	assert.Len(t, blocks["partners"], 1)
	assert.Contains(t, blocks, "faqs")
	assert.Equal(t, 200, c.do("GET", "/content/faqs", nil).Status)
	assert.Equal(t, 404, c.do("GET", "/content/secrets", nil).Status)

	for _, p := range []string{"/healthz", "/readyz"} {
		req := httptest.NewRequest("GET", p, nil)
		assert.Equal(t, 200, c.serve(req).Status, p)
	}

	bad := c.do("POST", "/auth/otp/request", map[string]string{"mobile": "123"})
	assert.Equal(t, 400, bad.Status)
	assert.Equal(t, "INVALID_INPUT", bad.code())
	assert.False(t, bad.Env.Success)
	assert.NotEmpty(t, bad.Header.Get("X-Request-ID"))

	assert.Equal(t, 401, c.do("GET", "/wallet", nil).Status, "user endpoints need a token")
	assert.Equal(t, 401, c.as("garbage").do("GET", "/wallet", nil).Status)
	assert.Equal(t, 404, c.do("GET", "/nope", nil).Status)
	assert.Equal(t, 204, c.do("POST", "/track/qr_landing", nil).Status)
	assert.Equal(t, 400, c.do("POST", "/track/anything_else", nil).Status)

	req := httptest.NewRequest("OPTIONS", "/backend/api/v1/wallet", nil)
	req.Header.Set("Origin", "https://foodloot.example")
	pre := c.serve(req)
	assert.Equal(t, 204, pre.Status)
	assert.Equal(t, "https://foodloot.example", pre.Header.Get("Access-Control-Allow-Origin"))
	req = httptest.NewRequest("OPTIONS", "/backend/api/v1/wallet", nil)
	req.Header.Set("Origin", "https://evil.example")
	assert.Empty(t, c.serve(req).Header.Get("Access-Control-Allow-Origin"), "unlisted origins get no CORS headers")
}

func TestAPIConsumerJourney(t *testing.T) {
	e := newEnv(t)
	cat := e.seedCatalog()
	e.stock(cat.bite, "JOURNEY", 3)
	c := &client{t: t, handler: e.router()}
	u := e.apiUser(c, "9833333333")

	w := data[map[string]any](t, u.do("GET", "/wallet", nil))
	assert.EqualValues(t, 0, w["balance"])

	redeem := func(code, key string) map[string]any {
		return data[map[string]any](t, u.do("POST", "/codes/redeem", map[string]string{"code": code}, "Idempotency-Key", key))
	}
	first := redeem("AB12-CD34-EF", "r1")
	assert.Equal(t, "valid", first["result"])
	assert.EqualValues(t, 10, first["coins_earned"])
	_, hasType := first["limit_type"]
	assert.False(t, hasType, "limit_type only comes with a limit result")
	second := redeem("AB12-CD35-EF", "r2")
	assert.Equal(t, "limit", second["result"], "the second code of the day")
	assert.Equal(t, "daily", second["limit_type"])
	assert.Equal(t, "limit", redeem("INVALID-CODE-1", "r4")["result"], "the limit is checked before the code is sent anywhere")

	w = data[map[string]any](t, u.do("GET", "/wallet", nil))
	assert.EqualValues(t, 10, w["balance"])

	earned := data[struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}](t, u.do("GET", "/wallet/entries?type=earned&page_size=10", nil))
	assert.Equal(t, 1, earned.Total)
	assert.Equal(t, 400, u.do("GET", "/wallet/entries?type=weird", nil).Status)

	e.fund(userIDFromToken(t, e, u.token), 200)
	rewards := data[struct {
		Rewards []map[string]any `json:"rewards"`
	}](t, u.do("GET", "/rewards?eligible=true", nil))
	require.Len(t, rewards.Rewards, 1)
	rewardID := rewards.Rewards[0]["id"].(string)

	type catalogue struct {
		Rewards  []map[string]any `json:"rewards"`
		Total    int              `json:"total"`
		Page     int              `json:"page"`
		PageSize int              `json:"page_size"`
	}
	all := data[catalogue](t, u.do("GET", "/rewards", nil))
	require.GreaterOrEqual(t, all.Total, 1)
	assert.Equal(t, 1, all.Page)
	assert.Equal(t, 50, all.PageSize)
	one := data[catalogue](t, u.do("GET", "/rewards?page=1&page_size=1", nil))
	assert.Len(t, one.Rewards, 1)
	assert.Equal(t, all.Total, one.Total, "total counts every match, not just the page")
	assert.Equal(t, all.Total, data[catalogue](t, u.do("GET", "/rewards?search=domino", nil)).Total, "brand search is case-insensitive")
	assert.Equal(t, all.Total, data[catalogue](t, u.do("GET", "/rewards?query=DOMINO", nil)).Total, "query is an alias of search")
	assert.Zero(t, data[catalogue](t, u.do("GET", "/rewards?search=no-such-brand", nil)).Total)
	for _, sortKey := range []string{"points_asc", "points_desc", "value_asc", "value_desc", "asc", "desc"} {
		assert.Equal(t, 200, u.do("GET", "/rewards?sort="+sortKey, nil).Status, sortKey)
	}
	assert.Equal(t, 400, u.do("GET", "/rewards?sort=cheapest", nil).Status)

	home := data[[]struct {
		Partner    struct{ Slug string } `json:"partner"`
		OfferCount int                   `json:"offer_count"`
		Offers     []map[string]any      `json:"offers"`
	}](t, u.do("GET", "/home/partners?offers_per_partner=1", nil))
	require.NotEmpty(t, home)
	for _, tile := range home {
		assert.LessOrEqual(t, len(tile.Offers), 1, "offers are capped per partner")
		assert.GreaterOrEqual(t, tile.OfferCount, len(tile.Offers))
	}

	noKey := u.do("POST", "/rewards/"+rewardID+"/claim", nil)
	assert.Equal(t, 400, noKey.Status)
	assert.Equal(t, "IDEMPOTENCY_KEY_REQUIRED", noKey.code())

	claim := data[map[string]any](t, u.do("POST", "/rewards/"+rewardID+"/claim", nil, "Idempotency-Key", "c1"))
	coupons := claim["coupons"].([]any)
	require.Len(t, coupons, 1)
	again := data[map[string]any](t, u.do("POST", "/rewards/"+rewardID+"/claim", nil, "Idempotency-Key", "c1"))
	assert.Equal(t, true, again["replayed"])
	assert.Equal(t, coupons[0].(map[string]any)["code"], again["coupons"].([]any)[0].(map[string]any)["code"])

	winsPage := data[struct {
		Items    []map[string]any `json:"items"`
		Total    int              `json:"total"`
		Page     int              `json:"page"`
		PageSize int              `json:"page_size"`
	}](t, u.do("GET", "/wins", nil))
	assert.Equal(t, 1, winsPage.Total)
	assert.Equal(t, 1, winsPage.Page)
	assert.Equal(t, 50, winsPage.PageSize)
	wins := winsPage.Items
	require.Len(t, wins, 1)
	past := data[struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}](t, u.do("GET", "/wins?page=2&page_size=1", nil))
	assert.Empty(t, past.Items, "a page past the end is empty")
	assert.Equal(t, 1, past.Total, "total ignores paging")
	assert.Equal(t, "Domino's", wins[0]["partner_name"])
	assert.Equal(t, "dominos", wins[0]["partner_slug"])
	assert.Equal(t, rewardID, wins[0]["reward_id"])
	assert.EqualValues(t, 100, wins[0]["points_paid"])
	assert.Regexp(t, `^FL-\d{4}-\d{5}$`, wins[0]["reference"])

	spent := data[struct {
		Items []map[string]any `json:"items"`
	}](t, u.do("GET", "/wallet/entries?type=spent&page_size=10", nil))
	require.Len(t, spent.Items, 1)
	assert.Equal(t, "Domino's \u00b7 Rs 20 off on orders above Rs 70", spent.Items[0]["title"])
	assert.Equal(t, wins[0]["reference"], spent.Items[0]["reference"])
	assert.Equal(t, "Code added", earned.Items[0]["title"])

	loot := data[map[string]any](t, u.do("GET", "/loot", nil))
	assert.Equal(t, false, loot["unlocked"])
	locked := u.do("POST", "/loot/claim", map[string]string{"partner_id": cat.partner.ID}, "Idempotency-Key", "l1")
	assert.Equal(t, 409, locked.Status)
}

func userIDFromToken(t *testing.T, e *env, token string) string {
	t.Helper()
	claims, err := e.tokens.Parse(token)
	require.NoError(t, err)
	return claims.Subject
}

func TestAPIUserAndAdminTokensAreNotInterchangeable(t *testing.T) {
	e := newEnv(t)
	c := &client{t: t, handler: e.router()}
	u := e.apiUser(c, "9844444444")

	assert.Equal(t, 401, u.do("GET", "/admin/me", nil).Status, "a user token cannot open admin endpoints")

	created, err := e.adminAuth.Bootstrap(e.ctx, app.NewAdmin{Email: "boss@example.com", Name: "Boss", Password: "correct-horse-battery-9!"})
	require.NoError(t, err)
	require.True(t, created)
	again, err := e.adminAuth.Bootstrap(e.ctx, app.NewAdmin{Email: "other@example.com", Name: "Other", Password: "correct-horse-battery-9!"})
	require.NoError(t, err)
	assert.False(t, again, "bootstrap only ever creates the first admin")

	assert.Equal(t, 401, c.do("POST", "/admin/auth/login", map[string]string{"email": "boss@example.com", "password": "wrong-password-1"}).Status)
	login := data[struct {
		AccessToken string `json:"access_token"`
	}](t, c.do("POST", "/admin/auth/login", map[string]string{"email": "boss@example.com", "password": "correct-horse-battery-9!"}))
	admin := c.as(login.AccessToken)
	assert.Equal(t, 200, admin.do("GET", "/admin/me", nil).Status)
	assert.Equal(t, 401, admin.do("GET", "/wallet", nil).Status, "an admin token cannot act as a user")
}

func TestAPIAdminCatalogueAndCouponWorkflow(t *testing.T) {
	e := newEnv(t)
	c := &client{t: t, handler: e.router()}
	_, err := e.adminAuth.Bootstrap(e.ctx, app.NewAdmin{Email: "boss@example.com", Name: "Boss", Password: "correct-horse-battery-9!"})
	require.NoError(t, err)
	login := data[struct {
		AccessToken string `json:"access_token"`
	}](t, c.do("POST", "/admin/auth/login", map[string]string{"email": "boss@example.com", "password": "correct-horse-battery-9!"}))
	admin := c.as(login.AccessToken)

	partner := data[map[string]any](t, admin.do("POST", "/admin/partners", map[string]any{"slug": "wow-momo", "name": "Wow! Momo", "show_low_stock": true, "active": true}))
	pid := partner["id"].(string)

	now := e.clock.Now()
	rewardBody := map[string]any{
		"partner_id": pid, "name": "Momo bite", "tier": "bite", "offer_text": "Rs 30 off", "face_value_inr": 30, "coupons_per_claim": 1,
		"coin_cost": 100, "starts_at": now.Add(-time.Hour), "ends_at": now.AddDate(1, 0, 0), "low_stock_level": 5,
	}
	reward := data[map[string]any](t, admin.do("POST", "/admin/rewards", rewardBody))
	rid := reward["id"].(string)

	badLoot := rewardBody
	badLoot["tier"], badLoot["face_value_inr"], badLoot["coin_cost"] = "loot", 5000, 54600
	r := admin.do("POST", "/admin/rewards", badLoot)
	assert.Equal(t, 400, r.Status)
	assert.Equal(t, "LOOT_SET_INVALID", r.code(), "a Loot that does not total Rs 9,999 is refused")

	upload := func(csv string) reply {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		require.NoError(t, mw.WriteField("reward_id", rid))
		fw, err := mw.CreateFormFile("file", "momo.csv")
		require.NoError(t, err)
		_, err = fw.Write([]byte(csv))
		require.NoError(t, err)
		require.NoError(t, mw.Close())
		req := httptest.NewRequest("POST", "/backend/api/v1/admin/coupon-batches", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+admin.token)
		return admin.serve(req)
	}
	up := upload("code,expiry\nMOMO0001,2027-08-30\nMOMO0002,2027-08-30\nMOMO0002,2027-08-30\nX,2027-08-30\n")
	require.Equal(t, 201, up.Status, string(up.Body))
	batch := data[map[string]any](t, up)
	assert.EqualValues(t, 2, batch["valid_rows"])
	assert.EqualValues(t, 2, batch["error_rows"])
	bid := batch["id"].(string)

	csvReq := httptest.NewRequest("GET", "/backend/api/v1/admin/coupon-batches/"+bid+"/errors.csv", nil)
	csvReq.Header.Set("Authorization", "Bearer "+admin.token)
	errCSV := admin.serve(csvReq)
	assert.Equal(t, 200, errCSV.Status)
	assert.True(t, strings.HasPrefix(string(errCSV.Body), "row,code,reason"))
	assert.Contains(t, string(errCSV.Body), "duplicate")

	assert.Equal(t, 200, admin.do("POST", "/admin/coupon-batches/"+bid+"/publish", nil).Status)
	assert.Equal(t, 409, admin.do("POST", "/admin/coupon-batches/"+bid+"/publish", nil).Status)

	list := data[struct {
		Total int `json:"total"`
	}](t, admin.do("GET", "/admin/coupons?reward_id="+rid+"&status=available", nil))
	assert.Equal(t, 2, list.Total)
	look := data[[]map[string]any](t, admin.do("GET", "/admin/coupons/lookup?code=MOMO0001", nil))
	require.Len(t, look, 1)
	assert.Equal(t, "available", look[0]["coupon"].(map[string]any)["status"])

	removal := data[map[string]any](t, admin.do("POST", "/admin/coupon-removals", map[string]string{"scope": "reward", "ref": rid}))
	assert.EqualValues(t, 2, removal["removed"])
	undo := admin.do("POST", fmt.Sprintf("/admin/coupon-removals/%s/undo", removal["id"]), nil)
	assert.Equal(t, 200, undo.Status)

	assert.Equal(t, 200, admin.do("POST", "/admin/rewards/"+rid+"/pause", nil).Status)
	assert.Equal(t, 200, admin.do("POST", "/admin/rewards/"+rid+"/resume", nil).Status)

	stock := data[[]map[string]any](t, admin.do("GET", "/admin/stock", nil))
	require.NotEmpty(t, stock)
	assert.EqualValues(t, 2, stock[0]["available"])
	assert.Equal(t, 200, admin.do("GET", "/admin/dashboard/kpis", nil).Status)
	assert.Equal(t, 200, admin.do("GET", "/admin/dashboard/alerts", nil).Status)
	assert.Equal(t, 200, admin.do("GET", "/admin/reports/weekly", nil).Status)
	assert.Equal(t, 400, admin.do("GET", "/admin/reports/yearly", nil).Status)
	assert.Equal(t, 200, admin.do("GET", "/admin/fraud/flags?status=open", nil).Status)

	settings := data[map[string]any](t, admin.do("PUT", "/admin/settings", map[string]any{"streaks_enabled": false, "coin_name": "bits"}))
	assert.Equal(t, "bits", settings["coin_name"])
	cfg := data[map[string]any](t, c.do("GET", "/config", nil))
	assert.Equal(t, "bits", cfg["coin_name"], "a settings change shows up in the public config")

	audit := data[struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}](t, admin.do("GET", "/admin/audit-logs?page_size=100", nil))
	assert.GreaterOrEqual(t, audit.Total, 8, "every admin action is logged")
	assert.NotEmpty(t, audit.Items[0]["actor_email"], "with who did it")

	assert.Equal(t, 201, admin.do("POST", "/admin/users", map[string]any{"email": "viewer@example.com", "name": "TCCC", "password": "long-enough-pass-9!", "role": "tccc_viewer"}).Status)
	vLogin := data[struct {
		AccessToken string `json:"access_token"`
	}](t, c.do("POST", "/admin/auth/login", map[string]string{"email": "viewer@example.com", "password": "long-enough-pass-9!"}))
	viewer := c.as(vLogin.AccessToken)
	assert.Equal(t, 200, viewer.do("GET", "/admin/dashboard/kpis", nil).Status)
	assert.Equal(t, 403, viewer.do("GET", "/admin/coupons", nil).Status, "TCCC viewers get no coupon codes")
	assert.Equal(t, 403, viewer.do("GET", "/admin/users", nil).Status)
}

func TestAPIDisabledAdminLosesAccessImmediately(t *testing.T) {
	e := newEnv(t)
	c := &client{t: t, handler: e.router()}
	_, err := e.adminAuth.Bootstrap(e.ctx, app.NewAdmin{Email: "boss@example.com", Name: "Boss", Password: "correct-horse-battery-9!"})
	require.NoError(t, err)
	boss := c.as(data[struct {
		AccessToken string `json:"access_token"`
	}](t, c.do("POST", "/admin/auth/login", map[string]string{"email": "boss@example.com", "password": "correct-horse-battery-9!"})).AccessToken)

	second := data[map[string]any](t, boss.do("POST", "/admin/users", map[string]any{"email": "ops@example.com", "name": "Ops", "password": "long-enough-pass-9!", "role": "coupon_manager"}))
	ops := c.as(data[struct {
		AccessToken string `json:"access_token"`
	}](t, c.do("POST", "/admin/auth/login", map[string]string{"email": "ops@example.com", "password": "long-enough-pass-9!"})).AccessToken)
	assert.Equal(t, 200, ops.do("GET", "/admin/me", nil).Status)

	assert.Equal(t, 200, boss.do("POST", "/admin/users/"+second["id"].(string)+"/update", map[string]any{"active": false}).Status)
	assert.Equal(t, 401, ops.do("GET", "/admin/me", nil).Status, "a deactivated admin's token stops working at once")

	me := data[map[string]any](t, boss.do("GET", "/admin/me", nil))
	last := boss.do("POST", "/admin/users/"+me["id"].(string)+"/update", map[string]any{"active": false})
	assert.Equal(t, 409, last.Status, "the last super admin cannot be disabled")
	assert.Equal(t, domain.CodeConflict, domain.Code(last.code()))
}
