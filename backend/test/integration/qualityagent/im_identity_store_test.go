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
	"github.com/Ranxy/metaxisdata/backend/component/imidentity"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func imTestWorkspaceID(t *testing.T) string {
	t.Helper()
	id, err := testEnv.Store.GetWorkspaceID(context.Background())
	require.NoError(t, err)
	return id
}

func imTestSender(openID, unionID, tenant string) imidentity.Sender {
	return imidentity.Sender{
		Key: imidentity.IdentityKey{
			Provider: storepb.ImProvider_IM_PROVIDER_FEISHU,
			Issuer:   tenant,
			Subject:  unionID,
		},
		AliasKind: imidentity.AliasKindOpenID,
		Alias:     openID,
	}
}

func newImTestChannel(t *testing.T, label string) *store.QualityAgentChannelMessage {
	t.Helper()
	ctx := context.Background()
	sequence := fixtureSequence.Add(1)
	channel, err := testEnv.Store.CreateQualityAgentChannel(ctx, &store.CreateQualityAgentChannelInput{
		WorkspaceID: imTestWorkspaceID(t),
		Provider:    storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_FEISHU,
		DisplayName: fmt.Sprintf("IM identity %s %d", label, sequence),
		AppID:       fmt.Sprintf("cli_im_%s_%d", label, sequence),
		AppSecret:   "im-identity-channel-secret",
		Status:      storepb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_ENABLED,
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = testEnv.Store.DeleteQualityAgentChannel(context.Background(), channel.ResourceID)
	})
	_, err = testEnv.Store.EnsureQualityAgentChannelIssuer(ctx, channel.ID, "tenant_it")
	require.NoError(t, err)
	channel, err = testEnv.Store.GetQualityAgentChannelByID(ctx, channel.ID)
	require.NoError(t, err)
	return channel
}

func newImTestLinkCode(t *testing.T, principalID int32, channel *store.QualityAgentChannelMessage) *store.ImLinkCodeMessage {
	t.Helper()
	code, err := testEnv.Store.CreateImLinkCode(context.Background(), &store.CreateImLinkCodeInput{
		WorkspaceID: imTestWorkspaceID(t),
		PrincipalID: principalID,
		Provider:    storepb.ImProvider_IM_PROVIDER_FEISHU,
		TargetChannelID: func() *int64 {
			if channel == nil {
				return nil
			}
			value := channel.ID
			return &value
		}(),
	})
	require.NoError(t, err)
	return code
}

func imCodeUsed(t *testing.T, code string) bool {
	t.Helper()
	var usedAt sql.NullTime
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(context.Background(),
		`SELECT used_at FROM im_link_code WHERE code = $1`, code).Scan(&usedAt))
	return usedAt.Valid
}

func imCodeSuperseded(t *testing.T, code string) bool {
	t.Helper()
	var supersededAt sql.NullTime
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(context.Background(),
		`SELECT superseded_at FROM im_link_code WHERE code = $1`, code).Scan(&supersededAt))
	return supersededAt.Valid
}

func imRecognizedChannelIDs(channels []store.ImAccountChannel) []int64 {
	ids := make([]int64, 0, len(channels))
	for _, channel := range channels {
		ids = append(ids, channel.ChannelID)
	}
	return ids
}

