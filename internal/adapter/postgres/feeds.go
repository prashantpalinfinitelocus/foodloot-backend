package postgres

import (
	"context"

	"gorm.io/gorm"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

type feedRepo struct{ db *gorm.DB }

func (r *feedRepo) Create(ctx context.Context, f *domain.VoucherFeed) error {
	m := feedFrom(f)
	return mapErr(r.db.WithContext(ctx).Create(&m).Error, "voucher feed")
}

func (r *feedRepo) Save(ctx context.Context, f *domain.VoucherFeed) error {
	m := feedFrom(f)
	return mapErr(r.db.WithContext(ctx).Save(&m).Error, "voucher feed")
}

func (r *feedRepo) Get(ctx context.Context, id string) (*domain.VoucherFeed, error) {
	var m feedModel
	if err := r.db.WithContext(ctx).First(&m, "id = ?", id).Error; err != nil {
		return nil, mapErr(err, "voucher feed")
	}
	return m.toDomain(), nil
}

func (r *feedRepo) List(ctx context.Context, activeOnly bool) ([]domain.VoucherFeed, error) {
	q := r.db.WithContext(ctx).Model(&feedModel{})
	if activeOnly {
		q = q.Where("active = ?", true)
	}
	var rows []feedModel
	if err := q.Order("created_at, id").Find(&rows).Error; err != nil {
		return nil, mapErr(err, "voucher feed")
	}
	out := make([]domain.VoucherFeed, len(rows))
	for i, m := range rows {
		out[i] = *m.toDomain()
	}
	return out, nil
}

func (r *feedRepo) Delete(ctx context.Context, id string) error {
	res := r.db.WithContext(ctx).Delete(&feedModel{}, "id = ?", id)
	if res.Error == nil && res.RowsAffected == 0 {
		return domain.NotFound("voucher feed")
	}
	return mapErr(res.Error, "voucher feed")
}
