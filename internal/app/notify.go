package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// notifier builds outbox rows. Copy lives here so wording changes never touch the flows that trigger them.
type notifier struct {
	ids   port.IDGenerator
	clock port.Clock
}

func (n notifier) build(userID string, kind domain.NotificationKind, title, body, dedupe string, data map[string]string) *domain.Notification {
	now := n.clock.Now()
	return &domain.Notification{
		ID: n.ids.NewID(), UserID: userID, Kind: kind, Title: title, Body: body, Data: data,
		DedupeKey: dedupe, Status: domain.NotifPending, SendAfter: now, CreatedAt: now,
	}
}

func (n notifier) welcome(userID, coin string, earned, balance int64) *domain.Notification {
	return n.build(userID, domain.NotifWelcome, "Welcome to Food Loot!",
		fmt.Sprintf("You earned %d %s. Your balance is %d.", earned, coin, balance),
		"welcome:"+userID, map[string]string{"screen": "wallet"})
}

func (n notifier) rewardUnlocked(userID string, r domain.Reward) *domain.Notification {
	return n.build(userID, domain.NotifRewardUnlocked, "A reward is ready to claim",
		fmt.Sprintf("You can now claim: %s.", r.Name),
		fmt.Sprintf("reward_unlocked:%s:%s:%s", userID, r.ID, domain.ISTDay(n.clock.Now())),
		map[string]string{"screen": "reward", "reward_id": r.ID})
}

func (n notifier) lootUnlocked(userID string) *domain.Notification {
	return n.build(userID, domain.NotifLootUnlocked, "The Loot is yours to claim",
		fmt.Sprintf("Your wallet has reached the Rs %d Loot. Pick your restaurant and claim it.", domain.LootValueINR),
		fmt.Sprintf("loot_unlocked:%s:%s", userID, domain.ISTDay(n.clock.Now())),
		map[string]string{"screen": "loot"})
}

func (n notifier) rewardClaimed(userID, claimID string, r domain.Reward) *domain.Notification {
	return n.build(userID, domain.NotifRewardClaimed, "Your coupon is ready",
		fmt.Sprintf("%s is saved in My wins.", r.Name),
		"reward_claimed:"+claimID, map[string]string{"screen": "wins", "claim_id": claimID})
}

func (n notifier) comeBack(userID, coin string) *domain.Notification {
	return n.build(userID, domain.NotifComeBack, "Your next reward is waiting",
		fmt.Sprintf("Enter a code to collect more %s and get closer to your next reward.", coin),
		fmt.Sprintf("come_back:%s:%s", userID, domain.ISTDay(n.clock.Now())),
		map[string]string{"screen": "home"})
}

// NotificationService registers devices and runs the outbox dispatcher. Delivery is best effort: a decline or failure blocks nothing.
type NotificationService struct {
	store    port.Store
	push     port.PushSender
	clock    port.Clock
	ids      port.IDGenerator
	notifier notifier
	queue    port.NotificationQueue // nil: deliver in this process
}

// NotifyOption configures a NotificationService.
type NotifyOption func(*NotificationService)

// WithNotificationQueue hands due notifications to the worker through q instead of delivering them in this process.
func WithNotificationQueue(q port.NotificationQueue) NotifyOption {
	return func(s *NotificationService) { s.queue = q }
}

func NewNotificationService(store port.Store, push port.PushSender, clock port.Clock, ids port.IDGenerator, opts ...NotifyOption) *NotificationService {
	s := &NotificationService{store: store, push: push, clock: clock, ids: ids, notifier: notifier{ids: ids, clock: clock}}
	for _, o := range opts {
		o(s)
	}
	return s
}

func (s *NotificationService) RegisterDevice(ctx context.Context, userID, token, platform string) error {
	if len(token) < 20 || len(token) > 4096 {
		return domain.Validation(domain.CodeInvalidInput, "device token is not valid")
	}
	if platform == "" {
		platform = "web"
	}
	now := s.clock.Now()
	return s.store.Repos().Devices.Upsert(ctx, &domain.Device{
		ID: s.ids.NewID(), UserID: userID, Token: token, Platform: platform, CreatedAt: now, LastSeen: now,
	})
}

