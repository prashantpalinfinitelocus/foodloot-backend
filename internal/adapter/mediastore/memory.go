package mediastore

import (
	"context"
	"strings"
	"sync"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
)

// Memory keeps uploads in a map; it backs tests and local runs that need no bucket.
type Memory struct {
	PublicBase string
	mu         sync.Mutex
	objects    map[string]port.MediaObject
}

func NewMemory(publicBase string) *Memory {
	return &Memory{PublicBase: strings.TrimRight(publicBase, "/"), objects: map[string]port.MediaObject{}}
}

func (m *Memory) Put(_ context.Context, o port.MediaObject) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.objects[o.Key] = o
	return m.PublicBase + "/" + o.Key, nil
}

// Get returns a stored object, for assertions.
func (m *Memory) Get(key string) (port.MediaObject, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.objects[key]
	return o, ok
}

func (m *Memory) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.objects)
}
