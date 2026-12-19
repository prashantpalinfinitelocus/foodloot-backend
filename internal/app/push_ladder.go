package app

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// pushCandidate is a step that is due for a user. Ref names what it is about, so the same thing is never sent twice.
type pushCandidate struct {
	step domain.PushStep
	ref  string
}

// pushInput is what a trigger sees.
type pushInput struct {
	sig      domain.PushSignals
	now      time.Time
	campaign domain.CampaignWindow
}

// pushTrigger decides when one step is due. Adding a step to the ladder is one new trigger, one registration in
// pushTriggers and one rule in domain.PushLadder; the guardrails and the scheduler never change.
type pushTrigger interface {
	Step() domain.PushStep
	Due(in pushInput) []pushCandidate
}

func pushTriggers() map[domain.PushStep]pushTrigger {
	all := []pushTrigger{tierUnlockedTrigger{}, dailyResetTrigger{}, rewardWaitingTrigger{}, goneQuietTrigger{}, dormantTrigger{}, campaignEndTrigger{}}
	out := make(map[domain.PushStep]pushTrigger, len(all))
	for _, t := range all {
		out[t.Step()] = t
	}
	return out
}

// ---- triggers ---------------------------------------------------------------------------------------------

// tierUnlockedTrigger: the highest tier the balance has reached, never claimed from, after the user has been away a
// while; once more 24 hours later if they are still away. At most two per tier.
type tierUnlockedTrigger struct{}

func (tierUnlockedTrigger) Step() domain.PushStep { return domain.StepTierUnlocked }

func (tierUnlockedTrigger) Due(in pushInput) []pushCandidate {
	var tier domain.Tier
	for _, t := range domain.Tiers {
		if in.sig.Balance >= domain.TierUnlockPoints[t] && in.sig.ClaimedTiers[t] == 0 {
			tier = t
		}
	}
	if tier == "" || in.now.Sub(in.sig.LastActiveAt) < domain.TierReminderAfter {
		return nil
	}
	sent, last := 0, time.Time{}
	for _, s := range in.sig.Sent {
		if s.Step == domain.StepTierUnlocked && s.Ref == string(tier) {
			sent++
			if s.At.After(last) {
				last = s.At
			}
		}
	}
	switch {
	case sent >= 2:
		return nil
	case sent == 1 && (in.now.Sub(last) < domain.TierReminderRepeat || in.sig.LastActiveAt.After(last)):
		return nil // too soon, or the user came back after the first reminder
	}
	return []pushCandidate{{domain.StepTierUnlocked, string(tier)}}
}

// dailyResetTrigger: two codes yesterday and none today, once the day is open for pushes.
type dailyResetTrigger struct{}

func (dailyResetTrigger) Step() domain.PushStep { return domain.StepDailyReset }

func (dailyResetTrigger) Due(in pushInput) []pushCandidate {
	today, yesterday := domain.ISTDay(in.now), domain.ISTDay(in.now.AddDate(0, 0, -1))
	yCodes := 0
	for _, d := range in.sig.CodeDays {
		switch d {
		case today:
			return nil // already entered a code today: suppressed
		case yesterday:
			yCodes++
		}
	}
	if yCodes < domain.DailyValidCodeLimit {
		return nil
	}
	for _, s := range in.sig.Sent {
		if s.Step == domain.StepDailyReset && in.now.Sub(s.At) < domain.DailyResetGap {
			return nil // active users hear from this step at most every third day
		}
	}
	return []pushCandidate{{domain.StepDailyReset, today}}
}

// rewardWaitingTrigger: a reward claimed a day ago, once per claim.
type rewardWaitingTrigger struct{}

func (rewardWaitingTrigger) Step() domain.PushStep { return domain.StepRewardWaiting }

func (rewardWaitingTrigger) Due(in pushInput) []pushCandidate {
	done := map[string]bool{}
	for _, s := range in.sig.Sent {
		if s.Step == domain.StepRewardWaiting {
			done[s.Ref] = true
		}
	}
	for _, c := range in.sig.Claims { // newest first: remind about the latest one
		age := in.now.Sub(c.At)
		if age >= domain.RewardWaitingAfter && age <= domain.RewardWaitingUntil && !done[c.ID] {
			return []pushCandidate{{domain.StepRewardWaiting, c.ID}}
		}
	}
	return nil
}

// goneQuietTrigger: codes on several days in a row, then 48 hours with none; once per unbroken run.
type goneQuietTrigger struct{}

