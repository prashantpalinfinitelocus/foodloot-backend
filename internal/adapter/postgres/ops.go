package postgres

import (
	"context"
	"encoding/json"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

type claimRepo struct{ db *gorm.DB }

func (r *claimRepo) Create(ctx context.Context, c *domain.Claim) error {
	m := claimFrom(c)
	return mapErr(r.db.WithContext(ctx).Create(&m).Error, "claim")
}

func (r *claimRepo) GetByIdempotencyKey(ctx context.Context, userID, key string) (*domain.Claim, error) {
	var m claimModel
	if err := r.db.WithContext(ctx).First(&m, "user_id = ? AND idempotency_key = ?", userID, key).Error; err != nil {
		return nil, mapErr(err, "claim")
	}
	return m.toDomain(), nil
}

func (r *claimRepo) Get(ctx context.Context, id string) (*domain.Claim, error) {
	var m claimModel
	if err := r.db.WithContext(ctx).First(&m, "id = ?", id).Error; err != nil {
		return nil, mapErr(err, "claim")
	}
	return m.toDomain(), nil
}

func (r *claimRepo) CountSince(ctx context.Context, userID, rewardID string, since time.Time) (int, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&claimModel{}).Where("user_id = ? AND reward_id = ? AND created_at >= ?", userID, rewardID, since).Count(&n).Error
	return int(n), mapErr(err, "claim")
}

func (r *claimRepo) CountAllSince(ctx context.Context, userID string, since time.Time) (int, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&claimModel{}).Where("user_id = ? AND created_at >= ?", userID, since).Count(&n).Error
	return int(n), mapErr(err, "claim")
}

func (r *claimRepo) HasLoot(ctx context.Context, userID string) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&claimModel{}).Where("user_id = ? AND tier = ?", userID, string(domain.TierLoot)).Count(&n).Error
	return n > 0, mapErr(err, "claim")
}

func (r *claimRepo) DeleteByReward(ctx context.Context, rewardID string) (int64, error) {
	res := r.db.WithContext(ctx).Delete(&claimModel{}, "reward_id = ?", rewardID)
	return res.RowsAffected, mapErr(res.Error, "claim")
}

func (r *claimRepo) Describe(ctx context.Context, ids []string) (map[string]string, error) {
	out := make(map[string]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	var rows []struct{ ID, Partner, Offer string }
	err := r.db.WithContext(ctx).Table("claims cl").
		Select("cl.id AS id, p.name AS partner, rw.offer_text AS offer").
		Joins("JOIN rewards rw ON rw.id = cl.reward_id").Joins("JOIN partners p ON p.id = cl.partner_id").
		Where("cl.id IN ?", ids).Scan(&rows).Error
	if err != nil {
		return nil, mapErr(err, "claim")
	}
	for _, row := range rows {
		out[row.ID] = row.Partner + " · " + row.Offer
	}
	return out, nil
}

func (r *claimRepo) Refs(ctx context.Context, ids []string) (map[string]string, error) {
	out := make(map[string]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	var rows []claimModel
	if err := r.db.WithContext(ctx).Select("id", "number", "created_at").Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, mapErr(err, "claim")
	}
	for _, m := range rows {
		out[m.ID] = domain.ClaimRef(m.Number, m.CreatedAt)
	}
	return out, nil
}

type notificationRepo struct{ db *gorm.DB }

func (r *notificationRepo) Enqueue(ctx context.Context, n *domain.Notification) error {
	m := notificationFrom(n)
	return mapErr(r.db.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "dedupe_key"}}, DoNothing: true}).Create(&m).Error, "notification")
}

func (r *notificationRepo) Due(ctx context.Context, now time.Time, limit int) ([]domain.Notification, error) {
	var rows []notificationModel
	err := r.db.WithContext(ctx).Where("status = ? AND send_after <= ?", string(domain.NotifPending), now).
		Order("send_after").Limit(limit).Find(&rows).Error
	if err != nil {
		return nil, mapErr(err, "notification")
	}
	out := make([]domain.Notification, len(rows))
	for i, m := range rows {
		out[i] = m.toDomain()
	}
	return out, nil
}

func (r *notificationRepo) Get(ctx context.Context, id string) (*domain.Notification, error) {
	var m notificationModel
	if err := r.db.WithContext(ctx).First(&m, "id = ?", id).Error; err != nil {
		return nil, mapErr(err, "notification")
	}
	n := m.toDomain()
	return &n, nil
}

func (r *notificationRepo) Lease(ctx context.Context, id string, now, until time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&notificationModel{}).
		Where("id = ? AND status = ? AND send_after <= ?", id, string(domain.NotifPending), now).
		Update("send_after", until)
	return res.RowsAffected == 1, mapErr(res.Error, "notification")
}

