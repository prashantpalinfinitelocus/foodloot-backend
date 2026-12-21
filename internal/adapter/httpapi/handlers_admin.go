package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/httpapi/dto"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

const (
	maxUpload = 20 << 20
	xlsxType  = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
)

// AdminLogin godoc
//
//	@Summary	Admin login
//	@Tags		Admin: Access
//	@Accept		json
//	@Produce	json
//	@Param		body	body		dto.AdminLoginRequest	true	"Credentials"
//	@Success	200		{object}	dto.Envelope{data=dto.AdminSessionResponse}
//	@Failure	401		{object}	dto.Envelope
//	@Router		/admin/auth/login [post]
func (h *Handlers) adminLogin(c *gin.Context) {
	var req dto.AdminLoginRequest
	if !bind(c, &req) {
		return
	}
	s, err := h.svc.AdminAuth.Login(c.Request.Context(), req.Email, req.Password)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.AdminSessionResponse{AccessToken: s.AccessToken, ExpiresAt: s.ExpiresAt, Admin: dto.AdminFrom(s.Admin)})
}

// AdminMe godoc
//
//	@Summary	Who am I (admin)
//	@Tags		Admin: Access
//	@Security	BearerAuth
//	@Produce	json
//	@Success	200	{object}	dto.Envelope{data=dto.AdminResponse}
//	@Router		/admin/me [get]
func (h *Handlers) adminMe(c *gin.Context) {
	a, err := h.svc.AdminAuth.Me(c.Request.Context(), actor(c).ID)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.AdminFrom(*a))
}

// AdminUsers godoc
//
//	@Summary	List admin users (super admin)
//	@Tags		Admin: Access
//	@Security	BearerAuth
//	@Produce	json
//	@Success	200	{object}	dto.Envelope{data=[]dto.AdminResponse}
//	@Router		/admin/users [get]
func (h *Handlers) adminUsers(c *gin.Context) {
	as, err := h.svc.AdminAuth.List(c.Request.Context(), actor(c))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, mapSlice(as, dto.AdminFrom))
}

// CreateAdmin godoc
//
//	@Summary	Create an admin user (super admin)
//	@Tags		Admin: Access
//	@Security	BearerAuth
//	@Accept		json
//	@Produce	json
//	@Param		body	body		dto.CreateAdminRequest	true	"New admin"
//	@Success	201		{object}	dto.Envelope{data=dto.AdminResponse}
//	@Failure	409		{object}	dto.Envelope
//	@Router		/admin/users [post]
func (h *Handlers) createAdmin(c *gin.Context) {
	var req dto.CreateAdminRequest
	if !bind(c, &req) {
		return
	}
	a, err := h.svc.AdminAuth.Create(c.Request.Context(), actor(c), app.NewAdmin{Email: req.Email, Name: req.Name, Password: req.Password, Role: domain.Role(req.Role)})
	if err != nil {
		fail(c, err)
		return
	}
	created(c, dto.AdminFrom(*a))
}

// UpdateAdmin godoc
//
//	@Summary		Update an admin user (super admin)
//	@Description	Change role, active flag, name or password. The last active super admin cannot be demoted or disabled.
//	@Tags			Admin: Access
//	@Security		BearerAuth
//	@Accept			json
//	@Produce		json
//	@Param			id		path		string					true	"Admin ID"
//	@Param			body	body		dto.UpdateAdminRequest	true	"Changes"
//	@Success		200		{object}	dto.Envelope{data=dto.AdminResponse}
//	@Router			/admin/users/{id}/update [post]
func (h *Handlers) updateAdmin(c *gin.Context) {
	var req dto.UpdateAdminRequest
	if !bind(c, &req) {
		return
	}
	change := app.AdminChange{Name: req.Name, Active: req.Active, Password: req.Password}
	if req.Role != nil {
		r := domain.Role(*req.Role)
		change.Role = &r
	}
	a, err := h.svc.AdminAuth.Update(c.Request.Context(), actor(c), c.Param("id"), change)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.AdminFrom(*a))
}

