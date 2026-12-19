// Package dto defines the JSON shapes of the HTTP API and maps them from domain types.
package dto

import (
	"strings"
	"time"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// Envelope wraps every response. Success carries data; failure carries error.
type Envelope struct {
	Success bool       `json:"success"`
	Data    any        `json:"data,omitempty"`
	Error   *ErrorBody `json:"error,omitempty"`
}

type ErrorBody struct {
	Code    string `json:"code" example:"SOLD_OUT"`
	Message string `json:"message" example:"this reward is sold out"`
	// RetryAfterSeconds is how long to wait before trying again (rate limits and OTP lockouts).
	RetryAfterSeconds int `json:"retry_after_seconds,omitempty" example:"7200"`
	// AttemptsLeft is how many tries remain after a wrong OTP.
	AttemptsLeft *int `json:"attempts_left,omitempty" example:"3"`
}

// Page is the shape of every paged collection; Items holds the page's records.
type Page struct {
	Items    any   `json:"items"`
	Total    int64 `json:"total"`
	Page     int   `json:"page" example:"1"`
	PageSize int   `json:"page_size" example:"50"`
}

// Message is a one-line acknowledgement.
type Message struct {
	Message string `json:"message" example:"OTP sent"`
}

// ---- auth -------------------------------------------------------------------------------------------------

type OTPRequest struct {
	Mobile string `json:"mobile" binding:"required" example:"9876543210"`
}

type OTPVerifyRequest struct {
	Mobile string `json:"mobile" binding:"required" example:"9876543210"`
	OTP    string `json:"otp" binding:"required,len=6,numeric" example:"123456"`
}

type RefreshRequest struct {
	RefreshToken string `json:"refresh_token" binding:"required"`
}

type SessionResponse struct {
	AccessToken      string       `json:"access_token"`
	AccessExpiresAt  time.Time    `json:"access_expires_at"`
	RefreshToken     string       `json:"refresh_token"`
	RefreshExpiresAt time.Time    `json:"refresh_expires_at"`
	NeedsProfile     bool         `json:"needs_profile" example:"true"`
	User             UserResponse `json:"user"`
}

func SessionFrom(s *app.Session) SessionResponse {
	return SessionResponse{
		AccessToken: s.AccessToken, AccessExpiresAt: s.AccessExpiresAt, RefreshToken: s.RefreshToken,
		RefreshExpiresAt: s.RefreshExpiresAt, NeedsProfile: s.NeedsProfile, User: UserFrom(&s.User),
	}
}

// ---- profile ----------------------------------------------------------------------------------------------

type AddressDTO struct {
	Line1   string `json:"line1" binding:"max=200" example:"12 MG Road"`
	Line2   string `json:"line2" binding:"max=200"`
	City    string `json:"city" binding:"max=100" example:"Bengaluru"`
	State   string `json:"state" binding:"max=100" example:"Karnataka"`
	Pincode string `json:"pincode" binding:"omitempty,len=6,numeric" example:"560001"`
}

func (a AddressDTO) Domain() domain.Address {
	return domain.Address{Line1: a.Line1, Line2: a.Line2, City: a.City, State: a.State, Pincode: a.Pincode}
}

type OnboardingRequest struct {
	Name          string     `json:"name" binding:"required" example:"Asha Rao"`
	Email         string     `json:"email" example:"asha@example.com"`
	Address       AddressDTO `json:"address"`
	AcceptedTerms bool       `json:"accepted_terms" example:"true"`
}

type UpdateProfileRequest struct {
	Name  string `json:"name" binding:"required" example:"Asha Rao"`
	Email string `json:"email" example:"asha@example.com"`
}

type UserResponse struct {
	ID               string     `json:"id"`
	Mobile           string     `json:"mobile" example:"9876543210"`
	Name             string     `json:"name"`
	Email            string     `json:"email"`
	Address          AddressDTO `json:"address"`
	ProfileCompleted bool       `json:"profile_completed"`
	CreatedAt        time.Time  `json:"created_at"`
}

func UserFrom(u *domain.User) UserResponse {
	return UserResponse{
		ID: u.ID, Mobile: u.Mobile.String(), Name: u.Name, Email: u.Email, ProfileCompleted: u.ProfileCompleted, CreatedAt: u.CreatedAt,
		Address: AddressDTO{Line1: u.Address.Line1, Line2: u.Address.Line2, City: u.Address.City, State: u.Address.State, Pincode: u.Address.Pincode},
	}
}

// AnswersRequest carries answers to the profile taste questions, question key to value.
type AnswersRequest struct {
	Answers map[string]string `json:"answers" binding:"required,max=10"`
}

// AnswersResponse is every answer the user has saved.
type AnswersResponse struct {
	Answers map[string]string `json:"answers"`
}

type DeviceRequest struct {
	Token    string `json:"token" binding:"required"`
	Platform string `json:"platform" example:"web"`
}

// ---- codes and wallet -------------------------------------------------------------------------------------

type RedeemRequest struct {
	Code string `json:"code" binding:"required,max=40" example:"AB12-CD34-EF"`
}

type StreakUpdateResponse struct {
	Days       int   `json:"days"`
	BonusCoins int64 `json:"bonus_coins"`
	Milestone  int   `json:"milestone,omitempty"`
}

type RedeemResponse struct {
	Result string `json:"result" enums:"valid,invalid,used,ineligible,limit,locked,confirming"`
	// LimitType says which cap a limit result hit: daily (one valid code a day) or monthly (nine a month).
	LimitType string `json:"limit_type,omitempty" enums:"daily,monthly"`
	// TriesLeft is the rejected attempts left today; present on invalid, used, ineligible (0 means this was the last) and locked results.
	TriesLeft *int `json:"tries_left,omitempty"`
	// BlockedUntil and RetryAfterSeconds are set when code entry is closed for 24 hours (locked, or the fifth rejected attempt).
	BlockedUntil      *time.Time `json:"blocked_until,omitempty"`
	RetryAfterSeconds *int       `json:"retry_after_seconds,omitempty"`
	// CoinsEarned is the legacy name of PointsEarned; both carry the same number.
	CoinsEarned  int64                 `json:"coins_earned"`
	PointsEarned int64                 `json:"points_earned"`
	Balance      int64                 `json:"balance"`
	Streak       *StreakUpdateResponse `json:"streak,omitempty"`
	LootUnlocked bool                  `json:"loot_unlocked"`
	Replayed     bool                  `json:"replayed"`
}

func RedeemFrom(r *app.RedeemResult) RedeemResponse {
	out := RedeemResponse{Result: string(r.Result), CoinsEarned: r.CoinsEarned, PointsEarned: r.CoinsEarned, Balance: r.Balance, LootUnlocked: r.LootUnlocked, Replayed: r.Replayed}
	switch r.Result {
	case domain.ResultLimit:
		out.LimitType = string(r.LimitType)
	case domain.ResultInvalid, domain.ResultUsed, domain.ResultIneligible, domain.ResultLocked:
		out.TriesLeft = &r.TriesLeft
		if !r.BlockedUntil.IsZero() {
			out.BlockedUntil = &r.BlockedUntil
			wait := int(time.Until(r.BlockedUntil).Seconds()) + 1
			out.RetryAfterSeconds = &wait
		}
	}
	if r.Streak != nil {
		out.Streak = &StreakUpdateResponse{Days: r.Streak.Days, BonusCoins: r.Streak.BonusCoins, Milestone: r.Streak.Milestone}
	}
	return out
}

// AllowanceResponse is what the user may still do today.
type AllowanceResponse struct {
	ValidUsed         int        `json:"valid_used"`
	ValidLimit        int        `json:"valid_limit"`
	MonthlyUsed       int        `json:"monthly_used"`
	MonthlyLimit      int        `json:"monthly_limit"`
	TriesLeft         int        `json:"tries_left"`
	BlockedUntil      *time.Time `json:"blocked_until,omitempty"`
	RetryAfterSeconds *int       `json:"retry_after_seconds,omitempty"`
}

func AllowanceFrom(a *app.Allowance) AllowanceResponse {
	out := AllowanceResponse{ValidUsed: a.ValidUsed, ValidLimit: a.ValidLimit, MonthlyUsed: a.MonthlyUsed, MonthlyLimit: a.MonthlyLimit, TriesLeft: a.TriesLeft}
	if !a.BlockedUntil.IsZero() {
		wait := int(time.Until(a.BlockedUntil).Seconds()) + 1
		out.BlockedUntil, out.RetryAfterSeconds = &a.BlockedUntil, &wait
	}
	return out
}

type StreakResponse struct {
	Enabled bool `json:"enabled"`
	Current int  `json:"current"`
	Longest int  `json:"longest"`
	AtRisk  bool `json:"at_risk"`
}

type WalletResponse struct {
	Balance       int64          `json:"balance"`
	TotalEarned   int64          `json:"total_earned"`
	TotalSpent    int64          `json:"total_spent"`
	CoinName      string         `json:"coin_name" example:"sips"`
	LootThreshold int64          `json:"loot_threshold" example:"54600"`
	LootValueINR  int64          `json:"loot_value_inr" example:"9999"`
	LootProgress  float64        `json:"loot_progress" example:"0.42"`
	ValidTill     time.Time      `json:"valid_till"`
	Streak        StreakResponse `json:"streak"`
}

func WalletFrom(s *app.WalletSummary) WalletResponse {
	return WalletResponse{
		Balance: s.Wallet.Balance, TotalEarned: s.Wallet.TotalEarned, TotalSpent: s.Wallet.TotalSpent, CoinName: s.CoinName,
		LootThreshold: s.LootThreshold, LootValueINR: s.LootValueINR, LootProgress: s.LootProgress, ValidTill: s.ValidUntil,
		Streak: StreakResponse{Enabled: s.Streak.Enabled, Current: s.Streak.Current, Longest: s.Streak.Longest, AtRisk: s.Streak.AtRisk},
	}
}

type EntryResponse struct {
	ID           string    `json:"id"`
	Kind         string    `json:"kind" enums:"credit,debit"`
	Amount       int64     `json:"amount"`
	Reason       string    `json:"reason" enums:"code_redeemed,streak_bonus,reward_claim,loot_claim"`
	Title        string    `json:"title" example:"Domino's · Flat Rs 50 off"`
	Reference    string    `json:"reference" example:"FL-2612-00022"`
	BalanceAfter int64     `json:"balance_after"`
	CreatedAt    time.Time `json:"created_at"`
}

func EntryFrom(e app.EntryLine) EntryResponse {
	return EntryResponse{
		ID: e.ID, Kind: string(e.Kind), Amount: e.Amount, Reason: string(e.Reason), Title: e.Title,
		Reference: entryReference(e), BalanceAfter: e.BalanceAfter, CreatedAt: e.CreatedAt,
	}
}

// entryReference is the Claim ID for a claim entry, the same one the admin report shows, so a person and support
// quote one number. Other entries (codes, streak bonuses) keep a short wallet reference.
func entryReference(e app.EntryLine) string {
	if e.Reason == domain.ReasonRewardClaim || e.Reason == domain.ReasonLootClaim {
		return e.ClaimRef
	}
	return reference("CR", e.RefID)
}

// claimReference is a claim's Claim ID, blank when the claim has no running number yet.
func claimReference(number int64, at time.Time) string {
	if number == 0 {
		return ""
	}
	return domain.ClaimRef(number, at)
}

// reference is the short wallet reference for entries that are not claims, e.g. FL-CR-3F9A21C4.
func reference(prefix, id string) string {
	short := strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(id))
	if len(short) > 8 {
		short = short[:8]
	}
	if short == "" {
		return ""
	}
	return "FL-" + prefix + "-" + short
}

