package v1

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/Ranxy/metaxisdata/backend/component/linkpreview"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func validOAuth2Config() *v1pb.IdentityProviderConfig {
	return &v1pb.IdentityProviderConfig{
		Config: &v1pb.IdentityProviderConfig_Oauth2Config{
			Oauth2Config: &v1pb.OAuth2IdentityProviderConfig{
				AuthUrl:      "https://idp.example.com/authorize",
				TokenUrl:     "https://idp.example.com/token",
				UserInfoUrl:  "https://idp.example.com/userinfo",
				ClientId:     "client",
				ClientSecret: "secret",
				FieldMapping: &v1pb.FieldMapping{Identifier: "email", Subject: "sub"},
			},
		},
	}
}

func validFeishuConfig() *v1pb.IdentityProviderConfig {
	return &v1pb.IdentityProviderConfig{
		Config: &v1pb.IdentityProviderConfig_FeishuConfig{
			FeishuConfig: &v1pb.FeishuIdentityProviderConfig{
				AppId:       "cli_a",
				AppSecret:   "app-secret",
				OauthDomain: "https://accounts.feishu.cn",
				BaseDomain:  "https://open.feishu.cn",
				Scopes:      []string{"contact:user.email:readonly"},
			},
		},
	}
}

// A generic OAuth2 provider must map a stable subject distinct from the mutable
// identifier; a Feishu provider must carry its app id and (on create) its app
// secret. Misconfiguration is refused at write time instead of surfacing as a
// failed login.
func TestValidateIdentityProviderConfig(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		idpType       v1pb.IdentityProviderType
		config        *v1pb.IdentityProviderConfig
		requireSecret bool
		wantErr       string
	}{
		{name: "valid oauth2", idpType: v1pb.IdentityProviderType_OAUTH2, config: validOAuth2Config(), requireSecret: true},
		{
			name:          "oauth2 missing subject mapping",
			idpType:       v1pb.IdentityProviderType_OAUTH2,
			config:        oauth2ConfigWithMapping(&v1pb.FieldMapping{Identifier: "email"}),
			requireSecret: true,
			wantErr:       `fieldMapping.subject`,
		},
		{
			name:          "oauth2 subject equal to identifier",
			idpType:       v1pb.IdentityProviderType_OAUTH2,
			config:        oauth2ConfigWithMapping(&v1pb.FieldMapping{Identifier: "email", Subject: "email"}),
			requireSecret: true,
			wantErr:       "stable claim distinct",
		},
		{
			name:          "oauth2 missing secret on create",
			idpType:       v1pb.IdentityProviderType_OAUTH2,
			config:        oauth2ConfigWithSecret(""),
			requireSecret: true,
			wantErr:       "clientSecret",
		},
		{
			name:          "oauth2 empty secret allowed when not required",
			idpType:       v1pb.IdentityProviderType_OAUTH2,
			config:        oauth2ConfigWithSecret(""),
			requireSecret: false,
		},
		{
			name:          "oauth2 config on a feishu provider is refused",
			idpType:       v1pb.IdentityProviderType_FEISHU,
			config:        validOAuth2Config(),
			requireSecret: true,
			wantErr:       "feishu_config",
		},
		{name: "valid feishu", idpType: v1pb.IdentityProviderType_FEISHU, config: validFeishuConfig(), requireSecret: true},
		{
			name:    "feishu missing app id",
			idpType: v1pb.IdentityProviderType_FEISHU,
			config: &v1pb.IdentityProviderConfig{Config: &v1pb.IdentityProviderConfig_FeishuConfig{
				FeishuConfig: &v1pb.FeishuIdentityProviderConfig{AppSecret: "secret"},
			}},
			requireSecret: true,
			wantErr:       "appId",
		},
		{
			name:    "feishu missing app secret on create",
			idpType: v1pb.IdentityProviderType_FEISHU,
			config: &v1pb.IdentityProviderConfig{Config: &v1pb.IdentityProviderConfig_FeishuConfig{
				FeishuConfig: &v1pb.FeishuIdentityProviderConfig{AppId: "cli_a"},
			}},
			requireSecret: true,
			wantErr:       "appSecret",
		},
		{
			name:    "feishu empty app secret allowed when not required",
			idpType: v1pb.IdentityProviderType_FEISHU,
			config: &v1pb.IdentityProviderConfig{Config: &v1pb.IdentityProviderConfig_FeishuConfig{
				FeishuConfig: &v1pb.FeishuIdentityProviderConfig{AppId: "cli_a"},
			}},
			requireSecret: false,
		},
		{
			name:    "feishu malformed domain",
			idpType: v1pb.IdentityProviderType_FEISHU,
			config: &v1pb.IdentityProviderConfig{Config: &v1pb.IdentityProviderConfig_FeishuConfig{
				FeishuConfig: &v1pb.FeishuIdentityProviderConfig{AppId: "cli_a", AppSecret: "secret", OauthDomain: "not a url"},
			}},
			requireSecret: true,
			wantErr:       "oauthDomain",
		},
		{
			name:          "unspecified type",
			idpType:       v1pb.IdentityProviderType_IDENTITY_PROVIDER_TYPE_UNSPECIFIED,
			config:        validOAuth2Config(),
			requireSecret: true,
			wantErr:       "must be set",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			err := validateIdentityProviderConfig(test.idpType, test.config, test.requireSecret)
			if test.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, test.wantErr)
		})
	}
}

