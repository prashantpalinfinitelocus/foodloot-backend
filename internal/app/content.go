package app

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// contentFetchLimit bounds how many collections are read from the CMS at once.
const contentFetchLimit = 4

// ContentService serves CMS content to the site so the browser never talks to the CMS. Each collection is cached
// for a short time; when the CMS is down the last good copy is served instead of an error.
type ContentService struct {
	src   port.ContentSource
	clock port.Clock
	ttl   time.Duration

	mu    sync.Mutex
	cache map[domain.ContentKey]cachedContent
}

type cachedContent struct {
	value   any
	fetched time.Time
}

// Content is the result of a read: the blocks that could be served and the keys that could not.
type Content struct {
	Items       map[domain.ContentKey]any
	Unavailable []domain.ContentKey
}

// NewContentService builds the service. A nil source means no CMS is configured and every read answers 503.
func NewContentService(src port.ContentSource, clock port.Clock, ttl time.Duration) *ContentService {
	return &ContentService{src: src, clock: clock, ttl: ttl, cache: map[domain.ContentKey]cachedContent{}}
}

// All reads every registered collection.
func (s *ContentService) All(ctx context.Context) (Content, error) {
	if s.src == nil {
		return Content{}, domain.Unavailable("content is not configured")
	}
	cols := domain.ContentCollections
	values := make([]any, len(cols))
	errs := make([]error, len(cols))

	sem := make(chan struct{}, contentFetchLimit)
	var wg sync.WaitGroup
	for i, col := range cols {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			values[i], errs[i] = s.get(ctx, col)
		}()
	}
	wg.Wait()

	out := Content{Items: make(map[domain.ContentKey]any, len(cols))}
	for i, col := range cols {
		if errs[i] != nil {
			out.Unavailable = append(out.Unavailable, col.Key)
			continue
		}
		out.Items[col.Key] = values[i]
	}
	if len(out.Items) == 0 {
		return Content{}, domain.Unavailable("content is temporarily unavailable")
	}
	return out, nil
}

// One reads a single collection by its key.
func (s *ContentService) One(ctx context.Context, key string) (any, error) {
	col, ok := domain.ContentCollectionByKey(key)
	if !ok {
		return nil, domain.NotFound("content")
	}
	if s.src == nil {
		return nil, domain.Unavailable("content is not configured")
	}
	v, err := s.get(ctx, col)
	if err != nil {
		return nil, domain.Unavailable("content is temporarily unavailable")
	}
	return v, nil
}

func (s *ContentService) get(ctx context.Context, col domain.ContentCollection) (any, error) {
	now := s.clock.Now()
	s.mu.Lock()
	hit, ok := s.cache[col.Key]
	s.mu.Unlock()
	if ok && now.Sub(hit.fetched) < s.ttl {
		return hit.value, nil
	}

	v, err := s.src.Fetch(ctx, col)
	if err != nil {
		if ok {
			slog.WarnContext(ctx, "content: CMS read failed, serving the last copy", "key", col.Key, "error", err)
			return hit.value, nil
		}
		slog.ErrorContext(ctx, "content: CMS read failed", "key", col.Key, "error", err)
		return nil, err
	}
	s.mu.Lock()
	s.cache[col.Key] = cachedContent{value: v, fetched: now}
	s.mu.Unlock()
	return v, nil
}
