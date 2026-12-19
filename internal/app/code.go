package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

type CodeService struct {
	store    port.Store
	mix      port.MixCodeGateway
	clock    port.Clock
	ids      port.IDGenerator
	counter  Counter
	flags    FlagRaiser
	notifier notifier
	cfg      CodeConfig
	campaign domain.CampaignWindow
	inflight sync.WaitGroup // Mix Code calls that outlived their request; Drain waits for them on shutdown
}

// CodeConfig holds the secrets and rules of code entry. Length is the exact code length the Mix Code programme issues; 0 allows a range.
type CodeConfig struct {
	Pepper string
	Length int
	// ConfirmAfter is how long a request waits for Mix Code before answering "confirming". The call keeps running
	// in the background and credits the Points when it lands. Zero waits for the answer however long it takes.
	ConfirmAfter time.Duration
	// MixTimeout bounds the background call so a hung Mix Code cannot hold a code forever. Zero means 30 seconds.
	MixTimeout time.Duration
}

const defaultMixTimeout = 30 * time.Second

// CodeOption tunes a CodeService.
type CodeOption func(*CodeService)

// WithCodeCampaign closes code entry once the campaign window is over.
func WithCodeCampaign(c domain.CampaignWindow) CodeOption {
	return func(s *CodeService) { s.campaign = c }
}

func NewCodeService(store port.Store, mix port.MixCodeGateway, clock port.Clock, ids port.IDGenerator,
	counter Counter, flags FlagRaiser, cfg CodeConfig, opts ...CodeOption) *CodeService {
	s := &CodeService{store: store, mix: mix, clock: clock, ids: ids, counter: counter, flags: flags,
		notifier: notifier{ids: ids, clock: clock}, cfg: cfg}
	for _, o := range opts {
		o(s)
	}
	return s
}

type StreakUpdate struct {
	Days       int
	BonusCoins int64
	Milestone  int
}

type RedeemResult struct {
	Result domain.CodeResult
	// TriesLeft is how many rejected attempts remain today; set whenever Mix Code rejected the code (wrong, used, not
	// eligible) and when entry is locked (then zero).
	TriesLeft int
	// BlockedUntil is when code entry reopens after the fifth rejected attempt of a day; zero while entry is open.
	BlockedUntil time.Time
	// LimitType says which valid-code cap was reached; set only on a limit result.
	LimitType    domain.LimitType
	CoinsEarned  int64
	Balance      int64
	Sequence     int
	Streak       *StreakUpdate
	LootUnlocked bool
	Replayed     bool
}

// Redeem enters a pack code for a user.
//
// The flow is built so a code is never counted twice and never lost:
//  1. reserve a daily slot and the code itself (pending) in a short transaction,
//  2. ask Mix Code outside any transaction, since it is a network call,
//  3. credit coins and finish the entry in one transaction.
//
// If Mix Code accepts but step 3 fails, MixRedeemedAt is already stored and Recover finishes the job.
func (s *CodeService) Redeem(ctx context.Context, userID, rawCode, idempotencyKey string) (*RedeemResult, error) {
	user, err := s.store.Repos().Users.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if err := requireProfile(user); err != nil {
		return nil, err
	}
	// A badly formatted code never reaches Mix Code, but it still uses up a rejected attempt like any other wrong code.
	code, err := domain.NormalizeCode(rawCode, s.cfg.Length)
	malformed := err != nil
	if malformed {
		code = domain.ClipRawCode(rawCode)
	}
	if idempotencyKey != "" {
		if prior, err := s.store.Repos().Redemptions.GetByIdempotencyKey(ctx, userID, idempotencyKey); err == nil {
			return s.replay(ctx, prior)
		} else if !errors.Is(err, domain.NotFound("")) {
			return nil, err
		}
	}

	if err := s.campaign.Guard(s.clock.Now()); err != nil { // after the replay above, so an answer already given still shows
		return nil, err
	}
	entry, early, err := s.reserve(ctx, userID, code, idempotencyKey, malformed)
	if err != nil || early != nil {
		return early, err
	}

	return s.confirm(ctx, entry, code)
}

