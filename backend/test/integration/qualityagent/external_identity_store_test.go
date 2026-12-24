//go:build integration

package qualityagent

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	apiv1 "github.com/Ranxy/metaxisdata/backend/api/v1"
	"github.com/Ranxy/metaxisdata/backend/component/agentim"
	"github.com/Ranxy/metaxisdata/backend/component/externalidentity"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func externalTestWorkspaceID(t *testing.T) string {
	t.Helper()
	id, err := testEnv.Store.GetWorkspaceID(context.Background())
	require.NoError(t, err)
	return id
}

func externalTestSender(openID, unionID, tenant string) externalidentity.Sender {
	return externalidentity.Sender{
		Provider:  storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU,
		Issuer:    tenant,
		Subject:   unionID,
		AliasKind: externalidentity.AliasKindOpenID,
		Alias:     openID,
	}
}

// newExternalTestChannel creates an enabled, unbound channel whose issuer is
// already frozen as tenant_it. Tests that need a linkable channel use
// newAgentChannelForOwner instead.
func newExternalTestChannel(t *testing.T, label string) *store.QualityAgentChannelMessage {
	t.Helper()
	ctx := context.Background()
	sequence := fixtureSequence.Add(1)
	channel, err := testEnv.Store.CreateQualityAgentChannel(ctx, &store.CreateQualityAgentChannelInput{
		WorkspaceID: externalTestWorkspaceID(t),
		Provider:    storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_FEISHU,
		DisplayName: fmt.Sprintf("External identity %s %d", label, sequence),
		AppID:       fmt.Sprintf("cli_ext_%s_%d", label, sequence),
		AppSecret:   "ext-identity-channel-secret",
		Status:      storepb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_ENABLED,
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = testEnv.Store.DeleteQualityAgentChannel(context.Background(), channel.ResourceID)
	})
	_, err = testEnv.Store.EnsureQualityAgentChannelIssuer(ctx, channel.ID, imChannelIssuer)
	require.NoError(t, err)
	channel, err = testEnv.Store.GetQualityAgentChannelByID(ctx, channel.ID)
	require.NoError(t, err)
	return channel
}

func newExternalTestLinkCode(t *testing.T, principalID int32) *store.ExternalLinkCodeMessage {
	t.Helper()
	code, err := testEnv.Store.CreateExternalLinkCode(context.Background(), &store.CreateExternalLinkCodeInput{
		WorkspaceID: externalTestWorkspaceID(t),
		PrincipalID: principalID,
		Provider:    storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU,
	})
	require.NoError(t, err)
	return code
}

func externalCodeUsed(t *testing.T, code string) bool {
	t.Helper()
	var usedAt sql.NullTime
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(context.Background(),
		`SELECT used_at FROM external_link_code WHERE code = $1`, code).Scan(&usedAt))
	return usedAt.Valid
}

func externalCodeSuperseded(t *testing.T, code string) bool {
	t.Helper()
	var supersededAt sql.NullTime
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(context.Background(),
		`SELECT superseded_at FROM external_link_code WHERE code = $1`, code).Scan(&supersededAt))
	return supersededAt.Valid
}

func externalRecognizedChannelIDs(channels []store.ExternalAccountChannel) []int64 {
	ids := make([]int64, 0, len(channels))
	for _, channel := range channels {
		ids = append(ids, channel.ChannelID)
	}
	return ids
}