// AdminPartners godoc
//
//	@Summary	List partners
//	@Tags		Admin: Catalogue
//	@Security	BearerAuth
//	@Produce	json
//	@Success	200	{object}	dto.Envelope{data=[]dto.AdminPartnerResponse}
//	@Router		/admin/partners [get]
func (h *Handlers) adminPartners(c *gin.Context) {
	ps, err := h.svc.Catalog.ListPartners(c.Request.Context(), actor(c))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, mapSlice(ps, dto.AdminPartnerFrom))
}

func partnerInput(r dto.PartnerRequest) app.PartnerInput {
	return app.PartnerInput{
		Slug: r.Slug, Name: r.Name, LogoURL: r.LogoURL, OrderURL: r.OrderURL, BrandColor: r.BrandColor, ShowLowStock: r.ShowLowStock, Active: r.Active, CouponFileLayout: r.CouponFileLayout,
	}
}

// CreatePartner godoc
//
//	@Summary	Add a partner (QSR)
//	@Tags		Admin: Catalogue
//	@Security	BearerAuth
//	@Accept		json
//	@Produce	json
//	@Param		body	body		dto.PartnerRequest	true	"Partner"
//	@Success	201		{object}	dto.Envelope{data=dto.AdminPartnerResponse}
//	@Router		/admin/partners [post]
func (h *Handlers) createPartner(c *gin.Context) {
	var req dto.PartnerRequest
	if !bind(c, &req) {
		return
	}
	p, err := h.svc.Catalog.CreatePartner(c.Request.Context(), actor(c), partnerInput(req))
	if err != nil {
		fail(c, err)
		return
	}
	created(c, dto.AdminPartnerFrom(*p))
}

// UpdatePartner godoc
//
//	@Summary	Edit a partner, including whether users see "Only X left"
//	@Tags		Admin: Catalogue
//	@Security	BearerAuth
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string				true	"Partner ID"
//	@Param		body	body		dto.PartnerRequest	true	"Partner"
//	@Success	200		{object}	dto.Envelope{data=dto.AdminPartnerResponse}
//	@Router		/admin/partners/{id} [put]
func (h *Handlers) updatePartner(c *gin.Context) {
	var req dto.PartnerRequest
	if !bind(c, &req) {
		return
	}
	p, err := h.svc.Catalog.UpdatePartner(c.Request.Context(), actor(c), c.Param("id"), partnerInput(req))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.AdminPartnerFrom(*p))
}

// AdminRewards godoc
//
//	@Summary	List rewards
//	@Tags		Admin: Catalogue
//	@Security	BearerAuth
//	@Produce	json
//	@Param		partner_id	query		string	false	"Filter by partner"
//	@Success	200			{object}	dto.Envelope{data=[]dto.AdminRewardResponse}
//	@Router		/admin/rewards [get]
func (h *Handlers) adminRewards(c *gin.Context) {
	rs, err := h.svc.Catalog.ListRewards(c.Request.Context(), actor(c), c.Query("partner_id"))
	if err != nil {
		fail(c, err)
		return
	}
	out, err := h.rewardResponses(c, rs)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, out)
}

// AdminReward godoc
//
//	@Summary	One reward
//	@Tags		Admin: Catalogue
//	@Security	BearerAuth
//	@Produce	json
//	@Param		id	path		string	true	"Reward ID"
//	@Success	200	{object}	dto.Envelope{data=dto.AdminRewardResponse}
//	@Router		/admin/rewards/{id} [get]
func (h *Handlers) adminReward(c *gin.Context) {
	r, err := h.svc.Catalog.GetReward(c.Request.Context(), actor(c), c.Param("id"))
	if err != nil {
		fail(c, err)
		return
	}
	h.respondReward(c, *r, ok)
}

// CreateReward godoc
//
//	@Summary		Add a reward
//	@Description	A Loot reward must total Rs 9,999 (face value x coupons per claim) and cost 54,600 Points (every reward's cost must sit in its tier's band, see GET /admin/options tiers[].min_points and max_points). Changes apply to new claims only.
//	@Tags			Admin: Catalogue
//	@Security		BearerAuth
//	@Accept			json
//	@Produce		json
//	@Param			body	body		dto.RewardRequest	true	"Reward"
//	@Success		201		{object}	dto.Envelope{data=dto.AdminRewardResponse}
//	@Failure		400		{object}	dto.Envelope
//	@Router			/admin/rewards [post]
func (h *Handlers) createReward(c *gin.Context) {
	var req dto.RewardRequest
	if !bind(c, &req) {
		return
	}
	r, err := h.svc.Catalog.CreateReward(c.Request.Context(), actor(c), req.Input())
	if err != nil {
		fail(c, err)
		return
	}
	h.respondReward(c, *r, created)
}

