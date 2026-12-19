package domain

// ContentKey names one block of CMS content the site can ask for.
type ContentKey string

const (
	ContentCampaign ContentKey = "campaign"
	ContentPartners ContentKey = "partners"
	ContentFAQs     ContentKey = "faqs"
)

// ContentCollection describes where a block lives in the CMS. Adding a block is one more entry in ContentCollections.
type ContentCollection struct {
	Key    ContentKey
	Path   string // Strapi API id: singular for a single type, plural for a collection
	Single bool
	Sort   string // optional Strapi sort expression
}

var ContentCollections = []ContentCollection{
	{Key: ContentCampaign, Path: "campaign", Single: true},
	{Key: ContentPartners, Path: "partner-contents", Sort: "sortOrder:asc"},
	{Key: ContentFAQs, Path: "faqs", Sort: "sortOrder:asc"},
}

func ContentCollectionByKey(key string) (ContentCollection, bool) {
	for _, c := range ContentCollections {
		if string(c.Key) == key {
			return c, true
		}
	}
	return ContentCollection{}, false
}
