package state

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

func TestOAuthFlowIsSingleUseAndBrowserBound(t *testing.T) {
	t.Parallel()

	store := newOAuthFlowStore()
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	flow, browserSecret, err := store.Create(OAuthFlowInput{
		IDPResourceID: "idps/feishu",
		Provider:      storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU,
		Intent:        OAuthIntentLogin,
		Redirect:      "/lineage",
		CodeVerifier:  "verifier",
	}, now)
	require.NoError(t, err)
	require.NotEmpty(t, flow.State)
	require.NotEmpty(t, browserSecret)
	require.Equal(t, now.Add(OAuthFlowTTL), flow.ExpiresAt)
	require.NotEqual(t, browserSecret, flow.BrowserSecretHash, "only the digest is stored")

	// A wrong browser is refused without consuming the flow, so forwarding a
	// callback URL cannot cancel the legitimate browser's sign-in.
	_, err = store.Consume(flow.State, "another-browser", now.Add(time.Second))
	require.ErrorIs(t, err, ErrOAuthFlowBrowserMismatch)

	consumed, err := store.Consume(flow.State, browserSecret, now.Add(time.Second))
	require.NoError(t, err)
	require.Equal(t, flow.State, consumed.State)
	require.Equal(t, "verifier", consumed.CodeVerifier)
	require.Equal(t, "idps/feishu", consumed.IDPResourceID)

	_, err = store.Consume(flow.State, browserSecret, now.Add(2*time.Second))
	require.ErrorIs(t, err, ErrOAuthFlowNotFound, "a state can be used only once")
	_, err = store.Consume("never-issued", browserSecret, now)
	require.ErrorIs(t, err, ErrOAuthFlowNotFound)
}

func TestOAuthFlowExpires(t *testing.T) {
	t.Parallel()

	store := newOAuthFlowStore()
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	flow, browserSecret, err := store.Create(OAuthFlowInput{
		IDPResourceID: "idps/feishu",
		Provider:      storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU,
		Intent:        OAuthIntentLogin,
	}, now)
	require.NoError(t, err)

	_, err = store.Consume(flow.State, browserSecret, now.Add(OAuthFlowTTL))
	require.ErrorIs(t, err, ErrOAuthFlowExpired)
	_, err = store.Consume(flow.State, browserSecret, now)
	require.ErrorIs(t, err, ErrOAuthFlowNotFound, "an expired flow is dropped")
}

func TestOAuthChoiceIsBrowserBoundAndSingleUse(t *testing.T) {
	t.Parallel()

	store := newOAuthChoiceStore()
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	input := OAuthChoiceInput{
		ProviderTitle: "Feishu",
		Identity: OAuthChoiceIdentity{
			Provider:    storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU,
			Issuer:      "tenant-1",
			Subject:     "union-1",
			AppID:       "cli_a",
			AliasKind:   "open_id",
			Alias:       "ou_1",
			DisplayName: "Alice",
			Email:       "alice@example.com",
			Groups:      []string{"dev"},
			HasGroups:   true,
		},
		Redirect: "/lineage",
	}
	choice, browserSecret, err := store.Create(input, now)
	require.NoError(t, err)
	require.NotEmpty(t, choice.Token)
	require.Equal(t, now.Add(OAuthChoiceTTL), choice.ExpiresAt)

	// The stored record does not alias the caller's slice.
	input.Identity.Groups[0] = "mutated"
	got, err := store.Get(choice.Token, browserSecret, now.Add(time.Second))
	require.NoError(t, err)
	require.Equal(t, []string{"dev"}, got.Identity.Groups)
	require.Equal(t, "Feishu", got.ProviderTitle)
	require.Equal(t, "alice@example.com", got.Identity.Email)

	_, err = store.Get(choice.Token, "another-browser", now.Add(time.Second))
	require.ErrorIs(t, err, ErrOAuthChoiceBrowserMismatch)
	_, err = store.Take(choice.Token, "another-browser", now.Add(time.Second))
	require.ErrorIs(t, err, ErrOAuthChoiceBrowserMismatch)

	consumed, err := store.Take(choice.Token, browserSecret, now.Add(time.Second))
	require.NoError(t, err)
	require.Equal(t, choice.Token, consumed.Token)
	_, err = store.Get(choice.Token, browserSecret, now.Add(2*time.Second))
	require.ErrorIs(t, err, ErrOAuthChoiceNotFound, "a choice is consumed once")

	_, err = store.Take(choice.Token, browserSecret, now.Add(2*time.Second))
	require.ErrorIs(t, err, ErrOAuthChoiceNotFound)
}

func TestOAuthChoiceExpiresAndCancels(t *testing.T) {
	t.Parallel()

	store := newOAuthChoiceStore()
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	identity := OAuthChoiceIdentity{
		Provider: storepb.ExternalProvider_EXTERNAL_PROVIDER_IDP,
		Issuer:   "idps/acme",
		Subject:  "sub-1",
	}

	expired, secret, err := store.Create(OAuthChoiceInput{Identity: identity}, now)
	require.NoError(t, err)
	_, err = store.Get(expired.Token, secret, now.Add(OAuthChoiceTTL))
	require.ErrorIs(t, err, ErrOAuthChoiceExpired)
	_, err = store.Get(expired.Token, secret, now)
	require.ErrorIs(t, err, ErrOAuthChoiceNotFound, "an expired choice is dropped")

	cancelled, secret, err := store.Create(OAuthChoiceInput{Identity: identity}, now)
	require.NoError(t, err)
	require.ErrorIs(t, store.Cancel(cancelled.Token, "another-browser", now), ErrOAuthChoiceNotFound,
		"a cancel from another browser cannot probe whether the token exists")
	require.NoError(t, store.Cancel(cancelled.Token, secret, now))
	_, err = store.Get(cancelled.Token, secret, now)
	require.ErrorIs(t, err, ErrOAuthChoiceNotFound)
}

func TestOAuthChoiceTakeAndRestore(t *testing.T) {
	t.Parallel()

	store := newOAuthChoiceStore()
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	choice, secret, err := store.Create(OAuthChoiceInput{
		ProviderTitle: "Feishu",
		Identity: OAuthChoiceIdentity{
			Provider: storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU,
			Issuer:   "tenant-1",
			Subject:  "union-1",
		},
	}, now)
	require.NoError(t, err)

	_, err = store.Take(choice.Token, "another-browser", now)
	require.ErrorIs(t, err, ErrOAuthChoiceBrowserMismatch)
	claimed, err := store.Take(choice.Token, secret, now)
	require.NoError(t, err)
	require.Equal(t, choice.Token, claimed.Token)
	_, err = store.Take(choice.Token, secret, now)
	require.ErrorIs(t, err, ErrOAuthChoiceNotFound, "a claimed choice cannot be taken twice")

	store.Restore(claimed, now.Add(time.Second))
	again, err := store.Take(choice.Token, secret, now.Add(2*time.Second))
	require.NoError(t, err)
	require.Equal(t, claimed.Identity.Subject, again.Identity.Subject)

	store.Restore(again, now.Add(OAuthChoiceTTL))
	_, err = store.Get(again.Token, secret, now.Add(OAuthChoiceTTL))
	require.ErrorIs(t, err, ErrOAuthChoiceNotFound, "an expired choice is not restored")
}
