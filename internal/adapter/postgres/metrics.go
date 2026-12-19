package postgres

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

type metricsRepo struct{ db *gorm.DB }

// Increment bumps a daily counter atomically, creating the row on first use.
func (r *metricsRepo) Increment(ctx context.Context, istDay, metric string, n int) error {
	return mapErr(r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "ist_day"}, {Name: "metric"}},
		DoUpdates: clause.Assignments(map[string]any{"count": gorm.Expr("metric_counters.count + ?", n)}),
	}).Create(&counterModel{ISTDay: istDay, Metric: metric, Count: int64(n)}).Error, "metric")
}

// Overview computes the dashboard KPIs for a window. Partner, tier and reward filters narrow the reward and claim figures only.
func (r *metricsRepo) Overview(ctx context.Context, f port.KPIFilter, now time.Time) (port.KPIReport, error) {
	q := &kpiQuery{db: r.db.WithContext(ctx), f: f, now: now}
	rep := port.KPIReport{From: f.From, To: f.To}
	for _, step := range []func(*port.KPIReport) error{q.users, q.counters, q.codes, q.progress, q.coins, q.claims, q.stock, q.notifications, q.fraud} {
		if err := step(&rep); err != nil {
			return rep, mapErr(err, "kpi")
		}
	}
	return rep, nil
}

type kpiQuery struct {
	db  *gorm.DB
	f   port.KPIFilter
	now time.Time
}

func (k *kpiQuery) session() *gorm.DB { return freshSession(k.db) }

func (k *kpiQuery) inWindow(col string) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB { return db.Where(col+" >= ? AND "+col+" < ?", k.f.From, k.f.To) }
}

func ratio(a, b int64) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) / float64(b)
}

func (k *kpiQuery) users(rep *port.KPIReport) error {
	if err := k.session().Model(&userModel{}).Count(&rep.TotalUsers).Error; err != nil {
		return err
	}
	return k.session().Model(&userModel{}).Scopes(k.inWindow("created_at")).Count(&rep.NewUsers).Error
}

// counters reads the event counts the database does not otherwise hold, summed over the window's IST days.
func (k *kpiQuery) counters(rep *port.KPIReport) error {
	from, to := domain.ISTDay(k.f.From), domain.ISTDay(k.f.To.Add(-time.Nanosecond))
	var rows []struct {
		Metric string
		N      int64
	}
	err := k.session().Model(&counterModel{}).Select("metric, SUM(count) AS n").
		Where("ist_day >= ? AND ist_day <= ?", from, to).Group("metric").Scan(&rows).Error
	if err != nil {
		return err
	}
	for _, row := range rows {
		switch {
		case row.Metric == domain.MetricQRLanding:
			rep.QRScans = row.N
		case row.Metric == domain.MetricSupportClick:
			rep.SupportClicks = row.N
		case row.Metric == domain.MetricOTPRequested:
			rep.OTPRequested = row.N
		case row.Metric == domain.MetricOTPVerified:
			rep.OTPVerified = row.N
		case row.Metric == domain.MetricDailyLimitHit:
			rep.DailyLimitHits = row.N
		case strings.HasPrefix(row.Metric, domain.MetricClaimFailedPrefx):
			rep.FailedClaims = append(rep.FailedClaims, port.NamedCount{Name: strings.TrimPrefix(row.Metric, domain.MetricClaimFailedPrefx), Count: row.N})
		}
	}
	rep.LoginSuccessRate = ratio(rep.OTPVerified, rep.OTPRequested)
	return nil
}

func (k *kpiQuery) codes(rep *port.KPIReport) error {
	entered := []string{string(domain.RedemptionValid), string(domain.RedemptionInvalid), string(domain.RedemptionUsed), string(domain.RedemptionIneligible)}
	if err := k.session().Model(&redemptionModel{}).Scopes(k.inWindow("created_at")).Where("status IN ?", entered).Count(&rep.CodesEntered).Error; err != nil {
		return err
	}
	if err := k.session().Model(&redemptionModel{}).Scopes(k.inWindow("created_at")).Where("status = ?", string(domain.RedemptionValid)).Count(&rep.ValidCodes).Error; err != nil {
		return err
	}
	rep.CodeSuccess = ratio(rep.ValidCodes, rep.CodesEntered)

	active := func(days int, dst *int64) error {
		return k.session().Model(&redemptionModel{}).Where("status = ? AND created_at >= ? AND created_at < ?",
			string(domain.RedemptionValid), k.f.To.AddDate(0, 0, -days), k.f.To).Distinct("user_id").Count(dst).Error
	}
	for _, w := range []struct {
		days int
		dst  *int64
	}{{1, &rep.DailyActive}, {7, &rep.WeeklyActive}, {30, &rep.MonthlyActive}} {
		if err := active(w.days, w.dst); err != nil {
			return err
		}
	}
	repeat := k.session().Model(&redemptionModel{}).Select("user_id").Scopes(k.inWindow("created_at")).
		Where("status = ?", string(domain.RedemptionValid)).Group("user_id").Having("COUNT(*) >= 2")
	return k.session().Table("(?) AS repeaters", repeat).Count(&rep.RepeatUsers).Error
}

var packBuckets = []struct {
	name     string
	min, max int
}{{"1", 1, 1}, {"2-5", 2, 5}, {"6-20", 6, 20}, {"21-50", 21, 50}, {"51-103", 51, 103}, {"104+", 104, 1 << 30}}

