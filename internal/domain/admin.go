package domain

import (
	"net/mail"
	"strings"
	"time"
	"unicode"
)

type Role string

const (
	RoleSuperAdmin  Role = "super_admin"
	RoleCouponMgr   Role = "coupon_manager"
	RoleFraudReview Role = "fraud_reviewer"
	RoleTCCCViewer  Role = "tccc_viewer"
)

func (r Role) Valid() bool {
	_, ok := permissions[r]
	return ok
}

type Permission string

const (
	PermManageAdmins    Permission = "admins.manage"
	PermManageCatalog   Permission = "catalog.manage"
	PermManageCoupons   Permission = "coupons.manage"
	PermRemovePartner   Permission = "coupons.remove_partner"
	PermViewCouponCodes Permission = "coupons.view_codes"
	PermViewDashboard   Permission = "dashboard.view"
	PermReviewFraud     Permission = "fraud.review"
	PermViewAudit       Permission = "audit.view"
	PermManageSettings  Permission = "settings.manage"
)

// permissions is the role matrix from PRD section 14. Roles are data, so adding one never touches handlers.
var permissions = map[Role]map[Permission]bool{
	RoleSuperAdmin: {
		PermManageAdmins: true, PermManageCatalog: true, PermManageCoupons: true, PermRemovePartner: true,
		PermViewCouponCodes: true, PermViewDashboard: true, PermReviewFraud: true, PermViewAudit: true, PermManageSettings: true,
	},
	RoleCouponMgr:   {PermManageCatalog: true, PermManageCoupons: true, PermViewCouponCodes: true, PermViewDashboard: true, PermViewAudit: true},
	RoleFraudReview: {PermReviewFraud: true, PermViewDashboard: true},
	RoleTCCCViewer:  {PermViewDashboard: true},
}

func (r Role) Can(p Permission) bool { return permissions[r][p] }

type AdminUser struct {
	ID           string
	Email        string
	Name         string
	PasswordHash string
	Role         Role
	Active       bool
	LastLoginAt  *time.Time
	CreatedAt    time.Time
}

func NewAdminEmail(raw string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(raw))
	if _, err := mail.ParseAddress(email); err != nil {
		return "", Validation(CodeInvalidInput, "email is not valid")
	}
	return email, nil
}

const MinPasswordLength = 10

// ValidatePassword enforces the Coca-Cola standard: at least 10 characters (the standard asks for 8) with a letter, a
// number and a special character.
func ValidatePassword(p string) error {
	if len(p) < MinPasswordLength {
		return Validation(CodeInvalidInput, "password must be at least 10 characters")
	}
	var letter, digit, special bool
	for _, r := range p {
		switch {
		case unicode.IsLetter(r):
			letter = true
		case unicode.IsDigit(r):
			digit = true
		case !unicode.IsSpace(r):
			special = true
		}
	}
	if !letter || !digit || !special {
		return Validation(CodeInvalidInput, "password needs a letter, a number and a special character")
	}
	return nil
}

type AuditEntry struct {
	ID         string
	ActorID    string
	ActorEmail string
	Action     string
	EntityType string
	EntityID   string
	Metadata   map[string]any
	CreatedAt  time.Time
}
