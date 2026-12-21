package store

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

func TestQualifyColumnsPrefixesEveryColumnInOrder(t *testing.T) {
	t.Parallel()

	require.Equal(t, "m.id, m.resource_id, m.content", qualifyColumns("id, resource_id, content", "m"))
}

// The aliased binding column list and the plain list must stay the same length:
// scanQualityAgentConversationBinding scans them positionally, so a column added
// to only one list would shift every later field.
func TestQualityAgentConversationBindingColumnListsStayInSync(t *testing.T) {
	t.Parallel()

	plain := strings.Split(qualityAgentConversationBindingColumns, ",")
	aliased := strings.Split(qualityAgentConversationBindingAliasedColumns, ",")
	require.Equal(t, len(plain), len(aliased))
}

// The group predicates are the contract shared by the unread query, the batch
// query and the thread-update query; every branch is a security or wake rule.
func TestQualityAgentGroupPredicatesPinSenderAndThreadRules(t *testing.T) {
	t.Parallel()

	for _, fragment := range []string{
		"m.sender_kind = 1", "p.deleted = FALSE",
		"m.sender_kind = 4", "b.allow_guests", "$2::boolean",
	} {
		require.Contains(t, qualityAgentGroupEligibilitySQL, fragment)
	}
	for _, fragment := range []string{
		"m.thread_root_message_id IS NOT NULL",
		"quality_agent_thread_participant",
		"m.room_version > tp.processed_version",
		"m.mentioned_bot",
		"b.wake_policy = 1",
		"b.wake_policy = 2",
		"a.owner_principal_id",
	} {
		require.Contains(t, qualityAgentGroupRelevanceSQL, fragment)
	}
}

func TestQualityAgentChatTypeName(t *testing.T) {
	t.Parallel()

	require.Equal(t, "p2p", qualityAgentChatTypeName(
		storepb.QualityAgentConversationBindingChatType_QUALITY_AGENT_CONVERSATION_BINDING_CHAT_TYPE_P2P))
	require.Equal(t, "group", qualityAgentChatTypeName(
		storepb.QualityAgentConversationBindingChatType_QUALITY_AGENT_CONVERSATION_BINDING_CHAT_TYPE_GROUP))
	require.Empty(t, qualityAgentChatTypeName(
		storepb.QualityAgentConversationBindingChatType_QUALITY_AGENT_CONVERSATION_BINDING_CHAT_TYPE_UNSPECIFIED))
}

func TestQualityAgentEventRetentionTerminalFailureBoundary(t *testing.T) {
	t.Parallel()

	// A FAILED event below the attempt ceiling is still retried; the cleanup
	// query only treats a FAILED row at or above it as terminal.
	require.Positive(t, QualityAgentEventMaxAttempts)
	require.GreaterOrEqual(t, QualityAgentEventMaxAttempts, int32(2))
}
