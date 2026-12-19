package postgres

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

const lookupChunk = 5000

type couponRepo struct{ db *gorm.DB }

func (r *couponRepo) InsertStaged(ctx context.Context, coupons []domain.Coupon) error {
	rows := make([]couponModel, len(coupons))
	for i, c := range coupons {
		rows[i] = couponFrom(c)
	}
	return mapErr(r.db.WithContext(ctx).CreateInBatches(&rows, 500).Error, "coupon")
}

func (r *couponRepo) ExistingCodes(ctx context.Context, partnerID string, codes []string) (map[string]bool, error) {
	found := make(map[string]bool)
	for start := 0; start < len(codes); start += lookupChunk {
		end := min(start+lookupChunk, len(codes))
		var hit []string
		err := r.db.WithContext(ctx).Model(&couponModel{}).
			Where("partner_id = ? AND code IN ?", partnerID, codes[start:end]).Pluck("code", &hit).Error
		if err != nil {
			return nil, mapErr(err, "coupon")
		}
		for _, c := range hit {
			found[c] = true
		}
	}
	return found, nil
}

// Publish makes a batch's staged coupons live. Their expiry came from the QSR file at upload and is left as it is.
func (r *couponRepo) Publish(ctx context.Context, batchID string) (int64, error) {
	res := r.db.WithContext(ctx).Model(&couponModel{}).
		Where("batch_id = ? AND status = ?", batchID, string(domain.CouponStaged)).
		Update("status", string(domain.CouponAvailable))
	return res.RowsAffected, mapErr(res.Error, "coupon")
}

func (r *couponRepo) DeleteStaged(ctx context.Context, batchID string) (int64, error) {
	res := r.db.WithContext(ctx).Where("batch_id = ? AND status = ?", batchID, string(domain.CouponStaged)).Delete(&couponModel{})
	return res.RowsAffected, mapErr(res.Error, "coupon")
}

func (r *couponRepo) CountIssued(ctx context.Context, rewardID string) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&couponModel{}).Where("reward_id = ? AND (status = ? OR issued_to IS NOT NULL)", rewardID, string(domain.CouponIssued)).Count(&n).Error
	return n, mapErr(err, "coupon")
}

func (r *couponRepo) DeleteByReward(ctx context.Context, rewardID string) (int64, error) {
	res := r.db.WithContext(ctx).Delete(&couponModel{}, "reward_id = ?", rewardID)
	return res.RowsAffected, mapErr(res.Error, "coupon")
}

// Issue locks up to n available coupons with SKIP LOCKED, so two claims racing for the last coupon never both get it
// and never wait on each other, then marks them issued. Earliest-expiring coupons go first.
func (r *couponRepo) Issue(ctx context.Context, rewardID string, n int, issuableAfter time.Time, userID, claimID string, now time.Time) ([]domain.Coupon, error) {
	db := r.db.WithContext(ctx)
	var rows []couponModel
	err := db.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
		Where("reward_id = ? AND status = ? AND expires_at > ?", rewardID, string(domain.CouponAvailable), issuableAfter).
		Order("expires_at, id").Limit(n).Find(&rows).Error
	if err != nil {
		return nil, mapErr(err, "coupon")
	}
	if len(rows) < n {
		return nil, nil
	}
	ids := make([]string, len(rows))
	for i, m := range rows {
		ids[i] = m.ID
	}
	err = freshSession(db).Model(&couponModel{}).Where("id IN ?", ids).Updates(map[string]any{
		"status": string(domain.CouponIssued), "issued_to": userID, "issued_at": now, "claim_id": claimID,
	}).Error
	if err != nil {
		return nil, mapErr(err, "coupon")
	}
	out := make([]domain.Coupon, len(rows))
	for i, m := range rows {
		c := m.toDomain()
		c.Status, c.IssuedTo, c.IssuedAt, c.ClaimID = domain.CouponIssued, userID, &now, claimID
		out[i] = c
	}
	return out, nil
}

func (r *couponRepo) StockByReward(ctx context.Context, rewardIDs []string, issuableAfter time.Time) (map[string]int, error) {
	out := make(map[string]int, len(rewardIDs))
	if len(rewardIDs) == 0 {
		return out, nil
	}
	var rows []struct {
		RewardID string
		N        int
	}
	err := r.db.WithContext(ctx).Model(&couponModel{}).Select("reward_id, COUNT(*) AS n").
		Where("reward_id IN ? AND status = ? AND expires_at > ?", rewardIDs, string(domain.CouponAvailable), issuableAfter).
		Group("reward_id").Scan(&rows).Error
	if err != nil {
		return nil, mapErr(err, "coupon")
	}
	for _, row := range rows {
		out[row.RewardID] = row.N
	}
	return out, nil
}

