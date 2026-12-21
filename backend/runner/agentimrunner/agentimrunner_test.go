package agentimrunner

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/plugin/channel/feishu"
)

func TestChannelEventIDFallsBackFromHeaderToMessageToRaw(t *testing.T) {
	t.Parallel()

	require.Equal(t, "evt_1", channelEventID(&feishu.Event{EventID: "evt_1", Message: &feishu.MessageEvent{MessageID: "om_1"}}))
	require.Equal(t, "message:om_1", channelEventID(&feishu.Event{Message: &feishu.MessageEvent{MessageID: "om_1"}}))
	first := channelEventID(&feishu.Event{Raw: []byte(`{"event":1}`)})
	second := channelEventID(&feishu.Event{Raw: []byte(`{"event":1}`)})
	require.NotEmpty(t, first)
	require.Equal(t, first, second, "a retried body without an id must hash to the same key")
	require.Empty(t, channelEventID(&feishu.Event{}))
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
