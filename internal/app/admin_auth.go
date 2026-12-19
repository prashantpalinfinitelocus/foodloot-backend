package app

import (
	"context"
	"errors"
	"time"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

type AdminAuthService struct {
	store  port.Store
	hasher port.PasswordHasher
	tokens port.TokenIssuer
	clock  port.Clock
	ids    port.IDGenerator
	audit  *AuditService
	ttl    time.Duration
	// decoy keeps login time the same whether or not the email exists.
	decoy string
}

func NewAdminAuthService(store port.Store, hasher port.PasswordHasher, tokens port.TokenIssuer,
	clock port.Clock, ids port.IDGenerator, audit *AuditService, ttl time.Duration) *AdminAuthService {
	decoy, _ := hasher.Hash("decoy-password-for-timing")
	return &AdminAuthService{store: store, hasher: hasher, tokens: tokens, clock: clock, ids: ids, audit: audit, ttl: ttl, decoy: decoy}
}

type AdminSession struct {
	Admin       domain.AdminUser
	AccessToken string
	ExpiresAt   time.Time
}

func (s *AdminAuthService) Login(ctx context.Context, email, password string) (*AdminSession, error) {
	bad := domain.Unauthorized(domain.CodeInvalidCredential, "email or password is incorrect")
	repos := s.store.Repos()
	admin, err := repos.Admins.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, domain.NotFound("")) {
			s.hasher.Verify(s.decoy, password)
			return nil, bad
		}
		return nil, err
	}
	if !s.hasher.Verify(admin.PasswordHash, password) || !admin.Active {
		return nil, bad
	}
	now := s.clock.Now()
	admin.LastLoginAt = &now
	if err := repos.Admins.Save(ctx, admin); err != nil {
		return nil, err
	}
	token, err := s.tokens.Issue(admin.ID, port.TokenAdmin, admin.Role, s.ttl)
	if err != nil {
		return nil, domain.Internal("could not sign token", err)
	}
	return &AdminSession{Admin: *admin, AccessToken: token, ExpiresAt: now.Add(s.ttl)}, nil
}

func (s *AdminAuthService) Me(ctx context.Context, id string) (*domain.AdminUser, error) {
	return s.store.Repos().Admins.GetByID(ctx, id)
}

type NewAdmin struct {
	Email    string
	Name     string
	Password string
	Role     domain.Role
}

func (s *AdminAuthService) Create(ctx context.Context, actor Actor, in NewAdmin) (*domain.AdminUser, error) {
	if err := actor.Require(domain.PermManageAdmins); err != nil {
		return nil, err
	}
	return s.create(ctx, &actor, in)
}

// Bootstrap creates the first super admin from deployment config. It does nothing once any admin exists.
func (s *AdminAuthService) Bootstrap(ctx context.Context, in NewAdmin) (created bool, err error) {
	admins, err := s.store.Repos().Admins.List(ctx)
	if err != nil || len(admins) > 0 {
		return false, err
	}
	in.Role = domain.RoleSuperAdmin
	_, err = s.create(ctx, nil, in)
	return err == nil, err
}

func (s *AdminAuthService) create(ctx context.Context, actor *Actor, in NewAdmin) (*domain.AdminUser, error) {
	email, err := domain.NewAdminEmail(in.Email)
	if err != nil {
		return nil, err
	}
	if err := domain.ValidatePassword(in.Password); err != nil {
		return nil, err
	}
	if !in.Role.Valid() {
		return nil, domain.Validation(domain.CodeInvalidInput, "unknown role")
	}
	hash, err := s.hasher.Hash(in.Password)
	if err != nil {
		return nil, domain.Internal("could not hash password", err)
	}
	admin := &domain.AdminUser{ID: s.ids.NewID(), Email: email, Name: in.Name, PasswordHash: hash, Role: in.Role, Active: true, CreatedAt: s.clock.Now()}
	err = s.store.Atomic(ctx, func(r port.Repositories) error {
		if err := r.Admins.Create(ctx, admin); err != nil {
			return err
		}
		if actor == nil {
			return nil
		}
		return s.audit.Record(ctx, r, *actor, "admin.create", "admin_user", admin.ID, map[string]any{"email": email, "role": in.Role})
	})
	return admin, err
}

func (s *AdminAuthService) List(ctx context.Context, actor Actor) ([]domain.AdminUser, error) {
	if err := actor.Require(domain.PermManageAdmins); err != nil {
		return nil, err
	}
	return s.store.Repos().Admins.List(ctx)
}

type AdminChange struct {
	Name     *string
	Role     *domain.Role
	Active   *bool
	Password *string
}

// Update edits an admin, never leaving the programme without an active super admin.
func (s *AdminAuthService) Update(ctx context.Context, actor Actor, id string, in AdminChange) (*domain.AdminUser, error) {
	if err := actor.Require(domain.PermManageAdmins); err != nil {
		return nil, err
	}
	var out *domain.AdminUser
	err := s.store.Atomic(ctx, func(r port.Repositories) error {
		admin, err := r.Admins.GetByID(ctx, id)
		if err != nil {
			return err
		}
		losesSuper := admin.Role == domain.RoleSuperAdmin && admin.Active &&
			((in.Role != nil && *in.Role != domain.RoleSuperAdmin) || (in.Active != nil && !*in.Active))
		if losesSuper {
			n, err := r.Admins.CountActiveSuperAdmins(ctx)
			if err != nil {
				return err
			}
			if n <= 1 {
				return domain.Conflict(domain.CodeConflict, "at least one active super admin must remain")
			}
		}
		if in.Name != nil {
			admin.Name = *in.Name
		}
		if in.Role != nil {
			if !in.Role.Valid() {
				return domain.Validation(domain.CodeInvalidInput, "unknown role")
			}
			admin.Role = *in.Role
		}
		if in.Active != nil {
			admin.Active = *in.Active
		}
		if in.Password != nil {
			if err := domain.ValidatePassword(*in.Password); err != nil {
				return err
			}
			if admin.PasswordHash, err = s.hasher.Hash(*in.Password); err != nil {
				return domain.Internal("could not hash password", err)
			}
		}
		if err := r.Admins.Save(ctx, admin); err != nil {
			return err
		}
		out = admin
		return s.audit.Record(ctx, r, actor, "admin.update", "admin_user", id, map[string]any{"role": admin.Role, "active": admin.Active, "password_changed": in.Password != nil})
	})
	return out, err
}
