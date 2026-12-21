package app

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// FlagRaiser is the slice of fraud handling that authentication needs.
type FlagRaiser interface {
	Raise(ctx context.Context, kind domain.FlagKind, subjectType, subjectRef string, details map[string]any)
}

// Counter records a named event for the dashboard; failures never break the user's request.
type Counter interface {
	Count(ctx context.Context, metric string)
}

type AuthConfig struct {
	OTPPepper string
	AccessTTL time.Duration
	// RefreshTTL is the longest a login lasts, however often it is refreshed. RefreshIdleTTL is how long a refresh token
	// survives unused (0 = no separate idle window).
	RefreshTTL     time.Duration
	RefreshIdleTTL time.Duration
}

type AuthService struct {
	store   port.Store
	sms     port.OTPSender
	tokens  port.TokenIssuer
	secrets port.Secrets
	clock   port.Clock
	ids     port.IDGenerator
	flags   FlagRaiser
	counter Counter
	cfg     AuthConfig
	newOTP  func() (string, error)
	bypass  domain.OTPBypass
}

type AuthOption func(*AuthService)

// WithOTPGenerator swaps the code generator; used for fixed codes in non-production environments.
func WithOTPGenerator(f func() (string, error)) AuthOption {
	return func(a *AuthService) { a.newOTP = f }
}

// WithOTPBypass registers QA numbers that log in with a fixed OTP and never trigger an SMS.
func WithOTPBypass(b domain.OTPBypass) AuthOption { return func(a *AuthService) { a.bypass = b } }

func NewAuthService(store port.Store, sms port.OTPSender, tokens port.TokenIssuer, secrets port.Secrets,
	clock port.Clock, ids port.IDGenerator, flags FlagRaiser, counter Counter, cfg AuthConfig, opts ...AuthOption) *AuthService {
	a := &AuthService{store: store, sms: sms, tokens: tokens, secrets: secrets, clock: clock, ids: ids,
		flags: flags, counter: counter, cfg: cfg, newOTP: domain.NewOTPCode}
	for _, o := range opts {
		o(a)
	}
	return a
}

// Session is what a successful login hands the client.
type Session struct {
	User             domain.User
	AccessToken      string
	AccessExpiresAt  time.Time
	RefreshToken     string
	RefreshExpiresAt time.Time
	// NeedsProfile is true until the first-time name and terms step is done.
	NeedsProfile bool
}

// RequestOTP sends a fresh code to the mobile, within the resend and hourly limits.
func (s *AuthService) RequestOTP(ctx context.Context, rawMobile string) error {
	mobile, err := domain.ParseMobile(rawMobile)
	if err != nil {
		return err
	}
	if _, isBypass := s.bypass.Code(mobile); isBypass {
		return nil // nothing to send: the number logs in with its fixed OTP
	}
	now := s.clock.Now()
	repos := s.store.Repos()

	if err := s.checkNotBlocked(ctx, repos, mobile, now); err != nil {
		return err
	}
	last, err := repos.OTPs.Latest(ctx, mobile)
	if err != nil {
		return err
	}
	sent, err := repos.OTPs.CountSince(ctx, mobile, now.Add(-domain.OTPRateWindow))
	if err != nil {
		return err
	}
	if err := domain.CheckResend(last, sent, now); err != nil {
		if sent >= domain.OTPMaxPerHour {
			s.flags.Raise(ctx, domain.FlagOTPAbuse, "mobile", mobile.Masked(), map[string]any{"requests_last_hour": sent})
		}
		return err
	}

	code, err := s.newOTP()
	if err != nil {
		return domain.Internal("could not generate OTP", err)
	}
	challenge := &domain.OTPChallenge{
		ID: s.ids.NewID(), Mobile: mobile, CodeHash: domain.HashOTP(s.cfg.OTPPepper, mobile, code),
		ExpiresAt: now.Add(domain.OTPTTL), CreatedAt: now,
	}
	if err := repos.OTPs.Create(ctx, challenge); err != nil {
		return err
	}
	if err := s.sms.Send(ctx, mobile, code); err != nil {
		slog.ErrorContext(ctx, "otp send failed", "mobile", domain.LogSafe(mobile.Masked()), "error", domain.LogSafe(err.Error()))
		// Forget the challenge so a failed send neither starts the cooldown nor counts against the hourly allowance.
		if delErr := repos.OTPs.Delete(context.WithoutCancel(ctx), challenge.ID); delErr != nil {
			slog.ErrorContext(ctx, "could not discard unsent otp", "error", delErr)
		}
		return domain.Unavailable("Something went wrong. Please try again in a moment.")
	}
	s.counter.Count(ctx, domain.MetricOTPRequested)
	return nil
}

