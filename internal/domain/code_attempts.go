package domain

import (
	"sort"
	"time"
)

// Code entry limits (client rules, revised Dec 2026): one valid code a day and nine a month, five rejected attempts a
// day, and a 24 hour block once the fifth rejected attempt lands. A user can therefore make at most six attempts a day
// (1 valid + 5 rejected).
const (
	DailyValidCodeLimit = 1
	// MonthlyValidCodeLimit is how many valid codes one user may enter in an IST calendar month.
	MonthlyValidCodeLimit = 9
	// DailyInvalidAttemptLimit is how many codes Mix Code may reject for one user in one IST day.
	DailyInvalidAttemptLimit = 5
	// InvalidAttemptBlock is how long code entry stays closed after the last allowed rejected attempt. It runs from that
	// attempt, not to midnight, so it carries over into the next IST day.
	InvalidAttemptBlock = 24 * time.Hour
)

// CountsAsInvalidAttempt reports whether an entry in this status uses up one of the user's rejected attempts: Mix Code
// said no (wrong, mistyped, malformed, expired, not part of Food Loot, or already used by anyone, the user included).
// Service errors (error) and entries still waiting on Mix Code (pending) never count, and neither does a valid code.
func (s RedemptionStatus) CountsAsInvalidAttempt() bool {
	switch s {
	case RedemptionInvalid, RedemptionUsed, RedemptionIneligible:
		return true
	default:
		return false
	}
}

// RejectedStatuses lists the statuses that count as rejected attempts, for repositories to filter on.
func RejectedStatuses() []RedemptionStatus {
	return []RedemptionStatus{RedemptionInvalid, RedemptionUsed, RedemptionIneligible}
}

// InvalidAttempt is one rejected attempt: when it was made and in which IST day it counts.
type InvalidAttempt struct {
	ISTDay string
	At     time.Time
}

// AttemptStanding is where a user stands against the rejected-attempt rules at one moment.
type AttemptStanding struct {
	// TriesLeft is how many more rejected attempts today's allowance covers (zero once the day's fifth has landed).
	TriesLeft int
	// BlockedUntil is when code entry reopens; the zero time means entry is open.
	BlockedUntil time.Time
}

func (s AttemptStanding) Blocked() bool { return !s.BlockedUntil.IsZero() }

// StandingAt works out the standing from the user's recent rejected attempts. attempts need not be sorted and must
// reach back at least to the start of the IST day that began 24 hours before now, so a block started late yesterday is seen.
//
// The block opens at the DailyInvalidAttemptLimit-th rejected attempt of an IST day and lasts InvalidAttemptBlock.
// It is derived from stored attempts, never kept in memory, so it survives restarts and holds across instances.
func StandingAt(attempts []InvalidAttempt, now time.Time) AttemptStanding {
	byDay := map[string][]time.Time{}
	for _, a := range attempts {
		byDay[a.ISTDay] = append(byDay[a.ISTDay], a.At)
	}
	var st AttemptStanding
	for _, at := range byDay {
		if len(at) < DailyInvalidAttemptLimit {
			continue
		}
		sort.Slice(at, func(i, j int) bool { return at[i].Before(at[j]) })
		if until := at[DailyInvalidAttemptLimit-1].Add(InvalidAttemptBlock); until.After(now) && until.After(st.BlockedUntil) {
			st.BlockedUntil = until
		}
	}
	st.TriesLeft = max(DailyInvalidAttemptLimit-len(byDay[ISTDay(now)]), 0)
	if st.Blocked() {
		st.TriesLeft = 0
	}
	return st
}

// AttemptWindowStart is the earliest rejected attempt StandingAt needs to see.
func AttemptWindowStart(now time.Time) time.Time { return StartOfISTDay(now.Add(-InvalidAttemptBlock)) }
