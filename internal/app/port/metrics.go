package port

import (
	"context"
	"time"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

type KPIFilter struct {
	From      time.Time
	To        time.Time
	PartnerID string
	Tier      domain.Tier
	RewardID  string
}

type NamedCount struct {
	Name  string `json:"name"`
	Count int64  `json:"count"`
}

type KPIReport struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`

	QRScans          int64   `json:"qr_scans"`
	NewUsers         int64   `json:"new_users"`
	TotalUsers       int64   `json:"total_users"`
	OTPRequested     int64   `json:"otp_requested"`
	OTPVerified      int64   `json:"otp_verified"`
	LoginSuccessRate float64 `json:"login_success_rate"`

	CodesEntered   int64   `json:"codes_entered"`
	ValidCodes     int64   `json:"valid_codes"`
	CodeSuccess    float64 `json:"code_success_rate"`
	DailyActive    int64   `json:"daily_active_users"`
	WeeklyActive   int64   `json:"weekly_active_users"`
	MonthlyActive  int64   `json:"monthly_active_users"`
	RepeatUsers    int64   `json:"repeat_users"`
	DailyLimitHits int64   `json:"daily_limit_hits"`

	UsersByPacks   []NamedCount `json:"users_by_packs_entered"`
	UsersNearLoot  int64        `json:"users_near_loot"`
	StreakUsers    int64        `json:"users_with_active_streak"`
	CoinsEarned    int64        `json:"coins_earned"`
	CoinsSpent     int64        `json:"coins_spent"`
	CoinsUnspent   int64        `json:"coins_unspent"`
	CoinsSpentRate float64      `json:"coins_spent_share"`

	Claims          int64        `json:"claims"`
	ClaimsByPartner []NamedCount `json:"claims_by_partner"`
	ClaimsByTier    []NamedCount `json:"claims_by_tier"`
	UsersClaimed    int64        `json:"users_claimed_at_least_once"`
	PopularRewards  []NamedCount `json:"most_popular_rewards"`
	FailedClaims    []NamedCount `json:"failed_claims_by_reason"`
	LootClaims      int64        `json:"loot_claims"`
	CouponsRemoved  int64        `json:"coupons_removed"`
	CouponsExpiring int64        `json:"coupons_expiring_soon"`
	NotifSent       int64        `json:"notifications_sent"`
	NotifFailed     int64        `json:"notifications_failed"`
	PushOptInRate   float64      `json:"push_opt_in_rate"`
	FlagsRaised     int64        `json:"bot_flags_raised"`
	FlagsCleared    int64        `json:"bot_flags_cleared"`
	SupportClicks   int64        `json:"support_clicks"`
}

type MetricsRepository interface {
	Increment(ctx context.Context, istDay, metric string, n int) error
	Overview(ctx context.Context, f KPIFilter, now time.Time) (KPIReport, error)
}