// ---- rewards ----------------------------------------------------------------------------------------------

type PartnerResponse struct {
	ID         string `json:"id"`
	Slug       string `json:"slug" example:"dominos"`
	Name       string `json:"name" example:"Domino's"`
	LogoURL    string `json:"logo_url"`
	OrderURL   string `json:"order_url" example:"https://www.dominos.co.in/order"`
	BrandColor string `json:"brand_color" example:"#006491"`
}

func PartnerFrom(p domain.Partner) PartnerResponse {
	return PartnerResponse{ID: p.ID, Slug: p.Slug, Name: p.Name, LogoURL: p.LogoURL, OrderURL: p.OrderURL, BrandColor: p.BrandColor}
}

type RewardResponse struct {
	ID              string          `json:"id"`
	Partner         PartnerResponse `json:"partner"`
	Name            string          `json:"name"`
	Tier            string          `json:"tier" enums:"treat,bite,feast,loot"`
	Regions         []string        `json:"regions" enums:"all,south_west,north_east"`
	OfferText       string          `json:"offer_text" example:"Rs 20 off on orders above Rs 70"`
	Subtitle        string          `json:"subtitle" example:"+ Rs 100 Paytm cashback"`
	MinimumOrder    string          `json:"minimum_order" example:"Rs 399 before taxes"`
	ValidTill       time.Time       `json:"valid_till"`
	FaceValueINR    int64           `json:"face_value_inr"`
	CouponsPerClaim int             `json:"coupons_per_claim"`
	CoinCost        int64           `json:"coin_cost"`
	Terms           string          `json:"terms"`
	ImageURL        string          `json:"image_url" example:"https://storage.googleapis.com/bucket/admin-uploads/2027/0b8c.jpg"`
	Eligible        bool            `json:"eligible"`
	Reason          string          `json:"reason,omitempty" enums:"not_started,ended,paused,sold_out,limit_reached,need_more_coins,loot_claimed"`
	CoinsNeeded     int64           `json:"coins_needed,omitempty"`
	SoldOut         bool            `json:"sold_out"`
	LowStock        bool            `json:"low_stock"`
	StockLeft       *int            `json:"stock_left,omitempty"`
}