func (r *couponRepo) NextExpiryByReward(ctx context.Context, rewardIDs []string, issuableAfter time.Time) (map[string]time.Time, error) {
	out := make(map[string]time.Time, len(rewardIDs))
	if len(rewardIDs) == 0 {
		return out, nil
	}
	var rows []struct {
		RewardID string
		At       time.Time
	}
	err := r.db.WithContext(ctx).Model(&couponModel{}).Select("reward_id, MIN(expires_at) AS at").
		Where("reward_id IN ? AND status = ? AND expires_at > ?", rewardIDs, string(domain.CouponAvailable), issuableAfter).
		Group("reward_id").Scan(&rows).Error
	if err != nil {
		return nil, mapErr(err, "coupon")
	}
	for _, row := range rows {
		out[row.RewardID] = row.At
	}
	return out, nil
}

// StockRows builds the admin stock table: live stock, coupons about to lapse, and the recent daily claim rate.
func (r *couponRepo) StockRows(ctx context.Context, now time.Time) ([]port.StockRow, error) {
	db := r.db.WithContext(ctx)
	type joined struct {
		RewardID, RewardName, PartnerID, PartnerName, Tier string
		LowStockLevel                                      int
	}
	var base []joined
	err := db.Table("rewards r").
		Select("r.id AS reward_id, r.name AS reward_name, p.id AS partner_id, p.name AS partner_name, r.tier, r.low_stock_level").
		Joins("JOIN partners p ON p.id = r.partner_id").Order("p.name, r.sort_order, r.name").Scan(&base).Error
	if err != nil {
		return nil, mapErr(err, "stock")
	}
	count := func(where string, args ...any) (map[string]int, error) {
		var rows []struct {
			RewardID string
			N        int
		}
		err := freshSession(db).Model(&couponModel{}).Select("reward_id, COUNT(*) AS n").Where(where, args...).Group("reward_id").Scan(&rows).Error
		out := make(map[string]int, len(rows))
		for _, row := range rows {
			out[row.RewardID] = row.N
		}
		return out, mapErr(err, "stock")
	}
	avail, err := count("status = ? AND expires_at > ?", string(domain.CouponAvailable), domain.IssuableAfter(now))
	if err != nil {
		return nil, err
	}
	soon, err := count("status = ? AND expires_at > ? AND expires_at <= ?", string(domain.CouponAvailable), now, now.Add(domain.ExpiringSoonWindow))
	if err != nil {
		return nil, err
	}
	const rateDays = 14
	recent, err := count("status = ? AND issued_at > ?", string(domain.CouponIssued), now.AddDate(0, 0, -rateDays))
	if err != nil {
		return nil, err
	}
	out := make([]port.StockRow, len(base))
	for i, b := range base {
		out[i] = port.StockRow{
			RewardID: b.RewardID, RewardName: b.RewardName, PartnerID: b.PartnerID, PartnerName: b.PartnerName, Tier: domain.Tier(b.Tier),
			Available: avail[b.RewardID], ExpiringSoon: soon[b.RewardID], LowStockLevel: b.LowStockLevel,
			AvgDailyUse: float64(recent[b.RewardID]) / rateDays,
		}
	}
	return out, nil
}

func (r *couponRepo) Wins(ctx context.Context, userID string, p port.Page) ([]port.Win, int64, error) {
	owned := func() *gorm.DB {
		return r.db.WithContext(ctx).Table("coupons c").Where("c.issued_to = ? AND c.status = ?", userID, string(domain.CouponIssued))
	}
	var total int64
	if err := owned().Count(&total).Error; err != nil {
		return nil, 0, mapErr(err, "win")
	}
	limit, offset := pageOf(p)
	var rows []port.Win
	err := r.db.WithContext(ctx).Table("coupons c").
		Select(`c.id AS coupon_id, c.code, c.claim_id, c.reward_id, r.name AS reward_name, r.offer_text, r.subtitle, r.minimum_order, r.terms, r.tier,
			r.face_value_inr AS face_value, c.partner_id, p.slug AS partner_slug, p.name AS partner_name, p.logo_url AS partner_logo, p.order_url AS partner_order_url, r.image_url,
			cl.coin_cost AS points_paid, cl.number AS claim_number, cl.created_at AS claim_created_at, c.issued_at, c.expires_at`).
		Joins("JOIN rewards r ON r.id = c.reward_id").Joins("JOIN partners p ON p.id = c.partner_id").Joins("LEFT JOIN claims cl ON cl.id = c.claim_id").
		Where("c.issued_to = ? AND c.status = ?", userID, string(domain.CouponIssued)).
		Order("c.issued_at DESC, c.id").Limit(limit).Offset(offset).Scan(&rows).Error
	return rows, total, mapErr(err, "win")
}