func (s *NotificationService) RemoveDevice(ctx context.Context, userID, token string) error {
	return s.store.Repos().Devices.Delete(ctx, userID, token)
}

// queueLease is how long a published notification is hidden from the dispatcher while the worker handles it. If the
// worker never answers, the notification is published again once the lease runs out.
const queueLease = 2 * time.Minute

// Dispatch delivers due notifications: in this process, or, when a queue is configured, by handing each one to the worker.
// One failing notification never stops the rest. In queue mode nothing is sent here, so sent and failed stay zero.
func (s *NotificationService) Dispatch(ctx context.Context, batch int) (sent, failed int) {
	due, err := s.store.Repos().Notifications.Due(ctx, s.clock.Now(), batch)
	if err != nil {
		slog.ErrorContext(ctx, "load due notifications", "error", err)
		return 0, 0
	}
	queued := 0
	for i := range due {
		n := &due[i]
		if s.queue != nil {
			if s.publish(ctx, n) {
				queued++
			}
			continue
		}
		status, err := s.attempt(ctx, n, domain.ChannelInline)
		if err != nil {
			slog.ErrorContext(ctx, "deliver notification", "id", n.ID, "error", err)
			continue
		}
		switch status {
		case domain.NotifSent:
			sent++
		case domain.NotifFailed:
			failed++
		}
	}
	if queued > 0 {
		slog.InfoContext(ctx, "notifications queued for the worker", "count", queued)
	}
	return sent, failed
}

// publish leases the notification and puts its ID on the queue. A failed publish leaves the lease in place on purpose:
// the notification comes back after the lease, with no tight retry loop against a broken queue.
func (s *NotificationService) publish(ctx context.Context, n *domain.Notification) bool {
	now := s.clock.Now()
	leased, err := s.store.Repos().Notifications.Lease(ctx, n.ID, now, now.Add(queueLease))
	if err != nil || !leased {
		if err != nil {
			slog.ErrorContext(ctx, "lease notification", "id", n.ID, "error", err)
		}
		return false
	}
	if err := s.queue.Publish(ctx, n.ID); err != nil {
		slog.ErrorContext(ctx, "publish notification", "id", n.ID, "error", err)
		return false
	}
	return true
}

// Process delivers one notification the queue handed over. It is safe to call twice for the same message: a notification
// that is no longer pending (already sent, failed or skipped) or no longer exists is acknowledged and left alone.
// An error means "try again" and makes the queue redeliver.
func (s *NotificationService) Process(ctx context.Context, id string) error {
	n, err := s.store.Repos().Notifications.Get(ctx, id)
	if err != nil {
		if e := domain.AsError(err); e != nil && e.Kind == domain.KindNotFound {
			slog.WarnContext(ctx, "queued notification no longer exists", "id", domain.LogSafe(id))
			return nil
		}
		return fmt.Errorf("load notification: %w", err)
	}
	if n.Status != domain.NotifPending {
		return nil
	}
	_, err = s.attempt(ctx, n, domain.ChannelQueue)
	return err
}

// attempt makes one delivery attempt, saves the notification's new state and records the attempt in the tracker.
func (s *NotificationService) attempt(ctx context.Context, n *domain.Notification, channel domain.DeliveryChannel) (domain.NotificationStatus, error) {
	repos := s.store.Repos()
	devices, err := repos.Devices.ListByUser(ctx, n.UserID)
	if err != nil {
		return "", fmt.Errorf("load devices: %w", err)
	}
	n.Attempts++
	delivered, lastErr := s.deliver(ctx, n, devices)
	outcome := s.settle(n, len(devices), delivered)
	if err := repos.Notifications.Save(ctx, n); err != nil {
		return "", fmt.Errorf("save notification: %w", err)
	}
	record := &domain.NotificationDelivery{
		ID: s.ids.NewID(), NotificationID: n.ID, Attempt: n.Attempts, Channel: channel, Outcome: outcome,
		Devices: len(devices), Delivered: delivered, Error: truncate(lastErr, 500), CreatedAt: s.clock.Now(),
	}
	if err := repos.Deliveries.Record(ctx, record); err != nil { // the tracker is for visibility: losing a row must not undo a delivery
		slog.WarnContext(ctx, "record delivery attempt", "notification", n.ID, "error", err)
	}
	return n.Status, nil
}

