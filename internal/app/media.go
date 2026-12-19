package app

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// MediaService serves the CMS media library through the backend. The list is cached for a short time and the last
// good copy is served when the CMS is down.
type MediaService struct {
	src   port.MediaSource
	clock port.Clock
	ttl   time.Duration

	mu      sync.Mutex
	cached  []domain.MediaAsset
	fetched time.Time
	have    bool
}

// NewMediaService builds the service. A nil source means no CMS is configured and reads answer 503.
func NewMediaService(src port.MediaSource, clock port.Clock, ttl time.Duration) *MediaService {
	return &MediaService{src: src, clock: clock, ttl: ttl}
}

func (s *MediaService) List(ctx context.Context) ([]domain.MediaAsset, error) {
	if s.src == nil {
		return nil, domain.Unavailable("media is not configured")
	}
	now := s.clock.Now()
	s.mu.Lock()
	cached, fetched, have := s.cached, s.fetched, s.have
	s.mu.Unlock()
	if have && now.Sub(fetched) < s.ttl {
		return cached, nil
	}

	files, err := s.src.Files(ctx)
	if err != nil {
		if have {
			slog.WarnContext(ctx, "media: CMS read failed, serving the last copy", "error", err)
			return cached, nil
		}
		slog.ErrorContext(ctx, "media: CMS read failed", "error", err)
		return nil, domain.Unavailable("media is temporarily unavailable")
	}
	s.mu.Lock()
	s.cached, s.fetched, s.have = files, now, true
	s.mu.Unlock()
	return files, nil
}
