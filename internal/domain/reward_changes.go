package domain

import (
	"fmt"
	"reflect"
	"time"
)

// rewardFields lists the admin-editable fields the audit log reports on. Adding an editable field means adding one line.
var rewardFields = []struct {
	name string
	get  func(Reward) any
}{
	{"name", func(r Reward) any { return r.Name }},
	{"tier", func(r Reward) any { return string(r.Tier) }},
	{"offer_text", func(r Reward) any { return r.OfferText }},
	{"subtitle", func(r Reward) any { return r.Subtitle }},
	{"minimum_order", func(r Reward) any { return r.MinimumOrder }},
	{"face_value_inr", func(r Reward) any { return r.FaceValueINR }},
	{"coupons_per_claim", func(r Reward) any { return r.CouponsPerClaim }},
	{"coin_cost", func(r Reward) any { return r.CoinCost }},
	{"daily_limit", func(r Reward) any { return limitOf(r.DailyLimit) }},
	{"monthly_limit", func(r Reward) any { return limitOf(r.MonthlyLimit) }},
	{"terms", func(r Reward) any { return r.Terms }},
	{"image_url", func(r Reward) any { return r.ImageURL }},
	{"regions", func(r Reward) any { return regionNames(r.Regions) }},
	{"starts_at", func(r Reward) any { return r.StartsAt.UTC().Format(time.RFC3339) }},
	{"ends_at", func(r Reward) any { return r.EndsAt.UTC().Format(time.RFC3339) }},
	{"low_stock_level", func(r Reward) any { return r.LowStockLevel }},
	{"sort_order", func(r Reward) any { return r.SortOrder }},
}

// maxAuditText is the longest text kept in an audit entry; longer values (terms) are logged as changed, not copied.
const maxAuditText = 120

// ChangesTo lists what differs between the reward and next, as field -> {from, to}, for the audit log. Empty means
// nothing an admin can edit changed.
func (r Reward) ChangesTo(next Reward) map[string]any {
	out := map[string]any{}
	for _, f := range rewardFields {
		from, to := f.get(r), f.get(next)
		if reflect.DeepEqual(from, to) {
			continue
		}
		out[f.name] = map[string]any{"from": auditValue(from), "to": auditValue(to)}
	}
	return out
}

func limitOf(p *int) any {
	if p == nil {
		return "none"
	}
	return *p
}

func regionNames(gs []RegionGroup) []string {
	out := make([]string, len(gs))
	for i, g := range gs {
		out[i] = string(g)
	}
	return out
}

func auditValue(v any) any {
	if s, ok := v.(string); ok && len(s) > maxAuditText {
		return fmt.Sprintf("(%d characters)", len(s))
	}
	return v
}
