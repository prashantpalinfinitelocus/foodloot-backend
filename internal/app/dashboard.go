package app

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"time"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

type DashboardService struct {
	store         port.Store
	clock         port.Clock
	coupon        *CouponAdminService
	audit         *AuditService
	rules         []AlertRule
	campaignStart time.Time
	campaignEnd   time.Time
}

type DashboardOption func(*DashboardService)

// WithCampaignWindow sets the dates "Whole campaign" reports cover.
func WithCampaignWindow(start, end time.Time) DashboardOption {
	return func(s *DashboardService) { s.campaignStart, s.campaignEnd = start, end }
}

// WithAudit logs report downloads, since they contain live voucher codes.
func WithAudit(a *AuditService) DashboardOption { return func(s *DashboardService) { s.audit = a } }

// WithAlertRules replaces the Overview to-do rules, for a deployment that wants a different set.
func WithAlertRules(rules ...AlertRule) DashboardOption {
	return func(s *DashboardService) { s.rules = rules }
}

func NewDashboardService(store port.Store, clock port.Clock, coupon *CouponAdminService, opts ...DashboardOption) *DashboardService {
	s := &DashboardService{
		store: store, clock: clock, coupon: coupon, rules: DefaultAlertRules(),
		campaignStart: time.Date(2027, 1, 1, 0, 0, 0, 0, domain.IST), campaignEnd: time.Date(2027, 12, 31, 0, 0, 0, 0, domain.IST),
	}
	for _, o := range opts {
		o(s)
	}
	return s
}

type Dashboard struct {
	Current  port.KPIReport
	Previous port.KPIReport
}

// KPIs returns the requested window and the equally long window before it, for change vs previous period.
func (s *DashboardService) KPIs(ctx context.Context, a Actor, f port.KPIFilter) (*Dashboard, error) {
	if err := a.Require(domain.PermViewDashboard); err != nil {
		return nil, err
	}
	now := s.clock.Now()
	if f.To.IsZero() {
		f.To = now
	}
	if f.From.IsZero() {
		f.From = f.To.AddDate(0, 0, -7)
	}
	if !f.To.After(f.From) {
		return nil, domain.Validation(domain.CodeInvalidInput, "'to' must be after 'from'")
	}
	repos := s.store.Repos()
	cur, err := repos.Metrics.Overview(ctx, f, now)
	if err != nil {
		return nil, err
	}
	span := f.To.Sub(f.From)
	prevFilter := f
	prevFilter.From, prevFilter.To = f.From.Add(-span), f.From
	prev, err := repos.Metrics.Overview(ctx, prevFilter, now)
	if err != nil {
		return nil, err
	}
	return &Dashboard{Current: cur, Previous: prev}, nil
}

// Report renders the weekly or monthly KPI table as CSV for TCCC. Rows are metric,value pairs.
func (s *DashboardService) Report(ctx context.Context, a Actor, period string) (name string, body []byte, err error) {
	if err := a.Require(domain.PermViewDashboard); err != nil {
		return "", nil, err
	}
	now := s.clock.Now()
	var from, to time.Time
	switch period {
	case "weekly":
		to = domain.StartOfISTDay(now)
		from = to.AddDate(0, 0, -7)
	case "monthly":
		to = domain.StartOfISTMonth(now)
		from = domain.StartOfISTMonth(to.AddDate(0, 0, -1))
	default:
		return "", nil, domain.Validation(domain.CodeInvalidInput, "period must be weekly or monthly")
	}
	rep, err := s.store.Repos().Metrics.Overview(ctx, port.KPIFilter{From: from, To: to}, now)
	if err != nil {
		return "", nil, err
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	write := func(k string, v any) { _ = w.Write([]string{k, fmt.Sprint(v)}) }
	write("metric", "value")
	write("period_from", domain.ISTDay(from))
	write("period_to", domain.ISTDay(to.Add(-time.Second)))
	write("qr_scans", rep.QRScans)
	write("new_users", rep.NewUsers)
	write("total_users", rep.TotalUsers)
	write("login_success_rate", fmt.Sprintf("%.4f", rep.LoginSuccessRate))
	write("codes_entered", rep.CodesEntered)
	write("valid_codes", rep.ValidCodes)
	write("code_success_rate", fmt.Sprintf("%.4f", rep.CodeSuccess))
	write("monthly_active_users", rep.MonthlyActive)
	write("repeat_users", rep.RepeatUsers)
	write("points_earned", rep.CoinsEarned)
	write("points_spent", rep.CoinsSpent)
	write("points_unspent", rep.CoinsUnspent)
	write("claims", rep.Claims)
	write("users_claimed_at_least_once", rep.UsersClaimed)
	write("loot_claims", rep.LootClaims)
	write("coupons_removed", rep.CouponsRemoved)
	write("coupons_expiring_soon", rep.CouponsExpiring)
	write("bot_flags_raised", rep.FlagsRaised)
	write("bot_flags_cleared", rep.FlagsCleared)
	write("support_clicks", rep.SupportClicks)
	for _, c := range rep.ClaimsByPartner {
		write("claims_partner_"+c.Name, c.Count)
	}
	for _, c := range rep.ClaimsByTier {
		write("claims_tier_"+c.Name, c.Count)
	}
	w.Flush()
	return fmt.Sprintf("food-loot-%s-%s.csv", period, domain.ISTDay(from)), buf.Bytes(), w.Error()
}
