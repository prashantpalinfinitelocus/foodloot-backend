package domain

import (
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type UserStatus string

const (
	UserActive  UserStatus = "active"
	UserBlocked UserStatus = "blocked"
)

type Address struct {
	Line1   string
	Line2   string
	City    string
	State   string
	Pincode string
}

func (a Address) IsEmpty() bool { return a == Address{} }

// Validate checks every address field on the server (the browser form is not trusted): lengths, the characters a real
// address uses, and a 6-digit pincode that cannot start with 0.
func (a Address) Validate() error {
	for name, v := range map[string]string{"address line 1": a.Line1, "address line 2": a.Line2, "city": a.City, "state": a.State} {
		if utf8.RuneCountInString(v) > 200 {
			return Validation(CodeInvalidInput, name+" is too long")
		}
		for _, r := range v {
			if !(unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || strings.ContainsRune(" ,.-/#()'&:", r)) {
				return Validation(CodeInvalidInput, name+" has a character that is not allowed")
			}
		}
	}
	if a.Pincode != "" {
		if len(a.Pincode) != 6 || a.Pincode[0] == '0' {
			return Validation(CodeInvalidInput, "pincode must be 6 digits")
		}
		for _, r := range a.Pincode {
			if r < '0' || r > '9' {
				return Validation(CodeInvalidInput, "pincode must be 6 digits")
			}
		}
	}
	return nil
}

type User struct {
	ID               string
	Mobile           Mobile
	Name             string
	Email            string
	Address          Address
	Status           UserStatus
	TermsAcceptedAt  *time.Time
	ProfileCompleted bool
	LastLoginAt      *time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// Onboarding is the first-time profile: name and the terms tick are compulsory, email and address are optional.
type Onboarding struct {
	Name          string
	Email         string
	Address       Address
	AcceptedTerms bool
}

func (u *User) Complete(o Onboarding, now time.Time) error {
	if !o.AcceptedTerms {
		return Validation(CodeTermsRequired, "please accept the terms and privacy policy")
	}
	if err := u.applyProfile(o.Name, o.Email); err != nil {
		return err
	}
	if err := o.Address.Validate(); err != nil {
		return err
	}
	u.Address = o.Address
	u.TermsAcceptedAt = &now
	u.ProfileCompleted = true
	return nil
}

func (u *User) UpdateProfile(name, email string) error { return u.applyProfile(name, email) }

func (u *User) applyProfile(name, email string) error {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 2 || n > 80 {
		return Validation(CodeInvalidInput, "name must be 2 to 80 characters")
	}
	if !validPersonName(name) {
		return Validation(CodeInvalidInput, "name can only have letters, spaces and . ' -")
	}
	email = strings.TrimSpace(strings.ToLower(email))
	if email != "" {
		if addr, err := mail.ParseAddress(email); err != nil || addr.Address != email || len(email) > 254 || strings.ContainsAny(email, "<>\r\n\" ,;") {
			return Validation(CodeInvalidInput, "email is not valid")
		}
	}
	u.Name, u.Email = name, email
	return nil
}

// validPersonName allows letters (any script), combining marks, spaces and the punctuation real names use: . ' -
// (and the typographic apostrophe). Digits and other symbols are rejected.
func validPersonName(name string) bool {
	for _, r := range name {
		switch {
		case unicode.IsLetter(r), unicode.IsMark(r), r == ' ', r == '.', r == '\'', r == '’', r == '-':
		default:
			return false
		}
	}
	return true
}

func (u *User) EnsureActive() error {
	if u.Status == UserBlocked {
		return Forbidden(CodeAccountBlocked, "this account has been blocked")
	}
	return nil
}

// Mobile is a normalised 10-digit Indian mobile number.
type Mobile string

var mobilePattern = regexp.MustCompile(`^[6-9][0-9]{9}$`)

// ParseMobile accepts 10 digits with an optional +91 / 91 / 0 prefix and spaces or dashes.
func ParseMobile(raw string) (Mobile, error) {
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, raw)
	switch {
	case len(digits) == 12 && strings.HasPrefix(digits, "91"):
		digits = digits[2:]
	case len(digits) == 11 && strings.HasPrefix(digits, "0"):
		digits = digits[1:]
	}
	if !mobilePattern.MatchString(digits) {
		return "", Validation(CodeInvalidInput, "enter a valid 10-digit mobile number")
	}
	return Mobile(digits), nil
}

func (m Mobile) String() string { return string(m) }

// E164 is the form SMS providers expect.
func (m Mobile) E164() string { return "+91" + string(m) }

// Masked hides the middle digits for admin screens and logs, e.g. 98XXXXXX10.
func (m Mobile) Masked() string {
	s := string(m)
	if len(s) != 10 {
		return "XXXXXXXXXX"
	}
	return s[:2] + "XXXXXX" + s[8:]
}
