package httpapi

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/httpapi/dto"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// Me godoc
//
//	@Summary	My profile
//	@Tags		Profile
//	@Security	BearerAuth
//	@Produce	json
//	@Success	200	{object}	dto.Envelope{data=dto.UserResponse}
//	@Failure	401	{object}	dto.Envelope
//	@Router		/me [get]
func (h *Handlers) me(c *gin.Context) {
	u, err := h.svc.Profile.Get(c.Request.Context(), userID(c))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.UserFrom(u))
}

// Onboard godoc
//
//	@Summary		Complete the first-time profile
//	@Description	Name and the terms tick are compulsory; email and address are optional. Allowed once.
//	@Tags			Profile
//	@Security		BearerAuth
//	@Accept			json
//	@Produce		json
//	@Param			body	body		dto.OnboardingRequest	true	"First-time details"
//	@Success		200		{object}	dto.Envelope{data=dto.UserResponse}
//	@Failure		400		{object}	dto.Envelope
//	@Failure		409		{object}	dto.Envelope
//	@Router			/me/onboarding [post]
func (h *Handlers) onboard(c *gin.Context) {
	var req dto.OnboardingRequest
	if !bind(c, &req) {
		return
	}
	u, err := h.svc.Profile.Onboard(c.Request.Context(), userID(c), domain.Onboarding{
		Name: req.Name, Email: req.Email, Address: req.Address.Domain(), AcceptedTerms: req.AcceptedTerms,
	})
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.UserFrom(u))
}

// UpdateProfile godoc
//
//	@Summary	Edit my name and email
//	@Tags		Profile
//	@Security	BearerAuth
//	@Accept		json
//	@Produce	json
//	@Param		body	body		dto.UpdateProfileRequest	true	"Profile"
//	@Success	200		{object}	dto.Envelope{data=dto.UserResponse}
//	@Failure	400		{object}	dto.Envelope
//	@Router		/me/update [post]
func (h *Handlers) updateProfile(c *gin.Context) {
	var req dto.UpdateProfileRequest
	if !bind(c, &req) {
		return
	}
	u, err := h.svc.Profile.Update(c.Request.Context(), userID(c), req.Name, req.Email)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.UserFrom(u))
}

// SetAddress godoc
//
//	@Summary	Save my delivery address (for physical vouchers)
//	@Tags		Profile
//	@Security	BearerAuth
//	@Accept		json
//	@Produce	json
//	@Param		body	body		dto.AddressDTO	true	"Address"
//	@Success	200		{object}	dto.Envelope{data=dto.UserResponse}
//	@Router		/me/address [put]
func (h *Handlers) setAddress(c *gin.Context) {
	var req dto.AddressDTO
	if !bind(c, &req) {
		return
	}
	u, err := h.svc.Profile.SetAddress(c.Request.Context(), userID(c), req.Domain())
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.UserFrom(u))
}

// ProfileAnswers godoc
//
//	@Summary	The user's answers to the profile taste questions
//	@Tags		Profile
//	@Security	BearerAuth
//	@Produce	json
//	@Success	200	{object}	dto.Envelope{data=dto.AnswersResponse}
//	@Router		/me/answers [get]
func (h *Handlers) profileAnswers(c *gin.Context) {
	a, err := h.svc.Profile.Answers(c.Request.Context(), userID(c))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.AnswersResponse{Answers: a})
}

// SaveProfileAnswers godoc
//
//	@Summary		Save answers to the profile taste questions
//	@Description	Any subset of the questions; an answer sent again replaces the earlier one.
//	@Tags			Profile
//	@Security		BearerAuth
//	@Accept			json
//	@Produce		json
//	@Param			body	body		dto.AnswersRequest	true	"Answers"
//	@Success		200		{object}	dto.Envelope{data=dto.AnswersResponse}
//	@Router			/me/answers [put]
func (h *Handlers) saveProfileAnswers(c *gin.Context) {
	var req dto.AnswersRequest
	if !bind(c, &req) {
		return
	}
	a, err := h.svc.Profile.SaveAnswers(c.Request.Context(), userID(c), req.Answers)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.AnswersResponse{Answers: a})
}