// A link on one channel resolves on another channel of the same issuer, and the
// fallback account upgrades once an event supplies a stable subject.
func TestImIdentityLinkAndCrossChannelResolution(t *testing.T) {
	ctx := context.Background()
	owner := newIntegrationMember(t, "im-owner", "IM Owner")
	channelA := newImTestChannel(t, "a")
	channelB := newImTestChannel(t, "b")
	openID := fmt.Sprintf("ou_im_a_%d", fixtureSequence.Add(1))
	unionID := fmt.Sprintf("on_im_%d", fixtureSequence.Add(1))

	// First link has no subject: it must stay app-scoped fallback.
	code, err := testEnv.Store.CreateImLinkCode(ctx, &store.CreateImLinkCodeInput{
		WorkspaceID: imTestWorkspaceID(t),
		PrincipalID: int32(owner.ID),
		Provider:    storepb.ImProvider_IM_PROVIDER_FEISHU,
	})
	require.NoError(t, err)
	linked, err := testEnv.Store.ConsumeImLinkCode(ctx, &store.ImLinkConsumeInput{
		Channel: channelA,
		Sender:  imTestSender(openID, "", "tenant_it"),
		Code:    code.Code,
	})
	require.NoError(t, err)
	require.Equal(t, store.ImLinkConsumeLinked, linked.Outcome)
	require.True(t, linked.LinkedNow)
	require.Equal(t, int32(owner.ID), linked.PrincipalID)
	require.Equal(t, "IM Owner", linked.PrincipalName)
	require.Equal(t, "tenant_it/app:"+channelA.AppID, linked.Issuer)
	require.True(t, imCodeUsed(t, code.Code))

	// An event carrying a stable subject upgrades the fallback account.
	upgraded, err := testEnv.Store.ResolveImIdentity(ctx, &store.ImResolveInput{
		Channel: channelA,
		Sender:  imTestSender(openID, unionID, "tenant_it"),
	})
	require.NoError(t, err)
	require.Equal(t, imidentity.StatusLinked, upgraded.Status)
	require.Equal(t, imidentity.ActionUpgradeFallback, upgraded.Action)
	require.Equal(t, int32(owner.ID), upgraded.PrincipalID)
	account, err := testEnv.Store.GetImAccountByResourceID(ctx, linked.AccountResourceID)
	require.NoError(t, err)
	require.NotNil(t, account)
	require.Equal(t, storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_STABLE, account.SubjectKind)
	require.Equal(t, "tenant_it", account.Issuer)
	require.Equal(t, unionID, account.Subject)

	// The same-issuer channel is already recognized through the stable key,
	// before any message lazily creates its alias (D1).
	earlyAccounts, err := testEnv.Store.ListImAccountsByPrincipal(ctx, int32(owner.ID))
	require.NoError(t, err)
	require.Len(t, earlyAccounts, 1)
	require.Contains(t, imRecognizedChannelIDs(earlyAccounts[0].RecognizedChannels), channelB.ID)
	earlyLinks, err := testEnv.Store.ListImChannelLinksByPrincipal(ctx, int32(owner.ID))
	require.NoError(t, err)
	require.Contains(t, earlyLinks, channelB.ID)

	// Another channel of the same issuer lazily creates an observed alias.
	observed, err := testEnv.Store.ResolveImIdentity(ctx, &store.ImResolveInput{
		Channel: channelB,
		Sender:  imTestSender("ou_im_b_"+fmt.Sprintf("%d", fixtureSequence.Add(1)), unionID, "tenant_it"),
	})
	require.NoError(t, err)
	require.Equal(t, imidentity.StatusLinked, observed.Status)
	require.Equal(t, imidentity.ActionCreateAlias, observed.Action)
	require.Equal(t, int32(owner.ID), observed.PrincipalID)

	accounts, err := testEnv.Store.ListImAccountsByPrincipal(ctx, int32(owner.ID))
	require.NoError(t, err)
	require.Len(t, accounts, 1)
	require.Contains(t, imRecognizedChannelIDs(accounts[0].RecognizedChannels), channelA.ID)
	require.Contains(t, imRecognizedChannelIDs(accounts[0].RecognizedChannels), channelB.ID)
	links, err := testEnv.Store.ListImChannelLinksByPrincipal(ctx, int32(owner.ID))
	require.NoError(t, err)
	require.Contains(t, links, channelA.ID)
	require.Contains(t, links, channelB.ID)
	require.Equal(t, "IM Owner", links[channelA.ID].DisplayName)

	// An issuer mismatch fails closed and records a runtime conflict.
	conflicted, err := testEnv.Store.ResolveImIdentity(ctx, &store.ImResolveInput{
		Channel: channelA,
		Sender:  imTestSender(openID, unionID, "tenant_other"),
	})
	require.NoError(t, err)
	require.Equal(t, imidentity.StatusConflict, conflicted.Status)
	require.Equal(t, imidentity.ReasonIssuerMismatch, conflicted.Reason)
	conflicts, err := testEnv.Store.ListImIdentityConflicts(ctx, imTestWorkspaceID(t), 20, 0)
	require.NoError(t, err)
	require.NotEmpty(t, conflicts)
	found := false
	for _, conflict := range conflicts {
		if conflict.Kind == storepb.ImIdentityConflictKind_IM_IDENTITY_CONFLICT_KIND_ALIAS_STABLE_MISMATCH &&
			conflict.Reason == imidentity.ReasonIssuerMismatch &&
			conflict.ChannelResourceID == channelA.ResourceID {
			found = true
			break
		}
	}
	require.True(t, found, "the issuer mismatch must be queryable as a runtime conflict")

	// Unlinking the account revokes its cross-channel aliases and recognition.
	unlinked, err := testEnv.Store.UnlinkImAccount(ctx, &store.UnlinkImAccountInput{
		PrincipalID:       int32(owner.ID),
		AccountResourceID: linked.AccountResourceID,
	})
	require.NoError(t, err)
	require.NotNil(t, unlinked)
	require.Equal(t, storepb.ImAccountStatus_IM_ACCOUNT_STATUS_REVOKED, unlinked.Status)
	require.Empty(t, func() []*store.ImAccountMessage {
		remaining, listErr := testEnv.Store.ListImAccountsByPrincipal(ctx, int32(owner.ID))
		require.NoError(t, listErr)
		return remaining
	}())
	afterUnlink, err := testEnv.Store.ResolveImIdentity(ctx, &store.ImResolveInput{
		Channel: channelA,
		Sender:  imTestSender(openID, unionID, "tenant_it"),
	})
	require.NoError(t, err)
	require.Equal(t, imidentity.StatusUnlinked, afterUnlink.Status)
}

