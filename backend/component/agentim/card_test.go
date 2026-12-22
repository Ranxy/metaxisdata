package agentim

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	ch "github.com/Ranxy/metaxisdata/backend/plugin/channel"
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
	var card ch.CardSpec
	require.NoError(t, json.Unmarshal([]byte(raw), &card))
	require.NotNil(t, card.Link, "the approval card must carry a clickable product link")
	require.Equal(t, "Open in metaxisdata", card.Link.Text)
	require.Equal(t, link, card.Link.URL)
	require.Equal(t, ch.CardToneSuccess, card.Tone)
	require.Empty(t, card.Buttons, "a decided approval has no decision buttons")
}

// A card row queued before the upgrade carries the old Feishu interactive-card
// JSON. The outbox converts the shapes the product rendered so an in-flight
// card still arrives through the adapter.
func TestDecodeLegacyFeishuCardConvertsTheRenderedShape(t *testing.T) {
	t.Parallel()

	legacy := `{"config":{"wide_screen_mode":true},"header":{"title":{"tag":"plain_text","content":"Action approval needed"},"template":"orange"},"elements":[{"tag":"div","text":{"tag":"plain_text","content":"Run check #5976\nRisk: low"}},{"tag":"markdown","content":"[Open in metaxisdata](https://metaxisdata.example/a)"},{"tag":"action","actions":[{"tag":"button","type":"primary","text":{"tag":"plain_text","content":"Approve"},"value":{"kind":"quality_agent_action_approval","approval":"abc","decision":"approve"}},{"tag":"button","type":"danger","text":{"tag":"plain_text","content":"Deny"},"value":{"kind":"quality_agent_action_approval","approval":"abc","decision":"deny"}}]}]}`
	spec, err := decodeOutboundCardSpec(legacy)
	require.NoError(t, err)
	require.Equal(t, "Action approval needed", spec.Title)
	require.Equal(t, ch.CardToneWarning, spec.Tone)
	require.Equal(t, []string{"Run check #5976", "Risk: low"}, spec.Lines)
	require.NotNil(t, spec.Link)
	require.Equal(t, "Open in metaxisdata", spec.Link.Text)
	require.Equal(t, "https://metaxisdata.example/a", spec.Link.URL)
	require.Len(t, spec.Buttons, 2)
	require.Equal(t, ch.CardButtonPrimary, spec.Buttons[0].Style)
	require.Equal(t, "approve", spec.Buttons[0].Payload["decision"])
	require.Equal(t, ch.CardButtonDanger, spec.Buttons[1].Style)

	// A neutral card round-trips without being mistaken for the legacy shape.
	encoded, err := encodeCardSpec(spec)
	require.NoError(t, err)
	decoded, err := decodeOutboundCardSpec(encoded)
	require.NoError(t, err)
	require.Equal(t, spec.Title, decoded.Title)
	require.Equal(t, spec.Tone, decoded.Tone)
	require.Len(t, decoded.Buttons, 2)
	_, err = decodeOutboundCardSpec(`{"unknown":true}`)
	require.Error(t, err)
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
