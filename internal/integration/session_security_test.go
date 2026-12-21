package integration

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/httpapi"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/httpapi/middleware"
)

// login signs a mobile in over HTTP and returns the whole session.
func (e *env) loginSession(c *client, mobile string) session {
	e.t.Helper()
	e.clock.Advance(time.Minute)
	require.Equal(e.t, 200, c.do("POST", "/auth/otp/request", map[string]string{"mobile": mobile}).Status)
	return data[session](e.t, c.do("POST", "/auth/otp/verify", map[string]string{"mobile": mobile, "otp": otpCode}))
}

func TestLogoutEndsTheAccessTokenAtOnce(t *testing.T) {
	e := newEnv(t)
	c := &client{t: t, handler: e.router()}
	s := e.loginSession(c, "9811110001")
	u := c.as(s.AccessToken)
	assert.Equal(t, 200, u.do("GET", "/me", nil).Status)

	assert.Equal(t, 200, u.do("POST", "/auth/logout", map[string]string{"refresh_token": s.RefreshToken}).Status)

	assert.Equal(t, 401, u.do("GET", "/me", nil).Status, "the access token must stop working as soon as the user logs out")
	assert.Equal(t, 401, c.do("POST", "/auth/refresh", map[string]string{"refresh_token": s.RefreshToken}).Status)
}

func TestNewLoginEndsTheEarlierSession(t *testing.T) {
	e := newEnv(t)
	c := &client{t: t, handler: e.router()}
	first := e.loginSession(c, "9811110002")
	assert.Equal(t, 200, c.as(first.AccessToken).do("GET", "/me", nil).Status)

	second := e.loginSession(c, "9811110002")

	assert.Equal(t, 401, c.as(first.AccessToken).do("GET", "/me", nil).Status, "the first login's access token is revoked by the second login")
	assert.Equal(t, 401, c.do("POST", "/auth/refresh", map[string]string{"refresh_token": first.RefreshToken}).Status)
	assert.Equal(t, 200, c.as(second.AccessToken).do("GET", "/me", nil).Status)
}

func TestRefreshKeepsTheSessionAlive(t *testing.T) {
	e := newEnv(t)
	c := &client{t: t, handler: e.router()}
	s := e.loginSession(c, "9811110003")

	next := data[session](t, c.do("POST", "/auth/refresh", map[string]string{"refresh_token": s.RefreshToken}))
	assert.Equal(t, 200, c.as(next.AccessToken).do("GET", "/me", nil).Status)
	assert.Equal(t, 200, c.as(s.AccessToken).do("GET", "/me", nil).Status, "requests already in flight with the earlier token still work")
	assert.Equal(t, 401, c.do("POST", "/auth/refresh", map[string]string{"refresh_token": s.RefreshToken}).Status, "a used refresh token cannot be replayed")
}

func TestIdleSessionEnds(t *testing.T) {
	e := newEnv(t)
	c := &client{t: t, handler: e.router()}
	s := e.loginSession(c, "9811110004")
	assert.Equal(t, 200, c.as(s.AccessToken).do("GET", "/me", nil).Status)

	e.clock.Advance(25 * time.Hour) // longer than the refresh token lives in this harness

	assert.Equal(t, 401, c.as(s.AccessToken).do("GET", "/me", nil).Status, "once the refresh token has lapsed the login is over")
}

func TestOldVerbsAreGoneAndWrongMethodsAre405(t *testing.T) {
	e := newEnv(t)
	c := &client{t: t, handler: e.router()}
	u := e.apiUser(c, "9811110005")

	for _, m := range []string{"PATCH", "DELETE", "TRACE"} {
		r := u.do(m, "/me", map[string]string{"name": "Asha Rao"})
		assert.Equal(t, 405, r.Status, m)
		assert.NotEmpty(t, r.Header.Get("Allow"), m)
		assert.NotEmpty(t, r.Header.Get("Content-Security-Policy"), "a 405 still carries the security headers")
	}
	assert.Equal(t, 200, u.do("POST", "/me/update", map[string]string{"name": "Asha Rao"}).Status)
	assert.Equal(t, 404, u.do("POST", "/me/devices/remove-nothing", nil).Status)
}

func TestBlanketRateLimit(t *testing.T) {
	e := newEnv(t)
	c := &client{t: t, handler: e.routerWith(func(o *httpapi.Options) {
		o.RateLimit = middleware.RateLimitConfig{Reads: 4, Writes: 2, Window: time.Minute}
	})}

	for i := 0; i < 4; i++ {
		assert.Equal(t, 200, c.do("GET", "/config", nil).Status)
	}
	r := c.do("GET", "/config", nil)
	assert.Equal(t, 429, r.Status, "the fifth read in a minute is refused")
	assert.NotEmpty(t, r.Header.Get("Retry-After"))
	assert.NotEmpty(t, r.Header.Get("Strict-Transport-Security"))

	for _, mobile := range []string{"9811110006", "9811110007"} {
		assert.Equal(t, 200, c.do("POST", "/auth/otp/request", map[string]string{"mobile": mobile}).Status)
	}
	assert.Equal(t, 429, c.do("POST", "/auth/otp/request", map[string]string{"mobile": "9811110008"}).Status, "writes have their own, smaller allowance")
}

func TestHostAllowList(t *testing.T) {
	e := newEnv(t)
	c := &client{t: t, handler: e.routerWith(func(o *httpapi.Options) { o.AllowedHosts = []string{"foodloot.example"} })}
	for host, want := range map[string]int{"foodloot.example": 200, "evil.example": 400, "foodloot.example.evil.example": 400} {
		req := httptest.NewRequest("GET", "/backend/api/v1/config", nil)
		req.Host = host
		assert.Equal(t, want, c.serve(req).Status, host)
	}
	req := httptest.NewRequest("GET", "/backend/api/v1/config", nil)
	req.Host = "foodloot.example"
	req.Header.Set("X-Forwarded-Host", "evil.example")
	assert.Equal(t, 200, c.serve(req).Status, "X-Forwarded-Host is ignored")
}