func (r *notificationRepo) List(ctx context.Context, f port.NotificationFilter) ([]domain.Notification, int64, error) {
	q := r.db.WithContext(ctx).Model(&notificationModel{})
	if f.Status != "" {
		q = q.Where("status = ?", string(f.Status))
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, mapErr(err, "notification")
	}
	limit, offset := pageOf(f.Page)
	var rows []notificationModel
	if err := q.Order("created_at DESC").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, mapErr(err, "notification")
	}
	out := make([]domain.Notification, len(rows))
	for i, m := range rows {
		out[i] = m.toDomain()
	}
	return out, total, nil
}

type deliveryRepo struct{ db *gorm.DB }

func (r *deliveryRepo) Record(ctx context.Context, d *domain.NotificationDelivery) error {
	m := deliveryFrom(d)
	return mapErr(r.db.WithContext(ctx).Create(&m).Error, "notification delivery")
}

func (r *deliveryRepo) ForNotifications(ctx context.Context, ids []string) (map[string][]domain.NotificationDelivery, error) {
	out := make(map[string][]domain.NotificationDelivery, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	var rows []deliveryModel
	if err := r.db.WithContext(ctx).Where("notification_id IN ?", ids).Order("created_at, attempt").Find(&rows).Error; err != nil {
		return nil, mapErr(err, "notification delivery")
	}
	for _, m := range rows {
		out[m.NotificationID] = append(out[m.NotificationID], m.toDomain())
	}
	return out, nil
}

func (r *notificationRepo) Save(ctx context.Context, n *domain.Notification) error {
	m := notificationFrom(n)
	return mapErr(r.db.WithContext(ctx).Save(&m).Error, "notification")
}

// ComeBackCandidates are users who have earned before, were last active before the cutoff, and have a device to reach.
func (r *notificationRepo) ComeBackCandidates(ctx context.Context, inactiveSince time.Time, limit int) ([]string, error) {
	db := r.db.WithContext(ctx)
	recent := freshSession(db).Model(&redemptionModel{}).Select("1").
		Where("code_redemptions.user_id = w.user_id AND status = ? AND created_at >= ?", string(domain.RedemptionValid), inactiveSince)
	var ids []string
	err := db.Table("wallets w").Select("w.user_id").
		Joins("JOIN device_tokens d ON d.user_id = w.user_id").
		Where("w.valid_code_count > 0").
		Where("NOT EXISTS (?)", recent).
		Group("w.user_id").Limit(limit).Pluck("w.user_id", &ids).Error
	return ids, mapErr(err, "notification")
}

type adminRepo struct{ db *gorm.DB }

func (r *adminRepo) Create(ctx context.Context, a *domain.AdminUser) error {
	m := adminFrom(a)
	if err := r.db.WithContext(ctx).Create(&m).Error; err != nil {
		if domainErr := mapErr(err, "admin user"); domain.AsError(domainErr).Kind == domain.KindConflict {
			return domain.Conflict(domain.CodeEmailTaken, "an admin with this email already exists")
		}
		return mapErr(err, "admin user")
	}
	return nil
}

func (r *adminRepo) Save(ctx context.Context, a *domain.AdminUser) error {
	m := adminFrom(a)
	return mapErr(r.db.WithContext(ctx).Save(&m).Error, "admin user")
}

func (r *adminRepo) GetByID(ctx context.Context, id string) (*domain.AdminUser, error) {
	var m adminModel
	if err := r.db.WithContext(ctx).First(&m, "id = ?", id).Error; err != nil {
		return nil, mapErr(err, "admin user")
	}
	return m.toDomain(), nil
}

func (r *adminRepo) GetByEmail(ctx context.Context, email string) (*domain.AdminUser, error) {
	var m adminModel
	if err := r.db.WithContext(ctx).First(&m, "email = ?", email).Error; err != nil {
		return nil, mapErr(err, "admin user")
	}
	return m.toDomain(), nil
}

func (r *adminRepo) List(ctx context.Context) ([]domain.AdminUser, error) {
	var rows []adminModel
	if err := r.db.WithContext(ctx).Order("created_at").Find(&rows).Error; err != nil {
		return nil, mapErr(err, "admin user")
	}
	out := make([]domain.AdminUser, len(rows))
	for i, m := range rows {
		out[i] = *m.toDomain()
	}
	return out, nil
}

func (r *adminRepo) CountActiveSuperAdmins(ctx context.Context) (int, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&adminModel{}).Where("role = ? AND active = ?", string(domain.RoleSuperAdmin), true).Count(&n).Error
	return int(n), mapErr(err, "admin user")
}

type auditRepo struct{ db *gorm.DB }

func (r *auditRepo) Add(ctx context.Context, e *domain.AuditEntry) error {
	m := auditModel{ID: e.ID, ActorID: e.ActorID, ActorEmail: e.ActorEmail, Action: e.Action, EntityType: e.EntityType, EntityID: e.EntityID, Metadata: e.Metadata, CreatedAt: e.CreatedAt}
	return mapErr(r.db.WithContext(ctx).Create(&m).Error, "audit entry")
}

