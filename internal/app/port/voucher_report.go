package port

import (
	"context"
	"time"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// VoucherReportFilter selects the vouchers of the admin Excel report. A voucher matches when it was uploaded,
// claimed, expired or removed in [From, To).
type VoucherReportFilter struct {
	From, To  time.Time
	PartnerID string
	RewardID  string
	Tier      domain.Tier
	Region    domain.RegionGroup
	Status    domain.CouponStatus
}

// VoucherRow is one voucher with what the report prints. It carries the internal user id only: never a phone, name,
// email or address.
type VoucherRow struct {
	Brand        string
	Regions      []domain.RegionGroup
	Tier         domain.Tier
	RewardNumber int64
	RewardName   string
	PointsCost   int64
	Code         string
	ClaimNumber  int64 // zero when not claimed
	ClaimedAt    *time.Time
	BatchFile    string
	BatchSource  domain.BatchSource
	UploadedBy   string
	UploadedAt   time.Time
	Status       domain.CouponStatus // as of now: an available voucher past its date is already expired
	UserID       string
	PointsPaid   int64
	// HidePointsPaid blanks Points paid on the later vouchers of a Loot set, whose one claim paid once for all of them.
	HidePointsPaid bool
	ExpiresAt      time.Time
	RemovedAt      *time.Time
}

type VoucherReportRepository interface {
	// VoucherRows streams matching vouchers sorted by brand, reward and upload date, so a quarter-million rows never sit in memory.
	VoucherRows(ctx context.Context, f VoucherReportFilter, now time.Time, fn func(VoucherRow) error) error
}
