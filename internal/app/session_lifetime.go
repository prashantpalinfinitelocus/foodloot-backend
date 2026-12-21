package app

import "time"

// sessionLifetime is how long one login may last. A refresh token is dropped when it goes unused for Idle, and no chain of
// refreshes outlives Absolute from the moment the user logged in, so a stolen or forgotten session cannot be kept alive for
// ever by refreshing it. Idle must be longer than the access token (the site refreshes when that expires), or a user who is
// actively browsing would be signed out at every refresh.
type sessionLifetime struct {
	Idle     time.Duration
	Absolute time.Duration
}

// refreshExpiry is when the refresh token issued at now for a login that began at loginAt stops working, or false when the
// login is already past its absolute limit and must start again.
func (l sessionLifetime) refreshExpiry(now, loginAt time.Time) (time.Time, bool) {
	idle := l.Idle
	if idle <= 0 || idle > l.Absolute {
		idle = l.Absolute // no separate idle window configured
	}
	limit := loginAt.Add(l.Absolute)
	if !now.Before(limit) {
		return time.Time{}, false
	}
	expiry := now.Add(idle)
	if expiry.After(limit) {
		expiry = limit
	}
	return expiry, true
}
