package postgres

import (
	"encoding/json"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// models lists every table, in dependency-free order: the schema uses application-level references, not foreign keys,
// so wallet and coupon writes stay cheap on the hot path.
func models() []any {
	return []any{
		&userModel{}, &otpModel{}, &refreshTokenModel{}, &walletModel{}, &walletEntryModel{}, &redemptionModel{},
		&partnerModel{}, &rewardModel{}, &couponModel{}, &batchModel{}, &removalModel{}, &claimModel{},
		&streakModel{}, &streakAwardModel{}, &deviceModel{}, &profileAnswerModel{}, &notificationModel{}, &deliveryModel{},
		&adminModel{}, &auditModel{}, &flagModel{}, &settingModel{}, &counterModel{}, &feedModel{},
	}
}

// Migrate creates or updates the schema. It is additive and safe to run on every start.
func Migrate(db *gorm.DB) error {
	if err := db.AutoMigrate(models()...); err != nil {
		return fmt.Errorf("auto-migrate: %w", err)
	}
	return renameLegacyCoin(db)
}

// renameLegacyCoin moves a stored "sips" coin name to Points, the currency name in PRD v7. Idempotent: it only
// touches a row that still carries the old name, so an admin's later choice is left alone.
func renameLegacyCoin(db *gorm.DB) error {
	var m settingModel
	err := db.First(&m, "key = ?", settingsKey).Error
	if err == gorm.ErrRecordNotFound {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load settings: %w", err)
	}
	var s domain.Settings
	if json.Unmarshal([]byte(m.Value), &s) != nil || !strings.EqualFold(s.CoinName, "sips") {
		return nil
	}
	s.CoinName = domain.DefaultCoinName
	raw, err := json.Marshal(s)
	if err != nil {
		return fmt.Errorf("encode settings: %w", err)
	}
	return db.Model(&m).Update("value", string(raw)).Error
}
