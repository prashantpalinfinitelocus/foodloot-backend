package postgres

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

type profileAnswerRepo struct{ db *gorm.DB }

func (r *profileAnswerRepo) Save(ctx context.Context, userID string, answers map[string]string, now time.Time) error {
	rows := make([]profileAnswerModel, 0, len(answers))
	for q, v := range answers {
		rows = append(rows, profileAnswerModel{UserID: userID, Question: q, Value: v, UpdatedAt: now})
	}
	return mapErr(r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "question"}},
		DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
	}).Create(&rows).Error, "profile answer")
}

func (r *profileAnswerRepo) List(ctx context.Context, userID string) ([]domain.ProfileAnswer, error) {
	var rows []profileAnswerModel
	if err := r.db.WithContext(ctx).Where("user_id = ?", userID).Order("question").Find(&rows).Error; err != nil {
		return nil, mapErr(err, "profile answer")
	}
	out := make([]domain.ProfileAnswer, len(rows))
	for i, m := range rows {
		out[i] = domain.ProfileAnswer{UserID: m.UserID, Question: m.Question, Value: m.Value, UpdatedAt: m.UpdatedAt}
	}
	return out, nil
}
