package app

import (
	"context"
	"time"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

type RewardService struct {
	store port.Store
	clock port.Clock
	// monthlyCap mirrors the claim service's programme-wide monthly cap so a tile reads "Limit reached" too.
	monthlyCap int
}

// RewardOption tunes a RewardService.
type RewardOption func(*RewardService)

// WithRewardMonthlyClaimCap is the same cap the claim service enforces (0 = none).
func WithRewardMonthlyClaimCap(n int) RewardOption {
	return func(s *RewardService) { s.monthlyCap = n }
}

func NewRewardService(store port.Store, clock port.Clock, opts ...RewardOption) *RewardService {
	s := &RewardService{store: store, clock: clock}
	for _, o := range opts {
		o(s)
	}
	return s
}

// RewardView is one tile: the reward, its partner, and what this user can do with it right now.
type RewardView struct {
	Reward      domain.Reward
	Partner     domain.Partner
	Eligibility domain.Eligibility
	Stock       int
	// NextExpiry is when the voucher the next claim receives expires; zero when there is no stock.
	NextExpiry time.Time
	// StockLabel is the remaining count shown to users, or zero when stock is not displayed.
	StockLabel int
	LowStock   bool
}

// ValidTill is the validity the offer page shows: the expiry of the voucher the user would receive, so the offer and the
// issued voucher agree; the reward's own end date only when there is no stock to take a date from.
func (v RewardView) ValidTill() time.Time {
	if !v.NextExpiry.IsZero() {
		return v.NextExpiry
	}
	return v.Reward.EndsAt
}

type CatalogueQuery struct {
	PartnerID    string
	Tier         domain.Tier
	EligibleOnly bool
	Search       string // brand name or slug, case-insensitive substring
	SortBy       string // one of the Sort* keys; empty means DefaultSort (value, low to high)
	// Page slices the filtered, sorted list; nil returns everything.
	Page *port.Page
}

type Catalogue struct {
	Rewards      []RewardView
	Total        int // rewards matching the filters, before paging
	Balance      int64
	NearestNeeds int64 // coins missing for the cheapest reward the user cannot yet claim; 0 if none
}

func (s *RewardService) Partners(ctx context.Context) ([]domain.Partner, error) {
	return s.store.Repos().Partners.List(ctx, true)
}

func (s *RewardService) List(ctx context.Context, userID string, q CatalogueQuery) (*Catalogue, error) {
	now := s.clock.Now()
	repos := s.store.Repos()
	if q.Tier != "" && !q.Tier.Valid() {
		return nil, domain.Validation(domain.CodeInvalidInput, "tier must be treat, bite, feast or loot")
	}
	if err := validateSort(q.SortBy); err != nil {
		return nil, err
	}

	wallet, err := repos.Wallets.Get(ctx, userID)
	if err != nil {
		return nil, err
	}
	rewards, err := repos.Rewards.List(ctx, port.RewardFilter{PartnerID: q.PartnerID, Tier: q.Tier, ActiveOnly: true, LiveAt: &now}) // PRD v8: a reward shows only between its start and end dates
	if err != nil {
		return nil, err
	}
	views, err := s.viewsFor(ctx, repos, userID, wallet.Balance, offeredIn(rewards, domain.RegionGroupFrom(ctx)), now)
	if err != nil {
		return nil, err
	}

	out := &Catalogue{Balance: wallet.Balance}
	for _, v := range views {
		if !v.Eligibility.Eligible && v.Eligibility.Reason == domain.ReasonNeedMoreCoins &&
			(out.NearestNeeds == 0 || v.Eligibility.CoinsNeeded < out.NearestNeeds) {
			out.NearestNeeds = v.Eligibility.CoinsNeeded
		}
		if (q.EligibleOnly && !v.Eligibility.Eligible) || !matchesBrand(v.Partner, q.Search) {
			continue
		}
		out.Rewards = append(out.Rewards, v)
	}
	sortRewards(out.Rewards, q.SortBy)
	out.Total = len(out.Rewards)
	if q.Page != nil {
		out.Rewards = paged(out.Rewards, *q.Page)
	}
	return out, nil
}

// offeredIn keeps the rewards the user's region group may see: tagged for it, or for All India.
func offeredIn(rewards []domain.Reward, g domain.RegionGroup) []domain.Reward {
	out := make([]domain.Reward, 0, len(rewards))
	for _, r := range rewards {
		if r.OfferedIn(g) {
			out = append(out, r)
		}
	}
	return out
}

// paged returns the window of items the page asks for; a page past the end is empty.
func paged[T any](items []T, p port.Page) []T {
	if p.Limit <= 0 {
		return items
	}
	start := min(max(p.Offset, 0), len(items))
	return items[start:min(start+p.Limit, len(items))]
}

// PartnerOffers is one partner with the offers this user sees for it, for the Home brand tiles.
type PartnerOffers struct {
	Partner        domain.Partner
	OfferCount     int // every live offer, even when Offers is capped
	ClaimableCount int // offers this user can claim right now
	Offers         []RewardView
}

// PartnerOffers lists every active partner with up to perPartner of its offers in display order. Partners with no
// live offers are still listed so the tile can say so.
func (s *RewardService) PartnerOffers(ctx context.Context, userID string, perPartner int) ([]PartnerOffers, error) {
	partners, err := s.Partners(ctx)
	if err != nil {
		return nil, err
	}
	cat, err := s.List(ctx, userID, CatalogueQuery{})
	if err != nil {
		return nil, err
	}
	out := make([]PartnerOffers, len(partners))
	index := make(map[string]int, len(partners))
	for i, p := range partners {
		out[i] = PartnerOffers{Partner: p, Offers: []RewardView{}}
		index[p.ID] = i
	}
	for _, v := range cat.Rewards {
		i, ok := index[v.Partner.ID]
		if !ok {
			continue
		}
		out[i].OfferCount++
		if v.Eligibility.Eligible {
			out[i].ClaimableCount++
		}
		if len(out[i].Offers) < perPartner {
			out[i].Offers = append(out[i].Offers, v)
		}
	}
	return out, nil
}

func (s *RewardService) Get(ctx context.Context, userID, rewardID string) (*RewardView, error) {
	now := s.clock.Now()
	repos := s.store.Repos()
	reward, err := repos.Rewards.GetByID(ctx, rewardID)
	if err != nil {
		return nil, err
	}
	wallet, err := repos.Wallets.Get(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !reward.OfferedIn(domain.RegionGroupFrom(ctx)) || !reward.LiveAt(now) {
		return nil, domain.NotFound("reward") // a reward tagged for another region does not exist for this user
	}
	views, err := s.viewsFor(ctx, repos, userID, wallet.Balance, []domain.Reward{*reward}, now)
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

func (s *RewardService) viewsFor(ctx context.Context, repos port.Repositories, userID string, balance int64, rewards []domain.Reward, now time.Time) ([]RewardView, error) {
	partners, err := repos.Partners.List(ctx, false)
	if err != nil {
		return nil, err
	}
	byPartner := make(map[string]domain.Partner, len(partners))
	for _, p := range partners {
		byPartner[p.ID] = p
	}
	ids := make([]string, len(rewards))
	for i, r := range rewards {
		ids[i] = r.ID
	}
	stock, err := repos.Coupons.StockByReward(ctx, ids, domain.IssuableAfter(now))
	if err != nil {
		return nil, err
	}
	nextExpiry, err := repos.Coupons.NextExpiryByReward(ctx, ids, domain.IssuableAfter(now))
	if err != nil {
		return nil, err
	}
	lootClaimed, err := repos.Claims.HasLoot(ctx, userID)
	if err != nil {
		return nil, err
	}

	dayStart, monthStart := domain.StartOfISTDay(now), domain.StartOfISTMonth(now)
	claimedAll, err := repos.Claims.CountAllSince(ctx, userID, monthStart)
	if err != nil {
		return nil, err
	}
	views := make([]RewardView, 0, len(rewards))
	for _, r := range rewards {
		partner, ok := byPartner[r.PartnerID]
		if !ok || !partner.Active {
			continue
		}
		today, err := repos.Claims.CountSince(ctx, userID, r.ID, dayStart)
		if err != nil {
			return nil, err
		}
		month, err := repos.Claims.CountSince(ctx, userID, r.ID, monthStart)
		if err != nil {
			return nil, err
		}
		left := stock[r.ID]
		v := RewardView{
			Reward: r, Partner: partner, Stock: left, NextExpiry: nextExpiry[r.ID],
			Eligibility: r.EligibilityFor(domain.Standing{Balance: balance, Stock: left, ClaimedToday: today, ClaimedThisMonth: month, LootClaimed: lootClaimed, ClaimedAllMonth: claimedAll, MonthlyClaimCap: s.monthlyCap}, now),
			LowStock:    r.LowStock(left, partner.ShowLowStock),
		}
		if v.LowStock {
			v.StockLabel = left
		}
		views = append(views, v)
	}
	return views, nil
}