// RegisterDevice godoc
//
//	@Summary		Register a web push token
//	@Description	Declining notifications never blocks anything: simply do not call this.
//	@Tags			Notifications
//	@Security		BearerAuth
//	@Accept			json
//	@Produce		json
//	@Param			body	body		dto.DeviceRequest	true	"Push token"
//	@Success		200		{object}	dto.Envelope{data=dto.Message}
//	@Router			/me/devices [post]
func (h *Handlers) registerDevice(c *gin.Context) {
	var req dto.DeviceRequest
	if !bind(c, &req) {
		return
	}
	if err := h.svc.Notify.RegisterDevice(c.Request.Context(), userID(c), req.Token, req.Platform); err != nil {
		fail(c, err)
		return
	}
	message(c, "device registered")
}

// RemoveDevice godoc
//
//	@Summary	Remove a web push token
//	@Tags		Notifications
//	@Security	BearerAuth
//	@Accept		json
//	@Produce	json
//	@Param		body	body		dto.DeviceRequest	true	"Push token"
//	@Success	200		{object}	dto.Envelope{data=dto.Message}
//	@Router		/me/devices/remove [post]
func (h *Handlers) removeDevice(c *gin.Context) {
	var req dto.DeviceRequest
	if !bind(c, &req) {
		return
	}
	if err := h.svc.Notify.RemoveDevice(c.Request.Context(), userID(c), req.Token); err != nil {
		fail(c, err)
		return
	}
	message(c, "device removed")
}

// Redeem godoc
//
//	@Summary		Enter a pack code
//	@Description	Checks the code with Mix Code and credits Points once. Result is valid, invalid, used, ineligible, limit (one valid code a day or nine a month, IST; limit_type says which),
//	@Description	locked (five rejected attempts in an IST day block code entry for 24 hours) or confirming. Wrong, mistyped, malformed, expired, non-Food Loot
//	@Description	and already-used codes each count as one rejected attempt (tries_left counts down; the fifth sets blocked_until). Service errors, confirming and
//	@Description	a repeat of the same request do not count. A burst over 10 requests a minute per user answers 429. confirming (HTTP 200) means Mix Code is slow: the code is not used up, the Points are added
//	@Description	as soon as it answers, and the client polls GET /codes/redeem/{key} with the same Idempotency-Key until the result is no longer confirming.
//	@Description	A technical failure answers 503 and leaves the code usable. Send an Idempotency-Key to make retries safe.
//	@Tags			Codes
//	@Security		BearerAuth
//	@Accept			json
//	@Produce		json
//	@Param			Idempotency-Key	header		string				false	"Makes a retried request count once"
//	@Param			body			body		dto.RedeemRequest	true	"The unique code behind the label"
//	@Success		200				{object}	dto.Envelope{data=dto.RedeemResponse}
//	@Failure		400				{object}	dto.Envelope
//	@Failure		403				{object}	dto.Envelope
//	@Failure		503				{object}	dto.Envelope
//	@Router			/codes/redeem [post]
func (h *Handlers) redeem(c *gin.Context) {
	var req dto.RedeemRequest
	if !bind(c, &req) {
		return
	}
	key, valid := idempotencyKey(c, false)
	if !valid {
		return
	}
	res, err := h.svc.Code.Redeem(c.Request.Context(), userID(c), req.Code, key)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.RedeemFrom(res))
}

// CodeAllowance godoc
//
//	@Summary		Today's code allowance
//	@Description	Valid codes used today (limit two, IST), rejected attempts left today (limit five) and, when the five are used up, when code entry reopens (24 hours after the fifth).
//	@Tags			Codes
//	@Security		BearerAuth
//	@Produce		json
//	@Success		200	{object}	dto.Envelope{data=dto.AllowanceResponse}
//	@Router			/codes/allowance [get]
func (h *Handlers) codeAllowance(c *gin.Context) {
	a, err := h.svc.Code.Allowance(c.Request.Context(), userID(c))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.AllowanceFrom(a))
}

