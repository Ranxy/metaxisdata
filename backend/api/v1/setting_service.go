package v1

import (
	"context"
	"fmt"
	"log/slog"
	"net/mail"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/notification/outbound"
	"github.com/Ranxy/metaxisdata/backend/config"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// SettingService implements the setting service.
type SettingService struct {
	v1connect.UnimplementedSettingServiceHandler
	store   *store.Store
	profile *config.Profile
}

// NewSettingService creates a new SettingService.
func NewSettingService(store *store.Store, profile *config.Profile) *SettingService {
	return &SettingService{store: store, profile: profile}
}

// GetWorkspaceProfileSetting gets the workspace profile setting.
func (s *SettingService) GetWorkspaceProfileSetting(ctx context.Context, _ *connect.Request[v1pb.GetWorkspaceProfileSettingRequest]) (*connect.Response[v1pb.WorkspaceProfileSetting], error) {
	setting, err := s.store.GetWorkspaceGeneralSetting(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to get workspace profile setting"))
	}
	return connect.NewResponse(convertToWorkspaceProfileSetting(setting)), nil
}

// UpdateWorkspaceProfileSetting updates the workspace profile setting.
func (s *SettingService) UpdateWorkspaceProfileSetting(ctx context.Context, request *connect.Request[v1pb.UpdateWorkspaceProfileSettingRequest]) (*connect.Response[v1pb.WorkspaceProfileSetting], error) {
	if request.Msg.Setting == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("setting must be set"))
	}
	if request.Msg.UpdateMask == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("update_mask must be set"))
	}

	setting, err := s.store.GetWorkspaceGeneralSetting(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to get workspace profile setting"))
	}
	if err := applyWorkspaceProfileUpdate(setting, request.Msg.Setting, request.Msg.UpdateMask.Paths); err != nil {
		return nil, err
	}

	// The MCP endpoint derives its issuer and resource identifiers from
	// external_url, so it cannot be enabled without one. Checking after the
	// masked fields are merged makes the answer independent of the mask's field
	// order.
	if setting.McpEnabled && setting.ExternalUrl == "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("external_url must be configured before mcp_enabled can be turned on"))
	}

	payload, err := protojson.Marshal(setting)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to marshal workspace profile setting"))
	}
	_, err = s.store.UpsertSetting(ctx, &store.SetSettingMessage{
		Name:  storepb.SettingName_WORKSPACE_PROFILE,
		Value: string(payload),
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to update workspace profile setting"))
	}
	return connect.NewResponse(convertToWorkspaceProfileSetting(setting)), nil
}

// applyWorkspaceProfileUpdate merges the fields named by paths from update into
// setting. Validation failures are returned as Connect errors so the RPC can pass
// them through unchanged. The check that spans settings — MCP needs an
// external_url — stays in the RPC.
func applyWorkspaceProfileUpdate(setting *storepb.WorkspaceProfileSetting, update *v1pb.WorkspaceProfileSetting, paths []string) error {
	var (
		dataQuality        *storepb.DataQualitySetting
		dataQualityUpdated bool
	)
	for _, path := range paths {
		switch path {
		case "external_url":
			setting.ExternalUrl = strings.TrimRight(update.GetExternalUrl(), "/")
		case "disallow_signup":
			setting.DisallowSignup = update.GetDisallowSignup()
		case "disallow_password_signin":
			setting.DisallowPasswordSignin = update.GetDisallowPasswordSignin()
		case "openlineage_retention_days":
			if update.GetOpenlineageRetentionDays() < 0 {
				return connect.NewError(connect.CodeInvalidArgument, errors.New("openlineage_retention_days must not be negative"))
			}
			setting.OpenlineageRetentionDays = update.GetOpenlineageRetentionDays()
		case "domains":
			domains, err := normalizeIdentityDomains(update.GetDomains())
			if err != nil {
				return err
			}
			setting.Domains = domains
		case "enforce_identity_domain":
			setting.EnforceIdentityDomain = update.GetEnforceIdentityDomain()
		case "allowed_llm_provider_models":
			models, err := normalizeAllowedLLMModels(update.GetAllowedLlmProviderModels())
			if err != nil {
				return err
			}
			setting.AllowedLlmProviderModels = models
		case "mcp_enabled":
			setting.McpEnabled = update.GetMcpEnabled()
		case "sso_email_identity_idps":
			idps, err := normalizeSSOEmailIdentityIdps(update.GetSsoEmailIdentityIdps())
			if err != nil {
				return err
			}
			setting.SsoEmailIdentityIdps = idps
		case "data_quality":
			normalized, err := normalizeDataQualitySetting(update.GetDataQuality())
			if err != nil {
				return err
			}
			// A client that predates the weekly digest round-trips the whole
			// data_quality message and omits weekly_digest. Replacing the message
			// wholesale would silently clear a configured digest, so an omitted
			// nested digest keeps the stored one. Turning the digest off is done by
			// sending it explicitly with enabled=false.
			if normalized != nil && update.GetDataQuality().GetWeeklyDigest() == nil && setting.GetDataQuality().GetWeeklyDigest() != nil {
				normalized.WeeklyDigest = setting.GetDataQuality().GetWeeklyDigest()
			}
			dataQuality = normalized
			dataQualityUpdated = true
		default:
			return connect.NewError(connect.CodeInvalidArgument, errors.Errorf("unsupported update_mask %q", path))
		}
	}

	if dataQualityUpdated {
		// A cleared data_quality message (nil) resets the workspace to the defaults.
		setting.DataQuality = dataQuality
	}
	return nil
}

