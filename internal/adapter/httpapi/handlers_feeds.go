package httpapi

import (
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/httpapi/dto"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app"
)

// CreateFeed godoc
//
//	@Summary		Register a QSR API link for vouchers
//	@Description	A feed URL plus access key, checked every hour for new vouchers (PRD section 14). New codes are checked like a file's and the good ones go live at once;
//	@Description	codes already delivered are skipped, so repeat checks add nothing. The key is stored encrypted and is never returned. The URL must be https.
//	@Tags			Admin: Voucher feeds
//	@Security		BearerAuth
//	@Accept			json
//	@Produce		json
//	@Param			body	body		dto.FeedRequest	true	"Feed"
//	@Success		201		{object}	dto.Envelope{data=dto.FeedResponse}
//	@Router			/admin/voucher-feeds [post]
func (h *Handlers) createFeed(c *gin.Context) {
	var req dto.FeedRequest
	if !bind(c, &req) {
		return
	}
	f, err := h.svc.Feeds.Register(c.Request.Context(), actor(c), app.FeedInput{
		PartnerID: req.PartnerID, RewardID: req.RewardID, Name: req.Name, URL: req.URL, AccessKey: req.AccessKey,
	})
	if err != nil {
		fail(c, err)
		return
	}
	created(c, dto.FeedFrom(*f, time.Now()))
}

// ListFeeds godoc
//
//	@Summary		QSR API links with when each last synced
//	@Tags			Admin: Voucher feeds
//	@Security		BearerAuth
//	@Produce		json
//	@Success		200	{object}	dto.Envelope{data=[]dto.FeedResponse}
//	@Router			/admin/voucher-feeds [get]
func (h *Handlers) listFeeds(c *gin.Context) {
	fs, err := h.svc.Feeds.List(c.Request.Context(), actor(c))
	if err != nil {
		fail(c, err)
		return
	}
	now := time.Now()
	ok(c, mapSlice(fs, func(f domain.VoucherFeed) dto.FeedResponse { return dto.FeedFrom(f, now) }))
}

// DeleteFeed godoc
//
//	@Summary	Remove a QSR API link (vouchers it already delivered stay live)
//	@Tags		Admin: Voucher feeds
//	@Security	BearerAuth
//	@Produce	json
//	@Param		id	path		string	true	"Feed ID"
//	@Success	200	{object}	dto.Envelope
//	@Router		/admin/voucher-feeds/{id}/delete [post]
func (h *Handlers) deleteFeed(c *gin.Context) {
	if err := h.svc.Feeds.Delete(c.Request.Context(), actor(c), c.Param("id")); err != nil {
		fail(c, err)
		return
	}
	message(c, "feed removed")
}

// SyncFeed godoc
//
//	@Summary		Check a QSR API link now instead of waiting for the hourly job
//	@Description	Returns the feed with its new last_synced_at, or last_error if the check failed.
//	@Tags			Admin: Voucher feeds
//	@Security		BearerAuth
//	@Produce		json
//	@Param			id	path		string	true	"Feed ID"
//	@Success		200	{object}	dto.Envelope{data=dto.FeedResponse}
//	@Router			/admin/voucher-feeds/{id}/sync [post]
func (h *Handlers) syncFeed(c *gin.Context) {
	f, err := h.svc.Feeds.SyncNow(c.Request.Context(), actor(c), c.Param("id"))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.FeedFrom(*f, time.Now()))
}
