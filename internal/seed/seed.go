// Package seed fills a development database with a mock catalogue, coupons and demo users.
// Values mirror the frontend design frames and stand in until TCCC confirms the final rewards and coin costs.
package seed

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

type partnerSeed struct {
	slug, name, color string
	rewards           []rewardSeed
}

type rewardSeed struct {
	key, title, subtitle, minOrder string
	tier                           domain.Tier
	face                           int64
	perClaim                       int
	cost                           int64
	stock                          int
}

const validDays = 180

// rewardRegions tags the seed rewards that are not offered All India; every other reward is offered everywhere. Two
// McDonald's Bite rewards show the PRD's example: one brand, different rewards per region.
var rewardRegions = map[string][]domain.RegionGroup{
	"mcd-100":    {domain.RegionSouthWest},
	"mcd-100-ne": {domain.RegionNorthEast},
}

var catalogue = []partnerSeed{
	{"dominos", "Domino's", "#006491", []rewardSeed{
		{"dom-50", "Flat ₹50 off", "Any regular pizza", "₹249 before taxes", domain.TierTreat, 50, 1, 30, 60},
		{"dom-100", "Flat ₹100 off", "+ ₹100 Paytm cashback", "₹399 before taxes", domain.TierBite, 100, 1, 100, 40},
		{"dom-150", "Flat ₹150 off", "Any medium pizza", "₹399 before taxes", domain.TierBite, 150, 1, 150, 3},
		{"dom-250", "Flat ₹250 off", "Any large pizza", "₹499 before taxes", domain.TierBite, 250, 1, 250, 30},
		{"dom-500", "Flat ₹500 off", "Pizza party pack", "₹399 before taxes", domain.TierFeast, 500, 1, 280, 25},
		{"dom-750", "Flat ₹750 off", "Family pizza combo", "₹799 before taxes", domain.TierFeast, 750, 1, 400, 0},
		{"dom-2000", "Flat ₹2,000 off", "Pizza party for 10", "₹1,999 before taxes", domain.TierFeast, 2000, 1, 1200, 10},
		{"loot-dominos", "₹9,999 Loot", "3 rewards of ₹3,333", "One reward per order", domain.TierLoot, 3333, 3, domain.LootCoinThreshold, 12},
	}},
	{"mcdonalds", "McDonald's", "#DA291C", []rewardSeed{
		{"mcd-50", "Flat ₹50 off", "Any McSaver meal", "₹199 before taxes", domain.TierTreat, 50, 1, 30, 60},
		{"mcd-100", "Flat ₹100 off", "McAloo Tikki meal", "₹299 before taxes", domain.TierBite, 100, 1, 100, 40},
		{"mcd-100-ne", "Flat ₹100 off", "McSpicy Paneer meal", "₹299 before taxes", domain.TierBite, 100, 1, 100, 40},
		{"mcd-150", "Flat ₹150 off", "Burger combo", "₹399 before taxes", domain.TierBite, 150, 1, 150, 40},
		{"mcd-250", "Flat ₹250 off", "Family bucket meal", "₹499 before taxes", domain.TierBite, 250, 1, 250, 30},
		{"mcd-500", "Flat ₹500 off", "Big meal for 2", "₹399 before taxes", domain.TierFeast, 500, 1, 280, 25},
		{"loot-mcdonalds", "₹9,999 Loot", "3 rewards of ₹3,333", "One reward per order", domain.TierLoot, 3333, 3, domain.LootCoinThreshold, 12},
	}},
	{"wow-momo", "Wow! Momo", "#7B1E3A", []rewardSeed{
		{"wow-50", "Flat ₹50 off", "Any momo plate", "₹199 before taxes", domain.TierTreat, 50, 1, 30, 60},
		{"wow-100", "Flat ₹100 off", "Steamed momo platter", "₹299 before taxes", domain.TierBite, 100, 1, 100, 40},
		{"wow-250", "Flat ₹250 off", "Momo and wrap combo", "₹499 before taxes", domain.TierBite, 250, 1, 250, 30},
		{"wow-500", "Flat ₹500 off", "Momo feast for 2", "₹399 before taxes", domain.TierFeast, 500, 1, 280, 25},
		{"wow-1000", "Flat ₹1,000 off", "Momo party box", "₹999 before taxes", domain.TierFeast, 1000, 1, 600, 15},
		{"wow-2000", "Flat ₹2,000 off", "Office momo party", "₹399 before taxes", domain.TierFeast, 2000, 1, 1500, 10},
		{"loot-wow-momo", "₹9,999 Loot", "3 rewards of ₹3,333", "One reward per order", domain.TierLoot, 3333, 3, domain.LootCoinThreshold, 12},
	}},
}

type userSeed struct {
	mobile, name, email string
	earned              []int64 // one wallet credit per redeemed code, oldest first
	claims              []string
}

// The first two numbers are the OTP bypass logins (OTP 808080 outside production).
var demoUsers = []userSeed{
	{"9999222200", "Aarav Sharma", "aarav.demo@example.com", []int64{4000, 2000, 1500, 1000, 420, 200, 60000}, []string{"dom-150", "mcd-100"}},
	{"9999222201", "Priya Nair", "priya.demo@example.com", []int64{20000, 15000, 10000, 6000, 3000, 2000}, nil},
	{"9999222202", "Rohan Mehta", "rohan.demo@example.com", nil, nil},
	{"9999222203", "Sneha Iyer", "sneha.demo@example.com", []int64{1500, 1200, 500}, nil},
	{"9999222204", "Kabir Singh", "kabir.demo@example.com", []int64{6000, 3000, 1000}, []string{"wow-100"}},
}

