package domain

import "time"

// StreakMilestones are the consecutive-day counts that earn a bonus (PRD section 9, proposed).
var StreakMilestones = []int{7, 14, 30, 60, 90, 104}

// StreakBonus is days x 10 coins.
func StreakBonus(days int) int64 { return CoinStep * int64(days) }

// Streak counts consecutive IST days with at least one valid code. A missed day starts a new run.
type Streak struct {
	UserID  string
	Current int
	Longest int
	LastDay string
	RunID   int
}

// Award is a milestone bonus earned by extending a streak.
type Award struct {
	Milestone int
	Bonus     int64
}

// Register records a valid code on the given IST day and returns a bonus when a milestone is reached.
func (s *Streak) Register(day string) *Award {
	if s.LastDay == day {
		return nil
	}
	if s.isConsecutive(day) {
		s.Current++
	} else {
		s.Current = 1
		s.RunID++
	}
	s.LastDay = day
	if s.Current > s.Longest {
		s.Longest = s.Current
	}
	for _, m := range StreakMilestones {
		if s.Current == m {
			return &Award{Milestone: m, Bonus: StreakBonus(m)}
		}
	}
	return nil
}

func (s Streak) isConsecutive(day string) bool {
	if s.LastDay == "" {
		return false
	}
	last, err := ParseISTDay(s.LastDay)
	if err != nil {
		return false
	}
	today, err := ParseISTDay(day)
	if err != nil {
		return false
	}
	return today.Sub(last) == 24*time.Hour
}

// ActiveOn tells whether the streak is still alive on the given day (today or yesterday was a streak day).
func (s Streak) ActiveOn(day string) bool {
	if s.LastDay == day {
		return true
	}
	return s.isConsecutive(day)
}

// AtRisk is true when the user already has a run going but has not entered a code yet today.
func (s Streak) AtRisk(day string) bool {
	return s.Current > 0 && s.LastDay != day && s.isConsecutive(day)
}
