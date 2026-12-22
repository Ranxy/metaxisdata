package agentimrunner

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	ch "github.com/Ranxy/metaxisdata/backend/plugin/channel"
	"github.com/Ranxy/metaxisdata/backend/plugin/channel/channeltest"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func TestChannelEventIDFallsBackFromHeaderToMessageToRaw(t *testing.T) {
	t.Parallel()

	require.Equal(t, "evt_1", channelEventID(&ch.Event{EventID: "evt_1", Message: &ch.MessageEvent{MessageID: "om_1"}}))
	require.Equal(t, "message:om_1", channelEventID(&ch.Event{Message: &ch.MessageEvent{MessageID: "om_1"}}))
	first := channelEventID(&ch.Event{Raw: []byte(`{"event":1}`)})
	second := channelEventID(&ch.Event{Raw: []byte(`{"event":1}`)})
	require.NotEmpty(t, first)
	require.Equal(t, first, second, "a retried body without an id must hash to the same key")
	require.Empty(t, channelEventID(&ch.Event{}))
}

func TestEventRetryBackoffGrowsToTheCeiling(t *testing.T) {
	t.Parallel()

	require.Equal(t, time.Minute, eventRetryBackoff(1))
	require.Equal(t, 5*time.Minute, eventRetryBackoff(2))
	require.Equal(t, 15*time.Minute, eventRetryBackoff(3))
	require.Equal(t, time.Hour, eventRetryBackoff(4))
	require.Equal(t, 6*time.Hour, eventRetryBackoff(5))
	require.Equal(t, 6*time.Hour, eventRetryBackoff(99))
}

func TestLookupCachedAdapterReusesUntilAppProviderOrCredentialChanges(t *testing.T) {
	t.Parallel()

	updatedAt := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	adapter := channeltest.New().WithProvider(ch.ProviderFeishu)
	cache := map[int64]cachedAdapter{
		1: {appID: "cli_a", provider: ch.ProviderFeishu, updatedAt: updatedAt, adapter: adapter},
	}
	channel := &store.QualityAgentChannelMessage{
		ID:        1,
		Provider:  storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_FEISHU,
		AppID:     "cli_a",
		UpdatedAt: updatedAt,
	}

	cached, ok := lookupCachedAdapter(cache, channel)
	require.True(t, ok)
	require.Equal(t, adapter, cached)

	otherApp := &store.QualityAgentChannelMessage{
		ID:        1,
		Provider:  storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_FEISHU,
		AppID:     "cli_b",
		UpdatedAt: updatedAt,
	}
	_, ok = lookupCachedAdapter(cache, otherApp)
	require.False(t, ok, "a rotated app id must rebuild the adapter")

	otherProvider := &store.QualityAgentChannelMessage{
		ID:        1,
		Provider:  storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_UNSPECIFIED,
		AppID:     "cli_a",
		UpdatedAt: updatedAt,
	}
	_, ok = lookupCachedAdapter(cache, otherProvider)
	require.False(t, ok, "a changed provider must rebuild the adapter")

	otherCredential := &store.QualityAgentChannelMessage{
		ID:        1,
		Provider:  storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_FEISHU,
		AppID:     "cli_a",
		UpdatedAt: updatedAt.Add(time.Minute),
	}
	_, ok = lookupCachedAdapter(cache, otherCredential)
	require.False(t, ok, "a saved credential bumps updated_at and must rebuild the adapter")

	_, ok = lookupCachedAdapter(cache, &store.QualityAgentChannelMessage{
		ID:        2,
		Provider:  storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_FEISHU,
		AppID:     "cli_a",
		UpdatedAt: updatedAt,
	})
	require.False(t, ok, "another channel is not cached yet")
	_, ok = lookupCachedAdapter(cache, nil)
	require.False(t, ok)
}

func TestIntervalDueHonoursFirstRunElapsedTimeAndDisable(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	interval := 10 * time.Minute
	require.True(t, intervalDue(time.Time{}, now, interval), "a task that never ran is due at once")
	require.False(t, intervalDue(now.Add(-9*time.Minute), now, interval))
	require.True(t, intervalDue(now.Add(-10*time.Minute), now, interval))
	require.False(t, intervalDue(time.Time{}, now, 0), "zero disables the task")
	require.False(t, intervalDue(time.Time{}, now, -time.Second))
}

func TestDrainCleanupStopsOnPartialBatchErrorOrBatchCap(t *testing.T) {
	t.Parallel()

	calls := 0
	drainCleanup(func() (int64, error) {
		calls++
		if calls <= 2 {
			return cleanupBatch, nil
		}
		return cleanupBatch - 1, nil
	}, "room messages")
	require.Equal(t, 3, calls, "full batches keep draining until a partial batch ends the pass")

	calls = 0
	drainCleanup(func() (int64, error) {
		calls++
		return cleanupBatch, nil
	}, "room messages")
	require.Equal(t, cleanupMaxBatches, calls, "one pass is bounded so it cannot hold the table forever")

	calls = 0
	drainCleanup(func() (int64, error) {
		calls++
		if calls == 1 {
			return cleanupBatch, nil
		}
		return 0, errors.New("database is gone")
	}, "room messages")
	require.Equal(t, 2, calls, "a failing delete ends the pass instead of retrying in a tight loop")
}
