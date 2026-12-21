package app

import (
	"testing"
	"time"
)

func TestSessionLifetimeRefreshExpiry(t *testing.T) {
	login := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	life := sessionLifetime{Idle: 20 * time.Minute, Absolute: 24 * time.Hour}
	cases := []struct {
		name   string
		life   sessionLifetime
		now    time.Time
		want   time.Time
		wantOK bool
	}{
		{"fresh login gets the idle window", life, login, login.Add(20 * time.Minute), true},
		{"an active session keeps sliding", life, login.Add(10 * time.Hour), login.Add(10*time.Hour + 20*time.Minute), true},
		{"the last window is cut at the 24 hour limit", life, login.Add(23*time.Hour + 50*time.Minute), login.Add(24 * time.Hour), true},
		{"at 24 hours the login is over", life, login.Add(24 * time.Hour), time.Time{}, false},
		{"after 24 hours the login is over", life, login.Add(30 * time.Hour), time.Time{}, false},
		{"no idle window configured means the absolute limit", sessionLifetime{Absolute: time.Hour}, login, login.Add(time.Hour), true},
		{"an idle window above the limit is clamped", sessionLifetime{Idle: 48 * time.Hour, Absolute: time.Hour}, login, login.Add(time.Hour), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := c.life.refreshExpiry(c.now, login)
			if ok != c.wantOK || !got.Equal(c.want) {
				t.Fatalf("refreshExpiry = %v, %v; want %v, %v", got, ok, c.want, c.wantOK)
			}
		})
	}
}
