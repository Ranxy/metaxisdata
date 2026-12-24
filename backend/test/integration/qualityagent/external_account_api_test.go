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
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/Ranxy/metaxisdata/backend/common"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// The user-level external account RPCs are exercised over HTTP so self-service,
// administrator widening, the final-login guard and the provider availability
// rule are verified at the API boundary.
func TestExternalAccountServiceSelfAndAdminAPI(t *testing.T) {
	require.NotNil(t, testEnv)
	ctx := context.Background()
	httpClient := &http.Client{Timeout: 30 * time.Second}
	accountsClient := v1connect.NewExternalAccountServiceClient(httpClient, testEnv.BaseURL)
	users := v1connect.NewUserServiceClient(httpClient, testEnv.BaseURL)

	const password = "Integration-Password-1!"
	createMember := func(label string) (string, int32, string) {
		email := fmt.Sprintf("itqa-ext-api-%s-%d@example.com", label, fixtureSequence.Add(1))
		created, err := users.CreateUser(ctx, withToken(testEnv.AdminToken(), &v1pb.CreateUserRequest{
			User: &v1pb.User{
				Email:    email,
				Title:    "External API " + label,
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

	channel := newAgentChannelForOwner(t, memberID, "ext-api")
	openID := fmt.Sprintf("ou_ext_api_%d", fixtureSequence.Add(1))
	unionID := fmt.Sprintf("on_ext_api_%d", fixtureSequence.Add(1))

	// An ordinary member can read and initialize their own account list. The
	// channel bound to their agent makes Feishu redeemable.
	listed, err := accountsClient.ListExternalAccounts(ctx, withToken(memberToken, &v1pb.ListExternalAccountsRequest{Parent: memberName}))
	require.NoError(t, err)
	require.Empty(t, listed.Msg.GetExternalAccounts())
	require.Contains(t, listed.Msg.GetLinkableProviders(), v1pb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU)

	// A member cannot read or create a code for another user's accounts.
	_, err = accountsClient.ListExternalAccounts(ctx, withToken(memberToken, &v1pb.ListExternalAccountsRequest{Parent: otherName}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	_, err = accountsClient.CreateLinkCode(ctx, withToken(memberToken, &v1pb.CreateLinkCodeRequest{
		Parent: otherName, Provider: v1pb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU,
	}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	// Create a link code through the RPC and redeem it in a DM.
	code, err := accountsClient.CreateLinkCode(ctx, withToken(memberToken, &v1pb.CreateLinkCodeRequest{
		Parent: memberName, Provider: v1pb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU,
	}))
	require.NoError(t, err)
	require.Equal(t, "link "+code.Msg.GetCode(), code.Msg.GetLinkCommand())
	_, err = testEnv.Store.ConsumeExternalLinkCode(ctx, &store.ExternalLinkConsumeInput{
		Channel: channel,
		Sender:  channelImSender(openID, unionID),
		Code:    code.Msg.GetCode(),
	})
	require.NoError(t, err)

	listed, err = accountsClient.ListExternalAccounts(ctx, withToken(memberToken, &v1pb.ListExternalAccountsRequest{Parent: memberName}))
	require.NoError(t, err)
	require.Len(t, listed.Msg.GetExternalAccounts(), 1)
	account := listed.Msg.GetExternalAccounts()[0]
	require.Equal(t, v1pb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU, account.GetProvider())
	require.Equal(t, v1pb.ExternalAccountStatus_EXTERNAL_ACCOUNT_STATUS_ACTIVE, account.GetStatus())
	require.False(t, account.GetLoginEnabled(), "a link code establishes recognition only")
	require.True(t, account.GetRecognitionEnabled())
	require.Equal(t, v1pb.ExternalRecognitionSource_EXTERNAL_RECOGNITION_SOURCE_LINK_CODE, account.GetRecognitionSource())
	require.NotEmpty(t, account.GetRecognizedChannels())

	// An administrator may read the account; another member may not widen.
	_, err = accountsClient.ListExternalAccounts(ctx, withToken(otherToken, &v1pb.ListExternalAccountsRequest{Parent: memberName}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	adminList, err := accountsClient.ListExternalAccounts(ctx, withToken(testEnv.AdminToken(), &v1pb.ListExternalAccountsRequest{Parent: memberName}))
	require.NoError(t, err)
	require.Len(t, adminList.Msg.GetExternalAccounts(), 1)

	// Another member cannot change or delete it.
	_, err = accountsClient.UpdateExternalAccount(ctx, withToken(otherToken, &v1pb.UpdateExternalAccountRequest{
		ExternalAccount: &v1pb.ExternalAccount{Name: account.GetName(), LoginEnabled: true},
		UpdateMask:      &fieldmaskpb.FieldMask{Paths: []string{"login_enabled"}},
	}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	_, err = accountsClient.DeleteExternalAccount(ctx, withToken(otherToken, &v1pb.DeleteExternalAccountRequest{Name: account.GetName()}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	// The user enables sign-in on the linked account.
	updated, err := accountsClient.UpdateExternalAccount(ctx, withToken(memberToken, &v1pb.UpdateExternalAccountRequest{
		ExternalAccount: &v1pb.ExternalAccount{Name: account.GetName(), LoginEnabled: true},
		UpdateMask:      &fieldmaskpb.FieldMask{Paths: []string{"login_enabled"}},
	}))
	require.NoError(t, err)
	require.True(t, updated.Msg.GetLoginEnabled())

	// With no password on the account, disabling or deleting its only sign-in
	// method is refused.
	_, err = testEnv.Store.GetDB().ExecContext(ctx, `UPDATE principal SET password_set = FALSE WHERE id = $1`, memberID)
	require.NoError(t, err)
	_, err = accountsClient.UpdateExternalAccount(ctx, withToken(memberToken, &v1pb.UpdateExternalAccountRequest{
		ExternalAccount: &v1pb.ExternalAccount{Name: account.GetName(), LoginEnabled: false},
		UpdateMask:      &fieldmaskpb.FieldMask{Paths: []string{"login_enabled"}},
	}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "disabling the last sign-in method must be refused")
	_, err = accountsClient.DeleteExternalAccount(ctx, withToken(testEnv.AdminToken(), &v1pb.DeleteExternalAccountRequest{Name: account.GetName()}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "deleting the last sign-in method must be refused")
	_, err = testEnv.Store.GetDB().ExecContext(ctx, `UPDATE principal SET password_set = TRUE WHERE id = $1`, memberID)
	require.NoError(t, err)

	// An administrator may turn recognition off for another user's account.
	recognitionOff, err := accountsClient.UpdateExternalAccount(ctx, withToken(testEnv.AdminToken(), &v1pb.UpdateExternalAccountRequest{
		ExternalAccount: &v1pb.ExternalAccount{Name: account.GetName(), RecognitionEnabled: false},
		UpdateMask:      &fieldmaskpb.FieldMask{Paths: []string{"recognition_enabled"}},
	}))
	require.NoError(t, err)
	require.False(t, recognitionOff.Msg.GetRecognitionEnabled())
	require.Empty(t, recognitionOff.Msg.GetRecognizedChannels())
	require.True(t, recognitionOff.Msg.GetLoginEnabled(), "sign-in survives turning recognition off")

	// Deleting the account removes it; the user can link a fresh one afterwards.
	_, err = accountsClient.DeleteExternalAccount(ctx, withToken(testEnv.AdminToken(), &v1pb.DeleteExternalAccountRequest{Name: account.GetName()}))
	require.NoError(t, err)
	listed, err = accountsClient.ListExternalAccounts(ctx, withToken(memberToken, &v1pb.ListExternalAccountsRequest{Parent: memberName}))
	require.NoError(t, err)
	require.Empty(t, listed.Msg.GetExternalAccounts())

	// An unsupported provider is invalid; a supported provider with no bound
	// channel is a failed precondition (Feishu is the only channel provider).
	_, err = accountsClient.CreateLinkCode(ctx, withToken(memberToken, &v1pb.CreateLinkCodeRequest{
		Parent: memberName, Provider: v1pb.ExternalProvider_EXTERNAL_PROVIDER_UNSPECIFIED,
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	// The conflict report is administrator-only and accepts a page token.
	_, err = accountsClient.ListExternalIdentityConflicts(ctx, withToken(memberToken, &v1pb.ListExternalIdentityConflictsRequest{
		Parent: "workspaces/-",
	}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	conflicts, err := accountsClient.ListExternalIdentityConflicts(ctx, withToken(testEnv.AdminToken(), &v1pb.ListExternalIdentityConflictsRequest{
		Parent: "workspaces/-", PageSize: 10,
	}))
	require.NoError(t, err)
	require.NotNil(t, conflicts.Msg)
}

// Multi-path capability updates evaluate the last-login guard and the revoke
// rule against one final snapshot, and a generic OAuth2 account cannot gain
// Agent recognition through the API.
func TestExternalAccountServiceMultiPathAndIDPRecognition(t *testing.T) {
	require.NotNil(t, testEnv)
	ctx := context.Background()
	httpClient := &http.Client{Timeout: 30 * time.Second}
	accountsClient := v1connect.NewExternalAccountServiceClient(httpClient, testEnv.BaseURL)
	users := v1connect.NewUserServiceClient(httpClient, testEnv.BaseURL)

	const password = "Integration-Password-1!"
	email := fmt.Sprintf("itqa-ext-multi-%d@example.com", fixtureSequence.Add(1))
	created, err := users.CreateUser(ctx, withToken(testEnv.AdminToken(), &v1pb.CreateUserRequest{
		User: &v1pb.User{
			Email:    email,
			Title:    "External Multi",
			Password: password,
			UserType: v1pb.UserType_END_USER,
		},
	}))
	require.NoError(t, err)
	memberID, err := common.GetUserID(created.Msg.GetName())
	require.NoError(t, err)
	memberToken, err := testEnv.LoginAs(ctx, email, password)
	require.NoError(t, err)

	channel := newAgentChannelForOwner(t, int32(memberID), "ext-multi")
	openID := fmt.Sprintf("ou_ext_multi_%d", fixtureSequence.Add(1))
	unionID := fmt.Sprintf("on_ext_multi_%d", fixtureSequence.Add(1))
	code, err := accountsClient.CreateLinkCode(ctx, withToken(memberToken, &v1pb.CreateLinkCodeRequest{
		Parent: created.Msg.GetName(), Provider: v1pb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU,
	}))
	require.NoError(t, err)
	_, err = testEnv.Store.ConsumeExternalLinkCode(ctx, &store.ExternalLinkConsumeInput{
		Channel: channel,
		Sender:  channelImSender(openID, unionID),
		Code:    code.Msg.GetCode(),
	})
	require.NoError(t, err)
	listed, err := accountsClient.ListExternalAccounts(ctx, withToken(memberToken, &v1pb.ListExternalAccountsRequest{
		Parent: created.Msg.GetName(),
	}))
	require.NoError(t, err)
	require.Len(t, listed.Msg.GetExternalAccounts(), 1)
	accountName := listed.Msg.GetExternalAccounts()[0].GetName()

	// Enabling sign-in and recognition together keeps the account active.
	updated, err := accountsClient.UpdateExternalAccount(ctx, withToken(memberToken, &v1pb.UpdateExternalAccountRequest{
		ExternalAccount: &v1pb.ExternalAccount{
			Name:               accountName,
			LoginEnabled:       true,
			RecognitionEnabled: true,
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"login_enabled", "recognition_enabled"}},
	}))
	require.NoError(t, err)
	require.True(t, updated.Msg.GetLoginEnabled())
	require.True(t, updated.Msg.GetRecognitionEnabled())

	// Turning recognition off while keeping sign-in leaves the account active.
	recognitionOff, err := accountsClient.UpdateExternalAccount(ctx, withToken(memberToken, &v1pb.UpdateExternalAccountRequest{
		ExternalAccount: &v1pb.ExternalAccount{Name: accountName, RecognitionEnabled: false},
		UpdateMask:      &fieldmaskpb.FieldMask{Paths: []string{"recognition_enabled"}},
	}))
	require.NoError(t, err)
	require.False(t, recognitionOff.Msg.GetRecognitionEnabled())
	require.True(t, recognitionOff.Msg.GetLoginEnabled())

	// Turning sign-in off while turning recognition on in the same update must
	// evaluate the final state: recognition keeps the account alive.
	updated, err = accountsClient.UpdateExternalAccount(ctx, withToken(memberToken, &v1pb.UpdateExternalAccountRequest{
		ExternalAccount: &v1pb.ExternalAccount{
			Name:               accountName,
			LoginEnabled:       false,
			RecognitionEnabled: true,
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"login_enabled", "recognition_enabled"}},
	}))
	require.NoError(t, err)
	require.False(t, updated.Msg.GetLoginEnabled())
	require.True(t, updated.Msg.GetRecognitionEnabled())
	require.Equal(t, v1pb.ExternalAccountStatus_EXTERNAL_ACCOUNT_STATUS_ACTIVE, updated.Msg.GetStatus())

	// Turning both off in one update revokes the account once and reports
	// success, not a NotFound from a second write against the revoked row.
	revoked, err := accountsClient.UpdateExternalAccount(ctx, withToken(memberToken, &v1pb.UpdateExternalAccountRequest{
		ExternalAccount: &v1pb.ExternalAccount{
			Name:               accountName,
			LoginEnabled:       false,
			RecognitionEnabled: false,
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"login_enabled", "recognition_enabled"}},
	}))
	require.NoError(t, err)
	require.False(t, revoked.Msg.GetLoginEnabled())
	require.False(t, revoked.Msg.GetRecognitionEnabled())
	require.Equal(t, v1pb.ExternalAccountStatus_EXTERNAL_ACCOUNT_STATUS_REVOKED, revoked.Msg.GetStatus())

	// A generic OAuth2 external account is never recognized by an agent bot.
	resourceID := fmt.Sprintf("idpacct%d", fixtureSequence.Add(1))
	subject := fmt.Sprintf("idp-subject-%d", fixtureSequence.Add(1))
	var idpAccountID int64
	err = testEnv.Store.GetDB().QueryRowContext(ctx, `
		INSERT INTO external_account
			(resource_id, principal_id, provider, issuer, subject, display_name, status, login_enabled, linked_at)
		VALUES ($1, $2, 2, 'corp-idp', $3, 'IDP User', 1, TRUE, now())
		RETURNING id`, resourceID, memberID, subject).Scan(&idpAccountID)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = testEnv.Store.GetDB().ExecContext(context.Background(), `DELETE FROM external_account WHERE id = $1`, idpAccountID)
	})
	_, err = accountsClient.UpdateExternalAccount(ctx, withToken(memberToken, &v1pb.UpdateExternalAccountRequest{
		ExternalAccount: &v1pb.ExternalAccount{
			Name:               common.FormatExternalAccount(memberID, resourceID),
			RecognitionEnabled: true,
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"recognition_enabled"}},
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err),
		"generic OAuth2 accounts have no recognition surface")
}

// A self-service caller whose account still carries an OAuth-generated
// placeholder may replace the address and set a first password without a
// current password or the users.update permission.
func TestUpdateUserSelfServiceGeneratedEmailAndFirstPassword(t *testing.T) {
	require.NotNil(t, testEnv)
	ctx := context.Background()
	httpClient := &http.Client{Timeout: 30 * time.Second}
	users := v1connect.NewUserServiceClient(httpClient, testEnv.BaseURL)

	const (
		password    = "Integration-Password-1!"
		newPassword = "First-Pass-2!"
	)
	email := fmt.Sprintf("itqa-self-%d@example.com", fixtureSequence.Add(1))
	placeholder := fmt.Sprintf("oauth-feishu-%d@users.metaxisdata.invalid", fixtureSequence.Add(1))
	created, err := users.CreateUser(ctx, withToken(testEnv.AdminToken(), &v1pb.CreateUserRequest{
		User: &v1pb.User{
			Email:    email,
			Title:    "Self Service",
			Password: password,
			UserType: v1pb.UserType_END_USER,
		},
	}))
	require.NoError(t, err)
	id, err := common.GetUserID(created.Msg.GetName())
	require.NoError(t, err)
	token, err := testEnv.LoginAs(ctx, email, password)
	require.NoError(t, err)

	// Simulate the state an OAuth-created account starts in.
	_, err = testEnv.Store.GetDB().ExecContext(ctx,
		`UPDATE principal SET email = $2, email_generated = TRUE, password_set = FALSE WHERE id = $1`,
		id, placeholder)
	require.NoError(t, err)

	updated, err := users.UpdateUser(ctx, withToken(token, &v1pb.UpdateUserRequest{
		User: &v1pb.User{
			Name:     created.Msg.GetName(),
			Email:    email,
			Password: newPassword,
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"email", "password"}},
	}))
	require.NoError(t, err)
	require.Equal(t, email, updated.Msg.GetEmail())
	require.False(t, updated.Msg.GetEmailGenerated())
	require.True(t, updated.Msg.GetPasswordSet())

	_, err = testEnv.LoginAs(ctx, email, newPassword)
	require.NoError(t, err, "the first password and replaced address must allow a password sign-in")
}
