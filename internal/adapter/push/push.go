// Package push delivers web push notifications. Firebase can slot in behind port.PushSender without touching callers.
package push

import (
	"context"
	"log/slog"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// LogSender records what would be sent. It is the default until Firebase credentials are provided.
type LogSender struct{}

var _ port.PushSender = LogSender{}

func (LogSender) Send(ctx context.Context, d domain.Device, m port.PushMessage) error {
	slog.InfoContext(ctx, "push (log sender, not delivered)", "device", d.ID, "title", m.Title, "body", m.Body)
	return nil
}