// Occupancy comes before consuming a code: an already-linked sender never burns
// a code, a conflicting active link never consumes it, and expiry/used errors are
// distinguished.
func TestImIdentityLinkCodeOccupancyExpiryAndTargeting(t *testing.T) {
	ctx := context.Background()
	owner := newIntegrationMember(t, "im-occupancy-owner", "Occupancy Owner")
	other := newIntegrationMember(t, "im-occupancy-other", "Occupancy Other")
	channel := newImTestChannel(t, "occupancy")
	otherChannel := newImTestChannel(t, "occupancy-other")
	openID := fmt.Sprintf("ou_occ_%d", fixtureSequence.Add(1))
	unionID := fmt.Sprintf("on_occ_%d", fixtureSequence.Add(1))

	first := newImTestLinkCode(t, int32(owner.ID), nil)
	linked, err := testEnv.Store.ConsumeImLinkCode(ctx, &store.ImLinkConsumeInput{
		Channel: channel, Sender: imTestSender(openID, unionID, "tenant_it"), Code: first.Code,
	})
	require.NoError(t, err)
	require.True(t, linked.LinkedNow)

	// Same sender, new code for the same user: confirm linked without consuming.
	again := newImTestLinkCode(t, int32(owner.ID), nil)
	already, err := testEnv.Store.ConsumeImLinkCode(ctx, &store.ImLinkConsumeInput{
		Channel: channel, Sender: imTestSender(openID, unionID, "tenant_it"), Code: again.Code,
	})
	require.NoError(t, err)
	require.Equal(t, store.ImLinkConsumeAlreadyLinked, already.Outcome)
	require.False(t, already.LinkedNow)
	require.False(t, imCodeUsed(t, again.Code))

	// A second open id for the same account on the same channel replaces the
	// principal's existing channel alias instead of colliding with it.
	replacementCode := newImTestLinkCode(t, int32(owner.ID), nil)
	replacementOpenID := fmt.Sprintf("ou_occ_replacement_%d", fixtureSequence.Add(1))
	replaced, err := testEnv.Store.ConsumeImLinkCode(ctx, &store.ImLinkConsumeInput{
		Channel: channel,
		Sender:  imTestSender(replacementOpenID, unionID, "tenant_it"),
		Code:    replacementCode.Code,
	})
	require.NoError(t, err)
	require.True(t, replaced.LinkedNow)
	require.Equal(t, linked.AccountID, replaced.AccountID, "the stable account stays the same")

	// Another user's code against the same active alias is a conflict and is not burned.
	conflictCode := newImTestLinkCode(t, int32(other.ID), nil)
	_, err = testEnv.Store.ConsumeImLinkCode(ctx, &store.ImLinkConsumeInput{
		Channel: channel, Sender: imTestSender(replacementOpenID, unionID, "tenant_it"), Code: conflictCode.Code,
	})
	require.ErrorIs(t, err, store.ErrImIdentityConflict)
	require.False(t, imCodeUsed(t, conflictCode.Code))

	// Target channel narrowing rejects another channel without consuming the code.
	narrow := newImTestLinkCode(t, int32(other.ID), channel)
	_, err = testEnv.Store.ConsumeImLinkCode(ctx, &store.ImLinkConsumeInput{
		Channel: otherChannel,
		Sender:  imTestSender(fmt.Sprintf("ou_narrow_%d", fixtureSequence.Add(1)), fmt.Sprintf("on_narrow_%d", fixtureSequence.Add(1)), "tenant_it"),
		Code:    narrow.Code,
	})
	require.ErrorIs(t, err, store.ErrImLinkCodeInvalid)
	require.False(t, imCodeUsed(t, narrow.Code))

	// An expired code reports expiry.
	expired := newImTestLinkCode(t, int32(other.ID), nil)
	_, err = testEnv.Store.GetDB().ExecContext(ctx,
		`UPDATE im_link_code SET expires_at = NOW() - interval '1 minute' WHERE code = $1`, expired.Code)
	require.NoError(t, err)
	_, err = testEnv.Store.ConsumeImLinkCode(ctx, &store.ImLinkConsumeInput{
		Channel: channel,
		Sender:  imTestSender(fmt.Sprintf("ou_exp_%d", fixtureSequence.Add(1)), fmt.Sprintf("on_exp_%d", fixtureSequence.Add(1)), "tenant_it"),
		Code:    expired.Code,
	})
	require.ErrorIs(t, err, store.ErrImLinkCodeExpired)
	require.False(t, imCodeUsed(t, expired.Code))

	// A used code is invalid for a sender who is not already linked.
	_, err = testEnv.Store.ConsumeImLinkCode(ctx, &store.ImLinkConsumeInput{
		Channel: channel,
		Sender:  imTestSender(fmt.Sprintf("ou_used_%d", fixtureSequence.Add(1)), fmt.Sprintf("on_used_%d", fixtureSequence.Add(1)), "tenant_it"),
		Code:    first.Code,
	})
	require.ErrorIs(t, err, store.ErrImLinkCodeInvalid)
}

