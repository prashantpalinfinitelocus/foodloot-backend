package app

import (
	"context"
	"log/slog"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// LimitResetService lets operations give a user a fresh day of code entry (one valid code, five rejected attempts, no block; the monthly cap is untouched).
type LimitResetService struct {
	store port.Store
	clock port.Clock
}

func NewLimitResetService(store port.Store, clock port.Clock) *LimitResetService {
	return &LimitResetService{store: store, clock: clock}
}

// ResetResult says what the reset touched.
type ResetResult struct {
	Mobile  domain.Mobile
	Cleared int64
	Today   Allowance
}

// ResetDaily clears today's code-entry limits for the user with this mobile number. Entries and Points stay as they are;
// only their weight in the limits is removed. It runs under the user's wallet lock, like code entry, so it cannot interleave
// with an entry in flight.
func (s *LimitResetService) ResetDaily(ctx context.Context, rawMobile string) (*ResetResult, error) {
	mobile, err := domain.ParseMobile(rawMobile)
	if err != nil {
		return nil, err
	}
	user, err := s.store.Repos().Users.GetByMobile(ctx, mobile)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	res := &ResetResult{Mobile: mobile}
	err = s.store.Atomic(ctx, func(r port.Repositories) error {
		if _, err := r.Wallets.Lock(ctx, user.ID); err != nil {
			return err
		}
		res.Cleared, err = r.Redemptions.ClearLimits(ctx, user.ID, domain.ISTDay(now), domain.AttemptWindowStart(now), now)
		return err
	})
	if err != nil {
		return nil, err
	}
	res.Today = Allowance{ValidLimit: domain.DailyValidCodeLimit, TriesLeft: domain.DailyInvalidAttemptLimit}
	slog.Info("ops reset the daily code limits", "mobile", domain.LogSafe(mobile.Masked()), "entries_cleared", res.Cleared)
	return res, nil
}