// UpdateReward godoc
//
//	@Summary	Edit a reward (coin cost, limits, terms, dates)
//	@Tags		Admin: Catalogue
//	@Security	BearerAuth
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string				true	"Reward ID"
//	@Param		body	body		dto.RewardRequest	true	"Reward"
//	@Success	200		{object}	dto.Envelope{data=dto.AdminRewardResponse}
//	@Router		/admin/rewards/{id} [put]
func (h *Handlers) updateReward(c *gin.Context) {
	var req dto.RewardRequest
	if !bind(c, &req) {
		return
	}
	r, err := h.svc.Catalog.UpdateReward(c.Request.Context(), actor(c), c.Param("id"), req.Input())
	if err != nil {
		fail(c, err)
		return
	}
	h.respondReward(c, *r, ok)
}

func (h *Handlers) setRewardStatus(status domain.RewardStatus) gin.HandlerFunc {
	return func(c *gin.Context) {
		r, err := h.svc.Catalog.SetStatus(c.Request.Context(), actor(c), c.Param("id"), status)
		if err != nil {
			fail(c, err)
			return
		}
		h.respondReward(c, *r, ok)
	}
}

// PauseReward godoc
//
//	@Summary	Pause a reward (users see it as unavailable)
//	@Tags		Admin: Catalogue
//	@Security	BearerAuth
//	@Produce	json
//	@Param		id	path		string	true	"Reward ID"
//	@Success	200	{object}	dto.Envelope{data=dto.AdminRewardResponse}
//	@Router		/admin/rewards/{id}/pause [post]
func (h *Handlers) pauseReward() gin.HandlerFunc { return h.setRewardStatus(domain.RewardPaused) }

// ResumeReward godoc
//
//	@Summary	Resume a paused reward
//	@Tags		Admin: Catalogue
//	@Security	BearerAuth
//	@Produce	json
//	@Param		id	path		string	true	"Reward ID"
//	@Success	200	{object}	dto.Envelope{data=dto.AdminRewardResponse}
//	@Router		/admin/rewards/{id}/resume [post]
func (h *Handlers) resumeReward() gin.HandlerFunc { return h.setRewardStatus(domain.RewardActive) }

// Options godoc
//
//	@Summary		Option lists for admin filters and forms
//	@Description	Tiers with their unlock Points, region groups, reward statuses, voucher statuses and report periods, so the UI hardcodes none of them.
//	@Tags			Admin: Catalogue
//	@Security		BearerAuth
//	@Produce		json
//	@Success		200	{object}	dto.Envelope{data=dto.OptionsResponse}
//	@Router			/admin/options [get]
func (h *Handlers) options(c *gin.Context) { ok(c, dto.AdminOptions()) }

