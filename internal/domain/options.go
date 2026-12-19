package domain

// Option is one selectable value with its display label, for admin filters and forms.
type Option struct {
	Value string
	Label string
}

// AdminRewardStatus is the status shown in the admin reward list. Only paused is stored; the rest follow from the
// reward's dates and stock.
type AdminRewardStatus string

const (
	AdminLive      AdminRewardStatus = "live"
	AdminPaused    AdminRewardStatus = "paused"
	AdminSoldOut   AdminRewardStatus = "sold_out"
	AdminScheduled AdminRewardStatus = "scheduled"
	AdminEnded     AdminRewardStatus = "ended"
)

// RewardStatusOptions are the statuses an admin sees on the reward list.
var RewardStatusOptions = []Option{
	{string(AdminLive), "Live"},
	{string(AdminPaused), "Paused"},
	{string(AdminSoldOut), "Sold out"},
	{string(AdminScheduled), "Scheduled"},
	{string(AdminEnded), "Ended"},
}

// VoucherStatusOptions are the voucher statuses of PRD section 14, in life-cycle order. Staged (an upload awaiting
// publish) is internal and not a voucher status.
var VoucherStatusOptions = []Option{
	{string(CouponAvailable), "Available"},
	{string(CouponReserved), "Reserved"},
	{string(CouponIssued), "Issued"},
	{string(CouponExpired), "Expired"},
	{string(CouponRemoved), "Removed"},
}

// Label is the display name of a voucher status, or the raw value when unknown.
func (s CouponStatus) Label() string {
	for _, o := range VoucherStatusOptions {
		if o.Value == string(s) {
			return o.Label
		}
	}
	return string(s)
}

// ReportPeriodOptions are the periods the voucher report can cover; custom takes from and to dates.
var ReportPeriodOptions = []Option{
	{"last_7_days", "Last 7 days"},
	{"last_30_days", "Last 30 days"},
	{"campaign", "Whole campaign"},
	{"custom", "Pick dates"},
}
