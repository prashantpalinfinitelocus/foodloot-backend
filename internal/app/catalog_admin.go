package app

import (
	"context"
	"strings"
	"time"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

type CatalogAdminService struct {
	store port.Store
	clock port.Clock
	ids   port.IDGenerator
	audit *AuditService
	// allowForceDelete is a test-environment switch (ALLOW_FORCE_DELETE); production leaves it off.
	allowForceDelete bool
}

// CatalogOption tunes the catalogue service.
type CatalogOption func(*CatalogAdminService)

// WithForceDelete lets an admin delete a reward even after users claimed its coupons. Test environments only.
func WithForceDelete(allow bool) CatalogOption {
	return func(s *CatalogAdminService) { s.allowForceDelete = allow }
}

func NewCatalogAdminService(store port.Store, clock port.Clock, ids port.IDGenerator, audit *AuditService, opts ...CatalogOption) *CatalogAdminService {
	s := &CatalogAdminService{store: store, clock: clock, ids: ids, audit: audit}
	for _, o := range opts {
		o(s)
	}
	return s
}

type PartnerInput struct {
	Slug             string
	Name             string
	LogoURL          string
	OrderURL         string
	BrandColor       string
	ShowLowStock     bool
	Active           bool
	CouponFileLayout map[string]string
}

func (s *CatalogAdminService) ListPartners(ctx context.Context, a Actor) ([]domain.Partner, error) {
	if err := a.Require(domain.PermManageCatalog); err != nil {
		return nil, err
	}
	return s.store.Repos().Partners.List(ctx, false)
}

func (s *CatalogAdminService) CreatePartner(ctx context.Context, a Actor, in PartnerInput) (*domain.Partner, error) {
	if err := a.Require(domain.PermManageCatalog); err != nil {
		return nil, err
	}
	if err := validatePartner(in); err != nil {
		return nil, err
	}
	now := s.clock.Now()
	p := &domain.Partner{
		ID: s.ids.NewID(), Slug: strings.ToLower(in.Slug), Name: in.Name, LogoURL: in.LogoURL, OrderURL: in.OrderURL, BrandColor: in.BrandColor,
		ShowLowStock: in.ShowLowStock, Active: true, CouponFileLayout: in.CouponFileLayout, CreatedAt: now, UpdatedAt: now,
	}
	err := s.store.Atomic(ctx, func(r port.Repositories) error {
		if err := r.Partners.Create(ctx, p); err != nil {
			return err
		}
		return s.audit.Record(ctx, r, a, "partner.create", "partner", p.ID, map[string]any{"slug": p.Slug})
	})
	return p, err
}

func (s *CatalogAdminService) UpdatePartner(ctx context.Context, a Actor, id string, in PartnerInput) (*domain.Partner, error) {
	if err := a.Require(domain.PermManageCatalog); err != nil {
		return nil, err
	}
	if err := validatePartner(in); err != nil {
		return nil, err
	}
	var out *domain.Partner
	err := s.store.Atomic(ctx, func(r port.Repositories) error {
		p, err := r.Partners.GetByID(ctx, id)
		if err != nil {
			return err
		}
		p.Name, p.LogoURL, p.OrderURL, p.BrandColor, p.ShowLowStock, p.Active = in.Name, in.LogoURL, in.OrderURL, in.BrandColor, in.ShowLowStock, in.Active
		if in.CouponFileLayout != nil {
			p.CouponFileLayout = in.CouponFileLayout
		}
		p.UpdatedAt = s.clock.Now()
		if err := r.Partners.Save(ctx, p); err != nil {
			return err
		}
		out = p
		return s.audit.Record(ctx, r, a, "partner.update", "partner", id, map[string]any{"active": p.Active, "show_low_stock": p.ShowLowStock})
	})
	return out, err
}

func validatePartner(in PartnerInput) error {
	if strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.Slug) == "" {
		return domain.Validation(domain.CodeInvalidInput, "partner name and slug are required")
	}
	if err := domain.ValidateImageURL("logo_url", in.LogoURL); err != nil {
		return err
	}
	return domain.ValidateImageURL("order_url", in.OrderURL)
}

type RewardInput struct {
	PartnerID       string
	Name            string
	Tier            domain.Tier
	OfferText       string
	Subtitle        string
	MinimumOrder    string
	FaceValueINR    int64
	CouponsPerClaim int
	CoinCost        int64
	DailyLimit      *int
	MonthlyLimit    *int
	Terms           string
	ImageURL        string
	Regions         []domain.RegionGroup
	StartsAt        time.Time
	EndsAt          time.Time
	LowStockLevel   int
	SortOrder       int
}

func (s *CatalogAdminService) ListRewards(ctx context.Context, a Actor, partnerID string) ([]domain.Reward, error) {
	if err := a.Require(domain.PermManageCatalog); err != nil {
		return nil, err
	}
	return s.store.Repos().Rewards.List(ctx, port.RewardFilter{PartnerID: partnerID})
}

// Statuses computes the list status of each reward (see domain.Reward.AdminStatus), keyed by reward ID.
func (s *CatalogAdminService) Statuses(ctx context.Context, rewards ...domain.Reward) (map[string]domain.AdminRewardStatus, error) {
	now := s.clock.Now()
	ids := make([]string, len(rewards))
	for i, r := range rewards {
		ids[i] = r.ID
	}
	stock, err := s.store.Repos().Coupons.StockByReward(ctx, ids, domain.IssuableAfter(now))
	if err != nil {
		return nil, err
	}
	out := make(map[string]domain.AdminRewardStatus, len(rewards))
	for _, r := range rewards {
		out[r.ID] = r.AdminStatus(stock[r.ID], now)
	}
	return out, nil
}

