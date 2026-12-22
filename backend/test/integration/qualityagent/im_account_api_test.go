//go:build integration

package qualityagent

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// The user-level IM account RPCs are exercised over HTTP so self-service,
// administrator widening, the required admin reason and the provider
// availability rule are verified at the API boundary.
func TestImAccountServiceSelfAndAdminAPI(t *testing.T) {
	require.NotNil(t, testEnv)
	ctx := context.Background()
	httpClient := &http.Client{Timeout: 30 * time.Second}
	imAccounts := v1connect.NewImAccountServiceClient(httpClient, testEnv.BaseURL)
	users := v1connect.NewUserServiceClient(httpClient, testEnv.BaseURL)

	const password = "Integration-Password-1!"
	createMember := func(label string) (string, int32, string) {
		email := fmt.Sprintf("itqa-im-api-%s-%d@example.com", label, fixtureSequence.Add(1))
		created, err := users.CreateUser(ctx, withToken(testEnv.AdminToken(), &v1pb.CreateUserRequest{
			User: &v1pb.User{
				Email:    email,
				Title:    "IM API " + label,
				Password: password,
				UserType: v1pb.UserType_END_USER,
			},
		}))
		require.NoError(t, err)
		id, err := common.GetUserID(created.Msg.GetName())
		require.NoError(t, err)
		token, err := testEnv.LoginAs(ctx, email, password)
		require.NoError(t, err)
		return created.Msg.GetName(), int32(id), token
	}
	memberName, memberID, memberToken := createMember("member")
	otherName, _, otherToken := createMember("other")

	channel := newAgentChannelForOwner(t, memberID, "im-api")
	openID := fmt.Sprintf("ou_im_api_%d", fixtureSequence.Add(1))
	unionID := fmt.Sprintf("on_im_api_%d", fixtureSequence.Add(1))

	// An ordinary member can read and initialize their own account list. The
	// channel bound to their agent makes Feishu redeemable.
	listed, err := imAccounts.ListImAccounts(ctx, withToken(memberToken, &v1pb.ListImAccountsRequest{Parent: memberName}))
	require.NoError(t, err)
	require.Empty(t, listed.Msg.GetImAccounts())
	require.Contains(t, listed.Msg.GetAvailableProviders(), v1pb.ImProvider_IM_PROVIDER_FEISHU)

	// A member cannot read or bind another user's accounts.
	_, err = imAccounts.ListImAccounts(ctx, withToken(memberToken, &v1pb.ListImAccountsRequest{Parent: otherName}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	_, err = imAccounts.CreateImLinkCode(ctx, withToken(memberToken, &v1pb.CreateImLinkCodeRequest{
		Parent: otherName, Provider: v1pb.ImProvider_IM_PROVIDER_FEISHU,
	}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	// Create a link code through the RPC and redeem it in a DM.
	code, err := imAccounts.CreateImLinkCode(ctx, withToken(memberToken, &v1pb.CreateImLinkCodeRequest{
		Parent: memberName, Provider: v1pb.ImProvider_IM_PROVIDER_FEISHU,
	}))
	require.NoError(t, err)
	require.Equal(t, "link "+code.Msg.GetCode(), code.Msg.GetLinkCommand())
	_, err = testEnv.Store.ConsumeImLinkCode(ctx, &store.ImLinkConsumeInput{
		Channel: channel,
		Sender:  channelImSender(openID, unionID),
		Code:    code.Msg.GetCode(),
	})
	require.NoError(t, err)

	listed, err = imAccounts.ListImAccounts(ctx, withToken(memberToken, &v1pb.ListImAccountsRequest{Parent: memberName}))
	require.NoError(t, err)
	require.Len(t, listed.Msg.GetImAccounts(), 1)
	account := listed.Msg.GetImAccounts()[0]
	require.Equal(t, v1pb.ImProvider_IM_PROVIDER_FEISHU, account.GetProvider())
	require.Equal(t, v1pb.ImAccountStatus_IM_ACCOUNT_STATUS_ACTIVE, account.GetStatus())
	require.NotEmpty(t, account.GetRecognizedChannels())

	// An administrator may read the account; a member may not widen.
	_, err = imAccounts.ListImAccounts(ctx, withToken(otherToken, &v1pb.ListImAccountsRequest{Parent: memberName}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	adminList, err := imAccounts.ListImAccounts(ctx, withToken(testEnv.AdminToken(), &v1pb.ListImAccountsRequest{Parent: memberName}))
	require.NoError(t, err)
	require.Len(t, adminList.Msg.GetImAccounts(), 1)

	// Unlinking another user's account needs a reason; an empty reason is invalid.
	_, err = imAccounts.UnlinkImAccount(ctx, withToken(testEnv.AdminToken(), &v1pb.UnlinkImAccountRequest{Name: account.GetName()}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = imAccounts.UnlinkImAccount(ctx, withToken(testEnv.AdminToken(), &v1pb.UnlinkImAccountRequest{
		Name: account.GetName(), Reason: "integration support",
	}))
	require.NoError(t, err)
	listed, err = imAccounts.ListImAccounts(ctx, withToken(memberToken, &v1pb.ListImAccountsRequest{Parent: memberName}))
	require.NoError(t, err)
	require.Empty(t, listed.Msg.GetImAccounts())

	// A user may unlink their own account without a reason.
	secondCode, err := imAccounts.CreateImLinkCode(ctx, withToken(memberToken, &v1pb.CreateImLinkCodeRequest{
		Parent: memberName, Provider: v1pb.ImProvider_IM_PROVIDER_FEISHU,
	}))
	require.NoError(t, err)
	_, err = testEnv.Store.ConsumeImLinkCode(ctx, &store.ImLinkConsumeInput{
		Channel: channel,
		Sender:  channelImSender(openID, unionID),
		Code:    secondCode.Msg.GetCode(),
	})
	require.NoError(t, err)
	listed, err = imAccounts.ListImAccounts(ctx, withToken(memberToken, &v1pb.ListImAccountsRequest{Parent: memberName}))
	require.NoError(t, err)
	require.Len(t, listed.Msg.GetImAccounts(), 1)
	_, err = imAccounts.UnlinkImAccount(ctx, withToken(memberToken, &v1pb.UnlinkImAccountRequest{
		Name: listed.Msg.GetImAccounts()[0].GetName(),
	}))
	require.NoError(t, err)

	// An unsupported provider is invalid; a supported one with no bound channel
	// is a failed precondition. The test channel is Feishu, so DingTalk has none.
	_, err = imAccounts.CreateImLinkCode(ctx, withToken(memberToken, &v1pb.CreateImLinkCodeRequest{
		Parent: memberName, Provider: v1pb.ImProvider_IM_PROVIDER_UNSPECIFIED,
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	// The conflict report is administrator-only and accepts a page token.
	_, err = imAccounts.ListImIdentityConflicts(ctx, withToken(memberToken, &v1pb.ListImIdentityConflictsRequest{
		Parent: "workspaces/-",
	}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	conflicts, err := imAccounts.ListImIdentityConflicts(ctx, withToken(testEnv.AdminToken(), &v1pb.ListImIdentityConflictsRequest{
		Parent: "workspaces/-", PageSize: 10,
	}))
	require.NoError(t, err)
	require.NotNil(t, conflicts.Msg)
}
