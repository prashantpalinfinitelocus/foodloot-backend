package integration

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/security"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

type recordingQueue struct {
	ids []string
	err error
}

func (q *recordingQueue) Publish(_ context.Context, id string) error {
	if q.err != nil {
		return q.err
	}
	q.ids = append(q.ids, id)
	return nil
}

type failingPush struct{}

func (failingPush) Send(context.Context, domain.Device, port.PushMessage) error {
	return errors.New("fcm unavailable")
}

type okPush struct{}

func (okPush) Send(context.Context, domain.Device, port.PushMessage) error { return nil }

// queueEnv gives a user with one device and one pending welcome notification.
func queueEnv(t *testing.T, sender port.PushSender, q port.NotificationQueue, withDevice bool) (*env, *app.NotificationService, string) {
	t.Helper()
	e := newEnv(t)
	c := e.seedCatalog()
	e.stock(c.bite, "QUEU", 2)
	id := e.login(true)
	if withDevice {
		require.NoError(t, e.notify.RegisterDevice(e.ctx, id, "device-token-0123456789-abcdef", "web"))
	}
	_, err := e.code.Redeem(e.ctx, id, "QUEU0001", "")
	require.NoError(t, err)
	var opts []app.NotifyOption
	if q != nil {
		opts = append(opts, app.WithNotificationQueue(q))
	}
	return e, app.NewNotificationService(e.store, sender, e.clock, security.UUIDGenerator{}, opts...), id
}

func trackerFor(t *testing.T, e *env, svc *app.NotificationService, status domain.NotificationStatus) []app.NotificationView {
	t.Helper()
	rows, _, err := svc.List(e.ctx, e.admin, port.NotificationFilter{Status: status})
	require.NoError(t, err)
	return rows
}

func TestTrackerRecordsInlineDelivery(t *testing.T) {
	e, svc, _ := queueEnv(t, okPush{}, nil, true)
	sent, failed := svc.Dispatch(e.ctx, 50)
	assert.Equal(t, 1, sent)
	assert.Zero(t, failed)

	rows := trackerFor(t, e, svc, domain.NotifSent)
	require.Len(t, rows, 1)
	require.Len(t, rows[0].Deliveries, 1)
	d := rows[0].Deliveries[0]
	assert.Equal(t, domain.ChannelInline, d.Channel)
	assert.Equal(t, domain.DeliverySent, d.Outcome)
	assert.Equal(t, 1, d.Attempt)
	assert.Equal(t, 1, d.Devices)
	assert.Equal(t, 1, d.Delivered)
}

func TestTrackerRecordsEveryRetryThenFailure(t *testing.T) {
	e, svc, _ := queueEnv(t, failingPush{}, nil, true)
	for i := 0; i < domain.NotifMaxAttempts; i++ {
		svc.Dispatch(e.ctx, 50)
		e.clock.Advance(time.Hour) // past the retry delay
	}
	rows := trackerFor(t, e, svc, domain.NotifFailed)
	require.Len(t, rows, 1)
	require.Len(t, rows[0].Deliveries, domain.NotifMaxAttempts)
	assert.Equal(t, domain.DeliveryRetry, rows[0].Deliveries[0].Outcome)
	last := rows[0].Deliveries[domain.NotifMaxAttempts-1]
	assert.Equal(t, domain.DeliveryFailed, last.Outcome)
	assert.Contains(t, last.Error, "fcm unavailable", "the tracker keeps why it failed")
}

func TestTrackerRecordsSkippedWhenNoDevice(t *testing.T) {
	e, svc, _ := queueEnv(t, okPush{}, nil, false)
	svc.Dispatch(e.ctx, 50)
	rows := trackerFor(t, e, svc, domain.NotifSkipped)
	require.Len(t, rows, 1)
	assert.Equal(t, domain.DeliverySkipped, rows[0].Deliveries[0].Outcome)
}

func TestQueueModePublishesOnceAndWorkerDelivers(t *testing.T) {
	q := &recordingQueue{}
	e, svc, _ := queueEnv(t, okPush{}, q, true)

	sent, _ := svc.Dispatch(e.ctx, 50)
	assert.Zero(t, sent, "nothing is sent by the API in queue mode")
	require.Len(t, q.ids, 1)
	svc.Dispatch(e.ctx, 50)
	assert.Len(t, q.ids, 1, "a leased notification is not published again while the worker has it")

	require.NoError(t, svc.Process(e.ctx, q.ids[0]))
	rows := trackerFor(t, e, svc, domain.NotifSent)
	require.Len(t, rows, 1)
	assert.Equal(t, domain.ChannelQueue, rows[0].Deliveries[0].Channel)

	require.NoError(t, svc.Process(e.ctx, q.ids[0]), "a redelivered message is acknowledged")
	rows = trackerFor(t, e, svc, domain.NotifSent)
	assert.Len(t, rows[0].Deliveries, 1, "and does not send or track a second time")
}

func TestQueueModeRepublishesAfterLeaseExpiresWithoutAnswer(t *testing.T) {
	q := &recordingQueue{}
	e, svc, _ := queueEnv(t, okPush{}, q, true)
	svc.Dispatch(e.ctx, 50)
	require.Len(t, q.ids, 1)
	e.clock.Advance(10 * time.Minute) // the worker never answered
	svc.Dispatch(e.ctx, 50)
	assert.Len(t, q.ids, 2, "the notification is offered to the worker again")
}

func TestWorkerAcknowledgesUnknownNotification(t *testing.T) {
	e, svc, _ := queueEnv(t, okPush{}, nil, true)
	assert.NoError(t, svc.Process(e.ctx, "00000000-0000-0000-0000-000000000001"))
}