// VerifyOTP checks the code and signs the user in, creating the account only now that the OTP succeeded.
func (s *AuthService) VerifyOTP(ctx context.Context, rawMobile, code string) (*Session, error) {
	mobile, err := domain.ParseMobile(rawMobile)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	repos := s.store.Repos()

	if _, isBypass := s.bypass.Code(mobile); isBypass {
		if !s.bypass.Matches(mobile, code) {
			return nil, domain.Validation(domain.CodeOTPInvalid, "the OTP you entered is incorrect")
		}
	} else if err := s.checkNotBlocked(ctx, repos, mobile, now); err != nil {
		return nil, err
	} else if err := s.checkOTP(ctx, repos, mobile, code, now); err != nil {
		return nil, err
	}

	user, _, err := repos.Users.GetOrCreate(ctx, mobile, now)
	if err != nil {
		return nil, err
	}
	if err := user.EnsureActive(); err != nil {
		return nil, err
	}
	user.LastLoginAt = &now
	if err := repos.Users.Save(ctx, user); err != nil {
		return nil, err
	}
	s.counter.Count(ctx, domain.MetricOTPVerified)
	// A new login ends the user's earlier sessions. The shared QA numbers are exempt, since several testers use them at once.
	_, isBypass := s.bypass.Code(mobile)
	return s.issueSession(ctx, repos, user, now, now, "", !isBypass)
}

// checkNotBlocked refuses while the number is locked out after burning all its attempts on wrong codes.
func (s *AuthService) checkNotBlocked(ctx context.Context, repos port.Repositories, mobile domain.Mobile, now time.Time) error {
	until, err := repos.OTPs.ActiveBlock(ctx, mobile, now)
	if err != nil {
		return err
	}
	if until != nil {
		return domain.OTPBlockedError(*until, now)
	}
	return nil
}

// checkOTP verifies a code against the latest challenge and records the attempt either way.
func (s *AuthService) checkOTP(ctx context.Context, repos port.Repositories, mobile domain.Mobile, code string, now time.Time) error {
	challenge, err := repos.OTPs.Latest(ctx, mobile)
	if err != nil {
		return err
	}
	if challenge == nil {
		return domain.Validation(domain.CodeOTPExpired, "this OTP has expired, request a new one")
	}
	verifyErr := challenge.Verify(s.cfg.OTPPepper, code, now)
	if err := repos.OTPs.Save(ctx, challenge); err != nil {
		return err
	}
	return verifyErr
}

