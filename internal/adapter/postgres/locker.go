package postgres

import (
	"context"

	"gorm.io/gorm"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
)

// Locker serialises jobs across instances with a Postgres advisory lock held on one connection.
type Locker struct{ db *gorm.DB }

var _ port.JobLocker = (*Locker)(nil)

func NewLocker(db *gorm.DB) *Locker { return &Locker{db: db} }

func (l *Locker) WithLock(ctx context.Context, key int64, fn func(ctx context.Context) error) (bool, error) {
	ran := false
	err := l.db.WithContext(ctx).Connection(func(conn *gorm.DB) error {
		var got bool
		if err := conn.Raw("SELECT pg_try_advisory_lock(?)", key).Scan(&got).Error; err != nil { // GORM cannot express advisory locks
			return err
		}
		if !got {
			return nil
		}
		defer conn.Exec("SELECT pg_advisory_unlock(?)", key)
		ran = true
		return fn(ctx)
	})
	return ran, mapErr(err, "job lock")
}
