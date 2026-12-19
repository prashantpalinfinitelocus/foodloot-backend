package integration

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/security"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// gatedMix holds every Mix Code call until released, then answers with the configured verdict.
type gatedMix struct {
	release chan struct{}
	outcome domain.CodeOutcome
	err     error
}

func (g *gatedMix) Redeem(ctx context.Context, _ string, _ port.MixRef) (domain.CodeOutcome, error) {
	select {
	case <-g.release:
		return g.outcome, g.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (e *env) slowCodeService(g *gatedMix) *app.CodeService {
	audit := app.NewAuditService(e.store, e.clock, security.UUIDGenerator{})
	fraud := app.NewFraudService(e.store, e.clock, security.UUIDGenerator{}, audit)
	return app.NewCodeService(e.store, g, e.clock, security.UUIDGenerator{}, app.NewMetricsService(e.store, e.clock), fraud,
		app.CodeConfig{Pepper: "code-pepper", ConfirmAfter: 30 * time.Millisecond})
}

func TestSlowMixCodeAnswersConfirmingThenCreditsOnce(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)
	g := &gatedMix{release: make(chan struct{}), outcome: domain.OutcomeAccepted}
	svc := e.slowCodeService(g)

	res, err := svc.Redeem(e.ctx, id, "SLOW000001", "slow-key")
	require.NoError(t, err)
	assert.Equal(t, domain.ResultConfirming, res.Result)
	assert.Zero(t, e.balance(id), "no Points until Mix Code confirms")

	poll, err := svc.Status(e.ctx, id, "slow-key")
	require.NoError(t, err)
	assert.Equal(t, domain.ResultConfirming, poll.Result, "polling while it is still pending")
	again, err := svc.Redeem(e.ctx, id, "SLOW000001", "slow-key")
	require.NoError(t, err)
	assert.Equal(t, domain.ResultConfirming, again.Result, "a retry with the same key never starts a second call")

	close(g.release)
	svc.Drain(e.ctx)
	final, err := svc.Status(e.ctx, id, "slow-key")
	require.NoError(t, err)
	assert.Equal(t, domain.ResultValid, final.Result)
	assert.Equal(t, int64(10), final.CoinsEarned)
	assert.Equal(t, int64(10), e.balance(id), "Points are added once")
}

func TestSlowMixCodeFailureFreesTheCode(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)
	g := &gatedMix{release: make(chan struct{}), err: fmt.Errorf("mix down")}
	svc := e.slowCodeService(g)

	res, err := svc.Redeem(e.ctx, id, "SLOW000002", "slow-key-2")
	require.NoError(t, err)
	assert.Equal(t, domain.ResultConfirming, res.Result)

	close(g.release)
	svc.Drain(e.ctx)
	_, err = svc.Status(e.ctx, id, "slow-key-2")
	assert.Equal(t, domain.CodeServiceUnavailable, errCode(err), "a technical failure is reported and the code is not used up")
	assert.Zero(t, e.balance(id))

	// The code is free again: a fresh attempt gets through.
	ok := &gatedMix{release: make(chan struct{}), outcome: domain.OutcomeAccepted}
	close(ok.release)
	retry, err := e.slowCodeService(ok).Redeem(e.ctx, id, "SLOW000002", "slow-key-3")
	require.NoError(t, err)
	assert.Equal(t, domain.ResultValid, retry.Result)
}

func TestRecoverCreditsAConfirmingEntryMixCodeAccepted(t *testing.T) {
	e := newEnv(t)
	id := e.login(true)
	g := &gatedMix{release: make(chan struct{}), outcome: domain.OutcomeAccepted}
	svc := e.slowCodeService(g)
	res, err := svc.Redeem(e.ctx, id, "SLOW000004", "slow-key-4")
	require.NoError(t, err)
	require.Equal(t, domain.ResultConfirming, res.Result)
	close(g.release)
	svc.Drain(e.ctx)
	credited, released := e.code.Recover(e.ctx, 10)
	assert.Zero(t, credited+released, "nothing left for recovery once the background call landed")
	assert.Equal(t, int64(10), e.balance(id))
}
