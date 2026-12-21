package app

import (
	"context"
	"fmt"
	"log/slog"
	"path"
	"strings"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

const (
	uploadPrefix       = "admin-uploads"
	uploadCacheControl = "public, max-age=31536000, immutable" // object names are random, so a file never changes under its URL
)

// UploadService stores images an admin picks for partner logos and reward cards.
type UploadService struct {
	store port.MediaStore // nil when no bucket is configured
	repos port.Store
	clock port.Clock
	ids   port.IDGenerator
	audit *AuditService
}

// NewUploadService builds the service. A nil media store means uploads are not configured and answer 503.
func NewUploadService(media port.MediaStore, store port.Store, clock port.Clock, ids port.IDGenerator, audit *AuditService) *UploadService {
	return &UploadService{store: media, repos: store, clock: clock, ids: ids, audit: audit}
}

type UploadedImage struct {
	URL         string
	Name        string
	ContentType string
	Size        int
}

func (s *UploadService) UploadImage(ctx context.Context, a Actor, fileName string, data []byte) (*UploadedImage, error) {
	if err := a.Require(domain.PermManageCatalog); err != nil {
		return nil, err
	}
	if s.store == nil {
		return nil, domain.Unavailable("image upload not configured")
	}
	if err := domain.ValidateUploadName(fileName); err != nil {
		return nil, err
	}
	kind, err := domain.SniffImage(data)
	if err != nil {
		return nil, err
	}
	key := fmt.Sprintf("%s/%d/%s.%s", uploadPrefix, s.clock.Now().Year(), s.ids.NewID(), kind.Ext)
	url, err := s.store.Put(ctx, port.MediaObject{Key: key, ContentType: kind.ContentType, CacheControl: uploadCacheControl, Data: data})
	if err != nil {
		slog.ErrorContext(ctx, "upload: storing the image failed", "key", key, "error", err)
		return nil, domain.Unavailable("the image could not be stored, try again")
	}
	name := cleanFileName(fileName)
	err = s.repos.Atomic(ctx, func(r port.Repositories) error {
		return s.audit.Record(ctx, r, a, "media.upload", "media", path.Base(key), map[string]any{"key": key, "name": name, "content_type": kind.ContentType, "size": len(data), "url": url})
	})
	if err != nil {
		return nil, fmt.Errorf("audit upload %s: %w", key, err) // the stored file is orphaned but harmless
	}
	return &UploadedImage{URL: url, Name: name, ContentType: kind.ContentType, Size: len(data)}, nil
}

// cleanFileName keeps only the base name, so a client path never leaks into the response or the audit log.
func cleanFileName(name string) string {
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	if name == "." || name == "/" || name == "" {
		return "image"
	}
	if len(name) > 120 {
		name = name[len(name)-120:]
	}
	return name
}
