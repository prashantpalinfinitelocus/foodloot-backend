package domain

// MediaAsset is one file in the CMS media library, as the site needs it.
type MediaAsset struct {
	ID           int     `json:"id"`
	Name         string  `json:"name"`
	URL          string  `json:"url"`
	ThumbnailURL string  `json:"thumbnailUrl,omitempty"`
	Alt          string  `json:"alt,omitempty"`
	Caption      string  `json:"caption,omitempty"`
	Mime         string  `json:"mime"`
	Ext          string  `json:"ext"`
	SizeKB       float64 `json:"sizeKb"`
	Width        int     `json:"width,omitempty"`
	Height       int     `json:"height,omitempty"`
}
