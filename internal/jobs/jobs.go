// Package jobs runs the periodic maintenance work: delivering notifications, recovering interrupted code entries,
// expiring coupons and pruning old OTPs. Every job is idempotent and runs under an advisory lock, so any number of
// instances can run it safely.
package jobs

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

const batchSize = 200

// Advisory lock keys, one per job.
const (
	lockNotifications int64 = 7_000_001 + iota
	lockRecovery
	lockExpiry
	lockComeBack
	lockOTPCleanup
	lockVoucherFeeds
	lockPushLadder
)

type Runner struct {
	locker  port.JobLocker
	store   port.Store
	clock   port.Clock
	notify  *app.NotificationService
	ladder  *app.PushLadderService
	code    *app.CodeService
	coupons *app.CouponAdminService
	feeds   *app.VoucherFeedService
}

func NewRunner(locker port.JobLocker, store port.Store, clock port.Clock, notify *app.NotificationService, ladder *app.PushLadderService, code *app.CodeService, coupons *app.CouponAdminService, feeds *app.VoucherFeedService) *Runner {
	return &Runner{locker: locker, store: store, clock: clock, notify: notify, ladder: ladder, code: code, coupons: coupons, feeds: feeds}
}

type job struct {
	name  string
	every time.Duration
	lock  int64
	run   func(ctx context.Context) error
}

func (r *Runner) schedule() []job {
	jobs := []job{
		{"notifications", 30 * time.Second, lockNotifications, func(ctx context.Context) error {
			sent, failed := r.notify.Dispatch(ctx, batchSize)
			logCounts(ctx, "notifications", "sent", sent, "failed", failed)
			return nil
		}},
		{"redemption-recovery", time.Minute, lockRecovery, func(ctx context.Context) error {
			credited, released := r.code.Recover(ctx, batchSize)
			logCounts(ctx, "redemption-recovery", "credited", credited, "released", released)
			return nil
		}},
		{"coupon-expiry", 10 * time.Minute, lockExpiry, func(ctx context.Context) error {
			n, err := r.coupons.SweepExpired(ctx)
			logCounts(ctx, "coupon-expiry", "expired", int(n))
			return err
		}},
		{"voucher-feeds", domain.FeedSyncInterval, lockVoucherFeeds, func(ctx context.Context) error {
			synced, failed := r.feeds.SyncAll(ctx)
			logCounts(ctx, "voucher-feeds", "synced", synced, "failed", failed)
			return nil
		}},
		{"otp-cleanup", time.Hour, lockOTPCleanup, func(ctx context.Context) error {
			_, err := r.store.Repos().OTPs.DeleteExpired(ctx, r.clock.Now().Add(-24*time.Hour))
			return err
		}},
	}
	// The ladder replaces the old come-back nudge: its dormant step does that job within the caps. It runs only when a
	// real push sender is configured, so nothing is counted as sent that never left the server.
	if r.ladder != nil {
		jobs = append(jobs, job{"push-ladder", 15 * time.Minute, lockPushLadder, func(ctx context.Context) error {
			logCounts(ctx, "push-ladder", "queued", r.ladder.Run(ctx, batchSize))
			return nil
		}})
	}
	return jobs
}

// Run starts every job on its own ticker and blocks until ctx is cancelled and the jobs have stopped.
func (r *Runner) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for _, j := range r.schedule() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.loop(ctx, j)
		}()
	}
	wg.Wait()
}

func (r *Runner) loop(ctx context.Context, j job) {
	t := time.NewTicker(j.every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			r.once(ctx, j)
		}
	}
}

// once runs a job if no other instance is already running it. A failure is logged and the next tick tries again.
func (r *Runner) once(ctx context.Context, j job) {
	ran, err := r.locker.WithLock(ctx, j.lock, j.run)
	if err != nil {
		slog.ErrorContext(ctx, "job failed", "job", j.name, "error", err)
		return
	}
	if !ran {
		slog.DebugContext(ctx, "job skipped, another instance holds the lock", "job", j.name)
	}
}

func logCounts(ctx context.Context, name string, kv ...any) {
	for i := 1; i < len(kv); i += 2 {
		if n, ok := kv[i].(int); ok && n > 0 {
			slog.InfoContext(ctx, "job done", append([]any{"job", name}, kv...)...)
			return
		}
	}
}