// UploadBatch godoc
//
//	@Summary		Upload a voucher file (stages it; nothing goes live yet)
//	@Description	CSV, Excel (.xlsx, first sheet) or JSON, up to 50,000 rows. Columns are matched by the partner's saved layout, then by common headers:
//	@Description	code, expiry, and optionally reward (id or name), value (Rs) and set (Loot set label). Every row is checked: one code per row, 8-12 characters,
//	@Description	a valid expiry date at least 7 days away (a missing expiry is rejected, never defaulted; one expiring within 7 days is an error row), no duplicate in the file or already uploaded for the partner,
//	@Description	and Loot sets that are complete and add up to exactly Rs 9,999. Bad rows are skipped and listed with row number and reason (also as errors.csv);
//	@Description	good rows are staged. Review, then publish or cancel. Send reward_id for a one-reward file, or only partner_id when the file names the reward on each row.
//	@Description	Optional layout is a JSON object such as {"code":"Voucher No","expiry":"Valid Till"}; it is used for this file and saved on the partner.
//	@Tags			Admin: Coupons
//	@Security		BearerAuth
//	@Accept			multipart/form-data
//	@Produce		json
//	@Param			reward_id	formData	string	false	"Reward the vouchers belong to"
//	@Param			partner_id	formData	string	false	"Partner, when the file names the reward on each row"
//	@Param			layout		formData	string	false	"JSON map of field to column header, saved on the partner"
//	@Param			file		formData	file	true	"CSV, XLSX or JSON file, up to 20 MB"
//	@Success		201			{object}	dto.Envelope{data=dto.BatchResponse}
//	@Failure		400			{object}	dto.Envelope
//	@Router			/admin/coupon-batches [post]
func (h *Handlers) uploadBatch(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxUpload)
	rewardID, partnerID := c.PostForm("reward_id"), c.PostForm("partner_id")
	file, err := c.FormFile("file")
	if (rewardID == "" && partnerID == "") || err != nil {
		fail(c, domain.Validation(domain.CodeInvalidInput, "send reward_id (or partner_id) and a file in a multipart form"))
		return
	}
	var layout map[string]string
	if raw := c.PostForm("layout"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &layout); err != nil {
			fail(c, domain.Validation(domain.CodeInvalidInput, "layout must be a JSON object of field to column header"))
			return
		}
	}
	f, err := file.Open()
	if err != nil {
		fail(c, domain.Validation(domain.CodeInvalidInput, "the file could not be read"))
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxUpload))
	if err != nil {
		fail(c, domain.Validation(domain.CodeInvalidInput, "the file could not be read"))
		return
	}
	b, err := h.svc.Coupons.UploadFile(c.Request.Context(), actor(c), app.UploadInput{
		PartnerID: partnerID, RewardID: rewardID, FileName: file.Filename, Data: data, Layout: layout,
	})
	if err != nil {
		fail(c, err)
		return
	}
	created(c, dto.BatchFrom(*b))
}

// ListBatches godoc
//
//	@Summary	List coupon batches
//	@Tags		Admin: Coupons
//	@Security	BearerAuth
//	@Produce	json
//	@Param		reward_id	query		string	false	"Filter by reward"
//	@Param		page		query		int		false	"Page, from 1"
//	@Param		page_size	query		int		false	"Items per page"
//	@Success	200			{object}	dto.Envelope{data=dto.Page{items=[]dto.BatchResponse}}
//	@Router		/admin/coupon-batches [get]
func (h *Handlers) listBatches(c *gin.Context) {
	p, page, size := pageParams(c)
	bs, total, err := h.svc.Coupons.ListBatches(c.Request.Context(), actor(c), c.Query("reward_id"), p)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, pageOf(mapSlice(bs, dto.BatchFrom), total, page, size))
}

// GetBatch godoc
//
//	@Summary	One coupon batch with its row errors
//	@Tags		Admin: Coupons
//	@Security	BearerAuth
//	@Produce	json
//	@Param		id	path		string	true	"Batch ID"
//	@Success	200	{object}	dto.Envelope{data=dto.BatchResponse}
//	@Router		/admin/coupon-batches/{id} [get]
func (h *Handlers) getBatch(c *gin.Context) {
	b, err := h.svc.Coupons.GetBatch(c.Request.Context(), actor(c), c.Param("id"))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.BatchFrom(*b))
}

