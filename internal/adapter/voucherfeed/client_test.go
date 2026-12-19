package voucherfeed

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFetchSendsKeyAndPicksFormat(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer k-1", r.Header.Get("Authorization"))
		assert.Equal(t, "k-1", r.Header.Get("X-Api-Key"))
		if r.URL.Path == "/csv" {
			w.Header().Set("Content-Type", "text/csv; charset=utf-8")
			_, _ = w.Write([]byte("code,expiry\nA,B\n"))
			return
		}
		if r.URL.Path == "/down" {
			http.Error(w, "nope", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	c := NewClient(Config{AllowPrivate: true})

	p, err := c.Fetch(context.Background(), srv.URL+"/csv", "k-1")
	require.NoError(t, err)
	assert.Equal(t, "feed.csv", p.Name)
	p, err = c.Fetch(context.Background(), srv.URL+"/json", "k-1")
	require.NoError(t, err)
	assert.Equal(t, "feed.json", p.Name)
	_, err = c.Fetch(context.Background(), srv.URL+"/down", "k-1")
	assert.ErrorContains(t, err, "502")
}

func TestFetchRefusesPlainHTTPAndPrivateAddresses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("[]")) }))
	defer srv.Close()
	strict := NewClient(Config{})
	_, err := strict.Fetch(context.Background(), srv.URL, "k")
	assert.Error(t, err, "http is refused")
	_, err = strict.Fetch(context.Background(), "https://127.0.0.1:1/x", "k")
	assert.ErrorContains(t, err, "not a public address")
}
