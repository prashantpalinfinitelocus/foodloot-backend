package httpapi

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/httpapi/dto"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// RequestOTP godoc
//
//	@Summary		Send a login OTP
//	@Description	Starts login or sign-up. Limits: one request per 30 seconds and five per hour per number.
//	@Tags			Auth
//	@Accept			json
//	@Produce		json
//	@Param			body	body		dto.OTPRequest	true	"Mobile number"
//	@Success		200		{object}	dto.Envelope{data=dto.Message}
//	@Failure		400		{object}	dto.Envelope
//	@Failure		429		{object}	dto.Envelope
//	@Failure		503		{object}	dto.Envelope
//	@Router			/auth/otp/request [post]
func (h *Handlers) requestOTP(c *gin.Context) {
	var req dto.OTPRequest
	if !bind(c, &req) {
		return
	}
	if err := h.svc.Auth.RequestOTP(c.Request.Context(), req.Mobile); err != nil {
		fail(c, err)
		return
	}
	message(c, "OTP sent")
}

// VerifyOTP godoc
//
//	@Summary		Verify the OTP and sign in
//	@Description	Creates the account on first success. needs_profile is true until the first-time name and terms step is done.
//	@Tags			Auth
//	@Accept			json
//	@Produce		json
//	@Param			body	body		dto.OTPVerifyRequest	true	"Mobile and OTP"
//	@Success		200		{object}	dto.Envelope{data=dto.SessionResponse}
//	@Failure		400		{object}	dto.Envelope
//	@Failure		429		{object}	dto.Envelope
//	@Router			/auth/otp/verify [post]
func (h *Handlers) verifyOTP(c *gin.Context) {
	var req dto.OTPVerifyRequest
	if !bind(c, &req) {
		return
	}
	sess, err := h.svc.Auth.VerifyOTP(c.Request.Context(), req.Mobile, req.OTP)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.SessionFrom(sess))
}

// Refresh godoc
//
//	@Summary		Exchange a refresh token for a new session
//	@Description	Refresh tokens rotate: each works once. Presenting a used one revokes the whole family.
//	@Tags			Auth
//	@Accept			json
//	@Produce		json
//	@Param			body	body		dto.RefreshRequest	true	"Refresh token"
//	@Success		200		{object}	dto.Envelope{data=dto.SessionResponse}
//	@Failure		401		{object}	dto.Envelope
//	@Router			/auth/refresh [post]
func (h *Handlers) refresh(c *gin.Context) {
	var req dto.RefreshRequest
	if !bind(c, &req) {
		return
	}
	sess, err := h.svc.Auth.Refresh(c.Request.Context(), req.RefreshToken)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.SessionFrom(sess))
}

// Logout godoc
//
//	@Summary	Log out
//	@Tags		Auth
//	@Accept		json
//	@Produce	json
//	@Param		body	body		dto.RefreshRequest	true	"Refresh token to revoke"
//	@Success	200		{object}	dto.Envelope{data=dto.Message}
//	@Router		/auth/logout [post]
func (h *Handlers) logout(c *gin.Context) {
	var req dto.RefreshRequest
	if !bind(c, &req) {
		return
	}
	if err := h.svc.Auth.Logout(c.Request.Context(), req.RefreshToken); err != nil {
		fail(c, err)
		return
	}
	message(c, "logged out")
}

// Config godoc
//
//	@Summary		Public campaign configuration
//	@Description	What the site needs before login: dates, the coin's name, the Loot goal and support channels. It never includes the earning formula.
//	@Tags			Public
//	@Produce		json
//	@Success		200	{object}	dto.Envelope{data=dto.ConfigResponse}
//	@Router			/config [get]
func (h *Handlers) config(c *gin.Context) {
	s, err := h.svc.Settings.Get(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.ConfigResponse{
		CampaignStart: h.opts.CampaignStart, CampaignEnd: h.opts.CampaignEnd, CoinName: s.CoinName, StreaksEnabled: s.StreaksEnabled,
		LootThreshold: domain.LootCoinThreshold, LootValueINR: domain.LootValueINR, DailyCodeLimit: domain.DailyValidCodeLimit, MonthlyCodeLimit: domain.MonthlyValidCodeLimit,
		Tiers: dto.TiersConfig(), Regions: dto.RegionOptions(),
		Region:       dto.RegionConfig{Group: string(domain.RegionGroupFrom(c.Request.Context())), Label: domain.RegionGroupFrom(c.Request.Context()).Label()},
		SupportEmail: s.SupportEmail, SupportPhone: s.SupportPhone, SupportURL: s.SupportURL,
	})
}

// Track godoc
//
//	@Summary		Count a client event for the dashboard
//	@Description	Accepts qr_landing and support_click. Nothing personal is read or stored; GA4 carries the rest of the funnel.
//	@Tags			Public
//	@Param			event	path	string	true	"Event name"	Enums(qr_landing, support_click)
//	@Success		204
//	@Failure		400	{object}	dto.Envelope
//	@Router			/track/{event} [post]
func (h *Handlers) track(c *gin.Context) {
	if err := h.svc.Metrics.Track(c.Request.Context(), c.Param("event")); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handlers) healthz(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"status": "ok"}) }

func (h *Handlers) readyz(c *gin.Context) {
	if err := h.opts.Ready(c.Request.Context()); err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unavailable"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ready", "time": time.Now().UTC()})
}
