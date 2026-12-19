package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

type walletRepo struct{ db *gorm.DB }

// Lock creates the wallet on first use, then takes a row lock that serialises every coin movement of this user.
func (r *walletRepo) Lock(ctx context.Context, userID string) (*domain.Wallet, error) {
	db := r.db.WithContext(ctx)
	seed := walletModel{UserID: userID, UpdatedAt: time.Now()}
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&seed).Error; err != nil {
		return nil, mapErr(err, "wallet")
	}
	var m walletModel
	if err := lockForUpdate(db).First(&m, "user_id = ?", userID).Error; err != nil {
		return nil, mapErr(err, "wallet")
	}
	return m.toDomain(), nil
}

// Get reads the wallet, treating a user who never earned as an empty one.
func (r *walletRepo) Get(ctx context.Context, userID string) (*domain.Wallet, error) {
	var m walletModel
	err := r.db.WithContext(ctx).First(&m, "user_id = ?", userID).Error
	if err == gorm.ErrRecordNotFound {
		return &domain.Wallet{UserID: userID}, nil
	}
	if err != nil {
		return nil, mapErr(err, "wallet")
	}
	return m.toDomain(), nil
}

func (r *walletRepo) Save(ctx context.Context, w *domain.Wallet) error {
	m := walletFrom(w)
	return mapErr(r.db.WithContext(ctx).Save(&m).Error, "wallet")
}

func (r *walletRepo) AddEntry(ctx context.Context, e *domain.WalletEntry) error {
	if e.ID == "" {
		e.ID = uuid.NewString()
	}
	m := walletEntryModel{
		ID: e.ID, UserID: e.UserID, Kind: string(e.Kind), Amount: e.Amount, Reason: string(e.Reason),
		RefType: e.RefType, RefID: e.RefID, BalanceAfter: e.BalanceAfter, CreatedAt: e.CreatedAt,
	}
	return mapErr(r.db.WithContext(ctx).Create(&m).Error, "wallet entry")
}

func (r *walletRepo) Entries(ctx context.Context, userID string, f port.EntryFilter) ([]domain.WalletEntry, int64, error) {
	q := r.db.WithContext(ctx).Model(&walletEntryModel{}).Where("user_id = ?", userID)
	if f.Kind != nil {
		q = q.Where("kind = ?", string(*f.Kind))
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, mapErr(err, "wallet entry")
	}
	limit, offset := pageOf(f.Page)
	var rows []walletEntryModel
	if err := q.Order("created_at DESC, id DESC").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, mapErr(err, "wallet entry")
	}
	out := make([]domain.WalletEntry, len(rows))
	for i, m := range rows {
		out[i] = m.toDomain()
	}
	return out, total, nil
}

type streakRepo struct{ db *gorm.DB }

func (r *streakRepo) Lock(ctx context.Context, userID string) (*domain.Streak, error) {
	db := r.db.WithContext(ctx)
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&streakModel{UserID: userID}).Error; err != nil {
		return nil, mapErr(err, "streak")
	}
	var m streakModel
	if err := lockForUpdate(db).First(&m, "user_id = ?", userID).Error; err != nil {
		return nil, mapErr(err, "streak")
	}
	return &domain.Streak{UserID: m.UserID, Current: m.Current, Longest: m.Longest, LastDay: m.LastDay, RunID: m.RunID}, nil
}

func (r *streakRepo) Get(ctx context.Context, userID string) (*domain.Streak, error) {
	var m streakModel
	err := r.db.WithContext(ctx).First(&m, "user_id = ?", userID).Error
	if err == gorm.ErrRecordNotFound {
		return &domain.Streak{UserID: userID}, nil
	}
	if err != nil {
		return nil, mapErr(err, "streak")
	}
	return &domain.Streak{UserID: m.UserID, Current: m.Current, Longest: m.Longest, LastDay: m.LastDay, RunID: m.RunID}, nil
}

func (r *streakRepo) Save(ctx context.Context, s *domain.Streak) error {
	m := streakModel{UserID: s.UserID, Current: s.Current, Longest: s.Longest, LastDay: s.LastDay, RunID: s.RunID}
	return mapErr(r.db.WithContext(ctx).Save(&m).Error, "streak")
}

func (r *streakRepo) AddAward(ctx context.Context, userID string, runID, milestone int, bonus int64, now time.Time) error {
	m := streakAwardModel{UserID: userID, RunID: runID, Milestone: milestone, Bonus: bonus, CreatedAt: now}
	return mapErr(r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&m).Error, "streak award")
}

type deviceRepo struct{ db *gorm.DB }

func (r *deviceRepo) Upsert(ctx context.Context, d *domain.Device) error {
	m := deviceModel{ID: d.ID, UserID: d.UserID, Token: d.Token, Platform: d.Platform, CreatedAt: d.CreatedAt, LastSeen: d.LastSeen}
	return mapErr(r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "token"}},
		DoUpdates: clause.AssignmentColumns([]string{"user_id", "platform", "last_seen"}),
	}).Create(&m).Error, "device")
}

func (r *deviceRepo) Delete(ctx context.Context, userID, token string) error {
	return mapErr(r.db.WithContext(ctx).Where("user_id = ? AND token = ?", userID, token).Delete(&deviceModel{}).Error, "device")
}

func (r *deviceRepo) Remove(ctx context.Context, token string) error {
	return mapErr(r.db.WithContext(ctx).Where("token = ?", token).Delete(&deviceModel{}).Error, "device")
}

func (r *deviceRepo) ListByUser(ctx context.Context, userID string) ([]domain.Device, error) {
	var rows []deviceModel
	if err := r.db.WithContext(ctx).Where("user_id = ?", userID).Find(&rows).Error; err != nil {
		return nil, mapErr(err, "device")
	}
	out := make([]domain.Device, len(rows))
	for i, m := range rows {
		out[i] = domain.Device{ID: m.ID, UserID: m.UserID, Token: m.Token, Platform: m.Platform, CreatedAt: m.CreatedAt, LastSeen: m.LastSeen}
	}
	return out, nil
}