func (goneQuietTrigger) Step() domain.PushStep { return domain.StepGoneQuiet }

func (goneQuietTrigger) Due(in pushInput) []pushCandidate {
	if len(in.sig.CodeDays) == 0 {
		return nil
	}
	last, run, prev := in.sig.CodeDays[0], 1, in.sig.CodeDays[0]
	for _, day := range in.sig.CodeDays[1:] {
		if day == prev { // a second code on the same day
			continue
		}
		if !dayBefore(day, prev) {
			break
		}
		run++
		prev = day
	}
	lastAt, err := time.ParseInLocation("2006-01-02", last, domain.IST)
	if err != nil || run < domain.GoneQuietMinStreak || in.now.Sub(lastAt) < domain.GoneQuietAfter {
		return nil
	}
	for _, s := range in.sig.Sent {
		if s.Step == domain.StepGoneQuiet && s.Ref == last {
			return nil
		}
	}
	return []pushCandidate{{domain.StepGoneQuiet, last}}
}

func dayBefore(earlier, later string) bool {
	l, err := time.ParseInLocation("2006-01-02", later, domain.IST)
	return err == nil && l.AddDate(0, 0, -1).Format("2006-01-02") == earlier
}

// dormantTrigger: no activity for 7 days, then for 14; each once per stretch of absence.
type dormantTrigger struct{}

func (dormantTrigger) Step() domain.PushStep { return domain.StepDormant }

func (dormantTrigger) Due(in pushInput) []pushCandidate {
	away := in.now.Sub(in.sig.LastActiveAt)
	stretch := domain.ISTDay(in.sig.LastActiveAt)
	var nudge string
	switch {
	case away >= domain.DormantSecondAfter:
		nudge = "14"
	case away >= domain.DormantFirstAfter:
		nudge = "7"
	default:
		return nil
	}
	ref := stretch + ":" + nudge
	for _, s := range in.sig.Sent {
		if s.Step == domain.StepDormant && s.Ref == ref {
			return nil
		}
	}
	return []pushCandidate{{domain.StepDormant, ref}}
}

// campaignEndTrigger: a week before the close, for users who still hold unexpired vouchers.
type campaignEndTrigger struct{}

func (campaignEndTrigger) Step() domain.PushStep { return domain.StepCampaignEnd }

func (campaignEndTrigger) Due(in pushInput) []pushCandidate {
	if in.campaign.End.IsZero() || in.sig.LiveVouchers == 0 || in.campaign.Over(in.now) ||
		in.campaign.End.Sub(in.now) > domain.CampaignEndingWarning {
		return nil
	}
	return []pushCandidate{{domain.StepCampaignEnd, "end"}}
}

// ---- guardrails -------------------------------------------------------------------------------------------

// pushGuard applies the ladder's rules to what is due: opt-in is implied by the audience, so it checks quiet hours,
// the per-step daily / weekly / lifetime caps, the programme-wide caps and the priority order. What does not fit
// today is dropped, not queued (ladder sheet, "Priority order").
type pushGuard struct {
	quiet domain.QuietHours
}

func (g pushGuard) allow(due []pushCandidate, sig domain.PushSignals, now time.Time) []pushCandidate {
	if len(due) == 0 || g.quiet.Active(now) || len(sig.Sent) >= domain.MaxPushesLifetime {
		return nil
	}
	today := domain.ISTDay(now)
	sentToday := 0
	for _, s := range sig.Sent {
		if domain.ISTDay(s.At) == today {
			sentToday++
		}
	}
	room := domain.MaxPushesPerDay - sentToday
	if room <= 0 {
		return nil
	}
	weekStart := now.Add(-7 * 24 * time.Hour)
	if sig.LastActiveAt.After(weekStart) {
		weekStart = sig.LastActiveAt // weekly counts reset on site activity
	}
	type ranked struct {
		c    pushCandidate
		rule domain.PushRule
	}
	var ok []ranked
	for _, c := range due {
		rule, found := domain.PushRuleFor(c.step)
		if !found || !withinCaps(rule, sig, today, weekStart) {
			continue
		}
		ok = append(ok, ranked{c, rule})
	}
	sort.SliceStable(ok, func(i, j int) bool { return ok[i].rule.Priority < ok[j].rule.Priority })
	if lifetimeLeft := domain.MaxPushesLifetime - len(sig.Sent); room > lifetimeLeft {
		room = lifetimeLeft
	}
	out := make([]pushCandidate, 0, room)
	for _, r := range ok {
		if len(out) == room {
			break
		}
		out = append(out, r.c)
	}
	return out
}

