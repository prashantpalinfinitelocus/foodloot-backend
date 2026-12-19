package app

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"time"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// AlertGroup is the Overview section an item sits in: the to-do list is Urgent, Keep an eye on, then Done today.
type AlertGroup string

const (
	GroupUrgent AlertGroup = "urgent"
	GroupWatch  AlertGroup = "watch"
	GroupDone   AlertGroup = "done"
)

func (g AlertGroup) rank() int {
	switch g {
	case GroupUrgent:
		return 0
	case GroupWatch:
		return 1
	}
	return 2
}

// Severity is the older three-level scale, kept on every alert so existing clients keep working; Group is the new one.
type Severity string

const (
	SevInfo     Severity = "info"
	SevWarning  Severity = "warning"
	SevCritical Severity = "critical"
)

func (g AlertGroup) severity() Severity {
	switch g {
	case GroupUrgent:
		return SevCritical
	case GroupWatch:
		return SevWarning
	}
	return SevInfo
}

// AlertAction is the button on an Overview item. Target is a route hint for the admin UI (for example
// "rewards/<id>/vouchers"), not an API path.
type AlertAction struct {
	Label  string
	Target string
}

type Alert struct {
	Group    AlertGroup
	Severity Severity
	Kind     string
	Title    string
	Detail   string
	Message  string // Title, kept for older clients
	Ref      string // the reward, batch or feed the item is about
	Action   AlertAction
}

func newAlert(g AlertGroup, kind, title, detail, ref string, action AlertAction) Alert {
	return Alert{Group: g, Severity: g.severity(), Kind: kind, Title: title, Detail: detail, Message: title, Ref: ref, Action: action}
}

// AlertRule raises zero or more Overview items. Adding a to-do kind means adding one rule to DefaultAlertRules; the
// dashboard service and the rest of the rules never change.
type AlertRule interface {
	Kind() string
	Evaluate(ctx context.Context, in *AlertInput) ([]Alert, error)
}

// AlertInput is what rules read. Shared lookups load once per evaluation, however many rules want them.
type AlertInput struct {
	Repos port.Repositories
	Now   time.Time

	stock     []port.StockRow
	stockDone bool
	rewards   map[string]domain.Reward
	partners  map[string]string
}

func (in *AlertInput) Stock(ctx context.Context) ([]port.StockRow, error) {
	if !in.stockDone {
		rows, err := in.Repos.Coupons.StockRows(ctx, in.Now)
		if err != nil {
			return nil, err
		}
		in.stock, in.stockDone = rows, true
	}
	return in.stock, nil
}

// Rewards maps every reward by ID.
func (in *AlertInput) Rewards(ctx context.Context) (map[string]domain.Reward, error) {
	if in.rewards == nil {
		list, err := in.Repos.Rewards.List(ctx, port.RewardFilter{})
		if err != nil {
			return nil, err
		}
		in.rewards = make(map[string]domain.Reward, len(list))
		for _, r := range list {
			in.rewards[r.ID] = r
		}
	}
	return in.rewards, nil
}

// PartnerName is the brand name, or the ID if it cannot be found.
func (in *AlertInput) PartnerName(ctx context.Context, id string) string {
	if in.partners == nil {
		in.partners = map[string]string{}
		if list, err := in.Repos.Partners.List(ctx, false); err == nil {
			for _, p := range list {
				in.partners[p.ID] = p.Name
			}
		}
	}
	if n, ok := in.partners[id]; ok {
		return n
	}
	return id
}

// Thresholds that turn a to-do into an urgent one.
const (
	stockRunwayDays     = 7 // warn when stock covers fewer days than this at the current claim rate
	stockUrgentDays     = 3
	endsSoonWindow      = 14 * 24 * time.Hour
	endsUrgentWindow    = 3 * 24 * time.Hour
	failedUploadWindow  = 7 * 24 * time.Hour
	feedWatchAfter      = 3 * time.Hour // the job runs hourly, so a few missed runs is already odd
	feedUrgentAfter     = 24 * time.Hour
	alertBatchLookback  = 50
	vouchersTargetFmt   = "rewards/%s/vouchers"
	rewardEditTargetFmt = "rewards/%s/edit"
)

