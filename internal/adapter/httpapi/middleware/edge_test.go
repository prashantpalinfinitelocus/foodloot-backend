package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

func edgeCall(cfg EdgeConfig, headers http.Header) Client {
	gin.SetMode(gin.TestMode)
	var got Client
	r := gin.New()
	r.Use(EdgeHeaders(cfg))
	r.GET("/", func(c *gin.Context) { got = ClientOf(c) })
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "10.0.0.9:1234"
	for k, vs := range headers {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	r.ServeHTTP(httptest.NewRecorder(), req)
	return got
}

var on = EdgeConfig{Enabled: true, GeoHeader: "X-Client-Geo", IPHeader: "X-Client-IP", ASNHeader: "X-Client-ASN"}

func TestEdgeHeadersReadWhenEnabled(t *testing.T) {
	cl := edgeCall(on, http.Header{"X-Client-Geo": {"INAP,Guntur"}, "X-Client-Ip": {"203.0.113.7"}, "X-Client-Asn": {"55836"}})
	if cl.IP != "203.0.113.7" || cl.Geo.Region != "INAP" || cl.Geo.City != "Guntur" || cl.ASN != "55836" || !cl.Trusted {
		t.Fatalf("got %+v", cl)
	}
}

func TestEdgeHeadersIgnoredWhenDisabled(t *testing.T) {
	off := on
	off.Enabled = false
	cl := edgeCall(off, http.Header{"X-Client-Geo": {"INAP,Guntur"}, "X-Client-Ip": {"203.0.113.7"}})
	if cl.Geo.Region != domain.RegionUnknown || cl.IP != "10.0.0.9" || cl.Trusted {
		t.Fatalf("spoofable headers must be ignored without an edge, got %+v", cl)
	}
}

func TestEdgeHeadersTakeLastValueAndRejectJunk(t *testing.T) {
	cl := edgeCall(on, http.Header{"X-Client-Geo": {"INAP,Fake", "INMH,Mumbai"}, "X-Client-Ip": {"not-an-ip"}, "X-Client-Asn": {"12; DROP"}})
	if cl.Geo.Region != "INMH" {
		t.Errorf("want the edge's (last) geo value, got %+v", cl.Geo)
	}
	if cl.IP != "10.0.0.9" {
		t.Errorf("a malformed IP header must fall back to the transport address, got %q", cl.IP)
	}
	if cl.ASN != "" {
		t.Errorf("a non-numeric ASN must be dropped, got %q", cl.ASN)
	}
}

func TestMissingHeadersMeanUnknownLocation(t *testing.T) {
	cl := edgeCall(on, nil)
	if cl.Geo.Region != domain.RegionUnknown || cl.IP != "10.0.0.9" {
		t.Fatalf("got %+v", cl)
	}
}