func oauth2ConfigWithMapping(mapping *v1pb.FieldMapping) *v1pb.IdentityProviderConfig {
	config := validOAuth2Config()
	config.GetOauth2Config().FieldMapping = mapping
	return config
}

func oauth2ConfigWithSecret(secret string) *v1pb.IdentityProviderConfig {
	config := validOAuth2Config()
	config.GetOauth2Config().ClientSecret = secret
	return config
}

// The stored config and the API config round-trip without ever handing a secret
// back: the read drops client_secret/app_secret and the write carries whatever the
// caller supplied (the update path restores the stored one when empty).
func TestIdentityProviderConfigConversions(t *testing.T) {
	t.Parallel()

	t.Run("oauth2 read drops the secret", func(t *testing.T) {
		t.Parallel()
		stored := &storepb.IdentityProviderConfig{Config: &storepb.IdentityProviderConfig_Oauth2Config{
			Oauth2Config: &storepb.OAuth2IdentityProviderConfig{
				AuthUrl: "https://idp.example.com/authorize", TokenUrl: "https://idp.example.com/token",
				UserInfoUrl: "https://idp.example.com/userinfo", ClientId: "client", ClientSecret: "secret",
				FieldMapping: &storepb.FieldMapping{Identifier: "email", Subject: "sub"},
			},
		}}
		view := convertIdentityProviderConfigFromStore(stored)
		require.NotNil(t, view.GetOauth2Config())
		require.Empty(t, view.GetOauth2Config().GetClientSecret())
		require.Equal(t, "sub", view.GetOauth2Config().GetFieldMapping().GetSubject())
	})

	t.Run("feishu read drops the app secret", func(t *testing.T) {
		t.Parallel()
		stored := &storepb.IdentityProviderConfig{Config: &storepb.IdentityProviderConfig_FeishuConfig{
			FeishuConfig: &storepb.FeishuIdentityProviderConfig{
				AppId: "cli_a", AppSecret: "app-secret", OauthDomain: "https://accounts.example.com", Scopes: []string{"scope"},
			},
		}}
		view := convertIdentityProviderConfigFromStore(stored)
		require.NotNil(t, view.GetFeishuConfig())
		require.Equal(t, "cli_a", view.GetFeishuConfig().GetAppId())
		require.Empty(t, view.GetFeishuConfig().GetAppSecret())
		require.Equal(t, []string{"scope"}, view.GetFeishuConfig().GetScopes())
	})

	t.Run("write carries the secret to the store", func(t *testing.T) {
		t.Parallel()
		stored := convertIdentityProviderConfigToStore(validFeishuConfig())
		require.Equal(t, "cli_a", stored.GetFeishuConfig().GetAppId())
		require.Equal(t, "app-secret", stored.GetFeishuConfig().GetAppSecret())
	})
}

func TestIdentityProviderTypeConversions(t *testing.T) {
	t.Parallel()

	require.Equal(t, v1pb.IdentityProviderType_FEISHU, toV1IdentityProviderType(storepb.IdentityProviderType_FEISHU))
	require.Equal(t, storepb.IdentityProviderType_FEISHU, toStoreIdentityProviderType(v1pb.IdentityProviderType_FEISHU))
	require.Equal(t, v1pb.IdentityProviderType_OAUTH2, toV1IdentityProviderType(storepb.IdentityProviderType_OAUTH2))
	require.Equal(t, storepb.IdentityProviderType_OAUTH2, toStoreIdentityProviderType(v1pb.IdentityProviderType_OAUTH2))
	require.Equal(t, v1pb.IdentityProviderType_IDENTITY_PROVIDER_TYPE_UNSPECIFIED, toV1IdentityProviderType(storepb.IdentityProviderType_IDENTITY_PROVIDER_TYPE_UNSPECIFIED))
}

