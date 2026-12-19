package push

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

const (
	fcmScope    = "https://www.googleapis.com/auth/firebase.messaging"
	fcmEndpoint = "https://fcm.googleapis.com"
)

// screenPaths is where each notification's "screen" opens on the website.
var screenPaths = map[string]string{
	"home": "/", "code": "/enter-code", "wallet": "/wallet", "rewards": "/rewards", "wins": "/my-wins", "loot": "/loot",
}

// FCMSender delivers web push through Firebase Cloud Messaging (HTTP v1, service-account auth). A token FCM says no
// longer exists comes back as port.ErrDeviceGone so the caller can forget it.
type FCMSender struct {
	project  string
	endpoint string
	siteURL  string
	client   *http.Client
}

var _ port.PushSender = (*FCMSender)(nil)

// NewFCMSender reads the service-account JSON (the Firebase project's key file). siteURL is the public site push links
// open on, for example https://foodloot.coke2home.com.
func NewFCMSender(ctx context.Context, serviceAccountJSON []byte, siteURL string) (*FCMSender, error) {
	creds, err := google.CredentialsFromJSON(ctx, serviceAccountJSON, fcmScope)
	if err != nil {
		return nil, fmt.Errorf("fcm: read service account: %w", err)
	}
	if creds.ProjectID == "" {
		return nil, errors.New("fcm: the service account has no project_id")
	}
	client := oauth2.NewClient(ctx, creds.TokenSource)
	client.Timeout = 10 * time.Second
	return &FCMSender{project: creds.ProjectID, endpoint: fcmEndpoint, siteURL: strings.TrimRight(siteURL, "/"), client: client}, nil
}

type fcmMessage struct {
	Message struct {
		Token        string            `json:"token"`
		Notification map[string]string `json:"notification"`
		Data         map[string]string `json:"data,omitempty"`
		Webpush      map[string]any    `json:"webpush"`
	} `json:"message"`
}

func (s *FCMSender) Send(ctx context.Context, d domain.Device, m port.PushMessage) error {
	var body fcmMessage
	body.Message.Token = d.Token
	body.Message.Notification = map[string]string{"title": m.Title, "body": m.Body}
	body.Message.Data = m.Data
	body.Message.Webpush = map[string]any{"fcm_options": map[string]string{"link": s.link(m.Data)}}
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/v1/projects/%s/messages:send", s.endpoint, s.project), bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("fcm: send: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 == 2 {
		return nil
	}
	detail, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	// 404 UNREGISTERED: the browser dropped the token. 400 INVALID_ARGUMENT on a token is the same for our purposes.
	if resp.StatusCode == http.StatusNotFound || (resp.StatusCode == http.StatusBadRequest && bytes.Contains(detail, []byte("registration token"))) {
		return fmt.Errorf("fcm: %w", port.ErrDeviceGone)
	}
	return fmt.Errorf("fcm: send: status %d: %s", resp.StatusCode, strings.TrimSpace(string(detail)))
}

// link is the page the notification opens, with the utm tags the PRD asks every push link to carry.
func (s *FCMSender) link(data map[string]string) string {
	path, ok := screenPaths[data["screen"]]
	if !ok {
		path = "/"
	}
	q := url.Values{}
	for _, k := range []string{"utm_source", "utm_medium", "utm_campaign"} {
		if v := data[k]; v != "" {
			q.Set(k, v)
		}
	}
	if len(q) == 0 {
		return s.siteURL + path
	}
	return s.siteURL + path + "?" + q.Encode()
}