// normalizeDataQualitySetting validates the data quality settings of an update
// and converts them to the stored form. A nil message means the masked field was
// cleared, which resets the workspace to the defaults.
func normalizeDataQualitySetting(dataQuality *v1pb.DataQualitySetting) (*storepb.DataQualitySetting, error) {
	if dataQuality == nil {
		return nil, nil
	}

	if limit := dataQuality.GetFailureSampleLimit(); limit < 0 || limit > dataquality.MaxFailureSampleLimit {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("failure_sample_limit must be between 0 and %d", dataquality.MaxFailureSampleLimit))
	}
	interval := dataQuality.GetDefaultScheduleInterval()
	if interval != nil {
		if err := interval.CheckValid(); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("default_schedule_interval is not a valid duration: %v", err))
		}
	}
	intervalDuration := interval.AsDuration()
	if intervalDuration != 0 && (intervalDuration < dataquality.MinScheduleInterval || intervalDuration > dataquality.MaxScheduleInterval) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("default_schedule_interval must be between %s and %s, or zero for the default",
			dataquality.MinScheduleInterval, dataquality.MaxScheduleInterval))
	}
	if value := dataQuality.GetDailyExecutionLimit(); value < 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("daily_execution_limit must not be negative"))
	}
	if value := dataQuality.GetDailyColumnAnalysisLimit(); value < 0 || value > dataquality.MaxDailyColumnAnalysisLimit {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("daily_column_analysis_limit must be between 0 and %d", dataquality.MaxDailyColumnAnalysisLimit))
	}
	if value := dataQuality.GetDailyLlmAnalysisLimit(); value < 0 || value > dataquality.MaxDailyLLMAnalysisLimit {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("daily_llm_analysis_limit must be between 0 and %d", dataquality.MaxDailyLLMAnalysisLimit))
	}
	if value := dataQuality.GetLlmConcurrencyLimit(); value < 0 || value > dataquality.MaxLLMConcurrencyLimit {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("llm_concurrency_limit must be between 0 and %d", dataquality.MaxLLMConcurrencyLimit))
	}
	if value := dataQuality.GetMaxColumnsPerAnalysis(); value < 0 || value > dataquality.MaxColumnsPerAnalysisLimit {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("max_columns_per_analysis must be between 0 and %d", dataquality.MaxColumnsPerAnalysisLimit))
	}
	if value := dataQuality.GetAgentFileMaxBytes(); value != 0 && (value < dataquality.MinAgentFileMaxBytes || value > dataquality.MaxAgentFileMaxBytes) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("agent_file_max_bytes must be 0 or between %d and %d", dataquality.MinAgentFileMaxBytes, dataquality.MaxAgentFileMaxBytes))
	}
	if value := dataQuality.GetAgentFileMaxAttachmentsPerMessage(); value < 0 || value > dataquality.MaxAgentFileMaxAttachments {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("agent_file_max_attachments_per_message must be between 0 and %d", dataquality.MaxAgentFileMaxAttachments))
	}
	if value := dataQuality.GetAgentFileMaxUploadsPerWake(); value < 0 || value > dataquality.MaxAgentFileMaxUploadsPerWake {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("agent_file_max_uploads_per_wake must be between 0 and %d", dataquality.MaxAgentFileMaxUploadsPerWake))
	}
	if value := dataQuality.GetAgentFileDailyFileLimit(); value < 0 || value > dataquality.MaxAgentFileDailyFiles {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("agent_file_daily_file_limit must be between 0 and %d", dataquality.MaxAgentFileDailyFiles))
	}
	if value := dataQuality.GetAgentFileDailyByteLimit(); value != 0 && (value < dataquality.MinAgentFileDailyBytes || value > dataquality.MaxAgentFileDailyBytes) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("agent_file_daily_byte_limit must be 0 or between %d and %d", dataquality.MinAgentFileDailyBytes, dataquality.MaxAgentFileDailyBytes))
	}
	if value := dataQuality.GetAgentReportDailyCount(); value < 0 || value > dataquality.MaxAgentReportDailyCount {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("agent_report_daily_count must be between 0 and %d", dataquality.MaxAgentReportDailyCount))
	}
	if value := dataQuality.GetAgentReportDailyBytes(); value != 0 && (value < dataquality.MinAgentReportDailyBytes || value > dataquality.MaxAgentReportDailyBytes) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("agent_report_daily_bytes must be 0 or between %d and %d", dataquality.MinAgentReportDailyBytes, dataquality.MaxAgentReportDailyBytes))
	}
	switch dataQuality.GetDefaultBaselineSensitivity() {
	case v1pb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_UNSPECIFIED,
		v1pb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_LOOSE,
		v1pb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_STANDARD,
		v1pb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_STRICT:
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("default_baseline_sensitivity is not a known sensitivity"))
	}
	if value := dataQuality.GetDefaultBaselineWindowDays(); value < 0 || value > dataquality.BaselineMaxWindowDays {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("default_baseline_window_days must be between 0 and %d", dataquality.BaselineMaxWindowDays))
	}
	if value := dataQuality.GetDefaultBaselineMinSamples(); value != 0 && (value < dataquality.BaselineMinSamplesFloor || value > dataquality.BaselineMaxSamples) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("default_baseline_min_samples must be 0 or between %d and %d", dataquality.BaselineMinSamplesFloor, dataquality.BaselineMaxSamples))
	}
	timeZone := strings.TrimSpace(dataQuality.GetTimeZone())
	if err := dataquality.ValidateTimeZone(timeZone); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	provider := strings.TrimSpace(dataQuality.GetLlmProviderProfile())
	model := strings.TrimSpace(dataQuality.GetLlmProviderModel())
	if (provider == "") != (model == "") {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("llm_provider_profile and llm_provider_model must be set together"))
	}
	if provider != "" && !validLLMProviderProfileName(provider) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("invalid LLM provider profile %q", provider))
	}
	var digest *storepb.QualityDigestSetting
	if weeklyDigest := dataQuality.GetWeeklyDigest(); weeklyDigest != nil {
		// The v1 and store DayOfWeek enums are defined with identical values
		// (Monday 1 .. Sunday 7), so the numeric cast is the conversion.
		digest = &storepb.QualityDigestSetting{
			Enabled:   weeklyDigest.GetEnabled(),
			DayOfWeek: storepb.DayOfWeek(weeklyDigest.GetDayOfWeek()),
			Time:      strings.TrimSpace(weeklyDigest.GetTime()),
			Timezone:  strings.TrimSpace(weeklyDigest.GetTimezone()),
		}
		if err := dataquality.ValidateDigestSetting(digest); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
	}

	result := &storepb.DataQualitySetting{
		EnableLlmAnalysis:                 dataQuality.GetEnableLlmAnalysis(),
		LlmProviderProfile:                provider,
		LlmProviderModel:                  model,
		StoreFailureSamples:               dataQuality.GetStoreFailureSamples(),
		FailureSampleLimit:                dataQuality.GetFailureSampleLimit(),
		DailyExecutionLimit:               dataQuality.GetDailyExecutionLimit(),
		DailyColumnAnalysisLimit:          dataQuality.GetDailyColumnAnalysisLimit(),
		DailyLlmAnalysisLimit:             dataQuality.GetDailyLlmAnalysisLimit(),
		LlmConcurrencyLimit:               dataQuality.GetLlmConcurrencyLimit(),
		MaxColumnsPerAnalysis:             dataQuality.GetMaxColumnsPerAnalysis(),
		SendSampleValuesToLlm:             dataQuality.GetSendSampleValuesToLlm(),
		WeeklyDigest:                      digest,
		TimeZone:                          timeZone,
		AgentRunnerEnabled:                dataQuality.GetAgentRunnerEnabled(),
		QualityAgentImEnabled:             dataQuality.GetQualityAgentImEnabled(),
		ImGuestReadOnly:                   dataQuality.GetImGuestReadOnly() || dataQuality.GetFeishuGuestReadOnly(),
		FeishuGuestReadOnly:               dataQuality.GetImGuestReadOnly() || dataQuality.GetFeishuGuestReadOnly(), //nolint:staticcheck // legacy dual-read
		QualityAgentRoomRetentionDays:     dataQuality.GetQualityAgentRoomRetentionDays(),
		QualityAgentEventRetentionDays:    dataQuality.GetQualityAgentEventRetentionDays(),
		QualityAgentOutboundRetentionDays: dataQuality.GetQualityAgentOutboundRetentionDays(),
		AgentSandboxEnabled:               dataQuality.GetAgentSandboxEnabled(),
		ReportPublicLinksEnabled:          dataQuality.GetReportPublicLinksEnabled(),
		AgentFileMaxBytes:                 dataQuality.GetAgentFileMaxBytes(),
		AgentFileMaxAttachmentsPerMessage: dataQuality.GetAgentFileMaxAttachmentsPerMessage(),
		AgentFileMaxUploadsPerWake:        dataQuality.GetAgentFileMaxUploadsPerWake(),
		AgentFileDailyFileLimit:           dataQuality.GetAgentFileDailyFileLimit(),
		AgentFileDailyByteLimit:           dataQuality.GetAgentFileDailyByteLimit(),
		AgentReportDailyCount:             dataQuality.GetAgentReportDailyCount(),
		AgentReportDailyBytes:             dataQuality.GetAgentReportDailyBytes(),
		DefaultBaselineSensitivity:        storepb.QualityBaselineSensitivity(dataQuality.GetDefaultBaselineSensitivity()),
		DefaultBaselineWindowDays:         dataQuality.GetDefaultBaselineWindowDays(),
		DefaultBaselineMinSamples:         dataQuality.GetDefaultBaselineMinSamples(),
	}
	if interval != nil {
		result.DefaultScheduleInterval = durationpb.New(intervalDuration)
	}
	return result, nil
}