func TestImIdentityLinkCodeGenerationIsRateLimited(t *testing.T) {
	ctx := context.Background()
	member := newIntegrationMember(t, "im-rate", "Rate Member")
	for range store.ImLinkCodeCreateLimit {
		code, err := testEnv.Store.CreateImLinkCode(ctx, &store.CreateImLinkCodeInput{
			WorkspaceID: imTestWorkspaceID(t),
			PrincipalID: int32(member.ID),
			Provider:    storepb.ImProvider_IM_PROVIDER_FEISHU,
		})
		require.NoError(t, err)
		require.Len(t, code.Code, store.ImLinkCodeLength)
	}
	_, err := testEnv.Store.CreateImLinkCode(ctx, &store.CreateImLinkCodeInput{
		WorkspaceID: imTestWorkspaceID(t),
		PrincipalID: int32(member.ID),
		Provider:    storepb.ImProvider_IM_PROVIDER_FEISHU,
	})
	require.ErrorIs(t, err, store.ErrImLinkCodeRateLimited)
}

// Unlink and soft delete revoke owner p2p bindings; Undelete does not revive an
// IM link, and another principal may bind the same IM account afterwards.
func TestImIdentityUnlinkAndDeleteRevokeOwnerP2P(t *testing.T) {
	ctx := context.Background()
	fixture := newChannelFixture(t)
	openID := fmt.Sprintf("ou_im_unlink_%d", fixtureSequence.Add(1))
	unionID := fmt.Sprintf("on_im_unlink_%d", fixtureSequence.Add(1))
	linkCode := newImTestLinkCode(t, int32(fixture.owner.ID), nil)
	linked, err := testEnv.Store.ConsumeImLinkCode(ctx, &store.ImLinkConsumeInput{
		Channel: fixture.channel,
		Sender:  imTestSender(openID, unionID, "tenant_it"),
		Code:    linkCode.Code,
	})
	require.NoError(t, err)
	require.True(t, linked.LinkedNow)
	p2p, err := testEnv.Store.GetQualityAgentActiveP2PBinding(ctx, fixture.conversation.ID)
	require.NoError(t, err)
	require.NotNil(t, p2p)

	unlinked, err := testEnv.Store.UnlinkImAccount(ctx, &store.UnlinkImAccountInput{
		PrincipalID:       int32(fixture.owner.ID),
		AccountResourceID: linked.AccountResourceID,
	})
	require.NoError(t, err)
	require.NotNil(t, unlinked)
	p2p, err = testEnv.Store.GetQualityAgentActiveP2PBinding(ctx, fixture.conversation.ID)
	require.NoError(t, err)
	require.Nil(t, p2p, "unlinking the owner's account must revoke the channel's owner p2p binding")

	// Rebind, then soft-delete the owner in one transaction.
	rebind := newImTestLinkCode(t, int32(fixture.owner.ID), nil)
	linked, err = testEnv.Store.ConsumeImLinkCode(ctx, &store.ImLinkConsumeInput{
		Channel: fixture.channel,
		Sender:  imTestSender(openID, unionID, "tenant_it"),
		Code:    rebind.Code,
	})
	require.NoError(t, err)
	require.True(t, linked.LinkedNow)
	_, err = testEnv.Store.EnsureQualityAgentP2PBinding(ctx, &store.EnsureQualityAgentP2PBindingInput{
		ConversationID: fixture.conversation.ID,
		ChannelID:      fixture.channel.ID,
		ExternalChatID: fmt.Sprintf("oc_it_im_delete_%d", fixtureSequence.Add(1)),
		TenantKey:      "tenant_it",
	})
	require.NoError(t, err)
	unused := newImTestLinkCode(t, int32(fixture.owner.ID), nil)
	deleted := true
	_, err = testEnv.Store.UpdateUser(ctx, fixture.owner, &store.UpdateUserMessage{Delete: &deleted})
	require.NoError(t, err)
	accounts, err := testEnv.Store.ListImAccountsByPrincipal(ctx, int32(fixture.owner.ID))
	require.NoError(t, err)
	require.Empty(t, accounts)
	p2p, err = testEnv.Store.GetQualityAgentActiveP2PBinding(ctx, fixture.conversation.ID)
	require.NoError(t, err)
	require.Nil(t, p2p, "soft delete must revoke the owned agents' owner p2p bindings in the same transaction")
	require.True(t, imCodeSuperseded(t, unused.Code), "soft delete must revoke unused link codes")

	// Undelete restores the principal but never the IM link.
	restored := false
	_, err = testEnv.Store.UpdateUser(ctx, fixture.owner, &store.UpdateUserMessage{Delete: &restored})
	require.NoError(t, err)
	accounts, err = testEnv.Store.ListImAccountsByPrincipal(ctx, int32(fixture.owner.ID))
	require.NoError(t, err)
	require.Empty(t, accounts)

	// The revoked account key can be bound by a new principal.
	member := newIntegrationMember(t, "im-rebind", "Rebind Member")
	memberCode := newImTestLinkCode(t, int32(member.ID), nil)
	rebound, err := testEnv.Store.ConsumeImLinkCode(ctx, &store.ImLinkConsumeInput{
		Channel: fixture.channel,
		Sender:  imTestSender(openID, unionID, "tenant_it"),
		Code:    memberCode.Code,
	})
	require.NoError(t, err)
	require.Equal(t, member.ID, int(rebound.PrincipalID))
	require.True(t, rebound.LinkedNow)
	require.NotEqual(t, linked.AccountResourceID, rebound.AccountResourceID)
}

