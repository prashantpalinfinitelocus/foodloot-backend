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

type userRepo struct{ db *gorm.DB }

func (r *userRepo) GetByID(ctx context.Context, id string) (*domain.User, error) {
	var m userModel
	if err := r.db.WithContext(ctx).First(&m, "id = ?", id).Error; err != nil {
		return nil, mapErr(err, "user")
	}
	return m.toDomain(), nil
}

func (r *userRepo) GetByMobile(ctx context.Context, mobile domain.Mobile) (*domain.User, error) {
	var m userModel
	if err := r.db.WithContext(ctx).First(&m, "mobile = ?", mobile.String()).Error; err != nil {
		return nil, mapErr(err, "user")
	}
	return m.toDomain(), nil
}

// GetOrCreate inserts with ON CONFLICT DO NOTHING so two first logins racing for one number cannot error.
func (r *userRepo) GetOrCreate(ctx context.Context, mobile domain.Mobile, now time.Time) (*domain.User, bool, error) {
	db := r.db.WithContext(ctx)
	fresh := userModel{ID: uuid.NewString(), Mobile: mobile.String(), Status: string(domain.UserActive), CreatedAt: now, UpdatedAt: now}
	res := db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "mobile"}}, DoNothing: true}).Create(&fresh)
	if res.Error != nil {
		return nil, false, mapErr(res.Error, "user")
	}
	u, err := r.GetByMobile(ctx, mobile)
	return u, res.RowsAffected == 1, err
}

func (r *userRepo) Save(ctx context.Context, u *domain.User) error {
	m := userFrom(u)
	return mapErr(r.db.WithContext(ctx).Save(&m).Error, "user")
}

type otpRepo struct{ db *gorm.DB }

func (r *otpRepo) Create(ctx context.Context, c *domain.OTPChallenge) error {
	m := otpFrom(c)
	return mapErr(r.db.WithContext(ctx).Create(&m).Error, "otp")
}

func (r *otpRepo) Latest(ctx context.Context, mobile domain.Mobile) (*domain.OTPChallenge, error) {
	var m otpModel
	err := r.db.WithContext(ctx).Where("mobile = ?", mobile.String()).Order("created_at DESC").Limit(1).Take(&m).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, mapErr(err, "otp")
	}
	return m.toDomain(), nil
}

// ActiveBlock returns when the mobile's lockout ends, or nil when it is not locked out.
func (r *otpRepo) ActiveBlock(ctx context.Context, mobile domain.Mobile, now time.Time) (*time.Time, error) {
	var m otpModel
	err := r.db.WithContext(ctx).Where("mobile = ? AND blocked_until > ?", mobile.String(), now).Order("blocked_until DESC").Limit(1).Take(&m).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, mapErr(err, "otp")
	}
	return m.BlockedUntil, nil
}

func (r *otpRepo) CountSince(ctx context.Context, mobile domain.Mobile, since time.Time) (int, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&otpModel{}).Where("mobile = ? AND created_at >= ?", mobile.String(), since).Count(&n).Error
	return int(n), mapErr(err, "otp")
}

func (r *otpRepo) Save(ctx context.Context, c *domain.OTPChallenge) error {
	m := otpFrom(c)
	return mapErr(r.db.WithContext(ctx).Save(&m).Error, "otp")
}

func (r *otpRepo) Delete(ctx context.Context, id string) error {
	return mapErr(r.db.WithContext(ctx).Delete(&otpModel{}, "id = ?", id).Error, "otp")
}

func (r *otpRepo) DeleteExpired(ctx context.Context, before time.Time) (int64, error) {
	res := r.db.WithContext(ctx).Where("expires_at < ?", before).Delete(&otpModel{})
	return res.RowsAffected, mapErr(res.Error, "otp")
}

type refreshRepo struct{ db *gorm.DB }

func (r *refreshRepo) Create(ctx context.Context, t *port.RefreshToken) error {
	m := refreshTokenModel{ID: t.ID, UserID: t.UserID, TokenHash: t.TokenHash, FamilyID: t.FamilyID, ExpiresAt: t.ExpiresAt, CreatedAt: t.CreatedAt}
	if !t.LoginAt.IsZero() {
		m.LoginAt = &t.LoginAt
	}
	return mapErr(r.db.WithContext(ctx).Create(&m).Error, "refresh token")
}

func (r *refreshRepo) GetByHash(ctx context.Context, hash string) (*port.RefreshToken, error) {
	var m refreshTokenModel
	if err := r.db.WithContext(ctx).First(&m, "token_hash = ?", hash).Error; err != nil {
		return nil, mapErr(err, "refresh token")
	}
	return m.toPort(), nil
}

func (r *refreshRepo) FamilyActive(ctx context.Context, familyID string, now time.Time) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&refreshTokenModel{}).
		Where("family_id = ? AND revoked_at IS NULL AND expires_at > ?", familyID, now).Limit(1).Count(&n).Error
	return n > 0, mapErr(err, "refresh token")
}

func (r *refreshRepo) RevokeFamily(ctx context.Context, familyID string, now time.Time) error {
	return mapErr(r.db.WithContext(ctx).Model(&refreshTokenModel{}).Where("family_id = ? AND revoked_at IS NULL", familyID).Update("revoked_at", now).Error, "refresh token")
}

func (r *refreshRepo) Revoke(ctx context.Context, id string, now time.Time) error {
	return mapErr(r.db.WithContext(ctx).Model(&refreshTokenModel{}).Where("id = ? AND revoked_at IS NULL", id).Update("revoked_at", now).Error, "refresh token")
}

func (r *refreshRepo) RevokeAllForUser(ctx context.Context, userID string, now time.Time) error {
	return mapErr(r.db.WithContext(ctx).Model(&refreshTokenModel{}).Where("user_id = ? AND revoked_at IS NULL", userID).Update("revoked_at", now).Error, "refresh token")
}
