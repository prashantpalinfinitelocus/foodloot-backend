package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"strings"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// VoucherFeedService registers QSR API links and syncs them. The sync is safe to run on every instance at any rate:
// what a feed already delivered is skipped by code, so a repeat run adds nothing.
type VoucherFeedService struct {
	store   port.Store
	clock   port.Clock
	ids     port.IDGenerator
	audit   *AuditService
	box     port.SecretBox
	client  port.VoucherFeedClient
	coupons *CouponAdminService
}

func NewVoucherFeedService(store port.Store, clock port.Clock, ids port.IDGenerator, audit *AuditService, box port.SecretBox,
	client port.VoucherFeedClient, coupons *CouponAdminService) *VoucherFeedService {
	return &VoucherFeedService{store: store, clock: clock, ids: ids, audit: audit, box: box, client: client, coupons: coupons}
}

type FeedInput struct {
	PartnerID string
	RewardID  string
	Name      string
	URL       string
	AccessKey string
}

// Register saves a feed. The access key is sealed before it is stored and is never returned by any read.
func (s *VoucherFeedService) Register(ctx context.Context, a Actor, in FeedInput) (*domain.VoucherFeed, error) {
	if err := a.Require(domain.PermManageCoupons); err != nil {
		return nil, err
	}
	in.Name, in.URL, in.AccessKey = strings.TrimSpace(in.Name), strings.TrimSpace(in.URL), strings.TrimSpace(in.AccessKey)
	if u, err := url.Parse(in.URL); err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, domain.Validation(domain.CodeInvalidInput, "the feed URL must be an https address")
	}
	if in.AccessKey == "" || in.PartnerID == "" {
		return nil, domain.Validation(domain.CodeInvalidInput, "partner_id and access_key are required")
	}
	if in.Name == "" {
		in.Name = "API"
	}
	sealed, err := s.box.Seal(in.AccessKey)
	if err != nil {
		return nil, domain.Internal("could not secure the access key", err)
	}
	feed := &domain.VoucherFeed{
		ID: s.ids.NewID(), PartnerID: in.PartnerID, RewardID: in.RewardID, Name: in.Name, URL: in.URL, AccessKeySealed: sealed,
		Active: true, CreatedBy: a.ID, CreatedAt: s.clock.Now(),
	}
	err = s.store.Atomic(ctx, func(r port.Repositories) error {
		if _, err := r.Partners.GetByID(ctx, in.PartnerID); err != nil {
			return err
		}
		if in.RewardID != "" {
			rw, err := r.Rewards.GetByID(ctx, in.RewardID)
			if err != nil {
				return err
			}
			if rw.PartnerID != in.PartnerID {
				return domain.Validation(domain.CodeInvalidInput, "the reward belongs to a different partner")
			}
		}
		if err := r.Feeds.Create(ctx, feed); err != nil {
			return err
		}
		return s.audit.Record(ctx, r, a, "voucher_feed.create", "voucher_feed", feed.ID, map[string]any{"partner_id": in.PartnerID, "reward_id": in.RewardID, "name": in.Name})
	})
	if err != nil {
		return nil, err
	}
	return feed, nil
}

func (s *VoucherFeedService) List(ctx context.Context, a Actor) ([]domain.VoucherFeed, error) {
	if err := a.Require(domain.PermManageCoupons); err != nil {
		return nil, err
	}
	return s.store.Repos().Feeds.List(ctx, false)
}

// Delete stops a feed. Vouchers it already delivered stay live.
func (s *VoucherFeedService) Delete(ctx context.Context, a Actor, id string) error {
	if err := a.Require(domain.PermManageCoupons); err != nil {
		return err
	}
	return s.store.Atomic(ctx, func(r port.Repositories) error {
		if err := r.Feeds.Delete(ctx, id); err != nil {
			return err
		}
		return s.audit.Record(ctx, r, a, "voucher_feed.delete", "voucher_feed", id, nil)
	})
}

// SyncNow lets an admin check one feed straight away instead of waiting for the hourly job.
func (s *VoucherFeedService) SyncNow(ctx context.Context, a Actor, id string) (*domain.VoucherFeed, error) {
	if err := a.Require(domain.PermManageCoupons); err != nil {
		return nil, err
	}
	feed, err := s.store.Repos().Feeds.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	s.sync(ctx, feed)
	return s.store.Repos().Feeds.Get(ctx, id)
}

// SyncAll checks every active feed; the hourly job calls it. One feed failing never stops the others.
func (s *VoucherFeedService) SyncAll(ctx context.Context) (synced, failed int) {
	feeds, err := s.store.Repos().Feeds.List(ctx, true)
	if err != nil {
		slog.ErrorContext(ctx, "load voucher feeds", "error", err)
		return 0, 0
	}
	for i := range feeds {
		if s.sync(ctx, &feeds[i]) {
			synced++
		} else {
			failed++
		}
	}
	return synced, failed
}

// sync fetches one feed and ingests what is new. It records the outcome on the feed: LastSyncedAt moves only on
// success, so a feed that keeps failing ages and trips the Overview alert.
func (s *VoucherFeedService) sync(ctx context.Context, feed *domain.VoucherFeed) bool {
	added, err := s.pull(ctx, feed)
	now := s.clock.Now()
	if err != nil {
		feed.LastError = trimTo(err.Error(), 480)
		slog.WarnContext(ctx, "voucher feed sync failed", "feed", feed.ID, "partner", feed.PartnerID, "error", err)
	} else {
		feed.LastSyncedAt, feed.LastNew = &now, added
		feed.LastError = ""
	}
	if err := s.store.Repos().Feeds.Save(ctx, feed); err != nil {
		slog.ErrorContext(ctx, "save voucher feed state", "feed", feed.ID, "error", err)
	}
	return err == nil
}

func (s *VoucherFeedService) pull(ctx context.Context, feed *domain.VoucherFeed) (int, error) {
	key, err := s.box.Open(feed.AccessKeySealed)
	if err != nil {
		return 0, fmt.Errorf("the stored access key cannot be read: %w", err)
	}
	payload, err := s.client.Fetch(ctx, feed.URL, key)
	if err != nil {
		return 0, err
	}
	repos := s.store.Repos()
	partner, err := repos.Partners.GetByID(ctx, feed.PartnerID)
	if err != nil {
		return 0, err
	}
	rows, err := ParseCouponFile(payload.Name, payload.Data, partner.CouponFileLayout)
	if err != nil {
		return 0, err
	}
	var batch *domain.CouponBatch
	err = s.store.Atomic(ctx, func(r port.Repositories) error {
		var err error
		batch, err = s.coupons.IngestFeed(ctx, r, *feed, rows)
		return err
	})
	switch {
	case err != nil:
		return 0, err
	case batch == nil:
		return 0, nil // nothing new
	case batch.ID == "":
		reason := "no new voucher passed the checks"
		if len(batch.Errors) > 0 {
			reason = fmt.Sprintf("%d rows failed the checks, first: row %d, %s", batch.ErrorRows, batch.Errors[0].Row, batch.Errors[0].Reason)
		}
		return 0, fmt.Errorf("%s", reason)
	}
	return batch.ValidRows, nil
}

func trimTo(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