func TestImIdentityChannelIssuerFreezesAndRejectsMismatch(t *testing.T) {
	ctx := context.Background()
	channel := newImTestChannel(t, "issuer")
	issuer, err := testEnv.Store.EnsureQualityAgentChannelIssuer(ctx, channel.ID, "tenant_it")
	require.NoError(t, err)
	require.Equal(t, "tenant_it", issuer)
	_, err = testEnv.Store.EnsureQualityAgentChannelIssuer(ctx, channel.ID, "tenant_other")
	require.ErrorIs(t, err, store.ErrQualityAgentChannelIssuerMismatch)
	newChannelFixture(t)
	providers, err := testEnv.Store.ListLinkableImProviders(ctx, imTestWorkspaceID(t))
	require.NoError(t, err)
	require.Contains(t, providers, storepb.ImProvider_IM_PROVIDER_FEISHU)
}

// A credential change revokes the channel's old aliases but keeps the
// user-level account, and deleting the channel keeps the account for its other
// channels. A same-issuer new app observes the stable key again lazily.
func TestImIdentityChannelCredentialChangeAndDeleteKeepAccount(t *testing.T) {
	ctx := context.Background()
	owner := newIntegrationMember(t, "im-channel-life", "Channel Life Owner")
	channel := newImTestChannel(t, "life")
	openID := fmt.Sprintf("ou_life_%d", fixtureSequence.Add(1))
	unionID := fmt.Sprintf("on_life_%d", fixtureSequence.Add(1))
	code := newImTestLinkCode(t, int32(owner.ID), nil)
	linked, err := testEnv.Store.ConsumeImLinkCode(ctx, &store.ImLinkConsumeInput{
		Channel: channel,
		Sender:  imTestSender(openID, unionID, "tenant_it"),
		Code:    code.Code,
	})
	require.NoError(t, err)
	require.True(t, linked.LinkedNow)

	newAppID := fmt.Sprintf("cli_im_life_changed_%d", fixtureSequence.Add(1))
	newSecret := "im-life-new-secret"
	updated, err := testEnv.Store.UpdateQualityAgentChannel(ctx, &store.UpdateQualityAgentChannelInput{
		ResourceID: channel.ResourceID,
		AppID:      &newAppID,
		AppSecret:  &newSecret,
	})
	require.NoError(t, err)
	require.Equal(t, newAppID, updated.AppID)
	require.Empty(t, updated.TenantKey, "a credential change clears the issuer for re-capture")

	accounts, err := testEnv.Store.ListImAccountsByPrincipal(ctx, int32(owner.ID))
	require.NoError(t, err)
	require.Len(t, accounts, 1)
	require.NotContains(t, imRecognizedChannelIDs(accounts[0].RecognizedChannels), channel.ID,
		"the old app's aliases are revoked and its issuer is cleared")

	_, err = testEnv.Store.EnsureQualityAgentChannelIssuer(ctx, channel.ID, "tenant_it")
	require.NoError(t, err)
	reloaded, err := testEnv.Store.GetQualityAgentChannelByID(ctx, channel.ID)
	require.NoError(t, err)
	newOpenID := fmt.Sprintf("ou_life_new_%d", fixtureSequence.Add(1))
	observed, err := testEnv.Store.ResolveImIdentity(ctx, &store.ImResolveInput{
		Channel: reloaded,
		Sender:  imTestSender(newOpenID, unionID, "tenant_it"),
	})
	require.NoError(t, err)
	require.Equal(t, imidentity.StatusLinked, observed.Status)
	require.Equal(t, imidentity.ActionCreateAlias, observed.Action)
	require.Equal(t, int32(owner.ID), observed.PrincipalID)

	require.NoError(t, testEnv.Store.DeleteQualityAgentChannel(ctx, channel.ResourceID))
	accounts, err = testEnv.Store.ListImAccountsByPrincipal(ctx, int32(owner.ID))
	require.NoError(t, err)
	require.Len(t, accounts, 1, "deleting a channel keeps the user-level account")
	require.NotContains(t, imRecognizedChannelIDs(accounts[0].RecognizedChannels), channel.ID)
}