// validLLMProviderProfileName reports whether profile is a provider profile
// resource name whose id is a single path segment, the form the store's profile
// rows use. A value the registry can never match must not be stored: it would
// silently deny every model instead of surfacing a configuration error.
func validLLMProviderProfileName(profile string) bool {
	const prefix = "llm-provider-profiles/"
	id, ok := strings.CutPrefix(profile, prefix)
	return ok && id != "" && !strings.Contains(id, "/")
}

// convertDataQualitySetting copies the stored data quality settings into the API
// form. Nil stays nil: the workspace has not saved them, and every reader
// resolves the defaults.
func convertDataQualitySetting(dataQuality *storepb.DataQualitySetting) *v1pb.DataQualitySetting {
	if dataQuality == nil {
		return nil
	}
	var digest *v1pb.QualityDigestSetting
	if weeklyDigest := dataQuality.GetWeeklyDigest(); weeklyDigest != nil {
		digest = &v1pb.QualityDigestSetting{
			Enabled:   weeklyDigest.GetEnabled(),
			DayOfWeek: v1pb.DayOfWeek(weeklyDigest.GetDayOfWeek()),
			Time:      weeklyDigest.GetTime(),
			Timezone:  weeklyDigest.GetTimezone(),
		}
	}
	return &v1pb.DataQualitySetting{
		EnableLlmAnalysis:                 dataQuality.GetEnableLlmAnalysis(),
		LlmProviderProfile:                dataQuality.GetLlmProviderProfile(),
		LlmProviderModel:                  dataQuality.GetLlmProviderModel(),
		StoreFailureSamples:               dataQuality.GetStoreFailureSamples(),
		FailureSampleLimit:                dataQuality.GetFailureSampleLimit(),
		DefaultScheduleInterval:           dataQuality.GetDefaultScheduleInterval(),
		DailyExecutionLimit:               dataQuality.GetDailyExecutionLimit(),
		DailyColumnAnalysisLimit:          dataQuality.GetDailyColumnAnalysisLimit(),
		DailyLlmAnalysisLimit:             dataQuality.GetDailyLlmAnalysisLimit(),
		LlmConcurrencyLimit:               dataQuality.GetLlmConcurrencyLimit(),
		MaxColumnsPerAnalysis:             dataQuality.GetMaxColumnsPerAnalysis(),
		SendSampleValuesToLlm:             dataQuality.GetSendSampleValuesToLlm(),
		WeeklyDigest:                      digest,
		TimeZone:                          dataQuality.GetTimeZone(),
		AgentRunnerEnabled:                dataQuality.GetAgentRunnerEnabled(),
		QualityAgentImEnabled:             dataQuality.GetQualityAgentImEnabled(),
		ImGuestReadOnly:                   dataQuality.GetImGuestReadOnly() || dataQuality.GetFeishuGuestReadOnly(),
		FeishuGuestReadOnly:               dataQuality.GetImGuestReadOnly() || dataQuality.GetFeishuGuestReadOnly(), //nolint:staticcheck // legacy dual-read
		QualityAgentRoomRetentionDays:     dataQuality.GetQualityAgentRoomRetentionDays(),
		QualityAgentEventRetentionDays:    dataQuality.GetQualityAgentEventRetentionDays(),
		QualityAgentOutboundRetentionDays: dataQuality.GetQualityAgentOutboundRetentionDays(),
		AgentSandboxEnabled:               dataQuality.GetAgentSandboxEnabled(),
		ReportPublicLinksEnabled:          dataQuality.GetReportPublicLinksEnabled(),
		AgentFileMaxBytes:                 dataQuality.GetAgentFileMaxBytes(),
		AgentFileMaxAttachmentsPerMessage: dataQuality.GetAgentFileMaxAttachmentsPerMessage(),
		AgentFileMaxUploadsPerWake:        dataQuality.GetAgentFileMaxUploadsPerWake(),
		AgentFileDailyFileLimit:           dataQuality.GetAgentFileDailyFileLimit(),
		AgentFileDailyByteLimit:           dataQuality.GetAgentFileDailyByteLimit(),
		AgentReportDailyCount:             dataQuality.GetAgentReportDailyCount(),
		AgentReportDailyBytes:             dataQuality.GetAgentReportDailyBytes(),
		DefaultBaselineSensitivity:        v1pb.QualityBaselineSensitivity(dataQuality.GetDefaultBaselineSensitivity()),
		DefaultBaselineWindowDays:         dataQuality.GetDefaultBaselineWindowDays(),
		DefaultBaselineMinSamples:         dataQuality.GetDefaultBaselineMinSamples(),
	}
}

