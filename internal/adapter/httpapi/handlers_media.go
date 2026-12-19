package httpapi

import "github.com/gin-gonic/gin"

// Media godoc
//
//	@Summary		CMS media assets
//	@Description	Every file in the CMS media library (images and other uploads) with absolute URLs, newest first. The site reads this instead of the CMS.
//	@Tags			Public
//	@Produce		json
//	@Success		200	{object}	dto.Envelope
//	@Failure		503	{object}	dto.Envelope
//	@Router			/media [get]
func (h *Handlers) media(c *gin.Context) {
	files, err := h.svc.Media.List(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Cache-Control", contentCacheControl)
	ok(c, files)
}
