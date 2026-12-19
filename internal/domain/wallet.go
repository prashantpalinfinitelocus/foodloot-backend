package domain

import "time"

type EntryKind string

const (
	EntryCredit EntryKind = "credit"
	EntryDebit  EntryKind = "debit"
)

type EntryReason string

const (
	ReasonCodeRedeemed EntryReason = "code_redeemed"
	ReasonStreakBonus  EntryReason = "streak_bonus"
	ReasonRewardClaim  EntryReason = "reward_claim"
	ReasonLootClaim    EntryReason = "loot_claim"
)

// Wallet is the single coin balance for a user; spending never resets earning.
type Wallet struct {
	UserID         string
	Balance        int64
	TotalEarned    int64
	TotalSpent     int64
	ValidCodeCount int
	UpdatedAt      time.Time
}

type WalletEntry struct {
	ID           string
	UserID       string
	Kind         EntryKind
	Amount       int64
	Reason       EntryReason
	RefType      string
	RefID        string
	BalanceAfter int64
	CreatedAt    time.Time
}

// Credit adds coins and returns the ledger line describing it.
func (w *Wallet) Credit(amount int64, reason EntryReason, refType, refID string, now time.Time) WalletEntry {
	w.Balance += amount
	w.TotalEarned += amount
	w.UpdatedAt = now
	return WalletEntry{UserID: w.UserID, Kind: EntryCredit, Amount: amount, Reason: reason, RefType: refType, RefID: refID, BalanceAfter: w.Balance, CreatedAt: now}
}

// Debit removes coins; it fails without touching the wallet when the balance is short.
func (w *Wallet) Debit(amount int64, reason EntryReason, refType, refID string, now time.Time) (WalletEntry, error) {
	if amount > w.Balance {
		return WalletEntry{}, Conflict(CodeInsufficientCoins, "not enough Points")
	}
	w.Balance -= amount
	w.TotalSpent += amount
	w.UpdatedAt = now
	return WalletEntry{UserID: w.UserID, Kind: EntryDebit, Amount: amount, Reason: reason, RefType: refType, RefID: refID, BalanceAfter: w.Balance, CreatedAt: now}, nil
}

// RegisterValidCode counts a redeemed pack and returns its position, which sets the coins it earns.
func (w *Wallet) RegisterValidCode() int {
	w.ValidCodeCount++
	return w.ValidCodeCount
}

// LootProgress is how far the wallet is towards the bumper reward, capped at 1.
func (w Wallet) LootProgress() float64 {
	if w.Balance >= LootCoinThreshold {
		return 1
	}
	return float64(w.Balance) / float64(LootCoinThreshold)
}
