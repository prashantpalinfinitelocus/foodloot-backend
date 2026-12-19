package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// 14 Dec 2026, 11:00 IST: outside quiet hours.
var pushNow = time.Date(2026, 12, 14, 11, 0, 0, 0, domain.IST)

func dayAgo(n int) string { return domain.ISTDay(pushNow.AddDate(0, 0, -n)) }

func signals(mod func(*domain.PushSignals)) domain.PushSignals {
	s := domain.PushSignals{UserID: "u1", LastActiveAt: pushNow.Add(-3 * time.Hour), ClaimedTiers: map[domain.Tier]int{}}
	if mod != nil {
		mod(&s)
	}
	return s
}

func due(t pushTrigger, s domain.PushSignals) []pushCandidate {
	return t.Due(pushInput{sig: s, now: pushNow, campaign: domain.CampaignWindow{End: time.Date(2027, 12, 31, 23, 59, 59, 0, domain.IST)}})
}

func TestTierUnlockedRemindsTwicePerTierAndStopsWhenTheUserReturns(t *testing.T) {
	tr := tierUnlockedTrigger{}
	away := func(s *domain.PushSignals) { s.Balance = 120 } // reached Bite, never claimed

	got := due(tr, signals(away))
	require.Len(t, got, 1)
	assert.Equal(t, "bite", got[0].ref, "the highest tier reached and unclaimed")

	assert.Empty(t, due(tr, signals(func(s *domain.PushSignals) { away(s); s.LastActiveAt = pushNow.Add(-time.Hour) })), "still in the claim journey")
	assert.Empty(t, due(tr, signals(func(s *domain.PushSignals) {
		away(s)
		s.ClaimedTiers[domain.TierBite] = 1
		s.ClaimedTiers[domain.TierTreat] = 1
	})), "already claimed")

	first := domain.PushSend{Step: domain.StepTierUnlocked, Ref: "bite", At: pushNow.Add(-2 * time.Hour)}
	assert.Empty(t, due(tr, signals(func(s *domain.PushSignals) { away(s); s.Sent = []domain.PushSend{first} })), "second reminder waits 24 hours")
	first.At = pushNow.Add(-25 * time.Hour)
	assert.Len(t, due(tr, signals(func(s *domain.PushSignals) {
		away(s)
		s.LastActiveAt = first.At.Add(-time.Hour)
		s.Sent = []domain.PushSend{first}
	})), 1, "second reminder after 24 hours of silence")
	assert.Empty(t, due(tr, signals(func(s *domain.PushSignals) {
		away(s)
		s.LastActiveAt = first.At.Add(time.Hour) // came back after the first reminder
		s.Sent = []domain.PushSend{first}
	})), "no second reminder once they came back")
	assert.Empty(t, due(tr, signals(func(s *domain.PushSignals) {
		away(s)
		s.Sent = []domain.PushSend{first, {Step: domain.StepTierUnlocked, Ref: "bite", At: first.At.Add(time.Hour)}}
	})), "at most two per tier")
}

func TestDailyResetNeedsTheDailyCodeYesterdayAndNoneToday(t *testing.T) {
	tr := dailyResetTrigger{}
	full := func(s *domain.PushSignals) { s.CodeDays = []string{dayAgo(1)} } // the daily limit is one code
	assert.Len(t, due(tr, signals(full)), 1)
	assert.Empty(t, due(tr, signals(func(s *domain.PushSignals) { s.CodeDays = []string{dayAgo(2)} })), "no code yesterday")
	assert.Empty(t, due(tr, signals(func(s *domain.PushSignals) { s.CodeDays = []string{dayAgo(0), dayAgo(1)} })), "suppressed: a code is already in today")
	assert.Empty(t, due(tr, signals(func(s *domain.PushSignals) {
		full(s)
		s.Sent = []domain.PushSend{{Step: domain.StepDailyReset, At: pushNow.AddDate(0, 0, -2)}}
	})), "active users hear from this step at most every third day")
}

