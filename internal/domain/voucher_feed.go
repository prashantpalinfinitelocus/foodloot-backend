package domain

import "time"

// VoucherFeed is a QSR's API link: a URL and access key checked every hour for new vouchers. The key is held only in
// sealed form; nothing outside the feed client ever sees it in the clear.
type VoucherFeed struct {
	ID        string
	PartnerID string
	RewardID  string // optional: the reward its vouchers belong to, else each row names one
	Name      string
	URL       string
	// AccessKeySealed is the encrypted access key. It is never put in a response or a log.
	AccessKeySealed string
	Active          bool
	LastSyncedAt    *time.Time
	LastError       string
	LastNew         int // vouchers the last successful sync added
	CreatedBy       string
	CreatedAt       time.Time
}

// SyncAge is how long ago the feed last synced, or since it was created when it never has. Alerts use it.
func (f VoucherFeed) SyncAge(now time.Time) time.Duration {
	if f.LastSyncedAt != nil {
		return now.Sub(*f.LastSyncedAt)
	}
	return now.Sub(f.CreatedAt)
}

// FeedSyncInterval is how often the job checks every feed (PRD section 14).
const FeedSyncInterval = time.Hour
