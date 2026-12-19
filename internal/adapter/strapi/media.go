package strapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

var _ port.MediaSource = (*Client)(nil)

type uploadFile struct {
	ID              int     `json:"id"`
	Name            string  `json:"name"`
	AlternativeText *string `json:"alternativeText"`
	Caption         *string `json:"caption"`
	Width           int     `json:"width"`
	Height          int     `json:"height"`
	Ext             string  `json:"ext"`
	Mime            string  `json:"mime"`
	Size            float64 `json:"size"`
	URL             string  `json:"url"`
	Formats         map[string]struct {
		URL string `json:"url"`
	} `json:"formats"`
}

// Files lists the CMS media library, newest first. Strapi answers this endpoint with a bare array.
func (c *Client) Files(ctx context.Context) ([]domain.MediaAsset, error) {
	q := url.Values{"sort": {"createdAt:desc"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.BaseURL+"/api/upload/files?"+q.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("strapi media: build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if c.cfg.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.Token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("strapi media: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("strapi media: unexpected status %d", resp.StatusCode)
	}
	var files []uploadFile
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBodyBytes)).Decode(&files); err != nil {
		return nil, fmt.Errorf("strapi media: decode: %w", err)
	}
	out := make([]domain.MediaAsset, 0, len(files))
	for _, f := range files {
		a := domain.MediaAsset{
			ID: f.ID, Name: f.Name, URL: c.absolute(f.URL), Mime: f.Mime, Ext: f.Ext,
			SizeKB: f.Size, Width: f.Width, Height: f.Height,
		}
		if f.AlternativeText != nil {
			a.Alt = *f.AlternativeText
		}
		if f.Caption != nil {
			a.Caption = *f.Caption
		}
		if t, ok := f.Formats["thumbnail"]; ok {
			a.ThumbnailURL = c.absolute(t.URL)
		}
		out = append(out, a)
	}
	return out, nil
}