func (r *auditRepo) List(ctx context.Context, f port.AuditFilter) ([]domain.AuditEntry, int64, error) {
	q := r.db.WithContext(ctx).Model(&auditModel{})
	if f.ActorID != "" {
		q = q.Where("actor_id = ?", f.ActorID)
	}
	if f.EntityType != "" {
		q = q.Where("entity_type = ?", f.EntityType)
	}
	if f.EntityID != "" {
		q = q.Where("entity_id = ?", f.EntityID)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, mapErr(err, "audit entry")
	}
	limit, offset := pageOf(f.Page)
	var rows []auditModel
	if err := q.Order("created_at DESC").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, mapErr(err, "audit entry")
	}
	out := make([]domain.AuditEntry, len(rows))
	for i, m := range rows {
		out[i] = domain.AuditEntry{ID: m.ID, ActorID: m.ActorID, ActorEmail: m.ActorEmail, Action: m.Action, EntityType: m.EntityType, EntityID: m.EntityID, Metadata: m.Metadata, CreatedAt: m.CreatedAt}
	}
	return out, total, nil
}

type fraudRepo struct{ db *gorm.DB }

func (r *fraudRepo) Raise(ctx context.Context, f *domain.FraudFlag) (bool, error) {
	m := flagFrom(f)
	res := r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&m)
	return res.RowsAffected == 1, mapErr(res.Error, "fraud flag")
}

func (r *fraudRepo) Get(ctx context.Context, id string) (*domain.FraudFlag, error) {
	var m flagModel
	if err := r.db.WithContext(ctx).First(&m, "id = ?", id).Error; err != nil {
		return nil, mapErr(err, "fraud flag")
	}
	return m.toDomain(), nil
}

func (r *fraudRepo) Save(ctx context.Context, f *domain.FraudFlag) error {
	m := flagFrom(f)
	return mapErr(r.db.WithContext(ctx).Save(&m).Error, "fraud flag")
}

func (r *fraudRepo) List(ctx context.Context, f port.FlagFilter) ([]domain.FraudFlag, int64, error) {
	q := r.db.WithContext(ctx).Model(&flagModel{})
	if f.Status != "" {
		q = q.Where("status = ?", string(f.Status))
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, mapErr(err, "fraud flag")
	}
	limit, offset := pageOf(f.Page)
	var rows []flagModel
	if err := q.Order("created_at DESC").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, mapErr(err, "fraud flag")
	}
	out := make([]domain.FraudFlag, len(rows))
	for i, m := range rows {
		out[i] = *m.toDomain()
	}
	return out, total, nil
}

func flagFrom(f *domain.FraudFlag) flagModel {
	m := flagModel{ID: f.ID, Kind: string(f.Kind), SubjectType: f.SubjectType, SubjectRef: f.SubjectRef, Details: f.Details, Status: string(f.Status), ReviewedAt: f.ReviewedAt, Note: f.Note, CreatedAt: f.CreatedAt}
	if f.ReviewedBy != "" {
		m.ReviewedBy = &f.ReviewedBy
	}
	return m
}

func (m flagModel) toDomain() *domain.FraudFlag {
	return &domain.FraudFlag{
		ID: m.ID, Kind: domain.FlagKind(m.Kind), SubjectType: m.SubjectType, SubjectRef: m.SubjectRef, Details: m.Details,
		Status: domain.FlagStatus(m.Status), ReviewedBy: deref(m.ReviewedBy), ReviewedAt: m.ReviewedAt, Note: m.Note, CreatedAt: m.CreatedAt,
	}
}

const settingsKey = "global"

type settingsRepo struct{ db *gorm.DB }

// Load returns stored settings over the defaults, so a fresh database behaves sensibly before anyone edits anything.
func (r *settingsRepo) Load(ctx context.Context) (domain.Settings, error) {
	s := domain.DefaultSettings()
	var m settingModel
	err := r.db.WithContext(ctx).First(&m, "key = ?", settingsKey).Error
	if err == gorm.ErrRecordNotFound {
		return s, nil
	}
	if err != nil {
		return s, mapErr(err, "settings")
	}
	if err := json.Unmarshal([]byte(m.Value), &s); err != nil {
		return domain.DefaultSettings(), domain.Internal("stored settings are corrupt", err)
	}
	s.StreaksEnabled = false // daily streaks were removed from the campaign (PRD v7), whatever an older row says
	return s, nil
}

func (r *settingsRepo) Save(ctx context.Context, s domain.Settings) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return domain.Internal("could not encode settings", err)
	}
	m := settingModel{Key: settingsKey, Value: string(raw), UpdatedAt: time.Now()}
	return mapErr(r.db.WithContext(ctx).Save(&m).Error, "settings")
}