// RedeemStatus godoc
//
//	@Summary		Where a code entry stands (poll after "confirming")
//	@Description	Send the Idempotency-Key of the original POST /codes/redeem as {key}. Returns the same shape: confirming while Mix Code has not answered,
//	@Description	then valid (with the Points and new balance) or the rejection. A technical failure answers 503 and the code is usable again. 404 if no entry has that key.
//	@Tags			Codes
//	@Security		BearerAuth
//	@Produce		json
//	@Param			key	path		string	true	"Idempotency-Key used on the original request"
//	@Success		200	{object}	dto.Envelope{data=dto.RedeemResponse}
//	@Failure		404	{object}	dto.Envelope
//	@Failure		503	{object}	dto.Envelope
//	@Router			/codes/redeem/{key} [get]
func (h *Handlers) redeemStatus(c *gin.Context) {
	res, err := h.svc.Code.Status(c.Request.Context(), userID(c), c.Param("key"))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.RedeemFrom(res))
}

// Wallet godoc
//
//	@Summary		My wallet and progress to the Loot
//	@Tags			Wallet
//	@Security		BearerAuth
//	@Produce		json
//	@Success		200	{object}	dto.Envelope{data=dto.WalletResponse}
//	@Router			/wallet [get]
func (h *Handlers) wallet(c *gin.Context) {
	s, err := h.svc.Wallet.Summary(c.Request.Context(), userID(c))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.WalletFrom(s))
}

// WalletEntries godoc
//
//	@Summary	Earned or Spent history
//	@Tags		Wallet
//	@Security	BearerAuth
//	@Produce	json
//	@Param		type		query		string	false	"earned or spent; omit for both"	Enums(earned, spent)
//	@Param		page		query		int		false	"Page, from 1"
//	@Param		page_size	query		int		false	"Items per page, up to 200"
//	@Success	200			{object}	dto.Envelope{data=dto.Page{items=[]dto.EntryResponse}}
//	@Router		/wallet/entries [get]
func (h *Handlers) walletEntries(c *gin.Context) {
	var kind *domain.EntryKind
	switch c.Query("type") {
	case "earned":
		k := domain.EntryCredit
		kind = &k
	case "spent":
		k := domain.EntryDebit
		kind = &k
	case "":
	default:
		fail(c, domain.Validation(domain.CodeInvalidInput, "type must be earned or spent"))
		return
	}
	p, page, size := pageParams(c)
	items, total, err := h.svc.Wallet.Entries(c.Request.Context(), userID(c), kind, p)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, pageOf(mapSlice(items, dto.EntryFrom), total, page, size))
}

// Partners godoc
//
//	@Summary	Reward partners (QSRs)
//	@Tags		Rewards
//	@Security	BearerAuth
//	@Produce	json
//	@Success	200	{object}	dto.Envelope{data=[]dto.PartnerResponse}
//	@Router		/partners [get]
func (h *Handlers) partners(c *gin.Context) {
	ps, err := h.svc.Rewards.Partners(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, mapSlice(ps, dto.PartnerFrom))
}

