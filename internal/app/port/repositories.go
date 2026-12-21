package port

import (
	"context"
	"time"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// ErrCodeAlreadyHeld is returned by RedemptionRepository.Create when another pending or valid entry holds the code.
var ErrCodeAlreadyHeld = domain.Conflict(domain.CodeConflict, "code is already held by another entry")

type Page struct {
	Limit  int
	Offset int
}

type UserRepository interface {
	GetByID(ctx context.Context, id string) (*domain.User, error)
	GetByMobile(ctx context.Context, m domain.Mobile) (*domain.User, error)
	// GetOrCreate returns the user for the mobile, creating a blank one on first login.
	GetOrCreate(ctx context.Context, m domain.Mobile, now time.Time) (user *domain.User, created bool, err error)
	Save(ctx context.Context, u *domain.User) error
}

type OTPRepository interface {
	Create(ctx context.Context, c *domain.OTPChallenge) error
	Latest(ctx context.Context, m domain.Mobile) (*domain.OTPChallenge, error)
	CountSince(ctx context.Context, m domain.Mobile, since time.Time) (int, error)
	// ActiveBlock is when the mobile's lockout after too many wrong codes ends; nil when it is not locked out.
	ActiveBlock(ctx context.Context, m domain.Mobile, now time.Time) (*time.Time, error)
	Save(ctx context.Context, c *domain.OTPChallenge) error
	Delete(ctx context.Context, id string) error
	DeleteExpired(ctx context.Context, before time.Time) (int64, error)
}

type RefreshToken struct {
	ID        string
	UserID    string
	TokenHash string
	// FamilyID names one login. Every rotation of its refresh token keeps the family, and the access tokens carry it, so
	// logging out (or in again elsewhere) ends the whole session at once.
	FamilyID  string
	ExpiresAt time.Time
	RevokedAt *time.Time
	CreatedAt time.Time
	// LoginAt is when the login this token belongs to began. Every rotation carries it forward, so a login can be ended at a
	// fixed time after it started however often it was refreshed. Zero on tokens issued before this was recorded.
	LoginAt time.Time
}

type RefreshTokenRepository interface {
	// FamilyActive reports whether the login still has an unrevoked, unexpired refresh token.
	FamilyActive(ctx context.Context, familyID string, now time.Time) (bool, error)
	// RevokeFamily ends every refresh token of one login.
	RevokeFamily(ctx context.Context, familyID string, now time.Time) error
	Create(ctx context.Context, t *RefreshToken) error
	GetByHash(ctx context.Context, hash string) (*RefreshToken, error)
	Revoke(ctx context.Context, id string, now time.Time) error
	RevokeAllForUser(ctx context.Context, userID string, now time.Time) error
}

type EntryFilter struct {
	Kind *domain.EntryKind
	Page
}

type WalletRepository interface {
	// Lock returns the wallet under a row lock, creating it if missing; hold it for the whole transaction.
	Lock(ctx context.Context, userID string) (*domain.Wallet, error)
	Get(ctx context.Context, userID string) (*domain.Wallet, error)
	Save(ctx context.Context, w *domain.Wallet) error
	AddEntry(ctx context.Context, e *domain.WalletEntry) error
	Entries(ctx context.Context, userID string, f EntryFilter) ([]domain.WalletEntry, int64, error)
}

type RedemptionRepository interface {
	// Create inserts a pending entry, or returns ErrCodeAlreadyHeld if the code is pending or valid elsewhere.
	Create(ctx context.Context, r *domain.Redemption) error
	GetByIdempotencyKey(ctx context.Context, userID, key string) (*domain.Redemption, error)
	Get(ctx context.Context, id string) (*domain.Redemption, error)
	Save(ctx context.Context, r *domain.Redemption) error
	// CountCommitted counts a user's pending and valid entries in a window: both occupy a slot under the daily and
	// monthly caps.
	CountCommitted(ctx context.Context, userID string, w domain.CommittedWindow) (int, error)
	// InvalidAttemptsSince lists the user's rejected attempts (invalid, used, ineligible) made at or after since.
	InvalidAttemptsSince(ctx context.Context, userID string, since time.Time) ([]domain.InvalidAttempt, error)
	// FindLive returns the pending or valid entry that currently holds a code, or domain not-found.
	FindLive(ctx context.Context, codeHash string) (*domain.Redemption, error)
	StalePending(ctx context.Context, before time.Time, limit int) ([]domain.Redemption, error)
	LastValidAt(ctx context.Context, userID string) (*time.Time, error)
	// ClearLimits marks the user's entries of istDay, and those made since the block window opened, as no longer counting
	// towards the daily limits; it returns how many entries it marked.
	ClearLimits(ctx context.Context, userID, istDay string, since, now time.Time) (int64, error)
}

type PartnerRepository interface {
	Create(ctx context.Context, p *domain.Partner) error
	Save(ctx context.Context, p *domain.Partner) error
	GetByID(ctx context.Context, id string) (*domain.Partner, error)
	List(ctx context.Context, activeOnly bool) ([]domain.Partner, error)
	Delete(ctx context.Context, id string) error
}

type RewardFilter struct {
	PartnerID  string
	Tier       domain.Tier
	LiveAt     *time.Time
	ActiveOnly bool
}

type RewardRepository interface {
	Create(ctx context.Context, r *domain.Reward) error
	Save(ctx context.Context, r *domain.Reward) error
	GetByID(ctx context.Context, id string) (*domain.Reward, error)
	List(ctx context.Context, f RewardFilter) ([]domain.Reward, error)
	Delete(ctx context.Context, id string) error
	// LootsForPartner lists the partner's live Loot rewards (one per region set), for the caller to pick the one offered to them.
	LootsForPartner(ctx context.Context, partnerID string, now time.Time) ([]domain.Reward, error)
	// UnlockedBetween lists live rewards whose coin cost lies in (from, to], i.e. newly affordable.
	UnlockedBetween(ctx context.Context, from, to int64, now time.Time) ([]domain.Reward, error)
}

type CouponFilter struct {
	RewardID  string
	PartnerID string
	BatchID   string
	ClaimID   string
	Status    domain.CouponStatus
	Page
}

// Win is a coupon a user has claimed, joined with what the My wins page needs to show.
type Win struct {
	CouponID        string
	ClaimNumber     int64 // with ClaimCreatedAt, builds the Claim ID the admin report shows
	ClaimCreatedAt  time.Time
	PartnerSlug     string
	Subtitle        string
	MinimumOrder    string
	PointsPaid      int64
	Code            string
	ClaimID         string
	RewardID        string
	RewardName      string
	OfferText       string
	Terms           string
	Tier            domain.Tier
	FaceValue       int64
	PartnerID       string
	PartnerName     string
	PartnerLogo     string
	PartnerOrderURL string
	ImageURL        string
	IssuedAt        time.Time
	ExpiresAt       time.Time
}

type StockRow struct {
	RewardID      string
	RewardName    string
	PartnerID     string
	PartnerName   string
	Tier          domain.Tier
	Available     int
	ExpiringSoon  int
	LowStockLevel int
	AvgDailyUse   float64
}

type CouponRepository interface {
	InsertStaged(ctx context.Context, coupons []domain.Coupon) error
	ExistingCodes(ctx context.Context, partnerID string, codes []string) (map[string]bool, error)
	Publish(ctx context.Context, batchID string) (int64, error)
	DeleteStaged(ctx context.Context, batchID string) (int64, error)
	// CountIssued counts the reward's coupons a user has claimed.
	CountIssued(ctx context.Context, rewardID string) (int64, error)
	// DeleteByReward removes every coupon of a reward in any status; only the catalogue clean-up uses it.
	DeleteByReward(ctx context.Context, rewardID string) (int64, error)
	// Issue locks and hands out n available coupons of a reward; fewer than n means not enough stock.
	Issue(ctx context.Context, rewardID string, n int, issuableAfter time.Time, userID, claimID string, now time.Time) ([]domain.Coupon, error)
	StockByReward(ctx context.Context, rewardIDs []string, issuableAfter time.Time) (map[string]int, error)
	// NextExpiryByReward is, per reward, the expiry of the voucher the next claim receives: Issue hands out the
	// earliest-expiring available voucher first. A reward with no issuable stock is absent from the map.
	NextExpiryByReward(ctx context.Context, rewardIDs []string, issuableAfter time.Time) (map[string]time.Time, error)
	StockRows(ctx context.Context, now time.Time) ([]StockRow, error)
	Wins(ctx context.Context, userID string, p Page) (wins []Win, total int64, err error)
	Search(ctx context.Context, f CouponFilter) ([]domain.Coupon, int64, error)
	GetByCode(ctx context.Context, partnerID, code string) (*domain.Coupon, error)
	FindByCode(ctx context.Context, code string) ([]domain.Coupon, error)
	Remove(ctx context.Context, scope domain.RemovalScope, ref string, removalID string, now time.Time) (int64, error)
	Undo(ctx context.Context, removalID string, now time.Time) (int64, error)
	SweepExpired(ctx context.Context, now time.Time) (int64, error)
	ExpiringBefore(ctx context.Context, before, now time.Time) (int, error)
}

type BatchRepository interface {
	Create(ctx context.Context, b *domain.CouponBatch) error
	Save(ctx context.Context, b *domain.CouponBatch) error
	Get(ctx context.Context, id string) (*domain.CouponBatch, error)
	List(ctx context.Context, rewardID string, p Page) ([]domain.CouponBatch, int64, error)
	Delete(ctx context.Context, id string) error
	// DeleteByReward removes the batches uploaded for one reward; DeleteByPartner those of a partner being removed.
	DeleteByReward(ctx context.Context, rewardID string) (int64, error)
	DeleteByPartner(ctx context.Context, partnerID string) (int64, error)
}

type VoucherFeedRepository interface {
	Create(ctx context.Context, f *domain.VoucherFeed) error
	Save(ctx context.Context, f *domain.VoucherFeed) error
	Get(ctx context.Context, id string) (*domain.VoucherFeed, error)
	List(ctx context.Context, activeOnly bool) ([]domain.VoucherFeed, error)
	Delete(ctx context.Context, id string) error
}

type RemovalRepository interface {
	Create(ctx context.Context, r *domain.CouponRemoval) error
	Save(ctx context.Context, r *domain.CouponRemoval) error
	Get(ctx context.Context, id string) (*domain.CouponRemoval, error)
}

type ClaimRepository interface {
	Create(ctx context.Context, c *domain.Claim) error
	GetByIdempotencyKey(ctx context.Context, userID, key string) (*domain.Claim, error)
	Get(ctx context.Context, id string) (*domain.Claim, error)
	CountSince(ctx context.Context, userID, rewardID string, since time.Time) (int, error)
	// CountAllSince counts every reward the user claimed since a time, for the programme-wide monthly cap.
	CountAllSince(ctx context.Context, userID string, since time.Time) (int, error)
	// DeleteByReward removes a reward's claim records; the wallet ledger keeps the coin movements.
	DeleteByReward(ctx context.Context, rewardID string) (int64, error)
	HasLoot(ctx context.Context, userID string) (bool, error)
	// Describe names claims for wallet history, e.g. "Domino\'s · Flat Rs 50 off", keyed by claim ID.
	Describe(ctx context.Context, ids []string) (map[string]string, error)
	// Refs returns each claim's Claim ID (FL-YYMM-NNNNN, as in the admin report), keyed by claim ID.
	Refs(ctx context.Context, ids []string) (map[string]string, error)
}

type StreakRepository interface {
	Lock(ctx context.Context, userID string) (*domain.Streak, error)
	Get(ctx context.Context, userID string) (*domain.Streak, error)
	Save(ctx context.Context, s *domain.Streak) error
	AddAward(ctx context.Context, userID string, runID, milestone int, bonus int64, now time.Time) error
}

// ProfileAnswerRepository keeps a user's answers to the profile taste questions.
type ProfileAnswerRepository interface {
	// Save inserts or replaces the given answers (question key to value).
	Save(ctx context.Context, userID string, answers map[string]string, now time.Time) error
	List(ctx context.Context, userID string) ([]domain.ProfileAnswer, error)
}

type DeviceRepository interface {
	Upsert(ctx context.Context, d *domain.Device) error
	Delete(ctx context.Context, userID, token string) error
	ListByUser(ctx context.Context, userID string) ([]domain.Device, error)
	Remove(ctx context.Context, token string) error
}

type NotificationFilter struct {
	Status domain.NotificationStatus
	Page
}

type NotificationRepository interface {
	// Enqueue stores a notification unless one with the same dedupe key exists.
	Enqueue(ctx context.Context, n *domain.Notification) error
	Due(ctx context.Context, now time.Time, limit int) ([]domain.Notification, error)
	Get(ctx context.Context, id string) (*domain.Notification, error)
	// Lease claims a pending, due notification for the queue by pushing its send time to until. It reports false when
	// another dispatcher got there first, so one notification is never published twice at once.
	Lease(ctx context.Context, id string, now, until time.Time) (bool, error)
	List(ctx context.Context, f NotificationFilter) ([]domain.Notification, int64, error)
	Save(ctx context.Context, n *domain.Notification) error
	ComeBackCandidates(ctx context.Context, inactiveSince time.Time, limit int) ([]string, error)
}

// PushSignalRepository feeds the push ladder: who can be reached, and what each of them has done lately.
type PushSignalRepository interface {
	// Audience lists, in id order after afterUserID (empty for the first page), the users with at least one device.
	Audience(ctx context.Context, afterUserID string, limit int) ([]string, error)
	Signals(ctx context.Context, userIDs []string, now time.Time) (map[string]*domain.PushSignals, error)
}

type AdminRepository interface {
	Create(ctx context.Context, a *domain.AdminUser) error
	Save(ctx context.Context, a *domain.AdminUser) error
	GetByID(ctx context.Context, id string) (*domain.AdminUser, error)
	GetByEmail(ctx context.Context, email string) (*domain.AdminUser, error)
	List(ctx context.Context) ([]domain.AdminUser, error)
	CountActiveSuperAdmins(ctx context.Context) (int, error)
}

type AuditFilter struct {
	ActorID    string
	EntityType string
	EntityID   string
	Page
}

type AuditRepository interface {
	Add(ctx context.Context, e *domain.AuditEntry) error
	List(ctx context.Context, f AuditFilter) ([]domain.AuditEntry, int64, error)
}

// NotificationDeliveryRepository is the delivery tracker: one row per attempt, never updated.
type NotificationDeliveryRepository interface {
	Record(ctx context.Context, d *domain.NotificationDelivery) error
	// ForNotifications returns the attempts of each notification, oldest first, keyed by notification ID.
	ForNotifications(ctx context.Context, ids []string) (map[string][]domain.NotificationDelivery, error)
}

type FlagFilter struct {
	Status domain.FlagStatus
	Page
}

type FraudRepository interface {
	// Raise stores a flag unless an open one already exists for the same kind and subject.
	Raise(ctx context.Context, f *domain.FraudFlag) (created bool, err error)
	Get(ctx context.Context, id string) (*domain.FraudFlag, error)
	Save(ctx context.Context, f *domain.FraudFlag) error
	List(ctx context.Context, f FlagFilter) ([]domain.FraudFlag, int64, error)
}

type SettingsRepository interface {
	Load(ctx context.Context) (domain.Settings, error)
	Save(ctx context.Context, s domain.Settings) error
}

// Repositories is the full set of stores; a transaction hands out a set bound to that transaction.
type Repositories struct {
	Users          UserRepository
	OTPs           OTPRepository
	RefreshTokens  RefreshTokenRepository
	Wallets        WalletRepository
	Redemptions    RedemptionRepository
	Partners       PartnerRepository
	Rewards        RewardRepository
	Coupons        CouponRepository
	Batches        BatchRepository
	Removals       RemovalRepository
	Claims         ClaimRepository
	Streaks        StreakRepository
	Devices        DeviceRepository
	Notifications  NotificationRepository
	Deliveries     NotificationDeliveryRepository
	PushSignals    PushSignalRepository
	ProfileAnswers ProfileAnswerRepository
	Admins         AdminRepository
	Audit          AuditRepository
	Fraud          FraudRepository
	Settings       SettingsRepository
	Metrics        MetricsRepository
	VoucherReport  VoucherReportRepository
	Feeds          VoucherFeedRepository
}

// Store is the unit-of-work: Repos reads outside a transaction, Atomic runs fn in one.
// A non-nil error from fn rolls everything back.
type Store interface {
	Repos() Repositories
	Atomic(ctx context.Context, fn func(r Repositories) error) error
}
