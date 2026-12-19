// Package postgres implements the application's repositories on PostgreSQL through GORM.
package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

const (
	pgUniqueViolation = "23505"
	pgCheckViolation  = "23514"
)

// Store is the unit of work. Repos reads on the pool; Atomic runs every repository call inside one transaction.
type Store struct{ db *gorm.DB }

var _ port.Store = (*Store)(nil)

func NewStore(db *gorm.DB) *Store { return &Store{db: db} }

func (s *Store) Repos() port.Repositories { return newRepositories(s.db) }

func (s *Store) Atomic(ctx context.Context, fn func(r port.Repositories) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error { return fn(newRepositories(tx)) })
}

func newRepositories(db *gorm.DB) port.Repositories {
	return port.Repositories{
		Users:          &userRepo{db},
		OTPs:           &otpRepo{db},
		RefreshTokens:  &refreshRepo{db},
		Wallets:        &walletRepo{db},
		Redemptions:    &redemptionRepo{db},
		Partners:       &partnerRepo{db},
		Rewards:        &rewardRepo{db},
		Coupons:        &couponRepo{db},
		Batches:        &batchRepo{db},
		Removals:       &removalRepo{db},
		Claims:         &claimRepo{db},
		Streaks:        &streakRepo{db},
		Devices:        &deviceRepo{db},
		Notifications:  &notificationRepo{db},
		Deliveries:     &deliveryRepo{db},
		PushSignals:    &pushSignalRepo{db},
		ProfileAnswers: &profileAnswerRepo{db},
		Admins:         &adminRepo{db},
		Audit:          &auditRepo{db},
		Fraud:          &fraudRepo{db},
		Settings:       &settingsRepo{db},
		Metrics:        &metricsRepo{db},
		VoucherReport:  &voucherReportRepo{db},
		Feeds:          &feedRepo{db},
	}
}

// mapErr turns driver errors into domain errors so nothing above this package ever sees GORM or pgx.
func mapErr(err error, what string) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, gorm.ErrRecordNotFound):
		return domain.NotFound(what)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return domain.Unavailable("the request was cancelled")
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case pgUniqueViolation:
			return domain.Conflict(domain.CodeConflict, what+" already exists")
		case pgCheckViolation:
			return domain.Conflict(domain.CodeConflict, what+" violates a rule")
		}
	}
	var de *domain.Error
	if errors.As(err, &de) {
		return err
	}
	return domain.Internal("database error", err)
}

// lockForUpdate adds SELECT ... FOR UPDATE to a query.
func lockForUpdate(db *gorm.DB) *gorm.DB { return db.Clauses(clause.Locking{Strength: "UPDATE"}) }

// freshSession starts a session that does not inherit conditions from the query it was built from.
func freshSession(db *gorm.DB) *gorm.DB { return db.Session(&gorm.Session{NewDB: true}) }

func pageOf(p port.Page) (limit, offset int) {
	limit, offset = p.Limit, p.Offset
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}