// The list is where the login page renders every provider, so the conversion must
// produce a type and a non-secret config for both implemented types.
func TestConvertToIdentityProviderHidesSecrets(t *testing.T) {
	t.Parallel()

	feishu := convertToIdentityProvider(&store.IdentityProviderMessage{
		ResourceID: "feishu",
		Title:      "Feishu",
		Type:       storepb.IdentityProviderType_FEISHU,
		Config: &storepb.IdentityProviderConfig{Config: &storepb.IdentityProviderConfig_FeishuConfig{
			FeishuConfig: &storepb.FeishuIdentityProviderConfig{AppId: "cli_a", AppSecret: "secret"},
		}},
	})
	require.Equal(t, "idps/feishu", feishu.GetName())
	require.Equal(t, v1pb.IdentityProviderType_FEISHU, feishu.GetType())
	require.Empty(t, feishu.GetConfig().GetFeishuConfig().GetAppSecret())
}

func TestValidateLinkPreviewPrerequisites(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		external   string
		appID      string
		channelApp bool
		wantErr    string
	}{
		{"valid", "https://tunnel-test.metaxisdata.com", "cli_ok", false, ""},
		{"no external URL", "", "cli_ok", false, "external URL that Feishu can register"},
		{"loopback external URL", "http://localhost:8083", "cli_ok", false, "external URL that Feishu can register"},
		{"IP external URL", "https://10.0.0.5", "cli_ok", false, "external URL that Feishu can register"},
		{"app is a channel", "https://tunnel-test.metaxisdata.com", "cli_channel", true, "already used by an Agent channel"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			channels := map[string]bool{}
			if tc.channelApp {
				channels[tc.appID] = true
			}
			err := validateLinkPreviewPrerequisites(tc.external, tc.appID, channels)
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

func TestBuildFeishuLinkPreviewStatus(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	board := linkpreview.NewStatusBoard()
	board.SetConnection("feishu-preview", true, "", at)
	board.RecordPreview("cli_a", "ok", "issue", at.Add(time.Second))
	current := &store.IdentityProviderMessage{
		ResourceID: "feishu-preview",
		Type:       storepb.IdentityProviderType_FEISHU,
		Config: &storepb.IdentityProviderConfig{Config: &storepb.IdentityProviderConfig_FeishuConfig{
			FeishuConfig: &storepb.FeishuIdentityProviderConfig{AppId: "cli_a"},
		}},
	}
	got := buildFeishuLinkPreviewStatus(current, board)
	require.Equal(t, "idps/feishu-preview", got.GetName())
	require.True(t, got.GetConnected())
	require.Equal(t, at, got.GetConnectionTime().AsTime())
	require.Equal(t, at.Add(time.Second), got.GetLastPreviewTime().AsTime())
	require.Equal(t, "ok", got.GetLastPreviewResult())
	require.Equal(t, "issue", got.GetLastPreviewKind())

	empty := buildFeishuLinkPreviewStatus(current, nil)
	require.Equal(t, "idps/feishu-preview", empty.GetName())
	require.False(t, empty.GetConnected())
	require.Nil(t, empty.GetConnectionTime())
	require.Nil(t, empty.GetLastPreviewTime())
}

func TestPreserveLinkPreviewEnabled(t *testing.T) {
	t.Parallel()
	current := &storepb.FeishuIdentityProviderConfig{AppId: "cli_a", LinkPreviewEnabled: true}

	unset := &v1pb.FeishuIdentityProviderConfig{AppId: "cli_a"}
	preserveLinkPreviewEnabled(current, unset)
	require.NotNil(t, unset.LinkPreviewEnabled)
	require.True(t, *unset.LinkPreviewEnabled)

	explicitOff := &v1pb.FeishuIdentityProviderConfig{AppId: "cli_a", LinkPreviewEnabled: proto.Bool(false)}
	preserveLinkPreviewEnabled(current, explicitOff)
	require.NotNil(t, explicitOff.LinkPreviewEnabled)
	require.False(t, *explicitOff.LinkPreviewEnabled, "an explicit false must still turn previews off")

	disabled := &storepb.FeishuIdentityProviderConfig{AppId: "cli_a"}
	unsetAgain := &v1pb.FeishuIdentityProviderConfig{AppId: "cli_a"}
	preserveLinkPreviewEnabled(disabled, unsetAgain)
	require.False(t, unsetAgain.GetLinkPreviewEnabled())
}
