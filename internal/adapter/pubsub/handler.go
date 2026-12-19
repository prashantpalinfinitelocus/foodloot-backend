package pubsub

import (
	"context"
	"encoding/json"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
	"io"
	"log/slog"
	"net/http"
)

// Processor is what the worker needs from the notification use case.
type Processor interface {
	Process(ctx context.Context, notificationID string) error
}

// pushEnvelope is what a Pub/Sub push subscription POSTs to the worker.
type pushEnvelope struct {
	Message struct {
		Data      []byte `json:"data"` // base64 in JSON, decoded by encoding/json
		MessageID string `json:"messageId"`
	} `json:"message"`
	Subscription string `json:"subscription"`
}

// PushHandler serves the push endpoint. A 2xx acknowledges the message; anything else makes Pub/Sub redeliver it, and
// after the subscription's attempt limit it moves to the dead-letter topic.
func PushHandler(p Processor) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			http.Error(w, "unreadable body", http.StatusBadRequest)
			return
		}
		var env pushEnvelope
		if err := json.Unmarshal(raw, &env); err != nil {
			slog.WarnContext(r.Context(), "push: not a Pub/Sub envelope", "error", err)
			w.WriteHeader(http.StatusNoContent) // retrying a malformed message can never fix it
			return
		}
		id, err := decodeNotification(env.Message.Data)
		if err != nil {
			slog.WarnContext(r.Context(), "push: unusable message", "message", domain.LogSafe(env.Message.MessageID), "error", domain.LogSafe(err.Error()))
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if err := p.Process(r.Context(), id); err != nil {
			slog.ErrorContext(r.Context(), "push: notification not processed, will be redelivered", "notification", domain.LogSafe(id), "error", domain.LogSafe(err.Error()))
			http.Error(w, "try again", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
