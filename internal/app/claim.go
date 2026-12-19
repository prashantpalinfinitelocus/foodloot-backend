package app

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

type ClaimService struct {
	store    port.Store
	clock    port.Clock
	ids      port.IDGenerator
	counter  Counter
	flags    FlagRaiser
	notifier notifier
	campaign domain.CampaignWindow
	// monthlyCap is how many rewards one user may claim in an IST month, whichever they are. Zero means no cap.
	monthlyCap int
}

// ClaimOption tunes a ClaimService.
type ClaimOption func(*ClaimService)

// WithMonthlyClaimCap limits how many rewards one user may claim per IST month across all rewards (0 = no cap).
func WithMonthlyClaimCap(n int) ClaimOption {
	return func(s *ClaimService) { s.monthlyCap = n }
}

// WithClaimCampaign closes new claims once the campaign window is over.
func WithClaimCampaign(c domain.CampaignWindow) ClaimOption {
	return func(s *ClaimService) { s.campaign = c }
}

func NewClaimService(store port.Store, clock port.Clock, ids port.IDGenerator, counter Counter, flags FlagRaiser, opts ...ClaimOption) *ClaimService {
	s := &ClaimService{store: store, clock: clock, ids: ids, counter: counter, flags: flags, notifier: notifier{ids: ids, clock: clock}}
	for _, o := range opts {
		o(s)
	}
	return s
}

type ClaimResult struct {
	Claim    domain.Claim
	Reward   domain.Reward
	Partner  domain.Partner
	Coupons  []domain.Coupon
	Balance  int64
	Replayed bool
}

// Claim exchanges coins for coupons. Everything happens in one transaction under the user's wallet lock, so
// a failure at any step leaves coins and coupons untouched and a repeated request with the same key changes nothing.
func (s *ClaimService) Claim(ctx context.Context, userID, rewardID, idempotencyKey string) (*ClaimResult, error) {
	if idempotencyKey == "" {
		return nil, domain.Validation(domain.CodeIdempotencyMissing, "an Idempotency-Key header is required")
	}
	var out *ClaimResult
	err := s.store.Atomic(ctx, func(r port.Repositories) error {
		user, err := r.Users.GetByID(ctx, userID)
		if err != nil {
			return err
		}
		if err := requireProfile(user); err != nil {
			return err
		}
		wallet, err := r.Wallets.Lock(ctx, userID)
		if err != nil {
			return err
		}
		if prior, err := r.Claims.GetByIdempotencyKey(ctx, userID, idempotencyKey); err == nil {
			out, err = s.replay(ctx, r, prior, wallet.Balance)
			return err
		} else if !errors.Is(err, domain.NotFound("")) {
			return err
		}

		if err := s.campaign.Guard(s.clock.Now()); err != nil { // after the replay above, so a claim made in time still shows
			return err
		}
		reward, err := r.Rewards.GetByID(ctx, rewardID)
		if err != nil {
			return err
		}
		partner, err := r.Partners.GetByID(ctx, reward.PartnerID)
		if err != nil {
			return err
		}
		if !partner.Active {
			return domain.Conflict(domain.CodeRewardUnavailable, "this reward is no longer available")
		}
		if !reward.OfferedIn(domain.RegionGroupFrom(ctx)) { // checked again here: the region follows the current request
			return domain.Conflict(domain.CodeRewardUnavailable, "this reward is not available in your region")
		}

		now := s.clock.Now()
		standing, err := s.standing(ctx, r, userID, reward, wallet.Balance, now)
		if err != nil {
			return err
		}
		if err := reward.EligibilityFor(standing, now).ClaimError(reward.Tier); err != nil {
			return err
		}

		claim := &domain.Claim{
			ID: s.ids.NewID(), UserID: userID, RewardID: reward.ID, PartnerID: reward.PartnerID, Tier: reward.Tier,
			CoinCost: reward.CoinCost, IdempotencyKey: idempotencyKey, CreatedAt: now,
		}
		coupons, err := r.Coupons.Issue(ctx, reward.ID, reward.CouponsPerClaim, domain.IssuableAfter(now), userID, claim.ID, now)
		if err != nil {
			return err
		}
		if len(coupons) < reward.CouponsPerClaim {
			return domain.Conflict(domain.CodeSoldOut, "this reward is sold out")
		}
		if err := r.Claims.Create(ctx, claim); err != nil {
			return err
		}
		reason := domain.ReasonRewardClaim
		if reward.Tier == domain.TierLoot {
			reason = domain.ReasonLootClaim
		}
		line, err := wallet.Debit(reward.CoinCost, reason, "claim", claim.ID, now)
		if err != nil {
			return err
		}
		line.ID = s.ids.NewID()
		if err := r.Wallets.AddEntry(ctx, &line); err != nil {
			return err
		}
		if err := r.Wallets.Save(ctx, wallet); err != nil {
			return err
		}
		if err := r.Notifications.Enqueue(ctx, s.notifier.rewardClaimed(userID, claim.ID, *reward)); err != nil {
			return err
		}
		out = &ClaimResult{Claim: *claim, Reward: *reward, Partner: *partner, Coupons: coupons, Balance: wallet.Balance}
		return nil
	})
	if err != nil {
		s.recordFailure(ctx, userID, err)
		return nil, err
	}
	return out, nil
}

