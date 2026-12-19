package domain

import "time"

// LimitType names which valid-code cap stopped an entry, so the client can show the right message.
type LimitType string

const (
	LimitDaily   LimitType = "daily"
	LimitMonthly LimitType = "monthly"
)

// ValidCodeLimit is one cap on a user's valid codes over an IST window that starts at WindowStart(now).
type ValidCodeLimit struct {
	Type        LimitType
	Max         int
	WindowStart func(now time.Time) time.Time
	// Metric is the counter bumped each time this cap turns an entry away.
	Metric string
	// ClearedByDailyReset says the ops daily reset gives this cap's slots back. The monthly cap keeps counting
	// cleared codes, so a reset cannot lift a user past nine a month.
	ClearedByDailyReset bool
}

// ValidCodeLimits are checked in order and the first one reached answers. The monthly cap comes first: once it is
// reached, "come back tomorrow" would be wrong. Adding a cap is one more entry here.
var ValidCodeLimits = []ValidCodeLimit{
	{Type: LimitMonthly, Max: MonthlyValidCodeLimit, WindowStart: StartOfISTMonth, Metric: MetricMonthlyLimitHit, ClearedByDailyReset: false},
	{Type: LimitDaily, Max: DailyValidCodeLimit, WindowStart: StartOfISTDay, Metric: MetricDailyLimitHit, ClearedByDailyReset: true},
}

// ValidCodeLimitOf returns the cap of a type. Every LimitType has an entry in ValidCodeLimits.
func ValidCodeLimitOf(t LimitType) ValidCodeLimit {
	for _, l := range ValidCodeLimits {
		if l.Type == t {
			return l
		}
	}
	panic("domain: no valid-code limit of type " + string(t))
}

// Window is the slice of a user's committed codes this cap counts at now.
func (l ValidCodeLimit) Window(now time.Time) CommittedWindow {
	return CommittedWindow{FromDay: ISTDay(l.WindowStart(now)), IncludeCleared: !l.ClearedByDailyReset}
}

// CommittedWindow selects a user's pending and valid codes from an IST day onwards. IncludeCleared also counts codes
// the ops daily reset has cleared.
type CommittedWindow struct {
	FromDay        string
	IncludeCleared bool
}

// Reached reports whether used valid codes in this cap's window leave no room for another.
func (l ValidCodeLimit) Reached(used int) bool { return used >= l.Max }
