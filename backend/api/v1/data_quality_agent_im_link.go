package v1

import (
	"context"
	"strings"

	"google.golang.org/protobuf/types/known/structpb"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/agentim"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

const qualityAgentImLinkAuditMethod = "qualityAgent/imLink"

// RecordImLinkAudit writes the permanent ledger row for a completed DM link.
// The bridge calls it after the link transaction commits and only for a new
// link (an already-linked retry does not write a second row). The row carries
// no link code, open id, union id, email or phone; those stay out of the
// permanent ledger.
func (s *DataQualityService) RecordImLinkAudit(ctx context.Context, event agentim.ImLinkAuditEvent) error {
	if s == nil || s.store == nil || event.ChannelID <= 0 || event.PrincipalID <= 0 ||
		strings.TrimSpace(event.WorkspaceID) == "" || strings.TrimSpace(event.ChannelResourceID) == "" {
		return nil
	}
	channelName := common.FormatWorkspace(event.WorkspaceID) + "/" + qualityAgentChannelPrefix + event.ChannelResourceID
	request, err := structpb.NewStruct(map[string]any{
		"provider": imAuditProviderName(event.Provider),
		"channel":  channelName,
		"account":  common.FormatImAccount(int(event.PrincipalID), event.AccountResourceID),
		"source":   "dm_code",
	})
	if err != nil {
		return err
	}
	response, err := structpb.NewStruct(map[string]any{"status": "linked"})
	if err != nil {
		return err
	}
	_, err = s.store.CreateAuditLog(ctx, &storepb.AuditLog{
		Parent:   common.FormatWorkspace(event.WorkspaceID),
		Method:   qualityAgentImLinkAuditMethod,
		Resource: channelName,
		User:     common.FormatUserUID(int(event.PrincipalID)),
		Severity: storepb.AuditLogSeverity_INFO,
		Request:  request,
		Response: response,
		Status:   &storepb.AuditLogStatus{Message: "ok"},
	})
	return err
}

func imAuditProviderName(provider storepb.ImProvider) string {
	switch provider {
	case storepb.ImProvider_IM_PROVIDER_FEISHU:
		return "feishu"
	case storepb.ImProvider_IM_PROVIDER_DINGTALK:
		return "dingtalk"
	case storepb.ImProvider_IM_PROVIDER_WECOM:
		return "wecom"
	case storepb.ImProvider_IM_PROVIDER_SLACK:
		return "slack"
	case storepb.ImProvider_IM_PROVIDER_MSTEAMS:
		return "msteams"
	case storepb.ImProvider_IM_PROVIDER_UNSPECIFIED:
		return "unknown"
	default:
		return "unknown"
	}
}