// confirm asks Mix Code and settles the entry. The call runs detached from the request so a slow answer is never
// lost: if it takes longer than ConfirmAfter the caller gets "confirming" and the entry stays pending until the
// call lands (or, after a crash, until Recover finishes it). The caller polls with the same Idempotency-Key.
func (s *CodeService) confirm(ctx context.Context, entry *domain.Redemption, code string) (*RedeemResult, error) {
	var (
		res  *RedeemResult
		rerr error
		done = make(chan struct{})
	)
	bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), cmpOr(s.cfg.MixTimeout, defaultMixTimeout))
	s.inflight.Add(1)
	go func() {
		defer s.inflight.Done()
		defer cancel()
		defer close(done)
		res, rerr = s.settle(bg, entry, code)
	}()
	if s.cfg.ConfirmAfter <= 0 {
		<-done
		return res, rerr
	}
	timer := time.NewTimer(s.cfg.ConfirmAfter)
	defer timer.Stop()
	select {
	case <-done:
		return res, rerr
	case <-timer.C:
	case <-ctx.Done():
	}
	return &RedeemResult{Result: domain.ResultConfirming}, nil
}

func cmpOr(d, fallback time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return fallback
}

// settle applies Mix Code's verdict: reject, release on a technical failure, or credit the Points.
func (s *CodeService) settle(ctx context.Context, entry *domain.Redemption, code string) (*RedeemResult, error) {
	outcome, err := s.mix.Redeem(ctx, code, port.MixRef{TransactionID: entry.ID, ConsumerID: entry.UserID})
	if err != nil {
		s.release(ctx, entry, domain.RedemptionError)
		slog.ErrorContext(ctx, "mix code unavailable", "error", err)
		return nil, domain.Unavailable("Something went wrong. Please try again, your code is not used up.")
	}
	if outcome != domain.OutcomeAccepted {
		return s.reject(ctx, entry, outcome)
	}

	now := s.clock.Now()
	entry.MixRedeemedAt = &now
	if err := s.store.Repos().Redemptions.Save(ctx, entry); err != nil {
		slog.ErrorContext(ctx, "could not stamp mix redemption; recovery cannot see this entry", "entry", entry.ID, "error", err)
	}
	return s.complete(ctx, entry.ID)
}

