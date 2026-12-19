package domain

import "time"

type NotificationKind string

// Must-have notifications from PRD section 13. Each is sent only after a confirmed event.
const (
	NotifWelcome        NotificationKind = "welcome"
	NotifRewardUnlocked NotificationKind = "reward_unlocked"
	NotifLootUnlocked   NotificationKind = "loot_unlocked"
	NotifRewardClaimed  NotificationKind = "reward_claimed"
	NotifComeBack       NotificationKind = "come_back"
)

type NotificationStatus string

const (
	NotifPending NotificationStatus = "pending"
	NotifSent    NotificationStatus = "sent"
	NotifFailed  NotificationStatus = "failed"
	NotifSkipped NotificationStatus = "skipped"
)

const (
	NotifMaxAttempts = 3
	ComeBackAfter    = 7 * 24 * time.Hour
)

// Notification is an outbox row: written in the same transaction as the event that caused it.
type Notification struct {
	ID        string
	UserID    string
	Kind      NotificationKind
	Title     string
	Body      string
	Data      map[string]string
	DedupeKey string
	Status    NotificationStatus
	Attempts  int
	SendAfter time.Time
	SentAt    *time.Time
	CreatedAt time.Time
}

type Device struct {
	ID        string
	UserID    string
	Token     string
	Platform  string
	CreatedAt time.Time
	LastSeen  time.Time
}

type FlagKind string

const (
	FlagOTPAbuse     FlagKind = "otp_abuse"
	FlagInvalidCodes FlagKind = "invalid_code_spike"
	FlagClaimBurst   FlagKind = "claim_burst"
)

type FlagStatus string

const (
	FlagOpen      FlagStatus = "open"
	FlagConfirmed FlagStatus = "confirmed"
	FlagDismissed FlagStatus = "dismissed"
)

// FraudFlag is raised by rules and only ever resolved by a human; nothing is blocked automatically.
type FraudFlag struct {
	ID          string
	Kind        FlagKind
	SubjectType string
	SubjectRef  string
	Details     map[string]any
	Status      FlagStatus
	ReviewedBy  string
	ReviewedAt  *time.Time
	Note        string
	CreatedAt   time.Time
}

const InvalidCodeSpikeThreshold = 10

// DefaultCoinName is what the site and admin panel call the currency (PRD v7: "Points").
const DefaultCoinName = "Points"

type Settings struct {
	StreaksEnabled bool
	CoinName       string
	SupportEmail   string
	SupportPhone   string
	SupportURL     string
}

func DefaultSettings() Settings {
	return Settings{StreaksEnabled: false, CoinName: DefaultCoinName}
}

// DeliveryOutcome is what one delivery attempt of a notification came to.
type DeliveryOutcome string

const (
	DeliverySent    DeliveryOutcome = "sent"    // at least one device accepted the push
	DeliveryRetry   DeliveryOutcome = "retry"   // no device accepted it; another attempt is scheduled
	DeliveryFailed  DeliveryOutcome = "failed"  // no device accepted it and the attempts are used up
	DeliverySkipped DeliveryOutcome = "skipped" // the user has no registered device
)

// DeliveryChannel is how the attempt reached the sender: in the API process, or through the queue and the worker.
type DeliveryChannel string

const (
	ChannelInline DeliveryChannel = "inline"
	ChannelQueue  DeliveryChannel = "queue"
)

// NotificationDelivery is the tracker row for one attempt: what was tried, how many devices took it, and why it failed.
type NotificationDelivery struct {
	ID             string
	NotificationID string
	Attempt        int
	Channel        DeliveryChannel
	Outcome        DeliveryOutcome
	Devices        int // registered devices at the time
	Delivered      int // devices that accepted the push
	Error          string
	CreatedAt      time.Time
}