// DefaultAlertRules is the PRD section 14 Overview list, plus open fraud flags.
func DefaultAlertRules() []AlertRule {
	return []AlertRule{
		soldOutRule{}, stockRunningOutRule{}, lowStockRule{}, expiringSoonRule{}, failedUploadRule{},
		rewardDetailsRule{}, rewardEndsSoonRule{}, feedStaleRule{}, doneTodayRule{},
	}
}

// Alerts is the Overview to-do list: Urgent first, then Keep an eye on, then Done today. A rule that errors is logged
// and skipped, so one broken check never blanks the whole list.
func (s *DashboardService) Alerts(ctx context.Context, a Actor) ([]Alert, error) {
	if err := a.Require(domain.PermViewDashboard); err != nil {
		return nil, err
	}
	in := &AlertInput{Repos: s.store.Repos(), Now: s.clock.Now()}
	var out []Alert
	for _, rule := range s.rules {
		found, err := rule.Evaluate(ctx, in)
		if err != nil {
			slog.ErrorContext(ctx, "alert rule failed", "rule", rule.Kind(), "error", err)
			continue
		}
		out = append(out, found...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Group.rank() < out[j].Group.rank() })
	return out, nil
}

// liveRewards are the rewards worth alerting about: switched on and not yet over.
func liveRewards(rewards map[string]domain.Reward, now time.Time) map[string]domain.Reward {
	out := map[string]domain.Reward{}
	for id, r := range rewards {
		if r.Status == domain.RewardActive && r.EndsAt.After(now) {
			out[id] = r
		}
	}
	return out
}

type soldOutRule struct{}

func (soldOutRule) Kind() string { return "sold_out" }
func (soldOutRule) Evaluate(ctx context.Context, in *AlertInput) ([]Alert, error) {
	rows, err := in.Stock(ctx)
	if err != nil {
		return nil, err
	}
	rewards, err := in.Rewards(ctx)
	if err != nil {
		return nil, err
	}
	live := liveRewards(rewards, in.Now)
	var out []Alert
	for _, row := range rows {
		if _, ok := live[row.RewardID]; ok && row.Available == 0 {
			out = append(out, newAlert(GroupUrgent, "sold_out", fmt.Sprintf("%s (%s) is sold out", row.RewardName, row.PartnerName),
				"Users see it as sold out until more vouchers are added.", row.RewardID,
				AlertAction{"Add vouchers", fmt.Sprintf(vouchersTargetFmt, row.RewardID)}))
		}
	}
	return out, nil
}

type stockRunningOutRule struct{}

func (stockRunningOutRule) Kind() string { return "stock_running_out" }
func (stockRunningOutRule) Evaluate(ctx context.Context, in *AlertInput) ([]Alert, error) {
	rows, err := in.Stock(ctx)
	if err != nil {
		return nil, err
	}
	rewards, err := in.Rewards(ctx)
	if err != nil {
		return nil, err
	}
	live := liveRewards(rewards, in.Now)
	var out []Alert
	for _, row := range rows {
		if _, ok := live[row.RewardID]; !ok || row.Available == 0 || row.AvgDailyUse <= 0 {
			continue
		}
		days := float64(row.Available) / row.AvgDailyUse
		if days >= stockRunwayDays {
			continue
		}
		n := max(int(math.Ceil(days)), 1)
		group := GroupWatch
		if days < stockUrgentDays {
			group = GroupUrgent
		}
		out = append(out, newAlert(group, "stock_running_out", fmt.Sprintf("%s (%s) runs out in %s", row.RewardName, row.PartnerName, plural(n, "day")),
			fmt.Sprintf("%d left, about %.1f claimed a day.", row.Available, row.AvgDailyUse), row.RewardID,
			AlertAction{"Add vouchers", fmt.Sprintf(vouchersTargetFmt, row.RewardID)}))
	}
	return out, nil
}

// lowStockRule is the admin's own per-reward threshold, for rewards with no claim history yet to project from.
type lowStockRule struct{}