// BatchErrors godoc
//
//	@Summary	Download a batch's rejected rows as CSV
//	@Tags		Admin: Coupons
//	@Security	BearerAuth
//	@Produce	text/csv
//	@Param		id	path	string	true	"Batch ID"
//	@Success	200	{file}	file
//	@Router		/admin/coupon-batches/{id}/errors.csv [get]
func (h *Handlers) batchErrors(c *gin.Context) {
	b, err := h.svc.Coupons.GetBatch(c.Request.Context(), actor(c), c.Param("id"))
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="coupon-batch-errors.csv"`)
	c.Data(http.StatusOK, "text/csv; charset=utf-8", app.ErrorsCSV(b.Errors))
}

// PublishBatch godoc
//
//	@Summary		Publish a staged batch
//	@Description	Vouchers go live, each valid until the expiry date from the QSR file.
//	@Tags			Admin: Coupons
//	@Security		BearerAuth
//	@Produce		json
//	@Param			id	path		string	true	"Batch ID"
//	@Success		200	{object}	dto.Envelope{data=dto.BatchResponse}
//	@Failure		409	{object}	dto.Envelope
//	@Router			/admin/coupon-batches/{id}/publish [post]
func (h *Handlers) publishBatch(c *gin.Context) {
	b, err := h.svc.Coupons.Publish(c.Request.Context(), actor(c), c.Param("id"))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.BatchFrom(*b))
}

// CancelBatch godoc
//
//	@Summary	Cancel a staged batch
//	@Tags		Admin: Coupons
//	@Security	BearerAuth
//	@Produce	json
//	@Param		id	path		string	true	"Batch ID"
//	@Success	200	{object}	dto.Envelope{data=dto.BatchResponse}
//	@Router		/admin/coupon-batches/{id}/cancel [post]
func (h *Handlers) cancelBatch(c *gin.Context) {
	b, err := h.svc.Coupons.Cancel(c.Request.Context(), actor(c), c.Param("id"))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.BatchFrom(*b))
}

// ListCoupons godoc
//
//	@Summary	Search coupons
//	@Tags		Admin: Coupons
//	@Security	BearerAuth
//	@Produce	json
//	@Param		reward_id	query		string	false	"Reward"
//	@Param		partner_id	query		string	false	"Partner"
//	@Param		batch_id	query		string	false	"Batch"
//	@Param		status		query		string	false	"Status"	Enums(staged, available, reserved, issued, expired, removed)
//	@Param		page		query		int		false	"Page, from 1"
//	@Param		page_size	query		int		false	"Items per page"
//	@Success	200			{object}	dto.Envelope{data=dto.Page{items=[]dto.AdminCouponResponse}}
//	@Router		/admin/coupons [get]
func (h *Handlers) listCoupons(c *gin.Context) {
	p, page, size := pageParams(c)
	cs, total, err := h.svc.Coupons.List(c.Request.Context(), actor(c), port.CouponFilter{
		RewardID: c.Query("reward_id"), PartnerID: c.Query("partner_id"), BatchID: c.Query("batch_id"), Status: domain.CouponStatus(c.Query("status")), Page: p,
	})
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, pageOf(mapSlice(cs, dto.AdminCouponFrom), total, page, size))
}

// LookupCoupon godoc
//
//	@Summary		Look up a coupon by code
//	@Description	The code is matched ignoring case and surrounding spaces.
//	@Description	Reward, batch, upload date and uploader, expiry, status and, if issued, the masked mobile, issue time, Points paid and Claim ID,
//	@Description	with a history of status events (staged = uploaded, available = published, issued, removed, expired) in time order. Use at the restaurant is not tracked.
//	@Tags			Admin: Coupons
//	@Security		BearerAuth
//	@Produce		json
//	@Param			code	query		string	true	"Coupon code"
//	@Success		200		{object}	dto.Envelope{data=[]dto.LookupResponse}
//	@Router			/admin/coupons/lookup [get]
func (h *Handlers) lookupCoupon(c *gin.Context) {
	code := strings.TrimSpace(c.Query("code"))
	if code == "" {
		fail(c, domain.Validation(domain.CodeInvalidInput, "code is required"))
		return
	}
	ls, err := h.svc.Coupons.Lookup(c.Request.Context(), actor(c), code)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, mapSlice(ls, dto.LookupFrom))
}

// RemoveCoupons godoc
//
//	@Summary		Remove unclaimed coupons
//	@Description	By code, batch, reward or partner. Claimed coupons are never touched. Removing a whole partner needs a super admin. Undo within 7 days.
//	@Tags			Admin: Coupons
//	@Security		BearerAuth
//	@Accept			json
//	@Produce		json
//	@Param			body	body		dto.RemovalRequest	true	"What to remove"
//	@Success		200		{object}	dto.Envelope{data=dto.RemovalResponse}
//	@Failure		403		{object}	dto.Envelope
//	@Router			/admin/coupon-removals [post]
func (h *Handlers) removeCoupons(c *gin.Context) {
	var req dto.RemovalRequest
	if !bind(c, &req) {
		return
	}
	r, err := h.svc.Coupons.Remove(c.Request.Context(), actor(c), domain.RemovalScope(req.Scope), req.Ref)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.RemovalFrom(*r))
}

// UndoRemoval godoc
//
//	@Summary	Undo a coupon removal (within 7 days)
//	@Tags		Admin: Coupons
//	@Security	BearerAuth
//	@Produce	json
//	@Param		id	path		string	true	"Removal ID"
//	@Success	200	{object}	dto.Envelope{data=dto.RemovalResponse}
//	@Failure	409	{object}	dto.Envelope
//	@Router		/admin/coupon-removals/{id}/undo [post]
func (h *Handlers) undoRemoval(c *gin.Context) {
	r, err := h.svc.Coupons.UndoRemoval(c.Request.Context(), actor(c), c.Param("id"))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.RemovalFrom(*r))
}

// Stock godoc
//
//	@Summary	Live coupon stock per reward
//	@Tags		Admin: Dashboard
//	@Security	BearerAuth
//	@Produce	json
//	@Success	200	{object}	dto.Envelope{data=[]dto.StockResponse}
//	@Router		/admin/stock [get]
func (h *Handlers) stock(c *gin.Context) {
	rows, err := h.svc.Coupons.Stock(c.Request.Context(), actor(c))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, mapSlice(rows, dto.StockFrom))
}

func parseTime(c *gin.Context, key string) (time.Time, bool) {
	raw := c.Query(key)
	if raw == "" {
		return time.Time{}, true
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, true
	}
	if t, err := domain.ParseISTDay(raw); err == nil {
		return t, true
	}
	fail(c, domain.Validation(domain.CodeInvalidInput, key+" must be YYYY-MM-DD or an RFC 3339 time"))
	return time.Time{}, false
}

// KPIs godoc
//
//	@Summary		KPI dashboard with change vs the previous period
//	@Description	Defaults to the last 7 days. Dates are IST days (YYYY-MM-DD) or RFC 3339 times; "to" is exclusive.
//	@Tags			Admin: Dashboard
//	@Security		BearerAuth
//	@Produce		json
//	@Param			from		query		string	false	"Start"
//	@Param			to			query		string	false	"End (exclusive)"
//	@Param			partner_id	query		string	false	"Narrow reward and claim figures to a partner"
//	@Param			tier		query		string	false	"Narrow to a tier"	Enums(bite, feast, loot)
//	@Param			reward_id	query		string	false	"Narrow to a reward"
//	@Success		200			{object}	dto.Envelope{data=dto.KPIResponse}
//	@Router			/admin/dashboard/kpis [get]
func (h *Handlers) kpis(c *gin.Context) {
	from, valid := parseTime(c, "from")
	if !valid {
		return
	}
	to, valid := parseTime(c, "to")
	if !valid {
		return
	}
	d, err := h.svc.Dashboard.KPIs(c.Request.Context(), actor(c), port.KPIFilter{
		From: from, To: to, PartnerID: c.Query("partner_id"), Tier: domain.Tier(c.Query("tier")), RewardID: c.Query("reward_id"),
	})
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.KPIResponse{Current: d.Current, Previous: d.Previous})
}

// Alerts godoc
//
//	@Summary		The Overview to-do list
//	@Description	Items raised automatically, ordered Urgent, then Keep an eye on, then Done today (the group field): stock running out ("runs out in N days" at the current
//	@Description	claim rate), a voucher file that failed checks, a sold-out reward, vouchers expiring within 14 days, a reward waiting for details (card image or terms),
//	@Description	a reward whose end date is near, and a QSR API link that has not synced. Each item has a title, detail and an action {label, target}.
//	@Tags			Admin: Dashboard
//	@Security		BearerAuth
//	@Produce		json
//	@Success		200	{object}	dto.Envelope{data=[]dto.AlertResponse}
//	@Router		/admin/dashboard/alerts [get]
func (h *Handlers) alerts(c *gin.Context) {
	as, err := h.svc.Dashboard.Alerts(c.Request.Context(), actor(c))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, mapSlice(as, dto.AlertFrom))
}

// Report godoc
//
//	@Summary	Weekly or monthly KPI report as CSV
//	@Tags		Admin: Dashboard
//	@Security	BearerAuth
//	@Produce	text/csv
//	@Param		period	path	string	true	"weekly or monthly"	Enums(weekly, monthly)
//	@Success	200		{file}	file
//	@Router		/admin/reports/{period} [get]
func (h *Handlers) report(c *gin.Context) {
	name, body, err := h.svc.Dashboard.Report(c.Request.Context(), actor(c), c.Param("period"))
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="`+name+`"`)
	c.Data(http.StatusOK, "text/csv; charset=utf-8", body)
}

