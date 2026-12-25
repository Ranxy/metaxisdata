package v1

import (
	"context"
	"strings"

	"connectrpc.com/connect"
	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/component/linkpreview"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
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
