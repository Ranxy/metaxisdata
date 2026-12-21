package agentim

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func TestQualityAgentActionApprovalCardRendersProductLinkAsMarkdown(t *testing.T) {
	t.Parallel()

	const link = "https://metaxisdata.example/data-quality/agents/ws/agent/approvals/abc"
	raw := QualityAgentActionApprovalCard(&store.QualityAgentActionApprovalMessage{
		ResourceID:    "abc",
		Summary:       "Run check #5976",
		RequesterName: "admin",
		Status:        storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXECUTED,
		ExpiresAt:     time.Now().UTC().Add(time.Hour),
	}, "admin", link)
	var card struct {
		Elements []map[string]any `json:"elements"`
	}
	require.NoError(t, json.Unmarshal([]byte(raw), &card))
	found := false
	for _, element := range card.Elements {
		if element["tag"] == "markdown" && element["content"] == "[Open in metaxisdata]("+link+")" {
			found = true
		}
	}
	require.True(t, found, "the approval card must carry a clickable product link")
	require.NotContains(t, raw, "Open in metaxisdata:")
}

// The card-update key is the only place the outbox learns which approval
// revision a queued card refresh was built from, so parsing must survive
// colons in the resource id and reject malformed keys back to the ordinary
// delivery path.
func TestApprovalCardUpdateKeyRoundTripsTheApprovalAndRevision(t *testing.T) {
	t.Parallel()

	key := approvalCardUpdateKey("approval:with:colon", storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXECUTED, 12)
	require.Equal(t, "approval-card-update:approval:with:colon:4:12", key)
	resourceID, revision, ok := approvalCardUpdateTarget(key)
	require.True(t, ok)
	require.Equal(t, "approval:with:colon", resourceID)
	require.Equal(t, int32(12), revision)

	for _, invalid := range []string{
		"",
		"approval-card:approval:4:12",
		"approval-card-update:",
		"approval-card-update:approval:4",
		"approval-card-update::4:12",
		"approval-card-update:approval:x:12",
		"approval-card-update:approval:0:12",
		"approval-card-update:approval:4:0",
		"approval-card-update:approval:4:not-a-number",
	} {
		resourceID, revision, ok := approvalCardUpdateTarget(invalid)
		require.False(t, ok, "malformed key %q must not parse", invalid)
		require.Empty(t, resourceID, "malformed key %q must not yield a resource id", invalid)
		require.Zero(t, revision, "malformed key %q must not yield a revision", invalid)
	}
}
