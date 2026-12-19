package httpapi

import (
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/httpapi/dto"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// multipart framing adds a little to the 5 MB file itself.
const maxImageRequest = domain.MaxImageBytes + 512<<10

// UploadImage godoc
//
//	@Summary		Upload an image for a partner logo or reward card
//	@Description	Multipart field "file": PNG, JPG, WebP or SVG up to 5 MB. The real content type is checked from the bytes, not the file name; SVG with scripts or event handlers is refused.
//	@Description	Returns the public URL to paste into a partner's logo_url or a reward's image_url. Answers 503 when no media bucket is configured (MEDIA_BUCKET).
//	@Tags			Admin: Catalogue
//	@Security		BearerAuth
//	@Accept			multipart/form-data
//	@Produce		json
//	@Param			file	formData	file	true	"PNG, JPG, WebP or SVG, up to 5 MB"
//	@Success		201		{object}	dto.Envelope{data=dto.UploadResponse}
//	@Failure		400		{object}	dto.Envelope
//	@Failure		503		{object}	dto.Envelope
//	@Router			/admin/uploads [post]
func (h *Handlers) uploadImage(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxImageRequest)
	file, err := c.FormFile("file")
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			fail(c, domain.Validation(domain.CodeInvalidInput, "the image is larger than 5 MB"))
			return
		}
		fail(c, domain.Validation(domain.CodeInvalidInput, "send the image in a multipart form field named file"))
		return
	}
	f, err := file.Open()
	if err != nil {
		fail(c, domain.Validation(domain.CodeInvalidInput, "the file could not be read"))
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, domain.MaxImageBytes+1))
	if err != nil {
		fail(c, domain.Validation(domain.CodeInvalidInput, "the file could not be read"))
		return
	}
	img, err := h.svc.Uploads.UploadImage(c.Request.Context(), actor(c), file.Filename, data)
	if err != nil {
		fail(c, err)
		return
	}
	created(c, dto.UploadFrom(*img))
}
