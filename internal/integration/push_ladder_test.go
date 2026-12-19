package integration

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

func (e *env) pushesOf(userID string) []domain.Notification {
	e.t.Helper()
	var rows []struct{ Kind, Title, DedupeKey string }
	require.NoError(e.t, e.db.Table("notifications").Select("kind, title, dedupe_key").Where("user_id = ? AND kind LIKE 'push_%'", userID).Order("created_at").Scan(&rows).Error)
	out := make([]domain.Notification, len(rows))
	for i, r := range rows {
		out[i] = domain.Notification{Kind: domain.NotificationKind(r.Kind), Title: r.Title, DedupeKey: r.DedupeKey}
	}
	return out
}

func (e *env) jumpTo(h int) { // to hh:00 IST on the next day
	next := e.clock.Now().In(domain.IST).AddDate(0, 0, 1)
	e.clock.Advance(time.Date(next.Year(), next.Month(), next.Day(), h, 0, 0, 0, domain.IST).Sub(e.clock.Now()))
}

func TestPushLadderSendsDailyResetOnceToAnOptedInUser(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)
	require.NoError(t, e.notify.RegisterDevice(e.ctx, id, "fcm-token-for-the-test-device-1", "web"))
	e.redeemAll(id, "PACK0001") // today's one valid code
	e.fund(id, 20)              // the 30 Points two codes used to give, so the first tier is unlocked

	e.jumpTo(11)
	assert.Equal(t, 2, e.ladder.Run(e.ctx, 50), "the daily code yesterday and none today, and the first tier is unlocked and unclaimed")
	assert.Equal(t, 0, e.ladder.Run(e.ctx, 50), "the next pass queues nothing new")

	byKind := map[domain.NotificationKind]string{}
	for _, p := range e.pushesOf(id) {
		byKind[p.Kind] = p.Title
	}
	assert.Equal(t, "You're good to go", byKind["push_daily_reset"], "week 1 wording")
	assert.Equal(t, "You've got a lot to relish!", byKind["push_tier_unlocked"])

	sent, failed := e.notify.Dispatch(e.ctx, 50)
	assert.GreaterOrEqual(t, sent, 2, "both ladder pushes, plus the welcome the first code queued")
	assert.Zero(t, failed)
}

func TestPushLadderReachesOnlyUsersWhoAllowedAlerts(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)
	e.redeemAll(id, "PACK0003") // no device registered: the user never opted in

	e.jumpTo(11)
	assert.Zero(t, e.ladder.Run(e.ctx, 50))
	assert.Empty(t, e.pushesOf(id))
}

func TestPushLadderStaysQuietAtNight(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)
	require.NoError(t, e.notify.RegisterDevice(e.ctx, id, "fcm-token-for-the-test-device-2", "web"))
	e.redeemAll(id, "PACK0005")
	e.fund(id, 20)

	e.jumpTo(23) // 23:00 the next day, inside quiet hours
	assert.Zero(t, e.ladder.Run(e.ctx, 50))
	assert.Empty(t, e.pushesOf(id))
	e.clock.Advance(10 * time.Hour) // 09:00: open again, and what was due at night is due now
	assert.Positive(t, e.ladder.Run(e.ctx, 50))
}

func TestPushLadderTierReminderOnceTheUserLeavesWithAnUnclaimedTier(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)
	require.NoError(t, e.notify.RegisterDevice(e.ctx, id, "fcm-token-for-the-test-device-3", "web"))
	e.fund(id, 500) // Feast reached, nothing claimed

	e.clock.Advance(3 * time.Hour)
	if domain.DefaultQuietHours.Active(e.clock.Now()) {
		e.jumpTo(11)
	}
	assert.Equal(t, 1, e.ladder.Run(e.ctx, 50))
	pushes := e.pushesOf(id)
	require.Len(t, pushes, 1)
	assert.Equal(t, domain.NotificationKind("push_tier_unlocked"), pushes[0].Kind)
	assert.Contains(t, pushes[0].DedupeKey, ":feast")
}
