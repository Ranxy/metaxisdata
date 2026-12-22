package channel_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/plugin/channel"
	"github.com/Ranxy/metaxisdata/backend/plugin/channel/channeltest"
	_ "github.com/Ranxy/metaxisdata/backend/plugin/channel/feishu" // registers the Feishu adapter
)

func TestOpenRejectsEmptyAndUnknownProviders(t *testing.T) {
	t.Parallel()
	_, err := channel.Open("", channel.Credentials{})
	require.Error(t, err, "there is no default provider")
	assert.Contains(t, err.Error(), "a provider is required")

	_, err = channel.Open("provider-not-compiled-in", channel.Credentials{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `unknown provider "provider-not-compiled-in"`)
}

func TestRegisterAndOpenUseTheRegisteredFactory(t *testing.T) {
	t.Parallel()
	provider := channel.Provider("registry-open-test")
	fake := channeltest.New().WithProvider(provider).WithLabel("Registry test")
	credentials := channel.Credentials{AppID: "cli_app", AppSecret: "secret", BotID: "ou_bot"}
	var received channel.Credentials
	channel.Register(channel.Registration{
		Provider:     provider,
		Label:        "Registry test",
		Capabilities: fake.Capabilities(),
	}, func(credentials channel.Credentials) (channel.Adapter, error) {
		received = credentials
		return fake, nil
	})

	opened, err := channel.Open(provider, credentials)
	require.NoError(t, err)
	openedFake, ok := opened.(*channeltest.Fake)
	require.True(t, ok)
	assert.Equal(t, fake, openedFake)
	assert.Equal(t, credentials, received)

	registration, ok := channel.Lookup(provider)
	require.True(t, ok)
	assert.Equal(t, channel.Provider(provider), registration.Provider)
	assert.Equal(t, "Registry test", registration.Label)
	assert.Equal(t, fake.Capabilities(), registration.Capabilities)
	assert.True(t, slices.ContainsFunc(channel.Providers(), func(item channel.Registration) bool {
		return item.Provider == provider
	}))
}

func TestOpenPropagatesFactoryFailureAndRejectsNilAdapters(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		factory channel.Factory
		want    string
	}{
		{
			name: "factory error",
			factory: func(channel.Credentials) (channel.Adapter, error) {
				return nil, errors.New("credentials rejected")
			},
			want: "credentials rejected",
		},
		{
			name: "nil adapter",
			factory: func(channel.Credentials) (channel.Adapter, error) {
				return nil, nil
			},
			want: "returned a nil adapter",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			provider := channel.Provider("registry-failure-" + strings.ReplaceAll(test.name, " ", "-"))
			channel.Register(channel.Registration{Provider: provider, Label: "Failure"}, test.factory)
			_, err := channel.Open(provider, channel.Credentials{})
			require.Error(t, err)
			assert.Contains(t, err.Error(), test.want)
		})
	}
}

func TestOpenRejectsAnAdapterForAnotherProvider(t *testing.T) {
	t.Parallel()

	provider := channel.Provider("registry-mismatch-test")
	channel.Register(channel.Registration{Provider: provider, Label: "Mismatch"}, func(channel.Credentials) (channel.Adapter, error) {
		return channeltest.New().WithProvider("another-provider"), nil
	})
	_, err := channel.Open(provider, channel.Credentials{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `returned an adapter for "another-provider"`)
}

func TestRegisterPanicsOnInvalidRegistrations(t *testing.T) {
	t.Parallel()
	noop := func(channel.Credentials) (channel.Adapter, error) { return channeltest.New(), nil }

	duplicate := channel.Provider("registry-duplicate-test")
	channel.Register(channel.Registration{Provider: duplicate, Label: "Duplicate"}, noop)
	require.Panics(t, func() {
		channel.Register(channel.Registration{Provider: duplicate, Label: "Duplicate"}, noop)
	})
	require.Panics(t, func() {
		channel.Register(channel.Registration{Label: "Missing provider id"}, noop)
	})
	require.Panics(t, func() {
		channel.Register(channel.Registration{Provider: "registry-nil-factory"}, nil)
	})
}

func TestRegistrationLabelFallsBackToTheProviderID(t *testing.T) {
	t.Parallel()
	provider := channel.Provider("registry-label-test")
	channel.Register(channel.Registration{Provider: provider}, func(channel.Credentials) (channel.Adapter, error) {
		return channeltest.New().WithProvider(provider), nil
	})
	registration, ok := channel.Lookup(provider)
	require.True(t, ok)
	assert.Equal(t, string(provider), registration.Label)
}

func TestProvidersAreSortedByProviderID(t *testing.T) {
	t.Parallel()
	providers := channel.Providers()
	require.True(t, slices.IsSortedFunc(providers, func(a, b channel.Registration) int {
		return strings.Compare(string(a.Provider), string(b.Provider))
	}))
}
