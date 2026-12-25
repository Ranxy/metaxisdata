package v1

import (
	"context"
	"net/url"
	"regexp"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/linkpreview"
	"github.com/Ranxy/metaxisdata/backend/component/state"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// identityProviderIDMatcher is the shape of the id that becomes the last segment
// of `idps/{idp}`. It is the same shape a role id uses, and it is enforced here
// rather than derived silently: a caller that sends the wrong id should be told,
// not given a different provider than it asked for.
var identityProviderIDMatcher = regexp.MustCompile(`^[a-z]([a-z0-9-]{0,61}[a-z0-9])?$`)

// IdentityProviderService implements the identity provider management API. It is
// the write path the `idp` table never had: until it existed a provider could
// only be configured by hand-written SQL.
type IdentityProviderService struct {
	v1connect.UnimplementedIdentityProviderServiceHandler
	store             *store.Store
	stateCfg          *state.State
	linkPreviewStatus *linkpreview.StatusBoard
}

// NewIdentityProviderService creates a new IdentityProviderService. stateCfg
// holds the pending OAuth flows StartIdentityProviderTest starts.
func NewIdentityProviderService(stores *store.Store, stateCfg *state.State) *IdentityProviderService {
	return &IdentityProviderService{store: stores, stateCfg: stateCfg}
}

// SetLinkPreviewStatus supplies the process-local status board the link-preview
// worker and service write to; the settings page reads it through
// GetFeishuLinkPreviewStatus.
func (s *IdentityProviderService) SetLinkPreviewStatus(status *linkpreview.StatusBoard) {
	s.linkPreviewStatus = status
}

var _ v1connect.IdentityProviderServiceHandler = (*IdentityProviderService)(nil)

// GetIdentityProvider gets an identity provider by name.
func (s *IdentityProviderService) GetIdentityProvider(ctx context.Context, req *connect.Request[v1pb.GetIdentityProviderRequest]) (*connect.Response[v1pb.IdentityProvider], error) {
	message, err := s.getIdentityProviderMessage(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(convertToIdentityProvider(message)), nil
}

// ListIdentityProviders lists every configured identity provider. It is public so
// the login page can render the SSO targets before a session exists; the client
// secret and Feishu app secret are never part of the answer.
func (s *IdentityProviderService) ListIdentityProviders(ctx context.Context, req *connect.Request[v1pb.ListIdentityProvidersRequest]) (*connect.Response[v1pb.ListIdentityProvidersResponse], error) {
	offset, err := parsePage(req.Msg.GetPageToken(), req.Msg.GetPageSize(), 1000, defaultSettingsPageSize)
	if err != nil {
		return nil, err
	}
	limitPlusOne := offset.limit + 1
	messages, err := s.store.ListIdentityProviders(ctx, &store.FindIdentityProviderMessage{
		Limit:  &limitPlusOne,
		Offset: &offset.offset,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to list identity providers"))
	}
	page, nextPageToken, err := paginate(messages, offset)
	if err != nil {
		return nil, err
	}
	response := &v1pb.ListIdentityProvidersResponse{NextPageToken: nextPageToken}
	for _, message := range page {
		response.IdentityProviders = append(response.IdentityProviders, convertToIdentityProvider(message))
	}
	return connect.NewResponse(response), nil
}

// CreateIdentityProvider creates an identity provider.
func (s *IdentityProviderService) CreateIdentityProvider(ctx context.Context, req *connect.Request[v1pb.CreateIdentityProviderRequest]) (*connect.Response[v1pb.IdentityProvider], error) {
	identityProvider := req.Msg.GetIdentityProvider()
	if identityProvider == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("identity_provider must be set"))
	}
	idpID := req.Msg.GetIdentityProviderId()
	if !identityProviderIDMatcher.MatchString(idpID) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("invalid identity provider ID %q: it must start with a lower-case letter and contain only lower-case letters, digits and hyphens", idpID))
	}
	if domain := identityProvider.GetDomain(); domain != "" && strings.ToLower(domain) != domain {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("domain must be lower-case"))
	}
	if err := validateIdentityProviderConfig(identityProvider.GetType(), identityProvider.GetConfig(), true); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := s.validateLinkPreviewEnablement(ctx, identityProvider.GetConfig()); err != nil {
		return nil, err
	}

	created, err := s.store.CreateIdentityProvider(ctx, &store.IdentityProviderMessage{
		ResourceID: idpID,
		Title:      identityProvider.GetTitle(),
		Domain:     identityProvider.GetDomain(),
		Type:       toStoreIdentityProviderType(identityProvider.GetType()),
		Config:     convertIdentityProviderConfigToStore(identityProvider.GetConfig()),
	})
	if err != nil {
		return nil, connectErrorFromStore(err, "failed to create identity provider")
	}
	return connect.NewResponse(convertToIdentityProvider(created)), nil
}