// Drain waits for background Mix Code calls to finish; call it on shutdown so no accepted code is left half-credited.
func (s *CodeService) Drain(ctx context.Context) {
	done := make(chan struct{})
	go func() { s.inflight.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// Status reports where an entry stands, for a client polling after a "confirming" answer. It looks the entry up by the
// Idempotency-Key the original request carried and returns the same result the request would have.
func (s *CodeService) Status(ctx context.Context, userID, idempotencyKey string) (*RedeemResult, error) {
	prior, err := s.store.Repos().Redemptions.GetByIdempotencyKey(ctx, userID, idempotencyKey)
	if err != nil {
		return nil, err
	}
	return s.replay(ctx, prior)
}

// reserve applies the daily rules in order and holds the code. A non-nil early result means the attempt ends here
// without calling Mix Code: the 24 hour block, the daily or monthly valid-code cap, a malformed code, or a code that is
// already held. Everything runs under the user's wallet lock, so concurrent submissions see each other.
func (s *CodeService) reserve(ctx context.Context, userID, code, key string, malformed bool) (*domain.Redemption, *RedeemResult, error) {
	now := s.clock.Now()
	entry := &domain.Redemption{
		ID: s.ids.NewID(), UserID: userID, CodeHash: domain.HashCode(s.cfg.Pepper, code), CodeMask: domain.MaskCode(code),
		Status: domain.RedemptionPending, ISTDay: domain.ISTDay(now), IdempotencyKey: key, CreatedAt: now, UpdatedAt: now,
	}
	var early *RedeemResult
	var limit *domain.ValidCodeLimit
	err := s.store.Atomic(ctx, func(r port.Repositories) error {
		if _, err := r.Wallets.Lock(ctx, userID); err != nil { // serialises this user's entries
			return err
		}
		standing, err := s.standing(ctx, r, userID, now)
		if err != nil {
			return err
		}
		if standing.Blocked() {
			early = &RedeemResult{Result: domain.ResultLocked, BlockedUntil: standing.BlockedUntil}
			return nil
		}
		if limit, err = s.limitReached(ctx, r, userID, now); err != nil {
			return err
		}
		if limit != nil {
			// The user's own code still confirming holds the slot that fills the cap: a second tap on it is the same
			// request again, not a new code.
			own, err := s.ownPending(ctx, r, entry)
			if err != nil {
				return err
			}
			if own {
				limit, early = nil, &RedeemResult{Result: domain.ResultConfirming, Replayed: true}
				return nil
			}
			early = &RedeemResult{Result: domain.ResultLimit, LimitType: limit.Type}
			return nil
		}
		if malformed {
			early, err = s.recordRejected(ctx, r, entry, domain.RedemptionInvalid)
			return err
		}
		if err := r.Redemptions.Create(ctx, entry); err != nil {
			if errors.Is(err, port.ErrCodeAlreadyHeld) {
				early, err = s.heldElsewhere(ctx, r, entry)
				return err
			}
			return err
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	if limit != nil {
		s.counter.Count(ctx, limit.Metric)
	}
	return entry, early, nil
}

// limitReached returns the first valid-code cap the user has already filled, or nil if another code fits.
func (s *CodeService) limitReached(ctx context.Context, r port.Repositories, userID string, now time.Time) (*domain.ValidCodeLimit, error) {
	for i := range domain.ValidCodeLimits {
		l := &domain.ValidCodeLimits[i]
		used, err := r.Redemptions.CountCommitted(ctx, userID, l.Window(now))
		if err != nil {
			return nil, fmt.Errorf("count %s codes: %w", l.Type, err)
		}
		if l.Reached(used) {
			return l, nil
		}
	}
	return nil, nil
}

// ownPending reports whether the entry's code is already held, still confirming, by the same user.
func (s *CodeService) ownPending(ctx context.Context, r port.Repositories, entry *domain.Redemption) (bool, error) {
	holder, err := r.Redemptions.FindLive(ctx, entry.CodeHash)
	if errors.Is(err, domain.NotFound("")) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("find live code: %w", err)
	}
	return holder.UserID == entry.UserID && holder.Status == domain.RedemptionPending, nil
}

// standing reads the user's rejected attempts and applies the daily and 24 hour rules.
func (s *CodeService) standing(ctx context.Context, r port.Repositories, userID string, now time.Time) (domain.AttemptStanding, error) {
	attempts, err := r.Redemptions.InvalidAttemptsSince(ctx, userID, domain.AttemptWindowStart(now))
	if err != nil {
		return domain.AttemptStanding{}, err
	}
	return domain.StandingAt(attempts, now), nil
}

// heldElsewhere settles a code that is already pending or valid. Re-sending the user's own pending code is the same
// request twice by accident: it is not counted and the caller is told it is still confirming. A code another user is
// still confirming is refused without counting, since that entry may yet fail. Anything else (already redeemed, by this
// user or someone else) is a duplicate and uses a rejected attempt.
func (s *CodeService) heldElsewhere(ctx context.Context, r port.Repositories, entry *domain.Redemption) (*RedeemResult, error) {
	holder, err := r.Redemptions.FindLive(ctx, entry.CodeHash)
	if err == nil && holder.Status == domain.RedemptionPending {
		if holder.UserID == entry.UserID {
			return &RedeemResult{Result: domain.ResultConfirming, Replayed: true}, nil
		}
		return &RedeemResult{Result: domain.ResultUsed}, nil
	}
	if err != nil && !errors.Is(err, domain.NotFound("")) {
		return nil, err
	}
	return s.recordRejected(ctx, r, entry, domain.RedemptionUsed)
}

// recordRejected stores an attempt that ends without Mix Code's help and answers with the user's new standing.
func (s *CodeService) recordRejected(ctx context.Context, r port.Repositories, entry *domain.Redemption, status domain.RedemptionStatus) (*RedeemResult, error) {
	entry.Status = status
	if err := r.Redemptions.Create(ctx, entry); err != nil {
		return nil, err
	}
	return s.rejection(ctx, r, entry)
}

// rejection builds the answer for an entry that was rejected, with tries left and, if this was the fifth, the block.
func (s *CodeService) rejection(ctx context.Context, r port.Repositories, entry *domain.Redemption) (*RedeemResult, error) {
	standing, err := s.standing(ctx, r, entry.UserID, s.clock.Now())
	if err != nil {
		return nil, err
	}
	return &RedeemResult{Result: entry.Result(), TriesLeft: standing.TriesLeft, BlockedUntil: standing.BlockedUntil}, nil
}

func (s *CodeService) reject(ctx context.Context, entry *domain.Redemption, outcome domain.CodeOutcome) (*RedeemResult, error) {
	entry.Status = outcome.StatusFor()
	entry.UpdatedAt = s.clock.Now()
	repos := s.store.Repos()
	if err := repos.Redemptions.Save(ctx, entry); err != nil {
		return nil, err
	}
	s.watchInvalidSpike(ctx, entry)
	return s.rejection(ctx, repos, entry)
}

// watchInvalidSpike flags a user who keeps guessing codes, for a human to look at.
func (s *CodeService) watchInvalidSpike(ctx context.Context, entry *domain.Redemption) {
	if entry.Status != domain.RedemptionInvalid {
		return
	}
	attempts, err := s.store.Repos().Redemptions.InvalidAttemptsSince(ctx, entry.UserID, s.clock.Now().Add(-24*time.Hour))
	if err == nil && len(attempts) >= domain.InvalidCodeSpikeThreshold {
		s.flags.Raise(ctx, domain.FlagInvalidCodes, "user", entry.UserID, map[string]any{"invalid_last_24h": len(attempts)})
	}
}

// release frees the slot and the code after a technical failure. It must survive a cancelled request context.
func (s *CodeService) release(ctx context.Context, entry *domain.Redemption, status domain.RedemptionStatus) {
	entry.Status = status
	entry.UpdatedAt = s.clock.Now()
	if err := s.store.Repos().Redemptions.Save(context.WithoutCancel(ctx), entry); err != nil {
		slog.ErrorContext(ctx, "could not release redemption", "entry", entry.ID, "error", err)
	}
}

// complete credits the coins for an accepted entry. It is idempotent so retries and recovery are safe.
func (s *CodeService) complete(ctx context.Context, entryID string) (*RedeemResult, error) {
	var result *RedeemResult
	err := s.store.Atomic(ctx, func(r port.Repositories) error {
		entry, err := r.Redemptions.Get(ctx, entryID)
		if err != nil {
			return err
		}
		wallet, err := r.Wallets.Lock(ctx, entry.UserID)
		if err != nil {
			return err
		}
		if entry.Status == domain.RedemptionValid {
			result = &RedeemResult{Result: domain.ResultValid, CoinsEarned: entry.Coins, Balance: wallet.Balance, Sequence: entry.Sequence, Replayed: true}
			return nil
		}
		if entry.Status != domain.RedemptionPending {
			return domain.Conflict(domain.CodeConflict, "this entry can no longer be completed")
		}
		settings, err := r.Settings.Load(ctx)
		if err != nil {
			return err
		}

		now := s.clock.Now()
		before := wallet.Balance
		seq := wallet.RegisterValidCode()
		coins := domain.CoinsForSequence(seq)
		credit := wallet.Credit(coins, domain.ReasonCodeRedeemed, "redemption", entry.ID, now)
		credit.ID = s.ids.NewID()
		if err := r.Wallets.AddEntry(ctx, &credit); err != nil {
			return err
		}
		result = &RedeemResult{Result: domain.ResultValid, CoinsEarned: coins, Sequence: seq}

		if settings.StreaksEnabled {
			if result.Streak, err = s.advanceStreak(ctx, r, wallet, entry, now); err != nil {
				return err
			}
		}
		result.Balance = wallet.Balance
		result.LootUnlocked = before < domain.LootCoinThreshold && wallet.Balance >= domain.LootCoinThreshold

		entry.Status, entry.Sequence, entry.Coins, entry.UpdatedAt = domain.RedemptionValid, seq, coins, now
		if err := r.Redemptions.Save(ctx, entry); err != nil {
			return err
		}
		if err := r.Wallets.Save(ctx, wallet); err != nil {
			return err
		}
		return s.enqueueNotifications(ctx, r, entry.UserID, settings.CoinName, seq, coins, before, wallet, now)
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s *CodeService) advanceStreak(ctx context.Context, r port.Repositories, wallet *domain.Wallet, entry *domain.Redemption, now time.Time) (*StreakUpdate, error) {
	streak, err := r.Streaks.Lock(ctx, entry.UserID)
	if err != nil {
		return nil, err
	}
	award := streak.Register(entry.ISTDay)
	update := &StreakUpdate{Days: streak.Current}
	if award != nil {
		line := wallet.Credit(award.Bonus, domain.ReasonStreakBonus, "streak", entry.ID, now)
		line.ID = s.ids.NewID()
		if err := r.Wallets.AddEntry(ctx, &line); err != nil {
			return nil, err
		}
		if err := r.Streaks.AddAward(ctx, entry.UserID, streak.RunID, award.Milestone, award.Bonus, now); err != nil {
			return nil, err
		}
		update.BonusCoins, update.Milestone = award.Bonus, award.Milestone
	}
	return update, r.Streaks.Save(ctx, streak)
}

func (s *CodeService) enqueueNotifications(ctx context.Context, r port.Repositories, userID, coin string, seq int, earned, before int64, w *domain.Wallet, now time.Time) error {
	var out []*domain.Notification
	if seq == 1 {
		out = append(out, s.notifier.welcome(userID, coin, earned, w.Balance))
	}
	unlocked, err := r.Rewards.UnlockedBetween(ctx, before, w.Balance, now)
	if err != nil {
		return err
	}
	for _, rw := range unlocked {
		if rw.Tier != domain.TierLoot {
			out = append(out, s.notifier.rewardUnlocked(userID, rw))
		}
	}
	if before < domain.LootCoinThreshold && w.Balance >= domain.LootCoinThreshold {
		out = append(out, s.notifier.lootUnlocked(userID))
	}
	for _, n := range out {
		if err := r.Notifications.Enqueue(ctx, n); err != nil {
			return err
		}
	}
	return nil
}

func (s *CodeService) replay(ctx context.Context, prior *domain.Redemption) (*RedeemResult, error) {
	switch prior.Status {
	case domain.RedemptionPending:
		return &RedeemResult{Result: domain.ResultConfirming, Replayed: true}, nil
	case domain.RedemptionValid:
		w, err := s.store.Repos().Wallets.Get(ctx, prior.UserID)
		if err != nil {
			return nil, err
		}
		return &RedeemResult{Result: domain.ResultValid, CoinsEarned: prior.Coins, Balance: w.Balance, Sequence: prior.Sequence, Replayed: true}, nil
	case domain.RedemptionError:
		return nil, domain.Unavailable("Something went wrong. Please try again, your code is not used up.")
	default:
		res := &RedeemResult{Result: prior.Result(), Replayed: true}
		if prior.Status.CountsAsInvalidAttempt() { // a replay reports the standing as it is now
			standing, err := s.standing(ctx, s.store.Repos(), prior.UserID, s.clock.Now())
			if err != nil {
				return nil, err
			}
			res.TriesLeft, res.BlockedUntil = standing.TriesLeft, standing.BlockedUntil
		}
		return res, nil
	}
}

// Allowance is what a user may still do today, for the client to show before they type a code.
type Allowance struct {
	ValidUsed, ValidLimit     int
	MonthlyUsed, MonthlyLimit int
	TriesLeft                 int
	BlockedUntil              time.Time
}

// Allowance reports today's valid-code use and rejected-attempt standing for a user.
func (s *CodeService) Allowance(ctx context.Context, userID string) (*Allowance, error) {
	now := s.clock.Now()
	repos := s.store.Repos()
	used, err := repos.Redemptions.CountCommitted(ctx, userID, domain.ValidCodeLimitOf(domain.LimitDaily).Window(now))
	if err != nil {
		return nil, err
	}
	monthly, err := repos.Redemptions.CountCommitted(ctx, userID, domain.ValidCodeLimitOf(domain.LimitMonthly).Window(now))
	if err != nil {
		return nil, err
	}
	standing, err := s.standing(ctx, repos, userID, now)
	if err != nil {
		return nil, err
	}
	return &Allowance{ValidUsed: used, ValidLimit: domain.DailyValidCodeLimit, MonthlyUsed: monthly, MonthlyLimit: domain.MonthlyValidCodeLimit, TriesLeft: standing.TriesLeft, BlockedUntil: standing.BlockedUntil}, nil
}

// Recover finishes entries a crash left behind: accepted by Mix Code but not credited, or never answered.
func (s *CodeService) Recover(ctx context.Context, batch int) (credited, released int) {
	stale, err := s.store.Repos().Redemptions.StalePending(ctx, s.clock.Now().Add(-domain.StalePendingAfter), batch)
	if err != nil {
		slog.ErrorContext(ctx, "load stale redemptions", "error", err)
		return 0, 0
	}
	for i := range stale {
		entry := stale[i]
		if entry.MixRedeemedAt == nil {
			s.release(ctx, &entry, domain.RedemptionError)
			released++
			continue
		}
		if _, err := s.complete(ctx, entry.ID); err != nil {
			slog.ErrorContext(ctx, "recover redemption", "entry", entry.ID, "error", err)
			continue
		}
		credited++
	}
	return credited, released
}
