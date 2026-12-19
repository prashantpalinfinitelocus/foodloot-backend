package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

type fakeMedia struct {
	calls int
	fail  bool
}

func (f *fakeMedia) Files(context.Context) ([]domain.MediaAsset, error) {
	f.calls++
	if f.fail {
		return nil, errors.New("cms down")
	}
	return []domain.MediaAsset{{ID: 1, Name: "a.png"}}, nil
}

func TestMediaCachesAndServesStale(t *testing.T) {
	src, clk := &fakeMedia{}, &stepClock{now: time.Unix(1000, 0)}
	svc := app.NewMediaService(src, clk, time.Minute)

	_, err := svc.List(context.Background())
	require.NoError(t, err)
	_, err = svc.List(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, src.calls, "second read is served from cache")

	clk.now = clk.now.Add(2 * time.Minute)
	src.fail = true
	got, err := svc.List(context.Background())
	require.NoError(t, err, "the last copy is served when the CMS is down")
	assert.Len(t, got, 1)
	assert.Equal(t, 2, src.calls)
}

func TestMediaUnavailableWithoutCacheOrSource(t *testing.T) {
	clk := &stepClock{now: time.Unix(1000, 0)}
	_, err := app.NewMediaService(&fakeMedia{fail: true}, clk, time.Minute).List(context.Background())
	require.Error(t, err)
	_, err = app.NewMediaService(nil, clk, time.Minute).List(context.Background())
	require.Error(t, err)
}
