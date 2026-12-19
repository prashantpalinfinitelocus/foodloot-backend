// Package voucherfeed reads a QSR's voucher API link over HTTPS.
package voucherfeed

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
	"syscall"
	"time"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
)

const maxBody = 20 << 20

type Config struct {
	Timeout time.Duration
	// AllowPrivate lets the client reach loopback and private addresses. Only tests set it.
	AllowPrivate bool
}

// Client GETs the feed URL with the access key and returns the body. The URL is admin-supplied, so it must be HTTPS
// and may not point at a private network address.
type Client struct {
	http *http.Client
	cfg  Config
}

var _ port.VoucherFeedClient = (*Client)(nil)

func NewClient(cfg Config) *Client {
	if cfg.Timeout == 0 {
		cfg.Timeout = 30 * time.Second
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	if !cfg.AllowPrivate {
		dialer.Control = refusePrivate
	}
	return &Client{cfg: cfg, http: &http.Client{
		Timeout:   cfg.Timeout,
		Transport: &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: 10 * time.Second},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			return nil
		},
	}}
}

// refusePrivate runs after DNS resolution on every connection, so a hostname that resolves to an internal address,
// or a redirect to one, is refused too.
func refusePrivate(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
		return fmt.Errorf("feed address %s is not a public address", host)
	}
	return nil
}

func (c *Client) Fetch(ctx context.Context, rawURL, accessKey string) (port.FeedPayload, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" || (u.Scheme != "https" && !(c.cfg.AllowPrivate && u.Scheme == "http")) {
		return port.FeedPayload{}, errors.New("the feed URL must be an https address")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return port.FeedPayload{}, err
	}
	req.Header.Set("Authorization", "Bearer "+accessKey)
	req.Header.Set("X-Api-Key", accessKey)
	req.Header.Set("Accept", "application/json, text/csv;q=0.9")
	resp, err := c.http.Do(req)
	if err != nil {
		return port.FeedPayload{}, fmt.Errorf("feed request failed: %w", scrub(err, accessKey))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return port.FeedPayload{}, fmt.Errorf("feed answered HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return port.FeedPayload{}, fmt.Errorf("feed body could not be read: %w", scrub(err, accessKey))
	}
	if len(body) > maxBody {
		return port.FeedPayload{}, errors.New("feed response is larger than 20 MB")
	}
	return port.FeedPayload{Name: fileName(u, resp.Header.Get("Content-Type")), Data: body}, nil
}

// fileName picks the format: the Content-Type first, then the URL's extension, defaulting to JSON.
func fileName(u *url.URL, contentType string) string {
	mt, _, _ := mime.ParseMediaType(contentType)
	switch {
	case strings.Contains(mt, "csv"):
		return "feed.csv"
	case strings.Contains(mt, "json"):
		return "feed.json"
	case strings.Contains(mt, "spreadsheetml"):
		return "feed.xlsx"
	}
	if ext := strings.ToLower(path.Ext(u.Path)); ext == ".csv" || ext == ".xlsx" {
		return "feed" + ext
	}
	return "feed.json"
}

// scrub keeps the access key out of error text, which ends up in logs and the feed's last error.
func scrub(err error, secret string) error {
	if secret == "" {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), secret, "***"))
}
