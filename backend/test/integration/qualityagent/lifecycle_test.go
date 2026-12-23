//go:build integration

package qualityagent

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// Agent PAUSE suspends active group bindings and START resumes only the
// bindings that pause suspended; DISABLED revokes the bindings and archives the
// group rooms.
func TestQualityAgentPauseStartAndDisableCascadeIntoGroupBindings(t *testing.T) {
	ctx := context.Background()
	f := newGroupFixture(t)
	agentID := f.agent.agent.ID
	bindingID := f.binding.ID

	_, err := testEnv.Store.UpdateQualityAgentState(ctx, agentID, store.QualityAgentStatePaused)
	require.NoError(t, err)
	binding, err := testEnv.Store.GetQualityAgentGroupBindingByID(ctx, bindingID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_SUSPENDED, binding.Status)
	require.True(t, binding.SuspendedByAgent)

	_, err = testEnv.Store.UpdateQualityAgentState(ctx, agentID, store.QualityAgentStateActive)
	require.NoError(t, err)
	binding, err = testEnv.Store.GetQualityAgentGroupBindingByID(ctx, bindingID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE, binding.Status)
	require.False(t, binding.SuspendedByAgent)

	// An owner's manual suspension is not undone by pause/start.
	_, _, err = testEnv.Store.SuspendQualityAgentGroupBinding(ctx, agentID, f.binding.ResourceID)
	require.NoError(t, err)
	_, err = testEnv.Store.UpdateQualityAgentState(ctx, agentID, store.QualityAgentStatePaused)
	require.NoError(t, err)
	_, err = testEnv.Store.UpdateQualityAgentState(ctx, agentID, store.QualityAgentStateActive)
	require.NoError(t, err)
	binding, err = testEnv.Store.GetQualityAgentGroupBindingByID(ctx, bindingID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_SUSPENDED, binding.Status)
	require.False(t, binding.SuspendedByAgent)

	_, err = testEnv.Store.UpdateQualityAgentState(ctx, agentID, store.QualityAgentStateActive)
	require.NoError(t, err)
	// Approve resumes the manual suspension; disable then revokes and archives.
	_, _, err = testEnv.Store.ApproveQualityAgentGroupBinding(ctx, agentID, f.binding.ResourceID, int32(f.owner.ID))
	require.NoError(t, err)
	_, err = testEnv.Store.DisableQualityAgent(ctx, f.agent.agent.ResourceID)
	require.NoError(t, err)
	binding, err = testEnv.Store.GetQualityAgentGroupBindingByID(ctx, bindingID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_REVOKED, binding.Status)
	conversation, err := testEnv.Store.GetQualityAgentConversationByID(ctx, f.conversation.ID)
	require.NoError(t, err)
	require.NotNil(t, conversation.ArchivedAt)
	accounts, err := testEnv.Store.ListExternalAccountsByPrincipal(ctx, int32(f.owner.ID))
	require.NoError(t, err)
	require.NotEmpty(t, accounts, "disabling an agent must keep the user's external accounts")
}

// Unbinding a channel revokes its group bindings and archives the rooms.
func TestQualityAgentChannelUnbindArchivesGroupRooms(t *testing.T) {
	ctx := context.Background()
	f := newGroupFixture(t)
	require.NoError(t, testEnv.Store.UnbindQualityAgentChannel(ctx, f.channel.ID))
	binding, err := testEnv.Store.GetQualityAgentGroupBindingByID(ctx, f.binding.ID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_REVOKED, binding.Status)
	conversation, err := testEnv.Store.GetQualityAgentConversationByID(ctx, f.conversation.ID)
	require.NoError(t, err)
	require.NotNil(t, conversation.ArchivedAt)
	links, err := testEnv.Store.ListExternalChannelLinksByPrincipal(ctx, int32(f.owner.ID))
	require.NoError(t, err)
	require.Contains(t, links, f.channel.ID, "unbinding a channel keeps its account aliases")
}