func (k *kpiQuery) progress(rep *port.KPIReport) error {
	for _, b := range packBuckets {
		var n int64
		if err := k.session().Model(&walletModel{}).Where("valid_code_count BETWEEN ? AND ?", b.min, b.max).Count(&n).Error; err != nil {
			return err
		}
		rep.UsersByPacks = append(rep.UsersByPacks, port.NamedCount{Name: b.name, Count: n})
	}
	nearLoot := domain.LootCoinThreshold * 8 / 10
	if err := k.session().Model(&walletModel{}).Where("balance >= ? AND balance < ?", nearLoot, domain.LootCoinThreshold).Count(&rep.UsersNearLoot).Error; err != nil {
		return err
	}
	yesterday := domain.ISTDay(k.f.To.AddDate(0, 0, -1))
	return k.session().Model(&streakModel{}).Where("current > 0 AND last_day >= ?", yesterday).Count(&rep.StreakUsers).Error
}

func (k *kpiQuery) coins(rep *port.KPIReport) error {
	sum := func(kind domain.EntryKind, dst *int64) error {
		return k.session().Model(&walletEntryModel{}).Scopes(k.inWindow("created_at")).Where("kind = ?", string(kind)).
			Select("COALESCE(SUM(amount), 0)").Scan(dst).Error
	}
	if err := sum(domain.EntryCredit, &rep.CoinsEarned); err != nil {
		return err
	}
	if err := sum(domain.EntryDebit, &rep.CoinsSpent); err != nil {
		return err
	}
	if err := k.session().Model(&walletModel{}).Select("COALESCE(SUM(balance), 0)").Scan(&rep.CoinsUnspent).Error; err != nil {
		return err
	}
	rep.CoinsSpentRate = ratio(rep.CoinsSpent, rep.CoinsEarned)
	return nil
}

func (k *kpiQuery) claimScope() func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		db = k.inWindow("claims.created_at")(db)
		if k.f.PartnerID != "" {
			db = db.Where("claims.partner_id = ?", k.f.PartnerID)
		}
		if k.f.Tier != "" {
			db = db.Where("claims.tier = ?", string(k.f.Tier))
		}
		if k.f.RewardID != "" {
			db = db.Where("claims.reward_id = ?", k.f.RewardID)
		}
		return db
	}
}

func (k *kpiQuery) claims(rep *port.KPIReport) error {
	if err := k.session().Model(&claimModel{}).Scopes(k.claimScope()).Count(&rep.Claims).Error; err != nil {
		return err
	}
	if err := k.session().Model(&claimModel{}).Scopes(k.claimScope()).Where("tier = ?", string(domain.TierLoot)).Count(&rep.LootClaims).Error; err != nil {
		return err
	}
	if err := k.session().Model(&claimModel{}).Scopes(k.claimScope()).Distinct("user_id").Count(&rep.UsersClaimed).Error; err != nil {
		return err
	}
	grouped := func(sel, join, group string, limit int, dst *[]port.NamedCount) error {
		q := k.session().Model(&claimModel{}).Scopes(k.claimScope()).Select(sel + " AS name, COUNT(*) AS count")
		if join != "" {
			q = q.Joins(join)
		}
		return q.Group(group).Order("count DESC, name").Limit(limit).Scan(dst).Error
	}
	if err := grouped("p.name", "JOIN partners p ON p.id = claims.partner_id", "p.name", 50, &rep.ClaimsByPartner); err != nil {
		return err
	}
	if err := grouped("claims.tier", "", "claims.tier", 10, &rep.ClaimsByTier); err != nil {
		return err
	}
	return grouped("r.name", "JOIN rewards r ON r.id = claims.reward_id", "r.name", 5, &rep.PopularRewards)
}

func (k *kpiQuery) stock(rep *port.KPIReport) error {
	if err := k.session().Model(&couponModel{}).Where("removed_at >= ? AND removed_at < ?", k.f.From, k.f.To).Count(&rep.CouponsRemoved).Error; err != nil {
		return err
	}
	return k.session().Model(&couponModel{}).
		Where("status = ? AND expires_at > ? AND expires_at <= ?", string(domain.CouponAvailable), k.now, k.now.Add(domain.ExpiringSoonWindow)).
		Count(&rep.CouponsExpiring).Error
}

func (k *kpiQuery) notifications(rep *port.KPIReport) error {
	for status, dst := range map[domain.NotificationStatus]*int64{domain.NotifSent: &rep.NotifSent, domain.NotifFailed: &rep.NotifFailed} {
		if err := k.session().Model(&notificationModel{}).Scopes(k.inWindow("created_at")).Where("status = ?", string(status)).Count(dst).Error; err != nil {
			return err
		}
	}
	var withDevice int64
	if err := k.session().Model(&deviceModel{}).Distinct("user_id").Count(&withDevice).Error; err != nil {
		return err
	}
	rep.PushOptInRate = ratio(withDevice, rep.TotalUsers)
	return nil
}

func (k *kpiQuery) fraud(rep *port.KPIReport) error {
	if err := k.session().Model(&flagModel{}).Scopes(k.inWindow("created_at")).Count(&rep.FlagsRaised).Error; err != nil {
		return err
	}
	return k.session().Model(&flagModel{}).Where("reviewed_at >= ? AND reviewed_at < ?", k.f.From, k.f.To).Count(&rep.FlagsCleared).Error
}