// resolveDataQualitySetting returns the effective data quality settings as an
// explicit message: unset zeros are filled with the server defaults and the
// booleans are resolved from the message's presence. The stored message keeps the
// "zero means default" contract; the API returns the resolved form so the
// settings page and the LLM switch read one source instead of re-deriving the
// defaults.
func resolveDataQualitySetting(setting *storepb.WorkspaceProfileSetting) *storepb.DataQualitySetting {
	resolved := dataquality.SettingsFromProfile(setting)
	return &storepb.DataQualitySetting{
		EnableLlmAnalysis:        resolved.EnableLLMAnalysis,
		LlmProviderProfile:       resolved.LLMProviderProfile,
		LlmProviderModel:         resolved.LLMProviderModel,
		StoreFailureSamples:      resolved.StoreFailureSamples,
		FailureSampleLimit:       int32(resolved.FailureSampleLimit),
		DefaultScheduleInterval:  durationpb.New(resolved.DefaultScheduleInterval),
		DailyExecutionLimit:      int32(resolved.DailyExecutionLimit),
		DailyColumnAnalysisLimit: int32(resolved.DailyColumnAnalysisLimit),
		DailyLlmAnalysisLimit:    int32(resolved.DailyLLMAnalysisLimit),
		LlmConcurrencyLimit:      int32(resolved.LLMConcurrencyLimit),
		MaxColumnsPerAnalysis:    int32(resolved.MaxColumnsPerAnalysis),
		SendSampleValuesToLlm:    resolved.SendSampleValuesToLLM,
		TimeZone:                 resolved.TimeZone,
		WeeklyDigest: &storepb.QualityDigestSetting{
			Enabled:   resolved.Digest.Enabled,
			DayOfWeek: dataquality.DigestDayOfWeek(resolved.Digest.Day),
			Time:      fmt.Sprintf("%02d:%02d", resolved.Digest.Hour, resolved.Digest.Minute),
			Timezone:  resolved.Digest.Timezone,
		},
		AgentRunnerEnabled:                resolved.AgentRunnerEnabled,
		QualityAgentImEnabled:             resolved.QualityAgentIMEnabled,
		ImGuestReadOnly:                   resolved.GuestReadOnly(),
		FeishuGuestReadOnly:               resolved.GuestReadOnly(), //nolint:staticcheck // legacy dual-read
		QualityAgentRoomRetentionDays:     int32(resolved.QualityAgentRoomRetentionDays),
		QualityAgentEventRetentionDays:    int32(resolved.QualityAgentEventRetentionDays),
		QualityAgentOutboundRetentionDays: int32(resolved.QualityAgentOutboundRetentionDays),
		AgentSandboxEnabled:               resolved.AgentSandboxEnabled,
		ReportPublicLinksEnabled:          resolved.ReportPublicLinksEnabled,
		AgentFileMaxBytes:                 resolved.FileLimits.MaxBytes,
		AgentFileMaxAttachmentsPerMessage: int32(resolved.FileLimits.MaxAttachmentsPerMessage),
		AgentFileMaxUploadsPerWake:        int32(resolved.FileLimits.MaxUploadsPerWake),
		AgentFileDailyFileLimit:           int32(resolved.FileLimits.DailyFiles),
		AgentFileDailyByteLimit:           resolved.FileLimits.DailyBytes,
		AgentReportDailyCount:             int32(resolved.ReportLimits.DailyCount),
		AgentReportDailyBytes:             resolved.ReportLimits.DailyBytes,
		DefaultBaselineSensitivity:        resolved.BaselineDefaults.Sensitivity,
		DefaultBaselineWindowDays:         int32(resolved.BaselineDefaults.WindowDays),
		DefaultBaselineMinSamples:         int32(resolved.BaselineDefaults.MinSamples),
	}
}

