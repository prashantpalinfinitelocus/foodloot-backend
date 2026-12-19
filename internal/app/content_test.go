package app_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

type fakeSource struct {
	mu    sync.Mutex
	calls map[domain.ContentKey]int
	fail  map[domain.ContentKey]bool
}

func newFakeSource() *fakeSource {
	return &fakeSource{calls: map[domain.ContentKey]int{}, fail: map[domain.ContentKey]bool{}}
}

func (f *fakeSource) Fetch(_ context.Context, c domain.ContentCollection) (any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls[c.Key]++
	if f.fail[c.Key] {
		return nil, errors.New("cms down")
	}
	return string(c.Key), nil
}

type stepClock struct{ now time.Time }

func (c *stepClock) Now() time.Time { return c.now }

func TestContentCachesWithinTTL(t *testing.T) {
	src, clk := newFakeSource(), &stepClock{now: time.Unix(1000, 0)}
	svc := app.NewContentService(src, clk, time.Minute)

	_, err := svc.All(context.Background())
	require.NoError(t, err)
	_, err = svc.All(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, src.calls[domain.ContentFAQs], "second read is served from cache")

	clk.now = clk.now.Add(2 * time.Minute)
	_, err = svc.All(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 2, src.calls[domain.ContentFAQs], "an expired entry is refetched")
}

func TestContentServesStaleWhenCMSFails(t *testing.T) {
	src, clk := newFakeSource(), &stepClock{now: time.Unix(1000, 0)}
	svc := app.NewContentService(src, clk, time.Minute)
	_, err := svc.All(context.Background())
	require.NoError(t, err)

	src.fail[domain.ContentFAQs] = true
	clk.now = clk.now.Add(5 * time.Minute)
	res, err := svc.All(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "faqs", res.Items[domain.ContentFAQs])
	assert.Empty(t, res.Unavailable)
}

func TestContentReportsUnavailableBlock(t *testing.T) {
	src := newFakeSource()
	src.fail[domain.ContentPartners] = true
	svc := app.NewContentService(src, &stepClock{now: time.Unix(1000, 0)}, time.Minute)

	res, err := svc.All(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []domain.ContentKey{domain.ContentPartners}, res.Unavailable)
	assert.Contains(t, res.Items, domain.ContentFAQs)
	assert.NotContains(t, res.Items, domain.ContentPartners)
}

func TestContentWithoutCMSIsUnavailable(t *testing.T) {
	svc := app.NewContentService(nil, &stepClock{}, time.Minute)
	_, err := svc.All(context.Background())
	assert.Equal(t, domain.KindUnavailable, domain.AsError(err).Kind)

	_, err = svc.One(context.Background(), "nope")
	assert.Equal(t, domain.KindNotFound, domain.AsError(err).Kind)
}