// VoucherReport godoc
//
//	@Summary		Download the voucher-level Excel report
//	@Description	One .xlsx file, one sheet, one row per voucher, 18 columns (Brand, Region, Tier, Reward ID, Reward, Points cost, Voucher code, Loot set ID, Batch,
//	@Description	Date uploaded, Uploaded by, Status, user_id, Claim ID, Date claimed, Points paid, Date of expiry, Date removed), sorted by brand, reward and upload date.
//	@Description	A voucher is included if it was uploaded, claimed, expired or removed in the period. Dates are IST, DD-MM-YYYY. Claimed vouchers show the internal
//	@Description	user_id only, never a phone, name, email or address. The file name is FoodLoot_Vouchers_<from>_<to>.xlsx. The file holds live codes: it is confidential.
//	@Tags			Admin: Dashboard
//	@Security		BearerAuth
//	@Produce		application/vnd.openxmlformats-officedocument.spreadsheetml.sheet
//	@Param			period		query	string	true	"Period"	Enums(last_7_days, last_30_days, campaign, custom)
//	@Param			from		query	string	false	"First day, YYYY-MM-DD IST (custom)"
//	@Param			to			query	string	false	"Last day, inclusive, YYYY-MM-DD IST (custom)"
//	@Param			partner_id	query	string	false	"Brand"
//	@Param			region		query	string	false	"Region group; All India rewards are included"	Enums(all, south_west, north_east)
//	@Param			tier		query	string	false	"Tier"	Enums(treat, bite, feast, loot)
//	@Param			reward_id	query	string	false	"Reward"
//	@Param			status		query	string	false	"Voucher status"	Enums(available, reserved, issued, expired, removed)
//	@Success		200			{file}	file
//	@Failure		400			{object}	dto.Envelope
//	@Router			/admin/reports/voucher [get]
func (h *Handlers) voucherReport(c *gin.Context) {
	rep, err := h.svc.Dashboard.VoucherReport(c.Request.Context(), actor(c), app.VoucherReportQuery{
		Period: c.Query("period"), From: c.Query("from"), To: c.Query("to"), PartnerID: c.Query("partner_id"), RewardID: c.Query("reward_id"),
		Tier: c.Query("tier"), Region: c.Query("region"), Status: c.Query("status"),
	})
	if err != nil {
		fail(c, err)
		return
	}
	defer rep.Close()
	c.Header("Content-Disposition", `attachment; filename="`+rep.Name+`"`)
	c.Header("Content-Type", xlsxType)
	c.Status(http.StatusOK)
	if _, err := rep.WriteTo(c.Writer); err != nil {
		_ = c.Error(err)
	}
}