// A link on one channel resolves on another channel of the same issuer, and a
// sender whose issuer disagrees with the frozen channel fails closed and records
// a conflict.
func TestExternalIdentityLinkAndCrossChannelResolution(t *testing.T) {
	ctx := context.Background()
	owner := newIntegrationMember(t, "ext-owner", "External Owner")
	ownerID := int32(owner.ID)
	channelA := newAgentChannelForOwner(t, ownerID, "ext-a")
	channelB := newAgentChannelForOwner(t, ownerID, "ext-b")
	openID := fmt.Sprintf("ou_ext_a_%d", fixtureSequence.Add(1))
	unionID := fmt.Sprintf("on_ext_%d", fixtureSequence.Add(1))

	code := newExternalTestLinkCode(t, ownerID)
	linked, err := testEnv.Store.ConsumeExternalLinkCode(ctx, &store.ExternalLinkConsumeInput{
		Channel: channelA,
		Sender:  externalTestSender(openID, unionID, "tenant_it"),
		Code:    code.Code,
	})
	require.NoError(t, err)
	require.Equal(t, store.ExternalLinkConsumeLinked, linked.Outcome)
	require.True(t, linked.LinkedNow)
	require.Equal(t, ownerID, linked.PrincipalID)
	require.Equal(t, "External Owner", linked.PrincipalName)
	require.Equal(t, "tenant_it", linked.Issuer)
	require.True(t, externalCodeUsed(t, code.Code))

	account, err := testEnv.Store.GetExternalAccountByResourceID(ctx, linked.AccountResourceID)
	require.NoError(t, err)
	require.NotNil(t, account)
	require.Equal(t, storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU, account.Provider)
	require.Equal(t, "tenant_it", account.Issuer)
	require.Equal(t, unionID, account.Subject)
	require.False(t, account.LoginEnabled, "a link code never enables sign-in")
	require.True(t, account.RecognitionEnabled)
	require.Equal(t, storepb.ExternalRecognitionSource_EXTERNAL_RECOGNITION_SOURCE_LINK_CODE, account.RecognitionSource)

	// Both channels of the issuer are already recognized through the stable key,
	// before any message lazily creates the second alias (D1).
	earlyAccounts, err := testEnv.Store.ListExternalAccountsByPrincipal(ctx, ownerID)
	require.NoError(t, err)
	require.Len(t, earlyAccounts, 1)
	require.Contains(t, externalRecognizedChannelIDs(earlyAccounts[0].RecognizedChannels), channelA.ID)
	require.Contains(t, externalRecognizedChannelIDs(earlyAccounts[0].RecognizedChannels), channelB.ID)
	earlyLinks, err := testEnv.Store.ListExternalChannelLinksByPrincipal(ctx, ownerID)
	require.NoError(t, err)
	require.Contains(t, earlyLinks, channelA.ID)
	require.Contains(t, earlyLinks, channelB.ID)

	// Another channel of the same issuer lazily creates an observed alias.
	observed, err := testEnv.Store.ResolveExternalIdentity(ctx, &store.ExternalResolveInput{
		Channel: channelB,
		Sender:  externalTestSender(fmt.Sprintf("ou_ext_b_%d", fixtureSequence.Add(1)), unionID, "tenant_it"),
	})
	require.NoError(t, err)
	require.Equal(t, externalidentity.StatusLinked, observed.Status)
	require.Equal(t, externalidentity.ActionCreateAlias, observed.Action)
	require.Equal(t, ownerID, observed.PrincipalID)

	// A sender that carries only the stable key is recognized without inventing
	// an empty channel alias row.
	stableOnly, err := testEnv.Store.ResolveExternalIdentity(ctx, &store.ExternalResolveInput{
		Channel: channelB,
		Sender: externalidentity.Sender{
			Provider:  storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU,
			Issuer:    "tenant_it",
			Subject:   unionID,
			AliasKind: externalidentity.AliasKindOpenID,
		},
	})
	require.NoError(t, err)
	require.Equal(t, externalidentity.StatusLinked, stableOnly.Status)
	require.Equal(t, externalidentity.ActionNone, stableOnly.Action)
	require.Equal(t, ownerID, stableOnly.PrincipalID)
	var emptyAliases int
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM external_identifier WHERE account_id = $1 AND alias = ''`,
		account.ID).Scan(&emptyAliases))
	require.Zero(t, emptyAliases, "a stable-only sender must not create an empty channel alias")

	accounts, err := testEnv.Store.ListExternalAccountsByPrincipal(ctx, ownerID)
	require.NoError(t, err)
	require.Len(t, accounts, 1)
	require.Contains(t, externalRecognizedChannelIDs(accounts[0].RecognizedChannels), channelA.ID)
	require.Contains(t, externalRecognizedChannelIDs(accounts[0].RecognizedChannels), channelB.ID)
	links, err := testEnv.Store.ListExternalChannelLinksByPrincipal(ctx, ownerID)
	require.NoError(t, err)
	require.Contains(t, links, channelA.ID)
	require.Contains(t, links, channelB.ID)
	require.Equal(t, "External Owner", links[channelA.ID].DisplayName)

	// An issuer mismatch fails closed and records a runtime conflict.
	conflicted, err := testEnv.Store.ResolveExternalIdentity(ctx, &store.ExternalResolveInput{
		Channel: channelA,
		Sender:  externalTestSender(openID, unionID, "tenant_other"),
	})
	require.NoError(t, err)
	require.Equal(t, externalidentity.StatusConflict, conflicted.Status)
	require.Equal(t, externalidentity.ReasonIssuerMismatch, conflicted.Reason)
	conflicts, err := testEnv.Store.ListExternalIdentityConflicts(ctx, externalTestWorkspaceID(t), 50, 0)
	require.NoError(t, err)
	require.NotEmpty(t, conflicts)
	found := false
	for _, conflict := range conflicts {
		if conflict.Kind == storepb.ExternalIdentityConflictKind_EXTERNAL_IDENTITY_CONFLICT_KIND_ALIAS_ISSUER_MISMATCH &&
			conflict.Reason == externalidentity.ReasonIssuerMismatch &&
			conflict.ChannelResourceID == channelA.ResourceID {
			found = true
			break
		}
	}
	require.True(t, found, "the issuer mismatch must be queryable as a runtime conflict")

	// Turning recognition off revokes the account and its cross-channel aliases.
	disabled, err := testEnv.Store.SetExternalAccountRecognition(ctx, &store.SetExternalAccountRecognitionInput{
		PrincipalID: ownerID,
		ResourceID:  linked.AccountResourceID,
		Enabled:     false,
	})
	require.NoError(t, err)
	require.NotNil(t, disabled)
	remaining, err := testEnv.Store.ListExternalAccountsByPrincipal(ctx, ownerID)
	require.NoError(t, err)
	require.Empty(t, remaining)
	afterDisable, err := testEnv.Store.ResolveExternalIdentity(ctx, &store.ExternalResolveInput{
		Channel: channelA,
		Sender:  externalTestSender(openID, unionID, "tenant_it"),
	})
	require.NoError(t, err)
	require.Equal(t, externalidentity.StatusUnlinked, afterDisable.Status)
}

// A used, superseded or expired code is refused before occupancy; an already
// linked sender never burns a valid code and a conflicting active link never
// consumes it.
func TestExternalIdentityLinkCodeOccupancyExpiry(t *testing.T) {
	ctx := context.Background()
	owner := newIntegrationMember(t, "ext-occupancy-owner", "Occupancy Owner")
	other := newIntegrationMember(t, "ext-occupancy-other", "Occupancy Other")
	channel := newAgentChannelForOwner(t, int32(owner.ID), "ext-occupancy")
	openID := fmt.Sprintf("ou_occ_%d", fixtureSequence.Add(1))
	unionID := fmt.Sprintf("on_occ_%d", fixtureSequence.Add(1))

	first := newExternalTestLinkCode(t, int32(owner.ID))
	linked, err := testEnv.Store.ConsumeExternalLinkCode(ctx, &store.ExternalLinkConsumeInput{
		Channel: channel, Sender: externalTestSender(openID, unionID, "tenant_it"), Code: first.Code,
	})
	require.NoError(t, err)
	require.True(t, linked.LinkedNow)

	// Same sender, new code for the same user: confirm linked without consuming.
	again := newExternalTestLinkCode(t, int32(owner.ID))
	already, err := testEnv.Store.ConsumeExternalLinkCode(ctx, &store.ExternalLinkConsumeInput{
		Channel: channel, Sender: externalTestSender(openID, unionID, "tenant_it"), Code: again.Code,
	})
	require.NoError(t, err)
	require.Equal(t, store.ExternalLinkConsumeAlreadyLinked, already.Outcome)
	require.False(t, already.LinkedNow)
	require.False(t, externalCodeUsed(t, again.Code))

	// A second open id for the same stable account on the same channel replaces
	// the principal's existing channel alias instead of colliding with it.
	replacementCode := newExternalTestLinkCode(t, int32(owner.ID))
	replacementOpenID := fmt.Sprintf("ou_occ_replacement_%d", fixtureSequence.Add(1))
	replaced, err := testEnv.Store.ConsumeExternalLinkCode(ctx, &store.ExternalLinkConsumeInput{
		Channel: channel,
		Sender:  externalTestSender(replacementOpenID, unionID, "tenant_it"),
		Code:    replacementCode.Code,
	})
	require.NoError(t, err)
	require.True(t, replaced.LinkedNow)
	require.Equal(t, linked.AccountID, replaced.AccountID, "the stable account stays the same")

	// Another user's code against the same active alias is a conflict and is not burned.
	conflictCode := newExternalTestLinkCode(t, int32(other.ID))
	_, err = testEnv.Store.ConsumeExternalLinkCode(ctx, &store.ExternalLinkConsumeInput{
		Channel: channel, Sender: externalTestSender(replacementOpenID, unionID, "tenant_it"), Code: conflictCode.Code,
	})
	require.ErrorIs(t, err, store.ErrExternalIdentityConflict)
	require.False(t, externalCodeUsed(t, conflictCode.Code))

	// An expired code reports expiry and is not consumed.
	expired := newExternalTestLinkCode(t, int32(other.ID))
	_, err = testEnv.Store.GetDB().ExecContext(ctx,
		`UPDATE external_link_code SET expires_at = NOW() - interval '1 minute' WHERE code = $1`, expired.Code)
	require.NoError(t, err)
	_, err = testEnv.Store.ConsumeExternalLinkCode(ctx, &store.ExternalLinkConsumeInput{
		Channel: channel,
		Sender:  externalTestSender(fmt.Sprintf("ou_exp_%d", fixtureSequence.Add(1)), fmt.Sprintf("on_exp_%d", fixtureSequence.Add(1)), "tenant_it"),
		Code:    expired.Code,
	})
	require.ErrorIs(t, err, store.ErrExternalLinkCodeExpired)
	require.False(t, externalCodeUsed(t, expired.Code))

	// A used code is invalid for a sender who is not already linked.
	_, err = testEnv.Store.ConsumeExternalLinkCode(ctx, &store.ExternalLinkConsumeInput{
		Channel: channel,
		Sender:  externalTestSender(fmt.Sprintf("ou_used_%d", fixtureSequence.Add(1)), fmt.Sprintf("on_used_%d", fixtureSequence.Add(1)), "tenant_it"),
		Code:    first.Code,
	})
	require.ErrorIs(t, err, store.ErrExternalLinkCodeInvalid)

	// An invalid code is refused even when its sender is already linked to the
	// code's principal: expiry and use win over the already-linked receipt.
	expiredOwner := newExternalTestLinkCode(t, int32(owner.ID))
	_, err = testEnv.Store.GetDB().ExecContext(ctx,
		`UPDATE external_link_code SET expires_at = NOW() - interval '1 minute' WHERE code = $1`, expiredOwner.Code)
	require.NoError(t, err)
	_, err = testEnv.Store.ConsumeExternalLinkCode(ctx, &store.ExternalLinkConsumeInput{
		Channel: channel, Sender: externalTestSender(openID, unionID, "tenant_it"), Code: expiredOwner.Code,
	})
	require.ErrorIs(t, err, store.ErrExternalLinkCodeExpired)
	_, err = testEnv.Store.ConsumeExternalLinkCode(ctx, &store.ExternalLinkConsumeInput{
		Channel: channel, Sender: externalTestSender(openID, unionID, "tenant_it"), Code: first.Code,
	})
	require.ErrorIs(t, err, store.ErrExternalLinkCodeInvalid)
}

// Soft delete revokes recognition, channel aliases, owner p2p bindings and
// unused link codes; Undelete does not revive a recognition-only account and
// another principal may bind the same external identity afterwards.
func TestExternalIdentityDeleteRevokesOwnerP2P(t *testing.T) {
	ctx := context.Background()
	fixture := newChannelFixture(t)
	ownerID := int32(fixture.owner.ID)
	p2p, err := testEnv.Store.GetQualityAgentActiveP2PBinding(ctx, fixture.conversation.ID)
	require.NoError(t, err)
	require.NotNil(t, p2p)
	unused := newExternalTestLinkCode(t, ownerID)

	deleted := true
	_, err = testEnv.Store.UpdateUser(ctx, fixture.owner, &store.UpdateUserMessage{Delete: &deleted})
	require.NoError(t, err)
	accounts, err := testEnv.Store.ListExternalAccountsByPrincipal(ctx, ownerID)
	require.NoError(t, err)
	require.Empty(t, accounts)
	p2p, err = testEnv.Store.GetQualityAgentActiveP2PBinding(ctx, fixture.conversation.ID)
	require.NoError(t, err)
	require.Nil(t, p2p, "soft delete must revoke the owned agents' owner p2p bindings in the same transaction")
	require.True(t, externalCodeSuperseded(t, unused.Code), "soft delete must revoke unused link codes")

	// Undelete restores the principal but never the recognition-only account.
	restored := false
	_, err = testEnv.Store.UpdateUser(ctx, fixture.owner, &store.UpdateUserMessage{Delete: &restored})
	require.NoError(t, err)
	accounts, err = testEnv.Store.ListExternalAccountsByPrincipal(ctx, ownerID)
	require.NoError(t, err)
	require.Empty(t, accounts)

	// The revoked account key can be bound by a new principal.
	member := newIntegrationMember(t, "ext-rebind", "Rebind Member")
	memberCode := newExternalTestLinkCode(t, int32(member.ID))
	rebound, err := testEnv.Store.ConsumeExternalLinkCode(ctx, &store.ExternalLinkConsumeInput{
		Channel: fixture.channel,
		Sender:  externalTestSender(fixture.openID, fixture.ownerUnionID, "tenant_it"),
		Code:    memberCode.Code,
	})
	require.NoError(t, err)
	require.Equal(t, member.ID, int(rebound.PrincipalID))
	require.True(t, rebound.LinkedNow)
}

func TestExternalIdentityChannelIssuerFreezesAndRejectsMismatch(t *testing.T) {
	ctx := context.Background()
	channel := newExternalTestChannel(t, "issuer")
	issuer, err := testEnv.Store.EnsureQualityAgentChannelIssuer(ctx, channel.ID, "tenant_it")
	require.NoError(t, err)
	require.Equal(t, "tenant_it", issuer)
	_, err = testEnv.Store.EnsureQualityAgentChannelIssuer(ctx, channel.ID, "tenant_other")
	require.ErrorIs(t, err, store.ErrQualityAgentChannelIssuerMismatch)
	newChannelFixture(t)
	providers, err := testEnv.Store.ListLinkableExternalProviders(ctx, externalTestWorkspaceID(t))
	require.NoError(t, err)
	require.Contains(t, providers, storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU)
}

// A credential change revokes the channel's old aliases but keeps the external
// account, and deleting the channel keeps the account for its other channels. A
// same-issuer new app observes the stable key again lazily.
func TestExternalIdentityChannelCredentialChangeAndDeleteKeepAccount(t *testing.T) {
	ctx := context.Background()
	owner := newIntegrationMember(t, "ext-channel-life", "Channel Life Owner")
	ownerID := int32(owner.ID)
	channel := newAgentChannelForOwner(t, ownerID, "ext-life")
	openID := fmt.Sprintf("ou_life_%d", fixtureSequence.Add(1))
	unionID := fmt.Sprintf("on_life_%d", fixtureSequence.Add(1))
	code := newExternalTestLinkCode(t, ownerID)
	linked, err := testEnv.Store.ConsumeExternalLinkCode(ctx, &store.ExternalLinkConsumeInput{
		Channel: channel,
		Sender:  externalTestSender(openID, unionID, "tenant_it"),
		Code:    code.Code,
	})
	require.NoError(t, err)
	require.True(t, linked.LinkedNow)

	newAppID := fmt.Sprintf("cli_ext_life_changed_%d", fixtureSequence.Add(1))
	newSecret := "ext-life-new-secret"
	updated, err := testEnv.Store.UpdateQualityAgentChannel(ctx, &store.UpdateQualityAgentChannelInput{
		ResourceID: channel.ResourceID,
		AppID:      &newAppID,
		AppSecret:  &newSecret,
	})
	require.NoError(t, err)
	require.Equal(t, newAppID, updated.AppID)
	require.Empty(t, updated.TenantKey, "a credential change clears the issuer for re-capture")

	accounts, err := testEnv.Store.ListExternalAccountsByPrincipal(ctx, ownerID)
	require.NoError(t, err)
	require.Len(t, accounts, 1)
	require.NotContains(t, externalRecognizedChannelIDs(accounts[0].RecognizedChannels), channel.ID,
		"the old app's aliases are revoked and its issuer is cleared")

	_, err = testEnv.Store.EnsureQualityAgentChannelIssuer(ctx, channel.ID, "tenant_it")
	require.NoError(t, err)
	reloaded, err := testEnv.Store.GetQualityAgentChannelByID(ctx, channel.ID)
	require.NoError(t, err)
	newOpenID := fmt.Sprintf("ou_life_new_%d", fixtureSequence.Add(1))
	observed, err := testEnv.Store.ResolveExternalIdentity(ctx, &store.ExternalResolveInput{
		Channel: reloaded,
		Sender:  externalTestSender(newOpenID, unionID, "tenant_it"),
	})
	require.NoError(t, err)
	require.Equal(t, externalidentity.StatusLinked, observed.Status)
	require.Equal(t, externalidentity.ActionCreateAlias, observed.Action)
	require.Equal(t, ownerID, observed.PrincipalID)

	require.NoError(t, testEnv.Store.DeleteQualityAgentChannel(ctx, channel.ResourceID))
	accounts, err = testEnv.Store.ListExternalAccountsByPrincipal(ctx, ownerID)
	require.NoError(t, err)
	require.Len(t, accounts, 1, "deleting a channel keeps the external account")
	require.NotContains(t, externalRecognizedChannelIDs(accounts[0].RecognizedChannels), channel.ID)
}

// The bridge's link audit is written through DataQualityService; it names the
// channel, product user and account resource but never a platform identifier.
func TestExternalLinkAuditNamesProductResourcesOnly(t *testing.T) {
	ctx := context.Background()
	service := apiv1.NewDataQualityService(testEnv.Store, nil, nil, nil, nil, nil, nil, nil, nil)
	workspaceID := externalTestWorkspaceID(t)
	require.NoError(t, service.RecordImLinkAudit(ctx, agentim.ImLinkAuditEvent{
		ChannelID:         77,
		ChannelResourceID: "chan77",
		WorkspaceID:       workspaceID,
		PrincipalID:       101,
		AccountResourceID: "extacct7",
		Provider:          storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU,
	}))
	var (
		method, user, channel, account, source, raw string
	)
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx, `
		SELECT payload->>'method', payload->>'user',
		       payload->'request'->>'channel', payload->'request'->>'account',
		       payload->'request'->>'source', payload::text
		FROM audit_log
		WHERE payload->>'method' = 'qualityAgent/imLink'
		ORDER BY id DESC LIMIT 1`).Scan(&method, &user, &channel, &account, &source, &raw))
	require.Equal(t, "qualityAgent/imLink", method)
	require.Equal(t, "users/101", user)
	require.Equal(t, "workspaces/"+workspaceID+"/qualityAgentChannels/chan77", channel)
	require.Equal(t, "users/101/externalAccounts/extacct7", account)
	require.Equal(t, "link_code", source)
	require.NotContains(t, raw, "ou_")
	require.NotContains(t, raw, "on_")
}

// Rotating a channel's credentials must revoke the old app's owner p2p binding
// and cancel its pending owner outbound; the external account survives for other
// channels.
func TestExternalIdentityCredentialChangeRevokesOwnerP2P(t *testing.T) {
	ctx := context.Background()
	fixture := newChannelFixture(t)
	ownerID := int32(fixture.owner.ID)
	p2p, err := testEnv.Store.GetQualityAgentActiveP2PBinding(ctx, fixture.conversation.ID)
	require.NoError(t, err)
	require.NotNil(t, p2p)

	newAppID := fmt.Sprintf("cli_ext_rotate_%d", fixtureSequence.Add(1))
	newSecret := "ext-rotate-secret"
	updated, err := testEnv.Store.UpdateQualityAgentChannel(ctx, &store.UpdateQualityAgentChannelInput{
		ResourceID: fixture.channel.ResourceID,
		AppID:      &newAppID,
		AppSecret:  &newSecret,
	})
	require.NoError(t, err)
	require.Equal(t, newAppID, updated.AppID)
	p2p, err = testEnv.Store.GetQualityAgentActiveP2PBinding(ctx, fixture.conversation.ID)
	require.NoError(t, err)
	require.Nil(t, p2p, "credential rotation must revoke the old app's owner p2p binding")
	accounts, err := testEnv.Store.ListExternalAccountsByPrincipal(ctx, ownerID)
	require.NoError(t, err)
	require.NotEmpty(t, accounts, "the external account survives credential rotation")
}