// The bridge's link audit is written through DataQualityService; it names the
// channel, product user and account resource but never a platform identifier.
func TestImLinkAuditNamesProductResourcesOnly(t *testing.T) {
	ctx := context.Background()
	service := apiv1.NewDataQualityService(testEnv.Store, nil, nil, nil, nil, nil, nil, nil, nil)
	workspaceID := imTestWorkspaceID(t)
	require.NoError(t, service.RecordImLinkAudit(ctx, agentim.ImLinkAuditEvent{
		ChannelID:         77,
		ChannelResourceID: "chan77",
		WorkspaceID:       workspaceID,
		PrincipalID:       101,
		AccountResourceID: "imacct7",
		Provider:          storepb.ImProvider_IM_PROVIDER_FEISHU,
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
	require.Equal(t, "users/101/imAccounts/imacct7", account)
	require.Equal(t, "dm_code", source)
	require.NotContains(t, raw, "ou_")
	require.NotContains(t, raw, "on_")
}

// Rotating a channel's credentials must revoke the old app's owner p2p binding
// and cancel its pending owner outbound; the user account survives for other
// channels.
func TestImIdentityCredentialChangeRevokesOwnerP2P(t *testing.T) {
	ctx := context.Background()
	fixture := newChannelFixture(t)
	p2p, err := testEnv.Store.GetQualityAgentActiveP2PBinding(ctx, fixture.conversation.ID)
	require.NoError(t, err)
	require.NotNil(t, p2p)

	newAppID := fmt.Sprintf("cli_im_rotate_%d", fixtureSequence.Add(1))
	newSecret := "im-rotate-secret"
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
	accounts, err := testEnv.Store.ListImAccountsByPrincipal(ctx, int32(fixture.owner.ID))
	require.NoError(t, err)
	require.NotEmpty(t, accounts, "the user-level account survives credential rotation")
}