func (lowStockRule) Kind() string { return "low_stock" }
func (lowStockRule) Evaluate(ctx context.Context, in *AlertInput) ([]Alert, error) {
	rows, err := in.Stock(ctx)
	if err != nil {
		return nil, err
	}
	rewards, err := in.Rewards(ctx)
	if err != nil {
		return nil, err
	}
	live := liveRewards(rewards, in.Now)
	var out []Alert
	for _, row := range rows {
		_, ok := live[row.RewardID]
		running := row.AvgDailyUse > 0 && float64(row.Available)/row.AvgDailyUse < stockRunwayDays
		if ok && row.Available > 0 && row.Available <= row.LowStockLevel && !running {
			out = append(out, newAlert(GroupWatch, "low_stock", fmt.Sprintf("%s (%s) has %d vouchers left", row.RewardName, row.PartnerName, row.Available),
				fmt.Sprintf("At or below the low-stock level of %d.", row.LowStockLevel), row.RewardID,
				AlertAction{"Add vouchers", fmt.Sprintf(vouchersTargetFmt, row.RewardID)}))
		}
	}
	return out, nil
}

type expiringSoonRule struct{}

func (expiringSoonRule) Kind() string { return "expiring_soon" }
func (expiringSoonRule) Evaluate(ctx context.Context, in *AlertInput) ([]Alert, error) {
	rows, err := in.Stock(ctx)
	if err != nil {
		return nil, err
	}
	var out []Alert
	for _, row := range rows {
		if row.ExpiringSoon > 0 {
			out = append(out, newAlert(GroupWatch, "expiring_soon", fmt.Sprintf("%s %s %s within 14 days", plural(row.ExpiringSoon, "voucher"), row.RewardName, verbFor(row.ExpiringSoon, "expires", "expire")),
				fmt.Sprintf("%s, unclaimed.", row.PartnerName), row.RewardID, AlertAction{"View vouchers", fmt.Sprintf(vouchersTargetFmt, row.RewardID)}))
		}
	}
	return out, nil
}

// failedUploadRule flags files whose rows failed the checks and have not been fixed: nothing usable (urgent), or some
// rows skipped (keep an eye on).
type failedUploadRule struct{}

func (failedUploadRule) Kind() string { return "failed_upload" }
func (failedUploadRule) Evaluate(ctx context.Context, in *AlertInput) ([]Alert, error) {
	batches, _, err := in.Repos.Batches.List(ctx, "", port.Page{Limit: alertBatchLookback})
	if err != nil {
		return nil, err
	}
	var out []Alert
	for _, b := range batches {
		if b.Status != domain.BatchStaged || b.ErrorRows == 0 || in.Now.Sub(b.CreatedAt) >= failedUploadWindow {
			continue
		}
		group, detail := GroupWatch, fmt.Sprintf("%d of %s %s skipped.", b.ErrorRows, plural(b.TotalRows, "row"), verbFor(b.ErrorRows, "was", "were"))
		if b.ValidRows == 0 {
			group, detail = GroupUrgent, "No row passed, so nothing can be published."
		}
		if len(b.Errors) > 0 {
			detail += " First problem: row " + fmt.Sprint(b.Errors[0].Row) + ", " + b.Errors[0].Reason + "."
		}
		out = append(out, newAlert(group, "failed_upload", fmt.Sprintf("Voucher file %s failed checks", b.FileName), detail, b.ID,
			AlertAction{"Fix and upload", "coupon-batches/" + b.ID}))
	}
	return out, nil
}

type rewardDetailsRule struct{}

func (rewardDetailsRule) Kind() string { return "reward_needs_details" }
func (rewardDetailsRule) Evaluate(ctx context.Context, in *AlertInput) ([]Alert, error) {
	rewards, err := in.Rewards(ctx)
	if err != nil {
		return nil, err
	}
	var out []Alert
	for _, r := range sortedRewards(rewards) {
		if missing := r.MissingDetails(); len(missing) > 0 && r.EndsAt.After(in.Now) {
			out = append(out, newAlert(GroupWatch, "reward_needs_details", fmt.Sprintf("%s (%s) is waiting for details", r.Name, in.PartnerName(ctx, r.PartnerID)),
				"Missing: "+joinWords(missing)+".", r.ID, AlertAction{"Finish details", fmt.Sprintf(rewardEditTargetFmt, r.ID)}))
		}
	}
	return out, nil
}

type rewardEndsSoonRule struct{}

