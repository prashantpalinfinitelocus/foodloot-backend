package integration

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app"
)

// adminClient logs a fresh super admin in over HTTP.
func (e *env) adminClient() *client {
	e.t.Helper()
	c := &client{t: e.t, handler: e.router()}
	_, err := e.adminAuth.Bootstrap(e.ctx, app.NewAdmin{Email: "boss@example.com", Name: "Boss", Password: "correct-horse-battery-9!"})
	require.NoError(e.t, err)
	login := data[struct {
		AccessToken string `json:"access_token"`
	}](e.t, c.do("POST", "/admin/auth/login", map[string]string{"email": "boss@example.com", "password": "correct-horse-battery-9!"}))
	return c.as(login.AccessToken)
}

func TestAdminOptionsListEverythingTheUIWouldHardcode(t *testing.T) {
	e := newEnv(t)
	admin := e.adminClient()
	opts := data[struct {
		Tiers []struct {
			Key          string `json:"key"`
			UnlockPoints int64  `json:"unlock_points"`
		} `json:"tiers"`
		Regions         []struct{ Value, Label string } `json:"regions"`
		RewardStatuses  []struct{ Value, Label string } `json:"reward_statuses"`
		VoucherStatuses []struct{ Value, Label string } `json:"voucher_statuses"`
	}](t, admin.do("GET", "/admin/options", nil))

	require.Len(t, opts.Tiers, 4)
	assert.Equal(t, "treat", opts.Tiers[0].Key)
	assert.Equal(t, int64(54600), opts.Tiers[3].UnlockPoints)
	assert.Equal(t, "all", opts.Regions[0].Value)
	assert.Equal(t, "South & West", opts.Regions[1].Label)
	assert.Equal(t, "Sold out", opts.RewardStatuses[2].Label)
	assert.Len(t, opts.VoucherStatuses, 5)
	assert.Equal(t, "Available", opts.VoucherStatuses[0].Label)
}
