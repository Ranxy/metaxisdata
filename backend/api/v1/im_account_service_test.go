package v1

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/common/permission"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func TestImAccountServiceReadAccessMatrix(t *testing.T) {
	t.Parallel()

	caller := &store.UserMessage{ID: 101}
	service := &ImAccountService{iam: &fakeChecker{granted: map[permission.Permission]bool{}}}
	allowed, err := service.callerCanReadUser(context.Background(), caller, 101)
	require.NoError(t, err)
	require.True(t, allowed, "a user may always read their own accounts")

	allowed, err = service.callerCanReadUser(context.Background(), caller, 102)
	require.NoError(t, err)
	require.False(t, allowed)

	service.iam = &fakeChecker{granted: map[permission.Permission]bool{permission.UsersGet: true}}
	allowed, err = service.callerCanReadUser(context.Background(), caller, 102)
	require.NoError(t, err)
	require.True(t, allowed, "users.get may read another user's accounts")

	service.iam = &fakeChecker{granted: map[permission.Permission]bool{permission.UsersUpdate: true}}
	allowed, err = service.callerCanReadUser(context.Background(), caller, 102)
	require.NoError(t, err)
	require.True(t, allowed, "users.update may read another user's accounts for unlinking")

	service.iam = nil
	allowed, err = service.callerCanReadUser(context.Background(), caller, 102)
	require.NoError(t, err)
	require.True(t, allowed, "a nil checker is the focused-test/internal administrator")
}

func TestImAccountToV1ExposesLabelsButNoPlatformIdentifier(t *testing.T) {
	t.Parallel()

	linkedAt := time.Date(2026, 12, 22, 4, 0, 0, 0, time.UTC)
	account := &store.ImAccountMessage{
		ID:          7,
		ResourceID:  "imacct7",
		PrincipalID: 101,
		Provider:    storepb.ImProvider_IM_PROVIDER_FEISHU,
		Issuer:      "tenant-key-must-not-leak",
		Subject:     "union-id-must-not-leak",
		SubjectKind: storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_STABLE,
		DisplayName: "Ada",
		LinkMethod:  storepb.ImAccountLinkMethod_IM_ACCOUNT_LINK_METHOD_DM_CODE,
		Status:      storepb.ImAccountStatus_IM_ACCOUNT_STATUS_ACTIVE,
		LinkedAt:    linkedAt,
		RecognizedChannels: []store.ImAccountChannel{{
			ChannelID:          11,
			ChannelResourceID:  "chan11",
			ChannelDisplayName: "Team bot",
			BotName:            "Quality Bot",
			AgentID:            3,
			AgentResourceID:    "agent3",
			AgentDisplayName:   "Orders agent",
		}},
	}
	view := imAccountToV1("ws1", account)
	require.Equal(t, "users/101/imAccounts/imacct7", view.GetName())
	require.Equal(t, v1pb.ImProvider_IM_PROVIDER_FEISHU, view.GetProvider())
	require.Equal(t, "Ada", view.GetDisplayName())
	require.Equal(t, v1pb.ImAccountLinkMethod_IM_ACCOUNT_LINK_METHOD_DM_CODE, view.GetLinkMethod())
	require.Equal(t, timestamppb.New(linkedAt), view.GetLinkedAt())
	require.Len(t, view.GetRecognizedChannels(), 1)
	channel := view.GetRecognizedChannels()[0]
	require.Equal(t, "workspaces/ws1/qualityAgentChannels/chan11", channel.GetChannel())
	require.Equal(t, "workspaces/ws1/qualityAgents/agent3", channel.GetAgent())
	require.Equal(t, "Quality Bot", channel.GetBotName())
}

func TestImIdentityConflictToV1CarriesMigrationProvenanceOnly(t *testing.T) {
	t.Parallel()

	principalID := int32(101)
	created := time.Date(2026, 12, 22, 4, 0, 0, 0, time.UTC)
	migration := imIdentityConflictToV1("ws1", &store.ImIdentityConflictMessage{
		Kind:                     storepb.ImIdentityConflictKind_IM_IDENTITY_CONFLICT_KIND_MIGRATION_CROSS_PRINCIPAL,
		ChannelResourceID:        "chan1",
		PrincipalID:              &principalID,
		LegacyIdentityResourceID: "old1",
		TenantKey:                "tenant_it",
		UnionID:                  "on_1",
		Reason:                   "migration_cross_principal",
		FirstSeenAt:              created,
	})
	require.Equal(t, "workspaces/ws1/qualityAgentChannels/chan1", migration.GetChannel())
	require.Equal(t, "users/101", migration.GetPrincipal())
	require.Equal(t, "old1", migration.GetLegacyIdentity())
	require.Equal(t, "tenant_it", migration.GetTenantKey())
	require.Equal(t, "on_1", migration.GetUnionId())
	require.Equal(t, v1pb.ImIdentityConflictKind_IM_IDENTITY_CONFLICT_KIND_MIGRATION_CROSS_PRINCIPAL, migration.GetKind())

	runtimeConflict := imIdentityConflictToV1("ws1", &store.ImIdentityConflictMessage{
		Kind:              storepb.ImIdentityConflictKind_IM_IDENTITY_CONFLICT_KIND_ALIAS_STABLE_MISMATCH,
		ChannelResourceID: "chan2",
		Reason:            "alias_stable_mismatch",
		FirstSeenAt:       created,
	})
	require.Equal(t, "workspaces/ws1/qualityAgentChannels/chan2", runtimeConflict.GetChannel())
	require.Empty(t, runtimeConflict.GetPrincipal())
	require.Empty(t, runtimeConflict.GetLegacyIdentity())
	require.Empty(t, runtimeConflict.GetTenantKey())
	require.Empty(t, runtimeConflict.GetUnionId())
}