func (s *CatalogAdminService) GetReward(ctx context.Context, a Actor, id string) (*domain.Reward, error) {
	if err := a.Require(domain.PermManageCatalog); err != nil {
		return nil, err
	}
	return s.store.Repos().Rewards.GetByID(ctx, id)
}

func (s *CatalogAdminService) CreateReward(ctx context.Context, a Actor, in RewardInput) (*domain.Reward, error) {
	if err := a.Require(domain.PermManageCatalog); err != nil {
		return nil, err
	}
	now := s.clock.Now()
	rw := rewardFrom(in)
	rw.ID, rw.Status, rw.CreatedAt, rw.UpdatedAt = s.ids.NewID(), domain.RewardActive, now, now
	if err := validateReward(rw); err != nil {
		return nil, err
	}
	err := s.store.Atomic(ctx, func(r port.Repositories) error {
		if _, err := r.Partners.GetByID(ctx, rw.PartnerID); err != nil {
			return err
		}
		if err := s.ensureSingleLoot(ctx, r, rw); err != nil {
			return err
		}
		if err := r.Rewards.Create(ctx, &rw); err != nil {
			return err
		}
		return s.audit.Record(ctx, r, a, "reward.create", "reward", rw.ID, map[string]any{"name": rw.Name, "tier": rw.Tier, "coin_cost": rw.CoinCost})
	})
	return &rw, err
}

// UpdateReward changes a reward. Existing claims are untouched; only new claims see the new values.
func (s *CatalogAdminService) UpdateReward(ctx context.Context, a Actor, id string, in RewardInput) (*domain.Reward, error) {
	if err := a.Require(domain.PermManageCatalog); err != nil {
		return nil, err
	}
	var out *domain.Reward
	err := s.store.Atomic(ctx, func(r port.Repositories) error {
		cur, err := r.Rewards.GetByID(ctx, id)
		if err != nil {
			return err
		}
		next := rewardFrom(in)
		next.ID, next.PartnerID, next.Status, next.CreatedAt, next.UpdatedAt = cur.ID, cur.PartnerID, cur.Status, cur.CreatedAt, s.clock.Now()
		if err := validateReward(next); err != nil {
			return err
		}
		if err := s.ensureSingleLoot(ctx, r, next); err != nil {
			return err
		}
		changes := cur.ChangesTo(next)
		if err := r.Rewards.Save(ctx, &next); err != nil {
			return err
		}
		out = &next
		return s.audit.Record(ctx, r, a, "reward.update", "reward", id, map[string]any{"name": next.Name, "changes": changes})
	})
	return out, err
}

// SetStatus pauses or resumes a reward; users see a paused reward as unavailable.
func (s *CatalogAdminService) SetStatus(ctx context.Context, a Actor, id string, status domain.RewardStatus) (*domain.Reward, error) {
	if err := a.Require(domain.PermManageCatalog); err != nil {
		return nil, err
	}
	var out *domain.Reward
	err := s.store.Atomic(ctx, func(r port.Repositories) error {
		rw, err := r.Rewards.GetByID(ctx, id)
		if err != nil {
			return err
		}
		rw.Status, rw.UpdatedAt = status, s.clock.Now()
		if err := r.Rewards.Save(ctx, rw); err != nil {
			return err
		}
		out = rw
		return s.audit.Record(ctx, r, a, "reward."+string(status), "reward", id, nil)
	})
	return out, err
}

// ensureSingleLoot keeps one live Loot per partner, so "claim Loot from this QSR" is never ambiguous.
func (s *CatalogAdminService) ensureSingleLoot(ctx context.Context, r port.Repositories, rw domain.Reward) error {
	if rw.Tier != domain.TierLoot {
		return nil
	}
	others, err := r.Rewards.List(ctx, port.RewardFilter{PartnerID: rw.PartnerID, Tier: domain.TierLoot, ActiveOnly: true})
	if err != nil {
		return err
	}
	for _, o := range others {
		if o.ID != rw.ID && regionsOverlap(o.Regions, rw.Regions) {
			return domain.Conflict(domain.CodeConflict, "this partner already has an active Loot reward for those regions")
		}
	}
	return nil
}

// regionsOverlap reports whether two region tag sets can both apply to one user. No tags, or All India, overlaps all.
func regionsOverlap(a, b []domain.RegionGroup) bool {
	for _, g := range []domain.RegionGroup{domain.RegionSouthWest, domain.RegionNorthEast} {
		if (domain.Reward{Regions: a}).OfferedIn(g) && (domain.Reward{Regions: b}).OfferedIn(g) {
			return true
		}
	}
	return false
}

func rewardFrom(in RewardInput) domain.Reward {
	return domain.Reward{
		PartnerID: in.PartnerID, Name: in.Name, Tier: in.Tier, OfferText: in.OfferText, Subtitle: in.Subtitle, MinimumOrder: in.MinimumOrder, FaceValueINR: in.FaceValueINR,
		CouponsPerClaim: in.CouponsPerClaim, CoinCost: in.CoinCost, DailyLimit: in.DailyLimit, MonthlyLimit: in.MonthlyLimit,
		Terms: in.Terms, ImageURL: in.ImageURL, Regions: in.Regions, StartsAt: in.StartsAt, EndsAt: in.EndsAt, LowStockLevel: in.LowStockLevel, SortOrder: in.SortOrder,
	}.WithDefaultLimits()
}

func validateReward(rw domain.Reward) error {
	if err := rw.Validate(); err != nil {
		return err
	}
	return domain.ValidateImageURL("image_url", rw.ImageURL)
}