func withinCaps(rule domain.PushRule, sig domain.PushSignals, today string, weekStart time.Time) bool {
	var day, week, life int
	for _, s := range sig.Sent {
		if s.Step != rule.Step {
			continue
		}
		life++
		if domain.ISTDay(s.At) == today {
			day++
		}
		if s.At.After(weekStart) {
			week++
		}
	}
	return (rule.DailyCap == 0 || day < rule.DailyCap) &&
		(rule.WeeklyCap == 0 || week < rule.WeeklyCap) &&
		(rule.LifetimeCap == 0 || life < rule.LifetimeCap)
}

// ---- scheduler --------------------------------------------------------------------------------------------

// PushLadderService runs the ladder: it walks the users who can receive a push, asks each step whether it is due,
// lets the guardrails thin the result and writes what is left to the outbox, which NotificationService delivers.
type PushLadderService struct {
	store    port.Store
	clock    port.Clock
	ids      port.IDGenerator
	triggers map[domain.PushStep]pushTrigger
	guard    pushGuard
	campaign domain.CampaignWindow
}

// PushLadderOption tunes a PushLadderService.
type PushLadderOption func(*PushLadderService)

func WithPushCampaign(c domain.CampaignWindow) PushLadderOption {
	return func(s *PushLadderService) { s.campaign = c }
}

func WithQuietHours(q domain.QuietHours) PushLadderOption {
	return func(s *PushLadderService) { s.guard.quiet = q }
}

func NewPushLadderService(store port.Store, clock port.Clock, ids port.IDGenerator, opts ...PushLadderOption) *PushLadderService {
	s := &PushLadderService{store: store, clock: clock, ids: ids, triggers: pushTriggers(), guard: pushGuard{quiet: domain.DefaultQuietHours}}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Run does one pass over every user with a device and returns how many pushes it queued. A failure on one user is
// logged and skipped; it never stops the rest.
func (s *PushLadderService) Run(ctx context.Context, batch int) int {
	now := s.clock.Now()
	if s.guard.quiet.Active(now) {
		return 0 // nothing can be sent now; the next pass after quiet hours finds the same users due
	}
	repos := s.store.Repos()
	queued, after := 0, ""
	for {
		ids, err := repos.PushSignals.Audience(ctx, after, batch)
		if err != nil {
			slog.ErrorContext(ctx, "push audience", "error", err)
			return queued
		}
		if len(ids) == 0 {
			return queued
		}
		after = ids[len(ids)-1]
		signals, err := repos.PushSignals.Signals(ctx, ids, now)
		if err != nil {
			slog.ErrorContext(ctx, "push signals", "error", err)
			return queued
		}
		for _, id := range ids {
			if sig, ok := signals[id]; ok {
				queued += s.queueFor(ctx, repos, *sig, now)
			}
		}
	}
}

func (s *PushLadderService) queueFor(ctx context.Context, repos port.Repositories, sig domain.PushSignals, now time.Time) int {
	in := pushInput{sig: sig, now: now, campaign: s.campaign}
	var due []pushCandidate
	for _, rule := range domain.PushLadder {
		if t, ok := s.triggers[rule.Step]; ok {
			due = append(due, t.Due(in)...)
		}
	}
	queued := 0
	for _, c := range s.guard.allow(due, sig, now) {
		rule, _ := domain.PushRuleFor(c.step)
		sentBefore := 0
		for _, p := range sig.Sent {
			if p.Step == c.step {
				sentBefore++
			}
		}
		copy := rule.Copy(sentBefore)
		n := &domain.Notification{
			ID: s.ids.NewID(), UserID: sig.UserID, Kind: rule.Kind(), Title: copy.Title, Body: copy.Body,
			Data: map[string]string{
				"screen": rule.Screen, "step": string(rule.Step), "utm_source": "push", "utm_medium": "notification",
				"utm_campaign": fmt.Sprint(rule.Number),
			},
			DedupeKey: fmt.Sprintf("push:%s:%s:%s", rule.Step, sig.UserID, c.ref), Status: domain.NotifPending, SendAfter: now, CreatedAt: now,
		}
		if err := repos.Notifications.Enqueue(ctx, n); err != nil {
			slog.WarnContext(ctx, "enqueue push", "user", sig.UserID, "step", rule.Step, "error", err)
			continue
		}
		queued++
	}
	return queued
}