// deliver pushes to every device and reports how many accepted it and the last error seen.
func (s *NotificationService) deliver(ctx context.Context, n *domain.Notification, devices []domain.Device) (delivered int, lastErr string) {
	for _, d := range devices {
		err := s.push.Send(ctx, d, port.PushMessage{Title: n.Title, Body: n.Body, Data: n.Data})
		if err == nil {
			delivered++
			continue
		}
		lastErr = err.Error()
		if errors.Is(err, port.ErrDeviceGone) { // the browser dropped the token: the user is no longer opted in there
			if rmErr := s.store.Repos().Devices.Remove(ctx, d.Token); rmErr != nil {
				slog.WarnContext(ctx, "forget device token", "device", d.ID, "error", rmErr)
			}
			continue
		}
		slog.WarnContext(ctx, "push failed", "notification", n.ID, "error", err)
	}
	return delivered, lastErr
}

// settle moves the notification to its next state after an attempt and says what the attempt came to.
func (s *NotificationService) settle(n *domain.Notification, devices, delivered int) domain.DeliveryOutcome {
	switch {
	case devices == 0:
		n.Status = domain.NotifSkipped
		return domain.DeliverySkipped
	case delivered > 0:
		now := s.clock.Now()
		n.Status, n.SentAt = domain.NotifSent, &now
		return domain.DeliverySent
	case n.Attempts >= domain.NotifMaxAttempts:
		n.Status = domain.NotifFailed
		return domain.DeliveryFailed
	default:
		n.SendAfter = s.clock.Now().Add(time.Duration(n.Attempts) * time.Minute)
		return domain.DeliveryRetry
	}
}

// NotificationView is a notification with its tracked delivery attempts.
type NotificationView struct {
	domain.Notification
	Deliveries []domain.NotificationDelivery
}

// List is the delivery tracker for admins: notifications, newest first, each with its attempts.
func (s *NotificationService) List(ctx context.Context, a Actor, f port.NotificationFilter) ([]NotificationView, int64, error) {
	if err := a.Require(domain.PermViewDashboard); err != nil {
		return nil, 0, err
	}
	repos := s.store.Repos()
	rows, total, err := repos.Notifications.List(ctx, f)
	if err != nil {
		return nil, 0, err
	}
	ids := make([]string, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID
	}
	attempts, err := repos.Deliveries.ForNotifications(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	out := make([]NotificationView, len(rows))
	for i := range rows {
		out[i] = NotificationView{Notification: rows[i], Deliveries: attempts[rows[i].ID]}
	}
	return out, total, nil
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

// EnqueueComeBack nudges users who have been quiet for a week. The dedupe key keeps it to one a day.
func (s *NotificationService) EnqueueComeBack(ctx context.Context, batch int) int {
	repos := s.store.Repos()
	settings, err := repos.Settings.Load(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "load settings", "error", err)
		return 0
	}
	users, err := repos.Notifications.ComeBackCandidates(ctx, s.clock.Now().Add(-domain.ComeBackAfter), batch)
	if err != nil {
		slog.ErrorContext(ctx, "come-back candidates", "error", err)
		return 0
	}
	queued := 0
	for _, id := range users {
		if err := repos.Notifications.Enqueue(ctx, s.notifier.comeBack(id, settings.CoinName)); err != nil {
			slog.WarnContext(ctx, "enqueue come-back", "user", id, "error", err)
			continue
		}
		queued++
	}
	return queued
}
