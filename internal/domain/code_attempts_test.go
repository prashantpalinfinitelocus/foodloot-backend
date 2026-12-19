package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func attemptsAt(day time.Time, hours ...int) []InvalidAttempt {
	out := make([]InvalidAttempt, len(hours))
	for i, h := range hours {
		at := StartOfISTDay(day).Add(time.Duration(h) * time.Hour)
		out[i] = InvalidAttempt{ISTDay: ISTDay(at), At: at}
	}
	return out
}

func TestWhichStatusesCountAsInvalidAttempts(t *testing.T) {
	counted := map[RedemptionStatus]bool{
		RedemptionInvalid: true, RedemptionUsed: true, RedemptionIneligible: true,
		RedemptionValid: false, RedemptionPending: false, RedemptionError: false,
	}
	for status, want := range counted {
		assert.Equal(t, want, status.CountsAsInvalidAttempt(), string(status))
	}
	for _, s := range RejectedStatuses() {
		assert.True(t, s.CountsAsInvalidAttempt(), "the repository filter and the rule agree: %s", s)
	}
}

func TestStandingAt(t *testing.T) {
	day := time.Date(2027, 3, 10, 0, 0, 0, 0, IST)
	at := func(h, m int) time.Time {
		return StartOfISTDay(day).Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
	}

	t.Run("no attempts leaves all five", func(t *testing.T) {
		st := StandingAt(nil, at(10, 0))
		assert.Equal(t, 5, st.TriesLeft)
		assert.False(t, st.Blocked())
	})
	t.Run("tries count down and four attempts do not block", func(t *testing.T) {
		st := StandingAt(attemptsAt(day, 9, 9, 9, 9), at(10, 0))
		assert.Equal(t, 1, st.TriesLeft)
		assert.False(t, st.Blocked())
	})
	t.Run("the fifth blocks for 24 hours from that attempt", func(t *testing.T) {
		st := StandingAt(attemptsAt(day, 1, 2, 3, 4, 9), at(9, 0))
		assert.Equal(t, 0, st.TriesLeft)
		assert.True(t, st.Blocked())
		assert.Equal(t, at(9, 0).Add(24*time.Hour), st.BlockedUntil)
	})
	t.Run("the block carries across midnight", func(t *testing.T) {
		attempts := attemptsAt(day, 20, 20, 21, 22, 23)
		st := StandingAt(attempts, at(24+6, 0))
		assert.True(t, st.Blocked(), "next morning, still inside the 24 hours")
		assert.Equal(t, 0, st.TriesLeft)
		assert.Equal(t, at(23, 0).Add(24*time.Hour), st.BlockedUntil)
	})
	t.Run("the block lifts after exactly 24 hours and the day starts fresh", func(t *testing.T) {
		attempts := attemptsAt(day, 20, 20, 21, 22, 23)
		st := StandingAt(attempts, at(23, 0).Add(24*time.Hour))
		assert.False(t, st.Blocked())
		assert.Equal(t, 5, st.TriesLeft, "the new IST day has its own five")
	})
	t.Run("only the fifth of one IST day triggers: attempts split over two days do not", func(t *testing.T) {
		attempts := append(attemptsAt(day, 20, 21, 22), attemptsAt(day.Add(24*time.Hour), 1, 2)...)
		st := StandingAt(attempts, at(24+3, 0))
		assert.False(t, st.Blocked())
		assert.Equal(t, 3, st.TriesLeft)
	})
	t.Run("a sixth attempt on record does not extend the block", func(t *testing.T) {
		st := StandingAt(attemptsAt(day, 1, 2, 3, 4, 5, 6), at(7, 0))
		assert.Equal(t, at(5, 0).Add(24*time.Hour), st.BlockedUntil)
	})
	t.Run("unsorted input gives the same answer", func(t *testing.T) {
		st := StandingAt(attemptsAt(day, 5, 1, 4, 2, 3), at(6, 0))
		assert.Equal(t, at(5, 0).Add(24*time.Hour), st.BlockedUntil)
	})
}

func TestSixAttemptsIsTheDailyCeiling(t *testing.T) {
	assert.Equal(t, 6, DailyValidCodeLimit+DailyInvalidAttemptLimit)
}

func TestValidCodeCapsAreOneADayAndNineAMonth(t *testing.T) {
	assert.Equal(t, 1, ValidCodeLimitOf(LimitDaily).Max)
	assert.Equal(t, 9, ValidCodeLimitOf(LimitMonthly).Max)
	assert.Equal(t, LimitMonthly, ValidCodeLimits[0].Type, "monthly answers first, so a full month never says come back tomorrow")

	now := time.Date(2026, 12, 17, 22, 0, 0, 0, time.UTC) // 03:30 IST on the 18th
	assert.Equal(t, CommittedWindow{FromDay: "2026-12-18"}, ValidCodeLimitOf(LimitDaily).Window(now))
	assert.Equal(t, CommittedWindow{FromDay: "2026-12-01", IncludeCleared: true}, ValidCodeLimitOf(LimitMonthly).Window(now),
		"the ops daily reset does not give monthly slots back")
	assert.True(t, ValidCodeLimitOf(LimitMonthly).Reached(9))
	assert.False(t, ValidCodeLimitOf(LimitMonthly).Reached(8))
}

func TestClipRawCodeBoundsJunk(t *testing.T) {
	assert.Equal(t, "AB-12", ClipRawCode("  ab-12 "))
	long := ""
	for i := 0; i < 100; i++ {
		long += "é"
	}
	assert.Len(t, []rune(ClipRawCode(long)), 40)
}
