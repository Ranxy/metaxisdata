package agentim

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func TestParseQualityAgentLinkCommand(t *testing.T) {
	t.Parallel()

	cases := []struct {
		text string
		code string
		ok   bool
	}{
		{"link ABCD2345", "ABCD2345", true},
		{"  LINK   abcd2345  ", "ABCD2345", true},
		{"link", "", true},
		{"link one two", "", true},
		{"hello", "", false},
		{"", "", false},
		{"@_user_1 link ABCD2345", "", false},
	}
	for _, testCase := range cases {
		code, ok := parseQualityAgentLinkCommand(testCase.text)
		require.Equal(t, testCase.ok, ok, testCase.text)
		require.Equal(t, testCase.code, code, testCase.text)
	}
}

func TestRenderAnswerAndDismissEnvelopes(t *testing.T) {
	t.Parallel()

	ask := &store.QualityAgentAskMessage{
		ResourceID:  "ask1",
		WorkspaceID: "ws",
		Questions:   []*storepb.QualityAgentAskQuestion{{Id: "q1", Question: "Pause?"}},
	}
	envelope, err := dataquality.BuildAnswerEnvelope(ask, []*storepb.QualityAgentAskAnswer{{
		Id: "q1", Selected: []string{"Yes"}, Custom: "after lunch",
	}}, nil)
	require.NoError(t, err)
	require.Equal(t, "The owner answered the agent's question: Yes, after lunch", renderAnswerEnvelope(envelope))
	require.Equal(t, "The owner answered the agent's question in metaxisdata.", renderAnswerEnvelope("not json"))

	dismiss, err := dataquality.BuildDismissEnvelope(ask, "not relevant")
	require.NoError(t, err)
	require.Equal(t, "The owner dismissed the agent's question: not relevant", renderDismissEnvelope(dismiss))
	require.Equal(t, "The owner dismissed the agent's question in metaxisdata.", renderDismissEnvelope("not json"))
}

func TestOutboundRetryBackoffGrowsToTheCeiling(t *testing.T) {
	t.Parallel()

	require.Equal(t, time.Minute, outboundRetryBackoff(1))
	require.Equal(t, 5*time.Minute, outboundRetryBackoff(2))
	require.Equal(t, 15*time.Minute, outboundRetryBackoff(3))
	require.Equal(t, time.Hour, outboundRetryBackoff(4))
	require.Equal(t, 6*time.Hour, outboundRetryBackoff(5))
	require.Equal(t, 6*time.Hour, outboundRetryBackoff(99))
}

func TestTruncateGuidanceBoundsTheMessage(t *testing.T) {
	t.Parallel()

	require.Equal(t, "short", truncateGuidance(" short "))
	long := truncateGuidance(strings.Repeat("x", maxGuidanceText+10))
	require.LessOrEqual(t, len([]rune(long)), maxGuidanceText+1)
}

func TestSanitizeEventPayloadRemovesVerificationTokens(t *testing.T) {
	t.Parallel()

	raw := []byte(`{"schema":"2.0","header":{"event_id":"evt_1","token":"header-secret"},"event":{"token":"event-secret","operator":{"open_id":"ou_1"}}}`)
	sanitized := SanitizeEventPayload(raw)
	require.NotContains(t, string(sanitized), "header-secret")
	require.NotContains(t, string(sanitized), "event-secret")
	require.Contains(t, string(sanitized), "evt_1")
	require.Contains(t, string(sanitized), "ou_1")
	require.Equal(t, []byte("not-json"), SanitizeEventPayload([]byte("not-json")))
}
