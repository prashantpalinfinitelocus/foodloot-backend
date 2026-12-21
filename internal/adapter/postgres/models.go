package postgres

import (
	"strings"
	"time"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// GORM models are an adapter detail: each has a to/from pair so the domain never sees a tag.

type userModel struct {
	ID               string `gorm:"type:uuid;primaryKey"`
	Mobile           string `gorm:"size:10;not null;uniqueIndex"`
	Name             string `gorm:"size:80"`
	Email            string `gorm:"size:254"`
	AddressLine1     string `gorm:"size:200"`
	AddressLine2     string `gorm:"size:200"`
	AddressCity      string `gorm:"size:100"`
	AddressState     string `gorm:"size:100"`
	AddressPincode   string `gorm:"size:10"`
	Status           string `gorm:"size:16;not null;default:active"`
	TermsAcceptedAt  *time.Time
	ProfileCompleted bool `gorm:"not null;default:false"`
	LastLoginAt      *time.Time
	CreatedAt        time.Time `gorm:"not null"`
	UpdatedAt        time.Time `gorm:"not null"`
}

func (userModel) TableName() string { return "users" }

func (m userModel) toDomain() *domain.User {
	return &domain.User{
		ID: m.ID, Mobile: domain.Mobile(m.Mobile), Name: m.Name, Email: m.Email,
		Address: domain.Address{Line1: m.AddressLine1, Line2: m.AddressLine2, City: m.AddressCity, State: m.AddressState, Pincode: m.AddressPincode},
		Status:  domain.UserStatus(m.Status), TermsAcceptedAt: m.TermsAcceptedAt, ProfileCompleted: m.ProfileCompleted,
		LastLoginAt: m.LastLoginAt, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

func userFrom(u *domain.User) userModel {
	return userModel{
		ID: u.ID, Mobile: u.Mobile.String(), Name: u.Name, Email: u.Email,
		AddressLine1: u.Address.Line1, AddressLine2: u.Address.Line2, AddressCity: u.Address.City, AddressState: u.Address.State, AddressPincode: u.Address.Pincode,
		Status: string(u.Status), TermsAcceptedAt: u.TermsAcceptedAt, ProfileCompleted: u.ProfileCompleted,
		LastLoginAt: u.LastLoginAt, CreatedAt: u.CreatedAt, UpdatedAt: u.UpdatedAt,
	}
}

type otpModel struct {
	ID         string    `gorm:"type:uuid;primaryKey"`
	Mobile     string    `gorm:"size:10;not null;index:idx_otp_mobile_created,priority:1;index:idx_otp_mobile_blocked,priority:1"`
	CodeHash   string    `gorm:"size:64;not null"`
	ExpiresAt  time.Time `gorm:"not null;index"`
	Attempts   int       `gorm:"not null;default:0"`
	ConsumedAt *time.Time
	CreatedAt  time.Time `gorm:"not null;index:idx_otp_mobile_created,priority:2"`
	// BlockedUntil locks the mobile out after the attempts ran out on wrong codes.
	BlockedUntil *time.Time `gorm:"index:idx_otp_mobile_blocked,priority:2"`
}

func (otpModel) TableName() string { return "otp_challenges" }

func (m otpModel) toDomain() *domain.OTPChallenge {
	return &domain.OTPChallenge{ID: m.ID, Mobile: domain.Mobile(m.Mobile), CodeHash: m.CodeHash, ExpiresAt: m.ExpiresAt, Attempts: m.Attempts, ConsumedAt: m.ConsumedAt, CreatedAt: m.CreatedAt, BlockedUntil: m.BlockedUntil}
}

func otpFrom(c *domain.OTPChallenge) otpModel {
	return otpModel{ID: c.ID, Mobile: c.Mobile.String(), CodeHash: c.CodeHash, ExpiresAt: c.ExpiresAt, Attempts: c.Attempts, ConsumedAt: c.ConsumedAt, CreatedAt: c.CreatedAt, BlockedUntil: c.BlockedUntil}
}

type refreshTokenModel struct {
	ID        string    `gorm:"type:uuid;primaryKey"`
	UserID    string    `gorm:"type:uuid;not null;index"`
	TokenHash string    `gorm:"size:64;not null;uniqueIndex"`
	FamilyID  string    `gorm:"type:uuid;index"`
	ExpiresAt time.Time `gorm:"not null"`
	RevokedAt *time.Time
	CreatedAt time.Time  `gorm:"not null"`
	LoginAt   *time.Time // when the login began; null on rows from before it was recorded (the migration adds it nullable)
}

func (refreshTokenModel) TableName() string { return "refresh_tokens" }

func (m refreshTokenModel) toPort() *port.RefreshToken {
	return &port.RefreshToken{ID: m.ID, UserID: m.UserID, TokenHash: m.TokenHash, FamilyID: m.FamilyID, ExpiresAt: m.ExpiresAt, RevokedAt: m.RevokedAt, CreatedAt: m.CreatedAt, LoginAt: derefTime(m.LoginAt)}
}

type walletModel struct {
	UserID         string `gorm:"type:uuid;primaryKey"`
	Balance        int64  `gorm:"not null;default:0;check:balance >= 0"`
	TotalEarned    int64  `gorm:"not null;default:0"`
	TotalSpent     int64  `gorm:"not null;default:0"`
	ValidCodeCount int    `gorm:"not null;default:0"`
	UpdatedAt      time.Time
}

func (walletModel) TableName() string { return "wallets" }

func (m walletModel) toDomain() *domain.Wallet {
	return &domain.Wallet{UserID: m.UserID, Balance: m.Balance, TotalEarned: m.TotalEarned, TotalSpent: m.TotalSpent, ValidCodeCount: m.ValidCodeCount, UpdatedAt: m.UpdatedAt}
}

func walletFrom(w *domain.Wallet) walletModel {
	return walletModel{UserID: w.UserID, Balance: w.Balance, TotalEarned: w.TotalEarned, TotalSpent: w.TotalSpent, ValidCodeCount: w.ValidCodeCount, UpdatedAt: w.UpdatedAt}
}

type walletEntryModel struct {
	ID           string    `gorm:"type:uuid;primaryKey"`
	UserID       string    `gorm:"type:uuid;not null;index:idx_entries_user_kind,priority:1;index:idx_entries_created"`
	Kind         string    `gorm:"size:8;not null;index:idx_entries_user_kind,priority:2"`
	Amount       int64     `gorm:"not null;check:amount > 0"`
	Reason       string    `gorm:"size:32;not null"`
	RefType      string    `gorm:"size:32"`
	RefID        string    `gorm:"size:64"`
	BalanceAfter int64     `gorm:"not null"`
	CreatedAt    time.Time `gorm:"not null;index:idx_entries_user_kind,priority:3;index:idx_entries_created"`
}

func (walletEntryModel) TableName() string { return "wallet_entries" }

func (m walletEntryModel) toDomain() domain.WalletEntry {
	return domain.WalletEntry{ID: m.ID, UserID: m.UserID, Kind: domain.EntryKind(m.Kind), Amount: m.Amount, Reason: domain.EntryReason(m.Reason), RefType: m.RefType, RefID: m.RefID, BalanceAfter: m.BalanceAfter, CreatedAt: m.CreatedAt}
}

type redemptionModel struct {
	ID             string `gorm:"type:uuid;primaryKey"`
	UserID         string `gorm:"type:uuid;not null;index:idx_red_user_day,priority:1;uniqueIndex:ux_red_user_key,priority:1,where:idempotency_key <> ''"`
	CodeHash       string `gorm:"size:64;not null;uniqueIndex:ux_red_code_live,where:status IN ('pending'\\,'valid')"`
	CodeMask       string `gorm:"size:32"`
	Status         string `gorm:"size:16;not null;index:idx_red_status_created,priority:1"`
	Sequence       int    `gorm:"not null;default:0"`
	Coins          int64  `gorm:"not null;default:0"`
	ISTDay         string `gorm:"column:ist_day;size:10;not null;index:idx_red_user_day,priority:2"`
	IdempotencyKey string `gorm:"size:100;uniqueIndex:ux_red_user_key,priority:2"`
	MixRedeemedAt  *time.Time
	// LimitsClearedAt is set by the ops reset: the entry stays on record but no longer counts towards the daily limits.
	LimitsClearedAt *time.Time
	CreatedAt       time.Time `gorm:"not null;index:idx_red_status_created,priority:2"`
	UpdatedAt       time.Time `gorm:"not null"`
}

func (redemptionModel) TableName() string { return "code_redemptions" }

func (m redemptionModel) toDomain() *domain.Redemption {
	return &domain.Redemption{
		ID: m.ID, UserID: m.UserID, CodeHash: m.CodeHash, CodeMask: m.CodeMask, Status: domain.RedemptionStatus(m.Status),
		Sequence: m.Sequence, Coins: m.Coins, ISTDay: m.ISTDay, IdempotencyKey: m.IdempotencyKey, MixRedeemedAt: m.MixRedeemedAt,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

func redemptionFrom(r *domain.Redemption) redemptionModel {
	return redemptionModel{
		ID: r.ID, UserID: r.UserID, CodeHash: r.CodeHash, CodeMask: r.CodeMask, Status: string(r.Status), Sequence: r.Sequence,
		Coins: r.Coins, ISTDay: r.ISTDay, IdempotencyKey: r.IdempotencyKey, MixRedeemedAt: r.MixRedeemedAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

type partnerModel struct {
	ID               string            `gorm:"type:uuid;primaryKey"`
	Slug             string            `gorm:"size:60;not null;uniqueIndex"`
	Name             string            `gorm:"size:120;not null"`
	LogoURL          string            `gorm:"size:500"`
	OrderURL         string            `gorm:"size:500"`
	BrandColor       string            `gorm:"size:16"`
	ShowLowStock     bool              `gorm:"not null;default:true"`
	Active           bool              `gorm:"not null;default:true"`
	CouponFileLayout map[string]string `gorm:"serializer:json;type:jsonb"`
	CreatedAt        time.Time         `gorm:"not null"`
	UpdatedAt        time.Time         `gorm:"not null"`
}

func (partnerModel) TableName() string { return "partners" }

func (m partnerModel) toDomain() *domain.Partner {
	return &domain.Partner{ID: m.ID, Slug: m.Slug, Name: m.Name, LogoURL: m.LogoURL, OrderURL: m.OrderURL, BrandColor: m.BrandColor, ShowLowStock: m.ShowLowStock, Active: m.Active, CouponFileLayout: m.CouponFileLayout, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}

func partnerFrom(p *domain.Partner) partnerModel {
	return partnerModel{ID: p.ID, Slug: p.Slug, Name: p.Name, LogoURL: p.LogoURL, OrderURL: p.OrderURL, BrandColor: p.BrandColor, ShowLowStock: p.ShowLowStock, Active: p.Active, CouponFileLayout: p.CouponFileLayout, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt}
}

type rewardModel struct {
	ID              string `gorm:"type:uuid;primaryKey"`
	Number          int64  `gorm:"->;autoIncrement;uniqueIndex"` // RW-0012 in reports; database-assigned, never written
	PartnerID       string `gorm:"type:uuid;not null;index"`
	Name            string `gorm:"size:120;not null"`
	Tier            string `gorm:"size:8;not null;index"`
	OfferText       string `gorm:"size:300;not null"`
	Subtitle        string `gorm:"size:120"`
	MinimumOrder    string `gorm:"size:120"`
	FaceValueINR    int64  `gorm:"column:face_value_inr;not null"`
	CouponsPerClaim int    `gorm:"not null;default:1"`
	CoinCost        int64  `gorm:"not null;index"`
	DailyLimit      *int
	MonthlyLimit    *int
	Terms           string    `gorm:"type:text"`
	ImageURL        string    `gorm:"size:500"`
	Regions         string    `gorm:"size:64;not null;default:''"` // comma-separated region groups; empty is All India
	StartsAt        time.Time `gorm:"not null"`
	EndsAt          time.Time `gorm:"not null"`
	Status          string    `gorm:"size:8;not null;default:active"`
	LowStockLevel   int       `gorm:"not null;default:0"`
	SortOrder       int       `gorm:"not null;default:0"`
	CreatedAt       time.Time `gorm:"not null"`
	UpdatedAt       time.Time `gorm:"not null"`
}

func (rewardModel) TableName() string { return "rewards" }

func (m rewardModel) toDomain() *domain.Reward {
	return &domain.Reward{
		ID: m.ID, Number: m.Number, PartnerID: m.PartnerID, Name: m.Name, Tier: domain.Tier(m.Tier), OfferText: m.OfferText, Subtitle: m.Subtitle, MinimumOrder: m.MinimumOrder, FaceValueINR: m.FaceValueINR,
		CouponsPerClaim: m.CouponsPerClaim, CoinCost: m.CoinCost, DailyLimit: m.DailyLimit, MonthlyLimit: m.MonthlyLimit, Terms: m.Terms, ImageURL: m.ImageURL, Regions: splitRegions(m.Regions),
		StartsAt: m.StartsAt, EndsAt: m.EndsAt, Status: domain.RewardStatus(m.Status), LowStockLevel: m.LowStockLevel, SortOrder: m.SortOrder,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

func rewardFrom(r *domain.Reward) rewardModel {
	return rewardModel{
		ID: r.ID, PartnerID: r.PartnerID, Name: r.Name, Tier: string(r.Tier), OfferText: r.OfferText, Subtitle: r.Subtitle, MinimumOrder: r.MinimumOrder, FaceValueINR: r.FaceValueINR,
		CouponsPerClaim: r.CouponsPerClaim, CoinCost: r.CoinCost, DailyLimit: r.DailyLimit, MonthlyLimit: r.MonthlyLimit, Terms: r.Terms, ImageURL: r.ImageURL, Regions: joinRegions(r.Regions),
		StartsAt: r.StartsAt, EndsAt: r.EndsAt, Status: string(r.Status), LowStockLevel: r.LowStockLevel, SortOrder: r.SortOrder,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func splitRegions(s string) []domain.RegionGroup {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]domain.RegionGroup, len(parts))
	for i, p := range parts {
		out[i] = domain.RegionGroup(p)
	}
	return out
}

func joinRegions(g []domain.RegionGroup) string {
	parts := make([]string, len(g))
	for i, v := range g {
		parts[i] = string(v)
	}
	return strings.Join(parts, ",")
}

type couponModel struct {
	ID        string    `gorm:"type:uuid;primaryKey"`
	RewardID  string    `gorm:"type:uuid;not null;index:idx_coupon_issue,priority:1"`
	PartnerID string    `gorm:"type:uuid;not null;uniqueIndex:ux_coupon_partner_code,priority:1"`
	BatchID   string    `gorm:"type:uuid;index"`
	Code      string    `gorm:"size:64;not null;uniqueIndex:ux_coupon_partner_code,priority:2;index"`
	Status    string    `gorm:"size:10;not null;index:idx_coupon_issue,priority:2"`
	ExpiresAt time.Time `gorm:"index:idx_coupon_issue,priority:3"`
	IssuedTo  *string   `gorm:"type:uuid;index"`
	IssuedAt  *time.Time
	ClaimID   *string `gorm:"type:uuid;index"`
	RemovalID *string `gorm:"type:uuid;index"`
	RemovedAt *time.Time
	CreatedAt time.Time `gorm:"not null"`
}

func (couponModel) TableName() string { return "coupons" }

func (m couponModel) toDomain() domain.Coupon {
	return domain.Coupon{
		ID: m.ID, RewardID: m.RewardID, PartnerID: m.PartnerID, BatchID: m.BatchID, Code: m.Code, Status: domain.CouponStatus(m.Status),
		ExpiresAt: m.ExpiresAt, IssuedTo: deref(m.IssuedTo), IssuedAt: m.IssuedAt, ClaimID: deref(m.ClaimID), RemovalID: deref(m.RemovalID),
		RemovedAt: m.RemovedAt, CreatedAt: m.CreatedAt,
	}
}

func couponFrom(c domain.Coupon) couponModel {
	return couponModel{ID: c.ID, RewardID: c.RewardID, PartnerID: c.PartnerID, BatchID: c.BatchID, Code: c.Code, Status: string(c.Status), ExpiresAt: c.ExpiresAt, CreatedAt: c.CreatedAt}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

type batchModel struct {
	ID          string  `gorm:"type:uuid;primaryKey"`
	RewardID    *string `gorm:"type:uuid;index"`
	PartnerID   string  `gorm:"type:uuid;not null"`
	FileName    string  `gorm:"size:255"`
	Status      string  `gorm:"size:12;not null"`
	TotalRows   int
	ValidRows   int
	ErrorRows   int
	Errors      []domain.RowError    `gorm:"serializer:json;type:jsonb"`
	Samples     []domain.SampleRow   `gorm:"serializer:json;type:jsonb"`
	Rewards     []domain.BatchReward `gorm:"serializer:json;type:jsonb"`
	UploadedBy  *string              `gorm:"type:uuid"`
	Source      string               `gorm:"size:8;not null;default:file"`
	FeedID      *string              `gorm:"type:uuid"`
	CreatedAt   time.Time            `gorm:"not null;index"`
	PublishedAt *time.Time
}

func (batchModel) TableName() string { return "coupon_batches" }

func (m batchModel) toDomain() *domain.CouponBatch {
	return &domain.CouponBatch{
		ID: m.ID, RewardID: deref(m.RewardID), PartnerID: m.PartnerID, FileName: m.FileName, Status: domain.BatchStatus(m.Status),
		TotalRows: m.TotalRows, ValidRows: m.ValidRows, ErrorRows: m.ErrorRows, Errors: m.Errors, Samples: m.Samples, Rewards: m.Rewards,
		UploadedBy: deref(m.UploadedBy), Source: domain.BatchSource(m.Source), FeedID: deref(m.FeedID),
		CreatedAt: m.CreatedAt, PublishedAt: m.PublishedAt,
	}
}

func batchFrom(b *domain.CouponBatch) batchModel {
	source := string(b.Source)
	if source == "" {
		source = string(domain.SourceFile)
	}
	return batchModel{
		ID: b.ID, RewardID: nilIfEmpty(b.RewardID), PartnerID: b.PartnerID, FileName: b.FileName, Status: string(b.Status), TotalRows: b.TotalRows,
		ValidRows: b.ValidRows, ErrorRows: b.ErrorRows, Errors: b.Errors, Samples: b.Samples, Rewards: b.Rewards, UploadedBy: nilIfEmpty(b.UploadedBy),
		Source: source, FeedID: nilIfEmpty(b.FeedID), CreatedAt: b.CreatedAt, PublishedAt: b.PublishedAt,
	}
}

// nilIfEmpty stores an absent reference as NULL, since a uuid column rejects the empty string.
func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

type removalModel struct {
	ID          string `gorm:"type:uuid;primaryKey"`
	Scope       string `gorm:"size:10;not null"`
	ScopeRef    string `gorm:"size:100;not null"`
	Removed     int
	PerformedBy string `gorm:"type:uuid"`
	CreatedAt   time.Time
	UndoneAt    *time.Time
}

func (removalModel) TableName() string { return "coupon_removals" }

func (m removalModel) toDomain() *domain.CouponRemoval {
	return &domain.CouponRemoval{ID: m.ID, Scope: domain.RemovalScope(m.Scope), ScopeRef: m.ScopeRef, Removed: m.Removed, PerformedBy: m.PerformedBy, CreatedAt: m.CreatedAt, UndoneAt: m.UndoneAt}
}

func removalFrom(r *domain.CouponRemoval) removalModel {
	return removalModel{ID: r.ID, Scope: string(r.Scope), ScopeRef: r.ScopeRef, Removed: r.Removed, PerformedBy: r.PerformedBy, CreatedAt: r.CreatedAt, UndoneAt: r.UndoneAt}
}

type deliveryModel struct {
	ID             string    `gorm:"type:uuid;primaryKey"`
	NotificationID string    `gorm:"type:uuid;not null;index:idx_delivery_notification,priority:1"`
	Attempt        int       `gorm:"not null"`
	Channel        string    `gorm:"size:10;not null"`
	Outcome        string    `gorm:"size:10;not null"`
	Devices        int       `gorm:"not null"`
	Delivered      int       `gorm:"not null"`
	Error          string    `gorm:"size:500;not null;default:''"`
	CreatedAt      time.Time `gorm:"not null;index:idx_delivery_notification,priority:2"`
}

func (deliveryModel) TableName() string { return "notification_deliveries" }

func (m deliveryModel) toDomain() domain.NotificationDelivery {
	return domain.NotificationDelivery{
		ID: m.ID, NotificationID: m.NotificationID, Attempt: m.Attempt, Channel: domain.DeliveryChannel(m.Channel),
		Outcome: domain.DeliveryOutcome(m.Outcome), Devices: m.Devices, Delivered: m.Delivered, Error: m.Error, CreatedAt: m.CreatedAt,
	}
}

func deliveryFrom(d *domain.NotificationDelivery) deliveryModel {
	return deliveryModel{
		ID: d.ID, NotificationID: d.NotificationID, Attempt: d.Attempt, Channel: string(d.Channel), Outcome: string(d.Outcome),
		Devices: d.Devices, Delivered: d.Delivered, Error: d.Error, CreatedAt: d.CreatedAt,
	}
}

type claimModel struct {
	ID             string    `gorm:"type:uuid;primaryKey"`
	Number         int64     `gorm:"->;autoIncrement;uniqueIndex"` // the running number in the Claim ID and Loot set ID; database-assigned
	UserID         string    `gorm:"type:uuid;not null;index:idx_claims_user_reward,priority:1;uniqueIndex:ux_claims_user_key,priority:1;uniqueIndex:ux_claims_one_loot,where:tier = 'loot'"`
	RewardID       string    `gorm:"type:uuid;not null;index:idx_claims_user_reward,priority:2"`
	PartnerID      string    `gorm:"type:uuid;not null"`
	Tier           string    `gorm:"size:8;not null"`
	CoinCost       int64     `gorm:"not null"`
	IdempotencyKey string    `gorm:"size:100;not null;uniqueIndex:ux_claims_user_key,priority:2"`
	CreatedAt      time.Time `gorm:"not null;index:idx_claims_user_reward,priority:3"`
}

func (claimModel) TableName() string { return "claims" }

func (m claimModel) toDomain() *domain.Claim {
	return &domain.Claim{ID: m.ID, Number: m.Number, UserID: m.UserID, RewardID: m.RewardID, PartnerID: m.PartnerID, Tier: domain.Tier(m.Tier), CoinCost: m.CoinCost, IdempotencyKey: m.IdempotencyKey, CreatedAt: m.CreatedAt}
}

func claimFrom(c *domain.Claim) claimModel {
	return claimModel{ID: c.ID, UserID: c.UserID, RewardID: c.RewardID, PartnerID: c.PartnerID, Tier: string(c.Tier), CoinCost: c.CoinCost, IdempotencyKey: c.IdempotencyKey, CreatedAt: c.CreatedAt}
}

type streakModel struct {
	UserID  string `gorm:"type:uuid;primaryKey"`
	Current int    `gorm:"not null;default:0"`
	Longest int    `gorm:"not null;default:0"`
	LastDay string `gorm:"size:10"`
	RunID   int    `gorm:"not null;default:0"`
}

func (streakModel) TableName() string { return "streaks" }

type streakAwardModel struct {
	ID        uint      `gorm:"primaryKey;autoIncrement"`
	UserID    string    `gorm:"type:uuid;not null;uniqueIndex:ux_streak_award,priority:1"`
	RunID     int       `gorm:"not null;uniqueIndex:ux_streak_award,priority:2"`
	Milestone int       `gorm:"not null;uniqueIndex:ux_streak_award,priority:3"`
	Bonus     int64     `gorm:"not null"`
	CreatedAt time.Time `gorm:"not null"`
}

func (streakAwardModel) TableName() string { return "streak_awards" }

type deviceModel struct {
	ID        string    `gorm:"type:uuid;primaryKey"`
	UserID    string    `gorm:"type:uuid;not null;index"`
	Token     string    `gorm:"size:4096;not null;uniqueIndex:ux_device_token,length:255"`
	Platform  string    `gorm:"size:16"`
	CreatedAt time.Time `gorm:"not null"`
	LastSeen  time.Time `gorm:"not null"`
}

func (deviceModel) TableName() string { return "device_tokens" }

type profileAnswerModel struct {
	UserID    string    `gorm:"type:uuid;primaryKey"`
	Question  string    `gorm:"size:40;primaryKey"`
	Value     string    `gorm:"size:40;not null"`
	UpdatedAt time.Time `gorm:"not null"`
}

func (profileAnswerModel) TableName() string { return "profile_answers" }

type notificationModel struct {
	ID        string            `gorm:"type:uuid;primaryKey"`
	UserID    string            `gorm:"type:uuid;not null;index"`
	Kind      string            `gorm:"size:24;not null"`
	Title     string            `gorm:"size:200"`
	Body      string            `gorm:"size:500"`
	Data      map[string]string `gorm:"serializer:json;type:jsonb"`
	DedupeKey string            `gorm:"size:200;not null;uniqueIndex"`
	Status    string            `gorm:"size:10;not null;index:idx_notif_due,priority:1"`
	Attempts  int               `gorm:"not null;default:0"`
	SendAfter time.Time         `gorm:"not null;index:idx_notif_due,priority:2"`
	SentAt    *time.Time
	CreatedAt time.Time `gorm:"not null"`
}

func (notificationModel) TableName() string { return "notifications" }

func (m notificationModel) toDomain() domain.Notification {
	return domain.Notification{
		ID: m.ID, UserID: m.UserID, Kind: domain.NotificationKind(m.Kind), Title: m.Title, Body: m.Body, Data: m.Data, DedupeKey: m.DedupeKey,
		Status: domain.NotificationStatus(m.Status), Attempts: m.Attempts, SendAfter: m.SendAfter, SentAt: m.SentAt, CreatedAt: m.CreatedAt,
	}
}

func notificationFrom(n *domain.Notification) notificationModel {
	return notificationModel{
		ID: n.ID, UserID: n.UserID, Kind: string(n.Kind), Title: n.Title, Body: n.Body, Data: n.Data, DedupeKey: n.DedupeKey,
		Status: string(n.Status), Attempts: n.Attempts, SendAfter: n.SendAfter, SentAt: n.SentAt, CreatedAt: n.CreatedAt,
	}
}

type adminModel struct {
	ID           string `gorm:"type:uuid;primaryKey"`
	Email        string `gorm:"size:254;not null;uniqueIndex"`
	Name         string `gorm:"size:120"`
	PasswordHash string `gorm:"size:120;not null"`
	Role         string `gorm:"size:20;not null"`
	Active       bool   `gorm:"not null;default:true"`
	LastLoginAt  *time.Time
	CreatedAt    time.Time `gorm:"not null"`
}

func (adminModel) TableName() string { return "admin_users" }

func (m adminModel) toDomain() *domain.AdminUser {
	return &domain.AdminUser{ID: m.ID, Email: m.Email, Name: m.Name, PasswordHash: m.PasswordHash, Role: domain.Role(m.Role), Active: m.Active, LastLoginAt: m.LastLoginAt, CreatedAt: m.CreatedAt}
}

func adminFrom(a *domain.AdminUser) adminModel {
	return adminModel{ID: a.ID, Email: a.Email, Name: a.Name, PasswordHash: a.PasswordHash, Role: string(a.Role), Active: a.Active, LastLoginAt: a.LastLoginAt, CreatedAt: a.CreatedAt}
}

type auditModel struct {
	ID         string         `gorm:"type:uuid;primaryKey"`
	ActorID    string         `gorm:"type:uuid;index"`
	ActorEmail string         `gorm:"size:254"`
	Action     string         `gorm:"size:60;not null"`
	EntityType string         `gorm:"size:40;index"`
	EntityID   string         `gorm:"size:64"`
	Metadata   map[string]any `gorm:"serializer:json;type:jsonb"`
	CreatedAt  time.Time      `gorm:"not null;index"`
}

func (auditModel) TableName() string { return "audit_logs" }

type flagModel struct {
	ID          string         `gorm:"type:uuid;primaryKey"`
	Kind        string         `gorm:"size:30;not null;uniqueIndex:ux_flag_open,priority:1,where:status = 'open'"`
	SubjectType string         `gorm:"size:20;not null"`
	SubjectRef  string         `gorm:"size:100;not null;uniqueIndex:ux_flag_open,priority:2,where:status = 'open'"`
	Details     map[string]any `gorm:"serializer:json;type:jsonb"`
	Status      string         `gorm:"size:10;not null;index"`
	ReviewedBy  *string        `gorm:"type:uuid"`
	ReviewedAt  *time.Time
	Note        string    `gorm:"size:1000"`
	CreatedAt   time.Time `gorm:"not null;index"`
}

func (flagModel) TableName() string { return "fraud_flags" }

type settingModel struct {
	Key       string `gorm:"size:60;primaryKey"`
	Value     string `gorm:"type:text"`
	UpdatedAt time.Time
}

func (settingModel) TableName() string { return "settings" }

type counterModel struct {
	ISTDay string `gorm:"column:ist_day;size:10;primaryKey"`
	Metric string `gorm:"size:80;primaryKey"`
	Count  int64  `gorm:"not null;default:0"`
}

func (counterModel) TableName() string { return "metric_counters" }

type feedModel struct {
	ID              string  `gorm:"type:uuid;primaryKey"`
	PartnerID       string  `gorm:"type:uuid;not null;index"`
	RewardID        *string `gorm:"type:uuid"`
	Name            string  `gorm:"size:120;not null"`
	URL             string  `gorm:"size:1000;not null"`
	AccessKeySealed string  `gorm:"type:text;not null"`
	Active          bool    `gorm:"not null;default:true"`
	LastSyncedAt    *time.Time
	LastError       string    `gorm:"size:500"`
	LastNew         int       `gorm:"not null;default:0"`
	CreatedBy       *string   `gorm:"type:uuid"`
	CreatedAt       time.Time `gorm:"not null"`
}

func (feedModel) TableName() string { return "voucher_feeds" }

func (m feedModel) toDomain() *domain.VoucherFeed {
	return &domain.VoucherFeed{
		ID: m.ID, PartnerID: m.PartnerID, RewardID: deref(m.RewardID), Name: m.Name, URL: m.URL, AccessKeySealed: m.AccessKeySealed,
		Active: m.Active, LastSyncedAt: m.LastSyncedAt, LastError: m.LastError, LastNew: m.LastNew, CreatedBy: deref(m.CreatedBy), CreatedAt: m.CreatedAt,
	}
}

func feedFrom(f *domain.VoucherFeed) feedModel {
	return feedModel{
		ID: f.ID, PartnerID: f.PartnerID, RewardID: nilIfEmpty(f.RewardID), Name: f.Name, URL: f.URL, AccessKeySealed: f.AccessKeySealed,
		Active: f.Active, LastSyncedAt: f.LastSyncedAt, LastError: f.LastError, LastNew: f.LastNew, CreatedBy: nilIfEmpty(f.CreatedBy), CreatedAt: f.CreatedAt,
	}
}

// derefTime is the zero time for a null column.
func derefTime(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}