func convertToWorkspaceProfileSetting(setting *storepb.WorkspaceProfileSetting) *v1pb.WorkspaceProfileSetting {
	return &v1pb.WorkspaceProfileSetting{
		ExternalUrl:              setting.GetExternalUrl(),
		DisallowSignup:           setting.GetDisallowSignup(),
		DisallowPasswordSignin:   setting.GetDisallowPasswordSignin(),
		OpenlineageRetentionDays: setting.GetOpenlineageRetentionDays(),
		Domains:                  setting.GetDomains(),
		EnforceIdentityDomain:    setting.GetEnforceIdentityDomain(),
		AllowedLlmProviderModels: convertAllowedLLMModels(setting.GetAllowedLlmProviderModels()),
		McpEnabled:               setting.GetMcpEnabled(),
		SsoEmailIdentityIdps:     formatIdentityProviderNames(setting.GetSsoEmailIdentityIdps()),
		DataQuality:              convertDataQualitySetting(resolveDataQualitySetting(setting)),
	}
}

// formatIdentityProviderNames turns the stored resource ids into the idps/{idp}
// names the API works in.
func formatIdentityProviderNames(idps []string) []string {
	names := make([]string, 0, len(idps))
	for _, idp := range idps {
		names = append(names, common.FormatIdentityProviderUID(idp))
	}
	return names
}

// normalizeSSOEmailIdentityIdps normalizes the identity providers allowed to
// stand in for a stable subject with their address claim. Entries are resource ids
// as idps/{idp} names them; a bare id is accepted too, because that is the form a
// client may hold from before the provider was renamed into a resource name.
func normalizeSSOEmailIdentityIdps(idps []string) ([]string, error) {
	result := make([]string, 0, len(idps))
	for _, idp := range idps {
		trimmed := strings.TrimSpace(idp)
		if trimmed == "" {
			continue
		}
		if id, err := common.GetIdentityProviderID(trimmed); err == nil {
			trimmed = id
		}
		if strings.ContainsAny(trimmed, "/:@ ") {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("invalid identity provider %q", idp))
		}
		if !slices.Contains(result, trimmed) {
			result = append(result, trimmed)
		}
	}
	slices.Sort(result)
	return result, nil
}

// normalizeIdentityDomains trims and lowercases the entries, drops empties and
// rejects anything that is not a bare domain: validateEmailWithDomains matches
// "@"+entry, so an entry that already carries an "@" would never match.
func normalizeIdentityDomains(domains []string) ([]string, error) {
	result := make([]string, 0, len(domains))
	for _, domain := range domains {
		trimmed := strings.ToLower(strings.TrimSpace(domain))
		if trimmed == "" {
			continue
		}
		if strings.ContainsAny(trimmed, "@/: ") {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("invalid domain %q", domain))
		}
		result = append(result, trimmed)
	}
	return result, nil
}

// allowedLLMModelKey de-duplicates an allowlist entry by its normalized pair.
// Model names may contain a slash, so the two halves stay separate fields rather
// than being joined into a resource name.
type allowedLLMModelKey struct {
	profile string
	model   string
}

// normalizeAllowedLLMModels trims and de-duplicates the exact profile + model
// pairs, and rejects an entry that is missing either half.
func normalizeAllowedLLMModels(models []*v1pb.LlmProviderModelRef) ([]*storepb.LlmProviderModelRef, error) {
	result := make([]*storepb.LlmProviderModelRef, 0, len(models))
	seen := make(map[allowedLLMModelKey]struct{}, len(models))
	for _, ref := range models {
		if ref == nil {
			continue
		}
		profile := strings.TrimSpace(ref.GetProviderProfile())
		model := strings.TrimSpace(ref.GetModel())
		if profile == "" || model == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("an allowed LLM provider model needs a provider profile and a model"))
		}
		if !validLLMProviderProfileName(profile) {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("invalid LLM provider profile %q", profile))
		}
		key := allowedLLMModelKey{profile: profile, model: model}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, &storepb.LlmProviderModelRef{
			ProviderProfile: profile,
			Model:           model,
		})
	}
	return result, nil
}

// convertAllowedLLMModels copies the stored allowlist into the API form.
func convertAllowedLLMModels(models []*storepb.LlmProviderModelRef) []*v1pb.LlmProviderModelRef {
	result := make([]*v1pb.LlmProviderModelRef, 0, len(models))
	for _, model := range models {
		if model == nil {
			continue
		}
		result = append(result, &v1pb.LlmProviderModelRef{
			ProviderProfile: model.GetProviderProfile(),
			Model:           model.GetModel(),
		})
	}
	return result
}

// GetDebugConfig gets the runtime debug config.
func (s *SettingService) GetDebugConfig(_ context.Context, _ *connect.Request[v1pb.GetDebugConfigRequest]) (*connect.Response[v1pb.GetDebugConfigResponse], error) {
	return connect.NewResponse(&v1pb.GetDebugConfigResponse{Enabled: s.profile.RuntimeDebug.Load()}), nil
}

// UpdateDebugConfig updates the runtime debug config.
//
// RuntimeDebug is the single switch the whole process reads: it selects the
// slog level, gates the debug interceptor's chatty logs and /debug/pprof, and
// decides whether panic handlers hand stack traces back to the caller. Keep it
// and the log level in lockstep so a toggle takes effect without a restart.
func (s *SettingService) UpdateDebugConfig(_ context.Context, request *connect.Request[v1pb.UpdateDebugConfigRequest]) (*connect.Response[v1pb.UpdateDebugConfigResponse], error) {
	enabled := request.Msg.GetEnabled()
	s.profile.RuntimeDebug.Store(enabled)
	if enabled {
		log.LogLevel.Set(slog.LevelDebug)
	} else {
		log.LogLevel.Set(slog.LevelInfo)
	}
	return connect.NewResponse(&v1pb.UpdateDebugConfigResponse{Enabled: enabled}), nil
}

// GetEmailSetting returns the workspace SMTP setting. An unset setting is
// returned empty rather than as a 404, so the settings page renders one form
// whether or not email delivery was ever configured.
func (s *SettingService) GetEmailSetting(ctx context.Context, _ *connect.Request[v1pb.GetEmailSettingRequest]) (*connect.Response[v1pb.EmailSetting], error) {
	setting, err := s.store.GetEmailSetting(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to get the email setting"))
	}
	return connect.NewResponse(convertToV1EmailSetting(setting)), nil
}