func TestGoneQuietFiresOnceAfterAnUnbrokenRun(t *testing.T) {
	tr := goneQuietTrigger{}
	run := func(s *domain.PushSignals) { s.CodeDays = []string{dayAgo(2), dayAgo(3), dayAgo(4)} }
	got := due(tr, signals(run))
	require.Len(t, got, 1)
	assert.Equal(t, dayAgo(2), got[0].ref)
	assert.Empty(t, due(tr, signals(func(s *domain.PushSignals) { s.CodeDays = []string{dayAgo(1), dayAgo(2), dayAgo(3)} })), "not yet 48 hours quiet")
	assert.Empty(t, due(tr, signals(func(s *domain.PushSignals) { s.CodeDays = []string{dayAgo(2), dayAgo(4)} })), "the run is broken")
	assert.Empty(t, due(tr, signals(func(s *domain.PushSignals) {
		run(s)
		s.Sent = []domain.PushSend{{Step: domain.StepGoneQuiet, Ref: dayAgo(2), At: pushNow}}
	})), "once per run")
}

func TestDormantNudgesAtSevenAndFourteenDays(t *testing.T) {
	tr := dormantTrigger{}
	at := func(days int) func(*domain.PushSignals) {
		return func(s *domain.PushSignals) { s.LastActiveAt = pushNow.AddDate(0, 0, -days) }
	}
	assert.Empty(t, due(tr, signals(at(6))))
	first := due(tr, signals(at(7)))
	require.Len(t, first, 1)
	assert.Equal(t, dayAgo(7)+":7", first[0].ref)
	second := due(tr, signals(at(15)))
	require.Len(t, second, 1)
	assert.Equal(t, dayAgo(15)+":14", second[0].ref)
	assert.Empty(t, due(tr, signals(func(s *domain.PushSignals) {
		at(7)(s)
		s.Sent = []domain.PushSend{{Step: domain.StepDormant, Ref: first[0].ref, At: pushNow}}
	})), "each nudge once per stretch of absence")
}

func TestRewardWaitingOnceADayAfterTheClaim(t *testing.T) {
	tr := rewardWaitingTrigger{}
	claims := func(s *domain.PushSignals) {
		s.Claims = []domain.ClaimedAt{{ID: "new", At: pushNow.Add(-2 * time.Hour)}, {ID: "old", At: pushNow.Add(-30 * time.Hour)}}
	}
	got := due(tr, signals(claims))
	require.Len(t, got, 1)
	assert.Equal(t, "old", got[0].ref, "the claim that is a day old, not the fresh one")
	assert.Empty(t, due(tr, signals(func(s *domain.PushSignals) {
		claims(s)
		s.Sent = []domain.PushSend{{Step: domain.StepRewardWaiting, Ref: "old", At: pushNow}}
	})))
}

func TestCampaignEndingNeedsALiveVoucherAndAWeekToGo(t *testing.T) {
	tr := campaignEndTrigger{}
	in := func(end time.Time, vouchers int) []pushCandidate {
		return tr.Due(pushInput{sig: signals(func(s *domain.PushSignals) { s.LiveVouchers = vouchers }), now: pushNow, campaign: domain.CampaignWindow{End: end}})
	}
	assert.Len(t, in(pushNow.AddDate(0, 0, 6), 2), 1)
	assert.Empty(t, in(pushNow.AddDate(0, 0, 8), 2), "more than a week away")
	assert.Empty(t, in(pushNow.AddDate(0, 0, 6), 0), "nothing left to use")
	assert.Empty(t, in(pushNow.AddDate(0, 0, -1), 2), "already over")
}