func (rewardEndsSoonRule) Kind() string { return "reward_ends_soon" }
func (rewardEndsSoonRule) Evaluate(ctx context.Context, in *AlertInput) ([]Alert, error) {
	rewards, err := in.Rewards(ctx)
	if err != nil {
		return nil, err
	}
	var out []Alert
	for _, r := range sortedRewards(liveRewards(rewards, in.Now)) {
		left := r.EndsAt.Sub(in.Now)
		if left > endsSoonWindow {
			continue
		}
		group := GroupWatch
		if left <= endsUrgentWindow {
			group = GroupUrgent
		}
		days := max(int(math.Ceil(left.Hours()/24)), 1)
		out = append(out, newAlert(group, "reward_ends_soon", fmt.Sprintf("%s (%s) ends in %s", r.Name, in.PartnerName(ctx, r.PartnerID), plural(days, "day")),
			"Users stop seeing it on "+domain.ISTDay(r.EndsAt)+".", r.ID, AlertAction{"Edit dates", fmt.Sprintf(rewardEditTargetFmt, r.ID)}))
	}
	return out, nil
}

type feedStaleRule struct{}

func (feedStaleRule) Kind() string { return "feed_not_synced" }
func (feedStaleRule) Evaluate(ctx context.Context, in *AlertInput) ([]Alert, error) {
	feeds, err := in.Repos.Feeds.List(ctx, true)
	if err != nil {
		return nil, err
	}
	var out []Alert
	for _, f := range feeds {
		age := f.SyncAge(in.Now)
		if age < feedWatchAfter {
			continue
		}
		group := GroupWatch
		if age >= feedUrgentAfter {
			group = GroupUrgent
		}
		detail := "Existing stock stays live."
		if f.LastError != "" {
			detail = "Last error: " + f.LastError
		}
		out = append(out, newAlert(group, "feed_not_synced", fmt.Sprintf("%s API link hasn't synced for %d h", in.PartnerName(ctx, f.PartnerID), int(age.Hours())),
			detail, f.ID, AlertAction{"Check link", "voucher-feeds/" + f.ID}))
	}
	return out, nil
}

// doneTodayRule is the Done today section: uploads published today and feeds that delivered vouchers today.
type doneTodayRule struct{}

func (doneTodayRule) Kind() string { return "done_today" }
func (doneTodayRule) Evaluate(ctx context.Context, in *AlertInput) ([]Alert, error) {
	start := domain.StartOfISTDay(in.Now)
	batches, _, err := in.Repos.Batches.List(ctx, "", port.Page{Limit: alertBatchLookback})
	if err != nil {
		return nil, err
	}
	var out []Alert
	for _, b := range batches {
		if b.Status == domain.BatchPublished && b.PublishedAt != nil && !b.PublishedAt.Before(start) && b.Source == domain.SourceFile {
			out = append(out, newAlert(GroupDone, "upload_published", fmt.Sprintf("%s published", b.FileName),
				fmt.Sprintf("%s went live.", plural(b.ValidRows, "voucher")), b.ID, AlertAction{"View upload", "coupon-batches/" + b.ID}))
		}
	}
	feeds, err := in.Repos.Feeds.List(ctx, true)
	if err != nil {
		return nil, err
	}
	for _, f := range feeds {
		if f.LastSyncedAt != nil && !f.LastSyncedAt.Before(start) && f.LastNew > 0 {
			out = append(out, newAlert(GroupDone, "feed_synced", fmt.Sprintf("%s API link synced", in.PartnerName(ctx, f.PartnerID)),
				fmt.Sprintf("%s added.", plural(f.LastNew, "new voucher")), f.ID, AlertAction{"View link", "voucher-feeds/" + f.ID}))
		}
	}
	return out, nil
}

func sortedRewards(m map[string]domain.Reward) []domain.Reward {
	out := make([]domain.Reward, 0, len(m))
	for _, r := range m {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out
}

func plural(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// verbFor picks the singular or plural verb form for a count, so "1 voucher expires" and "3 vouchers expire".
func verbFor(n int, singular, pluralForm string) string {
	if n == 1 {
		return singular
	}
	return pluralForm
}

func joinWords(w []string) string {
	switch len(w) {
	case 0:
		return ""
	case 1:
		return w[0]
	}
	return w[0] + " and " + w[1]
}
