package postgres

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

type redemptionRepo struct{ db *gorm.DB }

// Create uses ON CONFLICT DO NOTHING instead of catching the unique violation: inside a transaction a failed
// INSERT would poison the whole transaction, and a held code is an expected outcome, not an error.
func (r *redemptionRepo) Create(ctx context.Context, e *domain.Redemption) error {
	m := redemptionFrom(e)
	res := r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&m)
	if res.Error != nil {
		return mapErr(res.Error, "redemption")
	}
	if res.RowsAffected == 0 {
		if e.IdempotencyKey != "" {
			if _, err := r.GetByIdempotencyKey(ctx, e.UserID, e.IdempotencyKey); err == nil {
				return domain.Conflict(domain.CodeConflict, "this request was already submitted")
			}
		}
		return port.ErrCodeAlreadyHeld
	}
	return nil
}

func (r *redemptionRepo) GetByIdempotencyKey(ctx context.Context, userID, key string) (*domain.Redemption, error) {
	var m redemptionModel
	if err := r.db.WithContext(ctx).First(&m, "user_id = ? AND idempotency_key = ?", userID, key).Error; err != nil {
		return nil, mapErr(err, "redemption")
	}
	return m.toDomain(), nil
}

func (r *redemptionRepo) Get(ctx context.Context, id string) (*domain.Redemption, error) {
	var m redemptionModel
	if err := r.db.WithContext(ctx).First(&m, "id = ?", id).Error; err != nil {
		return nil, mapErr(err, "redemption")
	}
	return m.toDomain(), nil
}

func (r *redemptionRepo) Save(ctx context.Context, e *domain.Redemption) error {
	m := redemptionFrom(e)
	return mapErr(r.db.WithContext(ctx).Save(&m).Error, "redemption")
}

func (r *redemptionRepo) CountCommitted(ctx context.Context, userID string, w domain.CommittedWindow) (int, error) {
	var n int64
	// ist_day is YYYY-MM-DD, so string order is date order and no entry has a future day.
	q := r.db.WithContext(ctx).Model(&redemptionModel{}).
		Where("user_id = ? AND ist_day >= ? AND status IN ?", userID, w.FromDay, []string{string(domain.RedemptionPending), string(domain.RedemptionValid)})
	if !w.IncludeCleared {
		q = q.Where("limits_cleared_at IS NULL")
	}
	err := q.Count(&n).Error
	return int(n), mapErr(err, "redemption")
}

func (r *redemptionRepo) InvalidAttemptsSince(ctx context.Context, userID string, since time.Time) ([]domain.InvalidAttempt, error) {
	statuses := domain.RejectedStatuses()
	names := make([]string, len(statuses))
	for i, st := range statuses {
		names[i] = string(st)
	}
	var rows []redemptionModel
	err := r.db.WithContext(ctx).Select("ist_day", "created_at").
		Where("user_id = ? AND status IN ? AND created_at >= ? AND limits_cleared_at IS NULL", userID, names, since).Order("created_at").Find(&rows).Error
	if err != nil {
		return nil, mapErr(err, "redemption")
	}
	out := make([]domain.InvalidAttempt, len(rows))
	for i, m := range rows {
		out[i] = domain.InvalidAttempt{ISTDay: m.ISTDay, At: m.CreatedAt}
	}
	return out, nil
}

func (r *redemptionRepo) FindLive(ctx context.Context, codeHash string) (*domain.Redemption, error) {
	var m redemptionModel
	err := r.db.WithContext(ctx).Where("code_hash = ? AND status IN ?", codeHash,
		[]string{string(domain.RedemptionPending), string(domain.RedemptionValid)}).Take(&m).Error
	if err != nil {
		return nil, mapErr(err, "redemption")
	}
	return m.toDomain(), nil
}

func (r *redemptionRepo) StalePending(ctx context.Context, before time.Time, limit int) ([]domain.Redemption, error) {
	var rows []redemptionModel
	err := r.db.WithContext(ctx).Where("status = ? AND created_at < ?", string(domain.RedemptionPending), before).
		Order("created_at").Limit(limit).Find(&rows).Error
	if err != nil {
		return nil, mapErr(err, "redemption")
	}
	out := make([]domain.Redemption, len(rows))
	for i, m := range rows {
		out[i] = *m.toDomain()
	}
	return out, nil
}

func (r *redemptionRepo) LastValidAt(ctx context.Context, userID string) (*time.Time, error) {
	var m redemptionModel
	err := r.db.WithContext(ctx).Where("user_id = ? AND status = ?", userID, string(domain.RedemptionValid)).Order("created_at DESC").Limit(1).Take(&m).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, mapErr(err, "redemption")
	}
	return &m.CreatedAt, nil
}

// ClearLimits stops a user's entries of the given IST day, and any made since the block window opened, from counting towards the
// daily limits. History is kept: only the marker is set.
func (r *redemptionRepo) ClearLimits(ctx context.Context, userID, istDay string, since, now time.Time) (int64, error) {
	res := r.db.WithContext(ctx).Model(&redemptionModel{}).
		Where("user_id = ? AND limits_cleared_at IS NULL AND (ist_day = ? OR created_at >= ?)", userID, istDay, since).
		Update("limits_cleared_at", now)
	return res.RowsAffected, mapErr(res.Error, "redemption")
}