// UpdateIdentityProvider updates an identity provider.
func (s *IdentityProviderService) UpdateIdentityProvider(ctx context.Context, req *connect.Request[v1pb.UpdateIdentityProviderRequest]) (*connect.Response[v1pb.IdentityProvider], error) {
	identityProvider := req.Msg.GetIdentityProvider()
	if identityProvider == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("identity_provider must be set"))
	}
	if req.Msg.GetUpdateMask() == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("update_mask must be set"))
	}
	current, err := s.getIdentityProviderMessage(ctx, identityProvider.GetName())
	if err != nil {
		return nil, err
	}

	patch := &store.UpdateIdentityProviderMessage{ResourceID: current.ResourceID}
	for _, path := range req.Msg.GetUpdateMask().GetPaths() {
		switch path {
		case "title":
			title := identityProvider.GetTitle()
			patch.Title = &title
		case "domain":
			domain := identityProvider.GetDomain()
			if domain != "" && strings.ToLower(domain) != domain {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("domain must be lower-case"))
			}
			patch.Domain = &domain
		case "config":
			config := identityProvider.GetConfig()
			if config == nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("config must be set"))
			}
			// The read path never hands the stored secret back, so an update that
			// does not replace it sends an empty one. An empty secret therefore
			// means "keep the stored secret", which is the only value a client
			// that loaded the provider first could have sent.
			if oauth2Config := config.GetOauth2Config(); oauth2Config != nil && oauth2Config.GetClientSecret() == "" {
				oauth2Config.ClientSecret = current.Config.GetOauth2Config().GetClientSecret()
			}
			if feishuConfig := config.GetFeishuConfig(); feishuConfig != nil && feishuConfig.GetAppSecret() == "" {
				feishuConfig.AppSecret = current.Config.GetFeishuConfig().GetAppSecret()
			}
			// Same idea for the preview switch: an update that does not carry the
			// optional field keeps the stored value, while an explicit false turns
			// previews off. Without presence, any older client would silently disable
			// the connection by replacing the config.
			preserveLinkPreviewEnabled(current.Config.GetFeishuConfig(), config.GetFeishuConfig())
			if err := validateIdentityProviderConfig(toV1IdentityProviderType(current.Type), config, true); err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, err)
			}
			if err := s.validateLinkPreviewEnablement(ctx, config); err != nil {
				return nil, err
			}
			patch.Config = convertIdentityProviderConfigToStore(config)
		default:
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("the field %q is not mutable", path))
		}
	}

	updated, err := s.store.UpdateIdentityProvider(ctx, patch)
	if err != nil {
		return nil, connectErrorFromStore(err, "failed to update identity provider")
	}
	return connect.NewResponse(convertToIdentityProvider(updated)), nil
}

// DeleteIdentityProvider deletes an identity provider.
//
// Accounts bound to it keep their external account rows: a generic OAuth2
// account records the provider resource id as its issuer, so it can no longer
// sign in until a provider with the same id is configured again. A Feishu
// account does not depend on the idp row, and an administrator can delete the
// external account from the linked accounts page.
func (s *IdentityProviderService) DeleteIdentityProvider(ctx context.Context, req *connect.Request[v1pb.DeleteIdentityProviderRequest]) (*connect.Response[emptypb.Empty], error) {
	idpID, err := common.GetIdentityProviderID(req.Msg.GetName())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrap(err, "failed to get identity provider ID"))
	}
	if err := s.store.DeleteIdentityProvider(ctx, idpID); err != nil {
		return nil, connectErrorFromStore(err, "failed to delete identity provider")
	}
	return connect.NewResponse(&emptypb.Empty{}), nil
}

