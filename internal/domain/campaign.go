package domain

import "time"

// Confirmed campaign rules from the Food Loot PRD (v8, section 2). Admin-editable values live in settings and rewards.
const (
	CoinStep             int64 = 10
	LootCoinThreshold    int64 = 54_600
	LootValueINR         int64 = 9_999
	CouponValidity             = 6 * 30 * 24 * time.Hour
	MinRemainingValidity       = 7 * 24 * time.Hour
	RemovalUndoWindow          = 7 * 24 * time.Hour
	ExpiringSoonWindow         = 14 * 24 * time.Hour
	StalePendingAfter          = 5 * time.Minute
	// BaseTierMonthlyLimit is how many times a user may claim one Treat or Bite reward in an IST month unless the admin
	// sets that reward's own monthly limit (PRD v8).
	BaseTierMonthlyLimit = 5
)

// TierUnlockPoints is the wallet balance at which each tier unlocks (PRD v8): 2, 4, 7 and 104 packs of earning
// (10 + 20 + ...). It is the single source for unlock levels and, through TierCostBand, for what a reward may cost.
var TierUnlockPoints = map[Tier]int64{TierTreat: 30, TierBite: 100, TierFeast: 280, TierLoot: LootCoinThreshold}

// TierCostBand is the Points cost a reward of the tier may have: from the tier's own unlock level up to one below the
// next tier's. The top tier (Loot) costs exactly its unlock level.
func TierCostBand(t Tier) (min, max int64) {
	min = TierUnlockPoints[t]
	for i, k := range Tiers {
		if k == t && i+1 < len(Tiers) {
			return min, TierUnlockPoints[Tiers[i+1]] - 1
		}
	}
	return min, min
}

// CoinsForSequence is what the nth valid code earns: 10, 20, 30...
func CoinsForSequence(n int) int64 {
	if n < 1 {
		return 0
	}
	return CoinStep * int64(n)
}

// CoinsAfterPacks is the total earned after n valid codes (n=104 gives exactly LootCoinThreshold).
func CoinsAfterPacks(n int) int64 {
	if n < 1 {
		return 0
	}
	return CoinStep * int64(n) * int64(n+1) / 2
}

// CampaignWindow is when the campaign closes. After End, code entry and new claims are refused; My wins stays open
// (PRD v8, "Campaign has ended"). A zero End never closes, which keeps tests and local runs open.
type CampaignWindow struct{ End time.Time }

// Over reports whether the campaign has closed at now.
func (c CampaignWindow) Over(now time.Time) bool { return !c.End.IsZero() && now.After(c.End) }

// Guard is nil while the campaign is open, else the error a closed-campaign action fails with.
func (c CampaignWindow) Guard(now time.Time) error {
	if c.Over(now) {
		return Conflict(CodeCampaignEnded, "Food Loot has ended: code entry and new claims are closed")
	}
	return nil
}
