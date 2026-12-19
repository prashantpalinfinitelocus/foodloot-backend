package domain

import "time"

// PushStep is one rung of the notification ladder (PRD v8 section 13, "Food Loot - Push Notification Ladder").
type PushStep string

const (
	StepTierUnlocked  PushStep = "tier_unlocked"  // 1: a tier unlocked and still unclaimed
	StepDailyReset    PushStep = "daily_reset"    // 2: the daily code limit has reset
	StepRewardWaiting PushStep = "reward_waiting" // 3: a claimed reward is still unused
	StepGoneQuiet     PushStep = "gone_quiet"     // 4: a daily streak of codes has stopped
	StepDormant       PushStep = "dormant"        // 5: no activity for 7, then 14 days
	StepCampaignEnd   PushStep = "campaign_end"   // 6: the campaign is about to close
)

// Whole-programme guardrails (ladder sheet, "Lifetime guardrail").
const (
	MaxPushesPerDay   = 2  // across every step, per user, per IST day
	MaxPushesLifetime = 50 // across the programme, per user
	pushWeek          = 7 * 24 * time.Hour
)

// Timings of the triggers. The sheet marks several as "to confirm", so they live together here.
const (
	TierReminderAfter     = 2 * time.Hour  // quiet this long after leaving a claim journey
	TierReminderRepeat    = 24 * time.Hour // second reminder if still no activity
	DailyResetGap         = 3 * 24 * time.Hour
	GoneQuietAfter        = 48 * time.Hour
	GoneQuietMinStreak    = 3 // days in a row that count as "entered a code every day"
	DormantFirstAfter     = 7 * 24 * time.Hour
	DormantSecondAfter    = 14 * 24 * time.Hour
	RewardWaitingAfter    = 24 * time.Hour
	RewardWaitingUntil    = 7 * 24 * time.Hour // later than this the voucher is probably used or expired
	CampaignEndingWarning = 7 * 24 * time.Hour
)

// PushCopy is one wording of a step. A step's first push uses Variants[0] (week 1), later ones the next (week 2).
type PushCopy struct{ Title, Body string }

// PushRule is the declarative half of a step: its caps, priority, copy and where the push opens. Behaviour (when a
// step is due) lives in app.pushTrigger, so wording and limits change without touching it. A cap of 0 means none.
type PushRule struct {
	Step        PushStep
	Number      int // the step ID in utm_campaign (PRD section 13)
	Priority    int // 1 is sent first when more than MaxPushesPerDay are due
	DailyCap    int
	WeeklyCap   int
	LifetimeCap int
	Screen      string
	Variants    []PushCopy
}

// Kind is the outbox kind rows of this step are stored under.
func (r PushRule) Kind() NotificationKind { return NotificationKind("push_" + string(r.Step)) }

// Copy picks the wording for the nth push of the step (0 for the first).
func (r PushRule) Copy(sent int) PushCopy {
	if sent >= len(r.Variants) {
		sent = len(r.Variants) - 1
	}
	return r.Variants[sent]
}

// PushLadder is the ladder as the sheet and PRD define it, one rule per step. Meal-time and tier-approaching
// nudges are not here: their copy is still "TBD" in the sheet.
var PushLadder = []PushRule{
	{Step: StepCampaignEnd, Number: 6, Priority: 1, DailyCap: 1, LifetimeCap: 1, Screen: "wins",
		Variants: []PushCopy{{"The feast ends soon", "Food Loot wraps up soon. Use your rewards in My Wins."}}},
	{Step: StepTierUnlocked, Number: 1, Priority: 2, DailyCap: 1, WeeklyCap: 2, LifetimeCap: 8, Screen: "rewards",
		Variants: []PushCopy{
			{"You've got a lot to relish!", "Go grab it in Rewards, it's all yours."},
			{"Something good just landed", "Your next reward is ready to claim in Rewards."},
		}},
	{Step: StepRewardWaiting, Number: 3, Priority: 3, DailyCap: 1, WeeklyCap: 2, LifetimeCap: 10, Screen: "wins",
		Variants: []PushCopy{
			{"Your reward is still on the menu!", "Head to My wins to use it."},
			{"Your reward is saved for you", "Find it in My wins whenever you're ready."},
		}},
	{Step: StepDailyReset, Number: 2, Priority: 4, DailyCap: 1, WeeklyCap: 2, LifetimeCap: 16, Screen: "code",
		Variants: []PushCopy{
			{"You're good to go", "Enter your code for today."},
			{"Fresh day, fresh code", "Enter today's code when you're ready."},
		}},
	{Step: StepGoneQuiet, Number: 4, Priority: 5, WeeklyCap: 1, LifetimeCap: 6, Screen: "code",
		Variants: []PushCopy{{"There's more to savour!", "Your points are one code away."}}},
	{Step: StepDormant, Number: 5, Priority: 6, WeeklyCap: 1, LifetimeCap: 6, Screen: "home",
		Variants: []PushCopy{{"Your points are waiting", "Still here when you're ready. Your points are waiting."}}},
}

// PushRuleFor finds a step's rule.
func PushRuleFor(step PushStep) (PushRule, bool) {
	for _, r := range PushLadder {
		if r.Step == step {
			return r, true
		}
	}
	return PushRule{}, false
}

// QuietHours is when no push is sent (IST). The sheet says "hours to confirm"; 9pm to 9am is the working default.
type QuietHours struct{ FromHour, ToHour int }

var DefaultQuietHours = QuietHours{FromHour: 21, ToHour: 9}

// Active reports whether t falls in the quiet window, which wraps midnight.
func (q QuietHours) Active(t time.Time) bool {
	h := t.In(IST).Hour()
	if q.FromHour <= q.ToHour {
		return h >= q.FromHour && h < q.ToHour
	}
	return h >= q.FromHour || h < q.ToHour
}

// PushSend is one push already sent (or queued) to the user, as the guardrails count them.
type PushSend struct {
	Step PushStep
	Ref  string // what it was about: a tier, a claim, a streak's last day
	At   time.Time
}

// PushSignals is what the triggers look at for one user, gathered in one pass.
type PushSignals struct {
	UserID       string
	LastActiveAt time.Time // latest login, valid code or claim
	Balance      int64
	CodeDays     []string     // the IST day of each valid code, newest first, last 60 days (a day appears once per code)
	ClaimedTiers map[Tier]int // claims per tier, ever
	Claims       []ClaimedAt  // claims in the last RewardWaitingUntil
	LiveVouchers int          // issued vouchers that have not expired
	Sent         []PushSend   // every push of the ladder to this user so far
}

// ClaimedAt is a claim and when it was made.
type ClaimedAt struct {
	ID string
	At time.Time
}