// UpdateEmailSetting rewrites the masked fields of the workspace SMTP setting.
// The password is write-only: an empty one keeps the stored password, and a read
// reports only whether one is stored. Clearing every field turns email delivery
// off.
func (s *SettingService) UpdateEmailSetting(ctx context.Context, request *connect.Request[v1pb.UpdateEmailSettingRequest]) (*connect.Response[v1pb.EmailSetting], error) {
	if request.Msg.Setting == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("setting must be set"))
	}
	if request.Msg.UpdateMask == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("update_mask must be set"))
	}
	existing, err := s.store.GetEmailSetting(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to get the email setting"))
	}
	setting, password, err := mergeEmailSettingUpdate(existing, request.Msg.Setting, request.Msg.UpdateMask.Paths)
	if err != nil {
		return nil, err
	}
	// Clearing the From address and the host is the explicit way to turn email
	// delivery off; the remaining SMTP fields are then irrelevant and are dropped
	// rather than stored as a half-configured server.
	if strings.TrimSpace(setting.GetFrom()) == "" && strings.TrimSpace(setting.GetSmtp().GetHost()) == "" {
		if err := s.store.DeleteEmailSetting(ctx); err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to clear the email setting"))
		}
		return connect.NewResponse(&v1pb.EmailSetting{}), nil
	}
	if err := s.store.SetEmailSetting(ctx, setting, password); err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to update the email setting"))
	}
	stored, err := s.store.GetEmailSetting(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to get the email setting"))
	}
	return connect.NewResponse(convertToV1EmailSetting(stored)), nil
}

// SendTestEmail sends one message to the caller's own address through the
// configured SMTP server. It changes nothing, so it is a diagnostic probe the
// settings page can repeat while an administrator types the server in.
func (s *SettingService) SendTestEmail(ctx context.Context, _ *connect.Request[v1pb.SendTestEmailRequest]) (*connect.Response[v1pb.SendTestEmailResponse], error) {
	setting, err := s.store.GetEmailSettingForDelivery(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the email setting"))
	}
	if setting == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("email delivery is not configured"))
	}
	caller, ok := GetUserFromContext(ctx)
	if !ok || caller == nil || caller.Email == "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("the caller has no email address"))
	}
	receiver, err := outbound.NewEmail(setting)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	title := "Metaxisdata test email"
	text := "This is a test email from Settings > Notifications. No data quality check failed."
	if normalizeLanguage(currentUserLanguage(ctx)) == "zh-CN" {
		title = "Metaxisdata 测试邮件"
		text = "这是来自「设置 → 通知」的测试邮件，没有数据质量检查失败。"
	}
	message := outbound.Message{
		Title:      title,
		Text:       text,
		Recipients: []string{caller.Email},
		OccurredAt: time.Now(),
	}
	if _, err := receiver.Post(ctx, message); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&v1pb.SendTestEmailResponse{}), nil
}

// mergeEmailSettingUpdate applies the update mask to the stored setting and
// returns the merged value plus the password the store should seal. A nil
// password keeps the stored one; an empty mask is a full update. An empty
// password is never a request to clear a login password, because the request
// cannot tell "unchanged" from "cleared" — disabling authentication is how a
// password stops being required.
func mergeEmailSettingUpdate(existing *store.EmailSettingMessage, update *v1pb.EmailSetting, paths []string) (*storepb.EmailSetting, *string, error) {
	merged := &storepb.EmailSetting{Smtp: &storepb.EmailSMTPConfig{}}
	hasPassword := false
	if existing != nil && existing.Setting != nil {
		cloned, ok := proto.Clone(existing.Setting).(*storepb.EmailSetting)
		if !ok {
			return nil, nil, connect.NewError(connect.CodeInternal, errors.New("failed to clone the email setting"))
		}
		merged = cloned
		if merged.Smtp == nil {
			merged.Smtp = &storepb.EmailSMTPConfig{}
		}
		hasPassword = existing.HasPassword
	}
	var password *string
	if len(paths) == 0 {
		paths = []string{"from", "from_name", "smtp"}
	}
	for _, path := range paths {
		switch path {
		case "from":
			merged.From = strings.TrimSpace(update.GetFrom())
		case "from_name", "fromName":
			merged.FromName = strings.TrimSpace(update.GetFromName())
		case "smtp":
			config, value := emailSMTPConfigFromV1(update.GetSmtp())
			merged.Smtp = config
			if value != nil {
				password = value
				hasPassword = *value != ""
			}
		case "smtp.host":
			merged.Smtp.Host = strings.TrimSpace(update.GetSmtp().GetHost())
		case "smtp.port":
			merged.Smtp.Port = update.GetSmtp().GetPort()
		case "smtp.encryption":
			merged.Smtp.Encryption = storepb.EmailSMTPEncryption(update.GetSmtp().GetEncryption())
		case "smtp.authentication":
			merged.Smtp.Authentication = storepb.EmailSMTPAuthentication(update.GetSmtp().GetAuthentication())
		case "smtp.username":
			merged.Smtp.Username = strings.TrimSpace(update.GetSmtp().GetUsername())
		case "smtp.password":
			if value := update.GetSmtp().GetPassword(); value != "" {
				password = &value
				hasPassword = true
			}
		default:
			return nil, nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("unsupported update_mask %q", path))
		}
	}
	if err := validateEmailSetting(merged, hasPassword); err != nil {
		return nil, nil, err
	}
	return merged, password, nil
}

// emailSMTPConfigFromV1 converts the API's SMTP config, returning the password
// separately: the store owns sealing it, so the stored shape never carries it in
// the clear.
func emailSMTPConfigFromV1(config *v1pb.SMTPConfig) (*storepb.EmailSMTPConfig, *string) {
	if config == nil {
		return &storepb.EmailSMTPConfig{}, nil
	}
	converted := &storepb.EmailSMTPConfig{
		Host:           strings.TrimSpace(config.GetHost()),
		Port:           config.GetPort(),
		Encryption:     storepb.EmailSMTPEncryption(config.GetEncryption()),
		Authentication: storepb.EmailSMTPAuthentication(config.GetAuthentication()),
		Username:       strings.TrimSpace(config.GetUsername()),
	}
	var password *string
	if value := config.GetPassword(); value != "" {
		password = &value
	}
	return converted, password
}

