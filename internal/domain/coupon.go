package domain

import (
	"sort"
	"time"
)

type CouponStatus string

const (
	CouponStaged    CouponStatus = "staged"
	CouponAvailable CouponStatus = "available"
	CouponReserved  CouponStatus = "reserved"
	CouponIssued    CouponStatus = "issued"
	CouponExpired   CouponStatus = "expired"
	CouponRemoved   CouponStatus = "removed"
)

type Coupon struct {
	ID        string
	RewardID  string
	PartnerID string
	BatchID   string
	Code      string
	Status    CouponStatus
	ExpiresAt time.Time
	IssuedTo  string
	IssuedAt  *time.Time
	ClaimID   string
	RemovalID string
	RemovedAt *time.Time
	CreatedAt time.Time
}

// IssuableAfter is the earliest expiry a coupon may have to be handed out: nothing within 7 days of expiring.
func IssuableAfter(now time.Time) time.Time { return now.Add(MinRemainingValidity) }

type BatchStatus string

const (
	BatchStaged    BatchStatus = "staged"
	BatchPublished BatchStatus = "published"
	BatchCancelled BatchStatus = "cancelled"
)

// RowError is one rejected row of an uploaded coupon file.
type RowError struct {
	Row    int    `json:"row"`
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

// SampleRow is one ready voucher of an upload, kept with its file row number so the check page numbers ready and
// rejected rows the same way.
type SampleRow struct {
	Row       int       `json:"row"`
	Code      string    `json:"code"`
	RewardID  string    `json:"reward_id"`
	ExpiresAt time.Time `json:"expires_at"`
}

// BatchSource says where a batch came from: an admin's file, or a QSR's API feed.
type BatchSource string

const (
	SourceFile BatchSource = "file"
	SourceAPI  BatchSource = "api"
)

// BatchReward is how many vouchers of one reward a batch is ready to publish.
type BatchReward struct {
	RewardID   string `json:"reward_id"`
	RewardName string `json:"reward_name"`
	Valid      int    `json:"valid"`
}

type CouponBatch struct {
	ID        string
	RewardID  string // the reward the file was uploaded for; empty when one file spanned several rewards
	PartnerID string
	FileName  string
	Status    BatchStatus
	TotalRows int
	ValidRows int
	ErrorRows int
	Errors    []RowError
	// Samples are the first few ready rows in file order, for the check page.
	Samples []SampleRow
	// Rewards lists the ready-to-publish count per reward, since one file can hold vouchers for several.
	Rewards []BatchReward
	// UploadedBy is the admin; empty for an API batch.
	UploadedBy  string
	Source      BatchSource
	FeedID      string
	CreatedAt   time.Time
	PublishedAt *time.Time
}

type RemovalScope string

const (
	ScopeCode    RemovalScope = "code"
	ScopeBatch   RemovalScope = "batch"
	ScopeReward  RemovalScope = "reward"
	ScopePartner RemovalScope = "partner"
)

func (s RemovalScope) Valid() bool {
	return s == ScopeCode || s == ScopeBatch || s == ScopeReward || s == ScopePartner
}

type CouponRemoval struct {
	ID          string
	Scope       RemovalScope
	ScopeRef    string
	Removed     int
	PerformedBy string
	CreatedAt   time.Time
	UndoneAt    *time.Time
}

// CanUndo is true for seven days after a removal, and only once.
func (r CouponRemoval) CanUndo(now time.Time) error {
	if r.UndoneAt != nil {
		return Conflict(CodeConflict, "this removal was already undone")
	}
	if now.After(r.CreatedAt.Add(RemovalUndoWindow)) {
		return Conflict(CodeRemovalExpired, "removals can only be undone within 7 days")
	}
	return nil
}

type Claim struct {
	ID             string
	Number         int64 // running number behind the Claim ID and Loot set ID; assigned by the store
	UserID         string
	RewardID       string
	PartnerID      string
	Tier           Tier
	CoinCost       int64
	IdempotencyKey string
	CreatedAt      time.Time
}

// EffectiveStatus is the status as of now: an available voucher past its date is expired even before the sweep job
// has moved it.
func (c Coupon) EffectiveStatus(now time.Time) CouponStatus {
	if c.Status == CouponAvailable && !c.ExpiresAt.After(now) {
		return CouponExpired
	}
	return c.Status
}

// CouponEvent is one step in a voucher's life, for the support lookup.
type CouponEvent struct {
	Status CouponStatus
	At     time.Time
	Note   string
}

// CouponHistory rebuilds a voucher's status history from what is stored: the upload and publish of its batch, the
// moment it was issued, removed or lapsed. Reserved is a transient hold inside a claim and leaves no timestamp, so it
// shows only as the current status. Events are in time order.
func CouponHistory(c Coupon, b *CouponBatch, uploader string, now time.Time) []CouponEvent {
	var ev []CouponEvent
	if b != nil {
		note := "Uploaded in " + b.FileName
		switch {
		case b.Source == SourceAPI:
			note = "Received from the API feed"
		case uploader != "":
			note += " by " + uploader
		}
		ev = append(ev, CouponEvent{CouponStaged, b.CreatedAt, note})
		if b.PublishedAt != nil {
			ev = append(ev, CouponEvent{CouponAvailable, *b.PublishedAt, "Published, ready to be claimed"})
		}
	}
	if c.IssuedAt != nil {
		ev = append(ev, CouponEvent{CouponIssued, *c.IssuedAt, "Given to a user"})
	}
	if c.RemovedAt != nil {
		ev = append(ev, CouponEvent{CouponRemoved, *c.RemovedAt, "Taken out by an admin"})
	}
	if c.EffectiveStatus(now) == CouponExpired {
		ev = append(ev, CouponEvent{CouponExpired, c.ExpiresAt, "Passed its expiry date without being given out"})
	}
	sort.SliceStable(ev, func(i, j int) bool { return ev[i].At.Before(ev[j].At) })
	return ev
}