// Refresh rotates the refresh token. Presenting an already-used token revokes the whole family.
func (s *AuthService) Refresh(ctx context.Context, rawRefresh string) (*Session, error) {
	now := s.clock.Now()
	repos := s.store.Repos()
	invalid := domain.Unauthorized(domain.CodeTokenInvalid, "session expired, please log in again")

	stored, err := repos.RefreshTokens.GetByHash(ctx, s.secrets.Hash(rawRefresh))
	if err != nil {
		if errors.Is(err, domain.NotFound("")) {
			return nil, invalid
		}
		return nil, err
	}
	if stored.RevokedAt != nil {
		// A revoked token coming back is a replay (or a device that was logged out): end that login only. Revoking every
		// login of the user would let an old device's retry kill the session the user just started elsewhere.
		if stored.FamilyID != "" {
			_ = repos.RefreshTokens.RevokeFamily(ctx, stored.FamilyID, now)
		} else {
			_ = repos.RefreshTokens.RevokeAllForUser(ctx, stored.UserID, now)
		}
		return nil, invalid
	}
	if now.After(stored.ExpiresAt) {
		return nil, invalid
	}
	loginAt := stored.LoginAt
	if loginAt.IsZero() { // a token issued before logins were timed: its own start is the best answer
		loginAt = stored.CreatedAt
	}
	user, err := repos.Users.GetByID(ctx, stored.UserID)
	if err != nil {
		return nil, err
	}
	if err := user.EnsureActive(); err != nil {
		return nil, err
	}
	if err := repos.RefreshTokens.Revoke(ctx, stored.ID, now); err != nil {
		return nil, err
	}
	family := stored.FamilyID
	if family == "" { // a token issued before sessions had families
		family = stored.ID
	}
	return s.issueSession(ctx, repos, user, now, loginAt, family, false)
}

// Logout revokes the presented refresh token; an unknown token is already logged out.
func (s *AuthService) Logout(ctx context.Context, rawRefresh string) error {
	repos := s.store.Repos()
	stored, err := repos.RefreshTokens.GetByHash(ctx, s.secrets.Hash(rawRefresh))
	if err != nil {
		if errors.Is(err, domain.NotFound("")) {
			return nil
		}
		return err
	}
	if stored.FamilyID != "" {
		return repos.RefreshTokens.RevokeFamily(ctx, stored.FamilyID, s.clock.Now())
	}
	return repos.RefreshTokens.Revoke(ctx, stored.ID, s.clock.Now())
}

// SessionActive tells the API whether the login behind an access token is still live, so a logout takes effect at once.
func (s *AuthService) SessionActive(ctx context.Context, sid string) bool {
	if sid == "" {
		return false
	}
	ok, err := s.store.Repos().RefreshTokens.FamilyActive(ctx, sid, s.clock.Now())
	return err == nil && ok
}

// issueSession starts a login (family "") or continues one after a refresh; loginAt is when the login began. exclusive ends
// the user's other logins first.
func (s *AuthService) issueSession(ctx context.Context, repos port.Repositories, user *domain.User, now, loginAt time.Time, family string, exclusive bool) (*Session, error) {
	if family == "" {
		family = s.ids.NewID()
		if exclusive {
			if err := repos.RefreshTokens.RevokeAllForUser(ctx, user.ID, now); err != nil {
				return nil, err
			}
		}
	}
	access, err := s.tokens.Issue(user.ID, port.TokenUser, "", s.cfg.AccessTTL, family)
	if err != nil {
		return nil, domain.Internal("could not sign access token", err)
	}
	refresh, err := s.secrets.Random(32)
	if err != nil {
		return nil, domain.Internal("could not create refresh token", err)
	}
	refreshExp, ok := sessionLifetime{Idle: s.cfg.RefreshIdleTTL, Absolute: s.cfg.RefreshTTL}.refreshExpiry(now, loginAt)
	if !ok {
		return nil, domain.Unauthorized(domain.CodeTokenInvalid, "session expired, please log in again")
	}
	err = repos.RefreshTokens.Create(ctx, &port.RefreshToken{
		ID: s.ids.NewID(), UserID: user.ID, TokenHash: s.secrets.Hash(refresh), FamilyID: family, ExpiresAt: refreshExp, CreatedAt: now, LoginAt: loginAt,
	})
	if err != nil {
		return nil, err
	}
	return &Session{
		User: *user, AccessToken: access, AccessExpiresAt: now.Add(s.cfg.AccessTTL),
		RefreshToken: refresh, RefreshExpiresAt: refreshExp, NeedsProfile: !user.ProfileCompleted,
	}, nil
}