// validateEmailSetting checks a complete configuration. Clearing the From
// address and the host is how an administrator turns email delivery off.
func validateEmailSetting(setting *storepb.EmailSetting, hasPassword bool) error {
	from := strings.TrimSpace(setting.GetFrom())
	host := strings.TrimSpace(setting.GetSmtp().GetHost())
	if from == "" && host == "" {
		return nil
	}
	if from == "" {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("from is required"))
	}
	if parsed, err := mail.ParseAddress(from); err != nil || parsed.Address != from {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("from must be a valid email address"))
	}
	if strings.ContainsAny(setting.GetFromName(), "\r\n") {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("from_name must not contain line breaks"))
	}
	if len([]rune(setting.GetFromName())) > 100 {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("from_name is longer than 100 characters"))
	}
	if host == "" {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("smtp.host is required"))
	}
	if len(host) > 255 || strings.ContainsAny(host, " \t\r\n/:") {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("smtp.host is not a valid host name"))
	}
	if port := setting.GetSmtp().GetPort(); port < 1 || port > 65535 {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("smtp.port must be between 1 and 65535"))
	}
	switch setting.GetSmtp().GetEncryption() {
	case storepb.EmailSMTPEncryption_EMAIL_SMTP_ENCRYPTION_NONE,
		storepb.EmailSMTPEncryption_EMAIL_SMTP_ENCRYPTION_STARTTLS,
		storepb.EmailSMTPEncryption_EMAIL_SMTP_ENCRYPTION_SSL_TLS:
	case storepb.EmailSMTPEncryption_EMAIL_SMTP_ENCRYPTION_UNSPECIFIED:
		return connect.NewError(connect.CodeInvalidArgument, errors.New("smtp.encryption is required"))
	default:
		return connect.NewError(connect.CodeInvalidArgument, errors.New("smtp.encryption is not supported"))
	}
	switch authentication := setting.GetSmtp().GetAuthentication(); authentication {
	case storepb.EmailSMTPAuthentication_EMAIL_SMTP_AUTHENTICATION_NONE:
	case storepb.EmailSMTPAuthentication_EMAIL_SMTP_AUTHENTICATION_PLAIN,
		storepb.EmailSMTPAuthentication_EMAIL_SMTP_AUTHENTICATION_LOGIN,
		storepb.EmailSMTPAuthentication_EMAIL_SMTP_AUTHENTICATION_CRAM_MD5:
		if setting.GetSmtp().GetUsername() == "" {
			return connect.NewError(connect.CodeInvalidArgument, errors.New("smtp.username is required for this authentication mechanism"))
		}
		if !hasPassword {
			return connect.NewError(connect.CodeInvalidArgument, errors.New("smtp.password is required for this authentication mechanism"))
		}
	case storepb.EmailSMTPAuthentication_EMAIL_SMTP_AUTHENTICATION_UNSPECIFIED:
		return connect.NewError(connect.CodeInvalidArgument, errors.New("smtp.authentication is required"))
	default:
		return connect.NewError(connect.CodeInvalidArgument, errors.New("smtp.authentication is not supported"))
	}
	// A login over an unencrypted connection hands the password to anyone on the
	// path, so authentication requires transport encryption.
	if setting.GetSmtp().GetEncryption() == storepb.EmailSMTPEncryption_EMAIL_SMTP_ENCRYPTION_NONE &&
		setting.GetSmtp().GetAuthentication() != storepb.EmailSMTPAuthentication_EMAIL_SMTP_AUTHENTICATION_NONE {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("smtp.encryption must be STARTTLS or SSL/TLS when authentication is enabled"))
	}
	return nil
}

// convertToV1EmailSetting renders the stored setting. The password is never
// copied; a read reports only whether one is stored.
func convertToV1EmailSetting(message *store.EmailSettingMessage) *v1pb.EmailSetting {
	result := &v1pb.EmailSetting{}
	if message == nil || message.Setting == nil {
		return result
	}
	smtpConfig := message.Setting.GetSmtp()
	result.From = message.Setting.GetFrom()
	result.FromName = message.Setting.GetFromName()
	result.PasswordSet = message.HasPassword
	result.Smtp = &v1pb.SMTPConfig{
		Host:           smtpConfig.GetHost(),
		Port:           smtpConfig.GetPort(),
		Encryption:     v1pb.SMTPEncryption(smtpConfig.GetEncryption()),
		Authentication: v1pb.SMTPAuthentication(smtpConfig.GetAuthentication()),
		Username:       smtpConfig.GetUsername(),
	}
	return result
}

// GetQuietHoursSetting returns the workspace quiet-hours schedule. An unset
// schedule is returned empty rather than as a 404, so the settings page renders
// one form either way.
func (s *SettingService) GetQuietHoursSetting(ctx context.Context, _ *connect.Request[v1pb.GetQuietHoursSettingRequest]) (*connect.Response[v1pb.QuietHoursSetting], error) {
	setting, err := s.store.GetQuietHoursSetting(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to get the quiet hours setting"))
	}
	return connect.NewResponse(convertToV1QuietHoursSetting(setting)), nil
}

