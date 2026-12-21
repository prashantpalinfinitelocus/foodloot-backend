package app

import (
	"context"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

type ProfileService struct {
	store port.Store
	clock port.Clock
}

func NewProfileService(store port.Store, clock port.Clock) *ProfileService {
	return &ProfileService{store: store, clock: clock}
}

func (s *ProfileService) Get(ctx context.Context, userID string) (*domain.User, error) {
	return s.store.Repos().Users.GetByID(ctx, userID)
}

// Onboard completes the first-time profile. Doing it twice is rejected so terms acceptance keeps its original time.
func (s *ProfileService) Onboard(ctx context.Context, userID string, in domain.Onboarding) (*domain.User, error) {
	return s.mutate(ctx, userID, func(u *domain.User) error {
		if u.ProfileCompleted {
			return domain.Conflict(domain.CodeConflict, "profile is already set up")
		}
		return u.Complete(in, s.clock.Now())
	})
}

func (s *ProfileService) Update(ctx context.Context, userID, name, email string) (*domain.User, error) {
	return s.mutate(ctx, userID, func(u *domain.User) error { return u.UpdateProfile(name, email) })
}

func (s *ProfileService) SetAddress(ctx context.Context, userID string, a domain.Address) (*domain.User, error) {
	return s.mutate(ctx, userID, func(u *domain.User) error {
		if err := a.Validate(); err != nil {
			return err
		}
		u.Address = a
		return nil
	})
}

// Answers returns the user's saved taste answers, question key to value.
func (s *ProfileService) Answers(ctx context.Context, userID string) (map[string]string, error) {
	rows, err := s.store.Repos().ProfileAnswers.List(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, a := range rows {
		out[a.Question] = a.Value
	}
	return out, nil
}

// SaveAnswers validates and stores answers (any subset of the questions), then returns all the user's answers.
func (s *ProfileService) SaveAnswers(ctx context.Context, userID string, answers map[string]string) (map[string]string, error) {
	if err := domain.ValidateProfileAnswers(answers); err != nil {
		return nil, err
	}
	if err := s.store.Repos().ProfileAnswers.Save(ctx, userID, answers, s.clock.Now()); err != nil {
		return nil, err
	}
	return s.Answers(ctx, userID)
}

func (s *ProfileService) mutate(ctx context.Context, userID string, apply func(*domain.User) error) (*domain.User, error) {
	var out *domain.User
	err := s.store.Atomic(ctx, func(r port.Repositories) error {
		u, err := r.Users.GetByID(ctx, userID)
		if err != nil {
			return err
		}
		if err := apply(u); err != nil {
			return err
		}
		u.UpdatedAt = s.clock.Now()
		if err := r.Users.Save(ctx, u); err != nil {
			return err
		}
		out = u
		return nil
	})
	return out, err
}

// requireProfile gates earning and claiming on the compulsory first-time details.
func requireProfile(u *domain.User) error {
	if err := u.EnsureActive(); err != nil {
		return err
	}
	if !u.ProfileCompleted {
		return domain.Forbidden(domain.CodeProfileIncomplete, "please complete your profile first")
	}
	return nil
}
