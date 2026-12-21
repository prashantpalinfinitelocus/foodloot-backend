// Package port holds the interfaces the application layer needs from the outside world.
// Adapters implement them; use cases depend only on these, never on a framework or a driver.
package port

import (
	"context"
	"errors"
	"time"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

type Clock interface{ Now() time.Time }

type IDGenerator interface{ NewID() string }

type OTPSender interface {
	Send(ctx context.Context, mobile domain.Mobile, code string) error
}

// MixRef identifies one redemption to Mix Code so a retried request is recognised as the same one.
type MixRef struct {
	TransactionID string
	ConsumerID    string
}

// MixCodeGateway validates a pack code with Coca-Cola's Mix Code system and, when it is good, redeems it.
// A non-nil error means the system could not be reached or answered unexpectedly: the code is not used up.
type MixCodeGateway interface {
	Redeem(ctx context.Context, code string, ref MixRef) (domain.CodeOutcome, error)
}

type PushMessage struct {
	Title string
	Body  string
	Data  map[string]string
}

// ErrDeviceGone is what a PushSender returns when the push service says the device token no longer exists.
var ErrDeviceGone = errors.New("device token is gone")

// NotificationQueue hands a due notification to the worker that delivers it. Only the ID travels: the worker reads the
// row, so a message that is redelivered or arrives late never sends stale content.
type NotificationQueue interface {
	Publish(ctx context.Context, notificationID string) error
}

type PushSender interface {
	Send(ctx context.Context, device domain.Device, msg PushMessage) error
}

type TokenKind string

const (
	TokenUser  TokenKind = "user"
	TokenAdmin TokenKind = "admin"
)

type Claims struct {
	Subject   string
	Kind      TokenKind
	Role      domain.Role
	Sid       string // the login (refresh-token family) a user access token belongs to
	ExpiresAt time.Time
}

type TokenIssuer interface {
	Issue(subject string, kind TokenKind, role domain.Role, ttl time.Duration, sid ...string) (token string, err error)
	Parse(token string) (Claims, error)
}

type PasswordHasher interface {
	Hash(plain string) (string, error)
	Verify(hash, plain string) bool
}

// Secrets are random values handed to clients (refresh tokens); only their hash is stored.
type Secrets interface {
	Random(nBytes int) (string, error)
	Hash(value string) string
}

// JobLocker lets exactly one instance run a periodic job at a time.
type JobLocker interface {
	// WithLock runs fn if the named lock is free and reports whether it ran.
	WithLock(ctx context.Context, key int64, fn func(ctx context.Context) error) (ran bool, err error)
}

// ContentSource reads published CMS content. The value is plain JSON-shaped data (maps, slices, scalars) ready to render;
// a single type that has no published entry yet comes back as nil.
type ContentSource interface {
	Fetch(ctx context.Context, c domain.ContentCollection) (any, error)
}

// MediaSource lists the files in the CMS media library.
type MediaSource interface {
	Files(ctx context.Context) ([]domain.MediaAsset, error)
}

// SecretBox encrypts small secrets for storage (a QSR feed's access key) and opens them again.
type SecretBox interface {
	Seal(plain string) (string, error)
	Open(sealed string) (string, error)
}

// FeedPayload is what a voucher feed returned: the bytes and a file name whose extension says the format (.json, .csv).
type FeedPayload struct {
	Name string
	Data []byte
}

// VoucherFeedClient fetches a QSR's voucher feed. Any error means the feed could not be read this time.
type VoucherFeedClient interface {
	Fetch(ctx context.Context, url, accessKey string) (FeedPayload, error)
}

// MediaObject is one file to publish: where it goes, what it is, and how long browsers may cache it.
type MediaObject struct {
	Key          string // object path inside the bucket, e.g. admin-uploads/2027/<uuid>.png
	ContentType  string
	CacheControl string
	Data         []byte
}

// MediaStore publishes admin-uploaded images and returns the public URL they are served from.
type MediaStore interface {
	Put(ctx context.Context, o MediaObject) (publicURL string, err error)
}
