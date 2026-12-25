package v1

import (
	"context"
	"strings"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/linkpreview"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// validateLinkPreviewEnablement checks the workspace-level prerequisites a
// Feishu provider needs before link previews can be switched on. The Feishu
// console's capability, URL rules and availability cannot be inspected here;
// the operator page describes those.
func (s *IdentityProviderService) validateLinkPreviewEnablement(ctx context.Context, config *v1pb.IdentityProviderConfig) error {
	feishu := config.GetFeishuConfig()
	if feishu == nil || !feishu.GetLinkPreviewEnabled() {
		return nil
	}
	setting, err := s.store.GetWorkspaceGeneralSetting(ctx)
	if err != nil {
		return connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the workspace external URL"))
	}
	workspaceID, err := s.store.GetWorkspaceID(ctx)
	if err != nil {
		return connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to resolve the workspace"))
	}
	channels, err := s.store.ListQualityAgentChannels(ctx, workspaceID)
	if err != nil {
		return connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the Agent channel apps"))
	}
	channelApps := make(map[string]bool, len(channels))
	for _, channel := range channels {
		if channel != nil {
			channelApps[strings.TrimSpace(channel.AppID)] = true
		}
	}
	if err := validateLinkPreviewPrerequisites(setting.GetExternalUrl(), feishu.GetAppId(), channelApps); err != nil {
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	return nil
}

// validateLinkPreviewPrerequisites is the pure part of the enablement check:
// the external URL must be registerable by Feishu, and the app must not already
// serve an Agent channel. One app holding two websocket clients would split
// callbacks between them.
func validateLinkPreviewPrerequisites(externalURL, appID string, channelApps map[string]bool) error {
	if _, err := linkpreview.ValidatePreviewExternalURL(externalURL); err != nil {
		return errors.Errorf("Feishu link previews need a workspace external URL that Feishu can register (%v)", err)
	}
	appID = strings.TrimSpace(appID)
	if appID != "" && channelApps[appID] {
		return errors.Errorf("the Feishu app %q is already used by an Agent channel; link previews need a dedicated workspace-level app", appID)
	}
	return nil
}

// GetFeishuLinkPreviewStatus returns the process-local runtime state of one
// Feishu provider's preview connection and last callback. The settings page
// uses it to show whether the setup worked without exposing it on the public
// identity provider list.
func (s *IdentityProviderService) GetFeishuLinkPreviewStatus(ctx context.Context, req *connect.Request[v1pb.GetFeishuLinkPreviewStatusRequest]) (*connect.Response[v1pb.FeishuLinkPreviewStatus], error) {
	current, err := s.getIdentityProviderMessage(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	if current.Type != storepb.IdentityProviderType_FEISHU {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("link preview status is only available for a Feishu identity provider"))
	}
	return connect.NewResponse(buildFeishuLinkPreviewStatus(current, s.linkPreviewStatus)), nil
}

func buildFeishuLinkPreviewStatus(current *store.IdentityProviderMessage, board *linkpreview.StatusBoard) *v1pb.FeishuLinkPreviewStatus {
	status := &v1pb.FeishuLinkPreviewStatus{Name: common.FormatIdentityProviderUID(current.ResourceID)}
	if board == nil {
		return status
	}
	connection := board.Connection(current.ResourceID)
	status.Connected = connection.Connected
	status.ConnectionError = connection.Error
	if !connection.At.IsZero() {
		status.ConnectionTime = timestamppb.New(connection.At)
	}
	preview := board.LastPreview(current.Config.GetFeishuConfig().GetAppId())
	if !preview.At.IsZero() {
		status.LastPreviewTime = timestamppb.New(preview.At)
		status.LastPreviewResult = preview.Outcome
		status.LastPreviewKind = preview.Kind
	}
	return status
}

// preserveLinkPreviewEnabled implements the optional-field update contract: an
// unset link_preview_enabled keeps the stored value, while an explicit false
// turns previews off.
func preserveLinkPreviewEnabled(current *storepb.FeishuIdentityProviderConfig, next *v1pb.FeishuIdentityProviderConfig) {
	if current == nil || next == nil || next.LinkPreviewEnabled != nil {
		return
	}
	next.LinkPreviewEnabled = proto.Bool(current.GetLinkPreviewEnabled())
}