// regionTags is the reward's region tags as strings; no tags reads as All India so clients never see an empty list.
func regionTags(g []domain.RegionGroup) []string {
	if len(g) == 0 {
		return []string{string(domain.RegionAllIndia)}
	}
	out := make([]string, len(g))
	for i, v := range g {
		out[i] = string(v)
	}
	return out
}

func RewardFrom(v app.RewardView) RewardResponse {
	out := RewardResponse{
		ID: v.Reward.ID, Partner: PartnerFrom(v.Partner), Name: v.Reward.Name, Tier: string(v.Reward.Tier), Regions: regionTags(v.Reward.Regions), OfferText: v.Reward.OfferText, Subtitle: v.Reward.Subtitle, MinimumOrder: v.Reward.MinimumOrder, ValidTill: v.ValidTill(),
		FaceValueINR: v.Reward.FaceValueINR, CouponsPerClaim: v.Reward.CouponsPerClaim, CoinCost: v.Reward.CoinCost, Terms: v.Reward.Terms, ImageURL: v.Reward.ImageURL,
		Eligible: v.Eligibility.Eligible, Reason: string(v.Eligibility.Reason), CoinsNeeded: v.Eligibility.CoinsNeeded,
		SoldOut: v.Stock < v.Reward.CouponsPerClaim, LowStock: v.LowStock,
	}
	if v.LowStock {
		out.StockLeft = &v.StockLabel
	}
	return out
}

