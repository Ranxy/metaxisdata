package v1

import (
	"context"
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/permission"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func TestExternalAccountServiceReadAccessMatrix(t *testing.T) {
	t.Parallel()

	caller := &store.UserMessage{ID: 101}
	service := &ExternalAccountService{iam: &fakeChecker{granted: map[permission.Permission]bool{}}}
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
	require.True(t, allowed, "users.update may read another user's accounts for management")

	service.iam = nil
	allowed, err = service.callerCanReadUser(context.Background(), caller, 102)
	require.NoError(t, err)
	require.True(t, allowed, "a nil checker is the focused-test/internal administrator")
}

func TestExternalAccountServiceManageAccessMatrix(t *testing.T) {
	t.Parallel()

	caller := &store.UserMessage{ID: 101}
	service := &ExternalAccountService{iam: &fakeChecker{granted: map[permission.Permission]bool{}}}
	require.NoError(t, service.requireManageUser(context.Background(), caller, 101),
		"a user may manage their own accounts")
	require.Error(t, service.requireManageUser(context.Background(), caller, 102))

	service.iam = &fakeChecker{granted: map[permission.Permission]bool{permission.UsersGet: true}}
	require.Error(t, service.requireManageUser(context.Background(), caller, 102),
		"users.get alone does not authorize changing another user's accounts")

	service.iam = &fakeChecker{granted: map[permission.Permission]bool{permission.UsersUpdate: true}}
	require.NoError(t, service.requireManageUser(context.Background(), caller, 102),
		"users.update may manage another user's accounts")

	service.iam = nil
	require.NoError(t, service.requireManageUser(context.Background(), caller, 102),
		"a nil checker is the focused-test/internal administrator")
}

func TestExternalAccountToV1ExposesLabelsButNoPlatformIdentifier(t *testing.T) {
	t.Parallel()

	linkedAt := time.Date(2026, 12, 22, 4, 0, 0, 0, time.UTC)
	loginAt := linkedAt.Add(time.Minute)
	recognitionAt := linkedAt.Add(2 * time.Minute)
	account := &store.ExternalAccountMessage{
		ID:                  7,
		ResourceID:          "extacct7",
		PrincipalID:         101,
		Provider:            storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU,
		Issuer:              "tenant-key-must-not-leak",
		Subject:             "union-id-must-not-leak",
		DisplayName:         "Ada",
		Status:              storepb.ExternalAccountStatus_EXTERNAL_ACCOUNT_STATUS_ACTIVE,
		LoginEnabled:        true,
		LoginSource:         storepb.ExternalLoginSource_EXTERNAL_LOGIN_SOURCE_OAUTH_LOGIN,
		LoginLinkedAt:       &loginAt,
		RecognitionEnabled:  true,
		RecognitionSource:   storepb.ExternalRecognitionSource_EXTERNAL_RECOGNITION_SOURCE_LINK_CODE,
		RecognitionLinkedAt: &recognitionAt,
		LinkedAt:            linkedAt,
		RecognizedChannels: []store.ExternalAccountChannel{{
			ChannelID:          11,
			ChannelResourceID:  "chan11",
			ChannelDisplayName: "Team bot",
			BotName:            "Quality Bot",
			AgentID:            3,
			AgentResourceID:    "agent3",
			AgentDisplayName:   "Orders agent",
		}},
	}
	view := externalAccountToV1("ws1", account)
	require.Equal(t, "users/101/externalAccounts/extacct7", view.GetName())
	require.Equal(t, v1pb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU, view.GetProvider())
	require.Empty(t, view.GetIdp(), "a Feishu account names no identity provider")
	require.Equal(t, "Ada", view.GetDisplayName())
	require.Equal(t, v1pb.ExternalAccountStatus_EXTERNAL_ACCOUNT_STATUS_ACTIVE, view.GetStatus())
	require.True(t, view.GetLoginEnabled())
	require.True(t, view.GetRecognitionEnabled())
	require.Equal(t, v1pb.ExternalLoginSource_EXTERNAL_LOGIN_SOURCE_OAUTH_LOGIN, view.GetLoginSource())
	require.Equal(t, v1pb.ExternalRecognitionSource_EXTERNAL_RECOGNITION_SOURCE_LINK_CODE, view.GetRecognitionSource())
	require.Equal(t, timestamppb.New(linkedAt), view.GetLinkedAt())
	require.Equal(t, timestamppb.New(loginAt), view.GetLoginLinkedAt())
	require.Equal(t, timestamppb.New(recognitionAt), view.GetRecognitionLinkedAt())
	require.Len(t, view.GetRecognizedChannels(), 1)
	channel := view.GetRecognizedChannels()[0]
	require.Equal(t, "workspaces/ws1/qualityAgentChannels/chan11", channel.GetChannel())
	require.Equal(t, "workspaces/ws1/qualityAgents/agent3", channel.GetAgent())
	require.Equal(t, "Quality Bot", channel.GetBotName())
	require.NotContains(t, view.String(), "tenant-key-must-not-leak")
	require.NotContains(t, view.String(), "union-id-must-not-leak")
}