// StartIdentityProviderTest starts a real authorization-code exchange against a
// stored provider. The callback is the normal CompleteOAuth flow, whose test
// outcome reports the resolved identity without changing the administrator's
// session. The stored credentials are used server-side; the browser never sees
// them. The same `{external_url}/oauth/callback` redirect URI is reused, so no
// extra callback has to be registered with the provider.
func (s *IdentityProviderService) StartIdentityProviderTest(ctx context.Context, req *connect.Request[v1pb.StartIdentityProviderTestRequest]) (*connect.Response[v1pb.StartOAuthResponse], error) {
	caller, ok := GetUserFromContext(ctx)
	if !ok || caller == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("authentication is required to test an identity provider"))
	}
	identityProvider, err := s.getIdentityProviderMessage(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	if _, err := externalProviderFromIDPType(identityProvider.Type); err != nil {
		return nil, err
	}
	setting, err := s.store.GetWorkspaceGeneralSetting(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to get workspace setting"))
	}
	response, cookie, err := buildOAuthStart(ctx, s.store, s.stateCfg, setting, identityProvider, state.OAuthIntentTest, int32(caller.ID), "", time.Now())
	if err != nil {
		return nil, err
	}
	resp := connect.NewResponse(response)
	resp.Header().Add("Set-Cookie", cookie.String())
	return resp, nil
}

func (s *IdentityProviderService) getIdentityProviderMessage(ctx context.Context, name string) (*store.IdentityProviderMessage, error) {
	idpID, err := common.GetIdentityProviderID(name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrap(err, "failed to get identity provider ID"))
	}
	message, err := s.store.GetIdentityProvider(ctx, &store.FindIdentityProviderMessage{ResourceID: &idpID})
	if err != nil {
		return nil, connectErrorFromStore(err, "failed to get identity provider")
	}
	if message == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("identity provider %q not found", name))
	}
	return message, nil
}

// connectErrorFromStore maps the store's common error codes onto Connect codes,
// so a duplicate provider is AlreadyExists and a missing one is NotFound instead
// of both being Internal.
func connectErrorFromStore(err error, message string) error {
	code := connect.CodeInternal
	var commonErr *common.Error
	if errors.As(err, &commonErr) {
		switch commonErr.Code {
		case common.NotFound:
			code = connect.CodeNotFound
		case common.Conflict:
			code = connect.CodeAlreadyExists
		case common.Invalid:
			code = connect.CodeInvalidArgument
		default:
			code = connect.CodeInternal
		}
	}
	return connect.NewError(code, errors.Wrap(err, message))
}

// convertToIdentityProvider converts the stored message into the API shape. The
// client secret / app secret is deliberately dropped: the read path never hands
// it back, which is what makes "an empty secret on update keeps the stored one"
// meaningful.
func convertToIdentityProvider(message *store.IdentityProviderMessage) *v1pb.IdentityProvider {
	if message == nil {
		return nil
	}
	return &v1pb.IdentityProvider{
		Name:   common.FormatIdentityProviderUID(message.ResourceID),
		Title:  message.Title,
		Domain: message.Domain,
		Type:   toV1IdentityProviderType(message.Type),
		Config: convertIdentityProviderConfigFromStore(message.Config),
	}
}

func convertIdentityProviderConfigFromStore(config *storepb.IdentityProviderConfig) *v1pb.IdentityProviderConfig {
	if oauth2Config := config.GetOauth2Config(); oauth2Config != nil {
		return &v1pb.IdentityProviderConfig{
			Config: &v1pb.IdentityProviderConfig_Oauth2Config{
				Oauth2Config: &v1pb.OAuth2IdentityProviderConfig{
					AuthUrl:       oauth2Config.GetAuthUrl(),
					TokenUrl:      oauth2Config.GetTokenUrl(),
					UserInfoUrl:   oauth2Config.GetUserInfoUrl(),
					ClientId:      oauth2Config.GetClientId(),
					ClientSecret:  "",
					Scopes:        oauth2Config.GetScopes(),
					FieldMapping:  convertFieldMappingFromStore(oauth2Config.GetFieldMapping()),
					SkipTlsVerify: oauth2Config.GetSkipTlsVerify(),
					AuthStyle:     v1pb.OAuth2AuthStyle(oauth2Config.GetAuthStyle()),
				},
			},
		}
	}
	if feishuConfig := config.GetFeishuConfig(); feishuConfig != nil {
		return &v1pb.IdentityProviderConfig{
			Config: &v1pb.IdentityProviderConfig_FeishuConfig{
				FeishuConfig: &v1pb.FeishuIdentityProviderConfig{
					AppId:              feishuConfig.GetAppId(),
					AppSecret:          "",
					OauthDomain:        feishuConfig.GetOauthDomain(),
					BaseDomain:         feishuConfig.GetBaseDomain(),
					Scopes:             feishuConfig.GetScopes(),
					LinkPreviewEnabled: proto.Bool(feishuConfig.GetLinkPreviewEnabled()),
				},
			},
		}
	}
	return nil
}