// UpdateQuietHoursSetting rewrites the masked fields of the schedule. Clearing
// every field turns quiet hours off and removes the setting.
func (s *SettingService) UpdateQuietHoursSetting(ctx context.Context, request *connect.Request[v1pb.UpdateQuietHoursSettingRequest]) (*connect.Response[v1pb.QuietHoursSetting], error) {
	if request.Msg.Setting == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("setting must be set"))
	}
	if request.Msg.UpdateMask == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("update_mask must be set"))
	}
	existing, err := s.store.GetQuietHoursSetting(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to get the quiet hours setting"))
	}
	setting, err := mergeQuietHoursSettingUpdate(existing, request.Msg.Setting, request.Msg.UpdateMask.Paths)
	if err != nil {
		return nil, err
	}
	if !setting.GetEnabled() && setting.GetTimezone() == "" &&
		len(setting.GetWindows()) == 0 && len(setting.GetMaintenanceWindows()) == 0 {
		if err := s.store.DeleteQuietHoursSetting(ctx); err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to clear the quiet hours setting"))
		}
		if _, err := s.store.ReleaseQuietDeferredDeliveries(ctx); err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to release the deliveries held by the previous quiet hours schedule"))
		}
		return connect.NewResponse(&v1pb.QuietHoursSetting{}), nil
	}
	if err := s.store.SetQuietHoursSetting(ctx, setting); err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to update the quiet hours setting"))
	}
	// A new or shorter schedule takes effect immediately: rows held by the old one
	// are due now, and the dispatcher re-defers the ones still inside a window.
	if _, err := s.store.ReleaseQuietDeferredDeliveries(ctx); err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to release the deliveries held by the previous quiet hours schedule"))
	}
	stored, err := s.store.GetQuietHoursSetting(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to get the quiet hours setting"))
	}
	return connect.NewResponse(convertToV1QuietHoursSetting(stored)), nil
}

// mergeQuietHoursSettingUpdate applies the mask to the stored schedule. An empty
// mask is a full update.
func mergeQuietHoursSettingUpdate(existing *storepb.QuietHoursSetting, update *v1pb.QuietHoursSetting, paths []string) (*storepb.QuietHoursSetting, error) {
	merged := &storepb.QuietHoursSetting{}
	if existing != nil {
		cloned, ok := proto.Clone(existing).(*storepb.QuietHoursSetting)
		if !ok {
			return nil, connect.NewError(connect.CodeInternal, errors.New("failed to clone the quiet hours setting"))
		}
		merged = cloned
	}
	if len(paths) == 0 {
		paths = []string{"enabled", "timezone", "windows", "maintenance_windows"}
	}
	for _, path := range paths {
		switch path {
		case "enabled":
			merged.Enabled = update.GetEnabled()
		case "timezone":
			merged.Timezone = strings.TrimSpace(update.GetTimezone())
		case "windows":
			windows, err := quietWindowsFromV1(update.GetWindows())
			if err != nil {
				return nil, err
			}
			merged.Windows = windows
		case "maintenance_windows", "maintenanceWindows":
			maintenance, err := maintenanceWindowsFromV1(update.GetMaintenanceWindows())
			if err != nil {
				return nil, err
			}
			merged.MaintenanceWindows = maintenance
		default:
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("unsupported update_mask %q", path))
		}
	}
	if err := outbound.ValidateQuietHoursSetting(merged); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	return merged, nil
}

// quietWindowsFromV1 converts the recurring windows, de-duplicating days and
// rejecting an unknown weekday.
func quietWindowsFromV1(windows []*v1pb.QuietWindow) ([]*storepb.QuietWindow, error) {
	result := make([]*storepb.QuietWindow, 0, len(windows))
	for _, window := range windows {
		if window == nil {
			continue
		}
		days := make([]storepb.DayOfWeek, 0, len(window.GetDays()))
		for _, day := range window.GetDays() {
			converted := storepb.DayOfWeek(day)
			if converted == storepb.DayOfWeek_DAY_OF_WEEK_UNSPECIFIED {
				continue
			}
			if converted > storepb.DayOfWeek_DAY_OF_WEEK_SUNDAY {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("invalid day %q", day.String()))
			}
			if !slices.Contains(days, converted) {
				days = append(days, converted)
			}
		}
		result = append(result, &storepb.QuietWindow{
			Days:  days,
			Start: strings.TrimSpace(window.GetStart()),
			End:   strings.TrimSpace(window.GetEnd()),
		})
	}
	return result, nil
}

// maintenanceWindowsFromV1 converts the one-off windows, checking the timestamps
// are valid instants.
func maintenanceWindowsFromV1(windows []*v1pb.MaintenanceWindow) ([]*storepb.MaintenanceWindow, error) {
	result := make([]*storepb.MaintenanceWindow, 0, len(windows))
	for _, window := range windows {
		if window == nil {
			continue
		}
		if window.GetStart() == nil || window.GetEnd() == nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("a maintenance window needs a start and an end"))
		}
		if err := window.GetStart().CheckValid(); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrap(err, "invalid maintenance window start"))
		}
		if err := window.GetEnd().CheckValid(); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrap(err, "invalid maintenance window end"))
		}
		result = append(result, &storepb.MaintenanceWindow{
			Start: window.GetStart(),
			End:   window.GetEnd(),
		})
	}
	return result, nil
}

// convertToV1QuietHoursSetting renders the stored schedule. Nil and empty both
// render as an empty disabled schedule.
func convertToV1QuietHoursSetting(setting *storepb.QuietHoursSetting) *v1pb.QuietHoursSetting {
	result := &v1pb.QuietHoursSetting{}
	if setting == nil {
		return result
	}
	result.Enabled = setting.GetEnabled()
	result.Timezone = setting.GetTimezone()
	for _, window := range setting.GetWindows() {
		converted := &v1pb.QuietWindow{
			Start: window.GetStart(),
			End:   window.GetEnd(),
		}
		for _, day := range window.GetDays() {
			converted.Days = append(converted.Days, v1pb.DayOfWeek(day))
		}
		result.Windows = append(result.Windows, converted)
	}
	for _, window := range setting.GetMaintenanceWindows() {
		converted := &v1pb.MaintenanceWindow{}
		if window.GetStart() != nil {
			converted.Start = timestamppb.New(window.GetStart().AsTime())
		}
		if window.GetEnd() != nil {
			converted.End = timestamppb.New(window.GetEnd().AsTime())
		}
		result.MaintenanceWindows = append(result.MaintenanceWindows, converted)
	}
	return result
}
