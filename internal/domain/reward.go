package domain

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

type Tier string

const (
	TierTreat Tier = "treat"
	TierBite  Tier = "bite"
	TierFeast Tier = "feast"
	TierLoot  Tier = "loot"
)

// Tiers lists the reward tiers, lowest first. It is the one place the set and its order are defined.
var Tiers = []Tier{TierTreat, TierBite, TierFeast, TierLoot}

func (t Tier) Valid() bool {
	for _, k := range Tiers {
		if t == k {
			return true
		}
	}
	return false
}

type RewardStatus string

const (
	RewardActive RewardStatus = "active"
	RewardPaused RewardStatus = "paused"
)

type Partner struct {
	ID               string
	Slug             string
	Name             string
	LogoURL          string
	OrderURL         string // where the voucher screen's "Order on <partner>" button opens
	BrandColor       string
	ShowLowStock     bool
	Active           bool
	CouponFileLayout map[string]string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// Reward is one QSR offer. A claim hands out CouponsPerClaim coupons of FaceValueINR each.
type Reward struct {
	ID              string
	Number          int64 // running number behind the report's Reward ID (RW-0012); assigned by the store
	PartnerID       string
	Name            string
	Tier            Tier
	OfferText       string
	Subtitle        string
	MinimumOrder    string
	FaceValueINR    int64
	CouponsPerClaim int
	CoinCost        int64
	DailyLimit      *int
	MonthlyLimit    *int
	Terms           string
	ImageURL        string // card image (JPG, 1200 x 800); a reward is not complete without it and its terms
	// Regions is where the reward is offered; empty means All India.
	Regions       []RegionGroup
	StartsAt      time.Time
	EndsAt        time.Time
	Status        RewardStatus
	LowStockLevel int
	SortOrder     int
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Validate enforces the invariants admins must not break, above all that a Loot set totals exactly Rs 9,999.
func (r Reward) Validate() error {
	if n := utf8.RuneCountInString(strings.TrimSpace(r.Name)); n < 2 || n > 120 {
		return Validation(CodeInvalidInput, "reward name must be 2 to 120 characters")
	}
	if strings.TrimSpace(r.OfferText) == "" {
		return Validation(CodeInvalidInput, "offer text is required")
	}
	if utf8.RuneCountInString(r.Subtitle) > 120 || utf8.RuneCountInString(r.MinimumOrder) > 120 {
		return Validation(CodeInvalidInput, "subtitle and minimum order must be at most 120 characters")
	}
	if !r.Tier.Valid() {
		return Validation(CodeInvalidInput, "tier must be treat, bite, feast or loot")
	}
	if r.FaceValueINR <= 0 || r.CouponsPerClaim < 1 || r.CoinCost <= 0 {
		return Validation(CodeInvalidInput, "face value, coupons per claim and Points cost must be positive")
	}
	if lo, hi := TierCostBand(r.Tier); r.CoinCost < lo || r.CoinCost > hi {
		code := CodeInvalidInput
		if r.Tier == TierLoot {
			code = CodeLootSetInvalid
		}
		return Validation(code, fmt.Sprintf("a %s reward must cost %s", r.Tier, pointsBand(lo, hi)))
	}
	if (r.DailyLimit != nil && *r.DailyLimit < 1) || (r.MonthlyLimit != nil && *r.MonthlyLimit < 1) {
		return Validation(CodeInvalidInput, "claim limits must be at least 1 when set")
	}
	if !r.EndsAt.After(r.StartsAt) {
		return Validation(CodeInvalidInput, "end date must be after start date")
	}
	for _, g := range r.Regions {
		if !g.Valid() {
			return Validation(CodeInvalidInput, "region must be all, south_west or north_east")
		}
	}
	if r.Tier == TierLoot && r.FaceValueINR*int64(r.CouponsPerClaim) != LootValueINR {
		return Validation(CodeLootSetInvalid, "a Loot reward's coupons must total exactly Rs 9,999")
	}
	return nil
}

// pointsBand words a cost band for an error message: "30 to 99 Points" or "exactly 54,600 Points".
func pointsBand(lo, hi int64) string {
	if lo == hi {
		return "exactly " + groupThousands(lo) + " Points"
	}
	return groupThousands(lo) + " to " + groupThousands(hi) + " Points"
}

func groupThousands(n int64) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// EffectiveMonthlyLimit is the claims per user per month the reward allows: the admin's own limit, else the default cap
// for the base tiers (Treat, Bite), else no cap (a very large number).
func (r Reward) EffectiveMonthlyLimit() int {
	if cap := r.MonthlyCap(); cap != nil {
		return *cap
	}
	return int(^uint(0) >> 1)
}

// MonthlyCap is the monthly claim limit as the admin sees it: the reward's own limit, else the default cap for Treat
// and Bite, so the list reads "5 a month" even for a reward saved before the cap was stored. Nil means no cap.
func (r Reward) MonthlyCap() *int {
	if r.MonthlyLimit != nil {
		return r.MonthlyLimit
	}
	if r.Tier == TierTreat || r.Tier == TierBite {
		n := BaseTierMonthlyLimit
		return &n
	}
	return nil
}

// WithDefaultLimits stores the default monthly cap on a Treat or Bite reward saved without one.
func (r Reward) WithDefaultLimits() Reward {
	r.MonthlyLimit = r.MonthlyCap()
	return r
}

// AdminStatus is the list status: paused beats ended, which beats scheduled, which beats sold out (no stock for one
// claim), which beats live.
func (r Reward) AdminStatus(stock int, now time.Time) AdminRewardStatus {
	switch {
	case r.Status == RewardPaused:
		return AdminPaused
	case !now.Before(r.EndsAt):
		return AdminEnded
	case now.Before(r.StartsAt):
		return AdminScheduled
	case stock < r.CouponsPerClaim:
		return AdminSoldOut
	}
	return AdminLive
}

// LiveAt reports whether now falls inside the reward's start and end dates (the end is exclusive).
func (r Reward) LiveAt(now time.Time) bool { return !now.Before(r.StartsAt) && now.Before(r.EndsAt) }

// OfferedIn reports whether the reward is offered to a user in the group. No tags, or an All India tag, means everyone.
func (r Reward) OfferedIn(g RegionGroup) bool {
	if len(r.Regions) == 0 {
		return true
	}
	for _, t := range r.Regions {
		if t == RegionAllIndia || t == g {
			return true
		}
	}
	return false
}

// Reason explains why a reward tile is greyed out; ReasonNone means it can be claimed now.
type Reason string

const (
	ReasonNone          Reason = ""
	ReasonNotStarted    Reason = "not_started"
	ReasonEnded         Reason = "ended"
	ReasonPaused        Reason = "paused"
	ReasonSoldOut       Reason = "sold_out"
	ReasonLimitReached  Reason = "limit_reached"
	ReasonNeedMoreCoins Reason = "need_more_coins"
	ReasonLootClaimed   Reason = "loot_claimed"
)

// Standing is the user-specific context needed to judge a reward.
type Standing struct {
	Balance          int64
	Stock            int
	ClaimedToday     int
	ClaimedThisMonth int
	// ClaimedAllMonth is every reward the user claimed this IST month; MonthlyClaimCap (0 = none) is the programme-wide
	// ceiling on that number, whichever rewards they are.
	ClaimedAllMonth int
	MonthlyClaimCap int
	LootClaimed     bool
}

type Eligibility struct {
	Eligible    bool
	Reason      Reason
	CoinsNeeded int64
}

// EligibilityFor decides, in the order a user would care about, whether the reward can be claimed.
func (r Reward) EligibilityFor(s Standing, now time.Time) Eligibility {
	deny := func(reason Reason) Eligibility { return Eligibility{Reason: reason} }
	switch {
	case r.Status == RewardPaused:
		return deny(ReasonPaused)
	case now.Before(r.StartsAt):
		return deny(ReasonNotStarted)
	case !now.Before(r.EndsAt):
		return deny(ReasonEnded)
	case r.Tier == TierLoot && s.LootClaimed:
		return deny(ReasonLootClaimed)
	case s.Stock < r.CouponsPerClaim:
		return deny(ReasonSoldOut)
	case r.DailyLimit != nil && s.ClaimedToday >= *r.DailyLimit,
		s.ClaimedThisMonth >= r.EffectiveMonthlyLimit(),
		s.MonthlyClaimCap > 0 && s.ClaimedAllMonth >= s.MonthlyClaimCap:
		return deny(ReasonLimitReached)
	case s.Balance < r.CoinCost:
		return Eligibility{Reason: ReasonNeedMoreCoins, CoinsNeeded: r.CoinCost - s.Balance}
	}
	return Eligibility{Eligible: true}
}

// ClaimError converts a denial into the error a claim attempt fails with.
func (e Eligibility) ClaimError(tier Tier) error {
	switch e.Reason {
	case ReasonNone:
		return nil
	case ReasonSoldOut:
		return Conflict(CodeSoldOut, "this reward is sold out")
	case ReasonLimitReached:
		return Conflict(CodeClaimLimitReached, "you have reached your claim limit")
	case ReasonNeedMoreCoins:
		if tier == TierLoot {
			return Conflict(CodeLootLocked, "the Loot unlocks at "+groupThousands(TierUnlockPoints[TierLoot])+" Points")
		}
		return Conflict(CodeInsufficientCoins, "not enough Points for this reward")
	case ReasonLootClaimed:
		return Conflict(CodeLootAlreadyClaimed, "you have already claimed your Loot")
	default:
		return Conflict(CodeRewardUnavailable, "this reward is no longer available")
	}
}

// LowStock reports whether the "Only X left" label should show for this stock level.
func (r Reward) LowStock(stock int, partnerShowsStock bool) bool {
	return partnerShowsStock && stock > 0 && stock <= r.LowStockLevel
}

// MissingDetails lists what an admin still has to fill in before the reward is complete: the card image and the terms
// shown behind the T&C link.
func (r Reward) MissingDetails() []string {
	var out []string
	if strings.TrimSpace(r.ImageURL) == "" {
		out = append(out, "card image")
	}
	if strings.TrimSpace(r.Terms) == "" {
		out = append(out, "terms")
	}
	return out
}