func convertIdentityProviderConfigToStore(config *v1pb.IdentityProviderConfig) *storepb.IdentityProviderConfig {
	if oauth2Config := config.GetOauth2Config(); oauth2Config != nil {
		return &storepb.IdentityProviderConfig{
			Config: &storepb.IdentityProviderConfig_Oauth2Config{
				Oauth2Config: &storepb.OAuth2IdentityProviderConfig{
					AuthUrl:       oauth2Config.GetAuthUrl(),
					TokenUrl:      oauth2Config.GetTokenUrl(),
					UserInfoUrl:   oauth2Config.GetUserInfoUrl(),
					ClientId:      oauth2Config.GetClientId(),
					ClientSecret:  oauth2Config.GetClientSecret(),
					Scopes:        oauth2Config.GetScopes(),
					FieldMapping:  convertFieldMappingToStore(oauth2Config.GetFieldMapping()),
					SkipTlsVerify: oauth2Config.GetSkipTlsVerify(),
					AuthStyle:     storepb.OAuth2AuthStyle(oauth2Config.GetAuthStyle()),
				},
			},
		}
	}
	if feishuConfig := config.GetFeishuConfig(); feishuConfig != nil {
		return &storepb.IdentityProviderConfig{
			Config: &storepb.IdentityProviderConfig_FeishuConfig{
				FeishuConfig: &storepb.FeishuIdentityProviderConfig{
					AppId:              feishuConfig.GetAppId(),
					AppSecret:          feishuConfig.GetAppSecret(),
					OauthDomain:        feishuConfig.GetOauthDomain(),
					BaseDomain:         feishuConfig.GetBaseDomain(),
					Scopes:             feishuConfig.GetScopes(),
					LinkPreviewEnabled: feishuConfig.GetLinkPreviewEnabled(),
				},
			},
		}
	}
	return nil
}

func convertFieldMappingFromStore(mapping *storepb.FieldMapping) *v1pb.FieldMapping {
	if mapping == nil {
		return nil
	}
	return &v1pb.FieldMapping{
		Identifier:  mapping.GetIdentifier(),
		DisplayName: mapping.GetDisplayName(),
		Phone:       mapping.GetPhone(),
		Subject:     mapping.GetSubject(),
		Groups:      mapping.GetGroups(),
	}
}

func convertFieldMappingToStore(mapping *v1pb.FieldMapping) *storepb.FieldMapping {
	if mapping == nil {
		return nil
	}
	return &storepb.FieldMapping{
		Identifier:  mapping.GetIdentifier(),
		DisplayName: mapping.GetDisplayName(),
		Phone:       mapping.GetPhone(),
		Subject:     mapping.GetSubject(),
		Groups:      mapping.GetGroups(),
	}
}

func convertIdentityProviderUserInfo(info *storepb.IdentityProviderUserInfo) *v1pb.IdentityProviderUserInfo {
	if info == nil {
		return nil
	}
	return &v1pb.IdentityProviderUserInfo{
		Identifier:  info.GetIdentifier(),
		Subject:     info.GetSubject(),
		DisplayName: info.GetDisplayName(),
		Phone:       info.GetPhone(),
		Groups:      info.GetGroups(),
		HasGroups:   info.GetHasGroups(),
	}
}

// toV1IdentityProviderType and toStoreIdentityProviderType bridge the API enum
// and the stored enum. They are declared separately on purpose: proto/store is
// the row shape and must not drift with the API, so the mapping is explicit
// rather than a cast.
func toV1IdentityProviderType(identityProviderType storepb.IdentityProviderType) v1pb.IdentityProviderType {
	switch identityProviderType {
	case storepb.IdentityProviderType_OAUTH2:
		return v1pb.IdentityProviderType_OAUTH2
	case storepb.IdentityProviderType_FEISHU:
		return v1pb.IdentityProviderType_FEISHU
	case storepb.IdentityProviderType_IDENTITY_PROVIDER_TYPE_UNSPECIFIED:
		return v1pb.IdentityProviderType_IDENTITY_PROVIDER_TYPE_UNSPECIFIED
	default:
		return v1pb.IdentityProviderType_IDENTITY_PROVIDER_TYPE_UNSPECIFIED
	}
}

