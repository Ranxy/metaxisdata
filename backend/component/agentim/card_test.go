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
