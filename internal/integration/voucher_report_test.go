package integration

import (
	"bytes"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

var voucherHeaders = []string{"Brand", "Region", "Tier", "Reward ID", "Reward", "Points cost", "Voucher code", "Loot set ID", "Batch",
	"Date uploaded", "Uploaded by", "Status", "user_id", "Claim ID", "Date claimed", "Points paid", "Date of expiry", "Date removed"}

// realAdmin returns an actor that exists in admin_users, so reports can show who uploaded.
func (e *env) realAdmin(c *client) app.Actor {
	e.t.Helper()
	me := data[map[string]any](e.t, c.do("GET", "/admin/me", nil))
	return app.Actor{ID: me["id"].(string), Email: "boss@example.com", Role: domain.RoleSuperAdmin}
}

func (e *env) download(c *client, query string) (*excelize.File, reply) {
	e.t.Helper()
	req := httptest.NewRequest("GET", "/backend/api/v1/admin/reports/voucher?"+query, nil)
	req.Header.Set("Authorization", "Bearer "+c.token)
	rec := c.serve(req)
	if rec.Status != 200 {
		return nil, rec
	}
	f, err := excelize.OpenReader(bytes.NewReader(rec.Body))
	require.NoError(e.t, err)
	return f, rec
}

func sheetRows(t *testing.T, f *excelize.File) [][]string {
	t.Helper()
	require.Equal(t, []string{"Vouchers"}, f.GetSheetList(), "one sheet")
	rows, err := f.GetRows("Vouchers")
	require.NoError(t, err)
	return rows
}

func TestVoucherReportHasOneRowPerVoucherWithoutPersonalData(t *testing.T) {
	e := newEnv(t)
	admin := e.adminClient()
	actor := e.realAdmin(admin)
	c := e.seedCatalog()

	upload := func(reward domain.Reward, name, codes string) {
		exp := e.clock.Now().Add(domain.CouponValidity).In(domain.IST).Format("2006-01-02")
		var b strings.Builder
		b.WriteString("code,expiry\n")
		for _, code := range strings.Fields(codes) {
			fmt.Fprintf(&b, "%s,%s\n", code, exp)
		}
		batch, err := e.coupons.Upload(e.ctx, actor, reward.ID, name, []byte(b.String()))
		require.NoError(t, err)
		_, err = e.coupons.Publish(e.ctx, actor, batch.ID)
		require.NoError(t, err)
	}
	upload(c.bite, "bite_batch1.csv", "BITEAAAA01 BITEAAAA02 BITEAAAA03")
	upload(c.loot, "loot_batch1.csv", "LOOTAAAA01 LOOTAAAA02 LOOTAAAA03")

	id := e.login(true)
	e.fund(id, 100+domain.LootCoinThreshold)
	_, err := e.coupons.Remove(e.ctx, actor, domain.ScopeCode, "BITEAAAA03")
	require.NoError(t, err)
	_, err = e.claims.Claim(e.ctx, id, c.bite.ID, "rep-1")
	require.NoError(t, err)
	_, err = e.claims.ClaimLoot(e.ctx, id, c.partner.ID, "rep-2")
	require.NoError(t, err)

	f, rec := e.download(admin, "period=last_7_days")
	require.NotNil(t, f, string(rec.Body))
	assert.Equal(t, `attachment; filename="FoodLoot_Vouchers_2027-02-23_2027-03-01.xlsx"`, rec.Header.Get("Content-Disposition"))
	rows := sheetRows(t, f)
	require.Equal(t, voucherHeaders, rows[0], "exactly the 18 columns of PRD section 15, in order")
	require.Len(t, rows, 1+6, "one row per voucher")

	byCode := map[string][]string{}
	for _, r := range rows[1:] {
		byCode[r[6]] = r
	}
	issued, open := byCode["BITEAAAA01"], byCode["BITEAAAA02"]
	if issued[11] != "Issued" {
		issued, open = open, issued // either of the two was handed out
	}
	assert.Equal(t, "Domino's", issued[0])
	assert.Equal(t, "All India", issued[1])
	assert.Equal(t, "Bite", issued[2])
	assert.Regexp(t, `^RW-\d{4}$`, issued[3])
	assert.Equal(t, "bite_batch1.csv", issued[8])
	assert.Equal(t, "01-03-2027 12:00", issued[9], "IST, DD-MM-YYYY with time")
	assert.Equal(t, "Boss", issued[10])
	assert.Equal(t, "Issued", issued[11])
	assert.Equal(t, domain.UserRef(id), issued[12])
	assert.Regexp(t, `^FL-2703-\d{5}$`, issued[13])
	assert.Equal(t, "100", issued[15])
	assert.Equal(t, "", issued[7], "Loot set ID is blank for other tiers")
	assert.Equal(t, "Available", open[11])
	assert.Equal(t, "", open[12], "user_id is blank until claimed")
	removed := byCode["BITEAAAA03"]
	assert.Equal(t, "Removed", removed[11])
	assert.NotEmpty(t, removed[17])

	lootSet := map[string]bool{}
	for _, code := range []string{"LOOTAAAA01", "LOOTAAAA02", "LOOTAAAA03"} {
		r := byCode[code]
		assert.Regexp(t, `^LS-\d{4}$`, r[7])
		lootSet[r[7]] = true
	}
	assert.Len(t, lootSet, 1, "the three vouchers of one Loot claim share one Loot set ID")
	var paid []string
	for _, code := range []string{"LOOTAAAA01", "LOOTAAAA02", "LOOTAAAA03"} {
		if v := byCode[code][15]; v != "" {
			paid = append(paid, v)
		}
	}
	assert.Equal(t, []string{"54600"}, paid, "Points paid shows once per Loot set, not on every voucher row")

	var mobile string
	require.NoError(t, e.db.Raw("SELECT mobile FROM users WHERE id = ?", id).Scan(&mobile).Error)
	for _, r := range rows {
		for _, cell := range r {
			assert.NotContains(t, cell, mobile, "no phone number in the report")
			assert.NotContains(t, cell, "Test User", "no name in the report")
		}
	}
}

func TestVoucherReportFiltersAndPeriods(t *testing.T) {
	e := newEnv(t)
	admin := e.adminClient()
	c := e.seedCatalog()
	e.stock(c.bite, "BITEFILT", 2)
	e.stock(c.loot, "LOOTFILT", 3)

	rows := func(q string) [][]string {
		f, rec := e.download(admin, q)
		require.NotNil(t, f, string(rec.Body))
		return sheetRows(t, f)
	}
	assert.Len(t, rows("period=last_7_days&tier=loot"), 4)
	assert.Len(t, rows("period=last_7_days&reward_id="+c.bite.ID), 3)
	assert.Len(t, rows("period=last_7_days&partner_id="+c.partner.ID+"&status=available"), 6)
	assert.Len(t, rows("period=last_7_days&status=issued"), 1, "header only")
	assert.Len(t, rows("period=last_7_days&region=south_west"), 6, "All India rewards are in every region")
	assert.Len(t, rows("period=custom&from=2027-03-01&to=2027-03-01"), 6)
	assert.Len(t, rows("period=custom&from=2027-02-01&to=2027-02-28"), 1, "nothing happened in February")
	assert.Len(t, rows("period=campaign"), 6)

	// A voucher counts as expired in the period its date falls in, whether or not the sweep has run.
	e.clock.Advance(domain.CouponValidity + 24*time.Hour)
	assert.Len(t, rows("period=last_7_days&status=expired"), 6)

	for _, bad := range []string{"", "period=forever", "period=custom&from=x&to=y", "period=custom&from=2027-03-02&to=2027-03-01", "period=campaign&tier=gold", "period=campaign&status=lost"} {
		_, rec := e.download(admin, bad)
		assert.Equal(t, 400, rec.Status, bad)
	}
}

func TestVoucherReportNeedsCodePermission(t *testing.T) {
	e := newEnv(t)
	boss := e.adminClient()
	data[map[string]any](t, boss.do("POST", "/admin/users", map[string]any{"email": "v@example.com", "name": "TCCC", "password": "long-enough-pass-9!", "role": "tccc_viewer"}))
	login := data[struct {
		AccessToken string `json:"access_token"`
	}](t, boss.do("POST", "/admin/auth/login", map[string]string{"email": "v@example.com", "password": "long-enough-pass-9!"}))
	_, rec := e.download(boss.as(login.AccessToken), "period=campaign")
	assert.Equal(t, 403, rec.Status, "the file holds live voucher codes")
}

func TestLookupShowsBatchClaimAndStatusHistory(t *testing.T) {
	e := newEnv(t)
	admin := e.adminClient()
	actor := e.realAdmin(admin)
	c := e.seedCatalog()
	exp := e.clock.Now().Add(domain.CouponValidity).In(domain.IST).Format("2006-01-02")
	batch, err := e.coupons.Upload(e.ctx, actor, c.bite.ID, "lookup.csv", []byte("code,expiry\nLOOKUP0001,"+exp+"\n"))
	require.NoError(t, err)
	e.clock.Advance(time.Hour)
	_, err = e.coupons.Publish(e.ctx, actor, batch.ID)
	require.NoError(t, err)

	type event struct {
		Status, Label, Note string
		At                  time.Time
	}
	type lookup struct {
		Status     string
		RewardName string `json:"reward_name"`
		Batch      struct {
			FileName   string `json:"file_name"`
			UploadedBy string `json:"uploaded_by"`
		}
		ExpiresAt  time.Time `json:"expires_at"`
		UserMobile string    `json:"user_mobile"`
		PointsPaid *int64    `json:"points_paid"`
		ClaimID    string    `json:"claim_id"`
		History    []event
	}
	get := func() lookup {
		res := data[[]lookup](t, admin.do("GET", "/admin/coupons/lookup?code=LOOKUP0001", nil))
		require.Len(t, res, 1)
		return res[0]
	}

	// Support types codes by hand: case and surrounding spaces must not matter.
	typed := data[[]lookup](t, admin.do("GET", "/admin/coupons/lookup?code=%20lookup0001%20", nil))
	require.Len(t, typed, 1, "lookup ignores case and surrounding spaces")

	l := get()
	assert.Equal(t, "available", l.Status)
	assert.Equal(t, c.bite.Name, l.RewardName)
	assert.Equal(t, "lookup.csv", l.Batch.FileName)
	assert.Equal(t, "Boss", l.Batch.UploadedBy)
	assert.Nil(t, l.PointsPaid)
	require.Len(t, l.History, 2)
	assert.Equal(t, "Uploaded", l.History[0].Label)
	assert.Equal(t, "available", l.History[1].Status)

	id := e.login(true)
	e.fund(id, 100)
	_, err = e.claims.Claim(e.ctx, id, c.bite.ID, "look-1")
	require.NoError(t, err)
	l = get()
	assert.Equal(t, "issued", l.Status)
	assert.Regexp(t, `^98X+\d{2}$`, l.UserMobile)
	assert.EqualValues(t, 100, *l.PointsPaid)
	assert.Regexp(t, `^FL-\d{4}-\d{5}$`, l.ClaimID)
	// The voucher reference the user sees is the admin Claim ID: one identifier for both sides.
	wins, _, err := e.store.Repos().Coupons.Wins(e.ctx, id, port.Page{Limit: 10})
	require.NoError(t, err)
	require.Len(t, wins, 1)
	assert.Equal(t, l.ClaimID, domain.ClaimRef(wins[0].ClaimNumber, wins[0].ClaimCreatedAt))
	entries, _, err := e.wallet.Entries(e.ctx, id, nil, port.Page{Limit: 10})
	require.NoError(t, err)
	var spent []string
	for _, en := range entries {
		if en.Reason == domain.ReasonRewardClaim {
			spent = append(spent, en.ClaimRef)
		}
	}
	assert.Equal(t, []string{l.ClaimID}, spent)
	require.Len(t, l.History, 3)
	assert.Equal(t, "issued", l.History[2].Status)

	e.clock.Advance(domain.CouponValidity)
	assert.Equal(t, "issued", get().Status, "an issued voucher never turns expired")
}