type CatalogueResponse struct {
	Rewards      []RewardResponse `json:"rewards"`
	Balance      int64            `json:"balance"`
	NearestNeeds int64            `json:"nearest_reward_needs"`
	Total        int              `json:"total" example:"15"`
	Page         int              `json:"page" example:"1"`
	PageSize     int              `json:"page_size" example:"50"`
}

// WinsPage documents the paged shape of GET /wins.
type WinsPage struct {
	Items    []WinResponse `json:"items"`
	Total    int64         `json:"total"`
	Page     int           `json:"page" example:"1"`
	PageSize int           `json:"page_size" example:"50"`
}

func CatalogueFrom(c *app.Catalogue, page, size int) CatalogueResponse {
	out := CatalogueResponse{
		Rewards: make([]RewardResponse, len(c.Rewards)), Balance: c.Balance, NearestNeeds: c.NearestNeeds,
		Total: c.Total, Page: page, PageSize: size,
	}
	for i, v := range c.Rewards {
		out.Rewards[i] = RewardFrom(v)
	}
	return out
}

type PartnerOffersResponse struct {
	Partner        PartnerResponse  `json:"partner"`
	OfferCount     int              `json:"offer_count" example:"6"`
	ClaimableCount int              `json:"claimable_count" example:"2"`
	Offers         []RewardResponse `json:"offers"`
}

