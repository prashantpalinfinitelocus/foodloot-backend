package postgres

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

type partnerRepo struct{ db *gorm.DB }

func (r *partnerRepo) Create(ctx context.Context, p *domain.Partner) error {
	m := partnerFrom(p)
	return mapErr(r.db.WithContext(ctx).Create(&m).Error, "partner")
}

func (r *partnerRepo) Save(ctx context.Context, p *domain.Partner) error {
	m := partnerFrom(p)
	return mapErr(r.db.WithContext(ctx).Save(&m).Error, "partner")
}

func (r *partnerRepo) GetByID(ctx context.Context, id string) (*domain.Partner, error) {
	var m partnerModel
	if err := r.db.WithContext(ctx).First(&m, "id = ?", id).Error; err != nil {
		return nil, mapErr(err, "partner")
	}
	return m.toDomain(), nil
}

func (r *partnerRepo) List(ctx context.Context, activeOnly bool) ([]domain.Partner, error) {
	q := r.db.WithContext(ctx).Order("name")
	if activeOnly {
		q = q.Where("active = ?", true)
	}
	var rows []partnerModel
	if err := q.Find(&rows).Error; err != nil {
		return nil, mapErr(err, "partner")
	}
	out := make([]domain.Partner, len(rows))
	for i, m := range rows {
		out[i] = *m.toDomain()
	}
	return out, nil
}

func (r *partnerRepo) Delete(ctx context.Context, id string) error {
	return mapErr(r.db.WithContext(ctx).Delete(&partnerModel{}, "id = ?", id).Error, "partner")
}

type rewardRepo struct{ db *gorm.DB }

func (r *rewardRepo) Delete(ctx context.Context, id string) error {
	return mapErr(r.db.WithContext(ctx).Delete(&rewardModel{}, "id = ?", id).Error, "reward")
}

func (r *rewardRepo) Create(ctx context.Context, rw *domain.Reward) error {
	m := rewardFrom(rw)
	return mapErr(r.db.WithContext(ctx).Create(&m).Error, "reward")
}

func (r *rewardRepo) Save(ctx context.Context, rw *domain.Reward) error {
	m := rewardFrom(rw)
	return mapErr(r.db.WithContext(ctx).Save(&m).Error, "reward")
}

func (r *rewardRepo) GetByID(ctx context.Context, id string) (*domain.Reward, error) {
	var m rewardModel
	if err := r.db.WithContext(ctx).First(&m, "id = ?", id).Error; err != nil {
		return nil, mapErr(err, "reward")
	}
	return m.toDomain(), nil
}

func (r *rewardRepo) List(ctx context.Context, f port.RewardFilter) ([]domain.Reward, error) {
	q := r.db.WithContext(ctx).Model(&rewardModel{})
	if f.PartnerID != "" {
		q = q.Where("partner_id = ?", f.PartnerID)
	}
	if f.Tier != "" {
		q = q.Where("tier = ?", string(f.Tier))
	}
	if f.ActiveOnly {
		q = q.Where("status = ?", string(domain.RewardActive))
	}
	if f.LiveAt != nil {
		q = q.Where("starts_at <= ? AND ends_at > ?", *f.LiveAt, *f.LiveAt)
	}
	var rows []rewardModel
	if err := q.Order("sort_order, coin_cost, name").Find(&rows).Error; err != nil {
		return nil, mapErr(err, "reward")
	}
	return rewardsFrom(rows), nil
}

func (r *rewardRepo) LootsForPartner(ctx context.Context, partnerID string, now time.Time) ([]domain.Reward, error) {
	var rows []rewardModel
	err := r.db.WithContext(ctx).
		Where("partner_id = ? AND tier = ? AND status = ? AND starts_at <= ? AND ends_at > ?",
			partnerID, string(domain.TierLoot), string(domain.RewardActive), now, now).
		Order("sort_order, name").Find(&rows).Error
	if err != nil {
		return nil, mapErr(err, "loot reward")
	}
	return rewardsFrom(rows), nil
}

