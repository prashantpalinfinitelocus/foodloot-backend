package pubsub

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"golang.org/x/oauth2/google"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
)

const (
	pubsubScope    = "https://www.googleapis.com/auth/pubsub"
	pubsubEndpoint = "https://pubsub.googleapis.com"
)

type PublisherConfig struct {
	ProjectID string
	Topic     string
	// Endpoint overrides the Pub/Sub API address. Empty means Google's; tests point it at a local server.
	Endpoint string
}

// Publisher puts notification IDs on a Pub/Sub topic over the REST API, using the service's own identity on Cloud Run.
type Publisher struct {
	cfg    PublisherConfig
	client *http.Client
}

var _ port.NotificationQueue = (*Publisher)(nil)

func NewPublisher(ctx context.Context, cfg PublisherConfig) (*Publisher, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	if cfg.Endpoint == "" {
		authed, err := google.DefaultClient(ctx, pubsubScope)
		if err != nil {
			return nil, fmt.Errorf("pub/sub credentials: %w", err)
		}
		authed.Timeout = client.Timeout
		client, cfg.Endpoint = authed, pubsubEndpoint
	}
	return &Publisher{cfg: cfg, client: client}, nil
}

func (p *Publisher) Publish(ctx context.Context, notificationID string) error {
	body, err := encodeNotification(notificationID)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(map[string]any{"messages": []map[string]any{{
		"data":       base64.StdEncoding.EncodeToString(body),
		"attributes": map[string]string{"type": "notification"},
	}}})
	if err != nil {
		return err
	}
	url := fmt.Sprintf("%s/v1/projects/%s/topics/%s:publish", p.cfg.Endpoint, p.cfg.ProjectID, p.cfg.Topic)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("publish: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("publish: pub/sub answered %d: %s", resp.StatusCode, detail)
	}
	return nil
}