func toStoreIdentityProviderType(identityProviderType v1pb.IdentityProviderType) storepb.IdentityProviderType {
	switch identityProviderType {
	case v1pb.IdentityProviderType_OAUTH2:
		return storepb.IdentityProviderType_OAUTH2
	case v1pb.IdentityProviderType_FEISHU:
		return storepb.IdentityProviderType_FEISHU
	case v1pb.IdentityProviderType_IDENTITY_PROVIDER_TYPE_UNSPECIFIED:
		return storepb.IdentityProviderType_IDENTITY_PROVIDER_TYPE_UNSPECIFIED
	default:
		return storepb.IdentityProviderType_IDENTITY_PROVIDER_TYPE_UNSPECIFIED
	}
}

func validateIdentityProviderConfig(identityProviderType v1pb.IdentityProviderType, config *v1pb.IdentityProviderConfig, requireSecret bool) error {
	switch identityProviderType {
	case v1pb.IdentityProviderType_OAUTH2:
		oauth2Config := config.GetOauth2Config()
		if oauth2Config == nil {
			return errors.New("the oauth2_config must be set for an OAUTH2 identity provider")
		}
		for field, value := range map[string]string{
			"config.oauth2Config.authUrl":     oauth2Config.GetAuthUrl(),
			"config.oauth2Config.tokenUrl":    oauth2Config.GetTokenUrl(),
			"config.oauth2Config.userInfoUrl": oauth2Config.GetUserInfoUrl(),
			"config.oauth2Config.clientId":    oauth2Config.GetClientId(),
		} {
			if strings.TrimSpace(value) == "" {
				return errors.Errorf("the field %q is empty but required", field)
			}
		}
		if requireSecret && oauth2Config.GetClientSecret() == "" {
			return errors.New(`the field "config.oauth2Config.clientSecret" is empty but required`)
		}
		mapping := oauth2Config.GetFieldMapping()
		if mapping.GetIdentifier() == "" {
			return errors.New(`the field "config.oauth2Config.fieldMapping.identifier" is empty but required: it names the claim the account's address comes from`)
		}
		if mapping.GetSubject() == "" {
			return errors.New(`the field "config.oauth2Config.fieldMapping.subject" is empty but required: it names the stable claim an account is bound to`)
		}
		if mapping.GetSubject() == mapping.GetIdentifier() {
			return errors.Errorf(`the field "config.oauth2Config.fieldMapping.subject" has to name a stable claim distinct from "identifier" (%q)`, mapping.GetIdentifier())
		}
		return nil
	case v1pb.IdentityProviderType_FEISHU:
		feishuConfig := config.GetFeishuConfig()
		if feishuConfig == nil {
			return errors.New("the feishu_config must be set for a FEISHU identity provider")
		}
		if strings.TrimSpace(feishuConfig.GetAppId()) == "" {
			return errors.New(`the field "config.feishuConfig.appId" is empty but required`)
		}
		if requireSecret && feishuConfig.GetAppSecret() == "" {
			return errors.New(`the field "config.feishuConfig.appSecret" is empty but required`)
		}
		for field, raw := range map[string]string{
			"config.feishuConfig.oauthDomain": feishuConfig.GetOauthDomain(),
			"config.feishuConfig.baseDomain":  feishuConfig.GetBaseDomain(),
		} {
			if strings.TrimSpace(raw) == "" {
				continue
			}
			parsed, err := url.Parse(strings.TrimSpace(raw))
			if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
				return errors.Errorf("the field %q must be an absolute http(s) URL", field)
			}
		}
		return nil
	case v1pb.IdentityProviderType_IDENTITY_PROVIDER_TYPE_UNSPECIFIED:
		return errors.New("identity provider type must be set: only OAUTH2 and FEISHU are implemented")
	default:
		return errors.Errorf("identity provider type %s is not supported: only OAUTH2 and FEISHU are implemented", identityProviderType.String())
	}
}
