package domain

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSniffImage(t *testing.T) {
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 20)...)
	jpg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, make([]byte, 20)...)
	webp := []byte("RIFF\x00\x00\x00\x00WEBPVP8 ")
	svg := []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><circle r="4"/></svg>`)
	tests := []struct {
		name string
		data []byte
		want string // content type, or "" when refused
	}{
		{"png", png, "image/png"},
		{"jpeg", jpg, "image/jpeg"},
		{"webp", webp, "image/webp"},
		{"svg", svg, "image/svg+xml"},
		{"svg with BOM", append([]byte("\xef\xbb\xbf"), svg...), "image/svg+xml"},
		{"svg script", []byte(`<svg><script>alert(1)</script></svg>`), ""},
		{"svg onload", []byte(`<svg onload="alert(1)"></svg>`), ""},
		{"svg onclick single quote", []byte(`<svg><rect onclick='x()'/></svg>`), ""},
		{"svg javascript url", []byte(`<svg><a href="javascript:alert(1)"/></svg>`), ""},
		{"svg foreignObject", []byte(`<svg><foreignObject/></svg>`), ""},
		{"html", []byte(`<html><body><svg></svg></body></html>`), ""},
		{"gif", []byte("GIF89a......"), ""},
		{"pdf", []byte("%PDF-1.4"), ""},
		{"exe renamed", []byte("MZ\x90\x00"), ""},
		{"empty", nil, ""},
		{"too big", append(png, bytes.Repeat([]byte{0}, MaxImageBytes)...), ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			k, err := SniffImage(tc.data)
			if tc.want == "" {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, k.ContentType)
		})
	}
}

func TestValidateImageURL(t *testing.T) {
	assert.NoError(t, ValidateImageURL("logo_url", ""))
	assert.NoError(t, ValidateImageURL("logo_url", "https://storage.googleapis.com/b/admin-uploads/2027/a.png"))
	for _, bad := range []string{"http://x.com/a.png", "javascript:alert(1)", "//x.com/a.png", "/local/a.png", "https://", "https://u:p@x.com/a.png", "data:image/png;base64,AAA",
		"https://x.com/" + strings.Repeat("a", 500)} {
		assert.Error(t, ValidateImageURL("logo_url", bad), bad)
	}
}
