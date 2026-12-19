package app

import (
	"context"
	"log/slog"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// Actor is the admin performing an action; it is stamped on every audit entry.
type Actor struct {
	ID    string
	Email string
	Role  domain.Role
}

func (a Actor) Require(p domain.Permission) error {
	if !a.Role.Can(p) {
		return domain.Forbidden(domain.CodeForbidden, "your role cannot do this")
	}
	return nil
}

// AuditService writes the who/what/when trail. Record joins the caller's transaction so an action and its log commit together.
type AuditService struct {
	store port.Store
	clock port.Clock
	ids   port.IDGenerator
}

func NewAuditService(store port.Store, clock port.Clock, ids port.IDGenerator) *AuditService {
	return &AuditService{store: store, clock: clock, ids: ids}
}

func (s *AuditService) Record(ctx context.Context, r port.Repositories, a Actor, action, entityType, entityID string, meta map[string]any) error {
	return r.Audit.Add(ctx, &domain.AuditEntry{
		ID: s.ids.NewID(), ActorID: a.ID, ActorEmail: a.Email, Action: action,
		EntityType: entityType, EntityID: entityID, Metadata: meta, CreatedAt: s.clock.Now(),
	})
}

func (s *AuditService) List(ctx context.Context, a Actor, f port.AuditFilter) ([]domain.AuditEntry, int64, error) {
	if err := a.Require(domain.PermViewAudit); err != nil {
		return nil, 0, err
	}
	return s.store.Repos().Audit.List(ctx, f)
}

// MetricsService counts events for the dashboard. It never fails the caller: a lost count is better than a lost login.
type MetricsService struct {
	store port.Store
	clock port.Clock
}

func NewMetricsService(store port.Store, clock port.Clock) *MetricsService {
	return &MetricsService{store: store, clock: clock}
}

func (s *MetricsService) Count(ctx context.Context, metric string) {
	if err := s.store.Repos().Metrics.Increment(ctx, domain.ISTDay(s.clock.Now()), metric, 1); err != nil {
		slog.WarnContext(ctx, "metric increment failed", "metric", metric, "error", err)
	}
}

// Track records a client-reported event. Only whitelisted names are accepted, and nothing personal is stored.
func (s *MetricsService) Track(ctx context.Context, event string) error {
	metric, ok := domain.TrackableEvents[event]
	if !ok {
		return domain.Validation(domain.CodeInvalidInput, "unknown event")
	}
	s.Count(ctx, metric)
	return nil
}

type FraudService struct {
	store port.Store
	clock port.Clock
	ids   port.IDGenerator
	audit *AuditService
}

func NewFraudService(store port.Store, clock port.Clock, ids port.IDGenerator, audit *AuditService) *FraudService {
	return &FraudService{store: store, clock: clock, ids: ids, audit: audit}
}

// Raise opens a flag for review. It only records; any blocking rule needs TCCC approval first.
func (s *FraudService) Raise(ctx context.Context, kind domain.FlagKind, subjectType, subjectRef string, details map[string]any) {
	flag := &domain.FraudFlag{
		ID: s.ids.NewID(), Kind: kind, SubjectType: subjectType, SubjectRef: subjectRef,
		Details: details, Status: domain.FlagOpen, CreatedAt: s.clock.Now(),
	}
	if _, err := s.store.Repos().Fraud.Raise(ctx, flag); err != nil {
		slog.WarnContext(ctx, "fraud flag not recorded", "kind", kind, "error", err)
	}
}

func (s *FraudService) List(ctx context.Context, a Actor, f port.FlagFilter) ([]domain.FraudFlag, int64, error) {
	if err := a.Require(domain.PermReviewFraud); err != nil {
		return nil, 0, err
	}
	return s.store.Repos().Fraud.List(ctx, f)
}

// Review records a human verdict on a flag.
func (s *FraudService) Review(ctx context.Context, a Actor, id string, outcome domain.FlagStatus, note string) (*domain.FraudFlag, error) {
	if err := a.Require(domain.PermReviewFraud); err != nil {
		return nil, err
	}
	if outcome != domain.FlagConfirmed && outcome != domain.FlagDismissed {
		return nil, domain.Validation(domain.CodeInvalidInput, "outcome must be confirmed or dismissed")
	}
	var out *domain.FraudFlag
	err := s.store.Atomic(ctx, func(r port.Repositories) error {
		flag, err := r.Fraud.Get(ctx, id)
		if err != nil {
			return err
		}
		if flag.Status != domain.FlagOpen {
			return domain.Conflict(domain.CodeConflict, "this flag was already reviewed")
		}
		now := s.clock.Now()
		flag.Status, flag.ReviewedBy, flag.ReviewedAt, flag.Note = outcome, a.ID, &now, note
		if err := r.Fraud.Save(ctx, flag); err != nil {
			return err
		}
		out = flag
		return s.audit.Record(ctx, r, a, "fraud.review", "fraud_flag", id, map[string]any{"outcome": outcome})
	})
	return out, err
}

type SettingsService struct {
	store port.Store
	audit *AuditService
}

func NewSettingsService(store port.Store, audit *AuditService) *SettingsService {
	return &SettingsService{store: store, audit: audit}
}

func (s *SettingsService) Get(ctx context.Context) (domain.Settings, error) {
	return s.store.Repos().Settings.Load(ctx)
}

func (s *SettingsService) Update(ctx context.Context, a Actor, in domain.Settings) (domain.Settings, error) {
	if err := a.Require(domain.PermManageSettings); err != nil {
		return in, err
	}
	if in.CoinName == "" {
		return in, domain.Validation(domain.CodeInvalidInput, "the Points name is required")
	}
	err := s.store.Atomic(ctx, func(r port.Repositories) error {
		if err := r.Settings.Save(ctx, in); err != nil {
			return err
		}
		return s.audit.Record(ctx, r, a, "settings.update", "settings", "global", map[string]any{"streaks_enabled": in.StreaksEnabled, "coin_name": in.CoinName})
	})
	return in, err
}