// Flags godoc
//
//	@Summary	Fraud flags for review
//	@Tags		Admin: Fraud
//	@Security	BearerAuth
//	@Produce	json
//	@Param		status		query		string	false	"Filter"	Enums(open, confirmed, dismissed)
//	@Param		page		query		int		false	"Page, from 1"
//	@Param		page_size	query		int		false	"Items per page"
//	@Success	200			{object}	dto.Envelope{data=dto.Page{items=[]dto.FlagResponse}}
//	@Router		/admin/fraud/flags [get]
func (h *Handlers) flags(c *gin.Context) {
	p, page, size := pageParams(c)
	fs, total, err := h.svc.Fraud.List(c.Request.Context(), actor(c), port.FlagFilter{Status: domain.FlagStatus(c.Query("status")), Page: p})
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, pageOf(mapSlice(fs, dto.FlagFrom), total, page, size))
}

// ReviewFlag godoc
//
//	@Summary	Record the outcome of a fraud flag
//	@Tags		Admin: Fraud
//	@Security	BearerAuth
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string				true	"Flag ID"
//	@Param		body	body		dto.ReviewRequest	true	"Outcome"
//	@Success	200		{object}	dto.Envelope{data=dto.FlagResponse}
//	@Router		/admin/fraud/flags/{id}/review [post]
func (h *Handlers) reviewFlag(c *gin.Context) {
	var req dto.ReviewRequest
	if !bind(c, &req) {
		return
	}
	f, err := h.svc.Fraud.Review(c.Request.Context(), actor(c), c.Param("id"), domain.FlagStatus(req.Outcome), req.Note)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.FlagFrom(*f))
}

