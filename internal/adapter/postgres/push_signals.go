package postgres

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// pushSignalRepo gathers, for a batch of users, everything the push ladder's triggers and guardrails look at.
type pushSignalRepo struct{ db *gorm.DB }

const codeDaysWindow = 60 * 24 * time.Hour

// Audience pages through the users a push can reach: active accounts with at least one device token. A user who has
// opted out has no token, so is never listed.
func (r *pushSignalRepo) Audience(ctx context.Context, afterUserID string, limit int) ([]string, error) {
	q := r.db.WithContext(ctx).Table("device_tokens d").Joins("JOIN users u ON u.id = d.user_id").
		Where("u.status = ?", "active").Group("d.user_id").Order("d.user_id").Limit(limit)
	if afterUserID != "" {
		q = q.Where("d.user_id > ?", afterUserID)
	}
	var ids []string
	return ids, mapErr(q.Pluck("d.user_id", &ids).Error, "push audience")
}

type userAt struct {
	UserID string
	At     time.Time
}

func (r *pushSignalRepo) Signals(ctx context.Context, userIDs []string, now time.Time) (map[string]*domain.PushSignals, error) {
	out := make(map[string]*domain.PushSignals, len(userIDs))
	for _, id := range userIDs {
		out[id] = &domain.PushSignals{UserID: id, ClaimedTiers: map[domain.Tier]int{}}
	}
	db := r.db.WithContext(ctx)
	fresh := func() *gorm.DB { return freshSession(db) }
	fail := func(err error) (map[string]*domain.PushSignals, error) { return nil, mapErr(err, "push signals") }
	touch := func(rows []userAt) {
		for _, row := range rows {
			if s := out[row.UserID]; s != nil && row.At.After(s.LastActiveAt) {
				s.LastActiveAt = row.At
			}
		}
	}

	// Activity: the account's creation or last login, its latest valid code and its latest claim, whichever is newest.
	var users []struct {
		ID          string
		LastLoginAt *time.Time
		CreatedAt   time.Time
	}
	if err := fresh().Model(&userModel{}).Select("id, last_login_at, created_at").Where("id IN ?", userIDs).Scan(&users).Error; err != nil {
		return fail(err)
	}
	for _, u := range users {
		at := u.CreatedAt
		if u.LastLoginAt != nil && u.LastLoginAt.After(at) {
			at = *u.LastLoginAt
		}
		touch([]userAt{{u.ID, at}})
	}
	var codeAt, claimAt []userAt
	if err := fresh().Model(&redemptionModel{}).Select("user_id, MAX(created_at) AS at").
		Where("user_id IN ? AND status = ?", userIDs, string(domain.RedemptionValid)).Group("user_id").Scan(&codeAt).Error; err != nil {
		return fail(err)
	}
	if err := fresh().Model(&claimModel{}).Select("user_id, MAX(created_at) AS at").Where("user_id IN ?", userIDs).Group("user_id").Scan(&claimAt).Error; err != nil {
		return fail(err)
	}
	touch(codeAt)
	touch(claimAt)

	var balances []struct {
		UserID  string
		Balance int64
	}
	if err := fresh().Model(&walletModel{}).Select("user_id, balance").Where("user_id IN ?", userIDs).Scan(&balances).Error; err != nil {
		return fail(err)
	}
	for _, b := range balances {
		out[b.UserID].Balance = b.Balance
	}

	var days []struct{ UserID, ISTDay string }
	if err := fresh().Model(&redemptionModel{}).Select("user_id, ist_day").
		Where("user_id IN ? AND status = ? AND ist_day >= ?", userIDs, string(domain.RedemptionValid), domain.ISTDay(now.Add(-codeDaysWindow))).
		Order("ist_day DESC").Scan(&days).Error; err != nil {
		return fail(err)
	}
	for _, d := range days {
		out[d.UserID].CodeDays = append(out[d.UserID].CodeDays, d.ISTDay)
	}

	var tiers []struct {
		UserID string
		Tier   string
		N      int
	}
	if err := fresh().Model(&claimModel{}).Select("user_id, tier, COUNT(*) AS n").Where("user_id IN ?", userIDs).Group("user_id, tier").Scan(&tiers).Error; err != nil {
		return fail(err)
	}
	for _, t := range tiers {
		out[t.UserID].ClaimedTiers[domain.Tier(t.Tier)] = t.N
	}

	var recent []struct {
		ID        string
		UserID    string
		CreatedAt time.Time
	}
	if err := fresh().Model(&claimModel{}).Select("id, user_id, created_at").
		Where("user_id IN ? AND created_at >= ?", userIDs, now.Add(-domain.RewardWaitingUntil)).Order("created_at DESC").Scan(&recent).Error; err != nil {
		return fail(err)
	}
	for _, c := range recent {
		out[c.UserID].Claims = append(out[c.UserID].Claims, domain.ClaimedAt{ID: c.ID, At: c.CreatedAt})
	}

	var live []struct {
		UserID string
		N      int
	}
	if err := fresh().Model(&couponModel{}).Select("issued_to AS user_id, COUNT(*) AS n").
		Where("issued_to IN ? AND status = ? AND expires_at > ?", userIDs, string(domain.CouponIssued), now).Group("issued_to").Scan(&live).Error; err != nil {
		return fail(err)
	}
	for _, l := range live {
		out[l.UserID].LiveVouchers = l.N
	}

	// Pushes already queued or sent, of every kind: the programme-wide caps count them all.
	var sent []notificationModel
	if err := fresh().Where("user_id IN ? AND status IN ?", userIDs, []string{string(domain.NotifPending), string(domain.NotifSent)}).
		Select("user_id, kind, dedupe_key, sent_at, created_at").Find(&sent).Error; err != nil {
		return fail(err)
	}
	for _, n := range sent {
		at := n.CreatedAt
		if n.SentAt != nil {
			at = *n.SentAt
		}
		out[n.UserID].Sent = append(out[n.UserID].Sent, pushSendOf(n, at))
	}
	return out, nil
}

// pushSendOf maps an outbox row to a PushSend. Ladder rows carry their step in the kind and what they were about as
// the last part of the dedupe key ("push:<step>:<user>:<ref>"); other kinds count toward the caps as "other".
func pushSendOf(n notificationModel, at time.Time) domain.PushSend {
	step := domain.PushStep("other")
	if rest, ok := strings.CutPrefix(n.Kind, "push_"); ok {
		step = domain.PushStep(rest)
	}
	ref := ""
	if parts := strings.SplitN(n.DedupeKey, ":", 4); len(parts) == 4 && parts[0] == "push" {
		ref = parts[3]
	}
	return domain.PushSend{Step: step, Ref: ref, At: at}
}