// Rewards godoc
//
//	@Summary		Reward catalogue
//	@Description	Every reward with whether this user can claim it now. Greyed-out tiles carry a reason (need_more_coins, sold_out, limit_reached, paused...).
//	@Tags			Rewards
//	@Security		BearerAuth
//	@Produce		json
//	@Param			partner_id	query		string	false	"Filter by partner"
//	@Param			tier		query		string	false	"Filter by tier"	Enums(treat, bite, feast, loot)
//	@Param			eligible	query		bool	false	"Only rewards claimable now"
//	@Param			search		query		string	false	"Brand name search, case-insensitive; query is accepted as an alias"
//	@Param			sort		query		string	false	"Sort order; empty means value_asc (Value: low to high). asc and desc are accepted as points_asc and points_desc"	Enums(points_asc, points_desc, value_asc, value_desc)
//	@Param			page		query		int		false	"Page number, from 1"	default(1)
//	@Param			page_size	query		int		false	"Items per page, 1 to 200"	default(50)
//	@Success		200			{object}	dto.Envelope{data=dto.CatalogueResponse}
//	@Router			/rewards [get]
func (h *Handlers) rewards(c *gin.Context) {
	p, page, size := pageParams(c)
	q := app.CatalogueQuery{
		PartnerID: c.Query("partner_id"), Tier: domain.Tier(c.Query("tier")), EligibleOnly: c.Query("eligible") == "true", Search: firstNonEmpty(c.Query("search"), c.Query("query")), SortBy: c.Query("sort"),
		Page: &p,
	}
	cat, err := h.svc.Rewards.List(c.Request.Context(), userID(c), q)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.CatalogueFrom(cat, page, size))
}

// HomePartners godoc
//
//	@Summary		Partners with this user's offers
//	@Description	Every active partner with its offer count, how many the user can claim now, and its first offers, for the Home brand tiles.
//	@Tags			Rewards
//	@Security		BearerAuth
//	@Produce		json
//	@Param			offers_per_partner	query		int	false	"Offers returned per partner, 1 to 20"	default(5)
//	@Success		200					{object}	dto.Envelope{data=[]dto.PartnerOffersResponse}
//	@Router			/home/partners [get]
func (h *Handlers) homePartners(c *gin.Context) {
	per, _ := strconv.Atoi(c.DefaultQuery("offers_per_partner", "5"))
	if per < 1 || per > 20 {
		per = 5
	}
	ps, err := h.svc.Rewards.PartnerOffers(c.Request.Context(), userID(c), per)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, mapSlice(ps, dto.PartnerOffersFrom))
}

// Reward godoc
//
//	@Summary	One reward
//	@Tags		Rewards
//	@Security	BearerAuth
//	@Produce	json
//	@Param		id	path		string	true	"Reward ID"
//	@Success	200	{object}	dto.Envelope{data=dto.RewardResponse}
//	@Failure	404	{object}	dto.Envelope
//	@Router		/rewards/{id} [get]
func (h *Handlers) reward(c *gin.Context) {
	v, err := h.svc.Rewards.Get(c.Request.Context(), userID(c), c.Param("id"))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.RewardFrom(*v))
}

// Claim godoc
//
//	@Summary		Claim a reward
//	@Description	Rechecks Points, limits and stock, issues the coupon, then deducts Points, all in one step.
//	@Description	Failures leave Points and stock untouched. Repeating the same Idempotency-Key returns the same coupon and charges nothing more.
//	@Tags			Rewards
//	@Security		BearerAuth
//	@Produce		json
//	@Param			Idempotency-Key	header		string	true	"One key per claim attempt"
//	@Param			id				path		string	true	"Reward ID"
//	@Success		200				{object}	dto.Envelope{data=dto.ClaimResponse}
//	@Failure		400				{object}	dto.Envelope
//	@Failure		409				{object}	dto.Envelope	"SOLD_OUT, INSUFFICIENT_COINS, CLAIM_LIMIT_REACHED, REWARD_UNAVAILABLE"
//	@Router			/rewards/{id}/claim [post]
func (h *Handlers) claim(c *gin.Context) {
	key, valid := idempotencyKey(c, true)
	if !valid {
		return
	}
	res, err := h.svc.Claims.Claim(c.Request.Context(), userID(c), c.Param("id"), key)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.ClaimFrom(res))
}