// AuditLogs godoc
//
//	@Summary	Who did what, when
//	@Tags		Admin: Access
//	@Security	BearerAuth
//	@Produce	json
//	@Param		actor_id	query		string	false	"Filter by admin"
//	@Param		entity_type	query		string	false	"Filter by entity type"
//	@Param		entity_id	query		string	false	"Filter by one record, e.g. a reward id"
//	@Param		page		query		int		false	"Page, from 1"
//	@Param		page_size	query		int		false	"Items per page"
//	@Success	200			{object}	dto.Envelope{data=dto.Page{items=[]dto.AuditResponse}}
//	@Router		/admin/audit-logs [get]
func (h *Handlers) auditLogs(c *gin.Context) {
	p, page, size := pageParams(c)
	es, total, err := h.svc.Audit.List(c.Request.Context(), actor(c), port.AuditFilter{ActorID: c.Query("actor_id"), EntityType: c.Query("entity_type"), EntityID: c.Query("entity_id"), Page: p})
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, pageOf(mapSlice(es, dto.AuditFrom), total, page, size))
}

// GetSettings godoc
//
//	@Summary	Programme settings
//	@Tags		Admin: Settings
//	@Security	BearerAuth
//	@Produce	json
//	@Success	200	{object}	dto.Envelope{data=dto.SettingsResponse}
//	@Router		/admin/settings [get]
func (h *Handlers) getSettings(c *gin.Context) {
	s, err := h.svc.Settings.Get(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.SettingsFrom(s))
}

// UpdateSettings godoc
//
//	@Summary		Change programme settings (super admin)
//	@Description	The streaks switch, the coin's name and the support channels shown to users.
//	@Tags			Admin: Settings
//	@Security		BearerAuth
//	@Accept			json
//	@Produce		json
//	@Param			body	body		dto.SettingsRequest	true	"Settings"
//	@Success		200		{object}	dto.Envelope{data=dto.SettingsResponse}
//	@Router			/admin/settings [put]
func (h *Handlers) updateSettings(c *gin.Context) {
	var req dto.SettingsRequest
	if !bind(c, &req) {
		return
	}
	s, err := h.svc.Settings.Update(c.Request.Context(), actor(c), domain.Settings{
		StreaksEnabled: req.StreaksEnabled, CoinName: req.CoinName, SupportEmail: req.SupportEmail, SupportPhone: req.SupportPhone, SupportURL: req.SupportURL,
	})
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.SettingsFrom(s))
}

// rewardResponses renders rewards with their computed list status.
func (h *Handlers) rewardResponses(c *gin.Context, rs []domain.Reward) ([]dto.AdminRewardResponse, error) {
	statuses, err := h.svc.Catalog.Statuses(c.Request.Context(), rs...)
	if err != nil {
		return nil, err
	}
	out := make([]dto.AdminRewardResponse, len(rs))
	for i, r := range rs {
		out[i] = dto.AdminRewardFrom(r, statuses[r.ID])
	}
	return out, nil
}

// respondReward writes one reward with its computed list status, using the given writer (ok or created).
func (h *Handlers) respondReward(c *gin.Context, r domain.Reward, write func(*gin.Context, any)) {
	out, err := h.rewardResponses(c, []domain.Reward{r})
	if err != nil {
		fail(c, err)
		return
	}
	write(c, out[0])
}

// Notifications godoc
//
//	@Summary	Notification delivery tracker
//	@Description	Notifications newest first, each with its delivery attempts (channel, outcome, devices reached, error).
//	@Tags		Admin: Notifications
//	@Security	BearerAuth
//	@Produce	json
//	@Param		status		query		string	false	"pending, sent, failed or skipped"
//	@Param		page		query		int		false	"Page, from 1"
//	@Param		page_size	query		int		false	"Items per page"
//	@Success	200			{object}	dto.Envelope{data=dto.Page{items=[]dto.NotificationResponse}}
//	@Router		/admin/notifications [get]
func (h *Handlers) notifications(c *gin.Context) {
	p, page, size := pageParams(c)
	rows, total, err := h.svc.Notify.List(c.Request.Context(), actor(c), port.NotificationFilter{Status: domain.NotificationStatus(c.Query("status")), Page: p})
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, pageOf(mapSlice(rows, dto.NotificationFrom), total, page, size))
}