// ClaimLoot claims the bumper reward from the partner the user picked.
func (s *ClaimService) ClaimLoot(ctx context.Context, userID, partnerID, idempotencyKey string) (*ClaimResult, error) {
	loots, err := s.store.Repos().Rewards.LootsForPartner(ctx, partnerID, s.clock.Now())
	if err != nil {
		return nil, err
	}
	for _, reward := range loots {
		if reward.OfferedIn(domain.RegionGroupFrom(ctx)) {
			return s.Claim(ctx, userID, reward.ID, idempotencyKey)
		}
	}
	return nil, domain.Conflict(domain.CodeRewardUnavailable, "this partner has no Loot available right now")
}

func (s *ClaimService) standing(ctx context.Context, r port.Repositories, userID string, reward *domain.Reward, balance int64, now time.Time) (domain.Standing, error) {
	stock, err := r.Coupons.StockByReward(ctx, []string{reward.ID}, domain.IssuableAfter(now))
	if err != nil {
		return domain.Standing{}, err
	}
	today, err := r.Claims.CountSince(ctx, userID, reward.ID, domain.StartOfISTDay(now))
	if err != nil {
		return domain.Standing{}, err
	}
	month, err := r.Claims.CountSince(ctx, userID, reward.ID, domain.StartOfISTMonth(now))
	if err != nil {
		return domain.Standing{}, err
	}
	loot, err := r.Claims.HasLoot(ctx, userID)
	if err != nil {
		return domain.Standing{}, err
	}
	all, err := r.Claims.CountAllSince(ctx, userID, domain.StartOfISTMonth(now))
	if err != nil {
		return domain.Standing{}, err
	}
	return domain.Standing{Balance: balance, Stock: stock[reward.ID], ClaimedToday: today, ClaimedThisMonth: month, LootClaimed: loot,
		ClaimedAllMonth: all, MonthlyClaimCap: s.monthlyCap}, nil
}

func (s *ClaimService) replay(ctx context.Context, r port.Repositories, prior *domain.Claim, balance int64) (*ClaimResult, error) {
	reward, err := r.Rewards.GetByID(ctx, prior.RewardID)
	if err != nil {
		return nil, err
	}
	partner, err := r.Partners.GetByID(ctx, prior.PartnerID)
	if err != nil {
		return nil, err
	}
	coupons, _, err := r.Coupons.Search(ctx, port.CouponFilter{ClaimID: prior.ID, Page: port.Page{Limit: 50}})
	if err != nil {
		return nil, err
	}
	return &ClaimResult{Claim: *prior, Reward: *reward, Partner: *partner, Coupons: coupons, Balance: balance, Replayed: true}, nil
}

// recordFailure counts expected claim failures by reason for the dashboard; outside the rolled-back transaction.
func (s *ClaimService) recordFailure(ctx context.Context, userID string, err error) {
	de := domain.AsError(err)
	if de.Kind == domain.KindInternal {
		slog.ErrorContext(ctx, "claim failed", "user", domain.LogSafe(userID), "error", domain.LogSafe(err.Error()))
		return
	}
	s.counter.Count(ctx, domain.MetricClaimFailedPrefx+string(de.Code))
}

// Wins lists one page of claimed coupons for My wins, newest first, with the total held.
func (s *ClaimService) Wins(ctx context.Context, userID string, p port.Page) ([]port.Win, int64, error) {
	return s.store.Repos().Coupons.Wins(ctx, userID, p)
}
