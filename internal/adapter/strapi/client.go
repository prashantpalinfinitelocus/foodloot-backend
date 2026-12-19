// Package strapi reads published content from the Strapi CMS and shapes it for the site.
package strapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

const (
	pageSize     = "100"
	maxBodyBytes = 4 << 20
)

type Config struct {
	BaseURL   string // where the backend reaches Strapi, e.g. http://cms:1337
	Token     string // optional API token; empty when public read is open
	PublicURL string // prefix for relative media paths, e.g. https://host/strapi; empty keeps them relative
	Timeout   time.Duration
}

type Client struct {
	cfg  Config
	http *http.Client
}

var _ port.ContentSource = (*Client)(nil)

func NewClient(cfg Config) *Client {
	if cfg.Timeout == 0 {
		cfg.Timeout = 5 * time.Second
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	cfg.PublicURL = strings.TrimRight(cfg.PublicURL, "/")
	return &Client{cfg: cfg, http: &http.Client{Timeout: cfg.Timeout}}
}

// Fetch returns the published content of one collection: a map for a single type, a slice of maps otherwise.
func (c *Client) Fetch(ctx context.Context, col domain.ContentCollection) (any, error) {
	q := url.Values{"populate": {"*"}}
	if !col.Single {
		q.Set("pagination[pageSize]", pageSize)
	}
	if col.Sort != "" {
		q.Set("sort", col.Sort)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.BaseURL+"/api/"+col.Path+"?"+q.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("strapi %s: build request: %w", col.Path, err)
	}
	req.Header.Set("Accept", "application/json")
	if c.cfg.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.Token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("strapi %s: %w", col.Path, err)
	}
	defer resp.Body.Close()

	// A single type with nothing published yet is a 404 in Strapi: that is "no content", not a failure.
	if resp.StatusCode == http.StatusNotFound && col.Single {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("strapi %s: unexpected status %d", col.Path, resp.StatusCode)
	}
	var body struct {
		Data any `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBodyBytes)).Decode(&body); err != nil {
		return nil, fmt.Errorf("strapi %s: decode: %w", col.Path, err)
	}
	return c.shape(body.Data), nil
}
