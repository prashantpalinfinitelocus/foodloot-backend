package domain

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"time"
)

// RedemptionStatus is the lifecycle of one code entry. Only pending and valid hold the code against reuse.
type RedemptionStatus string

const (
	RedemptionPending    RedemptionStatus = "pending"
	RedemptionValid      RedemptionStatus = "valid"
	RedemptionInvalid    RedemptionStatus = "invalid"
	RedemptionUsed       RedemptionStatus = "used"
	RedemptionIneligible RedemptionStatus = "ineligible"
	RedemptionError      RedemptionStatus = "error"
)

// CodeResult is what the client is told after a code entry.
type CodeResult string

const (
	ResultValid      CodeResult = "valid"
	ResultInvalid    CodeResult = "invalid"
	ResultUsed       CodeResult = "used"
	ResultIneligible CodeResult = "ineligible"
	ResultLimit      CodeResult = "limit"
	ResultLocked     CodeResult = "locked" // five rejected attempts in an IST day: code entry is closed for 24 hours
	// ResultConfirming means Mix Code has not answered yet. The entry stays pending, the code is not used up, and the
	// Points are added once Mix Code confirms.
	ResultConfirming CodeResult = "confirming"
)

type Redemption struct {
	ID             string
	UserID         string
	CodeHash       string
	CodeMask       string
	Status         RedemptionStatus
	Sequence       int
	Coins          int64
	ISTDay         string
	IdempotencyKey string
	MixRedeemedAt  *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Result maps the stored status to the client-facing result.
func (r Redemption) Result() CodeResult {
	switch r.Status {
	case RedemptionValid:
		return ResultValid
	case RedemptionUsed:
		return ResultUsed
	case RedemptionIneligible:
		return ResultIneligible
	default:
		return ResultInvalid
	}
}

var codePattern = regexp.MustCompile(`^[A-Z0-9]+$`)

// Bounds applied when no exact code length is configured.
const (
	minCodeLen = 6
	maxCodeLen = 24
)

// NormalizeCode uppercases and strips spaces and dashes so how a user types the code never matters. A positive
// length demands exactly that many characters (the Mix Code programme fixes one); zero accepts a sane range.
func NormalizeCode(raw string, length int) (string, error) {
	code := strings.ToUpper(strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' || r == '\t' {
			return -1
		}
		return r
	}, raw))
	fits := len(code) >= minCodeLen && len(code) <= maxCodeLen
	if length > 0 {
		fits = len(code) == length
	}
	if !fits || !codePattern.MatchString(code) {
		return "", Validation(CodeInvalidInput, "enter the unique code printed behind the label")
	}
	return code, nil
}

// HashCode stores codes as a keyed hash so a database leak does not expose live pack codes.
func HashCode(pepper, code string) string {
	mac := hmac.New(sha256.New, []byte(pepper))
	mac.Write([]byte(code))
	return hex.EncodeToString(mac.Sum(nil))
}

// MaskCode keeps only the last four characters for support lookups.
func MaskCode(code string) string {
	if len(code) <= 4 {
		return strings.Repeat("*", len(code))
	}
	return strings.Repeat("*", len(code)-4) + code[len(code)-4:]
}

// CodeOutcome is the verdict of Coca-Cola's Mix Code system on one code.
type CodeOutcome string

const (
	OutcomeAccepted        CodeOutcome = "accepted"
	OutcomeNotFound        CodeOutcome = "not_found"
	OutcomeAlreadyRedeemed CodeOutcome = "already_redeemed"
	OutcomeNotEligible     CodeOutcome = "not_eligible"
)

// StatusFor is the redemption status a non-accepted outcome is stored as.
func (o CodeOutcome) StatusFor() RedemptionStatus {
	switch o {
	case OutcomeAlreadyRedeemed:
		return RedemptionUsed
	case OutcomeNotEligible:
		return RedemptionIneligible
	default:
		return RedemptionInvalid
	}
}

// maxRecordedCode caps how much of a malformed entry is kept, so junk input cannot bloat the table.
const maxRecordedCode = 40

// ClipRawCode prepares a code that failed NormalizeCode for the attempt record: upper-cased and bounded.
func ClipRawCode(raw string) string {
	code := strings.ToUpper(strings.TrimSpace(raw))
	if r := []rune(code); len(r) > maxRecordedCode {
		code = string(r[:maxRecordedCode])
	}
	return code
}
