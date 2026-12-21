package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/httpapi/dto"
)

// DeleteReward godoc
//
//	@Summary		Delete a reward with its coupon batches, coupons and claims
//	@Description	Refused with 409 while any coupon of the reward is claimed by a user, or a voucher feed delivers to it. force=true removes the claims too, but only when the server runs with ALLOW_FORCE_DELETE=true (test environments); otherwise 403.
//	@Tags			Admin: Catalogue
//	@Security		BearerAuth
//	@Produce		json
//	@Param			id		path		string	true	"Reward ID"
//	@Param			force	query		bool	false	"Also delete claims by users (test environments only)"
//	@Success		200		{object}	dto.Envelope{data=dto.DeleteResponse}
//	@Failure		403		{object}	dto.Envelope
//	@Failure		409		{object}	dto.Envelope
//	@Router			/admin/rewards/{id}/delete [post]
func (h *Handlers) deleteReward(c *gin.Context) {
	res, err := h.svc.Catalog.DeleteReward(c.Request.Context(), actor(c), c.Param("id"), c.Query("force") == "true")
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.DeleteFrom(*res))
}

// DeletePartner godoc
//
//	@Summary		Delete a partner that has no rewards
//	@Description	409 while the partner still has rewards or a voucher feed.
//	@Tags			Admin: Catalogue
//	@Security		BearerAuth
//	@Produce		json
//	@Param			id	path		string	true	"Partner ID"
//	@Success		200	{object}	dto.Envelope{data=dto.DeleteResponse}
//	@Failure		409	{object}	dto.Envelope
//	@Router			/admin/partners/{id}/delete [post]
func (h *Handlers) deletePartner(c *gin.Context) {
	res, err := h.svc.Catalog.DeletePartner(c.Request.Context(), actor(c), c.Param("id"))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.DeleteFrom(*res))
}

// DeleteBatch godoc
//
//	@Summary		Delete a staged or cancelled coupon batch
//	@Description	409 for a published batch.
//	@Tags			Admin: Coupons
//	@Security		BearerAuth
//	@Produce		json
//	@Param			id	path		string	true	"Batch ID"
//	@Success		200	{object}	dto.Envelope{data=dto.DeleteResponse}
//	@Failure		409	{object}	dto.Envelope
//	@Router			/admin/coupon-batches/{id}/delete [post]
func (h *Handlers) deleteBatch(c *gin.Context) {
	res, err := h.svc.Coupons.DeleteBatch(c.Request.Context(), actor(c), c.Param("id"))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.DeleteFrom(*res))
}
