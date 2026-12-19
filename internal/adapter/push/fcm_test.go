package push

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

func sender(t *testing.T, h http.HandlerFunc) *FCMSender {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &FCMSender{project: "food-loot", endpoint: srv.URL, siteURL: "https://foodloot.coke2home.com", client: srv.Client()}
}

func TestFCMSendsTitleBodyDataAndATaggedLink(t *testing.T) {
	var path string
	var got map[string]map[string]any
	s := sender(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(raw, &got))
		_, _ = w.Write([]byte(`{"name":"projects/food-loot/messages/1"}`))
	})
	err := s.Send(context.Background(), domain.Device{Token: "tok-1"}, port.PushMessage{
		Title: "You're good to go", Body: "Enter your code for today.",
		Data: map[string]string{"screen": "code", "utm_source": "push", "utm_medium": "notification", "utm_campaign": "2"},
	})
	require.NoError(t, err)
	assert.Equal(t, "/v1/projects/food-loot/messages:send", path)
	msg := got["message"]
	assert.Equal(t, "tok-1", msg["token"])
	assert.Equal(t, map[string]any{"title": "You're good to go", "body": "Enter your code for today."}, msg["notification"])
	link := msg["webpush"].(map[string]any)["fcm_options"].(map[string]any)["link"]
	assert.Equal(t, "https://foodloot.coke2home.com/enter-code?utm_campaign=2&utm_medium=notification&utm_source=push", link)
}

func TestFCMReportsAGoneTokenSoItCanBeForgotten(t *testing.T) {
	s := sender(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"status":"NOT_FOUND","details":[{"errorCode":"UNREGISTERED"}]}}`))
	})
	err := s.Send(context.Background(), domain.Device{Token: "old"}, port.PushMessage{Title: "t", Body: "b"})
	assert.ErrorIs(t, err, port.ErrDeviceGone)
}

func TestFCMOtherFailuresAreNotMistakenForAGoneToken(t *testing.T) {
	s := sender(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })
	err := s.Send(context.Background(), domain.Device{Token: "t"}, port.PushMessage{Title: "t", Body: "b"})
	require.Error(t, err)
	assert.NotErrorIs(t, err, port.ErrDeviceGone)
}

func TestFCMLinkFallsBackToTheHomePage(t *testing.T) {
	s := &FCMSender{siteURL: "https://x.test"}
	assert.Equal(t, "https://x.test/", s.link(nil))
	assert.Equal(t, "https://x.test/", s.link(map[string]string{"screen": "unknown"}))
}