type Seeder struct {
	Catalog *app.CatalogAdminService
	Coupons *app.CouponAdminService
	Claims  *app.ClaimService
	Store   port.Store
	IDs     port.IDGenerator
	Actor   app.Actor
	Now     func() time.Time
}

// Run creates the catalogue, publishes coupons and adds demo users with wallets and a few real claims.
func (s *Seeder) Run(ctx context.Context) error {
	existing, err := s.Catalog.ListPartners(ctx, s.Actor)
	if err != nil {
		return err
	}
	if len(existing) > 0 {
		slog.Info("seed skipped: partners already exist", "count", len(existing))
		return nil
	}
	rewards, err := s.catalogue(ctx)
	if err != nil {
		return err
	}
	for _, u := range demoUsers {
		if err := s.user(ctx, u, rewards); err != nil {
			return fmt.Errorf("user %s: %w", u.mobile, err)
		}
	}
	slog.Info("seeded mock data", "partners", len(catalogue), "rewards", len(rewards), "users", len(demoUsers))
	return nil
}

func (s *Seeder) catalogue(ctx context.Context) (map[string]*domain.Reward, error) {
	now := s.Now()
	out := map[string]*domain.Reward{}
	for _, p := range catalogue {
		partner, err := s.Catalog.CreatePartner(ctx, s.Actor, app.PartnerInput{Slug: p.slug, Name: p.name, BrandColor: p.color, ShowLowStock: true, Active: true})
		if err != nil {
			return nil, fmt.Errorf("partner %s: %w", p.slug, err)
		}
		for i, r := range p.rewards {
			reward, err := s.Catalog.CreateReward(ctx, s.Actor, app.RewardInput{
				PartnerID: partner.ID, Name: r.title, Tier: r.tier, OfferText: r.title, Subtitle: r.subtitle, MinimumOrder: r.minOrder,
				FaceValueINR: r.face, CouponsPerClaim: r.perClaim, CoinCost: r.cost,
				Terms:    "Mock terms for testing. Valid once per order on the partner app or website.",
				Regions:  rewardRegions[r.key],
				StartsAt: now.Add(-time.Hour), EndsAt: now.AddDate(0, 0, validDays), LowStockLevel: 5, SortOrder: i,
			})
			if err != nil {
				return nil, fmt.Errorf("reward %s: %w", r.key, err)
			}
			out[r.key] = reward
			if r.stock > 0 {
				if err := s.stock(ctx, reward, p.slug, i, r); err != nil {
					return nil, err
				}
			}
		}
	}
	return out, nil
}

// stock uploads and publishes a file of mock vouchers. Codes are 11 characters (the QSR range is 8 to 12), unique per
// partner by reward index, and expire six months out like a real QSR file.
func (s *Seeder) stock(ctx context.Context, reward *domain.Reward, partnerSlug string, rewardIdx int, r rewardSeed) error {
	var b strings.Builder
	b.WriteString("code,expiry\n")
	prefix := strings.ToUpper(partnerSlug[:3])
	expiry := s.Now().Add(domain.CouponValidity).In(domain.IST).Format("2006-01-02")
	for i := 1; i <= r.stock; i++ {
		fmt.Fprintf(&b, "%s%02d%06d,%s\n", prefix, rewardIdx, i, expiry)
	}
	batch, err := s.Coupons.Upload(ctx, s.Actor, reward.ID, r.key+".csv", []byte(b.String()))
	if err != nil {
		return fmt.Errorf("stock %s: %w", r.key, err)
	}
	if batch.ErrorRows > 0 {
		return fmt.Errorf("stock %s: %d rows rejected: %v", r.key, batch.ErrorRows, batch.Errors[0].Reason)
	}
	_, err = s.Coupons.Publish(ctx, s.Actor, batch.ID)
	return err
}

func (s *Seeder) user(ctx context.Context, u userSeed, rewards map[string]*domain.Reward) error {
	mobile, err := domain.ParseMobile(u.mobile)
	if err != nil {
		return err
	}
	now := s.Now()
	var userID string
	err = s.Store.Atomic(ctx, func(r port.Repositories) error {
		user, _, err := r.Users.GetOrCreate(ctx, mobile, now)
		if err != nil {
			return err
		}
		if err := user.Complete(domain.Onboarding{Name: u.name, Email: u.email, AcceptedTerms: true}, now); err != nil {
			return err
		}
		if err := r.Users.Save(ctx, user); err != nil {
			return err
		}
		userID = user.ID
		wallet, err := r.Wallets.Lock(ctx, user.ID)
		if err != nil {
			return err
		}
		for i, coins := range u.earned {
			at := now.Add(-time.Duration(len(u.earned)-i) * 36 * time.Hour)
			wallet.RegisterValidCode()
			line := wallet.Credit(coins, domain.ReasonCodeRedeemed, "seed", s.IDs.NewID(), at)
			line.ID = s.IDs.NewID()
			if err := r.Wallets.AddEntry(ctx, &line); err != nil {
				return err
			}
		}
		return r.Wallets.Save(ctx, wallet)
	})
	if err != nil {
		return err
	}
	for i, key := range u.claims {
		reward, ok := rewards[key]
		if !ok {
			return fmt.Errorf("unknown reward %q", key)
		}
		if _, err := s.Claims.Claim(ctx, userID, reward.ID, fmt.Sprintf("seed-%s-%d", u.mobile, i)); err != nil {
			return fmt.Errorf("claim %s: %w", key, err)
		}
	}
	return nil
}
