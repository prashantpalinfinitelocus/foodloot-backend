// Package pubsub carries notification IDs from the API to the worker over Google Cloud Pub/Sub. It owns the wire format:
// the publisher writes it and the push handler reads it, so the two cannot drift apart.
package pubsub

import (
	"encoding/json"
	"errors"
	"fmt"
)

// notificationMessage is the body of every message on the notifications topic.
type notificationMessage struct {
	NotificationID string `json:"notification_id"`
}

func encodeNotification(id string) ([]byte, error) {
	return json.Marshal(notificationMessage{NotificationID: id})
}

func decodeNotification(data []byte) (string, error) {
	var m notificationMessage
	if err := json.Unmarshal(data, &m); err != nil {
		return "", fmt.Errorf("message body is not JSON: %w", err)
	}
	if m.NotificationID == "" {
		return "", errors.New("message has no notification_id")
	}
	return m.NotificationID, nil
}
