package pubsub

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPublisherPostsTheIDToTheTopic(t *testing.T) {
	var path string
	var got struct {
		Messages []struct {
			Data string `json:"data"`
		} `json:"messages"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		require.NoError(t, json.NewDecoder(r.Body).Decode(&got))
		_, _ = w.Write([]byte(`{"messageIds":["1"]}`))
	}))
	defer srv.Close()

	p, err := NewPublisher(context.Background(), PublisherConfig{ProjectID: "proj", Topic: "fl-notifications", Endpoint: srv.URL})
	require.NoError(t, err)
	require.NoError(t, p.Publish(context.Background(), "n-1"))

	assert.Equal(t, "/v1/projects/proj/topics/fl-notifications:publish", path)
	require.Len(t, got.Messages, 1)
	raw, err := base64.StdEncoding.DecodeString(got.Messages[0].Data)
	require.NoError(t, err)
	id, err := decodeNotification(raw)
	require.NoError(t, err)
	assert.Equal(t, "n-1", id, "the worker reads back exactly what was published")
}

func TestPublisherSurfacesAPIFailures(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"topic not found"}`, http.StatusNotFound)
	}))
	defer srv.Close()
	p, err := NewPublisher(context.Background(), PublisherConfig{ProjectID: "proj", Topic: "missing", Endpoint: srv.URL})
	require.NoError(t, err)
	err = p.Publish(context.Background(), "n-1")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "404")
}

type fakeProcessor struct {
	ids []string
	err error
}

func (f *fakeProcessor) Process(_ context.Context, id string) error {
	f.ids = append(f.ids, id)
	return f.err
}

func push(t *testing.T, h http.Handler, method, body string) int {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, "/pubsub/push", strings.NewReader(body)))
	return rec.Code
}

func envelope(t *testing.T, payload string) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"message": map[string]any{"data": base64.StdEncoding.EncodeToString([]byte(payload)), "messageId": "m1"}, "subscription": "s"})
	require.NoError(t, err)
	return string(b)
}

func TestPushHandlerAcknowledgesAndRetriesCorrectly(t *testing.T) {
	cases := []struct {
		name    string
		method  string
		body    string
		procErr error
		want    int
		calls   []string
	}{
		{"valid message is processed and acknowledged", http.MethodPost, envelope(t, `{"notification_id":"n-7"}`), nil, http.StatusNoContent, []string{"n-7"}},
		{"processing failure asks Pub/Sub to retry", http.MethodPost, envelope(t, `{"notification_id":"n-8"}`), errors.New("db down"), http.StatusInternalServerError, []string{"n-8"}},
		{"message without an ID is acknowledged, not retried", http.MethodPost, envelope(t, `{}`), nil, http.StatusNoContent, nil},
		{"message that is not JSON is acknowledged, not retried", http.MethodPost, envelope(t, `nope`), nil, http.StatusNoContent, nil},
		{"body that is not an envelope is acknowledged, not retried", http.MethodPost, `garbage`, nil, http.StatusNoContent, nil},
		{"only POST is accepted", http.MethodGet, "", nil, http.StatusMethodNotAllowed, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			proc := &fakeProcessor{err: tc.procErr}
			assert.Equal(t, tc.want, push(t, PushHandler(proc), tc.method, tc.body))
			assert.Equal(t, tc.calls, proc.ids)
		})
	}
}
