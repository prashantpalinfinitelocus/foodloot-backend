package postgres

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

type voucherReportRepo struct{ db *gorm.DB }

// voucherScan is one joined row; nullable columns are pointers so a LEFT JOIN miss scans cleanly.
type voucherScan struct {
	Brand          string
	Regions        string
	Tier           string
	RewardNumber   int64
	RewardName     string
	PointsCost     int64
	Code           string
	Status         string
	UploadedAt     time.Time
	ExpiresAt      time.Time
	RemovedAt      *time.Time
	UserID         *string
	ClaimNumber    *int64
	ClaimedAt      *time.Time
	PointsPaid     *int64
	BatchFile      *string
	BatchSource    *string
	UploadedByName *string
	UploadedByMail *string
}

func (r *voucherReportRepo) VoucherRows(ctx context.Context, f port.VoucherReportFilter, now time.Time, fn func(port.VoucherRow) error) error {
	q := r.db.WithContext(ctx).Table("coupons c").
		Select(`p.name AS brand, r.regions, r.tier, r.number AS reward_number, r.name AS reward_name, r.coin_cost AS points_cost,
			c.code, c.status, c.created_at AS uploaded_at, c.expires_at, c.removed_at, c.issued_to AS user_id,
			cl.number AS claim_number, cl.created_at AS claimed_at, cl.coin_cost AS points_paid,
			b.file_name AS batch_file, b.source AS batch_source, a.name AS uploaded_by_name, a.email AS uploaded_by_mail`).
		Joins("JOIN rewards r ON r.id = c.reward_id").
		Joins("JOIN partners p ON p.id = c.partner_id").
		Joins("LEFT JOIN coupon_batches b ON b.id = c.batch_id").
		Joins("LEFT JOIN admin_users a ON a.id = b.uploaded_by").
		Joins("LEFT JOIN claims cl ON cl.id = c.claim_id").
		Where("c.status <> ?", string(domain.CouponStaged))
	q = withReportFilters(q, f, now)
	rows, err := q.Order("p.name, r.name, c.created_at, c.id").Rows()
	if err != nil {
		return mapErr(err, "voucher report")
	}
	defer rows.Close()
	for rows.Next() {
		var s voucherScan
		if err := r.db.ScanRows(rows, &s); err != nil {
			return mapErr(err, "voucher report")
		}
		if err := fn(s.toRow(now)); err != nil {
			return err
		}
	}
	return mapErr(rows.Err(), "voucher report")
}

// withReportFilters applies the period (any lifecycle event inside it) and the optional narrowing filters.
func withReportFilters(q *gorm.DB, f port.VoucherReportFilter, now time.Time) *gorm.DB {
	// A voucher "expired in the period" only if it was never issued or removed and its date has really passed.
	q = q.Where(`(c.created_at >= @from AND c.created_at < @to)
		OR (c.issued_at >= @from AND c.issued_at < @to)
		OR (c.removed_at >= @from AND c.removed_at < @to)
		OR (c.status IN @lapsing AND c.expires_at >= @from AND c.expires_at < @to AND c.expires_at <= @now)`,
		map[string]any{"from": f.From, "to": f.To, "now": now, "lapsing": []string{string(domain.CouponAvailable), string(domain.CouponExpired)}})
	if f.PartnerID != "" {
		q = q.Where("c.partner_id = ?", f.PartnerID)
	}
	if f.RewardID != "" {
		q = q.Where("c.reward_id = ?", f.RewardID)
	}
	if f.Tier != "" {
		q = q.Where("r.tier = ?", string(f.Tier))
	}
	switch f.Region {
	case "":
	case domain.RegionAllIndia:
		q = q.Where("r.regions = ''")
	default:
		// Rewards offered in the region: tagged with it, or All India. Regions is a comma-separated list.
		q = q.Where("r.regions = '' OR (',' || r.regions || ',') LIKE ?", "%,"+string(f.Region)+",%")
	}
	switch f.Status {
	case "":
	case domain.CouponExpired:
		q = q.Where("c.status = ? OR (c.status = ? AND c.expires_at <= ?)", string(domain.CouponExpired), string(domain.CouponAvailable), now)
	case domain.CouponAvailable:
		q = q.Where("c.status = ? AND c.expires_at > ?", string(domain.CouponAvailable), now)
	default:
		q = q.Where("c.status = ?", string(f.Status))
	}
	return q
}

func (s voucherScan) toRow(now time.Time) port.VoucherRow {
	row := port.VoucherRow{
		Brand: s.Brand, Regions: splitRegions(s.Regions), Tier: domain.Tier(s.Tier), RewardNumber: s.RewardNumber, RewardName: s.RewardName,
		PointsCost: s.PointsCost, Code: s.Code, Status: domain.CouponStatus(s.Status), UploadedAt: s.UploadedAt, ExpiresAt: s.ExpiresAt,
		RemovedAt: s.RemovedAt, UserID: deref(s.UserID), ClaimedAt: s.ClaimedAt, BatchFile: deref(s.BatchFile),
		BatchSource: domain.BatchSource(deref(s.BatchSource)), UploadedBy: firstNonEmpty(deref(s.UploadedByName), deref(s.UploadedByMail)),
	}
	if s.ClaimNumber != nil {
		row.ClaimNumber = *s.ClaimNumber
	}
	if s.PointsPaid != nil {
		row.PointsPaid = *s.PointsPaid
	}
	if row.Status == domain.CouponAvailable && !row.ExpiresAt.After(now) {
		row.Status = domain.CouponExpired
	}
	return row
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
