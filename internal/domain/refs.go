package domain

import (
	"fmt"
	"strings"
	"time"
)

// Human-readable references used in the admin report and voucher lookup. They are derived from stored numbers, so
// there is nothing extra to keep in step.

// RewardRef is the report's Reward ID, e.g. RW-0012.
func RewardRef(n int64) string { return fmt.Sprintf("RW-%04d", n) }

// ClaimRef is the Claim ID, e.g. FL-2207-88412: the IST year and month of the claim and its running number.
func ClaimRef(n int64, at time.Time) string {
	return fmt.Sprintf("FL-%s-%05d", at.In(IST).Format("0601"), n)
}

// LootSetRef groups the vouchers issued by one Loot claim, e.g. LS-0041. It is blank for other tiers.
func LootSetRef(claimNumber int64) string { return fmt.Sprintf("LS-%04d", claimNumber) }

// UserRef is the internal user id shown in the report, e.g. U-8F3K21A9C0D2. It carries no personal data.
func UserRef(id string) string {
	hex := strings.ToUpper(strings.ReplaceAll(id, "-", ""))
	if len(hex) > 12 {
		hex = hex[:12]
	}
	return "U-" + hex
}