func (r *rewardRepo) UnlockedBetween(ctx context.Context, from, to int64, now time.Time) ([]domain.Reward, error) {
	var rows []rewardModel
	err := r.db.WithContext(ctx).
		Where("coin_cost > ? AND coin_cost <= ? AND status = ? AND starts_at <= ? AND ends_at > ?",
			from, to, string(domain.RewardActive), now, now).
		Find(&rows).Error
	if err != nil {
		return nil, mapErr(err, "reward")
	}
	return rewardsFrom(rows), nil
}

func rewardsFrom(rows []rewardModel) []domain.Reward {
	out := make([]domain.Reward, len(rows))
	for i, m := range rows {
		out[i] = *m.toDomain()
	}
	return out
}

type batchRepo struct{ db *gorm.DB }

func (r *batchRepo) Create(ctx context.Context, b *domain.CouponBatch) error {
	m := batchFrom(b)
	return mapErr(r.db.WithContext(ctx).Create(&m).Error, "coupon batch")
}

func (r *batchRepo) Save(ctx context.Context, b *domain.CouponBatch) error {
	m := batchFrom(b)
	return mapErr(r.db.WithContext(ctx).Save(&m).Error, "coupon batch")
}

func (r *batchRepo) Get(ctx context.Context, id string) (*domain.CouponBatch, error) {
	var m batchModel
	if err := r.db.WithContext(ctx).First(&m, "id = ?", id).Error; err != nil {
		return nil, mapErr(err, "coupon batch")
	}
	return m.toDomain(), nil
}

func (r *batchRepo) List(ctx context.Context, rewardID string, p port.Page) ([]domain.CouponBatch, int64, error) {
	q := r.db.WithContext(ctx).Model(&batchModel{})
	if rewardID != "" {
		// A multi-reward file has no reward of its own, so also match batches that hold vouchers of this reward.
		holds := r.db.Session(&gorm.Session{NewDB: true}).Model(&couponModel{}).Select("batch_id").Where("reward_id = ?", rewardID)
		q = q.Where("reward_id = ? OR id IN (?)", rewardID, holds)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, mapErr(err, "coupon batch")
	}
	limit, offset := pageOf(p)
	var rows []batchModel
	if err := q.Order("created_at DESC").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, mapErr(err, "coupon batch")
	}
	out := make([]domain.CouponBatch, len(rows))
	for i, m := range rows {
		out[i] = *m.toDomain()
	}
	return out, total, nil
}

func (r *batchRepo) Delete(ctx context.Context, id string) error {
	return mapErr(r.db.WithContext(ctx).Delete(&batchModel{}, "id = ?", id).Error, "coupon batch")
}

func (r *batchRepo) DeleteByReward(ctx context.Context, rewardID string) (int64, error) {
	res := r.db.WithContext(ctx).Delete(&batchModel{}, "reward_id = ?", rewardID)
	return res.RowsAffected, mapErr(res.Error, "coupon batch")
}

func (r *batchRepo) DeleteByPartner(ctx context.Context, partnerID string) (int64, error) {
	res := r.db.WithContext(ctx).Delete(&batchModel{}, "partner_id = ?", partnerID)
	return res.RowsAffected, mapErr(res.Error, "coupon batch")
}

type removalRepo struct{ db *gorm.DB }

func (r *removalRepo) Create(ctx context.Context, rem *domain.CouponRemoval) error {
	m := removalFrom(rem)
	return mapErr(r.db.WithContext(ctx).Create(&m).Error, "removal")
}

func (r *removalRepo) Save(ctx context.Context, rem *domain.CouponRemoval) error {
	m := removalFrom(rem)
	return mapErr(r.db.WithContext(ctx).Save(&m).Error, "removal")
}

func (r *removalRepo) Get(ctx context.Context, id string) (*domain.CouponRemoval, error) {
	var m removalModel
	if err := r.db.WithContext(ctx).First(&m, "id = ?", id).Error; err != nil {
		return nil, mapErr(err, "removal")
	}
	return m.toDomain(), nil
}