func (r *couponRepo) Search(ctx context.Context, f port.CouponFilter) ([]domain.Coupon, int64, error) {
	q := r.db.WithContext(ctx).Model(&couponModel{})
	for col, val := range map[string]string{"reward_id": f.RewardID, "partner_id": f.PartnerID, "batch_id": f.BatchID, "claim_id": f.ClaimID, "status": string(f.Status)} {
		if val != "" {
			q = q.Where(col+" = ?", val)
		}
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, mapErr(err, "coupon")
	}
	limit, offset := pageOf(f.Page)
	var rows []couponModel
	if err := q.Order("created_at DESC, id").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, mapErr(err, "coupon")
	}
	return couponsFrom(rows), total, nil
}

func (r *couponRepo) GetByCode(ctx context.Context, partnerID, code string) (*domain.Coupon, error) {
	var m couponModel
	if err := r.db.WithContext(ctx).First(&m, "partner_id = ? AND code = ?", partnerID, code).Error; err != nil {
		return nil, mapErr(err, "coupon")
	}
	c := m.toDomain()
	return &c, nil
}

// FindByCode matches ignoring case: a support agent typing a code from a phone screenshot should still find it.
// (GORM cannot express a case-insensitive equality without the LOWER() call.)
func (r *couponRepo) FindByCode(ctx context.Context, code string) ([]domain.Coupon, error) {
	var rows []couponModel
	if err := r.db.WithContext(ctx).Where("LOWER(code) = LOWER(?)", code).Find(&rows).Error; err != nil {
		return nil, mapErr(err, "coupon")
	}
	return couponsFrom(rows), nil
}

// Remove takes unclaimed coupons out of circulation by code, batch, reward or partner. Issued coupons are never touched.
func (r *couponRepo) Remove(ctx context.Context, scope domain.RemovalScope, ref, removalID string, now time.Time) (int64, error) {
	column := map[domain.RemovalScope]string{
		domain.ScopeCode: "code", domain.ScopeBatch: "batch_id", domain.ScopeReward: "reward_id", domain.ScopePartner: "partner_id",
	}[scope]
	if column == "" {
		return 0, domain.Validation(domain.CodeInvalidInput, "unknown removal scope")
	}
	res := r.db.WithContext(ctx).Model(&couponModel{}).
		Where(column+" = ? AND status = ?", ref, string(domain.CouponAvailable)).
		Updates(map[string]any{"status": string(domain.CouponRemoved), "removal_id": removalID, "removed_at": now})
	return res.RowsAffected, mapErr(res.Error, "coupon")
}

// Undo brings back coupons removed in one action, except any that have lapsed meanwhile.
func (r *couponRepo) Undo(ctx context.Context, removalID string, now time.Time) (int64, error) {
	res := r.db.WithContext(ctx).Model(&couponModel{}).
		Where("removal_id = ? AND status = ? AND expires_at > ?", removalID, string(domain.CouponRemoved), now).
		Updates(map[string]any{"status": string(domain.CouponAvailable), "removal_id": nil, "removed_at": nil})
	return res.RowsAffected, mapErr(res.Error, "coupon")
}

func (r *couponRepo) SweepExpired(ctx context.Context, now time.Time) (int64, error) {
	res := r.db.WithContext(ctx).Model(&couponModel{}).
		Where("status = ? AND expires_at <= ?", string(domain.CouponAvailable), now).
		Update("status", string(domain.CouponExpired))
	return res.RowsAffected, mapErr(res.Error, "coupon")
}

func (r *couponRepo) ExpiringBefore(ctx context.Context, before, now time.Time) (int, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&couponModel{}).
		Where("status = ? AND expires_at > ? AND expires_at <= ?", string(domain.CouponAvailable), now, before).Count(&n).Error
	return int(n), mapErr(err, "coupon")
}

func couponsFrom(rows []couponModel) []domain.Coupon {
	out := make([]domain.Coupon, len(rows))
	for i, m := range rows {
		out[i] = m.toDomain()
	}
	return out
}
