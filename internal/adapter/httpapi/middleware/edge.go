package middleware

import (
	"net"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

const clientKey = "client"

// EdgeConfig names the headers the load balancer sets (custom request headers on the backend service).
// They are trusted only when Enabled: without a load balancer that overwrites them, any caller could send them.
type EdgeConfig struct {
	Enabled                        bool
	GeoHeader, IPHeader, ASNHeader string
}

// Client is what we know about the caller. Fields from an untrusted edge stay at their zero value, and IP falls
// back to the transport address, so callers never need to branch on whether the edge is configured.
type Client struct {
	IP      string
	Geo     domain.Geo
	ASN     string
	Trusted bool // the edge headers were honoured for this request
}

// ClientOf returns the caller details set by EdgeHeaders, or a transport-only view when the middleware did not run.
func ClientOf(c *gin.Context) Client {
	if v, ok := c.Get(clientKey); ok {
		if cl, ok := v.(Client); ok {
			return cl
		}
	}
	return Client{IP: c.ClientIP()}
}

// ClientIP is the address to rate-limit and log: the edge's X-Client-IP when trusted and valid, else the transport IP.
func ClientIP(c *gin.Context) string { return ClientOf(c).IP }

// EdgeHeaders reads the load balancer's headers into the request. The load balancer replaces any copy a client sends,
// and we take the last value as a second guard in case one slips through ahead of the edge's own.
func EdgeHeaders(cfg EdgeConfig) gin.HandlerFunc {
	return func(c *gin.Context) {
		cl := Client{IP: c.ClientIP()}
		if cfg.Enabled {
			cl.Trusted = true
			if ip := parseIP(lastValue(c, cfg.IPHeader)); ip != "" {
				cl.IP = ip
			}
			cl.Geo = domain.ParseGeo(lastValue(c, cfg.GeoHeader))
			cl.ASN = cleanASN(lastValue(c, cfg.ASNHeader))
		}
		c.Set(clientKey, cl)
		// Every user resolves to a region group (an untrusted or unknown location falls back to the default), so
		// services can scope rewards from the context alone.
		c.Request = c.Request.WithContext(domain.WithRegionGroup(c.Request.Context(), domain.RegionGroupOf(cl.Geo.Region)))
		c.Next()
	}
}

func lastValue(c *gin.Context, header string) string {
	if header == "" {
		return ""
	}
	v := c.Request.Header.Values(header)
	if len(v) == 0 {
		return ""
	}
	return strings.TrimSpace(v[len(v)-1])
}

// parseIP returns the canonical form of a valid address, or "" so a malformed header never becomes a rate-limit key.
func parseIP(s string) string {
	if ip := net.ParseIP(s); ip != nil {
		return ip.String()
	}
	return ""
}

// cleanASN keeps digits only (the ASN is a number), capped, so the value is safe to log.
func cleanASN(s string) string {
	if len(s) > 10 {
		return ""
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return ""
		}
	}
	return s
}
