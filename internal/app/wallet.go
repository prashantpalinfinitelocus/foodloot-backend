package app

import (
	"context"
	"time"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

type WalletService struct {
	store port.Store
	clock port.Clock
	until time.Time
}

// NewWalletService takes the campaign end so the wallet can show "Valid till" without hard-coding a date.
func NewWalletService(store port.Store, clock port.Clock, campaignEnd time.Time) *WalletService {
	return &WalletService{store: store, clock: clock, until: campaignEnd}
}

type StreakView struct {
	Enabled bool
	Current int
	Longest int
	AtRisk  bool
}

type WalletSummary struct {
	Wallet        domain.Wallet
	CoinName      string
	LootThreshold int64
	LootValueINR  int64
	LootProgress  float64
	ValidUntil    time.Time
	Streak        StreakView
}

func (s *WalletService) Summary(ctx context.Context, userID string) (*WalletSummary, error) {
	repos := s.store.Repos()
	wallet, err := repos.Wallets.Get(ctx, userID)
	if err != nil {
		return nil, err
	}
	settings, err := repos.Settings.Load(ctx)
	if err != nil {
		return nil, err
	}
	out := &WalletSummary{
		Wallet: *wallet, CoinName: settings.CoinName, LootThreshold: domain.LootCoinThreshold,
		LootValueINR: domain.LootValueINR, LootProgress: wallet.LootProgress(), ValidUntil: s.until,
		Streak: StreakView{Enabled: settings.StreaksEnabled},
	}
	if settings.StreaksEnabled {
		st, err := repos.Streaks.Get(ctx, userID)
		if err != nil {
			return nil, err
		}
		today := domain.ISTDay(s.clock.Now())
		out.Streak.Longest, out.Streak.AtRisk = st.Longest, st.AtRisk(today)
		if st.ActiveOn(today) {
			out.Streak.Current = st.Current
		}
	}
	return out, nil
}

// EntryLine is a ledger entry with a label a person can read, e.g. "Code added" or "Domino's · Flat Rs 50 off".
type EntryLine struct {
	domain.WalletEntry
	Title    string
	ClaimRef string // the Claim ID of the claim behind a reward or Loot entry; blank for other entries
}

// Entries lists the Earned or Spent tab, newest first, each with a readable title.
func (s *WalletService) Entries(ctx context.Context, userID string, kind *domain.EntryKind, p port.Page) ([]EntryLine, int64, error) {
	repos := s.store.Repos()
	entries, total, err := repos.Wallets.Entries(ctx, userID, port.EntryFilter{Kind: kind, Page: p})
	if err != nil {
		return nil, 0, err
	}
	var claimIDs []string
	for _, e := range entries {
		if e.RefType == "claim" {
			claimIDs = append(claimIDs, e.RefID)
		}
	}
	named, err := repos.Claims.Describe(ctx, claimIDs)
	if err != nil {
		return nil, 0, err
	}
	refs, err := repos.Claims.Refs(ctx, claimIDs)
	if err != nil {
		return nil, 0, err
	}
	lines := make([]EntryLine, len(entries))
	for i, e := range entries {
		lines[i] = EntryLine{WalletEntry: e, Title: entryTitle(e, named), ClaimRef: refs[e.RefID]}
	}
	return lines, total, nil
}

func entryTitle(e domain.WalletEntry, claims map[string]string) string {
	switch e.Reason {
	case domain.ReasonCodeRedeemed:
		return "Code added"
	case domain.ReasonStreakBonus:
		return "Streak bonus"
	case domain.ReasonLootClaim:
		if name, ok := claims[e.RefID]; ok {
			return "Loot · " + name
		}
		return "Loot claimed"
	}
	if name, ok := claims[e.RefID]; ok {
		return name
	}
	return "Reward claimed"
}
