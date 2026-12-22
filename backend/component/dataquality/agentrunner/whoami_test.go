package agentrunner

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common/permission"
	"github.com/Ranxy/metaxisdata/backend/common/resource"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func whoamiTestAgent() *store.QualityAgentMessage {
	return &store.QualityAgentMessage{ID: 1, State: store.QualityAgentStateActive, OwnerPrincipalID: ptr32(7)}
}

func whoamiTestStore() *fakeStore {
	stores := newFakeStore()
	stores.agent = whoamiTestAgent()
	stores.users = speakerTestUsers()
	stores.agentDatabases = []string{"instances/inst-1/databases/sales"}
	stores.rules = []*store.QualityRuleMessage{
		{ID: 1, ResourceID: "r1", Number: 42, Title: "orders null", TargetGUID: "inst-1;sales;;orders", OwnerID: ptr32(7), State: storepb.QualityRuleState_QUALITY_RULE_STATE_ENABLED},
		{ID: 2, ResourceID: "r2", Number: 43, Title: "customers", TargetGUID: "inst-1;sales;;customers", OwnerID: ptr32(8), State: storepb.QualityRuleState_QUALITY_RULE_STATE_ENABLED},
		{ID: 3, ResourceID: "r3", Number: 44, Title: "outside", TargetGUID: "inst-2;other;;t", OwnerID: ptr32(7), State: storepb.QualityRuleState_QUALITY_RULE_STATE_ENABLED},
		{ID: 4, ResourceID: "r4", Number: 45, Title: "unowned", TargetGUID: "inst-1;sales;;orders", State: storepb.QualityRuleState_QUALITY_RULE_STATE_ENABLED},
	}
	stores.agents = []*store.QualityAgentMessage{
		{ID: 1, OwnerPrincipalID: ptr32(7)},
		{ID: 2, OwnerPrincipalID: ptr32(7)},
		{ID: 3, OwnerPrincipalID: ptr32(8)},
	}
	return stores
}

func whoamiTestEngine(stores *fakeStore) *Engine {
	engine := NewEngine(stores)
	engine.checker = &testPersonChecker{
		allowed: map[permission.Permission]bool{
			permission.DataQualityRulesCreate:  true,
			permission.DataQualityIssuesUpdate: true,
		},
		scopes: resource.ScopeSet{Scopes: []resource.Scope{
			resource.NewScope(resource.TypeDatabase, "inst-1;sales"),
		}},
	}
	return engine
}

// The owner-lane whoami answers who the speaker is and what they own in this
// agent's scope, without returning a principal id or contact data.
func TestWhoamiReportsOwnerScopeWithoutPII(t *testing.T) {
	t.Parallel()

	stores := whoamiTestStore()
	engine := whoamiTestEngine(stores)
	control := &wakeControl{ownerSpeakers: []ownerSpeaker{{PrincipalID: 7, DisplayName: "Alice", Relation: speakerIsOwner}}}
	result, err := engine.whoami(context.Background(), leadTestSession(), stores.agent, "{}", control)
	require.NoError(t, err)

	var payload map[string]any
	require.NoError(t, json.Unmarshal([]byte(result), &payload))
	require.Equal(t, "owner", payload["relation"])
	require.Equal(t, "Alice", payload["display_name"])
	require.Equal(t, float64(2), payload["owned_agents"])

	checks, ok := payload["owned_checks"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, float64(1), checks["count"], "only the speaker's check inside the agent's database scope is counted")
	require.Equal(t, false, checks["truncated"])
	items, ok := checks["items"].([]any)
	require.True(t, ok)
	require.Len(t, items, 1)
	item, ok := items[0].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "workspaces/ws/qualityRules/r1", item["name"])
	require.Equal(t, float64(42), item["number"])
	require.NotContains(t, item, "owner", "an own-check row must not repeat the principal id")

	scopes, ok := payload["quality_scopes"].([]any)
	require.True(t, ok)
	require.Len(t, scopes, 1)
	scope, ok := scopes[0].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "database", scope["type"])
	require.Equal(t, "instances/inst-1/databases/sales", scope["name"])

	can, ok := payload["can"].([]any)
	require.True(t, ok)
	require.Contains(t, can, "read_quality_data")
	require.Contains(t, can, "manage_checks")
	require.Contains(t, can, "review_issues")
	require.NotContains(t, can, "run_checks")

	for _, forbidden := range []string{`"email"`, `"phone"`, `"principal"`, `"groups"`, `"open_id"`, `"union_id"`, "users/7"} {
		require.NotContains(t, result, forbidden, "whoami must not return principal or contact data")
	}
}

func TestWhoamiWithoutASingleSpeakerDoesNotGuess(t *testing.T) {
	t.Parallel()

	stores := whoamiTestStore()
	engine := whoamiTestEngine(stores)
	for _, control := range []*wakeControl{
		nil,
		{},
		{ownerSpeakers: []ownerSpeaker{
			{PrincipalID: 7, DisplayName: "Alice", Relation: speakerIsOwner},
			{PrincipalID: 8, DisplayName: "Bob", Relation: speakerIsMember},
		}},
	} {
		result, err := engine.whoami(context.Background(), leadTestSession(), stores.agent, "{}", control)
		require.NoError(t, err)
		var payload map[string]any
		require.NoError(t, json.Unmarshal([]byte(result), &payload))
		require.Equal(t, "no_single_speaker", payload["status"])
		require.NotContains(t, payload, "display_name")
		require.NotContains(t, payload, "owned_checks")
	}
}

// A deleted or inactive speaker is never presented as the owner or given scope
// facts; a stale pending row keeps only the relation and historical name.
func TestWhoamiFormerOwnerAndInactiveReturnNoScope(t *testing.T) {
	t.Parallel()

	stores := whoamiTestStore()
	engine := whoamiTestEngine(stores)
	for _, relation := range []ownerSpeakerRelation{speakerIsFormerOwner, speakerIsInactive} {
		control := &wakeControl{ownerSpeakers: []ownerSpeaker{{PrincipalID: 7, DisplayName: "Alice", Relation: relation}}}
		result, err := engine.whoami(context.Background(), leadTestSession(), stores.agent, "{}", control)
		require.NoError(t, err)
		var payload map[string]any
		require.NoError(t, json.Unmarshal([]byte(result), &payload))
		require.Equal(t, string(relation), payload["relation"])
		require.Equal(t, "Alice", payload["display_name"])
		require.NotContains(t, payload, "owned_checks")
		require.NotContains(t, payload, "quality_scopes")
		require.NotContains(t, payload, "owned_agents")
	}
}

func TestWhoamiIsOwnerConversationOnly(t *testing.T) {
	t.Parallel()

	stores := whoamiTestStore()
	engine := whoamiTestEngine(stores)
	control := &wakeControl{ownerSpeakers: []ownerSpeaker{{PrincipalID: 7, DisplayName: "Alice", Relation: speakerIsOwner}}}
	_, err := engine.whoami(context.Background(), testSession(), stores.agent, "{}", control)
	require.ErrorContains(t, err, "owner conversation")
}
