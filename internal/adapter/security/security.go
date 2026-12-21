// Package security holds the small infrastructure adapters: clock, IDs, JWTs, password hashing and random secrets.
package security

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

type SystemClock struct{}

func (SystemClock) Now() time.Time { return time.Now() }

type UUIDGenerator struct{}

func (UUIDGenerator) NewID() string { return uuid.NewString() }

// JWTIssuer signs and verifies HS256 tokens. User and admin tokens use different secrets, so one can never pass as the other.
type JWTIssuer struct {
	userSecret  []byte
	adminSecret []byte
	issuer      string
}

var _ port.TokenIssuer = (*JWTIssuer)(nil)

func NewJWTIssuer(userSecret, adminSecret, issuer string) *JWTIssuer {
	return &JWTIssuer{userSecret: []byte(userSecret), adminSecret: []byte(adminSecret), issuer: issuer}
}

type tokenClaims struct {
	Kind string `json:"knd"`
	Role string `json:"rol,omitempty"`
	Sid  string `json:"sid,omitempty"`
	jwt.RegisteredClaims
}

func (j *JWTIssuer) secretFor(kind port.TokenKind) []byte {
	if kind == port.TokenAdmin {
		return j.adminSecret
	}
	return j.userSecret
}

func (j *JWTIssuer) Issue(subject string, kind port.TokenKind, role domain.Role, ttl time.Duration, sid ...string) (string, error) {
	now := time.Now()
	claims := tokenClaims{
		Kind: string(kind), Role: string(role),
		RegisteredClaims: jwt.RegisteredClaims{
			Subject: subject, Issuer: j.issuer, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(ttl)), ID: uuid.NewString(),
		},
	}
	if len(sid) > 0 {
		claims.Sid = sid[0]
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(j.secretFor(kind))
}

// Parse accepts a token only if it verifies under the secret of the kind it claims, and the algorithm is HS256.
func (j *JWTIssuer) Parse(raw string) (port.Claims, error) {
	var claims tokenClaims
	_, err := jwt.ParseWithClaims(raw, &claims, func(t *jwt.Token) (any, error) {
		return j.secretFor(port.TokenKind(claims.Kind)), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithIssuer(j.issuer), jwt.WithExpirationRequired())
	if err != nil {
		return port.Claims{}, err
	}
	kind := port.TokenKind(claims.Kind)
	if kind != port.TokenUser && kind != port.TokenAdmin {
		return port.Claims{}, errors.New("unknown token kind")
	}
	return port.Claims{Subject: claims.Subject, Kind: kind, Role: domain.Role(claims.Role), Sid: claims.Sid, ExpiresAt: claims.ExpiresAt.Time}, nil
}

type BcryptHasher struct{ cost int }

var _ port.PasswordHasher = BcryptHasher{}

func NewBcryptHasher(cost int) BcryptHasher {
	if cost < bcrypt.MinCost {
		cost = bcrypt.DefaultCost
	}
	return BcryptHasher{cost: cost}
}

func (h BcryptHasher) Hash(plain string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(plain), h.cost)
	return string(b), err
}

func (h BcryptHasher) Verify(hash, plain string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain)) == nil
}

// Secrets creates opaque random tokens and hashes them for storage.
type Secrets struct{}

var _ port.Secrets = Secrets{}

func (Secrets) Random(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("read random bytes: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func (Secrets) Hash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