func PartnerOffersFrom(p app.PartnerOffers) PartnerOffersResponse {
	out := PartnerOffersResponse{
		Partner: PartnerFrom(p.Partner), OfferCount: p.OfferCount, ClaimableCount: p.ClaimableCount,
		Offers: make([]RewardResponse, len(p.Offers)),
	}
	for i, v := range p.Offers {
		out.Offers[i] = RewardFrom(v)
	}
	return out
}

type LootResponse struct {
	Balance      int64            `json:"balance"`
	Threshold    int64            `json:"threshold"`
	ValueINR     int64            `json:"value_inr"`
	Progress     float64          `json:"progress"`
	Unlocked     bool             `json:"unlocked"`
	AlreadyTaken bool             `json:"already_claimed"`
	Options      []RewardResponse `json:"options"`
}

type CouponResponse struct {
	ID        string    `json:"id"`
	Code      string    `json:"code"`
	ExpiresAt time.Time `json:"expires_at"`
}

type ClaimResponse struct {
	ClaimID   string           `json:"claim_id"`
	Reference string           `json:"reference" example:"FL-2612-00022"`
	Reward    RewardResponse   `json:"reward"`
	Coupons   []CouponResponse `json:"coupons"`
	Balance   int64            `json:"balance"`
	Replayed  bool             `json:"replayed"`
}

func ClaimFrom(r *app.ClaimResult) ClaimResponse {
	out := ClaimResponse{
		ClaimID: r.Claim.ID, Reference: claimReference(r.Claim.Number, r.Claim.CreatedAt), Balance: r.Balance, Replayed: r.Replayed,
		Reward: RewardResponse{
			ID: r.Reward.ID, Partner: PartnerFrom(r.Partner), Name: r.Reward.Name, Tier: string(r.Reward.Tier), OfferText: r.Reward.OfferText, Subtitle: r.Reward.Subtitle, MinimumOrder: r.Reward.MinimumOrder, ValidTill: r.Reward.EndsAt,
			FaceValueINR: r.Reward.FaceValueINR, CouponsPerClaim: r.Reward.CouponsPerClaim, CoinCost: r.Reward.CoinCost, Terms: r.Reward.Terms, ImageURL: r.Reward.ImageURL,
		},
	}
	var earliest time.Time
	for _, c := range r.Coupons {
		out.Coupons = append(out.Coupons, CouponResponse{ID: c.ID, Code: c.Code, ExpiresAt: c.ExpiresAt})
		if earliest.IsZero() || c.ExpiresAt.Before(earliest) {
			earliest = c.ExpiresAt
		}
	}
	if !earliest.IsZero() {
		out.Reward.ValidTill = earliest // what was issued, not the reward's end date
	}
	return out
}

type LootClaimRequest struct {
	PartnerID string `json:"partner_id" binding:"required,uuid"`
}

type WinResponse struct {
	CouponID    string `json:"coupon_id"`
	Code        string `json:"code"`
	ClaimID     string `json:"claim_id"`
	Reference   string `json:"reference" example:"FL-2612-00022"`
	RewardID    string `json:"reward_id"`
	PartnerID   string `json:"partner_id"`
	PartnerSlug string `json:"partner_slug" example:"dominos"`
	PartnerName string `json:"partner_name"`
	PartnerLogo string `json:"partner_logo"`
	// PartnerOrderURL is what "Order on <partner>" opens; ImageURL is the reward card image.
	PartnerOrderURL string    `json:"partner_order_url"`
	ImageURL        string    `json:"image_url"`
	MinimumOrder    string    `json:"minimum_order"`
	RewardName      string    `json:"reward_name"`
	OfferText       string    `json:"offer_text"`
	Subtitle        string    `json:"subtitle"`
	Terms           string    `json:"terms"`
	Tier            string    `json:"tier"`
	FaceValue       int64     `json:"face_value_inr"`
	PointsPaid      int64     `json:"points_paid"`
	IssuedAt        time.Time `json:"issued_at"`
	ExpiresAt       time.Time `json:"expires_at"`
}

