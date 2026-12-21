package httpapi

import (
	"github.com/gin-gonic/gin"
)

// contentCacheControl lets the CDN and browsers reuse a response for a minute, matching the service cache.
const contentCacheControl = "no-store, no-cache, must-revalidate, max-age=0" // the API service caches content itself; browsers and proxies must not keep a copy

// Content godoc
//
//	@Summary		All CMS content
//	@Description	Campaign copy, partner content and FAQs from the CMS in one call. The site reads this instead of the CMS. A block that cannot be loaded is listed in "unavailable" and left out.
//	@Tags			Public
//	@Produce		json
//	@Success		200	{object}	dto.Envelope
//	@Failure		503	{object}	dto.Envelope
//	@Router			/content [get]
func (h *Handlers) content(c *gin.Context) {
	res, err := h.svc.Content.All(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	data := make(map[string]any, len(res.Items)+1)
	for k, v := range res.Items {
		data[string(k)] = v
	}
	if len(res.Unavailable) > 0 {
		data["unavailable"] = res.Unavailable
	}
	c.Header("Cache-Control", contentCacheControl)
	ok(c, data)
}

// ContentOne godoc
//
//	@Summary		One CMS content block
//	@Tags			Public
//	@Produce		json
//	@Param			key	path		string	true	"Content block"	Enums(campaign, partners, faqs)
//	@Success		200	{object}	dto.Envelope
//	@Failure		404	{object}	dto.Envelope
//	@Failure		503	{object}	dto.Envelope
//	@Router			/content/{key} [get]
func (h *Handlers) contentOne(c *gin.Context) {
	v, err := h.svc.Content.One(c.Request.Context(), c.Param("key"))
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Cache-Control", contentCacheControl)
	ok(c, v)
}
