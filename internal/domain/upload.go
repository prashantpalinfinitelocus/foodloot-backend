package domain

import (
	"bytes"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

// MaxImageBytes is the largest admin image upload.
const MaxImageBytes = 5 << 20

// MaxImageURLLength matches the logo_url / image_url columns.
const MaxImageURLLength = 500

// ImageKind is one accepted upload format. Adding a format means adding one entry to imageKinds.
type ImageKind struct {
	ContentType string
	Ext         string
	// Matches checks the real bytes, never the file name or the client's declared type.
	Matches func(data []byte) bool
	// Safe optionally vets the content; a non-empty return is the reason it was refused.
	Safe func(data []byte) string
}

var imageKinds = []ImageKind{
	{ContentType: "image/png", Ext: "png", Matches: func(d []byte) bool { return bytes.HasPrefix(d, []byte("\x89PNG\r\n\x1a\n")) }},
	{ContentType: "image/jpeg", Ext: "jpg", Matches: func(d []byte) bool { return bytes.HasPrefix(d, []byte{0xFF, 0xD8, 0xFF}) }},
	{ContentType: "image/webp", Ext: "webp", Matches: func(d []byte) bool {
		return len(d) >= 12 && bytes.Equal(d[:4], []byte("RIFF")) && bytes.Equal(d[8:12], []byte("WEBP"))
	}},
	{ContentType: "image/svg+xml", Ext: "svg", Matches: looksLikeSVG, Safe: unsafeSVG},
}

// SniffImage identifies an upload from its bytes. It refuses anything that is not PNG, JPG, WebP or a clean SVG.
func SniffImage(data []byte) (ImageKind, error) {
	if len(data) == 0 {
		return ImageKind{}, Validation(CodeInvalidInput, "the file is empty")
	}
	if len(data) > MaxImageBytes {
		return ImageKind{}, Validation(CodeInvalidInput, "the image is larger than 5 MB")
	}
	for _, k := range imageKinds {
		if !k.Matches(data) {
			continue
		}
		if k.Safe != nil {
			if reason := k.Safe(data); reason != "" {
				return ImageKind{}, Validation(CodeInvalidInput, reason)
			}
		}
		return k, nil
	}
	return ImageKind{}, Validation(CodeInvalidInput, "only PNG, JPG, WebP or SVG images are accepted")
}

func looksLikeSVG(data []byte) bool {
	if !utf8.Valid(data) {
		return false
	}
	head := strings.ToLower(string(data[:min(len(data), 4096)]))
	head = strings.TrimPrefix(head, "\xef\xbb\xbf")
	return strings.Contains(head, "<svg") && !strings.Contains(head, "<html")
}

var svgEventHandler = regexp.MustCompile(`(?i)[\s"'/]on[a-z]+\s*=`)

// unsafeSVG refuses SVG that can run code in the browser when opened directly.
func unsafeSVG(data []byte) string {
	s := strings.ToLower(string(data))
	switch {
	case strings.Contains(s, "<script"):
		return "SVG images must not contain scripts"
	case svgEventHandler.MatchString(s):
		return "SVG images must not contain event handlers (onload, onclick, ...)"
	case strings.Contains(s, "javascript:"), strings.Contains(s, "<foreignobject"), strings.Contains(s, "<iframe"), strings.Contains(s, "<!entity"):
		return "SVG images must not contain scripts, embedded pages or entities"
	}
	return ""
}

// ValidateImageURL accepts an empty value (no image) or an absolute https URL of at most 500 characters.
func ValidateImageURL(field, raw string) error {
	if raw == "" {
		return nil
	}
	if len(raw) > MaxImageURLLength {
		return Validation(CodeInvalidInput, field+" must be at most 500 characters")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return Validation(CodeInvalidInput, field+" must be an https link or an uploaded image URL")
	}
	return nil
}

// blockedInnerExtensions are executable or script types. A file name carrying one before its last extension
// (shell.php.jpg) is refused even though the server never uses the name to store or serve the file.
var blockedInnerExtensions = map[string]bool{
	"php": true, "php3": true, "php4": true, "php5": true, "php7": true, "phtml": true, "phar": true, "asp": true, "aspx": true, "ashx": true,
	"jsp": true, "jspx": true, "cgi": true, "pl": true, "py": true, "rb": true, "sh": true, "bash": true, "exe": true, "dll": true, "bat": true,
	"cmd": true, "com": true, "msi": true, "jar": true, "js": true, "mjs": true, "html": true, "htm": true, "shtml": true, "xhtml": true, "svgz": true,
}

// ValidateUploadName refuses double extensions with a dangerous part, control characters, path separators and absurd lengths.
func ValidateUploadName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 200 {
		return Validation(CodeInvalidInput, "the file name is missing or too long")
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f || r == '/' || r == '\\' || r == 0 {
			return Validation(CodeInvalidInput, "the file name has a character that is not allowed")
		}
	}
	parts := strings.Split(strings.ToLower(name), ".")
	for _, inner := range parts[1:max(1, len(parts)-1)] {
		if blockedInnerExtensions[inner] {
			return Validation(CodeInvalidInput, "files with a double extension are not accepted")
		}
	}
	if len(parts) > 1 && blockedInnerExtensions[parts[len(parts)-1]] {
		return Validation(CodeInvalidInput, "this file type is not accepted")
	}
	return nil
}
