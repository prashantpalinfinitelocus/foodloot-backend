package domain_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

func TestReportReferences(t *testing.T) {
	assert.Equal(t, "RW-0012", domain.RewardRef(12))
	assert.Equal(t, "LS-0041", domain.LootSetRef(41))
	at := time.Date(2027, 7, 12, 20, 14, 0, 0, domain.IST)
	assert.Equal(t, "FL-2707-88412", domain.ClaimRef(88412, at))
	assert.Equal(t, "U-8F3K21A9C0D2", domain.UserRef("8f3k21a9-c0d2-4e5f-8a9b-0c1d2e3f4a5b"))
}

func TestCouponHistoryIsInTimeOrder(t *testing.T) {
	t0 := time.Date(2027, 3, 1, 10, 0, 0, 0, domain.IST)
	pub := t0.Add(time.Hour)
	removed := t0.Add(48 * time.Hour)
	batch := &domain.CouponBatch{FileName: "a.csv", CreatedAt: t0, PublishedAt: &pub}

	gone := domain.Coupon{Status: domain.CouponRemoved, RemovedAt: &removed, ExpiresAt: t0.AddDate(0, 6, 0)}
	h := domain.CouponHistory(gone, batch, "Riya", t0.Add(72*time.Hour))
	assert.Equal(t, []domain.CouponStatus{domain.CouponStaged, domain.CouponAvailable, domain.CouponRemoved}, []domain.CouponStatus{h[0].Status, h[1].Status, h[2].Status})
	assert.Equal(t, "Uploaded in a.csv by Riya", h[0].Note)

	lapsed := domain.Coupon{Status: domain.CouponAvailable, ExpiresAt: t0.AddDate(0, 6, 0)}
	h = domain.CouponHistory(lapsed, batch, "", t0.AddDate(0, 7, 0))
	assert.Equal(t, domain.CouponExpired, h[len(h)-1].Status, "past its date counts as expired before the sweep runs")
	assert.Equal(t, domain.CouponExpired, lapsed.EffectiveStatus(t0.AddDate(0, 7, 0)))

	api := domain.CouponHistory(lapsed, &domain.CouponBatch{Source: domain.SourceAPI, CreatedAt: t0}, "", t0)
	assert.Equal(t, "Received from the API feed", api[0].Note)
}
