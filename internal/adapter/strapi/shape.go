package strapi

import "strings"

// Strapi bookkeeping the site has no use for.
var dropped = map[string]struct{}{
	"id": {}, "documentId": {}, "createdAt": {}, "updatedAt": {}, "publishedAt": {}, "locale": {},
}

// shape turns Strapi's response into what the site renders: bookkeeping fields removed and media objects reduced
// to {url, alt, width, height} with an absolute URL.
func (c *Client) shape(v any) any {
	switch t := v.(type) {
	case []any:
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = c.shape(item)
		}
		return out
	case map[string]any:
		if media, ok := c.media(t); ok {
			return media
		}
		out := make(map[string]any, len(t))
		for k, val := range t {
			if _, skip := dropped[k]; skip {
				continue
			}
			out[k] = c.shape(val)
		}
		return out
	}
	return v
}

// media recognises a Strapi upload (it has a url and a mime type).
func (c *Client) media(m map[string]any) (map[string]any, bool) {
	u, hasURL := m["url"].(string)
	_, hasMime := m["mime"].(string)
	if !hasURL || !hasMime {
		return nil, false
	}
	out := map[string]any{"url": c.absolute(u)}
	for _, k := range []string{"alternativeText", "width", "height"} {
		if val, ok := m[k]; ok && val != nil {
			name := k
			if k == "alternativeText" {
				name = "alt"
			}
			out[name] = val
		}
	}
	return out, true
}

func (c *Client) absolute(u string) string {
	if strings.HasPrefix(u, "/") && c.cfg.PublicURL != "" {
		return c.cfg.PublicURL + u
	}
	return u
}