// Loot godoc
//
//	@Summary		The Loot page
//	@Description	Progress towards the Rs 9,999 Loot and the partner options the user can choose from.
//	@Tags			Loot
//	@Security		BearerAuth
//	@Produce		json
//	@Success		200	{object}	dto.Envelope{data=dto.LootResponse}
//	@Router			/loot [get]
func (h *Handlers) loot(c *gin.Context) {
	ctx, uid := c.Request.Context(), userID(c)
	cat, err := h.svc.Rewards.List(ctx, uid, app.CatalogueQuery{Tier: domain.TierLoot})
	if err != nil {
		fail(c, err)
		return
	}
	w, err := h.svc.Wallet.Summary(ctx, uid)
	if err != nil {
		fail(c, err)
		return
	}
	out := dto.LootResponse{
		Balance: w.Wallet.Balance, Threshold: w.LootThreshold, ValueINR: w.LootValueINR, Progress: w.LootProgress,
		Unlocked: w.Wallet.Balance >= w.LootThreshold, Options: dto.CatalogueFrom(cat, 1, len(cat.Rewards)).Rewards,
	}
	for _, r := range cat.Rewards {
		if r.Eligibility.Reason == domain.ReasonLootClaimed {
			out.AlreadyTaken = true
		}
	}
	ok(c, out)
}

// ClaimLoot godoc
//
//	@Summary		Claim the Loot from a partner
//	@Description	Unlocks at 54,600 Points. One per user, from the partner they pick. The coupons total exactly Rs 9,999.
//	@Tags			Loot
//	@Security		BearerAuth
//	@Accept			json
//	@Produce		json
//	@Param			Idempotency-Key	header		string				true	"One key per claim attempt"
//	@Param			body			body		dto.LootClaimRequest	true	"Chosen partner"
//	@Success		200				{object}	dto.Envelope{data=dto.ClaimResponse}
//	@Failure		409				{object}	dto.Envelope	"LOOT_LOCKED, LOOT_ALREADY_CLAIMED, SOLD_OUT, REWARD_UNAVAILABLE"
//	@Router			/loot/claim [post]
func (h *Handlers) claimLoot(c *gin.Context) {
	var req dto.LootClaimRequest
	if !bind(c, &req) {
		return
	}
	key, valid := idempotencyKey(c, true)
	if !valid {
		return
	}
	res, err := h.svc.Claims.ClaimLoot(c.Request.Context(), userID(c), req.PartnerID, key)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.ClaimFrom(res))
}

// Wins godoc
//
//	@Summary		My wins
//	@Description	One page of claimed coupons with code and expiry date, newest first. There is no separate expired screen.
//	@Tags			Rewards
//	@Security		BearerAuth
//	@Produce		json
//	@Param			page		query		int	false	"Page number, from 1"	default(1)
//	@Param			page_size	query		int	false	"Items per page, 1 to 200"	default(50)
//	@Success		200			{object}	dto.Envelope{data=dto.WinsPage}
//	@Router			/wins [get]
func (h *Handlers) wins(c *gin.Context) {
	p, page, size := pageParams(c)
	ws, total, err := h.svc.Claims.Wins(c.Request.Context(), userID(c), p)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, pageOf(mapSlice(ws, dto.WinFrom), total, page, size))
}

var _ = http.StatusOK

// ResetDailyLimit godoc
//
//	@Summary		Reset a user's code limits for today
//	@Description	Operations only. Gives the user with this mobile number a fresh day: one valid code, five rejected attempts and no 24 hour block. Entries and Points stay on record; they just stop counting towards today's limits. The monthly cap of nine still counts them.
//	@Tags			Ops
//	@Security		ApiKeyAuth
//	@Accept			json
//	@Produce		json
//	@Param			body	body		dto.ResetDailyLimitRequest	true	"Mobile number"
//	@Success		200		{object}	dto.Envelope{data=dto.ResetDailyLimitResponse}
//	@Failure		401		{object}	dto.Envelope
//	@Failure		404		{object}	dto.Envelope
//	@Router			/ops/users/reset-daily-limit [post]
func (h *Handlers) resetDailyLimit(c *gin.Context) {
	var req dto.ResetDailyLimitRequest
	if !bind(c, &req) {
		return
	}
	res, err := h.svc.Reset.ResetDaily(c.Request.Context(), req.Mobile)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.ResetDailyLimitFrom(res))
}