func TestGuardCapsAndPriority(t *testing.T) {
	g := pushGuard{quiet: domain.DefaultQuietHours}
	all := []pushCandidate{{domain.StepDormant, "d"}, {domain.StepGoneQuiet, "g"}, {domain.StepTierUnlocked, "bite"}, {domain.StepCampaignEnd, "end"}}

	got := g.allow(all, signals(nil), pushNow)
	require.Len(t, got, 2, "no more than 2 a day across the steps")
	assert.Equal(t, []domain.PushStep{domain.StepCampaignEnd, domain.StepTierUnlocked}, []domain.PushStep{got[0].step, got[1].step}, "priority order")

	assert.Empty(t, g.allow(all, signals(nil), time.Date(2026, 12, 14, 22, 0, 0, 0, domain.IST)), "quiet hours")
	assert.Empty(t, g.allow(all, signals(nil), time.Date(2026, 12, 14, 7, 0, 0, 0, domain.IST)), "quiet hours, morning side")

	one := signals(func(s *domain.PushSignals) {
		s.Sent = []domain.PushSend{{Step: domain.StepGoneQuiet, At: pushNow.Add(-time.Hour)}}
	})
	assert.Len(t, g.allow(all, one, pushNow), 1, "one already sent today leaves room for one")

	lifetime := signals(func(s *domain.PushSignals) {
		for i := 0; i < domain.MaxPushesLifetime; i++ {
			s.Sent = append(s.Sent, domain.PushSend{Step: domain.PushStep(fmt.Sprint("x", i)), At: pushNow.AddDate(0, 0, -10)})
		}
	})
	assert.Empty(t, g.allow(all, lifetime, pushNow), "50 pushes across the programme is the ceiling")
}

func TestGuardWeeklyCapResetsOnSiteActivity(t *testing.T) {
	g := pushGuard{quiet: domain.DefaultQuietHours}
	twoThisWeek := []domain.PushSend{
		{Step: domain.StepDailyReset, At: pushNow.AddDate(0, 0, -5)},
		{Step: domain.StepDailyReset, At: pushNow.AddDate(0, 0, -4)},
	}
	cand := []pushCandidate{{domain.StepDailyReset, "today"}}
	capped := signals(func(s *domain.PushSignals) { s.LastActiveAt = pushNow.AddDate(0, 0, -6); s.Sent = twoThisWeek })
	assert.Empty(t, g.allow(cand, capped, pushNow), "two in the last 7 days")
	active := signals(func(s *domain.PushSignals) { s.LastActiveAt = pushNow.AddDate(0, 0, -1); s.Sent = twoThisWeek })
	assert.Len(t, g.allow(cand, active, pushNow), 1, "site activity since then resets the week")
}

func TestQuietHoursWrapMidnight(t *testing.T) {
	q := domain.DefaultQuietHours
	at := func(h int) time.Time { return time.Date(2026, 12, 14, h, 30, 0, 0, domain.IST) }
	assert.True(t, q.Active(at(21)))
	assert.True(t, q.Active(at(2)))
	assert.True(t, q.Active(at(8)))
	assert.False(t, q.Active(at(9)))
	assert.False(t, q.Active(at(20)))
}

func TestEveryRuleHasCopyAndTheLadderIsOrdered(t *testing.T) {
	seen := map[int]bool{}
	triggers := pushTriggers()
	for _, r := range domain.PushLadder {
		require.NotEmpty(t, r.Variants, r.Step)
		assert.NotEmpty(t, r.Screen, r.Step)
		assert.Contains(t, triggers, r.Step, "every rule has a trigger")
		assert.False(t, seen[r.Priority], "priorities are unique: %s", r.Step)
		seen[r.Priority] = true
	}
	assert.Len(t, triggers, len(domain.PushLadder))
	rule, _ := domain.PushRuleFor(domain.StepDailyReset)
	assert.Equal(t, "You're good to go", rule.Copy(0).Title, "week 1 wording")
	assert.Equal(t, "Fresh day, fresh code", rule.Copy(1).Title, "week 2 wording")
	assert.Equal(t, "Fresh day, fresh code", rule.Copy(5).Title, "later pushes keep the last wording")
}
