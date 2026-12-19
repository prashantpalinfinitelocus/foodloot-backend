package strapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const filesJSON = `[{"id":11,"documentId":"x","name":"dominos-scene.png","alternativeText":null,"caption":null,"width":393,"height":290,
 "formats":{"thumbnail":{"url":"/uploads/thumbnail_d.png"}},"ext":".png","mime":"image/png","size":51.05,"url":"/uploads/d.png"},
 {"id":12,"name":"menu.pdf","alternativeText":"Menu","ext":".pdf","mime":"application/pdf","size":9.5,"url":"https://cdn.example/menu.pdf"}]`

func TestFilesMapsLibrary(t *testing.T) {
	c := serve(t, 200, filesJSON, func(r *http.Request) {
		assert.Equal(t, "/api/upload/files", r.URL.Path)
		assert.Equal(t, "createdAt:desc", r.URL.Query().Get("sort"))
		assert.Equal(t, "Bearer tok", r.Header.Get("Authorization"))
	})
	got, err := c.Files(context.Background())
	require.NoError(t, err)
	require.Len(t, got, 2)

	assert.Equal(t, 11, got[0].ID)
	assert.Equal(t, "https://cms.example/strapi/uploads/d.png", got[0].URL)
	assert.Equal(t, "https://cms.example/strapi/uploads/thumbnail_d.png", got[0].ThumbnailURL)
	assert.Equal(t, 393, got[0].Width)
	assert.Empty(t, got[0].Alt)

	assert.Equal(t, "https://cdn.example/menu.pdf", got[1].URL, "absolute urls are kept")
	assert.Equal(t, "Menu", got[1].Alt)
	assert.Empty(t, got[1].ThumbnailURL)
}

func TestFilesFailsOnServerError(t *testing.T) {
	_, err := serve(t, 500, `boom`, nil).Files(context.Background())
	require.Error(t, err)
}

func TestFilesFailsOnBadBody(t *testing.T) {
	_, err := serve(t, 200, `{"data":[]}`, nil).Files(context.Background())
	require.Error(t, err)
}