func TestExternalAccountToV1NamesTheIdentityProviderForIDP(t *testing.T) {
	t.Parallel()

	linkedAt := time.Date(2026, 12, 22, 4, 0, 0, 0, time.UTC)
	view := externalAccountToV1("ws1", &store.ExternalAccountMessage{
		ResourceID:   "extacct8",
		PrincipalID:  101,
		Provider:     storepb.ExternalProvider_EXTERNAL_PROVIDER_IDP,
		Issuer:       "corp-idp",
		Subject:      "subject-must-not-leak",
		DisplayName:  "Ada",
		Status:       storepb.ExternalAccountStatus_EXTERNAL_ACCOUNT_STATUS_ACTIVE,
		LoginEnabled: true,
		LinkedAt:     linkedAt,
	})
	require.Equal(t, v1pb.ExternalProvider_EXTERNAL_PROVIDER_IDP, view.GetProvider())
	require.Equal(t, "idps/corp-idp", view.GetIdp())
	require.NotContains(t, view.String(), "subject-must-not-leak")
}

func TestExternalIdentityConflictToV1CarriesNoRawPlatformIdentifiers(t *testing.T) {
	t.Parallel()

	principalID := int32(101)
	firstSeen := time.Date(2026, 12, 22, 4, 0, 0, 0, time.UTC)
	lastSeen := firstSeen.Add(time.Hour)
	conflict := externalIdentityConflictToV1("ws1", &store.ExternalIdentityConflictMessage{
		Kind:              storepb.ExternalIdentityConflictKind_EXTERNAL_IDENTITY_CONFLICT_KIND_ALIAS_STABLE_MISMATCH,
		ChannelResourceID: "chan2",
		PrincipalID:       &principalID,
		AliasKind:         "open_id",
		Reason:            "alias_stable_mismatch",
		Occurrences:       3,
		FirstSeenAt:       firstSeen,
		LastSeenAt:        lastSeen,
	})
	require.Equal(t, "workspaces/ws1/qualityAgentChannels/chan2", conflict.GetChannel())
	require.Equal(t, "users/101", conflict.GetPrincipal())
	require.Equal(t, "open_id", conflict.GetAliasKind())
	require.Equal(t, "alias_stable_mismatch", conflict.GetReason())
	require.Equal(t, int32(3), conflict.GetOccurrences())
	require.Equal(t, timestamppb.New(firstSeen), conflict.GetFirstSeenAt())
	require.Equal(t, timestamppb.New(lastSeen), conflict.GetLastSeenAt())
	require.Equal(t, v1pb.ExternalIdentityConflictKind_EXTERNAL_IDENTITY_CONFLICT_KIND_ALIAS_STABLE_MISMATCH, conflict.GetKind())
}

func TestExternalAccountStoreErrorMapsLastLoginGuard(t *testing.T) {
	t.Parallel()

	require.NoError(t, externalAccountStoreError(nil))
	require.Equal(t, connect.CodeFailedPrecondition,
		connect.CodeOf(externalAccountStoreError(store.ErrLastLoginMethod)))
	require.Equal(t, connect.CodeInvalidArgument,
		connect.CodeOf(externalAccountStoreError(common.Errorf(common.Invalid, "bad input"))))
	require.Equal(t, connect.CodeNotFound,
		connect.CodeOf(externalAccountStoreError(common.Errorf(common.NotFound, "missing"))))
	require.Equal(t, connect.CodeAlreadyExists,
		connect.CodeOf(externalAccountStoreError(common.Errorf(common.Conflict, "taken"))))
	require.Equal(t, connect.CodeInternal,
		connect.CodeOf(externalAccountStoreError(errors.New("storage down"))))
}