func WinFrom(w port.Win) WinResponse {
	return WinResponse{
		CouponID: w.CouponID, Code: w.Code, ClaimID: w.ClaimID, Reference: claimReference(w.ClaimNumber, w.ClaimCreatedAt), RewardID: w.RewardID,
		PartnerID: w.PartnerID, PartnerSlug: w.PartnerSlug, PartnerName: w.PartnerName, PartnerLogo: w.PartnerLogo, PartnerOrderURL: w.PartnerOrderURL, ImageURL: w.ImageURL, MinimumOrder: w.MinimumOrder, RewardName: w.RewardName,
		OfferText: w.OfferText, Subtitle: w.Subtitle, Terms: w.Terms, Tier: string(w.Tier), FaceValue: w.FaceValue, PointsPaid: w.PointsPaid,
		IssuedAt: w.IssuedAt, ExpiresAt: w.ExpiresAt,
	}
}

// ---- public -----------------------------------------------------------------------------------------------

type ConfigResponse struct {
	CampaignStart    time.Time      `json:"campaign_start"`
	CampaignEnd      time.Time      `json:"campaign_end"`
	CoinName         string         `json:"coin_name" example:"sips"`
	StreaksEnabled   bool           `json:"streaks_enabled"`
	LootThreshold    int64          `json:"loot_threshold"`
	LootValueINR     int64          `json:"loot_value_inr"`
	DailyCodeLimit   int            `json:"daily_code_limit"`
	MonthlyCodeLimit int            `json:"monthly_code_limit"`
	Tiers            []TierConfig   `json:"tiers"`
	Region           RegionConfig   `json:"region"`
	Regions          []RegionConfig `json:"regions"`
	SupportEmail     string         `json:"support_email,omitempty"`
	SupportPhone     string         `json:"support_phone,omitempty"`
	SupportURL       string         `json:"support_url,omitempty"`
}

// TierConfig is one reward tier and the Points balance that unlocks it, lowest first. MinPoints and MaxPoints are the
// Points cost a reward of the tier may have (the admin form shows them as hints; saving outside them is refused).
type TierConfig struct {
	Key          string `json:"key" enums:"treat,bite,feast,loot"`
	UnlockPoints int64  `json:"unlock_points" example:"100"`
	MinPoints    int64  `json:"min_points" example:"100"`
	MaxPoints    int64  `json:"max_points" example:"279"`
}

// RegionConfig is a region group the user's rewards can be tagged with.
type RegionConfig struct {
	Group string `json:"group" enums:"all,south_west,north_east"`
	Label string `json:"label" example:"South & West"`
}

// TiersConfig lists every tier with its unlock level, lowest first.
func TiersConfig() []TierConfig {
	out := make([]TierConfig, len(domain.Tiers))
	for i, t := range domain.Tiers {
		lo, hi := domain.TierCostBand(t)
		out[i] = TierConfig{Key: string(t), UnlockPoints: domain.TierUnlockPoints[t], MinPoints: lo, MaxPoints: hi}
	}
	return out
}

// RegionOptions lists the selectable region groups.
func RegionOptions() []RegionConfig {
	opts := domain.RegionGroupOptions()
	out := make([]RegionConfig, len(opts))
	for i, o := range opts {
		out[i] = RegionConfig{Group: string(o.Value), Label: o.Label}
	}
	return out
}

// ResetDailyLimitRequest names the user whose day to reset.
type ResetDailyLimitRequest struct {
	Mobile string `json:"mobile" binding:"required" example:"9876543210"`
}

// ResetDailyLimitResponse confirms the reset and the allowance the user now has.
type ResetDailyLimitResponse struct {
	Mobile         string `json:"mobile" example:"98XXXXXX10"`
	EntriesCleared int64  `json:"entries_cleared"`
	ValidLimit     int    `json:"valid_limit"`
	TriesLeft      int    `json:"tries_left"`
}

func ResetDailyLimitFrom(r *app.ResetResult) ResetDailyLimitResponse {
	return ResetDailyLimitResponse{Mobile: r.Mobile.Masked(), EntriesCleared: r.Cleared, ValidLimit: r.Today.ValidLimit, TriesLeft: r.Today.TriesLeft}
}
