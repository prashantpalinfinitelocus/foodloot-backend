package strapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

const partnersJSON = `{"data":[{"id":1,"documentId":"abc","slug":"dominos","name":"Domino's","sortOrder":1,"createdAt":"x",
 "logo":{"id":9,"url":"/uploads/logo.png","mime":"image/png","alternativeText":"logo","width":64,"height":64,"hash":"h"},"scene":null}],"meta":{}}`

func serve(t *testing.T, status int, body string, check func(*http.Request)) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if check != nil {
			check(r)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return NewClient(Config{BaseURL: srv.URL, Token: "tok", PublicURL: "https://cms.example/strapi"})
}

func TestFetchShapesCollection(t *testing.T) {
	c := serve(t, 200, partnersJSON, func(r *http.Request) {
		assert.Equal(t, "/api/partner-contents", r.URL.Path)
		assert.Equal(t, "*", r.URL.Query().Get("populate"))
		assert.Equal(t, "sortOrder:asc", r.URL.Query().Get("sort"))
		assert.Equal(t, "Bearer tok", r.Header.Get("Authorization"))
	})
	got, err := c.Fetch(context.Background(), domain.ContentCollections[1])
	require.NoError(t, err)

	items := got.([]any)
	require.Len(t, items, 1)
	p := items[0].(map[string]any)
	assert.Equal(t, "dominos", p["slug"])
	assert.NotContains(t, p, "id")
	assert.NotContains(t, p, "documentId")
	assert.NotContains(t, p, "createdAt")
	assert.Equal(t, map[string]any{"url": "https://cms.example/strapi/uploads/logo.png", "alt": "logo", "width": float64(64), "height": float64(64)}, p["logo"])
	assert.Nil(t, p["scene"])
}

func TestFetchSingleTypeWithoutContentIsNil(t *testing.T) {
	c := serve(t, 404, `{"error":{"status":404}}`, nil)
	got, err := c.Fetch(context.Background(), domain.ContentCollections[0])
	require.NoError(t, err)
	assert.Nil(t, got)
}

func TestFetchFailsOnServerError(t *testing.T) {
	c := serve(t, 500, `boom`, nil)
	_, err := c.Fetch(context.Background(), domain.ContentCollections[2])
	assert.Error(t, err)
}
