# Protocol Documentation
<a name="top"></a>

## Table of Contents

- [v1/annotation.proto](#v1_annotation-proto)
    - [File-level Extensions](#v1_annotation-proto-extensions)
    - [File-level Extensions](#v1_annotation-proto-extensions)
    - [File-level Extensions](#v1_annotation-proto-extensions)
  
- [v1/agent_channel_service.proto](#v1_agent_channel_service-proto)
    - [ApproveQualityAgentGroupBindingRequest](#metaxisdata-v1-ApproveQualityAgentGroupBindingRequest)
    - [BindQualityAgentChannelRequest](#metaxisdata-v1-BindQualityAgentChannelRequest)
    - [CreateQualityAgentChannelRequest](#metaxisdata-v1-CreateQualityAgentChannelRequest)
    - [DeleteQualityAgentChannelRequest](#metaxisdata-v1-DeleteQualityAgentChannelRequest)
    - [GetQualityAgentChannelRequest](#metaxisdata-v1-GetQualityAgentChannelRequest)
    - [GetQualityAgentGroupBindingRequest](#metaxisdata-v1-GetQualityAgentGroupBindingRequest)
    - [ListQualityAgentChannelsRequest](#metaxisdata-v1-ListQualityAgentChannelsRequest)
    - [ListQualityAgentChannelsResponse](#metaxisdata-v1-ListQualityAgentChannelsResponse)
    - [ListQualityAgentGroupBindingsRequest](#metaxisdata-v1-ListQualityAgentGroupBindingsRequest)
    - [ListQualityAgentGroupBindingsResponse](#metaxisdata-v1-ListQualityAgentGroupBindingsResponse)
    - [QualityAgentChannel](#metaxisdata-v1-QualityAgentChannel)
    - [QualityAgentGroupBinding](#metaxisdata-v1-QualityAgentGroupBinding)
    - [RevokeQualityAgentGroupBindingRequest](#metaxisdata-v1-RevokeQualityAgentGroupBindingRequest)
    - [SuspendQualityAgentGroupBindingRequest](#metaxisdata-v1-SuspendQualityAgentGroupBindingRequest)
    - [TestQualityAgentChannelRequest](#metaxisdata-v1-TestQualityAgentChannelRequest)
    - [UnbindQualityAgentChannelRequest](#metaxisdata-v1-UnbindQualityAgentChannelRequest)
    - [UpdateQualityAgentChannelRequest](#metaxisdata-v1-UpdateQualityAgentChannelRequest)
    - [UpdateQualityAgentGroupBindingRequest](#metaxisdata-v1-UpdateQualityAgentGroupBindingRequest)
  
    - [QualityAgentChannelProvider](#metaxisdata-v1-QualityAgentChannelProvider)
    - [QualityAgentChannelStatus](#metaxisdata-v1-QualityAgentChannelStatus)
    - [QualityAgentConversationBindingChatType](#metaxisdata-v1-QualityAgentConversationBindingChatType)
    - [QualityAgentConversationBindingStatus](#metaxisdata-v1-QualityAgentConversationBindingStatus)
    - [QualityAgentConversationPolicy](#metaxisdata-v1-QualityAgentConversationPolicy)
    - [QualityAgentConversationStoragePolicy](#metaxisdata-v1-QualityAgentConversationStoragePolicy)
    - [QualityAgentConversationWakePolicy](#metaxisdata-v1-QualityAgentConversationWakePolicy)
  
    - [AgentChannelService](#metaxisdata-v1-AgentChannelService)
  
- [v1/common.proto](#v1_common-proto)
    - [Engine](#metaxisdata-v1-Engine)
    - [State](#metaxisdata-v1-State)
  
- [v1/application_service.proto](#v1_application_service-proto)
    - [Application](#metaxisdata-v1-Application)
    - [ApplicationAPIKey](#metaxisdata-v1-ApplicationAPIKey)
    - [ApplicationSQL](#metaxisdata-v1-ApplicationSQL)
    - [ApplicationSQLObservation](#metaxisdata-v1-ApplicationSQLObservation)
    - [CreateApplicationAPIKeyRequest](#metaxisdata-v1-CreateApplicationAPIKeyRequest)
    - [CreateApplicationAPIKeyResponse](#metaxisdata-v1-CreateApplicationAPIKeyResponse)
    - [CreateApplicationRequest](#metaxisdata-v1-CreateApplicationRequest)
    - [CreateApplicationResponse](#metaxisdata-v1-CreateApplicationResponse)
    - [DeleteApplicationRequest](#metaxisdata-v1-DeleteApplicationRequest)
    - [DeleteApplicationSQLRequest](#metaxisdata-v1-DeleteApplicationSQLRequest)
    - [GetApplicationSQLRequest](#metaxisdata-v1-GetApplicationSQLRequest)
    - [ListApplicationAPIKeysRequest](#metaxisdata-v1-ListApplicationAPIKeysRequest)
    - [ListApplicationAPIKeysResponse](#metaxisdata-v1-ListApplicationAPIKeysResponse)
    - [ListApplicationSQLsRequest](#metaxisdata-v1-ListApplicationSQLsRequest)
    - [ListApplicationSQLsResponse](#metaxisdata-v1-ListApplicationSQLsResponse)
    - [ListApplicationsRequest](#metaxisdata-v1-ListApplicationsRequest)
    - [ListApplicationsResponse](#metaxisdata-v1-ListApplicationsResponse)
    - [RevokeApplicationAPIKeyRequest](#metaxisdata-v1-RevokeApplicationAPIKeyRequest)
    - [UpdateApplicationRequest](#metaxisdata-v1-UpdateApplicationRequest)
  
    - [ApplicationSQLKind](#metaxisdata-v1-ApplicationSQLKind)
  
    - [ApplicationService](#metaxisdata-v1-ApplicationService)
  
- [v1/audit_log_service.proto](#v1_audit_log_service-proto)
    - [AuditLog](#metaxisdata-v1-AuditLog)
    - [AuditLogStatus](#metaxisdata-v1-AuditLogStatus)
    - [AuditRequestMetadata](#metaxisdata-v1-AuditRequestMetadata)
    - [ListAuditLogsRequest](#metaxisdata-v1-ListAuditLogsRequest)
    - [ListAuditLogsResponse](#metaxisdata-v1-ListAuditLogsResponse)
  
    - [AuditLogSeverity](#metaxisdata-v1-AuditLogSeverity)
  
    - [AuditLogService](#metaxisdata-v1-AuditLogService)
  
- [v1/external_account_service.proto](#v1_external_account_service-proto)
    - [CreateLinkCodeRequest](#metaxisdata-v1-CreateLinkCodeRequest)
    - [DeleteExternalAccountRequest](#metaxisdata-v1-DeleteExternalAccountRequest)
    - [ExternalAccount](#metaxisdata-v1-ExternalAccount)
    - [ExternalAccountChannel](#metaxisdata-v1-ExternalAccountChannel)
    - [ExternalIdentityConflict](#metaxisdata-v1-ExternalIdentityConflict)
    - [ExternalLinkCode](#metaxisdata-v1-ExternalLinkCode)
    - [ListExternalAccountsRequest](#metaxisdata-v1-ListExternalAccountsRequest)
    - [ListExternalAccountsResponse](#metaxisdata-v1-ListExternalAccountsResponse)
    - [ListExternalIdentityConflictsRequest](#metaxisdata-v1-ListExternalIdentityConflictsRequest)
    - [ListExternalIdentityConflictsResponse](#metaxisdata-v1-ListExternalIdentityConflictsResponse)
    - [UpdateExternalAccountRequest](#metaxisdata-v1-UpdateExternalAccountRequest)
  
    - [ExternalAccountStatus](#metaxisdata-v1-ExternalAccountStatus)
    - [ExternalIdentityConflictKind](#metaxisdata-v1-ExternalIdentityConflictKind)
    - [ExternalLoginSource](#metaxisdata-v1-ExternalLoginSource)
    - [ExternalProvider](#metaxisdata-v1-ExternalProvider)
    - [ExternalRecognitionSource](#metaxisdata-v1-ExternalRecognitionSource)
  
    - [ExternalAccountService](#metaxisdata-v1-ExternalAccountService)
  
- [v1/identity_types.proto](#v1_identity_types-proto)
    - [FieldMapping](#metaxisdata-v1-FieldMapping)
    - [IdentityProviderUserInfo](#metaxisdata-v1-IdentityProviderUserInfo)
  
    - [OAuth2AuthStyle](#metaxisdata-v1-OAuth2AuthStyle)
  
- [v1/user_service.proto](#v1_user_service-proto)
    - [BatchGetUsersRequest](#metaxisdata-v1-BatchGetUsersRequest)
    - [BatchGetUsersResponse](#metaxisdata-v1-BatchGetUsersResponse)
    - [CreateUserRequest](#metaxisdata-v1-CreateUserRequest)
    - [DeleteUserRequest](#metaxisdata-v1-DeleteUserRequest)
    - [GetUserRequest](#metaxisdata-v1-GetUserRequest)
    - [ListUsersRequest](#metaxisdata-v1-ListUsersRequest)
    - [ListUsersResponse](#metaxisdata-v1-ListUsersResponse)
    - [UndeleteUserRequest](#metaxisdata-v1-UndeleteUserRequest)
    - [UpdateUserRequest](#metaxisdata-v1-UpdateUserRequest)
    - [User](#metaxisdata-v1-User)
    - [UserProfile](#metaxisdata-v1-UserProfile)
  
    - [UserType](#metaxisdata-v1-UserType)
  
    - [UserService](#metaxisdata-v1-UserService)
  
- [v1/auth_service.proto](#v1_auth_service-proto)
    - [ApproveDeviceLoginRequest](#metaxisdata-v1-ApproveDeviceLoginRequest)
    - [BindOAuthAccountToExistingRequest](#metaxisdata-v1-BindOAuthAccountToExistingRequest)
    - [BindOAuthAccountToExistingResponse](#metaxisdata-v1-BindOAuthAccountToExistingResponse)
    - [CancelOAuthAccountChoiceRequest](#metaxisdata-v1-CancelOAuthAccountChoiceRequest)
    - [CompleteOAuthRequest](#metaxisdata-v1-CompleteOAuthRequest)
    - [CompleteOAuthResponse](#metaxisdata-v1-CompleteOAuthResponse)
    - [CreateAccountFromOAuthRequest](#metaxisdata-v1-CreateAccountFromOAuthRequest)
    - [CreateAccountFromOAuthResponse](#metaxisdata-v1-CreateAccountFromOAuthResponse)
    - [CreateDeviceLoginRequest](#metaxisdata-v1-CreateDeviceLoginRequest)
    - [CreateDeviceLoginResponse](#metaxisdata-v1-CreateDeviceLoginResponse)
    - [DeviceLogin](#metaxisdata-v1-DeviceLogin)
    - [ExchangeDeviceLoginRequest](#metaxisdata-v1-ExchangeDeviceLoginRequest)
    - [ExchangeDeviceLoginResponse](#metaxisdata-v1-ExchangeDeviceLoginResponse)
    - [ExchangeRefreshTokenRequest](#metaxisdata-v1-ExchangeRefreshTokenRequest)
    - [ExchangeRefreshTokenResponse](#metaxisdata-v1-ExchangeRefreshTokenResponse)
    - [GetDeviceLoginRequest](#metaxisdata-v1-GetDeviceLoginRequest)
    - [GetOAuthAccountChoiceRequest](#metaxisdata-v1-GetOAuthAccountChoiceRequest)
    - [LoginRequest](#metaxisdata-v1-LoginRequest)
    - [LoginResponse](#metaxisdata-v1-LoginResponse)
    - [LogoutRequest](#metaxisdata-v1-LogoutRequest)
    - [OAuthAccountChoice](#metaxisdata-v1-OAuthAccountChoice)
    - [OAuthConnectOutcome](#metaxisdata-v1-OAuthConnectOutcome)
    - [OAuthLoginOutcome](#metaxisdata-v1-OAuthLoginOutcome)
    - [OAuthTestOutcome](#metaxisdata-v1-OAuthTestOutcome)
    - [RefreshRequest](#metaxisdata-v1-RefreshRequest)
    - [RefreshResponse](#metaxisdata-v1-RefreshResponse)
    - [StartOAuthRequest](#metaxisdata-v1-StartOAuthRequest)
    - [StartOAuthResponse](#metaxisdata-v1-StartOAuthResponse)
  
    - [DeviceLoginState](#metaxisdata-v1-DeviceLoginState)
    - [OAuthIntent](#metaxisdata-v1-OAuthIntent)
  
    - [AuthService](#metaxisdata-v1-AuthService)
  
- [v1/connected_app_service.proto](#v1_connected_app_service-proto)
    - [ConnectedApp](#metaxisdata-v1-ConnectedApp)
    - [ListConnectedAppsRequest](#metaxisdata-v1-ListConnectedAppsRequest)
    - [ListConnectedAppsResponse](#metaxisdata-v1-ListConnectedAppsResponse)
    - [RevokeConnectedAppRequest](#metaxisdata-v1-RevokeConnectedAppRequest)
  
    - [ConnectedApp.Kind](#metaxisdata-v1-ConnectedApp-Kind)
    - [ConnectedApp.State](#metaxisdata-v1-ConnectedApp-State)
  
    - [ConnectedAppService](#metaxisdata-v1-ConnectedAppService)
  
- [v1/instance_service.proto](#v1_instance_service-proto)
    - [BatchSyncInstanceResult](#metaxisdata-v1-BatchSyncInstanceResult)
    - [BatchSyncInstancesRequest](#metaxisdata-v1-BatchSyncInstancesRequest)
    - [BatchSyncInstancesResponse](#metaxisdata-v1-BatchSyncInstancesResponse)
    - [BatchUpdateInstanceResult](#metaxisdata-v1-BatchUpdateInstanceResult)
    - [BatchUpdateInstancesRequest](#metaxisdata-v1-BatchUpdateInstancesRequest)
    - [BatchUpdateInstancesResponse](#metaxisdata-v1-BatchUpdateInstancesResponse)
    - [CreateDataSourceRequest](#metaxisdata-v1-CreateDataSourceRequest)
    - [CreateInstanceRequest](#metaxisdata-v1-CreateInstanceRequest)
    - [DataSource](#metaxisdata-v1-DataSource)
    - [DataSource.ExtraConnectionParametersEntry](#metaxisdata-v1-DataSource-ExtraConnectionParametersEntry)
    - [DeleteDataSourceRequest](#metaxisdata-v1-DeleteDataSourceRequest)
    - [DeleteInstanceRequest](#metaxisdata-v1-DeleteInstanceRequest)
    - [GetInstanceRequest](#metaxisdata-v1-GetInstanceRequest)
    - [Instance](#metaxisdata-v1-Instance)
    - [InstanceResource](#metaxisdata-v1-InstanceResource)
    - [ListInstancesRequest](#metaxisdata-v1-ListInstancesRequest)
    - [ListInstancesResponse](#metaxisdata-v1-ListInstancesResponse)
    - [SyncInstanceRequest](#metaxisdata-v1-SyncInstanceRequest)
    - [SyncInstanceResponse](#metaxisdata-v1-SyncInstanceResponse)
    - [UndeleteInstanceRequest](#metaxisdata-v1-UndeleteInstanceRequest)
    - [UpdateDataSourceRequest](#metaxisdata-v1-UpdateDataSourceRequest)
    - [UpdateInstanceRequest](#metaxisdata-v1-UpdateInstanceRequest)
  
    - [DataSourceType](#metaxisdata-v1-DataSourceType)
  
    - [InstanceService](#metaxisdata-v1-InstanceService)
  
- [v1/database_service.proto](#v1_database_service-proto)
    - [ApplicationSQLMetadata](#metaxisdata-v1-ApplicationSQLMetadata)
    - [BoundingBox](#metaxisdata-v1-BoundingBox)
    - [CheckConstraintMetadata](#metaxisdata-v1-CheckConstraintMetadata)
    - [ColumnMetadata](#metaxisdata-v1-ColumnMetadata)
    - [CreateManualSQLRequest](#metaxisdata-v1-CreateManualSQLRequest)
    - [Database](#metaxisdata-v1-Database)
    - [Database.LabelsEntry](#metaxisdata-v1-Database-LabelsEntry)
    - [DatabaseSchemaMetadata](#metaxisdata-v1-DatabaseSchemaMetadata)
    - [DeleteManualSQLRequest](#metaxisdata-v1-DeleteManualSQLRequest)
    - [DependencyColumn](#metaxisdata-v1-DependencyColumn)
    - [DependencyTable](#metaxisdata-v1-DependencyTable)
    - [DiffMetadataRequest](#metaxisdata-v1-DiffMetadataRequest)
    - [DiffMetadataResponse](#metaxisdata-v1-DiffMetadataResponse)
    - [DimensionalConfig](#metaxisdata-v1-DimensionalConfig)
    - [EnumTypeMetadata](#metaxisdata-v1-EnumTypeMetadata)
    - [EventMetadata](#metaxisdata-v1-EventMetadata)
    - [EventTriggerMetadata](#metaxisdata-v1-EventTriggerMetadata)
    - [ExcludeConstraintMetadata](#metaxisdata-v1-ExcludeConstraintMetadata)
    - [ExtensionMetadata](#metaxisdata-v1-ExtensionMetadata)
    - [ExternalTableMetadata](#metaxisdata-v1-ExternalTableMetadata)
    - [ForeignKeyMetadata](#metaxisdata-v1-ForeignKeyMetadata)
    - [FunctionMetadata](#metaxisdata-v1-FunctionMetadata)
    - [GenerationMetadata](#metaxisdata-v1-GenerationMetadata)
    - [GetManualSQLRequest](#metaxisdata-v1-GetManualSQLRequest)
    - [GetMetadataHistoryEventRequest](#metaxisdata-v1-GetMetadataHistoryEventRequest)
    - [GetMetadataRequest](#metaxisdata-v1-GetMetadataRequest)
    - [GetMetadataResponse](#metaxisdata-v1-GetMetadataResponse)
    - [GetSchemaStringRequest](#metaxisdata-v1-GetSchemaStringRequest)
    - [GridLevel](#metaxisdata-v1-GridLevel)
    - [IndexMetadata](#metaxisdata-v1-IndexMetadata)
    - [ListDatabasesRequest](#metaxisdata-v1-ListDatabasesRequest)
    - [ListDatabasesResponse](#metaxisdata-v1-ListDatabasesResponse)
    - [ListManualSQLsRequest](#metaxisdata-v1-ListManualSQLsRequest)
    - [ListManualSQLsResponse](#metaxisdata-v1-ListManualSQLsResponse)
    - [ListMetadataHistoryRequest](#metaxisdata-v1-ListMetadataHistoryRequest)
    - [ListMetadataHistoryResponse](#metaxisdata-v1-ListMetadataHistoryResponse)
    - [ListMetadataRequest](#metaxisdata-v1-ListMetadataRequest)
    - [ManualSQL](#metaxisdata-v1-ManualSQL)
    - [ManualSQL.AttributesEntry](#metaxisdata-v1-ManualSQL-AttributesEntry)
    - [ManualSQLMetadata](#metaxisdata-v1-ManualSQLMetadata)
    - [ManualSQLMetadata.AttributesEntry](#metaxisdata-v1-ManualSQLMetadata-AttributesEntry)
    - [MaterializedViewMetadata](#metaxisdata-v1-MaterializedViewMetadata)
    - [MetadataFieldChange](#metaxisdata-v1-MetadataFieldChange)
    - [MetadataHistoryChangeGroup](#metaxisdata-v1-MetadataHistoryChangeGroup)
    - [MetadataHistoryChangeItem](#metaxisdata-v1-MetadataHistoryChangeItem)
    - [MetadataHistoryChildSnapshot](#metaxisdata-v1-MetadataHistoryChildSnapshot)
    - [MetadataHistoryEvent](#metaxisdata-v1-MetadataHistoryEvent)
    - [MetadataHistorySectionChangeCount](#metaxisdata-v1-MetadataHistorySectionChangeCount)
    - [MetadataHistoryTimelineEntry](#metaxisdata-v1-MetadataHistoryTimelineEntry)
    - [MetadataResponse](#metaxisdata-v1-MetadataResponse)
    - [MetadataResponse.Metadata](#metaxisdata-v1-MetadataResponse-Metadata)
    - [MetadataSchemaString](#metaxisdata-v1-MetadataSchemaString)
    - [ProcedureMetadata](#metaxisdata-v1-ProcedureMetadata)
    - [RuleMetadata](#metaxisdata-v1-RuleMetadata)
    - [SchemaMetadata](#metaxisdata-v1-SchemaMetadata)
    - [SearchManualSQLRequest](#metaxisdata-v1-SearchManualSQLRequest)
    - [SearchManualSQLResponse](#metaxisdata-v1-SearchManualSQLResponse)
    - [SearchMetadataRequest](#metaxisdata-v1-SearchMetadataRequest)
    - [SearchMetadataResponse](#metaxisdata-v1-SearchMetadataResponse)
    - [SearchMetadataResult](#metaxisdata-v1-SearchMetadataResult)
    - [SequenceMetadata](#metaxisdata-v1-SequenceMetadata)
    - [SpatialIndexConfig](#metaxisdata-v1-SpatialIndexConfig)
    - [SpatialIndexConfig.EngineSpecificEntry](#metaxisdata-v1-SpatialIndexConfig-EngineSpecificEntry)
    - [StorageConfig](#metaxisdata-v1-StorageConfig)
    - [StoredMetadata](#metaxisdata-v1-StoredMetadata)
    - [SyncDatabaseRequest](#metaxisdata-v1-SyncDatabaseRequest)
    - [SyncDatabaseResponse](#metaxisdata-v1-SyncDatabaseResponse)
    - [TableMetadata](#metaxisdata-v1-TableMetadata)
    - [TablePartitionMetadata](#metaxisdata-v1-TablePartitionMetadata)
    - [TessellationConfig](#metaxisdata-v1-TessellationConfig)
    - [TriggerMetadata](#metaxisdata-v1-TriggerMetadata)
    - [UpdateManualSQLRequest](#metaxisdata-v1-UpdateManualSQLRequest)
    - [ViewMetadata](#metaxisdata-v1-ViewMetadata)
  
    - [ColumnMetadata.IdentityGeneration](#metaxisdata-v1-ColumnMetadata-IdentityGeneration)
    - [GenerationMetadata.Type](#metaxisdata-v1-GenerationMetadata-Type)
    - [MetaType](#metaxisdata-v1-MetaType)
    - [MetadataHistoryOperation](#metaxisdata-v1-MetadataHistoryOperation)
    - [MetadataHistorySection](#metaxisdata-v1-MetadataHistorySection)
    - [TablePartitionMetadata.Type](#metaxisdata-v1-TablePartitionMetadata-Type)
  
    - [DatabaseService](#metaxisdata-v1-DatabaseService)
  
- [v1/explain_sql_service.proto](#v1_explain_sql_service-proto)
    - [ExplainSQLMetadata](#metaxisdata-v1-ExplainSQLMetadata)
    - [ExplainSQLProgress](#metaxisdata-v1-ExplainSQLProgress)
    - [ExplainSQLRequest](#metaxisdata-v1-ExplainSQLRequest)
    - [ExplainSQLResponse](#metaxisdata-v1-ExplainSQLResponse)
  
    - [ExplainSQLService](#metaxisdata-v1-ExplainSQLService)
  
- [v1/report_service.proto](#v1_report_service-proto)
    - [CreateReportCommentRequest](#metaxisdata-v1-CreateReportCommentRequest)
    - [CreateReportShareLinkRequest](#metaxisdata-v1-CreateReportShareLinkRequest)
    - [CreateReportShareLinkResponse](#metaxisdata-v1-CreateReportShareLinkResponse)
    - [DeleteReportCommentRequest](#metaxisdata-v1-DeleteReportCommentRequest)
    - [DeleteReportRequest](#metaxisdata-v1-DeleteReportRequest)
    - [GetReportContentRequest](#metaxisdata-v1-GetReportContentRequest)
    - [GetReportContentResponse](#metaxisdata-v1-GetReportContentResponse)
    - [GetReportRequest](#metaxisdata-v1-GetReportRequest)
    - [GetSharedReportContentRequest](#metaxisdata-v1-GetSharedReportContentRequest)
    - [GetSharedReportContentResponse](#metaxisdata-v1-GetSharedReportContentResponse)
    - [GetSharedReportRequest](#metaxisdata-v1-GetSharedReportRequest)
    - [ListReportCommentsRequest](#metaxisdata-v1-ListReportCommentsRequest)
    - [ListReportCommentsResponse](#metaxisdata-v1-ListReportCommentsResponse)
    - [ListReportShareCandidatesRequest](#metaxisdata-v1-ListReportShareCandidatesRequest)
    - [ListReportShareCandidatesResponse](#metaxisdata-v1-ListReportShareCandidatesResponse)
    - [ListReportsRequest](#metaxisdata-v1-ListReportsRequest)
    - [ListReportsResponse](#metaxisdata-v1-ListReportsResponse)
    - [Report](#metaxisdata-v1-Report)
    - [ReportAnchor](#metaxisdata-v1-ReportAnchor)
    - [ReportComment](#metaxisdata-v1-ReportComment)
    - [ReportFormat](#metaxisdata-v1-ReportFormat)
    - [ReportShare](#metaxisdata-v1-ReportShare)
    - [ReportShareCandidate](#metaxisdata-v1-ReportShareCandidate)
    - [ReportShareLink](#metaxisdata-v1-ReportShareLink)
    - [ReportSharing](#metaxisdata-v1-ReportSharing)
    - [ResolveReportCommentRequest](#metaxisdata-v1-ResolveReportCommentRequest)
    - [RevokeReportShareLinkRequest](#metaxisdata-v1-RevokeReportShareLinkRequest)
    - [RevokeReportShareLinkResponse](#metaxisdata-v1-RevokeReportShareLinkResponse)
    - [SaveQualityReportRequest](#metaxisdata-v1-SaveQualityReportRequest)
    - [SetReportSharingRequest](#metaxisdata-v1-SetReportSharingRequest)
    - [SharedReport](#metaxisdata-v1-SharedReport)
    - [UpdateReportCommentRequest](#metaxisdata-v1-UpdateReportCommentRequest)
  
    - [ReportListView](#metaxisdata-v1-ReportListView)
    - [ReportShareMemberType](#metaxisdata-v1-ReportShareMemberType)
    - [ReportSource](#metaxisdata-v1-ReportSource)
    - [ReportViewer](#metaxisdata-v1-ReportViewer)
  
    - [ReportService](#metaxisdata-v1-ReportService)
  
- [v1/llm_service.proto](#v1_llm_service-proto)
    - [CreateLLMProviderProfileRequest](#metaxisdata-v1-CreateLLMProviderProfileRequest)
    - [DeleteLLMProviderProfileRequest](#metaxisdata-v1-DeleteLLMProviderProfileRequest)
    - [FetchLLMModelsRequest](#metaxisdata-v1-FetchLLMModelsRequest)
    - [FetchLLMModelsResponse](#metaxisdata-v1-FetchLLMModelsResponse)
    - [ListLLMProviderProfilesRequest](#metaxisdata-v1-ListLLMProviderProfilesRequest)
    - [ListLLMProviderProfilesResponse](#metaxisdata-v1-ListLLMProviderProfilesResponse)
    - [LlmDiscoveredModel](#metaxisdata-v1-LlmDiscoveredModel)
    - [LlmProviderDefinition](#metaxisdata-v1-LlmProviderDefinition)
    - [LlmProviderLimits](#metaxisdata-v1-LlmProviderLimits)
    - [LlmProviderModel](#metaxisdata-v1-LlmProviderModel)
    - [LlmProviderModelRef](#metaxisdata-v1-LlmProviderModelRef)
    - [LlmProviderProfile](#metaxisdata-v1-LlmProviderProfile)
    - [UpdateLLMProviderProfileRequest](#metaxisdata-v1-UpdateLLMProviderProfileRequest)
  
    - [LLMProviderType](#metaxisdata-v1-LLMProviderType)
  
    - [LLMService](#metaxisdata-v1-LLMService)
  
- [v1/setting_service.proto](#v1_setting_service-proto)
    - [DataQualitySetting](#metaxisdata-v1-DataQualitySetting)
    - [EmailSetting](#metaxisdata-v1-EmailSetting)
    - [GetDebugConfigRequest](#metaxisdata-v1-GetDebugConfigRequest)
    - [GetDebugConfigResponse](#metaxisdata-v1-GetDebugConfigResponse)
    - [GetEmailSettingRequest](#metaxisdata-v1-GetEmailSettingRequest)
    - [GetQuietHoursSettingRequest](#metaxisdata-v1-GetQuietHoursSettingRequest)
    - [GetWorkspaceProfileSettingRequest](#metaxisdata-v1-GetWorkspaceProfileSettingRequest)
    - [MaintenanceWindow](#metaxisdata-v1-MaintenanceWindow)
    - [QualityDigestSetting](#metaxisdata-v1-QualityDigestSetting)
    - [QuietHoursSetting](#metaxisdata-v1-QuietHoursSetting)
    - [QuietWindow](#metaxisdata-v1-QuietWindow)
    - [SMTPConfig](#metaxisdata-v1-SMTPConfig)
    - [SendTestEmailRequest](#metaxisdata-v1-SendTestEmailRequest)
    - [SendTestEmailResponse](#metaxisdata-v1-SendTestEmailResponse)
    - [UpdateDebugConfigRequest](#metaxisdata-v1-UpdateDebugConfigRequest)
    - [UpdateDebugConfigResponse](#metaxisdata-v1-UpdateDebugConfigResponse)
    - [UpdateEmailSettingRequest](#metaxisdata-v1-UpdateEmailSettingRequest)
    - [UpdateQuietHoursSettingRequest](#metaxisdata-v1-UpdateQuietHoursSettingRequest)
    - [UpdateWorkspaceProfileSettingRequest](#metaxisdata-v1-UpdateWorkspaceProfileSettingRequest)
    - [WorkspaceProfileSetting](#metaxisdata-v1-WorkspaceProfileSetting)
  
    - [DayOfWeek](#metaxisdata-v1-DayOfWeek)
    - [QualityBaselineSensitivity](#metaxisdata-v1-QualityBaselineSensitivity)
    - [SMTPAuthentication](#metaxisdata-v1-SMTPAuthentication)
    - [SMTPEncryption](#metaxisdata-v1-SMTPEncryption)
  
    - [SettingService](#metaxisdata-v1-SettingService)
  
- [v1/data_quality_service.proto](#v1_data_quality_service-proto)
    - [AcceptedValuesConfig](#metaxisdata-v1-AcceptedValuesConfig)
    - [AcceptedValuesQuery](#metaxisdata-v1-AcceptedValuesQuery)
    - [AcknowledgeQualityTargetSchemaRequest](#metaxisdata-v1-AcknowledgeQualityTargetSchemaRequest)
    - [AcknowledgeQualityTargetSchemaResponse](#metaxisdata-v1-AcknowledgeQualityTargetSchemaResponse)
    - [AdoptQualityAgentPendingSuggestionsRequest](#metaxisdata-v1-AdoptQualityAgentPendingSuggestionsRequest)
    - [AdoptQualityAgentPendingSuggestionsResponse](#metaxisdata-v1-AdoptQualityAgentPendingSuggestionsResponse)
    - [AggregateConfig](#metaxisdata-v1-AggregateConfig)
    - [BatchCreateQualityRuleResult](#metaxisdata-v1-BatchCreateQualityRuleResult)
    - [BatchCreateQualityRulesRequest](#metaxisdata-v1-BatchCreateQualityRulesRequest)
    - [BatchCreateQualityRulesResponse](#metaxisdata-v1-BatchCreateQualityRulesResponse)
    - [BatchUpdateQualityRuleResult](#metaxisdata-v1-BatchUpdateQualityRuleResult)
    - [BatchUpdateQualityRulesRequest](#metaxisdata-v1-BatchUpdateQualityRulesRequest)
    - [BatchUpdateQualityRulesResponse](#metaxisdata-v1-BatchUpdateQualityRulesResponse)
    - [BatchUpdateQualitySuggestionResult](#metaxisdata-v1-BatchUpdateQualitySuggestionResult)
    - [BatchUpdateQualitySuggestionsRequest](#metaxisdata-v1-BatchUpdateQualitySuggestionsRequest)
    - [BatchUpdateQualitySuggestionsResponse](#metaxisdata-v1-BatchUpdateQualitySuggestionsResponse)
    - [CelExpressionConfig](#metaxisdata-v1-CelExpressionConfig)
    - [ColumnProfile](#metaxisdata-v1-ColumnProfile)
    - [ColumnProfileStats](#metaxisdata-v1-ColumnProfileStats)
    - [ColumnSemanticLabel](#metaxisdata-v1-ColumnSemanticLabel)
    - [ColumnValue](#metaxisdata-v1-ColumnValue)
    - [CreateQualityAgentRequest](#metaxisdata-v1-CreateQualityAgentRequest)
    - [CreateQualityAgentResponse](#metaxisdata-v1-CreateQualityAgentResponse)
    - [CreateQualityCodeTableRequest](#metaxisdata-v1-CreateQualityCodeTableRequest)
    - [CreateQualityRuleRequest](#metaxisdata-v1-CreateQualityRuleRequest)
    - [CreateQualityRuleTemplateRequest](#metaxisdata-v1-CreateQualityRuleTemplateRequest)
    - [CrossColumnConfig](#metaxisdata-v1-CrossColumnConfig)
    - [CrossTableConfig](#metaxisdata-v1-CrossTableConfig)
    - [CrossTableReference](#metaxisdata-v1-CrossTableReference)
    - [CustomSQLConfig](#metaxisdata-v1-CustomSQLConfig)
    - [DeleteQualityCodeTableRequest](#metaxisdata-v1-DeleteQualityCodeTableRequest)
    - [DeleteQualityRuleRequest](#metaxisdata-v1-DeleteQualityRuleRequest)
    - [DeleteQualityRuleTemplateRequest](#metaxisdata-v1-DeleteQualityRuleTemplateRequest)
    - [DisableQualityAgentRequest](#metaxisdata-v1-DisableQualityAgentRequest)
    - [DownloadQualityAgentFileRequest](#metaxisdata-v1-DownloadQualityAgentFileRequest)
    - [DownloadQualityAgentFileResponse](#metaxisdata-v1-DownloadQualityAgentFileResponse)
    - [ExplainQualityExecutionRequest](#metaxisdata-v1-ExplainQualityExecutionRequest)
    - [ExplainQualityExecutionResponse](#metaxisdata-v1-ExplainQualityExecutionResponse)
    - [ExportQualityDataChunk](#metaxisdata-v1-ExportQualityDataChunk)
    - [ExportQualityExecutionsRequest](#metaxisdata-v1-ExportQualityExecutionsRequest)
    - [ExportQualityIssuesRequest](#metaxisdata-v1-ExportQualityIssuesRequest)
    - [ExportQualityReportRequest](#metaxisdata-v1-ExportQualityReportRequest)
    - [ExportQualityReportResponse](#metaxisdata-v1-ExportQualityReportResponse)
    - [ExportQualityTargetsRequest](#metaxisdata-v1-ExportQualityTargetsRequest)
    - [FailureSample](#metaxisdata-v1-FailureSample)
    - [FreshnessConfig](#metaxisdata-v1-FreshnessConfig)
    - [GetQualityAgentActivityRequest](#metaxisdata-v1-GetQualityAgentActivityRequest)
    - [GetQualityAgentAskRequest](#metaxisdata-v1-GetQualityAgentAskRequest)
    - [GetQualityAgentDecisionRequestRequest](#metaxisdata-v1-GetQualityAgentDecisionRequestRequest)
    - [GetQualityAgentRequest](#metaxisdata-v1-GetQualityAgentRequest)
    - [GetQualityAgentSessionRequest](#metaxisdata-v1-GetQualityAgentSessionRequest)
    - [GetQualityAgentUsageRequest](#metaxisdata-v1-GetQualityAgentUsageRequest)
    - [GetQualityCodeTableRequest](#metaxisdata-v1-GetQualityCodeTableRequest)
    - [GetQualityConsumptionCoverageRequest](#metaxisdata-v1-GetQualityConsumptionCoverageRequest)
    - [GetQualityConsumptionCoverageResponse](#metaxisdata-v1-GetQualityConsumptionCoverageResponse)
    - [GetQualityContractRequest](#metaxisdata-v1-GetQualityContractRequest)
    - [GetQualityContractRevisionRequest](#metaxisdata-v1-GetQualityContractRevisionRequest)
    - [GetQualityContractRevisionResponse](#metaxisdata-v1-GetQualityContractRevisionResponse)
    - [GetQualityExecutionRequest](#metaxisdata-v1-GetQualityExecutionRequest)
    - [GetQualityGateRequest](#metaxisdata-v1-GetQualityGateRequest)
    - [GetQualityIssueRequest](#metaxisdata-v1-GetQualityIssueRequest)
    - [GetQualityLLMUsageRequest](#metaxisdata-v1-GetQualityLLMUsageRequest)
    - [GetQualityOverviewRequest](#metaxisdata-v1-GetQualityOverviewRequest)
    - [GetQualityRuleRequest](#metaxisdata-v1-GetQualityRuleRequest)
    - [GetQualityRuleTemplateRequest](#metaxisdata-v1-GetQualityRuleTemplateRequest)
    - [GetQualityRuleTrendRequest](#metaxisdata-v1-GetQualityRuleTrendRequest)
    - [GetQualityRunRequest](#metaxisdata-v1-GetQualityRunRequest)
    - [GetQualitySuggestionRequest](#metaxisdata-v1-GetQualitySuggestionRequest)
    - [GetQualityTargetImpactRequest](#metaxisdata-v1-GetQualityTargetImpactRequest)
    - [GetQualityTargetImpactResponse](#metaxisdata-v1-GetQualityTargetImpactResponse)
    - [GetQualityTargetRequest](#metaxisdata-v1-GetQualityTargetRequest)
    - [GetQualityTargetResponse](#metaxisdata-v1-GetQualityTargetResponse)
    - [GetQualityTargetScheduleRequest](#metaxisdata-v1-GetQualityTargetScheduleRequest)
    - [GroupCheckConfig](#metaxisdata-v1-GroupCheckConfig)
    - [ListColumnLabelsRequest](#metaxisdata-v1-ListColumnLabelsRequest)
    - [ListColumnLabelsResponse](#metaxisdata-v1-ListColumnLabelsResponse)
    - [ListColumnProfilesRequest](#metaxisdata-v1-ListColumnProfilesRequest)
    - [ListColumnProfilesResponse](#metaxisdata-v1-ListColumnProfilesResponse)
    - [ListQualityAgentAsksRequest](#metaxisdata-v1-ListQualityAgentAsksRequest)
    - [ListQualityAgentAsksResponse](#metaxisdata-v1-ListQualityAgentAsksResponse)
    - [ListQualityAgentCaseActionsRequest](#metaxisdata-v1-ListQualityAgentCaseActionsRequest)
    - [ListQualityAgentCaseActionsResponse](#metaxisdata-v1-ListQualityAgentCaseActionsResponse)
    - [ListQualityAgentCasesRequest](#metaxisdata-v1-ListQualityAgentCasesRequest)
    - [ListQualityAgentCasesResponse](#metaxisdata-v1-ListQualityAgentCasesResponse)
    - [ListQualityAgentConversationMessagesRequest](#metaxisdata-v1-ListQualityAgentConversationMessagesRequest)
    - [ListQualityAgentConversationMessagesResponse](#metaxisdata-v1-ListQualityAgentConversationMessagesResponse)
    - [ListQualityAgentDraftsRequest](#metaxisdata-v1-ListQualityAgentDraftsRequest)
    - [ListQualityAgentDraftsResponse](#metaxisdata-v1-ListQualityAgentDraftsResponse)
    - [ListQualityAgentReportsRequest](#metaxisdata-v1-ListQualityAgentReportsRequest)
    - [ListQualityAgentReportsResponse](#metaxisdata-v1-ListQualityAgentReportsResponse)
    - [ListQualityAgentRequestsRequest](#metaxisdata-v1-ListQualityAgentRequestsRequest)
    - [ListQualityAgentRequestsResponse](#metaxisdata-v1-ListQualityAgentRequestsResponse)
    - [ListQualityAgentSessionMessagesRequest](#metaxisdata-v1-ListQualityAgentSessionMessagesRequest)
    - [ListQualityAgentSessionMessagesResponse](#metaxisdata-v1-ListQualityAgentSessionMessagesResponse)
    - [ListQualityAgentSessionsRequest](#metaxisdata-v1-ListQualityAgentSessionsRequest)
    - [ListQualityAgentSessionsResponse](#metaxisdata-v1-ListQualityAgentSessionsResponse)
    - [ListQualityAgentsRequest](#metaxisdata-v1-ListQualityAgentsRequest)
    - [ListQualityAgentsResponse](#metaxisdata-v1-ListQualityAgentsResponse)
    - [ListQualityCodeTablesRequest](#metaxisdata-v1-ListQualityCodeTablesRequest)
    - [ListQualityCodeTablesResponse](#metaxisdata-v1-ListQualityCodeTablesResponse)
    - [ListQualityContractRevisionsRequest](#metaxisdata-v1-ListQualityContractRevisionsRequest)
    - [ListQualityContractRevisionsResponse](#metaxisdata-v1-ListQualityContractRevisionsResponse)
    - [ListQualityCoverageGapsRequest](#metaxisdata-v1-ListQualityCoverageGapsRequest)
    - [ListQualityCoverageGapsResponse](#metaxisdata-v1-ListQualityCoverageGapsResponse)
    - [ListQualityExecutionsRequest](#metaxisdata-v1-ListQualityExecutionsRequest)
    - [ListQualityExecutionsResponse](#metaxisdata-v1-ListQualityExecutionsResponse)
    - [ListQualityIssuesRequest](#metaxisdata-v1-ListQualityIssuesRequest)
    - [ListQualityIssuesResponse](#metaxisdata-v1-ListQualityIssuesResponse)
    - [ListQualityPlansRequest](#metaxisdata-v1-ListQualityPlansRequest)
    - [ListQualityPlansResponse](#metaxisdata-v1-ListQualityPlansResponse)
    - [ListQualityRuleTemplatesRequest](#metaxisdata-v1-ListQualityRuleTemplatesRequest)
    - [ListQualityRuleTemplatesResponse](#metaxisdata-v1-ListQualityRuleTemplatesResponse)
    - [ListQualityRulesRequest](#metaxisdata-v1-ListQualityRulesRequest)
    - [ListQualityRulesResponse](#metaxisdata-v1-ListQualityRulesResponse)
    - [ListQualityRunsRequest](#metaxisdata-v1-ListQualityRunsRequest)
    - [ListQualityRunsResponse](#metaxisdata-v1-ListQualityRunsResponse)
    - [ListQualitySuggestionsRequest](#metaxisdata-v1-ListQualitySuggestionsRequest)
    - [ListQualitySuggestionsResponse](#metaxisdata-v1-ListQualitySuggestionsResponse)
    - [ListQualityTargetsRequest](#metaxisdata-v1-ListQualityTargetsRequest)
    - [ListQualityTargetsResponse](#metaxisdata-v1-ListQualityTargetsResponse)
    - [NullPercentConfig](#metaxisdata-v1-NullPercentConfig)
    - [PauseQualityAgentRequest](#metaxisdata-v1-PauseQualityAgentRequest)
    - [PreviewQualityRuleRequest](#metaxisdata-v1-PreviewQualityRuleRequest)
    - [PreviewQualityRuleResponse](#metaxisdata-v1-PreviewQualityRuleResponse)
    - [ProfileColumnsRequest](#metaxisdata-v1-ProfileColumnsRequest)
    - [ProfileColumnsResponse](#metaxisdata-v1-ProfileColumnsResponse)
    - [ProfileValue](#metaxisdata-v1-ProfileValue)
    - [PublishQualityContractRequest](#metaxisdata-v1-PublishQualityContractRequest)
    - [PublishQualityContractResponse](#metaxisdata-v1-PublishQualityContractResponse)
    - [QualityAgent](#metaxisdata-v1-QualityAgent)
    - [QualityAgentActivity](#metaxisdata-v1-QualityAgentActivity)
    - [QualityAgentAdoptionSetting](#metaxisdata-v1-QualityAgentAdoptionSetting)
    - [QualityAgentAdoptionStatus](#metaxisdata-v1-QualityAgentAdoptionStatus)
    - [QualityAgentAnswer](#metaxisdata-v1-QualityAgentAnswer)
    - [QualityAgentAsk](#metaxisdata-v1-QualityAgentAsk)
    - [QualityAgentCase](#metaxisdata-v1-QualityAgentCase)
    - [QualityAgentCaseAction](#metaxisdata-v1-QualityAgentCaseAction)
    - [QualityAgentCheckRef](#metaxisdata-v1-QualityAgentCheckRef)
    - [QualityAgentFieldPatch](#metaxisdata-v1-QualityAgentFieldPatch)
    - [QualityAgentFile](#metaxisdata-v1-QualityAgentFile)
    - [QualityAgentQuestion](#metaxisdata-v1-QualityAgentQuestion)
    - [QualityAgentQuestionOption](#metaxisdata-v1-QualityAgentQuestionOption)
    - [QualityAgentReport](#metaxisdata-v1-QualityAgentReport)
    - [QualityAgentReportSchedule](#metaxisdata-v1-QualityAgentReportSchedule)
    - [QualityAgentRequest](#metaxisdata-v1-QualityAgentRequest)
    - [QualityAgentSession](#metaxisdata-v1-QualityAgentSession)
    - [QualityAgentSessionActivity](#metaxisdata-v1-QualityAgentSessionActivity)
    - [QualityAgentSessionContextUsage](#metaxisdata-v1-QualityAgentSessionContextUsage)
    - [QualityAgentSessionMessage](#metaxisdata-v1-QualityAgentSessionMessage)
    - [QualityAgentUsage](#metaxisdata-v1-QualityAgentUsage)
    - [QualityAgentUsageDay](#metaxisdata-v1-QualityAgentUsageDay)
    - [QualityAgentUsageLive](#metaxisdata-v1-QualityAgentUsageLive)
    - [QualityAgentUsageSession](#metaxisdata-v1-QualityAgentUsageSession)
    - [QualityAgentUsageTotals](#metaxisdata-v1-QualityAgentUsageTotals)
    - [QualityAgentViewerPermissions](#metaxisdata-v1-QualityAgentViewerPermissions)
    - [QualityAgentWorkspaceTokenBudget](#metaxisdata-v1-QualityAgentWorkspaceTokenBudget)
    - [QualityBaseline](#metaxisdata-v1-QualityBaseline)
    - [QualityCodeTable](#metaxisdata-v1-QualityCodeTable)
    - [QualityConsumptionGap](#metaxisdata-v1-QualityConsumptionGap)
    - [QualityContract](#metaxisdata-v1-QualityContract)
    - [QualityContractChangeSummary](#metaxisdata-v1-QualityContractChangeSummary)
    - [QualityContractCheck](#metaxisdata-v1-QualityContractCheck)
    - [QualityContractDiff](#metaxisdata-v1-QualityContractDiff)
    - [QualityContractIntent](#metaxisdata-v1-QualityContractIntent)
    - [QualityContractIntentExemption](#metaxisdata-v1-QualityContractIntentExemption)
    - [QualityContractIntentStatement](#metaxisdata-v1-QualityContractIntentStatement)
    - [QualityContractRevision](#metaxisdata-v1-QualityContractRevision)
    - [QualityContractSettings](#metaxisdata-v1-QualityContractSettings)
    - [QualityCoverageBreakdown](#metaxisdata-v1-QualityCoverageBreakdown)
    - [QualityCoverageGap](#metaxisdata-v1-QualityCoverageGap)
    - [QualityCoverageRequirement](#metaxisdata-v1-QualityCoverageRequirement)
    - [QualityDimensionScore](#metaxisdata-v1-QualityDimensionScore)
    - [QualityExecution](#metaxisdata-v1-QualityExecution)
    - [QualityExecutionReference](#metaxisdata-v1-QualityExecutionReference)
    - [QualityExecutionSummary](#metaxisdata-v1-QualityExecutionSummary)
    - [QualityFilter](#metaxisdata-v1-QualityFilter)
    - [QualityFilterClause](#metaxisdata-v1-QualityFilterClause)
    - [QualityGate](#metaxisdata-v1-QualityGate)
    - [QualityGateCheck](#metaxisdata-v1-QualityGateCheck)
    - [QualityImpactAsset](#metaxisdata-v1-QualityImpactAsset)
    - [QualityIssue](#metaxisdata-v1-QualityIssue)
    - [QualityIssueReference](#metaxisdata-v1-QualityIssueReference)
    - [QualityLLMUsage](#metaxisdata-v1-QualityLLMUsage)
    - [QualityOverview](#metaxisdata-v1-QualityOverview)
    - [QualityOwnerScore](#metaxisdata-v1-QualityOwnerScore)
    - [QualityPlan](#metaxisdata-v1-QualityPlan)
    - [QualityPlanCadence](#metaxisdata-v1-QualityPlanCadence)
    - [QualityPlanChange](#metaxisdata-v1-QualityPlanChange)
    - [QualityPlanCoverage](#metaxisdata-v1-QualityPlanCoverage)
    - [QualityReference](#metaxisdata-v1-QualityReference)
    - [QualityRootCauseCandidate](#metaxisdata-v1-QualityRootCauseCandidate)
    - [QualityRule](#metaxisdata-v1-QualityRule)
    - [QualityRuleConfig](#metaxisdata-v1-QualityRuleConfig)
    - [QualityRuleDraftConfig](#metaxisdata-v1-QualityRuleDraftConfig)
    - [QualityRuleHistory](#metaxisdata-v1-QualityRuleHistory)
    - [QualityRuleReference](#metaxisdata-v1-QualityRuleReference)
    - [QualityRuleSampling](#metaxisdata-v1-QualityRuleSampling)
    - [QualityRuleTemplate](#metaxisdata-v1-QualityRuleTemplate)
    - [QualityRuleTrend](#metaxisdata-v1-QualityRuleTrend)
    - [QualityRuleTrendPoint](#metaxisdata-v1-QualityRuleTrendPoint)
    - [QualityRun](#metaxisdata-v1-QualityRun)
    - [QualityStatusCounts](#metaxisdata-v1-QualityStatusCounts)
    - [QualitySuggestion](#metaxisdata-v1-QualitySuggestion)
    - [QualitySuggestionPayload](#metaxisdata-v1-QualitySuggestionPayload)
    - [QualitySuggestionQueueSummary](#metaxisdata-v1-QualitySuggestionQueueSummary)
    - [QualitySuggestionReference](#metaxisdata-v1-QualitySuggestionReference)
    - [QualitySuggestionRejection](#metaxisdata-v1-QualitySuggestionRejection)
    - [QualityTarget](#metaxisdata-v1-QualityTarget)
    - [QualityTargetColumn](#metaxisdata-v1-QualityTargetColumn)
    - [QualityTargetKey](#metaxisdata-v1-QualityTargetKey)
    - [QualityTargetPath](#metaxisdata-v1-QualityTargetPath)
    - [QualityTargetSchedule](#metaxisdata-v1-QualityTargetSchedule)
    - [QualityTargetSummary](#metaxisdata-v1-QualityTargetSummary)
    - [QualityThresholdBaseline](#metaxisdata-v1-QualityThresholdBaseline)
    - [QualityThresholdSuggestion](#metaxisdata-v1-QualityThresholdSuggestion)
    - [QualityThresholds](#metaxisdata-v1-QualityThresholds)
    - [QualityToolCall](#metaxisdata-v1-QualityToolCall)
    - [QualityTrendPoint](#metaxisdata-v1-QualityTrendPoint)
    - [RangeConfig](#metaxisdata-v1-RangeConfig)
    - [RecommendQualityChecksRequest](#metaxisdata-v1-RecommendQualityChecksRequest)
    - [RecommendQualityChecksResponse](#metaxisdata-v1-RecommendQualityChecksResponse)
    - [ReferentialIntegrityConfig](#metaxisdata-v1-ReferentialIntegrityConfig)
    - [RegexConfig](#metaxisdata-v1-RegexConfig)
    - [ResolveQualityReferenceRequest](#metaxisdata-v1-ResolveQualityReferenceRequest)
    - [ResumeQualityAgentSessionRequest](#metaxisdata-v1-ResumeQualityAgentSessionRequest)
    - [RowCountChangeConfig](#metaxisdata-v1-RowCountChangeConfig)
    - [RowCountConfig](#metaxisdata-v1-RowCountConfig)
    - [RunQualityRulesRequest](#metaxisdata-v1-RunQualityRulesRequest)
    - [RunQualityRulesResponse](#metaxisdata-v1-RunQualityRulesResponse)
    - [SchemaDriftColumn](#metaxisdata-v1-SchemaDriftColumn)
    - [SchemaDriftConfig](#metaxisdata-v1-SchemaDriftConfig)
    - [SegmentCheckConfig](#metaxisdata-v1-SegmentCheckConfig)
    - [SegmentObservation](#metaxisdata-v1-SegmentObservation)
    - [SegmentRecord](#metaxisdata-v1-SegmentRecord)
    - [SemanticLabelEvidence](#metaxisdata-v1-SemanticLabelEvidence)
    - [SemanticLabelSuggestion](#metaxisdata-v1-SemanticLabelSuggestion)
    - [SendQualityAgentMessageRequest](#metaxisdata-v1-SendQualityAgentMessageRequest)
    - [SetQualityAgentAdoptionRequest](#metaxisdata-v1-SetQualityAgentAdoptionRequest)
    - [StandardCodeConfig](#metaxisdata-v1-StandardCodeConfig)
    - [StartQualityAgentRequest](#metaxisdata-v1-StartQualityAgentRequest)
    - [StringLengthConfig](#metaxisdata-v1-StringLengthConfig)
    - [SuggestColumnLabelsRequest](#metaxisdata-v1-SuggestColumnLabelsRequest)
    - [SuggestColumnLabelsResponse](#metaxisdata-v1-SuggestColumnLabelsResponse)
    - [SuggestQualityRuleRequest](#metaxisdata-v1-SuggestQualityRuleRequest)
    - [SuggestQualityRuleResponse](#metaxisdata-v1-SuggestQualityRuleResponse)
    - [TransferQualityAgentOwnershipRequest](#metaxisdata-v1-TransferQualityAgentOwnershipRequest)
    - [UniqueCombinationConfig](#metaxisdata-v1-UniqueCombinationConfig)
    - [UniqueConfig](#metaxisdata-v1-UniqueConfig)
    - [UpdateColumnLabelRequest](#metaxisdata-v1-UpdateColumnLabelRequest)
    - [UpdateColumnLabelResponse](#metaxisdata-v1-UpdateColumnLabelResponse)
    - [UpdateQualityAgentRequest](#metaxisdata-v1-UpdateQualityAgentRequest)
    - [UpdateQualityCodeTableRequest](#metaxisdata-v1-UpdateQualityCodeTableRequest)
    - [UpdateQualityContractRequest](#metaxisdata-v1-UpdateQualityContractRequest)
    - [UpdateQualityIssueRequest](#metaxisdata-v1-UpdateQualityIssueRequest)
    - [UpdateQualityRuleRequest](#metaxisdata-v1-UpdateQualityRuleRequest)
    - [UpdateQualityRuleTemplateRequest](#metaxisdata-v1-UpdateQualityRuleTemplateRequest)
    - [UpdateQualitySuggestionRequest](#metaxisdata-v1-UpdateQualitySuggestionRequest)
    - [UpdateQualityTargetScheduleRequest](#metaxisdata-v1-UpdateQualityTargetScheduleRequest)
  
    - [ColumnLabelAction](#metaxisdata-v1-ColumnLabelAction)
    - [QualityAgentActivityState](#metaxisdata-v1-QualityAgentActivityState)
    - [QualityAgentAdoptionMode](#metaxisdata-v1-QualityAgentAdoptionMode)
    - [QualityAgentAskKind](#metaxisdata-v1-QualityAgentAskKind)
    - [QualityAgentAskStatus](#metaxisdata-v1-QualityAgentAskStatus)
    - [QualityAgentCaseActionKind](#metaxisdata-v1-QualityAgentCaseActionKind)
    - [QualityAgentCaseState](#metaxisdata-v1-QualityAgentCaseState)
    - [QualityAgentMessageAudience](#metaxisdata-v1-QualityAgentMessageAudience)
    - [QualityAgentMessageIntent](#metaxisdata-v1-QualityAgentMessageIntent)
    - [QualityAgentMessageOrigin](#metaxisdata-v1-QualityAgentMessageOrigin)
    - [QualityAgentMessageRole](#metaxisdata-v1-QualityAgentMessageRole)
    - [QualityAgentReportFrequency](#metaxisdata-v1-QualityAgentReportFrequency)
    - [QualityAgentReportPeriod](#metaxisdata-v1-QualityAgentReportPeriod)
    - [QualityAgentRequestKind](#metaxisdata-v1-QualityAgentRequestKind)
    - [QualityAgentRequestStatus](#metaxisdata-v1-QualityAgentRequestStatus)
    - [QualityAgentSessionMode](#metaxisdata-v1-QualityAgentSessionMode)
    - [QualityAgentSessionRole](#metaxisdata-v1-QualityAgentSessionRole)
    - [QualityAgentSessionState](#metaxisdata-v1-QualityAgentSessionState)
    - [QualityAgentState](#metaxisdata-v1-QualityAgentState)
    - [QualityAggregateFunction](#metaxisdata-v1-QualityAggregateFunction)
    - [QualityAssetCriticality](#metaxisdata-v1-QualityAssetCriticality)
    - [QualityBaselineDirection](#metaxisdata-v1-QualityBaselineDirection)
    - [QualityComparison](#metaxisdata-v1-QualityComparison)
    - [QualityComparisonOperator](#metaxisdata-v1-QualityComparisonOperator)
    - [QualityContractChangeKind](#metaxisdata-v1-QualityContractChangeKind)
    - [QualityContractIntentSource](#metaxisdata-v1-QualityContractIntentSource)
    - [QualityCoverageProperty](#metaxisdata-v1-QualityCoverageProperty)
    - [QualityCoverageSource](#metaxisdata-v1-QualityCoverageSource)
    - [QualityDimension](#metaxisdata-v1-QualityDimension)
    - [QualityEmptyBehavior](#metaxisdata-v1-QualityEmptyBehavior)
    - [QualityExecutionState](#metaxisdata-v1-QualityExecutionState)
    - [QualityExecutionTrigger](#metaxisdata-v1-QualityExecutionTrigger)
    - [QualityFilterOperator](#metaxisdata-v1-QualityFilterOperator)
    - [QualityFrequencyTier](#metaxisdata-v1-QualityFrequencyTier)
    - [QualityGateOutcome](#metaxisdata-v1-QualityGateOutcome)
    - [QualityGateVerdict](#metaxisdata-v1-QualityGateVerdict)
    - [QualityIssueStatus](#metaxisdata-v1-QualityIssueStatus)
    - [QualityLabelSource](#metaxisdata-v1-QualityLabelSource)
    - [QualityLabelStatus](#metaxisdata-v1-QualityLabelStatus)
    - [QualityObservedKind](#metaxisdata-v1-QualityObservedKind)
    - [QualityPlanChange.Kind](#metaxisdata-v1-QualityPlanChange-Kind)
    - [QualityPlanState](#metaxisdata-v1-QualityPlanState)
    - [QualityReferenceKind](#metaxisdata-v1-QualityReferenceKind)
    - [QualityResolutionReason](#metaxisdata-v1-QualityResolutionReason)
    - [QualityRuleEnforcement](#metaxisdata-v1-QualityRuleEnforcement)
    - [QualityRuleState](#metaxisdata-v1-QualityRuleState)
    - [QualityRuleType](#metaxisdata-v1-QualityRuleType)
    - [QualitySemanticType](#metaxisdata-v1-QualitySemanticType)
    - [QualitySeverity](#metaxisdata-v1-QualitySeverity)
    - [QualityStandardCode](#metaxisdata-v1-QualityStandardCode)
    - [QualityStatus](#metaxisdata-v1-QualityStatus)
    - [QualitySuggestionKind](#metaxisdata-v1-QualitySuggestionKind)
    - [QualitySuggestionSource](#metaxisdata-v1-QualitySuggestionSource)
    - [QualitySuggestionStatus](#metaxisdata-v1-QualitySuggestionStatus)
    - [QualityTargetOrder](#metaxisdata-v1-QualityTargetOrder)
    - [QualityThresholdMetric](#metaxisdata-v1-QualityThresholdMetric)
    - [QualityThresholdMode](#metaxisdata-v1-QualityThresholdMode)
    - [QualityThresholdSuggestionMethod](#metaxisdata-v1-QualityThresholdSuggestionMethod)
    - [QualityTrendNotice](#metaxisdata-v1-QualityTrendNotice)
    - [QualityTrendUnit](#metaxisdata-v1-QualityTrendUnit)
  
    - [DataQualityService](#metaxisdata-v1-DataQualityService)
  
- [v1/environment_service.proto](#v1_environment_service-proto)
    - [CreateEnvironmentRequest](#metaxisdata-v1-CreateEnvironmentRequest)
    - [DeleteEnvironmentRequest](#metaxisdata-v1-DeleteEnvironmentRequest)
    - [Environment](#metaxisdata-v1-Environment)
    - [Environment.TagsEntry](#metaxisdata-v1-Environment-TagsEntry)
    - [ListEnvironmentsRequest](#metaxisdata-v1-ListEnvironmentsRequest)
    - [ListEnvironmentsResponse](#metaxisdata-v1-ListEnvironmentsResponse)
    - [UpdateEnvironmentRequest](#metaxisdata-v1-UpdateEnvironmentRequest)
  
    - [EnvironmentService](#metaxisdata-v1-EnvironmentService)
  
- [v1/group_service.proto](#v1_group_service-proto)
    - [CreateGroupRequest](#metaxisdata-v1-CreateGroupRequest)
    - [DeleteGroupRequest](#metaxisdata-v1-DeleteGroupRequest)
    - [GetGroupRequest](#metaxisdata-v1-GetGroupRequest)
    - [Group](#metaxisdata-v1-Group)
    - [GroupMember](#metaxisdata-v1-GroupMember)
    - [ListGroupsRequest](#metaxisdata-v1-ListGroupsRequest)
    - [ListGroupsResponse](#metaxisdata-v1-ListGroupsResponse)
    - [UpdateGroupRequest](#metaxisdata-v1-UpdateGroupRequest)
  
    - [GroupMember.Role](#metaxisdata-v1-GroupMember-Role)
  
    - [GroupService](#metaxisdata-v1-GroupService)
  
- [v1/iam_service.proto](#v1_iam_service-proto)
    - [Binding](#metaxisdata-v1-Binding)
    - [CheckPermissionsRequest](#metaxisdata-v1-CheckPermissionsRequest)
    - [CheckPermissionsResponse](#metaxisdata-v1-CheckPermissionsResponse)
    - [CreateIamGrantRequest](#metaxisdata-v1-CreateIamGrantRequest)
    - [DeleteIamGrantRequest](#metaxisdata-v1-DeleteIamGrantRequest)
    - [GetWorkspaceIamPolicyRequest](#metaxisdata-v1-GetWorkspaceIamPolicyRequest)
    - [IamGrant](#metaxisdata-v1-IamGrant)
    - [IamPolicy](#metaxisdata-v1-IamPolicy)
    - [IamPolicyView](#metaxisdata-v1-IamPolicyView)
    - [ListIamGrantsRequest](#metaxisdata-v1-ListIamGrantsRequest)
    - [ListIamGrantsResponse](#metaxisdata-v1-ListIamGrantsResponse)
    - [SetWorkspaceIamPolicyRequest](#metaxisdata-v1-SetWorkspaceIamPolicyRequest)
  
    - [IamService](#metaxisdata-v1-IamService)
  
- [v1/identity_provider_service.proto](#v1_identity_provider_service-proto)
    - [CreateIdentityProviderRequest](#metaxisdata-v1-CreateIdentityProviderRequest)
    - [DeleteIdentityProviderRequest](#metaxisdata-v1-DeleteIdentityProviderRequest)
    - [FeishuIdentityProviderConfig](#metaxisdata-v1-FeishuIdentityProviderConfig)
    - [FeishuLinkPreviewStatus](#metaxisdata-v1-FeishuLinkPreviewStatus)
    - [GetFeishuLinkPreviewStatusRequest](#metaxisdata-v1-GetFeishuLinkPreviewStatusRequest)
    - [GetIdentityProviderRequest](#metaxisdata-v1-GetIdentityProviderRequest)
    - [IdentityProvider](#metaxisdata-v1-IdentityProvider)
    - [IdentityProviderConfig](#metaxisdata-v1-IdentityProviderConfig)
    - [ListIdentityProvidersRequest](#metaxisdata-v1-ListIdentityProvidersRequest)
    - [ListIdentityProvidersResponse](#metaxisdata-v1-ListIdentityProvidersResponse)
    - [OAuth2IdentityProviderConfig](#metaxisdata-v1-OAuth2IdentityProviderConfig)
    - [StartIdentityProviderTestRequest](#metaxisdata-v1-StartIdentityProviderTestRequest)
    - [UpdateIdentityProviderRequest](#metaxisdata-v1-UpdateIdentityProviderRequest)
  
    - [IdentityProviderType](#metaxisdata-v1-IdentityProviderType)
  
    - [IdentityProviderService](#metaxisdata-v1-IdentityProviderService)
  
- [v1/lineage_service.proto](#v1_lineage_service-proto)
    - [AnalysisScope](#metaxisdata-v1-AnalysisScope)
    - [AnalyzeSQLDiagnostic](#metaxisdata-v1-AnalyzeSQLDiagnostic)
    - [AnalyzeSQLRelation](#metaxisdata-v1-AnalyzeSQLRelation)
    - [AnalyzeSQLRequest](#metaxisdata-v1-AnalyzeSQLRequest)
    - [AnalyzeSQLResponse](#metaxisdata-v1-AnalyzeSQLResponse)
    - [AnalyzeSQLResult](#metaxisdata-v1-AnalyzeSQLResult)
    - [ExternalDatasetInfo](#metaxisdata-v1-ExternalDatasetInfo)
    - [GetLineageCountsRequest](#metaxisdata-v1-GetLineageCountsRequest)
    - [GetLineageCountsResponse](#metaxisdata-v1-GetLineageCountsResponse)
    - [GetLineageForContextRequest](#metaxisdata-v1-GetLineageForContextRequest)
    - [GetLineageForContextResponse](#metaxisdata-v1-GetLineageForContextResponse)
    - [GetLineageGraphRequest](#metaxisdata-v1-GetLineageGraphRequest)
    - [GetLineageGraphResponse](#metaxisdata-v1-GetLineageGraphResponse)
    - [GetLineageRequest](#metaxisdata-v1-GetLineageRequest)
    - [GetLineageResponse](#metaxisdata-v1-GetLineageResponse)
    - [LineageCount](#metaxisdata-v1-LineageCount)
    - [LineageNode](#metaxisdata-v1-LineageNode)
    - [LineageRelation](#metaxisdata-v1-LineageRelation)
    - [OpenLineageSourceInfo](#metaxisdata-v1-OpenLineageSourceInfo)
    - [Transformation](#metaxisdata-v1-Transformation)
  
    - [DiagnosticCategory](#metaxisdata-v1-DiagnosticCategory)
    - [LineageType](#metaxisdata-v1-LineageType)
    - [RelationType](#metaxisdata-v1-RelationType)
  
    - [LineageService](#metaxisdata-v1-LineageService)
  
- [v1/notification_service.proto](#v1_notification_service-proto)
    - [BatchMarkNotificationsReadRequest](#metaxisdata-v1-BatchMarkNotificationsReadRequest)
    - [CreateNotificationChannelRequest](#metaxisdata-v1-CreateNotificationChannelRequest)
    - [CreateNotificationRouteRequest](#metaxisdata-v1-CreateNotificationRouteRequest)
    - [DataQualityDetail](#metaxisdata-v1-DataQualityDetail)
    - [DeleteNotificationChannelRequest](#metaxisdata-v1-DeleteNotificationChannelRequest)
    - [DeleteNotificationRequest](#metaxisdata-v1-DeleteNotificationRequest)
    - [DeleteNotificationRouteRequest](#metaxisdata-v1-DeleteNotificationRouteRequest)
    - [DingTalkChannelConfig](#metaxisdata-v1-DingTalkChannelConfig)
    - [EmailChannelConfig](#metaxisdata-v1-EmailChannelConfig)
    - [FeishuChannelConfig](#metaxisdata-v1-FeishuChannelConfig)
    - [GetNotificationChannelRequest](#metaxisdata-v1-GetNotificationChannelRequest)
    - [GetNotificationRouteRequest](#metaxisdata-v1-GetNotificationRouteRequest)
    - [GetUnreadNotificationCountRequest](#metaxisdata-v1-GetUnreadNotificationCountRequest)
    - [GetUnreadNotificationCountResponse](#metaxisdata-v1-GetUnreadNotificationCountResponse)
    - [KeepAlive](#metaxisdata-v1-KeepAlive)
    - [ListNotificationChannelsRequest](#metaxisdata-v1-ListNotificationChannelsRequest)
    - [ListNotificationChannelsResponse](#metaxisdata-v1-ListNotificationChannelsResponse)
    - [ListNotificationDeliveriesRequest](#metaxisdata-v1-ListNotificationDeliveriesRequest)
    - [ListNotificationDeliveriesResponse](#metaxisdata-v1-ListNotificationDeliveriesResponse)
    - [ListNotificationRoutesRequest](#metaxisdata-v1-ListNotificationRoutesRequest)
    - [ListNotificationRoutesResponse](#metaxisdata-v1-ListNotificationRoutesResponse)
    - [ListNotificationsRequest](#metaxisdata-v1-ListNotificationsRequest)
    - [ListNotificationsResponse](#metaxisdata-v1-ListNotificationsResponse)
    - [MarkAllNotificationsReadRequest](#metaxisdata-v1-MarkAllNotificationsReadRequest)
    - [MarkNotificationsSeenRequest](#metaxisdata-v1-MarkNotificationsSeenRequest)
    - [Notification](#metaxisdata-v1-Notification)
    - [NotificationChannel](#metaxisdata-v1-NotificationChannel)
    - [NotificationChannelConfig](#metaxisdata-v1-NotificationChannelConfig)
    - [NotificationChannelSecret](#metaxisdata-v1-NotificationChannelSecret)
    - [NotificationDelivery](#metaxisdata-v1-NotificationDelivery)
    - [NotificationEvent](#metaxisdata-v1-NotificationEvent)
    - [NotificationRoute](#metaxisdata-v1-NotificationRoute)
    - [NotificationRouteMatch](#metaxisdata-v1-NotificationRouteMatch)
    - [OpenLineageDetail](#metaxisdata-v1-OpenLineageDetail)
    - [QualityAgentActionApprovalDetail](#metaxisdata-v1-QualityAgentActionApprovalDetail)
    - [QualityAgentAskDetail](#metaxisdata-v1-QualityAgentAskDetail)
    - [QualityAgentGroupBindingDetail](#metaxisdata-v1-QualityAgentGroupBindingDetail)
    - [QualityAgentOwnershipDetail](#metaxisdata-v1-QualityAgentOwnershipDetail)
    - [ReportDetail](#metaxisdata-v1-ReportDetail)
    - [RetryNotificationDeliveryRequest](#metaxisdata-v1-RetryNotificationDeliveryRequest)
    - [SchemaSyncDetail](#metaxisdata-v1-SchemaSyncDetail)
    - [SubscribeNotificationsRequest](#metaxisdata-v1-SubscribeNotificationsRequest)
    - [SubscribeNotificationsResponse](#metaxisdata-v1-SubscribeNotificationsResponse)
    - [SyncDatabaseResult](#metaxisdata-v1-SyncDatabaseResult)
    - [TestNotificationChannelRequest](#metaxisdata-v1-TestNotificationChannelRequest)
    - [TestNotificationChannelResponse](#metaxisdata-v1-TestNotificationChannelResponse)
    - [UpdateNotificationChannelRequest](#metaxisdata-v1-UpdateNotificationChannelRequest)
    - [UpdateNotificationRouteRequest](#metaxisdata-v1-UpdateNotificationRouteRequest)
    - [WeComChannelConfig](#metaxisdata-v1-WeComChannelConfig)
    - [WebhookChannelConfig](#metaxisdata-v1-WebhookChannelConfig)
  
    - [DataQualityNotificationKind](#metaxisdata-v1-DataQualityNotificationKind)
    - [NotificationChannelKind](#metaxisdata-v1-NotificationChannelKind)
    - [NotificationDeliveryState](#metaxisdata-v1-NotificationDeliveryState)
    - [NotificationSeverity](#metaxisdata-v1-NotificationSeverity)
    - [NotificationType](#metaxisdata-v1-NotificationType)
    - [OpenLineageFailureKind](#metaxisdata-v1-OpenLineageFailureKind)
    - [ReportNotificationKind](#metaxisdata-v1-ReportNotificationKind)
    - [SyncDatabaseState](#metaxisdata-v1-SyncDatabaseState)
    - [SyncTrigger](#metaxisdata-v1-SyncTrigger)
  
    - [NotificationService](#metaxisdata-v1-NotificationService)
  
- [v1/oauth_service.proto](#v1_oauth_service-proto)
    - [ApproveOAuthAuthorizationRequestRequest](#metaxisdata-v1-ApproveOAuthAuthorizationRequestRequest)
    - [GetOAuthAuthorizationRequestRequest](#metaxisdata-v1-GetOAuthAuthorizationRequestRequest)
    - [OAuthAuthorizationRequest](#metaxisdata-v1-OAuthAuthorizationRequest)
  
    - [OAuthService](#metaxisdata-v1-OAuthService)
  
- [v1/openlineage_service.proto](#v1_openlineage_service-proto)
    - [APIKey](#metaxisdata-v1-APIKey)
    - [CreateAPIKeyRequest](#metaxisdata-v1-CreateAPIKeyRequest)
    - [CreateAPIKeyResponse](#metaxisdata-v1-CreateAPIKeyResponse)
    - [CreateNamespaceMappingRequest](#metaxisdata-v1-CreateNamespaceMappingRequest)
    - [DeleteNamespaceMappingRequest](#metaxisdata-v1-DeleteNamespaceMappingRequest)
    - [GetOpenLineageDatasetRequest](#metaxisdata-v1-GetOpenLineageDatasetRequest)
    - [GetOpenLineageRunRequest](#metaxisdata-v1-GetOpenLineageRunRequest)
    - [GetOpenLineageTaskRequest](#metaxisdata-v1-GetOpenLineageTaskRequest)
    - [ListAPIKeysRequest](#metaxisdata-v1-ListAPIKeysRequest)
    - [ListAPIKeysResponse](#metaxisdata-v1-ListAPIKeysResponse)
    - [ListNamespaceMappingsRequest](#metaxisdata-v1-ListNamespaceMappingsRequest)
    - [ListNamespaceMappingsResponse](#metaxisdata-v1-ListNamespaceMappingsResponse)
    - [ListOpenLineageDatasetsRequest](#metaxisdata-v1-ListOpenLineageDatasetsRequest)
    - [ListOpenLineageDatasetsResponse](#metaxisdata-v1-ListOpenLineageDatasetsResponse)
    - [ListOpenLineageFilterOptionsRequest](#metaxisdata-v1-ListOpenLineageFilterOptionsRequest)
    - [ListOpenLineageFilterOptionsResponse](#metaxisdata-v1-ListOpenLineageFilterOptionsResponse)
    - [ListOpenLineageRunsRequest](#metaxisdata-v1-ListOpenLineageRunsRequest)
    - [ListOpenLineageRunsResponse](#metaxisdata-v1-ListOpenLineageRunsResponse)
    - [ListOpenLineageTasksRequest](#metaxisdata-v1-ListOpenLineageTasksRequest)
    - [ListOpenLineageTasksResponse](#metaxisdata-v1-ListOpenLineageTasksResponse)
    - [NamespaceMapping](#metaxisdata-v1-NamespaceMapping)
    - [OpenLineageDatasetDetailResource](#metaxisdata-v1-OpenLineageDatasetDetailResource)
    - [OpenLineageDatasetField](#metaxisdata-v1-OpenLineageDatasetField)
    - [OpenLineageDatasetJobResource](#metaxisdata-v1-OpenLineageDatasetJobResource)
    - [OpenLineageDatasetResource](#metaxisdata-v1-OpenLineageDatasetResource)
    - [OpenLineageDatasetRunResource](#metaxisdata-v1-OpenLineageDatasetRunResource)
    - [OpenLineageFilterOption](#metaxisdata-v1-OpenLineageFilterOption)
    - [OpenLineageRun](#metaxisdata-v1-OpenLineageRun)
    - [OpenLineageRunDataset](#metaxisdata-v1-OpenLineageRunDataset)
    - [OpenLineageTask](#metaxisdata-v1-OpenLineageTask)
    - [OpenLineageTaskDataset](#metaxisdata-v1-OpenLineageTaskDataset)
    - [RevokeAPIKeyRequest](#metaxisdata-v1-RevokeAPIKeyRequest)
    - [UpdateNamespaceMappingRequest](#metaxisdata-v1-UpdateNamespaceMappingRequest)
  
    - [OpenLineageDatasetScope](#metaxisdata-v1-OpenLineageDatasetScope)
  
    - [OpenLineageService](#metaxisdata-v1-OpenLineageService)
  
- [v1/quality_agent_im_service.proto](#v1_quality_agent_im_service-proto)
    - [ApproveQualityAgentActionApprovalRequest](#metaxisdata-v1-ApproveQualityAgentActionApprovalRequest)
    - [DenyQualityAgentActionApprovalRequest](#metaxisdata-v1-DenyQualityAgentActionApprovalRequest)
    - [GetQualityAgentActionApprovalRequest](#metaxisdata-v1-GetQualityAgentActionApprovalRequest)
    - [GetQualityAgentConversationRequest](#metaxisdata-v1-GetQualityAgentConversationRequest)
    - [ListQualityAgentActionApprovalsRequest](#metaxisdata-v1-ListQualityAgentActionApprovalsRequest)
    - [ListQualityAgentActionApprovalsResponse](#metaxisdata-v1-ListQualityAgentActionApprovalsResponse)
    - [ListQualityAgentConversationsRequest](#metaxisdata-v1-ListQualityAgentConversationsRequest)
    - [ListQualityAgentConversationsResponse](#metaxisdata-v1-ListQualityAgentConversationsResponse)
    - [ListQualityAgentRoomMessagesRequest](#metaxisdata-v1-ListQualityAgentRoomMessagesRequest)
    - [ListQualityAgentRoomMessagesResponse](#metaxisdata-v1-ListQualityAgentRoomMessagesResponse)
    - [QualityAgentActionApproval](#metaxisdata-v1-QualityAgentActionApproval)
    - [QualityAgentActionExecutionResult](#metaxisdata-v1-QualityAgentActionExecutionResult)
    - [QualityAgentActionPlan](#metaxisdata-v1-QualityAgentActionPlan)
    - [QualityAgentConversation](#metaxisdata-v1-QualityAgentConversation)
    - [QualityAgentPlannedDraft](#metaxisdata-v1-QualityAgentPlannedDraft)
    - [QualityAgentRoomMessage](#metaxisdata-v1-QualityAgentRoomMessage)
    - [ShareQualityAgentReportRequest](#metaxisdata-v1-ShareQualityAgentReportRequest)
    - [ShareQualityAgentReportResponse](#metaxisdata-v1-ShareQualityAgentReportResponse)
  
    - [QualityAgentActionApprovalStatus](#metaxisdata-v1-QualityAgentActionApprovalStatus)
    - [QualityAgentActionKind](#metaxisdata-v1-QualityAgentActionKind)
    - [QualityAgentConversationKind](#metaxisdata-v1-QualityAgentConversationKind)
    - [QualityAgentRoomSenderKind](#metaxisdata-v1-QualityAgentRoomSenderKind)
  
    - [QualityAgentImService](#metaxisdata-v1-QualityAgentImService)
  
- [v1/role_service.proto](#v1_role_service-proto)
    - [CreateRoleRequest](#metaxisdata-v1-CreateRoleRequest)
    - [DeleteRoleRequest](#metaxisdata-v1-DeleteRoleRequest)
    - [GetRoleRequest](#metaxisdata-v1-GetRoleRequest)
    - [ListRolesRequest](#metaxisdata-v1-ListRolesRequest)
    - [ListRolesResponse](#metaxisdata-v1-ListRolesResponse)
    - [Role](#metaxisdata-v1-Role)
    - [UpdateRoleRequest](#metaxisdata-v1-UpdateRoleRequest)
  
    - [RoleService](#metaxisdata-v1-RoleService)
  
- [Scalar Value Types](#scalar-value-types)



<a name="v1_annotation-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/annotation.proto


 

 


<a name="v1_annotation-proto-extensions"></a>

### File-level Extensions
| Extension | Type | Base | Number | Description |
| --------- | ---- | ---- | ------ | ----------- |
| allow_without_credential | bool | .google.protobuf.MethodOptions | 100000 |  |
| audit | bool | .google.protobuf.MethodOptions | 100003 |  |
| permission | string | .google.protobuf.MethodOptions | 100001 |  |

 

 



<a name="v1_agent_channel_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/agent_channel_service.proto



<a name="metaxisdata-v1-ApproveQualityAgentGroupBindingRequest"></a>

### ApproveQualityAgentGroupBindingRequest
ApproveQualityAgentGroupBindingRequest approves or resumes a group binding.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent}/groupBindings/{group_binding} |






<a name="metaxisdata-v1-BindQualityAgentChannelRequest"></a>

### BindQualityAgentChannelRequest
BindQualityAgentChannelRequest binds one channel to one agent.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentChannels/{channel} |
| agent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent} |






<a name="metaxisdata-v1-CreateQualityAgentChannelRequest"></a>

### CreateQualityAgentChannelRequest
CreateQualityAgentChannelRequest creates one channel.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| channel | [QualityAgentChannel](#metaxisdata-v1-QualityAgentChannel) |  |  |
| app_secret | [string](#string) |  | The app secret is write-only and required on create. |






<a name="metaxisdata-v1-DeleteQualityAgentChannelRequest"></a>

### DeleteQualityAgentChannelRequest
DeleteQualityAgentChannelRequest deletes one channel.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentChannels/{channel} |






<a name="metaxisdata-v1-GetQualityAgentChannelRequest"></a>

### GetQualityAgentChannelRequest
GetQualityAgentChannelRequest reads one channel.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentChannels/{channel} |






<a name="metaxisdata-v1-GetQualityAgentGroupBindingRequest"></a>

### GetQualityAgentGroupBindingRequest
GetQualityAgentGroupBindingRequest reads one group binding.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent}/groupBindings/{group_binding} |






<a name="metaxisdata-v1-ListQualityAgentChannelsRequest"></a>

### ListQualityAgentChannelsRequest
ListQualityAgentChannelsRequest lists the workspace&#39;s channels.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |






<a name="metaxisdata-v1-ListQualityAgentChannelsResponse"></a>

### ListQualityAgentChannelsResponse
ListQualityAgentChannelsResponse is the channel list.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_agent_channels | [QualityAgentChannel](#metaxisdata-v1-QualityAgentChannel) | repeated |  |






<a name="metaxisdata-v1-ListQualityAgentGroupBindingsRequest"></a>

### ListQualityAgentGroupBindingsRequest
ListQualityAgentGroupBindingsRequest lists one agent&#39;s group bindings.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent} |
| channel | [string](#string) |  | Optional channel resource name filter: workspaces/{workspace}/qualityAgentChannels/{channel}. |
| include_inactive | [bool](#bool) |  | Include revoked bindings (history). Default false returns pending, active and suspended bindings only. |






<a name="metaxisdata-v1-ListQualityAgentGroupBindingsResponse"></a>

### ListQualityAgentGroupBindingsResponse
ListQualityAgentGroupBindingsResponse is the group binding list.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_agent_group_bindings | [QualityAgentGroupBinding](#metaxisdata-v1-QualityAgentGroupBinding) | repeated |  |






<a name="metaxisdata-v1-QualityAgentChannel"></a>

### QualityAgentChannel
QualityAgentChannel is one external application configured for the workspace.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentChannels/{channel} |
| provider | [QualityAgentChannelProvider](#metaxisdata-v1-QualityAgentChannelProvider) |  |  |
| display_name | [string](#string) |  |  |
| app_id | [string](#string) |  | The Feishu self-built application&#39;s App ID. |
| has_app_secret | [bool](#bool) |  | Whether an encrypted app secret is stored. The secret itself is never returned by any RPC. |
| bot_open_id | [string](#string) |  | Discovered by TestQualityAgentChannel from Feishu. |
| bot_name | [string](#string) |  |  |
| tenant_key | [string](#string) |  |  |
| status | [QualityAgentChannelStatus](#metaxisdata-v1-QualityAgentChannelStatus) |  |  |
| agent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent}. Empty when unbound. |
| bound_by | [string](#string) |  | Format: users/{user}. Empty when unbound. |
| bound_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| last_event_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| update_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| last_error | [string](#string) |  | The last credential or connection failure recorded for this channel. |
| caller_linked | [bool](#bool) |  | Whether an active external account of the calling user with recognition enabled is recognized on this channel. A user recognized through a stable account key is recognized on every channel of the same issuer. |
| caller_display_name | [string](#string) |  | The calling user&#39;s display name when caller_linked is true. |






<a name="metaxisdata-v1-QualityAgentGroupBinding"></a>

### QualityAgentGroupBinding
QualityAgentGroupBinding is one external group chat bound to a quality-agent
conversation. It carries the room&#39;s access policy and lifecycle.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent}/groupBindings/{group_binding} |
| agent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent} |
| channel | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentChannels/{channel} |
| channel_display_name | [string](#string) |  |  |
| chat_id | [string](#string) |  | The external group chat this binding governs. |
| chat_title | [string](#string) |  |  |
| chat_mode | [string](#string) |  |  |
| chat_type | [string](#string) |  |  |
| status | [QualityAgentConversationBindingStatus](#metaxisdata-v1-QualityAgentConversationBindingStatus) |  |  |
| policy | [QualityAgentConversationPolicy](#metaxisdata-v1-QualityAgentConversationPolicy) |  |  |
| wake_policy | [QualityAgentConversationWakePolicy](#metaxisdata-v1-QualityAgentConversationWakePolicy) |  |  |
| storage_policy | [QualityAgentConversationStoragePolicy](#metaxisdata-v1-QualityAgentConversationStoragePolicy) |  |  |
| allow_guests | [bool](#bool) |  |  |
| added_by_external_id | [string](#string) |  | The Feishu open_id that added the bot; empty when unknown. |
| approved_by | [string](#string) |  | Format: users/{user}. Empty for a pending or auto-approved binding. |
| approved_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| expires_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| last_event_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| update_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="metaxisdata-v1-RevokeQualityAgentGroupBindingRequest"></a>

### RevokeQualityAgentGroupBindingRequest
RevokeQualityAgentGroupBindingRequest revokes one group binding.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent}/groupBindings/{group_binding} |






<a name="metaxisdata-v1-SuspendQualityAgentGroupBindingRequest"></a>

### SuspendQualityAgentGroupBindingRequest
SuspendQualityAgentGroupBindingRequest suspends one group binding.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent}/groupBindings/{group_binding} |






<a name="metaxisdata-v1-TestQualityAgentChannelRequest"></a>

### TestQualityAgentChannelRequest
TestQualityAgentChannelRequest tests one channel&#39;s credentials.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentChannels/{channel} |






<a name="metaxisdata-v1-UnbindQualityAgentChannelRequest"></a>

### UnbindQualityAgentChannelRequest
UnbindQualityAgentChannelRequest unbinds one channel.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentChannels/{channel} |






<a name="metaxisdata-v1-UpdateQualityAgentChannelRequest"></a>

### UpdateQualityAgentChannelRequest
UpdateQualityAgentChannelRequest updates a channel.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| channel | [QualityAgentChannel](#metaxisdata-v1-QualityAgentChannel) |  |  |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | Paths of QualityAgentChannel fields to update, plus &#34;app_secret&#34; to replace the stored credential. |
| app_secret | [string](#string) |  | Write-only app secret. Required when update_mask contains &#34;app_secret&#34;. |






<a name="metaxisdata-v1-UpdateQualityAgentGroupBindingRequest"></a>

### UpdateQualityAgentGroupBindingRequest
UpdateQualityAgentGroupBindingRequest updates a group binding&#39;s policy.
Updatable paths: &#34;policy&#34;, &#34;wake_policy&#34;, &#34;storage_policy&#34;, &#34;allow_guests&#34;.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_binding | [QualityAgentGroupBinding](#metaxisdata-v1-QualityAgentGroupBinding) |  |  |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  |  |





 


<a name="metaxisdata-v1-QualityAgentChannelProvider"></a>

### QualityAgentChannelProvider
QualityAgentChannelProvider is the external platform a channel connects to.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_CHANNEL_PROVIDER_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_CHANNEL_PROVIDER_FEISHU | 1 |  |



<a name="metaxisdata-v1-QualityAgentChannelStatus"></a>

### QualityAgentChannelStatus
QualityAgentChannelStatus is whether the server opens the channel&#39;s long
connection and processes its events.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_CHANNEL_STATUS_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_CHANNEL_STATUS_DISABLED | 1 |  |
| QUALITY_AGENT_CHANNEL_STATUS_ENABLED | 2 |  |



<a name="metaxisdata-v1-QualityAgentConversationBindingChatType"></a>

### QualityAgentConversationBindingChatType
QualityAgentConversationBindingChatType is the external chat kind.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_CONVERSATION_BINDING_CHAT_TYPE_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_CONVERSATION_BINDING_CHAT_TYPE_P2P | 1 |  |
| QUALITY_AGENT_CONVERSATION_BINDING_CHAT_TYPE_GROUP | 2 |  |



<a name="metaxisdata-v1-QualityAgentConversationBindingStatus"></a>

### QualityAgentConversationBindingStatus
QualityAgentConversationBindingStatus is the lifecycle of an external chat
bound to a quality-agent conversation. PENDING and SUSPENDED process no
messages; REVOKED bindings stay for the audit trail.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_CONVERSATION_BINDING_STATUS_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_CONVERSATION_BINDING_STATUS_PENDING | 1 |  |
| QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE | 2 |  |
| QUALITY_AGENT_CONVERSATION_BINDING_STATUS_SUSPENDED | 3 |  |
| QUALITY_AGENT_CONVERSATION_BINDING_STATUS_REVOKED | 4 |  |



<a name="metaxisdata-v1-QualityAgentConversationPolicy"></a>

### QualityAgentConversationPolicy
QualityAgentConversationPolicy is what participants of an external chat may
ask the agent to do.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_CONVERSATION_POLICY_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_CONVERSATION_POLICY_READ_ONLY | 1 |  |
| QUALITY_AGENT_CONVERSATION_POLICY_COLLABORATE | 2 |  |



<a name="metaxisdata-v1-QualityAgentConversationStoragePolicy"></a>

### QualityAgentConversationStoragePolicy
QualityAgentConversationStoragePolicy says whether every group message is
kept in room history or only the relevant ones.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_CONVERSATION_STORAGE_POLICY_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_CONVERSATION_STORAGE_POLICY_FULL_ROOM | 1 |  |
| QUALITY_AGENT_CONVERSATION_STORAGE_POLICY_RELEVANT_ONLY | 2 |  |



<a name="metaxisdata-v1-QualityAgentConversationWakePolicy"></a>

### QualityAgentConversationWakePolicy
QualityAgentConversationWakePolicy says which eligible group messages wake
the agent. Direct mentions and subscribed thread replies always wake it.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_CONVERSATION_WAKE_POLICY_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_CONVERSATION_WAKE_POLICY_ALL | 1 |  |
| QUALITY_AGENT_CONVERSATION_WAKE_POLICY_OWNER_ALL | 2 |  |
| QUALITY_AGENT_CONVERSATION_WAKE_POLICY_MENTION_ONLY | 3 |  |


 

 


<a name="metaxisdata-v1-AgentChannelService"></a>

### AgentChannelService
AgentChannelService connects quality agents to external chat platforms.

A channel is one workspace-level Feishu self-built application. Its app
secret is write-only: it is accepted on create/update, encrypted at rest, and
never returned. An agent binds at most one channel at a time in V1, and a
channel serves at most one agent.

Identity linking is self-service. A signed-in member asks for a one-time
code and sends &#34;link &lt;code&gt;&#34; to the agent bot in a Feishu direct message; the
inbound event binds that Feishu identity to the member. Only the agent&#39;s
owner can then use the bot&#39;s direct-message conversation.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| CreateQualityAgentChannel | [CreateQualityAgentChannelRequest](#metaxisdata-v1-CreateQualityAgentChannelRequest) | [QualityAgentChannel](#metaxisdata-v1-QualityAgentChannel) | Create a Feishu application channel. Administrator only. |
| ListQualityAgentChannels | [ListQualityAgentChannelsRequest](#metaxisdata-v1-ListQualityAgentChannelsRequest) | [ListQualityAgentChannelsResponse](#metaxisdata-v1-ListQualityAgentChannelsResponse) | List the workspace&#39;s agent channels. Any member with the agent read permission may list them; no secret is ever returned. |
| GetQualityAgentChannel | [GetQualityAgentChannelRequest](#metaxisdata-v1-GetQualityAgentChannelRequest) | [QualityAgentChannel](#metaxisdata-v1-QualityAgentChannel) | Read one agent channel. |
| UpdateQualityAgentChannel | [UpdateQualityAgentChannelRequest](#metaxisdata-v1-UpdateQualityAgentChannelRequest) | [QualityAgentChannel](#metaxisdata-v1-QualityAgentChannel) | Update a channel&#39;s display name, credentials or enabled state. Changing the app id or secret clears the discovered bot identity and must include a new secret. Administrator only. |
| DeleteQualityAgentChannel | [DeleteQualityAgentChannelRequest](#metaxisdata-v1-DeleteQualityAgentChannelRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Delete a channel and its bindings. Stored conversations stay for audit; the channel&#39;s queued outbound messages are removed with it. Administrator only. |
| TestQualityAgentChannel | [TestQualityAgentChannelRequest](#metaxisdata-v1-TestQualityAgentChannelRequest) | [QualityAgentChannel](#metaxisdata-v1-QualityAgentChannel) | Test the channel&#39;s credentials by reading the bot identity from Feishu and recording it on the channel. A failed test is recorded in last_error and returned as an error. Administrator only. |
| BindQualityAgentChannel | [BindQualityAgentChannelRequest](#metaxisdata-v1-BindQualityAgentChannelRequest) | [QualityAgentChannel](#metaxisdata-v1-QualityAgentChannel) | Bind a channel to an agent. The agent&#39;s owner or an administrator may bind; V1 allows one active channel per agent and one agent per channel. |
| UnbindQualityAgentChannel | [UnbindQualityAgentChannelRequest](#metaxisdata-v1-UnbindQualityAgentChannelRequest) | [QualityAgentChannel](#metaxisdata-v1-QualityAgentChannel) | Unbind the channel from its agent. Revokes the channel&#39;s conversation bindings and cancels pending outbound messages. The agent&#39;s owner or an administrator may unbind. |
| ListQualityAgentGroupBindings | [ListQualityAgentGroupBindingsRequest](#metaxisdata-v1-ListQualityAgentGroupBindingsRequest) | [ListQualityAgentGroupBindingsResponse](#metaxisdata-v1-ListQualityAgentGroupBindingsResponse) | List the group chats bound to one agent. The owner or an administrator may list; pending bindings never process messages. |
| GetQualityAgentGroupBinding | [GetQualityAgentGroupBindingRequest](#metaxisdata-v1-GetQualityAgentGroupBindingRequest) | [QualityAgentGroupBinding](#metaxisdata-v1-QualityAgentGroupBinding) | Read one group chat binding. The owner or an administrator may read. |
| ApproveQualityAgentGroupBinding | [ApproveQualityAgentGroupBindingRequest](#metaxisdata-v1-ApproveQualityAgentGroupBindingRequest) | [QualityAgentGroupBinding](#metaxisdata-v1-QualityAgentGroupBinding) | Approve a pending group binding, or resume a suspended one. The owner, or an administrator when the agent has no active owner, may approve. |
| UpdateQualityAgentGroupBinding | [UpdateQualityAgentGroupBindingRequest](#metaxisdata-v1-UpdateQualityAgentGroupBindingRequest) | [QualityAgentGroupBinding](#metaxisdata-v1-QualityAgentGroupBinding) | Update a group binding&#39;s access policy, wake policy, storage policy or guest allowance. The owner or an administrator may update. |
| SuspendQualityAgentGroupBinding | [SuspendQualityAgentGroupBindingRequest](#metaxisdata-v1-SuspendQualityAgentGroupBindingRequest) | [QualityAgentGroupBinding](#metaxisdata-v1-QualityAgentGroupBinding) | Suspend a group binding. Messages are no longer stored or processed and pending outbound messages are cancelled. The owner or an administrator may suspend. |
| RevokeQualityAgentGroupBinding | [RevokeQualityAgentGroupBindingRequest](#metaxisdata-v1-RevokeQualityAgentGroupBindingRequest) | [QualityAgentGroupBinding](#metaxisdata-v1-QualityAgentGroupBinding) | Revoke a group binding. The conversation is archived, pending outbound messages are cancelled and the binding can only be recreated by adding the bot again. The owner or an administrator may revoke. |

 



<a name="v1_common-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/common.proto


 


<a name="metaxisdata-v1-Engine"></a>

### Engine
Engine is the database engine of an instance. Only the engines the product
actually supports are kept: MySQL-compatible ones (MySQL, TiDB, MariaDB,
OceanBase, StarRocks, Doris), PostgreSQL, SQL Server, ClickHouse and Apache
Hive. The
other removed values keep their numbers reserved so they can never be
silently reused for something else.

| Name | Number | Description |
| ---- | ------ | ----------- |
| ENGINE_UNSPECIFIED | 0 |  |
| MSSQL | 1 |  |
| MYSQL | 2 |  |
| POSTGRES | 3 |  |
| TIDB | 6 |  |
| MARIADB | 13 |  |
| OCEANBASE | 14 |  |
| STARROCKS | 15 |  |
| DORIS | 16 |  |
| CLICKHOUSE | 17 |  |
| HIVE | 29 |  |



<a name="metaxisdata-v1-State"></a>

### State


| Name | Number | Description |
| ---- | ------ | ----------- |
| STATE_UNSPECIFIED | 0 |  |
| ACTIVE | 1 |  |
| DELETED | 2 |  |


 

 

 



<a name="v1_application_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/application_service.proto



<a name="metaxisdata-v1-Application"></a>

### Application
Application is one application whose statements are reported to the workspace.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The resource name. Format: applications/{application_id} |
| application_id | [string](#string) |  | The stable identifier, equal to the last segment of `name`. |
| display_name | [string](#string) |  | The display name. It is unique: it is how a person names the application. |
| description | [string](#string) |  |  |
| disabled | [bool](#bool) |  | A stopped application keeps every row it ever reported, and none of its keys report anything any more. |
| created_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| updated_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="metaxisdata-v1-ApplicationAPIKey"></a>

### ApplicationAPIKey
ApplicationAPIKey is one reporting credential. Only its masked form is ever returned
after creation.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The resource name. Format: applications/{application_id}/apiKeys/{api_key} |
| api_key_id | [string](#string) |  |  |
| masked_key | [string](#string) |  | The masked key, safe to display. |
| description | [string](#string) |  |  |
| created_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| last_used_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The last request this key was used for, and how many it has made. |
| request_count | [int64](#int64) |  | Per-key counters. They stand in for one audit row per request: the audit ledger is kept forever, so auditing machine traffic would grow it with request volume rather than with distinct statements. |
| statement_accepted_count | [int64](#int64) |  | Statements rather than reports: a report whose entry carried a script counts once per statement in it. |
| statement_rejected_count | [int64](#int64) |  |  |






<a name="metaxisdata-v1-ApplicationSQL"></a>

### ApplicationSQL
ApplicationSQL is one distinct statement an application reported, with every literal
already replaced by `?`.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| guid | [string](#string) |  | The globally unique metadata GUID. |
| application_sql_id | [string](#string) |  |  |
| instance_resource_id | [string](#string) |  |  |
| database_name | [string](#string) |  |  |
| schema_name | [string](#string) |  |  |
| engine | [Engine](#metaxisdata-v1-Engine) |  |  |
| sql_text | [string](#string) |  | The parameterized statement. This is the only form ever stored. |
| kind | [ApplicationSQLKind](#metaxisdata-v1-ApplicationSQLKind) |  |  |
| fingerprint | [string](#string) |  | The fingerprint that identifies the statement within its scope, and the version of the rules that produced it. |
| fingerprint_version | [int32](#int32) |  |  |
| execution_count | [int64](#int64) |  | How many times every application ran it, and when it was first and last seen. |
| first_seen_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| last_seen_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| observations | [ApplicationSQLObservation](#metaxisdata-v1-ApplicationSQLObservation) | repeated | The applications that reported it, with each one&#39;s own history. |






<a name="metaxisdata-v1-ApplicationSQLObservation"></a>

### ApplicationSQLObservation
ApplicationSQLObservation is one application&#39;s own history with one statement.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| application | [string](#string) |  |  |
| application_display_name | [string](#string) |  |  |
| execution_count | [int64](#int64) |  |  |
| first_seen_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| last_seen_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="metaxisdata-v1-CreateApplicationAPIKeyRequest"></a>

### CreateApplicationAPIKeyRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: applications/{application_id} |
| description | [string](#string) |  |  |






<a name="metaxisdata-v1-CreateApplicationAPIKeyResponse"></a>

### CreateApplicationAPIKeyResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| api_key | [string](#string) |  |  |
| key | [ApplicationAPIKey](#metaxisdata-v1-ApplicationAPIKey) |  |  |






<a name="metaxisdata-v1-CreateApplicationRequest"></a>

### CreateApplicationRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| application | [Application](#metaxisdata-v1-Application) |  |  |
| api_key_description | [string](#string) |  | The first API key&#39;s description, so the credential that a fresh application reports with can be told apart from the ones issued later. |






<a name="metaxisdata-v1-CreateApplicationResponse"></a>

### CreateApplicationResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| application | [Application](#metaxisdata-v1-Application) |  |  |
| api_key | [string](#string) |  | The plaintext API key. It is returned once and never stored in a recoverable form. |
| key | [ApplicationAPIKey](#metaxisdata-v1-ApplicationAPIKey) |  |  |






<a name="metaxisdata-v1-DeleteApplicationRequest"></a>

### DeleteApplicationRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: applications/{application_id} |






<a name="metaxisdata-v1-DeleteApplicationSQLRequest"></a>

### DeleteApplicationSQLRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| guid | [string](#string) |  | The globally unique metadata GUID of the statement. |






<a name="metaxisdata-v1-GetApplicationSQLRequest"></a>

### GetApplicationSQLRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| guid | [string](#string) |  | The globally unique metadata GUID of the statement. |






<a name="metaxisdata-v1-ListApplicationAPIKeysRequest"></a>

### ListApplicationAPIKeysRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: applications/{application_id} |
| page_size | [int32](#int32) |  | The maximum number of API keys to return. If unspecified, at most 50 are returned. The maximum value is 1000; values above 1000 are coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous ListApplicationAPIKeys call. Provide this to retrieve the subsequent page. |






<a name="metaxisdata-v1-ListApplicationAPIKeysResponse"></a>

### ListApplicationAPIKeysResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| keys | [ApplicationAPIKey](#metaxisdata-v1-ApplicationAPIKey) | repeated |  |
| next_page_token | [string](#string) |  | A token, which can be sent as page_token to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="metaxisdata-v1-ListApplicationSQLsRequest"></a>

### ListApplicationSQLsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: instances/{instance}/databases/{database} |
| page_size | [int32](#int32) |  |  |
| page_token | [string](#string) |  |  |
| application | [string](#string) |  | Only the statements this application has reported. |
| schema_name | [string](#string) |  |  |
| kind | [ApplicationSQLKind](#metaxisdata-v1-ApplicationSQLKind) |  |  |
| query | [string](#string) |  | Full-text search over the parameterized statements. |






<a name="metaxisdata-v1-ListApplicationSQLsResponse"></a>

### ListApplicationSQLsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| application_sqls | [ApplicationSQL](#metaxisdata-v1-ApplicationSQL) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListApplicationsRequest"></a>

### ListApplicationsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page_size | [int32](#int32) |  |  |
| page_token | [string](#string) |  |  |
| show_disabled | [bool](#bool) |  | Include stopped applications. The default lists only the ones a report may still come from. |






<a name="metaxisdata-v1-ListApplicationsResponse"></a>

### ListApplicationsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| applications | [Application](#metaxisdata-v1-Application) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-RevokeApplicationAPIKeyRequest"></a>

### RevokeApplicationAPIKeyRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: applications/{application_id}/apiKeys/{api_key_id} |






<a name="metaxisdata-v1-UpdateApplicationRequest"></a>

### UpdateApplicationRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| application | [Application](#metaxisdata-v1-Application) |  |  |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  |  |





 


<a name="metaxisdata-v1-ApplicationSQLKind"></a>

### ApplicationSQLKind
ApplicationSQLEngineKind is the read/write classification of a statement.

| Name | Number | Description |
| ---- | ------ | ----------- |
| APPLICATION_SQL_KIND_UNSPECIFIED | 0 |  |
| APPLICATION_SQL_KIND_UNKNOWN | 1 | Not analyzed yet: the runner writes the classification after it analyzes the statement. |
| APPLICATION_SQL_KIND_READ | 2 |  |
| APPLICATION_SQL_KIND_WRITE | 3 |  |


 

 


<a name="metaxisdata-v1-ApplicationService"></a>

### ApplicationService
ApplicationService manages the applications that report the SQL they run, and the
statements they have reported.

An application is deliberately not a metadata resource: it has no schema, no columns and
no lineage of its own. Creating one issues its first API key, which is the credential the
reporting endpoint authenticates; the key names the application, so a report cannot claim
to be another one.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| CreateApplication | [CreateApplicationRequest](#metaxisdata-v1-CreateApplicationRequest) | [CreateApplicationResponse](#metaxisdata-v1-CreateApplicationResponse) |  |
| ListApplications | [ListApplicationsRequest](#metaxisdata-v1-ListApplicationsRequest) | [ListApplicationsResponse](#metaxisdata-v1-ListApplicationsResponse) |  |
| UpdateApplication | [UpdateApplicationRequest](#metaxisdata-v1-UpdateApplicationRequest) | [Application](#metaxisdata-v1-Application) |  |
| DeleteApplication | [DeleteApplicationRequest](#metaxisdata-v1-DeleteApplicationRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) |  |
| CreateApplicationAPIKey | [CreateApplicationAPIKeyRequest](#metaxisdata-v1-CreateApplicationAPIKeyRequest) | [CreateApplicationAPIKeyResponse](#metaxisdata-v1-CreateApplicationAPIKeyResponse) |  |
| ListApplicationAPIKeys | [ListApplicationAPIKeysRequest](#metaxisdata-v1-ListApplicationAPIKeysRequest) | [ListApplicationAPIKeysResponse](#metaxisdata-v1-ListApplicationAPIKeysResponse) |  |
| RevokeApplicationAPIKey | [RevokeApplicationAPIKeyRequest](#metaxisdata-v1-RevokeApplicationAPIKeyRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) |  |
| ListApplicationSQLs | [ListApplicationSQLsRequest](#metaxisdata-v1-ListApplicationSQLsRequest) | [ListApplicationSQLsResponse](#metaxisdata-v1-ListApplicationSQLsResponse) | Lists reported statements. The parent scopes the result to one instance and database. |
| GetApplicationSQL | [GetApplicationSQLRequest](#metaxisdata-v1-GetApplicationSQLRequest) | [ApplicationSQL](#metaxisdata-v1-ApplicationSQL) | Reads one reported statement. It is addressed by GUID rather than by resource name because every entry point to a statement already holds a GUID: the lineage graph, the history page and GetMetadata. |
| DeleteApplicationSQL | [DeleteApplicationSQLRequest](#metaxisdata-v1-DeleteApplicationSQLRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) |  |

 



<a name="v1_audit_log_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/audit_log_service.proto



<a name="metaxisdata-v1-AuditLog"></a>

### AuditLog



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  |  |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| parent | [string](#string) |  |  |
| method | [string](#string) |  |  |
| resource | [string](#string) |  |  |
| user | [string](#string) |  |  |
| severity | [AuditLogSeverity](#metaxisdata-v1-AuditLogSeverity) |  |  |
| request | [google.protobuf.Struct](#google-protobuf-Struct) |  |  |
| response | [google.protobuf.Struct](#google-protobuf-Struct) |  |  |
| status | [AuditLogStatus](#metaxisdata-v1-AuditLogStatus) |  |  |
| latency_ms | [int64](#int64) |  |  |
| service_data | [google.protobuf.Struct](#google-protobuf-Struct) |  |  |
| request_metadata | [AuditRequestMetadata](#metaxisdata-v1-AuditRequestMetadata) |  |  |






<a name="metaxisdata-v1-AuditLogStatus"></a>

### AuditLogStatus



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| code | [int32](#int32) |  |  |
| message | [string](#string) |  |  |






<a name="metaxisdata-v1-AuditRequestMetadata"></a>

### AuditRequestMetadata



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| ip | [string](#string) |  |  |
| user_agent | [string](#string) |  |  |






<a name="metaxisdata-v1-ListAuditLogsRequest"></a>

### ListAuditLogsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  |  |
| page_size | [int32](#int32) |  |  |
| page_token | [string](#string) |  |  |
| filter | [string](#string) |  |  |






<a name="metaxisdata-v1-ListAuditLogsResponse"></a>

### ListAuditLogsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| audit_logs | [AuditLog](#metaxisdata-v1-AuditLog) | repeated |  |
| next_page_token | [string](#string) |  |  |





 


<a name="metaxisdata-v1-AuditLogSeverity"></a>

### AuditLogSeverity


| Name | Number | Description |
| ---- | ------ | ----------- |
| AUDIT_LOG_SEVERITY_UNSPECIFIED | 0 |  |
| INFO | 1 |  |
| WARNING | 2 |  |
| ERROR | 3 |  |


 

 


<a name="metaxisdata-v1-AuditLogService"></a>

### AuditLogService


| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| ListAuditLogs | [ListAuditLogsRequest](#metaxisdata-v1-ListAuditLogsRequest) | [ListAuditLogsResponse](#metaxisdata-v1-ListAuditLogsResponse) |  |

 



<a name="v1_external_account_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/external_account_service.proto



<a name="metaxisdata-v1-CreateLinkCodeRequest"></a>

### CreateLinkCodeRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: users/{user}. Must be the caller. |
| provider | [ExternalProvider](#metaxisdata-v1-ExternalProvider) |  | The provider whose agent bots may redeem the code. |






<a name="metaxisdata-v1-DeleteExternalAccountRequest"></a>

### DeleteExternalAccountRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: users/{user}/externalAccounts/{account} |






<a name="metaxisdata-v1-ExternalAccount"></a>

### ExternalAccount
ExternalAccount is one product user&#39;s external account. It exposes no issuer,
subject, open id or other platform identifier; those stay server-side.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: users/{user}/externalAccounts/{account} |
| provider | [ExternalProvider](#metaxisdata-v1-ExternalProvider) |  |  |
| idp | [string](#string) |  | The generic identity provider resource, `idps/{idp}`, when provider is EXTERNAL_PROVIDER_IDP. Empty for Feishu accounts. |
| display_name | [string](#string) |  | The display name snapshot for the account. Display text only; recognition never matches on a name. |
| status | [ExternalAccountStatus](#metaxisdata-v1-ExternalAccountStatus) |  |  |
| login_enabled | [bool](#bool) |  | Whether the account can sign in through OAuth. |
| recognition_enabled | [bool](#bool) |  | Whether agent channels may recognize the account. Only a Feishu account can enable recognition; setting it on a generic OAuth2 account is refused. |
| login_source | [ExternalLoginSource](#metaxisdata-v1-ExternalLoginSource) |  |  |
| recognition_source | [ExternalRecognitionSource](#metaxisdata-v1-ExternalRecognitionSource) |  |  |
| linked_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| login_linked_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| recognition_linked_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| recognized_channels | [ExternalAccountChannel](#metaxisdata-v1-ExternalAccountChannel) | repeated | The agent channels that currently recognize this account. Labels are for display; they carry no platform identifiers. |






<a name="metaxisdata-v1-ExternalAccountChannel"></a>

### ExternalAccountChannel
ExternalAccountChannel is one agent channel whose bot recognizes an external
account.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| channel | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentChannels/{channel} |
| channel_display_name | [string](#string) |  |  |
| bot_name | [string](#string) |  |  |
| agent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent}; empty when unbound. |
| agent_display_name | [string](#string) |  |  |






<a name="metaxisdata-v1-ExternalIdentityConflict"></a>

### ExternalIdentityConflict
ExternalIdentityConflict is one identity conflict for administrator
inspection. It carries no raw platform identifiers.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| kind | [ExternalIdentityConflictKind](#metaxisdata-v1-ExternalIdentityConflictKind) |  |  |
| channel | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentChannels/{channel} |
| principal | [string](#string) |  | Format: users/{user}; set when the conflict names one product user. |
| alias_kind | [string](#string) |  |  |
| reason | [string](#string) |  | A short machine-readable reason. |
| occurrences | [int32](#int32) |  |  |
| first_seen_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| last_seen_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="metaxisdata-v1-ExternalLinkCode"></a>

### ExternalLinkCode
ExternalLinkCode is a one-time code shown to the signed-in user. The code and
its command are credentials until they expire; the permanent audit ledger
redacts both.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| code | [string](#string) |  |  |
| link_command | [string](#string) |  |  |
| expires_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| provider | [ExternalProvider](#metaxisdata-v1-ExternalProvider) |  |  |






<a name="metaxisdata-v1-ListExternalAccountsRequest"></a>

### ListExternalAccountsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: users/{user}. |






<a name="metaxisdata-v1-ListExternalAccountsResponse"></a>

### ListExternalAccountsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| external_accounts | [ExternalAccount](#metaxisdata-v1-ExternalAccount) | repeated |  |
| linkable_providers | [ExternalProvider](#metaxisdata-v1-ExternalProvider) | repeated | Providers with at least one enabled channel bound to an agent, i.e. the providers a link code can currently be redeemed on. |






<a name="metaxisdata-v1-ListExternalIdentityConflictsRequest"></a>

### ListExternalIdentityConflictsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. |
| page_size | [int32](#int32) |  |  |
| page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListExternalIdentityConflictsResponse"></a>

### ListExternalIdentityConflictsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| conflicts | [ExternalIdentityConflict](#metaxisdata-v1-ExternalIdentityConflict) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-UpdateExternalAccountRequest"></a>

### UpdateExternalAccountRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| external_account | [ExternalAccount](#metaxisdata-v1-ExternalAccount) |  | The account to update. Its `name` identifies the row. |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | Updatable paths: &#34;login_enabled&#34;, &#34;recognition_enabled&#34;. |





 


<a name="metaxisdata-v1-ExternalAccountStatus"></a>

### ExternalAccountStatus
ExternalAccountStatus is whether the external account is active.

| Name | Number | Description |
| ---- | ------ | ----------- |
| EXTERNAL_ACCOUNT_STATUS_UNSPECIFIED | 0 |  |
| EXTERNAL_ACCOUNT_STATUS_ACTIVE | 1 |  |
| EXTERNAL_ACCOUNT_STATUS_REVOKED | 2 |  |



<a name="metaxisdata-v1-ExternalIdentityConflictKind"></a>

### ExternalIdentityConflictKind
ExternalIdentityConflictKind names what produced a stored conflict.

| Name | Number | Description |
| ---- | ------ | ----------- |
| EXTERNAL_IDENTITY_CONFLICT_KIND_UNSPECIFIED | 0 |  |
| EXTERNAL_IDENTITY_CONFLICT_KIND_ALIAS_ISSUER_MISMATCH | 1 | The alias belongs to an issuer that does not match the event or channel. |
| EXTERNAL_IDENTITY_CONFLICT_KIND_ALIAS_STABLE_MISMATCH | 2 | A channel alias and the stable account key resolved to different accounts. |
| EXTERNAL_IDENTITY_CONFLICT_KIND_PRINCIPAL_ALIAS_CONFLICT | 3 | A stable account would have received a second alias in a channel where the same principal already has another active alias. |



<a name="metaxisdata-v1-ExternalLoginSource"></a>

### ExternalLoginSource
ExternalLoginSource is how the sign-in capability was established.

| Name | Number | Description |
| ---- | ------ | ----------- |
| EXTERNAL_LOGIN_SOURCE_UNSPECIFIED | 0 |  |
| EXTERNAL_LOGIN_SOURCE_OAUTH_LOGIN | 1 |  |
| EXTERNAL_LOGIN_SOURCE_OAUTH_CLAIM | 2 |  |
| EXTERNAL_LOGIN_SOURCE_OAUTH_BIND | 3 |  |
| EXTERNAL_LOGIN_SOURCE_OAUTH_CONNECT | 4 |  |



<a name="metaxisdata-v1-ExternalProvider"></a>

### ExternalProvider
ExternalProvider is the external platform that issued an external account.

| Name | Number | Description |
| ---- | ------ | ----------- |
| EXTERNAL_PROVIDER_UNSPECIFIED | 0 |  |
| EXTERNAL_PROVIDER_FEISHU | 1 | A Feishu self-built application (tenant/developer scope). |
| EXTERNAL_PROVIDER_IDP | 2 | A configured generic OAuth2 identity provider. The account&#39;s idp names the provider resource. |



<a name="metaxisdata-v1-ExternalRecognitionSource"></a>

### ExternalRecognitionSource
ExternalRecognitionSource is how the Agent recognition capability was
established.

| Name | Number | Description |
| ---- | ------ | ----------- |
| EXTERNAL_RECOGNITION_SOURCE_UNSPECIFIED | 0 |  |
| EXTERNAL_RECOGNITION_SOURCE_OAUTH_LOGIN | 1 |  |
| EXTERNAL_RECOGNITION_SOURCE_OAUTH_CLAIM | 2 |  |
| EXTERNAL_RECOGNITION_SOURCE_OAUTH_BIND | 3 |  |
| EXTERNAL_RECOGNITION_SOURCE_OAUTH_CONNECT | 4 |  |
| EXTERNAL_RECOGNITION_SOURCE_LINK_CODE | 5 |  |


 

 


<a name="metaxisdata-v1-ExternalAccountService"></a>

### ExternalAccountService
ExternalAccountService manages the external identities a product user has
linked to their account.

An external account is one provider account within an issuer. It carries two
independent capabilities: sign-in (the account can authenticate the product
user through OAuth) and Agent recognition (an agent channel resolves events
from the account). Channel/app-scoped identifiers are stored separately and
never leave the server.

No method carries a permission annotation except the conflict read: the same
call serves a user managing their own account and an administrator acting for
another user, so each handler scopes its query and authorizes the widen itself
(metaxisdata.users.get or metaxisdata.users.update).

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| ListExternalAccounts | [ListExternalAccountsRequest](#metaxisdata-v1-ListExternalAccountsRequest) | [ListExternalAccountsResponse](#metaxisdata-v1-ListExternalAccountsResponse) | List a user&#39;s external accounts. The caller may read their own accounts; reading another user&#39;s requires metaxisdata.users.get or metaxisdata.users.update. The response also names the providers a link code can currently be redeemed on. |
| UpdateExternalAccount | [UpdateExternalAccountRequest](#metaxisdata-v1-UpdateExternalAccountRequest) | [ExternalAccount](#metaxisdata-v1-ExternalAccount) | Update one external account&#39;s login or recognition capability. Self-service or an administrator with metaxisdata.users.update. Disabling the last login method is refused. When both paths are named, they are applied in one transaction against the final state; a generic OAuth2 account cannot enable recognition. |
| DeleteExternalAccount | [DeleteExternalAccountRequest](#metaxisdata-v1-DeleteExternalAccountRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Delete one external account, removing its login and recognition capabilities and every identifier it owns. Self-service or an administrator with metaxisdata.users.update. Deleting the last login method is refused. |
| CreateLinkCode | [CreateLinkCodeRequest](#metaxisdata-v1-CreateLinkCodeRequest) | [ExternalLinkCode](#metaxisdata-v1-ExternalLinkCode) | Create a provider-level one-time link code for the caller. The caller sends &#34;link &lt;code&gt;&#34; to any agent bot of that provider in a direct message. Only the user may create a code for their own account. A link code establishes Agent recognition only; it never enables sign-in. |
| ListExternalIdentityConflicts | [ListExternalIdentityConflictsRequest](#metaxisdata-v1-ListExternalIdentityConflictsRequest) | [ListExternalIdentityConflictsResponse](#metaxisdata-v1-ListExternalIdentityConflictsResponse) | List identity conflicts found while resolving channel events. Administrator only. Conflicts carry no raw platform identifiers. |

 



<a name="v1_identity_types-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/identity_types.proto



<a name="metaxisdata-v1-FieldMapping"></a>

### FieldMapping
FieldMapping names the claims that carry each field of an identity provider
user info response.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| identifier | [string](#string) |  | The claim holding the identifier, normally the address. Required. |
| display_name | [string](#string) |  | The claim holding the display name. Optional; defaults to the identifier. |
| phone | [string](#string) |  | The claim holding the phone number. Optional. |
| subject | [string](#string) |  | The claim holding the provider-assigned, immutable subject. Required: a login is bound to it, never to the mutable address claim. |
| groups | [string](#string) |  | The claim holding group memberships. Optional. When set, each login syncs the account&#39;s group membership to the matching workspace groups. |






<a name="metaxisdata-v1-IdentityProviderUserInfo"></a>

### IdentityProviderUserInfo
IdentityProviderUserInfo is the identity a login resolved from the claims.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| identifier | [string](#string) |  | The identifier claim, normally the address. |
| subject | [string](#string) |  | The subject claim: the value the external account is bound to. |
| display_name | [string](#string) |  | The display name. |
| phone | [string](#string) |  | The phone number. |
| groups | [string](#string) | repeated | The group claims. |
| has_groups | [bool](#bool) |  | Whether the provider returned a group claim at all. Distinguishes &#34;no groups&#34; from &#34;groups not configured&#34;, so an empty list does not clear a membership. |





 


<a name="metaxisdata-v1-OAuth2AuthStyle"></a>

### OAuth2AuthStyle


| Name | Number | Description |
| ---- | ------ | ----------- |
| OAUTH2_AUTH_STYLE_UNSPECIFIED | 0 |  |
| IN_PARAMS | 1 | IN_PARAMS sends the &#34;client_id&#34; and &#34;client_secret&#34; in the POST body as application/x-www-form-urlencoded parameters. |
| IN_HEADER | 2 | IN_HEADER sends the client_id and client_secret using HTTP Basic Authorization, as described in the OAuth2 RFC 6749 section 2.3.1. |


 

 

 



<a name="v1_user_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/user_service.proto



<a name="metaxisdata-v1-BatchGetUsersRequest"></a>

### BatchGetUsersRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| names | [string](#string) | repeated | The user names to retrieve. Format: users/{user uid or user email} |






<a name="metaxisdata-v1-BatchGetUsersResponse"></a>

### BatchGetUsersResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| users | [User](#metaxisdata-v1-User) | repeated | The users from the specified request. |






<a name="metaxisdata-v1-CreateUserRequest"></a>

### CreateUserRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| user | [User](#metaxisdata-v1-User) |  | The user to create. |






<a name="metaxisdata-v1-DeleteUserRequest"></a>

### DeleteUserRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the user to delete. Format: users/{user} |






<a name="metaxisdata-v1-GetUserRequest"></a>

### GetUserRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the user to retrieve. Format: users/{user uid or user email} |






<a name="metaxisdata-v1-ListUsersRequest"></a>

### ListUsersRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page_size | [int32](#int32) |  | The maximum number of users to return. The service may return fewer than this value. If unspecified, at most 10 users will be returned. The maximum value is 1000; values above 1000 will be coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous `ListUsers` call. Provide this to retrieve the subsequent page.

When paginating, all other parameters provided to `ListUsers` must match the call that provided the page token. |
| show_deleted | [bool](#bool) |  | Show deleted users if specified. |
| filter | [string](#string) |  | Filter is used to filter users returned in the list. The syntax and semantics of CEL are documented at https://github.com/google/cel-spec

Supported filter: - name: the user name, support &#34;==&#34; and &#34;.matches()&#34; operator. - email: the user email, support &#34;==&#34; and &#34;.matches()&#34; operator. - user_type: the type, check UserType enum for values, support &#34;==&#34;, &#34;in [xx]&#34;, &#34;!(in [xx])&#34; operator. - state: check State enum for values, support &#34;==&#34; operator.

For example: name == &#34;ed&#34; name.matches(&#34;ed&#34;) email == &#34;ed@example.com&#34; email.matches(&#34;ed&#34;) user_type == &#34;END_USER&#34; user_type in [&#34;END_USER&#34;] !(user_type in [&#34;END_USER&#34;]) state == &#34;DELETED&#34; You can combine filter conditions like: name.matches(&#34;ed&#34;) &amp;&amp; state == &#34;ACTIVE&#34; (name == &#34;ed&#34; || email == &#34;ed@example.com&#34;) &amp;&amp; user_type == &#34;END_USER&#34; |






<a name="metaxisdata-v1-ListUsersResponse"></a>

### ListUsersResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| users | [User](#metaxisdata-v1-User) | repeated | The users from the specified request. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="metaxisdata-v1-UndeleteUserRequest"></a>

### UndeleteUserRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the deleted user. Format: users/{user} |






<a name="metaxisdata-v1-UpdateUserRequest"></a>

### UpdateUserRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| user | [User](#metaxisdata-v1-User) |  | The user to update.

The user&#39;s `name` field is used to identify the user to update. Format: users/{user} |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The list of fields to update. |
| current_password | [string](#string) |  | The user&#39;s current password. Required when a user changes their own password; an admin changing another user&#39;s password does not need it. |
| allow_missing | [bool](#bool) |  | If set to true, and the user is not found, a new user will be created from the fields named by `update_mask`; fields absent from the mask are ignored. `user_type` is a maskable path because it selects the kind of principal to create. |






<a name="metaxisdata-v1-User"></a>

### User



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the user. Format: users/{user}. {user} is a system-generated unique ID. |
| state | [State](#metaxisdata-v1-State) |  |  |
| email | [string](#string) |  | The user&#39;s email address. It identifies the member to the outside world, so only a caller with metaxisdata.users.update may set it, on their own account or on someone else&#39;s. |
| title | [string](#string) |  |  |
| user_type | [UserType](#metaxisdata-v1-UserType) |  |  |
| password | [string](#string) |  |  |
| service_key | [string](#string) |  |  |
| phone | [string](#string) |  | Should be a valid E.164 compliant phone number. Could be empty. |
| profile | [UserProfile](#metaxisdata-v1-UserProfile) |  |  |
| groups | [string](#string) | repeated | The groups for the user. Format: groups/{email} |
| permissions | [string](#string) | repeated | The effective workspace permissions of the caller, as a list of `metaxisdata.&lt;resource&gt;.&lt;verb&gt;` strings. Populated by GetCurrentUser only, so the frontend can gate navigation and actions without probing each RPC. It holds only what the workspace policy grants: a permission that comes from a scoped grant or an agent ownership derivation is not here. |
| scoped_permissions | [string](#string) | repeated | The permissions the caller holds on some scope through a scoped grant or an agent ownership derivation, which the workspace policy does not grant. Only permissions a scope can satisfy are listed; a workspace-checked permission never appears here even if a stored role names it. Populated by GetCurrentUser only. Navigation may combine it with `permissions`, but it is not evidence that an action is allowed somewhere: a resource action asks CheckPermissions or reads the resource&#39;s viewer_permissions instead. |
| language | [string](#string) |  | The BCP-47 tag of the language the user reads the UI in, so server-side prose — the Explain SQL answer — is written in the language the user selected. The SPA records it when the user switches language; empty means never chosen, and server-side prose then falls back to en-US. |
| email_generated | [bool](#bool) |  | Whether the address is a non-deliverable placeholder generated for an OAuth account that did not return a usable email claim. The user may replace it with a real address; placeholder addresses are skipped by outbound email. |
| password_set | [bool](#bool) |  | Whether the account has a usable password. FALSE for an OAuth-created account that has not set its first password yet: its password may then be set without presenting the current one, and the last-login guard does not count a password as a remaining sign-in method. |






<a name="metaxisdata-v1-UserProfile"></a>

### UserProfile



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| last_login_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| last_change_password_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |





 


<a name="metaxisdata-v1-UserType"></a>

### UserType


| Name | Number | Description |
| ---- | ------ | ----------- |
| USER_TYPE_UNSPECIFIED | 0 |  |
| END_USER | 1 | The human user. Matches store PrincipalType.END_USER and the principal table&#39;s type check. |
| SERVICE_ACCOUNT | 2 |  |
| SYSTEM_BOT | 3 |  |


 

 


<a name="metaxisdata-v1-UserService"></a>

### UserService


| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetUser | [GetUserRequest](#metaxisdata-v1-GetUserRequest) | [User](#metaxisdata-v1-User) | Get the user. Requires metaxisdata.users.get. |
| BatchGetUsers | [BatchGetUsersRequest](#metaxisdata-v1-BatchGetUsersRequest) | [BatchGetUsersResponse](#metaxisdata-v1-BatchGetUsersResponse) | Get the users in batch. Requires metaxisdata.users.get. |
| GetCurrentUser | [.google.protobuf.Empty](#google-protobuf-Empty) | [User](#metaxisdata-v1-User) | Get the current authenticated user. Permissions required: None |
| ListUsers | [ListUsersRequest](#metaxisdata-v1-ListUsersRequest) | [ListUsersResponse](#metaxisdata-v1-ListUsersResponse) | List all users. Requires metaxisdata.users.list. |
| CreateUser | [CreateUserRequest](#metaxisdata-v1-CreateUserRequest) | [User](#metaxisdata-v1-User) | Create a user. |
| UpdateUser | [UpdateUserRequest](#metaxisdata-v1-UpdateUserRequest) | [User](#metaxisdata-v1-User) | Only the user itself and the user with permission on the workspace can update the user. Changing an email address requires metaxisdata.users.update even for the caller&#39;s own account: the address is the identity a member is recognized by outside the workspace (and by single sign-on), so it is an administrative field, not a profile setting. |
| DeleteUser | [DeleteUserRequest](#metaxisdata-v1-DeleteUserRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Only the user with permission on the workspace can delete the user. The last remaining workspace admin cannot be deleted. |
| UndeleteUser | [UndeleteUserRequest](#metaxisdata-v1-UndeleteUserRequest) | [User](#metaxisdata-v1-User) | Only the user with permission on the workspace can undelete the user. |

 



<a name="v1_auth_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/auth_service.proto



<a name="metaxisdata-v1-ApproveDeviceLoginRequest"></a>

### ApproveDeviceLoginRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: deviceLogins/{user_code} |
| approve | [bool](#bool) |  |  |






<a name="metaxisdata-v1-BindOAuthAccountToExistingRequest"></a>

### BindOAuthAccountToExistingRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| token | [string](#string) |  |  |






<a name="metaxisdata-v1-BindOAuthAccountToExistingResponse"></a>

### BindOAuthAccountToExistingResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| external_account | [ExternalAccount](#metaxisdata-v1-ExternalAccount) |  |  |
| redirect | [string](#string) |  |  |






<a name="metaxisdata-v1-CancelOAuthAccountChoiceRequest"></a>

### CancelOAuthAccountChoiceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| token | [string](#string) |  |  |






<a name="metaxisdata-v1-CompleteOAuthRequest"></a>

### CompleteOAuthRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| code | [string](#string) |  | The authorization code returned by the provider. |
| state | [string](#string) |  | The state echoed back by the provider; it must match a live server-side flow and the browser-bound cookie. |






<a name="metaxisdata-v1-CompleteOAuthResponse"></a>

### CompleteOAuthResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| login | [OAuthLoginOutcome](#metaxisdata-v1-OAuthLoginOutcome) |  |  |
| connect | [OAuthConnectOutcome](#metaxisdata-v1-OAuthConnectOutcome) |  |  |
| test | [OAuthTestOutcome](#metaxisdata-v1-OAuthTestOutcome) |  |  |






<a name="metaxisdata-v1-CreateAccountFromOAuthRequest"></a>

### CreateAccountFromOAuthRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| token | [string](#string) |  |  |






<a name="metaxisdata-v1-CreateAccountFromOAuthResponse"></a>

### CreateAccountFromOAuthResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| user | [User](#metaxisdata-v1-User) |  |  |
| redirect | [string](#string) |  |  |
| email_generated | [bool](#bool) |  |  |






<a name="metaxisdata-v1-CreateDeviceLoginRequest"></a>

### CreateDeviceLoginRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| client_name | [string](#string) |  | A human-readable client name for the confirmation page, e.g. &#34;mxd&#34;. It is display only and never trusted. |
| client_version | [string](#string) |  |  |






<a name="metaxisdata-v1-CreateDeviceLoginResponse"></a>

### CreateDeviceLoginResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| device_code | [string](#string) |  | The polling secret. Only the client that created the request holds it, and it never appears in a URL or in an audit record. |
| user_code | [string](#string) |  | The human-readable code the user types on the confirmation page, in Crockford base32 with an &#34;XXXX-XXXX&#34; layout. |
| verification_uri | [string](#string) |  | The bare confirmation address, `{external_url}/device`. Empty when the workspace has no external URL configured. |
| verification_uri_complete | [string](#string) |  | The confirmation address with the code prefilled. Clients should only use it when the user explicitly asked to skip typing the code. |
| expires_in | [int32](#int32) |  | Lifetime of this request in seconds. |
| interval | [int32](#int32) |  | The minimum polling interval in seconds. |






<a name="metaxisdata-v1-DeviceLogin"></a>

### DeviceLogin
DeviceLogin is a pending or resolved device authorization request. Its
resource name is derived from the human-readable code so the confirmation
page needs nothing else.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: deviceLogins/{user_code} |
| state | [DeviceLoginState](#metaxisdata-v1-DeviceLoginState) |  |  |
| user_code | [string](#string) |  |  |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| expire_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| client_name | [string](#string) |  |  |
| client_version | [string](#string) |  |  |
| request_ip | [string](#string) |  | The source address the request came from, as the server sees it (it follows the trusted-proxy rules). |
| request_user_agent | [string](#string) |  |  |
| approved_by | [User](#metaxisdata-v1-User) |  | The user who approved the request, once it is approved. |






<a name="metaxisdata-v1-ExchangeDeviceLoginRequest"></a>

### ExchangeDeviceLoginRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| device_code | [string](#string) |  |  |






<a name="metaxisdata-v1-ExchangeDeviceLoginResponse"></a>

### ExchangeDeviceLoginResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| state | [DeviceLoginState](#metaxisdata-v1-DeviceLoginState) |  |  |
| token | [string](#string) |  | The access token, returned only when the request was approved. The device login is consumed at the same time, so a second exchange finds nothing. The token belongs to the CLI session the exchange creates (a connected app), so a revocation of that connection refuses it within the grant-revocation cache&#39;s window. |
| expires_in | [int64](#int64) |  | The remaining lifetime of the token in seconds. |
| user | [User](#metaxisdata-v1-User) |  | The user who approved the request. |
| refresh_token | [string](#string) |  | The CLI session&#39;s rotating refresh token. Only its digest is stored, and every use must go through ExchangeRefreshToken, which consumes it. Empty only on a response that answered a state other than APPROVED. |
| refresh_expires_in | [int64](#int64) |  | The refresh token&#39;s lifetime in seconds. |






<a name="metaxisdata-v1-ExchangeRefreshTokenRequest"></a>

### ExchangeRefreshTokenRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| refresh_token | [string](#string) |  | The opaque refresh token this session was last issued. It is a credential of its own: the server accepts it only through this method, and only for a CLI session it minted. |






<a name="metaxisdata-v1-ExchangeRefreshTokenResponse"></a>

### ExchangeRefreshTokenResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| access_token | [string](#string) |  | The rotated access token, addressed to the user API. |
| refresh_token | [string](#string) |  | The replacement refresh token. The presented one is consumed by this call. |
| expires_in | [int64](#int64) |  | The access token&#39;s lifetime in seconds. |
| refresh_expires_in | [int64](#int64) |  | The refresh token&#39;s remaining lifetime in seconds. The session slides: every rotation restarts it, so a CLI in use does not have to sign in again. |






<a name="metaxisdata-v1-GetDeviceLoginRequest"></a>

### GetDeviceLoginRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the device login to read. Format: deviceLogins/{user_code} |






<a name="metaxisdata-v1-GetOAuthAccountChoiceRequest"></a>

### GetOAuthAccountChoiceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| token | [string](#string) |  |  |






<a name="metaxisdata-v1-LoginRequest"></a>

### LoginRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| email | [string](#string) |  |  |
| password | [string](#string) |  |  |
| web | [bool](#bool) |  | If web is set, the access token and the refresh token are set as HttpOnly cookies instead of being returned in the response body. |






<a name="metaxisdata-v1-LoginResponse"></a>

### LoginResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| token | [string](#string) |  | The access token. Empty for a web login, which carries the token in an HttpOnly cookie instead. |
| require_reset_password | [bool](#bool) |  | Whether the workspace password policy requires the user to rotate their password before doing anything else. When true, the issued token is restricted to changing the user&#39;s own password (and logging out). |
| user | [User](#metaxisdata-v1-User) |  | The user of successful login. |






<a name="metaxisdata-v1-LogoutRequest"></a>

### LogoutRequest







<a name="metaxisdata-v1-OAuthAccountChoice"></a>

### OAuthAccountChoice
OAuthAccountChoice is the pending identity waiting for the visitor to bind it
to an existing account or create a new one.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| token | [string](#string) |  | Opaque single-use choice token. The browser-bound oauth_choice cookie is required alongside it. |
| provider | [ExternalProvider](#metaxisdata-v1-ExternalProvider) |  |  |
| provider_title | [string](#string) |  | The provider&#39;s display title for the choice page. |
| display_name | [string](#string) |  |  |
| email | [string](#string) |  | The provider email claim, when the provider returned one. Display only. |
| expires_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| redirect | [string](#string) |  | Where to land after binding or creating. |






<a name="metaxisdata-v1-OAuthConnectOutcome"></a>

### OAuthConnectOutcome



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| external_account | [ExternalAccount](#metaxisdata-v1-ExternalAccount) |  |  |
| redirect | [string](#string) |  |  |






<a name="metaxisdata-v1-OAuthLoginOutcome"></a>

### OAuthLoginOutcome



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| user | [User](#metaxisdata-v1-User) |  | The signed-in user. Empty when account_choice is set. |
| account_claimed | [bool](#bool) |  | True when the login attached the external identity to an existing account found by the provider email claim. The account&#39;s password and sessions were left untouched. |
| redirect | [string](#string) |  | Where to land after the session is established. |
| account_choice | [OAuthAccountChoice](#metaxisdata-v1-OAuthAccountChoice) |  | Set when no external account and no active account matched by email: the client must send the visitor to the account choice page. No session is established in this case. |






<a name="metaxisdata-v1-OAuthTestOutcome"></a>

### OAuthTestOutcome



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| user_info | [IdentityProviderUserInfo](#metaxisdata-v1-IdentityProviderUserInfo) |  |  |






<a name="metaxisdata-v1-RefreshRequest"></a>

### RefreshRequest







<a name="metaxisdata-v1-RefreshResponse"></a>

### RefreshResponse
RefreshResponse is empty: both credentials the refresh produces travel in
HttpOnly cookies, so no token ever reaches page JavaScript.






<a name="metaxisdata-v1-StartOAuthRequest"></a>

### StartOAuthRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| idp_name | [string](#string) |  | The identity provider to use. Format: idps/{idp}. |
| intent | [OAuthIntent](#metaxisdata-v1-OAuthIntent) |  |  |
| redirect | [string](#string) |  | A same-origin path to land on after a successful login or connect. For CONNECT, empty lets the client fall back to the Linked accounts page. Rejected when it is not a safe local target. |






<a name="metaxisdata-v1-StartOAuthResponse"></a>

### StartOAuthResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| authorization_url | [string](#string) |  | The provider authorization endpoint with every query parameter set. |
| expires_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the server-side flow state expires. |





 


<a name="metaxisdata-v1-DeviceLoginState"></a>

### DeviceLoginState


| Name | Number | Description |
| ---- | ------ | ----------- |
| DEVICE_LOGIN_STATE_UNSPECIFIED | 0 |  |
| PENDING | 1 |  |
| APPROVED | 2 |  |
| DENIED | 3 |  |
| EXPIRED | 4 |  |



<a name="metaxisdata-v1-OAuthIntent"></a>

### OAuthIntent
OAuthIntent says what a started OAuth flow should do on completion.

| Name | Number | Description |
| ---- | ------ | ----------- |
| OAUTH_INTENT_UNSPECIFIED | 0 |  |
| OAUTH_INTENT_LOGIN | 1 | Sign in, auto-claim an existing account by email, or ask for an account choice. |
| OAUTH_INTENT_CONNECT | 2 | Attach the external account to the already signed-in caller. |


 

 


<a name="metaxisdata-v1-AuthService"></a>

### AuthService


| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| Login | [LoginRequest](#metaxisdata-v1-LoginRequest) | [LoginResponse](#metaxisdata-v1-LoginResponse) | Permissions required: None |
| Logout | [LogoutRequest](#metaxisdata-v1-LogoutRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Permissions required: None |
| Refresh | [RefreshRequest](#metaxisdata-v1-RefreshRequest) | [RefreshResponse](#metaxisdata-v1-RefreshResponse) | Refresh rotates the web session: it consumes the refresh-token cookie and sets a new access token and a new refresh token cookie. It needs no credential because it is called exactly when the access token has expired, and it rotates the pair so a stolen refresh token is worthless once the real holder refreshes. Permissions required: None |
| ExchangeRefreshToken | [ExchangeRefreshTokenRequest](#metaxisdata-v1-ExchangeRefreshTokenRequest) | [ExchangeRefreshTokenResponse](#metaxisdata-v1-ExchangeRefreshTokenResponse) | ExchangeRefreshToken rotates a CLI session from the refresh token in the body. The CLI has no cookie jar, so it presents the opaque refresh token the device login issued instead of the browser&#39;s cookie; the session itself is the same rotating grant row an MCP client gets, which is what makes a CLI login a visible, revocable connected app. Each call consumes the presented token and returns a replacement, so a stolen copy is worthless once the real holder refreshes. Permissions required: None |
| StartOAuth | [StartOAuthRequest](#metaxisdata-v1-StartOAuthRequest) | [StartOAuthResponse](#metaxisdata-v1-StartOAuthResponse) | StartOAuth starts an OAuth authorization-code flow for the named identity provider. The server builds the authorization URL, generates PKCE and the state, and binds the flow to this browser through an HttpOnly cookie. The browser only has to navigate to authorization_url.

LOGIN needs no session. CONNECT requires an authenticated caller and binds the external account to that caller. The callback is always CompleteOAuth. Permissions required: None for LOGIN; authentication for CONNECT. |
| CompleteOAuth | [CompleteOAuthRequest](#metaxisdata-v1-CompleteOAuthRequest) | [CompleteOAuthResponse](#metaxisdata-v1-CompleteOAuthResponse) | CompleteOAuth completes the flow started by StartOAuth or StartIdentityProviderTest. It consumes the server-side state, validates the browser-bound cookie, exchanges the code and resolves the external identity.

A LOGIN outcome either establishes a session or asks for an account choice; a CONNECT outcome attaches the external account to the current caller; a test outcome returns the resolved identity without changing the session. Permissions required: None |
| GetOAuthAccountChoice | [GetOAuthAccountChoiceRequest](#metaxisdata-v1-GetOAuthAccountChoiceRequest) | [OAuthAccountChoice](#metaxisdata-v1-OAuthAccountChoice) | GetOAuthAccountChoice reads the pending account choice identified by token. The browser-bound oauth_choice cookie must match. Permissions required: None |
| BindOAuthAccountToExisting | [BindOAuthAccountToExistingRequest](#metaxisdata-v1-BindOAuthAccountToExistingRequest) | [BindOAuthAccountToExistingResponse](#metaxisdata-v1-BindOAuthAccountToExistingResponse) | BindOAuthAccountToExisting binds the pending OAuth identity to the caller&#39;s existing account. The caller must be signed in and have proved ownership by signing in; the pending identity is never matched by email here. Permissions required: authenticated user |
| CreateAccountFromOAuth | [CreateAccountFromOAuthRequest](#metaxisdata-v1-CreateAccountFromOAuthRequest) | [CreateAccountFromOAuthResponse](#metaxisdata-v1-CreateAccountFromOAuthResponse) | CreateAccountFromOAuth creates a new account for the pending OAuth identity and signs it in. The caller must not already have a session. Permissions required: None |
| CancelOAuthAccountChoice | [CancelOAuthAccountChoiceRequest](#metaxisdata-v1-CancelOAuthAccountChoiceRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | CancelOAuthAccountChoice discards a pending account choice. Permissions required: None |
| CreateDeviceLogin | [CreateDeviceLoginRequest](#metaxisdata-v1-CreateDeviceLoginRequest) | [CreateDeviceLoginResponse](#metaxisdata-v1-CreateDeviceLoginResponse) | CreateDeviceLogin starts a device login (RFC 8628 style). The caller gets a polling secret plus a short human-readable code; a signed-in user approves the request from the web confirmation page and the CLI then exchanges the secret for an access token bound to that user. Permissions required: None |
| GetDeviceLogin | [GetDeviceLoginRequest](#metaxisdata-v1-GetDeviceLoginRequest) | [DeviceLogin](#metaxisdata-v1-DeviceLogin) | GetDeviceLogin returns one pending device login so the confirmation page can show what is being approved. Permissions required: None |
| ApproveDeviceLogin | [ApproveDeviceLoginRequest](#metaxisdata-v1-ApproveDeviceLoginRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | ApproveDeviceLogin approves or denies a pending device login. The approver becomes the identity the access token is issued for. Permissions required: None |
| ExchangeDeviceLogin | [ExchangeDeviceLoginRequest](#metaxisdata-v1-ExchangeDeviceLoginRequest) | [ExchangeDeviceLoginResponse](#metaxisdata-v1-ExchangeDeviceLoginResponse) | ExchangeDeviceLogin polls a device login. An approved request is consumed and answered with the token; every other state is reported as-is. Permissions required: None |

 



<a name="v1_connected_app_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/connected_app_service.proto



<a name="metaxisdata-v1-ConnectedApp"></a>

### ConnectedApp
ConnectedApp is one user&#39;s authorization of one client: an MCP client through
the OAuth browser flow, or the `mxd` CLI through a device login. Both are the
same rotating grant record, so both are listed, revocable and labeled here; the
kind field says which ceremony produced the row. It is derived from that record,
not from the client registration: the same client may be authorized several
times, and each authorization is its own row.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The resource name of the connected app, in the form `connectedApps/{id}`. |
| client_id | [string](#string) |  | The client identifier: a dynamic registration&#39;s identifier (RFC 7591) for an MCP client, or the built-in `mxd` client for a CLI session. Opaque. |
| client_name | [string](#string) |  | The client&#39;s self-reported name at registration. It is not verified, so it is display text only. A CLI row shows the built-in client&#39;s name. |
| user | [string](#string) |  | The user whose identity the client acts as, in the form `users/{id}`. |
| user_email | [string](#string) |  | The user&#39;s email. It is filled only for the caller&#39;s own rows or when the caller may read users; a connected-apps reader is not thereby a user reader. |
| resource | [string](#string) |  | The MCP resource identifier the authorization was granted for. Empty for a CLI session, which is not bound to the MCP endpoint and is refused there because its access token carries the user API audience. |
| scopes | [string](#string) | repeated | The OAuth scopes the user consented to. Empty for a CLI session. |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the authorization completed (the first token pair was issued). |
| last_tool_call_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The most recent tool call made with an MCP connection. Empty for a client that has not called a tool yet and for a CLI session, whose activity is not a tool call. |
| expire_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the refresh credential expires. A connection past this instant cannot mint another access token. The lifetime slides on every rotation, so an actively used connection keeps moving this instant out. |
| state | [ConnectedApp.State](#metaxisdata-v1-ConnectedApp-State) |  | The connection&#39;s current state. |
| revoke_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the connection was revoked. Set only for REVOKED. |
| kind | [ConnectedApp.Kind](#metaxisdata-v1-ConnectedApp-Kind) |  | Which authorization ceremony created the connection. |
| client_version | [string](#string) |  | The CLI build that created the session, e.g. &#34;0.1.0&#34; (display only; empty for an MCP connection). |
| request_ip | [string](#string) |  | The source address the CLI device login came from, as the server resolved it (trusted-proxy rules applied; empty for an MCP connection). It is personal data, so it lives only as long as the grant row. |






<a name="metaxisdata-v1-ListConnectedAppsRequest"></a>

### ListConnectedAppsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page_size | [int32](#int32) |  | The maximum number of connected apps to return. The service may return fewer than this value. If unspecified, at most 50 are returned. The maximum value is 1000; values above 1000 are coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous `ListConnectedApps` call. Provide this to retrieve the subsequent page. The filter and user parameters must not change between pages. |
| user | [string](#string) |  | The user whose connected apps to list, in the form `users/{id}`. Omitted, a caller holding metaxisdata.connectedApps.list sees every connection in the workspace, and any other caller sees only their own. Naming another user is refused unless the caller holds that permission. |
| filter | [string](#string) |  | A CEL filter over the list. Supported variables:

 user == &#34;users/{id}&#34; state == &#34;ACTIVE&#34; | &#34;REVOKED&#34; | &#34;EXPIRED&#34; | &#34;REAUTH_REQUIRED&#34; | &#34;INACTIVE&#34; client == &#34;name&#34; (exact), client.matches(&#34;substring&#34;) client_id == &#34;id&#34; (exact), client_id.matches(&#34;substring&#34;) user_email == &#34;email&#34; (exact), user_email.matches(&#34;substring&#34;) create_time &gt;= / &lt;= RFC 3339

The filter only narrows the rows the caller is already allowed to see. |






<a name="metaxisdata-v1-ListConnectedAppsResponse"></a>

### ListConnectedAppsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| connected_apps | [ConnectedApp](#metaxisdata-v1-ConnectedApp) | repeated | The connected apps on this page. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="metaxisdata-v1-RevokeConnectedAppRequest"></a>

### RevokeConnectedAppRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The resource name of the connected app to revoke, in the form `connectedApps/{id}`. |





 


<a name="metaxisdata-v1-ConnectedApp-Kind"></a>

### ConnectedApp.Kind
Kind is what produced the grant. Both kinds rotate and revoke identically;
only the authorization ceremony and the token audience differ.

| Name | Number | Description |
| ---- | ------ | ----------- |
| KIND_UNSPECIFIED | 0 |  |
| MCP | 1 | Authorized through the OAuth browser flow (authorization code &#43; PKCE). |
| CLI | 2 | Authorized through a CLI device login. |



<a name="metaxisdata-v1-ConnectedApp-State"></a>

### ConnectedApp.State
State is a derived value: it is computed from the stored grant, the MCP
surface&#39;s current configuration, and the user&#39;s account, so it is not stored.

| Name | Number | Description |
| ---- | ------ | ----------- |
| STATE_UNSPECIFIED | 0 |  |
| ACTIVE | 1 | Usable: not revoked or expired, and a refresh would be accepted. |
| REVOKED | 2 | Explicitly revoked. Outstanding access tokens are refused within the revocation cache&#39;s window. |
| EXPIRED | 3 | The refresh credential expired; no new access token can be minted. |
| REAUTH_REQUIRED | 4 | Re-authorization is required before the connection can work: the MCP resource identifier changed (MCP only), or the grant predates the user&#39;s last password change. |
| INACTIVE | 5 | The user&#39;s account is deactivated. The connection resumes if the account is restored; it is not revoked automatically. |


 

 


<a name="metaxisdata-v1-ConnectedAppService"></a>

### ConnectedAppService
ConnectedAppService manages the connections a user established by authorizing
a client against this deployment: an MCP client through the OAuth browser flow,
or the `mxd` CLI through a device login. One connected app is one authorization
(one user, one client, one ceremony), not one transport session: the MCP
endpoint itself is stateless, and a CLI session is the rotating grant behind its
stored tokens.

No method here carries a (metaxisdata.v1.permission) annotation, because the
same call serves two audiences: a workspace administrator listing every
connection and an ordinary user managing their own. Each handler therefore
scopes its query and authorizes the widen itself, the way NotificationService
and UserService&#39;s self-service paths do. The permission catalog still defines
connectedApps.list and connectedApps.revoke, which are what the handler checks
before returning another user&#39;s rows or revoking another user&#39;s connection.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| ListConnectedApps | [ListConnectedAppsRequest](#metaxisdata-v1-ListConnectedAppsRequest) | [ListConnectedAppsResponse](#metaxisdata-v1-ListConnectedAppsResponse) | List the caller&#39;s connected apps. A caller holding metaxisdata.connectedApps.list sees the whole workspace; without it the result is forced to the caller&#39;s own rows. `user` narrows the result further when the caller may see other users&#39; connections. |
| RevokeConnectedApp | [RevokeConnectedAppRequest](#metaxisdata-v1-RevokeConnectedAppRequest) | [ConnectedApp](#metaxisdata-v1-ConnectedApp) | Revoke one connected app: its outstanding access tokens stop being accepted (immediately on this replica, within 30 seconds elsewhere, the same rule as Logout) and its refresh token can no longer mint a new pair. A user may revoke their own; revoking another user&#39;s needs metaxisdata.connectedApps.revoke. The response is the revoked record so the permanent audit ledger names what was revoked even after the row is pruned. Permissions required: None |

 



<a name="v1_instance_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/instance_service.proto



<a name="metaxisdata-v1-BatchSyncInstanceResult"></a>

### BatchSyncInstanceResult



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the instance. Format: instances/{instance} |
| databases | [string](#string) | repeated | The names of the databases discovered by this sync. |
| error | [string](#string) |  | Empty when the sync succeeded; otherwise why this instance could not be synced. |






<a name="metaxisdata-v1-BatchSyncInstancesRequest"></a>

### BatchSyncInstancesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| requests | [SyncInstanceRequest](#metaxisdata-v1-SyncInstanceRequest) | repeated | The request message specifying the instances to sync. A maximum of 1000 instances can be synced in a batch. |






<a name="metaxisdata-v1-BatchSyncInstancesResponse"></a>

### BatchSyncInstancesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| results | [BatchSyncInstanceResult](#metaxisdata-v1-BatchSyncInstanceResult) | repeated | One result per requested instance, in request order. Per-instance failures are reported here and do not abort the remaining instances. |






<a name="metaxisdata-v1-BatchUpdateInstanceResult"></a>

### BatchUpdateInstanceResult



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the instance. Format: instances/{instance} |
| instance | [Instance](#metaxisdata-v1-Instance) |  | The updated instance; unset when the update failed. |
| error | [string](#string) |  | Empty when the update succeeded; otherwise why this instance could not be updated. |






<a name="metaxisdata-v1-BatchUpdateInstancesRequest"></a>

### BatchUpdateInstancesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| requests | [UpdateInstanceRequest](#metaxisdata-v1-UpdateInstanceRequest) | repeated | The request message specifying the resources to update. A maximum of 1000 instances can be updated in a batch. |






<a name="metaxisdata-v1-BatchUpdateInstancesResponse"></a>

### BatchUpdateInstancesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| results | [BatchUpdateInstanceResult](#metaxisdata-v1-BatchUpdateInstanceResult) | repeated | One result per requested instance, in request order. Per-instance failures are reported here and do not abort the remaining instances. |






<a name="metaxisdata-v1-CreateDataSourceRequest"></a>

### CreateDataSourceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | The name of the instance to add a data source to. Format: instances/{instance} |
| data_source | [DataSource](#metaxisdata-v1-DataSource) |  | The data source to create. Its `name` must be empty; the server derives it from `data_source_id`. Only READ_ONLY data sources can be created here; the ADMIN data source is part of the instance itself. |
| data_source_id | [string](#string) |  | The ID to use for the data source, which will become the final component of the data source&#39;s resource name.

This value should be 4-63 characters, and valid characters are /[a-z0-9-]/. When empty, the server generates an ID. |
| validate_only | [bool](#bool) |  | Validate only also tests the data source connection. |






<a name="metaxisdata-v1-CreateInstanceRequest"></a>

### CreateInstanceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| instance | [Instance](#metaxisdata-v1-Instance) |  | The instance to create. |
| instance_id | [string](#string) |  | The ID to use for the instance, which will become the final component of the instance&#39;s resource name.

This value should be 4-63 characters, and valid characters are /[a-z0-9-]/. |
| validate_only | [bool](#bool) |  | Validate only also tests the data source connection. |






<a name="metaxisdata-v1-DataSource"></a>

### DataSource



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the data source. Format: instances/{instance}/dataSources/{data_source} |
| type | [DataSourceType](#metaxisdata-v1-DataSourceType) |  |  |
| username | [string](#string) |  |  |
| password | [string](#string) |  |  |
| use_ssl | [bool](#bool) |  | Use SSL to connect to the data source. By default, we use system default SSL configuration. |
| ssl_ca | [string](#string) |  |  |
| ssl_cert | [string](#string) |  |  |
| ssl_key | [string](#string) |  |  |
| host | [string](#string) |  |  |
| port | [string](#string) |  |  |
| database | [string](#string) |  |  |
| ssh_host | [string](#string) |  | Connection over SSH. The hostname of the SSH server agent. Required. |
| ssh_port | [string](#string) |  | The port of the SSH server agent. It&#39;s 22 typically. Required. |
| ssh_user | [string](#string) |  | The user to login the server. Required. |
| ssh_password | [string](#string) |  | The password to login the server. If it&#39;s empty string, no password is required. |
| ssh_private_key | [string](#string) |  | The private key to login the server. If it&#39;s empty string, we will use the system default private key from os.Getenv(&#34;SSH_AUTH_SOCK&#34;). |
| ssh_host_key | [string](#string) |  | The trusted SSH host key(s) for ssh_host, one entry per line. An entry is either a fingerprint (SHA256:... or MD5:...) or a known_hosts / authorized_keys public key line, as printed by ssh-keyscan. Required when ssh_host is set: an empty value refuses the connection rather than accepting whatever host key answers, because the tunnel carries the database credentials in clear text. |
| extra_connection_parameters | [DataSource.ExtraConnectionParametersEntry](#metaxisdata-v1-DataSource-ExtraConnectionParametersEntry) | repeated | Extra connection parameters for the database connection. For PostgreSQL HA, this can be used to set target_session_attrs=read-write |






<a name="metaxisdata-v1-DataSource-ExtraConnectionParametersEntry"></a>

### DataSource.ExtraConnectionParametersEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [string](#string) |  |  |






<a name="metaxisdata-v1-DeleteDataSourceRequest"></a>

### DeleteDataSourceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the data source to delete. Format: instances/{instance}/dataSources/{data_source} |






<a name="metaxisdata-v1-DeleteInstanceRequest"></a>

### DeleteInstanceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the instance to delete. Format: instances/{instance} |






<a name="metaxisdata-v1-GetInstanceRequest"></a>

### GetInstanceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the instance to retrieve. Format: instances/{instance} |






<a name="metaxisdata-v1-Instance"></a>

### Instance



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the instance. Format: instances/{instance} |
| state | [State](#metaxisdata-v1-State) |  |  |
| title | [string](#string) |  |  |
| engine | [Engine](#metaxisdata-v1-Engine) |  |  |
| engine_version | [string](#string) |  |  |
| external_link | [string](#string) |  |  |
| data_sources | [DataSource](#metaxisdata-v1-DataSource) | repeated | The data sources of the instance.

`CreateInstance` creates the initial admin connection and any read-only sources carried in the request; afterwards the set is managed through `CreateDataSource`/`UpdateDataSource`/`DeleteDataSource`. `UpdateInstance` does not accept a `data_sources` update mask. |
| environment | [string](#string) |  | The environment resource. Format: environments/prod where prod is the environment resource ID. |
| activation | [bool](#bool) |  |  |
| sync_interval | [google.protobuf.Duration](#google-protobuf-Duration) |  | How often the instance is synced. |
| maximum_connections | [int32](#int32) |  | The maximum number of connections. The default is 10 if the value is unset or zero. |
| last_sync_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The last time the instance was synced. |






<a name="metaxisdata-v1-InstanceResource"></a>

### InstanceResource



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| title | [string](#string) |  |  |
| engine | [Engine](#metaxisdata-v1-Engine) |  |  |
| engine_version | [string](#string) |  |  |
| data_sources | [DataSource](#metaxisdata-v1-DataSource) | repeated |  |
| activation | [bool](#bool) |  |  |
| name | [string](#string) |  | The name of the instance. Format: instances/{instance} |
| environment | [string](#string) |  | The environment resource. Format: environments/prod where prod is the environment resource ID. |






<a name="metaxisdata-v1-ListInstancesRequest"></a>

### ListInstancesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page_size | [int32](#int32) |  | The maximum number of instances to return. The service may return fewer than this value. If unspecified, at most 10 instances will be returned. The maximum value is 1000; values above 1000 will be coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous `ListInstances` call. Provide this to retrieve the subsequent page.

When paginating, all other parameters provided to `ListInstances` must match the call that provided the page token. |
| show_deleted | [bool](#bool) |  | Show deleted instances if specified. |
| filter | [string](#string) |  | Filter the instance. The syntax and semantics of CEL are documented at https://github.com/google/cel-spec

Supported filters: - name: the instance name, support &#34;==&#34; and &#34;.matches()&#34; operator. - resource_id: the instance id, support &#34;==&#34; and &#34;.matches()&#34; operator. - environment: the environment full name in &#34;environments/{id}&#34; format, support &#34;==&#34; operator. - state: the instance state, check State enum for values, support &#34;==&#34; operator. - engine: the instance engine, check Engine enum for values. Support &#34;==&#34;, &#34;in [xx]&#34;, &#34;!(in [xx])&#34; operator. - host: the instance host, support &#34;==&#34; and &#34;.matches()&#34; operator. - port: the instance port, support &#34;==&#34; and &#34;.matches()&#34; operator.

For example: name == &#34;sample instance&#34; name.matches(&#34;sample&#34;) resource_id = &#34;sample-instance&#34; resource_id.matches(&#34;sample&#34;) state == &#34;DELETED&#34; environment == &#34;environments/test&#34; engine == &#34;MYSQL&#34; engine in [&#34;MYSQL&#34;, &#34;POSTGRES&#34;] !(engine in [&#34;MYSQL&#34;, &#34;POSTGRES&#34;]) host == &#34;127.0.0.1&#34; host.matches(&#34;127.0&#34;) port == &#34;54321&#34; port.matches(&#34;543&#34;) You can combine filter conditions like: name.matches(&#34;sample&#34;) &amp;&amp; environment == &#34;environments/test&#34; host == &#34;127.0.0.1&#34; &amp;&amp; port == &#34;54321&#34; |






<a name="metaxisdata-v1-ListInstancesResponse"></a>

### ListInstancesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| instances | [Instance](#metaxisdata-v1-Instance) | repeated | The instances from the specified request. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="metaxisdata-v1-SyncInstanceRequest"></a>

### SyncInstanceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of instance. Format: instances/{instance} |
| enable_full_sync | [bool](#bool) | optional | Whether the sync also refreshes every existing database of the instance.

Unset means true: a user-triggered sync refreshes the metadata and every database, which is what the background scan and instance creation already do. Set it to false only for a discovery-only sync that refreshes the instance metadata and queues the databases that were just discovered, leaving the existing ones to the background scan. |






<a name="metaxisdata-v1-SyncInstanceResponse"></a>

### SyncInstanceResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| databases | [string](#string) | repeated | All database name list in the instance. |






<a name="metaxisdata-v1-UndeleteInstanceRequest"></a>

### UndeleteInstanceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the deleted instance. Format: instances/{instance} |






<a name="metaxisdata-v1-UpdateDataSourceRequest"></a>

### UpdateDataSourceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| data_source | [DataSource](#metaxisdata-v1-DataSource) |  | The data source to update.

The data source&#39;s `name` field is used to identify it. Format: instances/{instance}/dataSources/{data_source} |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The list of fields to update. Fields not listed keep their stored value, which is how reads that omit credentials stay non-destructive. |
| validate_only | [bool](#bool) |  | Validate only also tests the data source connection. |






<a name="metaxisdata-v1-UpdateInstanceRequest"></a>

### UpdateInstanceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| instance | [Instance](#metaxisdata-v1-Instance) |  | The instance to update.

The instance&#39;s `name` field is used to identify the instance to update. Format: instances/{instance} |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The list of fields to update. |





 


<a name="metaxisdata-v1-DataSourceType"></a>

### DataSourceType


| Name | Number | Description |
| ---- | ------ | ----------- |
| DATA_SOURCE_UNSPECIFIED | 0 |  |
| ADMIN | 1 |  |
| READ_ONLY | 2 |  |


 

 


<a name="metaxisdata-v1-InstanceService"></a>

### InstanceService


| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetInstance | [GetInstanceRequest](#metaxisdata-v1-GetInstanceRequest) | [Instance](#metaxisdata-v1-Instance) |  |
| ListInstances | [ListInstancesRequest](#metaxisdata-v1-ListInstancesRequest) | [ListInstancesResponse](#metaxisdata-v1-ListInstancesResponse) |  |
| CreateInstance | [CreateInstanceRequest](#metaxisdata-v1-CreateInstanceRequest) | [Instance](#metaxisdata-v1-Instance) |  |
| UpdateInstance | [UpdateInstanceRequest](#metaxisdata-v1-UpdateInstanceRequest) | [Instance](#metaxisdata-v1-Instance) |  |
| DeleteInstance | [DeleteInstanceRequest](#metaxisdata-v1-DeleteInstanceRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) |  |
| UndeleteInstance | [UndeleteInstanceRequest](#metaxisdata-v1-UndeleteInstanceRequest) | [Instance](#metaxisdata-v1-Instance) |  |
| SyncInstance | [SyncInstanceRequest](#metaxisdata-v1-SyncInstanceRequest) | [SyncInstanceResponse](#metaxisdata-v1-SyncInstanceResponse) |  |
| BatchSyncInstances | [BatchSyncInstancesRequest](#metaxisdata-v1-BatchSyncInstancesRequest) | [BatchSyncInstancesResponse](#metaxisdata-v1-BatchSyncInstancesResponse) |  |
| BatchUpdateInstances | [BatchUpdateInstancesRequest](#metaxisdata-v1-BatchUpdateInstancesRequest) | [BatchUpdateInstancesResponse](#metaxisdata-v1-BatchUpdateInstancesResponse) |  |
| CreateDataSource | [CreateDataSourceRequest](#metaxisdata-v1-CreateDataSourceRequest) | [DataSource](#metaxisdata-v1-DataSource) |  |
| UpdateDataSource | [UpdateDataSourceRequest](#metaxisdata-v1-UpdateDataSourceRequest) | [DataSource](#metaxisdata-v1-DataSource) |  |
| DeleteDataSource | [DeleteDataSourceRequest](#metaxisdata-v1-DeleteDataSourceRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) |  |

 



<a name="v1_database_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/database_service.proto



<a name="metaxisdata-v1-ApplicationSQLMetadata"></a>

### ApplicationSQLMetadata
ApplicationSQLMetadata is one statement an application reported, with every literal
already replaced by `?`. It is the metadata browser&#39;s view of the object; how often it
ran and which applications reported it are on the Application SQL page, because the
registry row is written once and those numbers change with every report.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| application_sql_id | [string](#string) |  |  |
| name | [string](#string) |  | A display label for a one-line context: the whole statement with every run of whitespace collapsed to a single space, and bounded. The full text is in sql_text. |
| sql_text | [string](#string) |  | The parameterized statement, exactly as it is stored. |
| instance_resource | [string](#string) |  | Format: instances/{instance} |
| database_name | [string](#string) |  |  |
| schema_name | [string](#string) |  |  |






<a name="metaxisdata-v1-BoundingBox"></a>

### BoundingBox
BoundingBox is the bounding box of a spatial index.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| xmin | [double](#double) |  |  |
| ymin | [double](#double) |  |  |
| xmax | [double](#double) |  |  |
| ymax | [double](#double) |  |  |






<a name="metaxisdata-v1-CheckConstraintMetadata"></a>

### CheckConstraintMetadata



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the check constraint. |
| expression | [string](#string) |  | The expression is the expression of a check constraint. |






<a name="metaxisdata-v1-ColumnMetadata"></a>

### ColumnMetadata
ColumnMetadata is the metadata for columns.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the column. |
| position | [int32](#int32) |  | The position is the position in columns. |
| default | [string](#string) |  | The default value of the column. |
| default_on_null | [bool](#bool) |  | Oracle specific metadata. The default_on_null is the default on null of a column. |
| on_update | [string](#string) |  | The on_update is the on update action of a column. For MySQL like databases, it&#39;s only supported for TIMESTAMP columns with CURRENT_TIMESTAMP as on update value. |
| nullable | [bool](#bool) |  | The nullable is the nullable of a column. |
| type | [string](#string) |  | The type is the type of a column. |
| character_set | [string](#string) |  | The character_set is the character_set of a column. |
| collation | [string](#string) |  | The collation is the collation of a column. |
| comment | [string](#string) |  | The comment is the comment of a column. classification and user_comment is parsed from the comment. |
| user_comment | [string](#string) |  | The user_comment is the user comment of a table parsed from the comment. |
| generation | [GenerationMetadata](#metaxisdata-v1-GenerationMetadata) |  | The generation is for generated columns. |
| is_identity | [bool](#bool) |  |  |
| identity_generation | [ColumnMetadata.IdentityGeneration](#metaxisdata-v1-ColumnMetadata-IdentityGeneration) |  | The identity_generation is for identity columns, PG only. |
| identity_seed | [int64](#int64) |  | The identity_seed is for identity columns, MSSQL only. |
| identity_increment | [int64](#int64) |  | The identity_increment is for identity columns, MSSQL only. |
| default_constraint_name | [string](#string) |  | The default_constraint_name is the name of the default constraint, MSSQL only. In MSSQL, default values are implemented as named constraints. When modifying or dropping a column&#39;s default value, you must reference the constraint by name. This field stores the actual constraint name from the database.

Example: A column definition like: CREATE TABLE employees ( status NVARCHAR(20) DEFAULT &#39;active&#39; )

Will create a constraint with an auto-generated name like &#39;DF__employees__statu__3B75D760&#39; or a user-defined name if specified: ALTER TABLE employees ADD CONSTRAINT DF_employees_status DEFAULT &#39;active&#39; FOR status

To modify the default, you must first drop the existing constraint by name: ALTER TABLE employees DROP CONSTRAINT DF__employees__statu__3B75D760 ALTER TABLE employees ADD CONSTRAINT DF_employees_status DEFAULT &#39;inactive&#39; FOR status

This field is populated when syncing from the database. When empty (e.g., when parsing from SQL files), the system cannot automatically drop the constraint. |






<a name="metaxisdata-v1-CreateManualSQLRequest"></a>

### CreateManualSQLRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: instances/{instance}/databases/{database} |
| manual_sql | [ManualSQL](#metaxisdata-v1-ManualSQL) |  |  |
| manual_sql_id | [string](#string) |  | The stable ID used as the last component of the resource name. |






<a name="metaxisdata-v1-Database"></a>

### Database



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the database. Format: instances/{instance}/databases/{database} {database} is the database name in the instance. |
| state | [State](#metaxisdata-v1-State) |  | The existence of a database. |
| successful_sync_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The latest synchronization time. |
| schema_version | [string](#string) |  | The version of database schema. |
| environment | [string](#string) |  | The environment resource. Format: environments/prod where prod is the environment resource ID. |
| effective_environment | [string](#string) |  | The effective environment based on environment tag above and environment tag on the instance. Inheritance follows https://cloud.google.com/resource-manager/docs/tags/tags-overview. |
| labels | [Database.LabelsEntry](#metaxisdata-v1-Database-LabelsEntry) | repeated | Labels will be used for deployment and policy control. |
| instance_resource | [InstanceResource](#metaxisdata-v1-InstanceResource) |  | The instance resource. |
| drifted | [bool](#bool) |  | The schema is drifted from the source of truth. |
| guid | [string](#string) |  | The globally unique metadata GUID of the database, e.g. &#34;instance_1;db2&#34;. It can be used directly as an analysis scope for AnalyzeSQL. |






<a name="metaxisdata-v1-Database-LabelsEntry"></a>

### Database.LabelsEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [string](#string) |  |  |






<a name="metaxisdata-v1-DatabaseSchemaMetadata"></a>

### DatabaseSchemaMetadata
DatabaseSchemaMetadata is the schema metadata for databases.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  |  |
| schemas | [SchemaMetadata](#metaxisdata-v1-SchemaMetadata) | repeated | The list of schemas in a database. |
| character_set | [string](#string) |  | The character set of the database. |
| collation | [string](#string) |  | The collation of the database. |
| extensions | [ExtensionMetadata](#metaxisdata-v1-ExtensionMetadata) | repeated | The list of extensions in a database. |
| datashare | [bool](#bool) |  | The database belongs to a datashare. |
| owner | [string](#string) |  |  |
| search_path | [string](#string) |  | The search_path is the search path of a PostgreSQL database. |
| event_triggers | [EventTriggerMetadata](#metaxisdata-v1-EventTriggerMetadata) | repeated | The list of event triggers in a database (PostgreSQL specific). Event triggers are database-level objects, not schema-scoped. |






<a name="metaxisdata-v1-DeleteManualSQLRequest"></a>

### DeleteManualSQLRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: instances/{instance}/databases/{database}/manualSqls/{manual_sql} |






<a name="metaxisdata-v1-DependencyColumn"></a>

### DependencyColumn
DependencyColumn is the metadata for dependency columns.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| schema | [string](#string) |  | The schema is the schema of a reference column. |
| table | [string](#string) |  | The table is the table of a reference column. |
| column | [string](#string) |  | The column is the name of a reference column. |






<a name="metaxisdata-v1-DependencyTable"></a>

### DependencyTable



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| schema | [string](#string) |  | The schema is the schema of a reference table. |
| table | [string](#string) |  | The table is the name of a reference table. |






<a name="metaxisdata-v1-DiffMetadataRequest"></a>

### DiffMetadataRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| guid | [string](#string) |  | The GUID of the schema or database whose history versions to compare. For database-level diff: &#34;instance_1;db1&#34; For schema-level diff: &#34;instance_1;db1;schema1&#34; |
| source_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The timestamp of the source (older) version. If not set, uses the earliest available version. |
| target_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The timestamp of the target (newer) version. If not set, uses the current/latest version. |






<a name="metaxisdata-v1-DiffMetadataResponse"></a>

### DiffMetadataResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| diff_summary | [string](#string) |  | A human-readable summary of the schema changes. |
| ddl | [string](#string) |  | The full DDL migration SQL from source to target. |






<a name="metaxisdata-v1-DimensionalConfig"></a>

### DimensionalConfig
DimensionalConfig holds dimensional parameters of a spatial index.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| dimensions | [int32](#int32) |  | The number of dimensions, 2 to 4, default 2. |
| data_type | [string](#string) |  | The spatial data type, such as GEOMETRY or GEOGRAPHY. |
| operator_class | [string](#string) |  | The operator class. (PostgreSQL specific). |
| layer_gtype | [string](#string) |  | The geometry type constraint. (Oracle specific). |
| parallel_build | [bool](#bool) |  | Whether the index is built in parallel. |






<a name="metaxisdata-v1-EnumTypeMetadata"></a>

### EnumTypeMetadata



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the enum type. |
| values | [string](#string) | repeated | The enum values of the type. |
| comment | [string](#string) |  |  |
| skip_dump | [bool](#bool) |  |  |






<a name="metaxisdata-v1-EventMetadata"></a>

### EventMetadata



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the event. |
| definition | [string](#string) |  | The schedule of the event. |
| time_zone | [string](#string) |  | The time zone of the event. |
| sql_mode | [string](#string) |  |  |
| character_set_client | [string](#string) |  |  |
| collation_connection | [string](#string) |  |  |
| comment | [string](#string) |  |  |






<a name="metaxisdata-v1-EventTriggerMetadata"></a>

### EventTriggerMetadata
EventTriggerMetadata is the metadata for PostgreSQL event triggers.
Event triggers are database-level objects that fire on DDL events.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the event trigger. |
| event | [string](#string) |  | The event type: DDL_COMMAND_START, DDL_COMMAND_END, SQL_DROP, TABLE_REWRITE. |
| tags | [string](#string) | repeated | The tags filter (e.g., [&#39;CREATE TABLE&#39;, &#39;DROP TABLE&#39;]). |
| function_schema | [string](#string) |  | The schema of the function to execute. |
| function_name | [string](#string) |  | The name of the function to execute. |
| enabled | [bool](#bool) |  | Whether the trigger is enabled. |
| definition | [string](#string) |  | The full CREATE EVENT TRIGGER definition from pg_get_event_trigger_def(). SDL output should prefer using this field. |
| comment | [string](#string) |  | The comment on the event trigger. |
| skip_dump | [bool](#bool) |  | Skip dump flag (for extension-owned triggers). |






<a name="metaxisdata-v1-ExcludeConstraintMetadata"></a>

### ExcludeConstraintMetadata



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the EXCLUDE constraint. |
| expression | [string](#string) |  | The expression is the full EXCLUDE constraint definition including &#34;EXCLUDE&#34; keyword. Example: &#34;EXCLUDE USING gist (room_id WITH =, during WITH &amp;&amp;)&#34; |






<a name="metaxisdata-v1-ExtensionMetadata"></a>

### ExtensionMetadata
ExtensionMetadata is the metadata for extensions.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the extension. |
| schema | [string](#string) |  | The schema where the extension is installed. However, the extension usage is not limited to the schema. |
| version | [string](#string) |  | The version is the version of an extension. |
| description | [string](#string) |  | The description is the description of an extension. |






<a name="metaxisdata-v1-ExternalTableMetadata"></a>

### ExternalTableMetadata



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the external table. |
| external_server_name | [string](#string) |  | The external_server_name is the name of the external server. |
| external_database_name | [string](#string) |  | The external_database_name is the name of the external database. |
| columns | [ColumnMetadata](#metaxisdata-v1-ColumnMetadata) | repeated | The columns is the ordered list of columns in a foreign table. |






<a name="metaxisdata-v1-ForeignKeyMetadata"></a>

### ForeignKeyMetadata
ForeignKeyMetadata is the metadata for foreign keys.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the foreign key. |
| columns | [string](#string) | repeated | The columns are the ordered referencing columns of a foreign key. |
| referenced_schema | [string](#string) |  | The referenced_schema is the referenced schema name of a foreign key. It is an empty string for databases without such concept such as MySQL. |
| referenced_table | [string](#string) |  | The referenced_table is the referenced table name of a foreign key. |
| referenced_columns | [string](#string) | repeated | The referenced_columns are the ordered referenced columns of a foreign key. |
| on_delete | [string](#string) |  | The on_delete is the on delete action of a foreign key. |
| on_update | [string](#string) |  | The on_update is the on update action of a foreign key. |
| match_type | [string](#string) |  | The match_type is the match type of a foreign key. The match_type is the PostgreSQL specific field. It&#39;s empty string for other databases. |






<a name="metaxisdata-v1-FunctionMetadata"></a>

### FunctionMetadata
FunctionMetadata is the metadata for functions.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the function. |
| definition | [string](#string) |  | The definition is the definition of a function. |
| signature | [string](#string) |  | The signature is the name with the number and type of input arguments the function takes. |
| character_set_client | [string](#string) |  | MySQL specific metadata. |
| collation_connection | [string](#string) |  |  |
| database_collation | [string](#string) |  |  |
| sql_mode | [string](#string) |  |  |
| comment | [string](#string) |  |  |
| dependency_tables | [DependencyTable](#metaxisdata-v1-DependencyTable) | repeated | The dependency_tables is the list of dependency tables of a function. For PostgreSQL, it&#39;s the list of tables that the function depends on the return type definition. |
| skip_dump | [bool](#bool) |  |  |






<a name="metaxisdata-v1-GenerationMetadata"></a>

### GenerationMetadata



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| type | [GenerationMetadata.Type](#metaxisdata-v1-GenerationMetadata-Type) |  |  |
| expression | [string](#string) |  |  |






<a name="metaxisdata-v1-GetManualSQLRequest"></a>

### GetManualSQLRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: instances/{instance}/databases/{database}/manualSqls/{manual_sql} |






<a name="metaxisdata-v1-GetMetadataHistoryEventRequest"></a>

### GetMetadataHistoryEventRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| guid | [string](#string) |  |  |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| event_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| operation | [MetadataHistoryOperation](#metaxisdata-v1-MetadataHistoryOperation) |  |  |






<a name="metaxisdata-v1-GetMetadataRequest"></a>

### GetMetadataRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| guid | [string](#string) |  | The global unique id for metadata database: &#34;instance_100;database3&#34; table: &#34;instance_1;db2;schema3;table4&#34; |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |






<a name="metaxisdata-v1-GetMetadataResponse"></a>

### GetMetadataResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| metadata | [StoredMetadata](#metaxisdata-v1-StoredMetadata) |  |  |






<a name="metaxisdata-v1-GetSchemaStringRequest"></a>

### GetSchemaStringRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| guid | [string](#string) |  | The global unique id for metadata table: &#34;instance_1;db2;schema3;table4&#34; view: &#34;instance_1;db2;schema3;view2&#34; |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |






<a name="metaxisdata-v1-GridLevel"></a>

### GridLevel
GridLevel is one grid level of a spatial tessellation.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| level | [int32](#int32) |  | The level, 1 to 4 for SQL Server. |
| density | [string](#string) |  | The density, such as LOW, MEDIUM or HIGH. |






<a name="metaxisdata-v1-IndexMetadata"></a>

### IndexMetadata
IndexMetadata is the metadata for indexes.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the index. |
| expressions | [string](#string) | repeated | The expressions are the ordered columns or expressions of an index. This could refer to a column or an expression. |
| key_length | [int64](#int64) | repeated | The ordered list of key lengths for the index. If the key length is not specified, it is -1. |
| descending | [bool](#bool) | repeated | The ordered list of descending flags for the index columns. |
| type | [string](#string) |  | The type is the type of an index. |
| unique | [bool](#bool) |  | The unique is whether the index is unique. |
| primary | [bool](#bool) |  | The primary is whether the index is a primary key index. |
| visible | [bool](#bool) |  | The visible is whether the index is visible. |
| comment | [string](#string) |  | The comment is the comment of an index. |
| definition | [string](#string) |  | The definition of an index. |
| parent_index_schema | [string](#string) |  | The schema name of the parent index. |
| parent_index_name | [string](#string) |  | The index name of the parent index. |
| is_constraint | [bool](#bool) |  | It&#39;s a PostgreSQL specific field. The unique constraint and unique index are not the same thing in PostgreSQL. |
| opclass_names | [string](#string) | repeated | https://www.postgresql.org/docs/current/catalog-pg-opclass.html Name of the operator class for each column. (PostgreSQL specific). |
| opclass_defaults | [bool](#bool) | repeated | True if the operator class is the default. (PostgreSQL specific). |
| spatial_config | [SpatialIndexConfig](#metaxisdata-v1-SpatialIndexConfig) |  | The spatial index configuration. (SQL Server and other engines). |






<a name="metaxisdata-v1-ListDatabasesRequest"></a>

### ListDatabasesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | - workspaces/-: list databases in the workspace. - instances/{instances}: list databases in a instance. |
| page_size | [int32](#int32) |  | The maximum number of databases to return. The service may return fewer than this value. If unspecified, at most 10 databases will be returned. The maximum value is 1000; values above 1000 will be coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous `ListDatabases` call. Provide this to retrieve the subsequent page.

When paginating, all other parameters provided to `ListDatabases` must match the call that provided the page token. |
| filter | [string](#string) |  | Filter is used to filter databases returned in the list. The syntax and semantics of CEL are documented at https://github.com/google/cel-spec

Supported filter: - environment: the environment full name in &#34;environments/{id}&#34; format, support &#34;==&#34; operator. - name: the database name, support &#34;.matches()&#34; operator. - instance: the instance full name in &#34;instances/{id}&#34; format, support &#34;==&#34; operator. - engine: the database engine, check Engine enum for values. Support &#34;==&#34;, &#34;in [xx]&#34;, &#34;!(in [xx])&#34; operator. - drifted: should be &#34;true&#34; or &#34;false&#34;, show drifted databases if it&#39;s true, support &#34;==&#34; operator. - labels.{key}: the database label, support &#34;==&#34; and &#34;in&#34; operators.

For example: environment == &#34;environments/{environment resource id}&#34; environment == &#34;&#34; (find databases which environment is not set) instance == &#34;instances/{instance resource id}&#34; name.matches(&#34;database name&#34;) engine == &#34;MYSQL&#34; engine in [&#34;MYSQL&#34;, &#34;POSTGRES&#34;] !(engine in [&#34;MYSQL&#34;, &#34;POSTGRES&#34;]) drifted == true labels.environment == &#34;production&#34; labels.region == &#34;asia&#34; labels.region in [&#34;asia&#34;, &#34;europe&#34;]

You can combine filter conditions like: environment == &#34;environments/prod&#34; &amp;&amp; name.matches(&#34;employee&#34;) |
| show_deleted | [bool](#bool) |  | Show deleted database if specified. |






<a name="metaxisdata-v1-ListDatabasesResponse"></a>

### ListDatabasesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| databases | [Database](#metaxisdata-v1-Database) | repeated | All database name list. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="metaxisdata-v1-ListManualSQLsRequest"></a>

### ListManualSQLsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: instances/{instance}/databases/{database} |
| page_size | [int32](#int32) |  |  |
| page_token | [string](#string) |  |  |
| schema_name | [string](#string) |  | Optional schema context filter. Empty means all schemas. |
| tags | [string](#string) | repeated | Exact-match tags for filtering. |
| show_deleted | [bool](#bool) |  |  |






<a name="metaxisdata-v1-ListManualSQLsResponse"></a>

### ListManualSQLsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| manual_sqls | [ManualSQL](#metaxisdata-v1-ManualSQL) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListMetadataHistoryRequest"></a>

### ListMetadataHistoryRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| guid | [string](#string) |  |  |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| page_size | [int32](#int32) |  |  |
| page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListMetadataHistoryResponse"></a>

### ListMetadataHistoryResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| entries | [MetadataHistoryTimelineEntry](#metaxisdata-v1-MetadataHistoryTimelineEntry) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListMetadataRequest"></a>

### ListMetadataRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent_guid | [string](#string) |  | The global unique id for all metadata database: &#34;instance_100;database3&#34; table: &#34;instance_1;db2;schema3;table4&#34;

A GUID is an opaque, &#39;;&#39;-joined identifier rather than an AIP resource name, so it carries no resource_reference (the same applies to every other guid field in this file). |
| page_size | [int32](#int32) |  | The maximum number of databases to return. The service may return fewer than this value. If unspecified, at most 10 databases will be returned. The maximum value is 1000; values above 1000 will be coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous `ListMetadata` call. Provide this to retrieve the subsequent page.

When paginating, all other parameters provided to `ListMetadata` must match the call that provided the page token.

When meta_type is unset the response groups the rows by type and page_size applies to each group separately. |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) | optional | the type of metadata |






<a name="metaxisdata-v1-ManualSQL"></a>

### ManualSQL



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The resource name. Format: instances/{instance}/databases/{database}/manualSqls/{manual_sql} |
| guid | [string](#string) |  | The globally unique metadata GUID. |
| title | [string](#string) |  |  |
| schema_name | [string](#string) |  |  |
| comment | [string](#string) |  |  |
| sql_text | [string](#string) |  |  |
| tags | [string](#string) | repeated |  |
| attributes | [ManualSQL.AttributesEntry](#metaxisdata-v1-ManualSQL-AttributesEntry) | repeated |  |
| created_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| updated_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="metaxisdata-v1-ManualSQL-AttributesEntry"></a>

### ManualSQL.AttributesEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [string](#string) |  |  |






<a name="metaxisdata-v1-ManualSQLMetadata"></a>

### ManualSQLMetadata
ManualSQLMetadata is the metadata for a user-maintained SQL definition.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| manual_sql_id | [string](#string) |  |  |
| name | [string](#string) |  |  |
| title | [string](#string) |  |  |
| comment | [string](#string) |  |  |
| sql_text | [string](#string) |  |  |
| tags | [string](#string) | repeated |  |
| attributes | [ManualSQLMetadata.AttributesEntry](#metaxisdata-v1-ManualSQLMetadata-AttributesEntry) | repeated |  |
| schema_name | [string](#string) |  |  |
| instance_resource | [string](#string) |  | Format: instances/{instance} |
| database_name | [string](#string) |  |  |






<a name="metaxisdata-v1-ManualSQLMetadata-AttributesEntry"></a>

### ManualSQLMetadata.AttributesEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [string](#string) |  |  |






<a name="metaxisdata-v1-MaterializedViewMetadata"></a>

### MaterializedViewMetadata
MaterializedViewMetadata is the metadata for materialized views.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the materialized view. |
| definition | [string](#string) |  | The definition is the definition of a view. |
| comment | [string](#string) |  | The comment is the comment of a view. |
| dependency_columns | [DependencyColumn](#metaxisdata-v1-DependencyColumn) | repeated | The list of dependency columns of the view. |
| columns | [ColumnMetadata](#metaxisdata-v1-ColumnMetadata) | repeated | The ordered list of columns in the materialized view. |
| indexes | [IndexMetadata](#metaxisdata-v1-IndexMetadata) | repeated | The list of indexes in the materialized view. |
| skip_dump | [bool](#bool) |  |  |






<a name="metaxisdata-v1-MetadataFieldChange"></a>

### MetadataFieldChange



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| field | [string](#string) |  |  |
| display_name | [string](#string) |  |  |
| before | [string](#string) |  |  |
| after | [string](#string) |  |  |






<a name="metaxisdata-v1-MetadataHistoryChangeGroup"></a>

### MetadataHistoryChangeGroup



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| section | [MetadataHistorySection](#metaxisdata-v1-MetadataHistorySection) |  |  |
| changes | [MetadataHistoryChangeItem](#metaxisdata-v1-MetadataHistoryChangeItem) | repeated |  |






<a name="metaxisdata-v1-MetadataHistoryChangeItem"></a>

### MetadataHistoryChangeItem



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| section | [MetadataHistorySection](#metaxisdata-v1-MetadataHistorySection) |  |  |
| operation | [MetadataHistoryOperation](#metaxisdata-v1-MetadataHistoryOperation) |  |  |
| key | [string](#string) |  |  |
| display_name | [string](#string) |  |  |
| summary | [string](#string) |  |  |
| field_changes | [MetadataFieldChange](#metaxisdata-v1-MetadataFieldChange) | repeated |  |
| before | [MetadataHistoryChildSnapshot](#metaxisdata-v1-MetadataHistoryChildSnapshot) |  |  |
| after | [MetadataHistoryChildSnapshot](#metaxisdata-v1-MetadataHistoryChildSnapshot) |  |  |






<a name="metaxisdata-v1-MetadataHistoryChildSnapshot"></a>

### MetadataHistoryChildSnapshot



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| column_metadata | [ColumnMetadata](#metaxisdata-v1-ColumnMetadata) |  |  |
| index_metadata | [IndexMetadata](#metaxisdata-v1-IndexMetadata) |  |  |
| foreign_key_metadata | [ForeignKeyMetadata](#metaxisdata-v1-ForeignKeyMetadata) |  |  |
| check_constraint_metadata | [CheckConstraintMetadata](#metaxisdata-v1-CheckConstraintMetadata) |  |  |
| partition_metadata | [TablePartitionMetadata](#metaxisdata-v1-TablePartitionMetadata) |  |  |
| trigger_metadata | [TriggerMetadata](#metaxisdata-v1-TriggerMetadata) |  |  |
| rule_metadata | [RuleMetadata](#metaxisdata-v1-RuleMetadata) |  |  |






<a name="metaxisdata-v1-MetadataHistoryEvent"></a>

### MetadataHistoryEvent



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| entry | [MetadataHistoryTimelineEntry](#metaxisdata-v1-MetadataHistoryTimelineEntry) |  |  |
| before_metadata | [StoredMetadata](#metaxisdata-v1-StoredMetadata) |  |  |
| after_metadata | [StoredMetadata](#metaxisdata-v1-StoredMetadata) |  |  |
| change_groups | [MetadataHistoryChangeGroup](#metaxisdata-v1-MetadataHistoryChangeGroup) | repeated |  |






<a name="metaxisdata-v1-MetadataHistorySectionChangeCount"></a>

### MetadataHistorySectionChangeCount



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| section | [MetadataHistorySection](#metaxisdata-v1-MetadataHistorySection) |  |  |
| added | [int32](#int32) |  |  |
| updated | [int32](#int32) |  |  |
| removed | [int32](#int32) |  |  |






<a name="metaxisdata-v1-MetadataHistoryTimelineEntry"></a>

### MetadataHistoryTimelineEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| guid | [string](#string) |  |  |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| event_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| valid_from | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| valid_to | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| operation | [MetadataHistoryOperation](#metaxisdata-v1-MetadataHistoryOperation) |  |  |
| summary | [string](#string) |  |  |
| section_changes | [MetadataHistorySectionChangeCount](#metaxisdata-v1-MetadataHistorySectionChangeCount) | repeated |  |






<a name="metaxisdata-v1-MetadataResponse"></a>

### MetadataResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| types_stored_metadata | [MetadataResponse.Metadata](#metaxisdata-v1-MetadataResponse-Metadata) | repeated | The list of stored metadata. |






<a name="metaxisdata-v1-MetadataResponse-Metadata"></a>

### MetadataResponse.Metadata



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| list | [StoredMetadata](#metaxisdata-v1-StoredMetadata) | repeated |  |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="metaxisdata-v1-MetadataSchemaString"></a>

### MetadataSchemaString
MetadataSchemaString is the schema define for metadata.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| schema | [string](#string) |  | The schema dump from metadata. |






<a name="metaxisdata-v1-ProcedureMetadata"></a>

### ProcedureMetadata
ProcedureMetadata is the metadata for procedures.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the procedure. |
| definition | [string](#string) |  | The definition is the definition of a procedure. |
| signature | [string](#string) |  | The signature is the name with the number and type of input arguments the function takes. |
| character_set_client | [string](#string) |  | MySQL specific metadata. |
| collation_connection | [string](#string) |  |  |
| database_collation | [string](#string) |  |  |
| sql_mode | [string](#string) |  |  |
| comment | [string](#string) |  |  |
| skip_dump | [bool](#bool) |  |  |






<a name="metaxisdata-v1-RuleMetadata"></a>

### RuleMetadata
RuleMetadata is the metadata for PostgreSQL rules.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the rule. |
| event | [string](#string) |  | The event type of the rule: SELECT, INSERT, UPDATE, or DELETE. |
| condition | [string](#string) |  | The WHERE condition of the rule (optional). |
| action | [string](#string) |  | The command(s) to execute when the rule fires. |
| is_instead | [bool](#bool) |  | The is_instead indicates whether this is an INSTEAD rule. |
| is_enabled | [bool](#bool) |  | The is_enabled indicates whether the rule is enabled. |
| definition | [string](#string) |  | The full CREATE RULE statement. |






<a name="metaxisdata-v1-SchemaMetadata"></a>

### SchemaMetadata
SchemaMetadata is the metadata for schemas.
This is the concept of schema in Postgres, but it&#39;s a no-op for MySQL.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The schema name. It is an empty string for databases without such concept such as MySQL. |
| tables | [TableMetadata](#metaxisdata-v1-TableMetadata) | repeated | The list of tables in a schema. |
| external_tables | [ExternalTableMetadata](#metaxisdata-v1-ExternalTableMetadata) | repeated | The list of external tables in a schema. |
| views | [ViewMetadata](#metaxisdata-v1-ViewMetadata) | repeated | The list of views in a schema. |
| functions | [FunctionMetadata](#metaxisdata-v1-FunctionMetadata) | repeated | The list of functions in a schema. |
| procedures | [ProcedureMetadata](#metaxisdata-v1-ProcedureMetadata) | repeated | The list of procedures in a schema. |
| materialized_views | [MaterializedViewMetadata](#metaxisdata-v1-MaterializedViewMetadata) | repeated | The list of materialized views in a schema. |
| sequences | [SequenceMetadata](#metaxisdata-v1-SequenceMetadata) | repeated | The list of sequences in a schema. |
| owner | [string](#string) |  |  |
| comment | [string](#string) |  |  |
| events | [EventMetadata](#metaxisdata-v1-EventMetadata) | repeated |  |
| enum_types | [EnumTypeMetadata](#metaxisdata-v1-EnumTypeMetadata) | repeated |  |
| skip_dump | [bool](#bool) |  |  |






<a name="metaxisdata-v1-SearchManualSQLRequest"></a>

### SearchManualSQLRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: instances/{instance}/databases/{database} |
| query | [string](#string) |  | Keyword search against the indexed search document. First phase supports token-based full-text matching only. |
| page_size | [int32](#int32) |  |  |
| page_token | [string](#string) |  |  |
| tags | [string](#string) | repeated | Exact-match tags for filtering. |
| schema_name | [string](#string) |  | Optional schema context filter. Empty means all schemas. |






<a name="metaxisdata-v1-SearchManualSQLResponse"></a>

### SearchManualSQLResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| manual_sqls | [ManualSQL](#metaxisdata-v1-ManualSQL) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-SearchMetadataRequest"></a>

### SearchMetadataRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent_guid_prefix | [string](#string) | optional | Optional metadata prefixes to search for. database: &#34;instance_100;database3&#34; table: &#34;instance_1;db2;schema3;table4&#34; |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) | optional | the type of metadata |
| search_str | [string](#string) |  | the search string |
| page_size | [int32](#int32) |  | The maximum number of results to return. If unspecified, at most 50 results will be returned. The maximum value is 1000; values above 1000 will be coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous `SearchMetadata` call. Provide this to retrieve the subsequent page. |






<a name="metaxisdata-v1-SearchMetadataResponse"></a>

### SearchMetadataResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| results | [SearchMetadataResult](#metaxisdata-v1-SearchMetadataResult) | repeated | The search results. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="metaxisdata-v1-SearchMetadataResult"></a>

### SearchMetadataResult



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| guid | [string](#string) |  | The GUID of found metadata, e.g. &#34;instance_1;db2;schema3;table4&#34;. |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  | The type of the metadata. |
| metadata | [StoredMetadata](#metaxisdata-v1-StoredMetadata) |  | The metadata content. |






<a name="metaxisdata-v1-SequenceMetadata"></a>

### SequenceMetadata



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of a sequence. |
| data_type | [string](#string) |  | The data type of a sequence. |
| start | [string](#string) |  | The start value of a sequence. |
| min_value | [string](#string) |  | The minimum value of a sequence. |
| max_value | [string](#string) |  | The maximum value of a sequence. |
| increment | [string](#string) |  | The increment value of a sequence. |
| cycle | [bool](#bool) |  | Whether the sequence cycles. |
| cache_size | [string](#string) |  | Cache size of a sequence. |
| last_value | [string](#string) |  | The last value of a sequence. |
| owner_table | [string](#string) |  | The table that owns the sequence. |
| owner_column | [string](#string) |  | The column that owns the sequence. |
| comment | [string](#string) |  |  |
| skip_dump | [bool](#bool) |  |  |






<a name="metaxisdata-v1-SpatialIndexConfig"></a>

### SpatialIndexConfig
SpatialIndexConfig is the configuration of a spatial index.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| method | [string](#string) |  | The index method, such as &#34;SPATIAL&#34; or &#34;GIST&#34;. |
| tessellation | [TessellationConfig](#metaxisdata-v1-TessellationConfig) |  | The tessellation configuration. (SQL Server specific). |
| storage | [StorageConfig](#metaxisdata-v1-StorageConfig) |  | The storage and performance parameters. |
| dimensional | [DimensionalConfig](#metaxisdata-v1-DimensionalConfig) |  | The dimensional parameters. |
| engine_specific | [SpatialIndexConfig.EngineSpecificEntry](#metaxisdata-v1-SpatialIndexConfig-EngineSpecificEntry) | repeated | Engine specific parameters. |






<a name="metaxisdata-v1-SpatialIndexConfig-EngineSpecificEntry"></a>

### SpatialIndexConfig.EngineSpecificEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [string](#string) |  |  |






<a name="metaxisdata-v1-StorageConfig"></a>

### StorageConfig
StorageConfig holds storage and performance parameters of an index.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| fillfactor | [int32](#int32) |  | PostgreSQL parameters. |
| buffering | [string](#string) |  |  |
| tablespace | [string](#string) |  | Oracle parameters. |
| work_tablespace | [string](#string) |  |  |
| sdo_level | [int32](#int32) |  |  |
| commit_interval | [int32](#int32) |  |  |
| pad_index | [bool](#bool) |  | SQL Server parameters. |
| sort_in_tempdb | [string](#string) |  |  |
| drop_existing | [bool](#bool) |  |  |
| online | [bool](#bool) |  |  |
| allow_row_locks | [bool](#bool) |  |  |
| allow_page_locks | [bool](#bool) |  |  |
| maxdop | [int32](#int32) |  |  |
| data_compression | [string](#string) |  |  |






<a name="metaxisdata-v1-StoredMetadata"></a>

### StoredMetadata
StoredMetadata is the v1 view of one meta_registry_resource row.

OpenLineage registry rows (store.MetaType_OPENLINEAGE) have no v1
representation: they are internal summaries of ingested events, and the
supported way to read them is the OpenLineageService resources. They are
filtered out of ListMetadata/GetMetadata/SearchMetadata rather than
serialized as an empty StoredMetadata.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| database_schema_metadata | [DatabaseSchemaMetadata](#metaxisdata-v1-DatabaseSchemaMetadata) |  |  |
| schema_metadata | [SchemaMetadata](#metaxisdata-v1-SchemaMetadata) |  |  |
| table_metadata | [TableMetadata](#metaxisdata-v1-TableMetadata) |  |  |
| external_table_metadata | [ExternalTableMetadata](#metaxisdata-v1-ExternalTableMetadata) |  |  |
| view_metadata | [ViewMetadata](#metaxisdata-v1-ViewMetadata) |  |  |
| materialized_view_metadata | [MaterializedViewMetadata](#metaxisdata-v1-MaterializedViewMetadata) |  |  |
| function_metadata | [FunctionMetadata](#metaxisdata-v1-FunctionMetadata) |  |  |
| procedure_metadata | [ProcedureMetadata](#metaxisdata-v1-ProcedureMetadata) |  |  |
| sequence_metadata | [SequenceMetadata](#metaxisdata-v1-SequenceMetadata) |  |  |
| manual_sql_metadata | [ManualSQLMetadata](#metaxisdata-v1-ManualSQLMetadata) |  |  |
| column_metadata | [ColumnMetadata](#metaxisdata-v1-ColumnMetadata) |  |  |
| application_sql_metadata | [ApplicationSQLMetadata](#metaxisdata-v1-ApplicationSQLMetadata) |  |  |
| guid | [string](#string) |  | The globally unique metadata GUID of this object, e.g. &#34;instance_1;db2;schema3;table4&#34;. It is what ListMetadata results are addressed by in GetMetadata, GetSchemaString and the lineage methods. |






<a name="metaxisdata-v1-SyncDatabaseRequest"></a>

### SyncDatabaseRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the database to sync. Format: instances/{instance}/databases/{database} |






<a name="metaxisdata-v1-SyncDatabaseResponse"></a>

### SyncDatabaseResponse







<a name="metaxisdata-v1-TableMetadata"></a>

### TableMetadata
TableMetadata is the metadata for tables.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the table. |
| columns | [ColumnMetadata](#metaxisdata-v1-ColumnMetadata) | repeated | The columns is the ordered list of columns in a table. |
| indexes | [IndexMetadata](#metaxisdata-v1-IndexMetadata) | repeated | The indexes is the list of indexes in a table. |
| engine | [string](#string) |  | The engine is the engine of a table. |
| collation | [string](#string) |  | The collation is the collation of a table. |
| charset | [string](#string) |  | The character set of the table. |
| row_count | [int64](#int64) |  | The row_count is the estimated number of rows of a table. |
| data_size | [int64](#int64) |  | The data_size is the estimated data size of a table. |
| index_size | [int64](#int64) |  | The index_size is the estimated index size of a table. |
| data_free | [int64](#int64) |  | The data_free is the estimated free data size of a table. |
| create_options | [string](#string) |  | The create_options is the create option of a table. |
| comment | [string](#string) |  | The comment is the comment of a table. classification and user_comment is parsed from the comment. |
| user_comment | [string](#string) |  | The user_comment is the user comment of a table parsed from the comment. |
| foreign_keys | [ForeignKeyMetadata](#metaxisdata-v1-ForeignKeyMetadata) | repeated | The foreign_keys is the list of foreign keys in a table. |
| partitions | [TablePartitionMetadata](#metaxisdata-v1-TablePartitionMetadata) | repeated | The partitions is the list of partitions in a table. |
| check_constraints | [CheckConstraintMetadata](#metaxisdata-v1-CheckConstraintMetadata) | repeated | The check_constraints is the list of check constraints in a table. |
| owner | [string](#string) |  |  |
| sorting_keys | [string](#string) | repeated | The sorting_keys is a tuple of column names or arbitrary expressions. ClickHouse specific field. Reference: https://clickhouse.com/docs/en/engines/table-engines/mergetree-family/mergetree#order_by |
| triggers | [TriggerMetadata](#metaxisdata-v1-TriggerMetadata) | repeated |  |
| skip_dump | [bool](#bool) |  |  |
| rules | [RuleMetadata](#metaxisdata-v1-RuleMetadata) | repeated | The rules is the list of rules in a table (PostgreSQL specific). |
| sharding_info | [string](#string) |  | https://docs.pingcap.com/tidb/stable/information-schema-tables/ |
| primary_key_type | [string](#string) |  | https://docs.pingcap.com/tidb/stable/clustered-indexes/#clustered-indexes CLUSTERED or NONCLUSTERED. |
| exclude_constraints | [ExcludeConstraintMetadata](#metaxisdata-v1-ExcludeConstraintMetadata) | repeated | The exclude_constraints is the list of EXCLUDE constraints in a table (PostgreSQL specific). |






<a name="metaxisdata-v1-TablePartitionMetadata"></a>

### TablePartitionMetadata
TablePartitionMetadata is the metadata for table partitions.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the table partition. |
| type | [TablePartitionMetadata.Type](#metaxisdata-v1-TablePartitionMetadata-Type) |  | The type of a table partition. |
| expression | [string](#string) |  | The expression is the expression of a table partition. For PostgreSQL, the expression is the text of {FOR VALUES partition_bound_spec}, see https://www.postgresql.org/docs/current/sql-createtable.html. For MySQL, the expression is the `expr` or `column_list` of the following syntax. PARTITION BY { [LINEAR] HASH(expr) | [LINEAR] KEY [ALGORITHM={1 | 2}] (column_list) | RANGE{(expr) | COLUMNS(column_list)} | LIST{(expr) | COLUMNS(column_list)} }. |
| value | [string](#string) |  | The value is the value of a table partition. For MySQL, the value is for RANGE and LIST partition types, - For a RANGE partition, it contains the value set in the partition&#39;s VALUES LESS THAN clause, which can be either an integer or MAXVALUE. - For a LIST partition, this column contains the values defined in the partition&#39;s VALUES IN clause, which is a list of comma-separated integer values. - For others, it&#39;s an empty string. |
| use_default | [string](#string) |  | The use_default is whether the users use the default partition, it stores the different value for different database engines. For MySQL, it&#39;s [INT] type, 0 means not use default partition, otherwise, it&#39;s equals to number in syntax [SUB]PARTITION {number}. |
| subpartitions | [TablePartitionMetadata](#metaxisdata-v1-TablePartitionMetadata) | repeated | The subpartitions is the list of subpartitions in a table partition. |
| indexes | [IndexMetadata](#metaxisdata-v1-IndexMetadata) | repeated |  |
| check_constraints | [CheckConstraintMetadata](#metaxisdata-v1-CheckConstraintMetadata) | repeated |  |
| exclude_constraints | [ExcludeConstraintMetadata](#metaxisdata-v1-ExcludeConstraintMetadata) | repeated |  |






<a name="metaxisdata-v1-TessellationConfig"></a>

### TessellationConfig
TessellationConfig is the tessellation configuration of a spatial index.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| scheme | [string](#string) |  | The tessellation scheme, such as GEOMETRY_GRID or GEOGRAPHY_GRID. |
| bounding_box | [BoundingBox](#metaxisdata-v1-BoundingBox) |  | The bounding box. (SQL Server specific). |
| grid_levels | [GridLevel](#metaxisdata-v1-GridLevel) | repeated | The grid levels. (SQL Server specific). |
| cells_per_object | [int32](#int32) |  | The number of cells per object. (SQL Server specific). |






<a name="metaxisdata-v1-TriggerMetadata"></a>

### TriggerMetadata



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the trigger. |
| event | [string](#string) |  | The event that triggers this action, such as INSERT, UPDATE, DELETE, or TRUNCATE. |
| timing | [string](#string) |  | The timing of when the trigger fires, such as BEFORE or AFTER. |
| body | [string](#string) |  | The body of the trigger. |
| sql_mode | [string](#string) |  |  |
| character_set_client | [string](#string) |  |  |
| collation_connection | [string](#string) |  |  |
| comment | [string](#string) |  |  |
| skip_dump | [bool](#bool) |  |  |






<a name="metaxisdata-v1-UpdateManualSQLRequest"></a>

### UpdateManualSQLRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| manual_sql | [ManualSQL](#metaxisdata-v1-ManualSQL) |  |  |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  |  |






<a name="metaxisdata-v1-ViewMetadata"></a>

### ViewMetadata
ViewMetadata is the metadata for views.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the view. |
| definition | [string](#string) |  | The definition is the definition of a view. |
| comment | [string](#string) |  | The comment is the comment of a view. |
| dependency_columns | [DependencyColumn](#metaxisdata-v1-DependencyColumn) | repeated | The list of dependency columns of a view. |
| columns | [ColumnMetadata](#metaxisdata-v1-ColumnMetadata) | repeated | The ordered list of columns in the view. |
| triggers | [TriggerMetadata](#metaxisdata-v1-TriggerMetadata) | repeated | The list of triggers in the view. |
| skip_dump | [bool](#bool) |  |  |
| rules | [RuleMetadata](#metaxisdata-v1-RuleMetadata) | repeated | The rules is the list of rules in a view (PostgreSQL specific). |





 


<a name="metaxisdata-v1-ColumnMetadata-IdentityGeneration"></a>

### ColumnMetadata.IdentityGeneration


| Name | Number | Description |
| ---- | ------ | ----------- |
| IDENTITY_GENERATION_UNSPECIFIED | 0 |  |
| ALWAYS | 1 |  |
| BY_DEFAULT | 2 |  |



<a name="metaxisdata-v1-GenerationMetadata-Type"></a>

### GenerationMetadata.Type


| Name | Number | Description |
| ---- | ------ | ----------- |
| TYPE_UNSPECIFIED | 0 |  |
| TYPE_VIRTUAL | 1 |  |
| TYPE_STORED | 2 |  |



<a name="metaxisdata-v1-MetaType"></a>

### MetaType


| Name | Number | Description |
| ---- | ------ | ----------- |
| UNSPECIFIED | 0 |  |
| INSTANCE | 1 |  |
| DATABASE | 2 |  |
| SCHEMA | 3 |  |
| TABLE | 4 |  |
| EXTERNAL_TABLE | 16 |  |
| EXTERNAL_DATASET | 17 |  |
| MANUAL_SQL | 18 |  |
| APPLICATION_SQL | 19 |  |
| VIEW | 5 |  |
| MATERIALIZED_VIEW | 6 |  |
| COLUMN | 7 |  |
| INDEX | 8 |  |
| FOREIGN_KEY | 9 |  |
| PROCEDURE | 10 |  |
| FUNCTION | 11 |  |
| SEQUENCE | 12 |  |
| OPENLINEAGE | 100 | OPENLINEAGE marks meta registry rows that back the OpenLineage service. See StoredMetadata for why these rows are not returned by the metadata methods. |



<a name="metaxisdata-v1-MetadataHistoryOperation"></a>

### MetadataHistoryOperation


| Name | Number | Description |
| ---- | ------ | ----------- |
| METADATA_HISTORY_OPERATION_UNSPECIFIED | 0 |  |
| METADATA_HISTORY_OPERATION_CREATED | 1 |  |
| METADATA_HISTORY_OPERATION_UPDATED | 2 |  |
| METADATA_HISTORY_OPERATION_DELETED | 3 |  |



<a name="metaxisdata-v1-MetadataHistorySection"></a>

### MetadataHistorySection


| Name | Number | Description |
| ---- | ------ | ----------- |
| METADATA_HISTORY_SECTION_UNSPECIFIED | 0 |  |
| METADATA_HISTORY_SECTION_SELF | 1 |  |
| METADATA_HISTORY_SECTION_COLUMN | 2 |  |
| METADATA_HISTORY_SECTION_INDEX | 3 |  |
| METADATA_HISTORY_SECTION_FOREIGN_KEY | 4 |  |
| METADATA_HISTORY_SECTION_CHECK_CONSTRAINT | 5 |  |
| METADATA_HISTORY_SECTION_PARTITION | 6 |  |
| METADATA_HISTORY_SECTION_TRIGGER | 7 |  |
| METADATA_HISTORY_SECTION_RULE | 8 |  |
| METADATA_HISTORY_SECTION_TAG | 9 |  |
| METADATA_HISTORY_SECTION_ATTRIBUTE | 10 |  |



<a name="metaxisdata-v1-TablePartitionMetadata-Type"></a>

### TablePartitionMetadata.Type
The type is the type of a table partition. Some database engines may not
support all types. Only available for the following database engines now:
MySQL: RANGE, RANGE COLUMNS, LIST, LIST COLUMNS, HASH, LINEAR HASH, KEY,
LINEAR_KEY
(https://dev.mysql.com/doc/refman/8.0/en/partitioning-types.html) TiDB:
RANGE, RANGE COLUMNS, LIST, LIST COLUMNS, HASH, KEY PostgreSQL: RANGE,
LIST, HASH (https://www.postgresql.org/docs/current/ddl-partitioning.html)

| Name | Number | Description |
| ---- | ------ | ----------- |
| TYPE_UNSPECIFIED | 0 |  |
| RANGE | 1 |  |
| RANGE_COLUMNS | 2 |  |
| LIST | 3 |  |
| LIST_COLUMNS | 4 |  |
| HASH | 5 |  |
| LINEAR_HASH | 6 |  |
| KEY | 7 |  |
| LINEAR_KEY | 8 |  |


 

 


<a name="metaxisdata-v1-DatabaseService"></a>

### DatabaseService


| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| SyncDatabase | [SyncDatabaseRequest](#metaxisdata-v1-SyncDatabaseRequest) | [SyncDatabaseResponse](#metaxisdata-v1-SyncDatabaseResponse) |  |
| ListDatabases | [ListDatabasesRequest](#metaxisdata-v1-ListDatabasesRequest) | [ListDatabasesResponse](#metaxisdata-v1-ListDatabasesResponse) |  |
| ListMetadata | [ListMetadataRequest](#metaxisdata-v1-ListMetadataRequest) | [MetadataResponse](#metaxisdata-v1-MetadataResponse) |  |
| GetMetadata | [GetMetadataRequest](#metaxisdata-v1-GetMetadataRequest) | [GetMetadataResponse](#metaxisdata-v1-GetMetadataResponse) |  |
| ListMetadataHistory | [ListMetadataHistoryRequest](#metaxisdata-v1-ListMetadataHistoryRequest) | [ListMetadataHistoryResponse](#metaxisdata-v1-ListMetadataHistoryResponse) |  |
| GetMetadataHistoryEvent | [GetMetadataHistoryEventRequest](#metaxisdata-v1-GetMetadataHistoryEventRequest) | [MetadataHistoryEvent](#metaxisdata-v1-MetadataHistoryEvent) |  |
| SearchMetadata | [SearchMetadataRequest](#metaxisdata-v1-SearchMetadataRequest) | [SearchMetadataResponse](#metaxisdata-v1-SearchMetadataResponse) |  |
| GetSchemaString | [GetSchemaStringRequest](#metaxisdata-v1-GetSchemaStringRequest) | [MetadataSchemaString](#metaxisdata-v1-MetadataSchemaString) | Generates schema DDL for a database object. |
| DiffMetadata | [DiffMetadataRequest](#metaxisdata-v1-DiffMetadataRequest) | [DiffMetadataResponse](#metaxisdata-v1-DiffMetadataResponse) | Computes the schema diff and migration DDL between two metadata versions. |
| CreateManualSQL | [CreateManualSQLRequest](#metaxisdata-v1-CreateManualSQLRequest) | [ManualSQL](#metaxisdata-v1-ManualSQL) |  |
| GetManualSQL | [GetManualSQLRequest](#metaxisdata-v1-GetManualSQLRequest) | [ManualSQL](#metaxisdata-v1-ManualSQL) |  |
| ListManualSQLs | [ListManualSQLsRequest](#metaxisdata-v1-ListManualSQLsRequest) | [ListManualSQLsResponse](#metaxisdata-v1-ListManualSQLsResponse) |  |
| SearchManualSQL | [SearchManualSQLRequest](#metaxisdata-v1-SearchManualSQLRequest) | [SearchManualSQLResponse](#metaxisdata-v1-SearchManualSQLResponse) |  |
| UpdateManualSQL | [UpdateManualSQLRequest](#metaxisdata-v1-UpdateManualSQLRequest) | [ManualSQL](#metaxisdata-v1-ManualSQL) |  |
| DeleteManualSQL | [DeleteManualSQLRequest](#metaxisdata-v1-DeleteManualSQLRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) |  |

 



<a name="v1_explain_sql_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/explain_sql_service.proto



<a name="metaxisdata-v1-ExplainSQLMetadata"></a>

### ExplainSQLMetadata



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| summary | [string](#string) |  |  |
| provider | [string](#string) |  |  |
| model | [string](#string) |  |  |
| cache_key | [string](#string) |  |  |
| from_cache | [bool](#bool) |  |  |
| cache_created_at | [string](#string) |  |  |






<a name="metaxisdata-v1-ExplainSQLProgress"></a>

### ExplainSQLProgress



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| type | [string](#string) |  |  |
| turn | [int32](#int32) |  |  |
| tool_name | [string](#string) |  |  |
| tool_input | [string](#string) |  |  |
| tool_output | [string](#string) |  |  |
| tool_error | [string](#string) |  |  |






<a name="metaxisdata-v1-ExplainSQLRequest"></a>

### ExplainSQLRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| meta_guid | [string](#string) |  |  |
| sql_text | [string](#string) |  |  |
| force_regenerate | [bool](#bool) |  |  |
| provider_name | [string](#string) |  | The provider profile to explain with, as a profile resource name (&#34;llm-provider-profiles/{id}&#34;). Set together with model; both empty means the server&#39;s default, the first model the workspace allowlist admits. |
| scope_prefix | [string](#string) |  |  |
| model | [string](#string) |  | The model to explain with, as the provider profile records it. Set together with provider_name. |






<a name="metaxisdata-v1-ExplainSQLResponse"></a>

### ExplainSQLResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| content | [string](#string) |  |  |
| metadata | [ExplainSQLMetadata](#metaxisdata-v1-ExplainSQLMetadata) |  |  |
| progress | [ExplainSQLProgress](#metaxisdata-v1-ExplainSQLProgress) |  |  |





 

 

 


<a name="metaxisdata-v1-ExplainSQLService"></a>

### ExplainSQLService


| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| ExplainSQL | [ExplainSQLRequest](#metaxisdata-v1-ExplainSQLRequest) | [ExplainSQLResponse](#metaxisdata-v1-ExplainSQLResponse) stream |  |

 



<a name="v1_report_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/report_service.proto



<a name="metaxisdata-v1-CreateReportCommentRequest"></a>

### CreateReportCommentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}/reports/{report} |
| message_body | [string](#string) |  | The comment text, at most 10,000 characters. |
| anchor | [ReportAnchor](#metaxisdata-v1-ReportAnchor) |  | Required on a thread root; omitted on a reply. |
| reply_to | [string](#string) |  | Format: workspaces/{workspace}/reports/{report}/comments/{comment}; set to answer an existing thread. A reply to a reply is refused. |






<a name="metaxisdata-v1-CreateReportShareLinkRequest"></a>

### CreateReportShareLinkRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| report | [string](#string) |  | Format: workspaces/{workspace}/reports/{report} |
| expires_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the link stops working; unset means it does not expire. The workspace settings may cap the accepted lifetime. |






<a name="metaxisdata-v1-CreateReportShareLinkResponse"></a>

### CreateReportShareLinkResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| token | [string](#string) |  | The public link token. It is returned exactly once and is redacted from the audit ledger by field name. |
| report | [Report](#metaxisdata-v1-Report) |  |  |






<a name="metaxisdata-v1-DeleteReportCommentRequest"></a>

### DeleteReportCommentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/reports/{report}/comments/{comment} |






<a name="metaxisdata-v1-DeleteReportRequest"></a>

### DeleteReportRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/reports/{report} |






<a name="metaxisdata-v1-GetReportContentRequest"></a>

### GetReportContentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/reports/{report} |






<a name="metaxisdata-v1-GetReportContentResponse"></a>

### GetReportContentResponse
GetReportContentResponse carries the exact stored bytes. A report is bounded
by the format&#39;s content limit, so one unary response is enough.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| content | [bytes](#bytes) |  |  |
| content_type | [string](#string) |  |  |
| sha256 | [string](#string) |  |  |






<a name="metaxisdata-v1-GetReportRequest"></a>

### GetReportRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/reports/{report} |






<a name="metaxisdata-v1-GetSharedReportContentRequest"></a>

### GetSharedReportContentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| token | [string](#string) |  |  |






<a name="metaxisdata-v1-GetSharedReportContentResponse"></a>

### GetSharedReportContentResponse
GetSharedReportContentResponse carries the linked report&#39;s exact bytes.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| content | [bytes](#bytes) |  |  |
| content_type | [string](#string) |  |  |






<a name="metaxisdata-v1-GetSharedReportRequest"></a>

### GetSharedReportRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| token | [string](#string) |  | The public link token. It is a POST-body field so it never reaches a URL. |






<a name="metaxisdata-v1-ListReportCommentsRequest"></a>

### ListReportCommentsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}/reports/{report} |
| page_size | [int32](#int32) |  |  |
| page_token | [string](#string) |  |  |
| include_resolved | [bool](#bool) |  | False lists only open threads; a resolved thread stays open in this list only when this is true. |






<a name="metaxisdata-v1-ListReportCommentsResponse"></a>

### ListReportCommentsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| comments | [ReportComment](#metaxisdata-v1-ReportComment) | repeated | All roots of the page newest first, then every reply of those roots in creation order; a reply names its root through parent. |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListReportShareCandidatesRequest"></a>

### ListReportShareCandidatesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| query | [string](#string) |  | A case-insensitive name search; empty returns the first page. |
| page_size | [int32](#int32) |  | The bounded prefix search returns at most this many candidates and has no page token by design: narrow the query instead of paging a directory. |






<a name="metaxisdata-v1-ListReportShareCandidatesResponse"></a>

### ListReportShareCandidatesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| candidates | [ReportShareCandidate](#metaxisdata-v1-ReportShareCandidate) | repeated |  |






<a name="metaxisdata-v1-ListReportsRequest"></a>

### ListReportsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| page_size | [int32](#int32) |  |  |
| page_token | [string](#string) |  | An opaque offset token from a previous response. |
| view | [ReportListView](#metaxisdata-v1-ReportListView) |  | UNSPECIFIED behaves as OWNED for a member and ALL for an administrator. |
| agent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent}; required for REPORT_LIST_VIEW_AGENT. |
| search | [string](#string) |  | A case-insensitive title search, optional. |
| start_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Only reports created at or after this time. |
| end_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Only reports created before this time. |






<a name="metaxisdata-v1-ListReportsResponse"></a>

### ListReportsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| reports | [Report](#metaxisdata-v1-Report) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-Report"></a>

### Report
Report is one durable document an agent published.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/reports/{report} |
| title | [string](#string) |  |  |
| summary | [string](#string) |  | A short summary for the list and the card; may be empty. |
| format | [ReportFormat](#metaxisdata-v1-ReportFormat) |  |  |
| size_bytes | [int64](#int64) |  |  |
| sha256 | [string](#string) |  | Lowercase hex SHA-256 of the stored bytes. |
| source | [ReportSource](#metaxisdata-v1-ReportSource) |  |  |
| agent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent}; empty for a report that does not belong to an agent. |
| owner | [string](#string) |  | Format: users/{id}; the owner the report was published for. |
| owner_display_name | [string](#string) |  | The owner&#39;s display name, for surfaces that cannot read the user directory. |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| period_start | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The covered period, for a patrol or export report; unset otherwise. |
| period_end | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| viewer_permissions | [string](#string) | repeated | What the caller may do with this report, as the closed set of action short names the API uses for reports: read, comment, manage, manageAll. Derived from the object decision, never from the workspace baseline. |
| sharing | [ReportSharing](#metaxisdata-v1-ReportSharing) |  | Present only for the owner and administrators; another reader sees only shared_with_you. |
| shared_with_you | [bool](#bool) |  | True when this report reached the caller through a share or workspace visibility rather than ownership. |
| comment_count | [int32](#int32) |  | How many comment threads and replies the report has, deleted ones excluded. |
| unresolved_comment_count | [int32](#int32) |  | How many of the report&#39;s threads are still open. |
| deleted | [bool](#bool) |  | True for a deleted report projected into a conversation card as a tombstone. Every other read refuses a deleted report with NotFound. |






<a name="metaxisdata-v1-ReportAnchor"></a>

### ReportAnchor
ReportAnchor is where one comment points in the report&#39;s content. The server
validates the kind against the format registry and every field&#39;s size, but it
never interprets a coordinate: the client codec owns selection and location.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| kind | [string](#string) |  | &#34;markdown&#34; or &#34;html&#34;, one of the format&#39;s registered anchor kinds. |
| quote | [string](#string) |  | The normalized selected text, at most 500 characters. |
| section_id | [string](#string) |  | markdown: the id of the heading whose section holds the quote. |
| section_label | [string](#string) |  | markdown: the human label of that section, for example &#34;§ 2 Overview&#34;. |
| block_index | [int32](#int32) |  | markdown: reserved; the codec currently writes 0. |
| char_offset | [int32](#int32) |  | markdown: the selected quote&#39;s character offset in the section&#39;s normalized text. The locate picks the nearest occurrence of the quote, so a selection on the second of two identical sentences highlights the right one. |
| x | [double](#double) |  | html: the selection center in the report document&#39;s content coordinates. |
| y | [double](#double) |  |  |
| path | [string](#string) |  | html: an optional CSS path to the containing element. |






<a name="metaxisdata-v1-ReportComment"></a>

### ReportComment
ReportComment is one anchored comment or one reply in a thread. A comment is
immutable in its anchor: changing the anchor means writing a new comment.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/reports/{report}/comments/{comment} |
| report | [string](#string) |  | Format: workspaces/{workspace}/reports/{report} |
| parent | [string](#string) |  | Format: workspaces/{workspace}/reports/{report}/comments/{comment}; empty for a thread root. |
| author | [string](#string) |  | Format: users/{id}; empty when the account no longer exists. |
| author_display_name | [string](#string) |  |  |
| message_body | [string](#string) |  | The comment text. The field name is the audit redaction contract: it must stay message_body so the permanent ledger never records what was said. |
| anchor | [ReportAnchor](#metaxisdata-v1-ReportAnchor) |  | Where the comment points; empty on a reply, which inherits its thread&#39;s anchor. |
| quoted_text | [string](#string) |  | A short excerpt of the anchored text, for a compact card. |
| resolved | [bool](#bool) |  |  |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| update_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| edited | [bool](#bool) |  | True when the body was edited after it was written. |
| viewer_permissions | [string](#string) | repeated | What the caller may do with this comment, as the closed set of action short names: comment, edit, delete, resolve. The client never guesses from the author or the owner. |






<a name="metaxisdata-v1-ReportFormat"></a>

### ReportFormat
ReportFormat is the report&#39;s format capability: the stored content type and
the viewer a client should use. It is deliberately a value, not an enum in
the report row: a new format is a registry entry, not a schema migration.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| content_type | [string](#string) |  | The MIME content type as stored, for example &#34;text/markdown&#34;. |
| viewer | [ReportViewer](#metaxisdata-v1-ReportViewer) |  | How a client should render it. |
| anchor_kinds | [string](#string) | repeated | The anchor kinds this format&#39;s reader can create, for example &#34;markdown&#34; or &#34;html&#34;. Empty means the report is read-only. |
| max_bytes | [int64](#int64) |  | The format&#39;s hard size ceiling, so a client can refuse a render before it fetches the bytes. |






<a name="metaxisdata-v1-ReportShare"></a>

### ReportShare
ReportShare is one member a report is shared with.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| member | [string](#string) |  | Canonical member string: users/{id} or groups/{email}. |
| member_type | [ReportShareMemberType](#metaxisdata-v1-ReportShareMemberType) |  | The kind of principal the member names, derived from the member prefix. |
| display_name | [string](#string) |  | A display name for the picker; groups use their title. |






<a name="metaxisdata-v1-ReportShareCandidate"></a>

### ReportShareCandidate
ReportShareCandidate is one selectable member.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| member | [string](#string) |  |  |
| member_type | [ReportShareMemberType](#metaxisdata-v1-ReportShareMemberType) |  | The kind of principal the member names. |
| display_name | [string](#string) |  |  |






<a name="metaxisdata-v1-ReportShareLink"></a>

### ReportShareLink
ReportShareLink is the state of a report&#39;s anonymous link. The token itself
is never returned again after creation: this is what the owner sees.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| exists | [bool](#bool) |  | True while a link exists that is neither expired nor revoked. |
| fingerprint | [string](#string) |  | A short fingerprint of the token, so an owner can tell links apart in the UI and an operator can match one in a ledger. It is not a token prefix. |
| expires_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the link stops working; unset means it does not expire. |
| revoked | [bool](#bool) |  | True when the newest link was explicitly revoked. |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="metaxisdata-v1-ReportSharing"></a>

### ReportSharing
ReportSharing is a report&#39;s sharing state. It is returned only to the owner
and administrators.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| shares | [ReportShare](#metaxisdata-v1-ReportShare) | repeated |  |
| workspace_visible | [bool](#bool) |  | True means every signed-in workspace member may read the report. |
| link | [ReportShareLink](#metaxisdata-v1-ReportShareLink) |  | The anonymous public link&#39;s state, when the workspace allows one. |
| public_links_enabled | [bool](#bool) |  | Whether the workspace has public links switched on. The settings page owns the switch; this is the owner-facing read of it. |






<a name="metaxisdata-v1-ResolveReportCommentRequest"></a>

### ResolveReportCommentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/reports/{report}/comments/{comment} |
| resolved | [bool](#bool) |  | True closes the thread; false reopens it. |






<a name="metaxisdata-v1-RevokeReportShareLinkRequest"></a>

### RevokeReportShareLinkRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| report | [string](#string) |  | Format: workspaces/{workspace}/reports/{report} |






<a name="metaxisdata-v1-RevokeReportShareLinkResponse"></a>

### RevokeReportShareLinkResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| report | [Report](#metaxisdata-v1-Report) |  |  |






<a name="metaxisdata-v1-SaveQualityReportRequest"></a>

### SaveQualityReportRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| target_guid | [string](#string) |  | The registry GUID of the target whose report is saved. |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| trend_days | [int32](#int32) |  | The trend window in days; zero means the export default (30), capped at the execution retention (90). |
| title | [string](#string) |  | The report title; empty falls back to a generated one. |
| language | [string](#string) |  | The language the document is rendered in, matching ExportQualityReport. |
| expected_size_bytes | [int64](#int64) |  | The byte size the caller previewed. Nonzero means the save refuses a document that changed since the preview instead of silently storing a different one. |






<a name="metaxisdata-v1-SetReportSharingRequest"></a>

### SetReportSharingRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| report | [string](#string) |  | Format: workspaces/{workspace}/reports/{report} |
| members | [string](#string) | repeated | The complete member list, replacing the current one. Each entry is a canonical users/{id} or groups/{email} string. |
| workspace_visible | [bool](#bool) |  | True shares the report with every signed-in workspace member. |






<a name="metaxisdata-v1-SharedReport"></a>

### SharedReport
SharedReport is the anonymous projection of a report. It is a whitelist, not
a Report: an anonymous reader never learns the resource id, the sharing graph,
the content hash, the agent, or any owner identity beyond a display name.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| title | [string](#string) |  |  |
| summary | [string](#string) |  |  |
| format | [ReportFormat](#metaxisdata-v1-ReportFormat) |  |  |
| size_bytes | [int64](#int64) |  |  |
| owner_display_name | [string](#string) |  | The owner&#39;s display name; never an address or a principal id. |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| period_start | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| period_end | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="metaxisdata-v1-UpdateReportCommentRequest"></a>

### UpdateReportCommentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/reports/{report}/comments/{comment} |
| message_body | [string](#string) |  |  |





 


<a name="metaxisdata-v1-ReportListView"></a>

### ReportListView
ReportListView selects which reports a list returns.

| Name | Number | Description |
| ---- | ------ | ----------- |
| REPORT_LIST_VIEW_UNSPECIFIED | 0 |  |
| REPORT_LIST_VIEW_OWNED | 1 | Reports the caller owns. |
| REPORT_LIST_VIEW_AGENT | 2 | Reports one agent produced; pair it with agent. |
| REPORT_LIST_VIEW_ALL | 3 | Every report in the workspace; only an administrator may use it. |
| REPORT_LIST_VIEW_SHARED | 4 | Reports shared with the caller personally, through a group, or with the whole workspace; excludes the caller&#39;s own reports. |



<a name="metaxisdata-v1-ReportShareMemberType"></a>

### ReportShareMemberType
ReportShareMemberType is the kind of principal a share names. It is a closed
set, so it is an enum rather than the free-form string the API used first.

| Name | Number | Description |
| ---- | ------ | ----------- |
| REPORT_SHARE_MEMBER_TYPE_UNSPECIFIED | 0 |  |
| REPORT_SHARE_MEMBER_TYPE_USER | 1 |  |
| REPORT_SHARE_MEMBER_TYPE_GROUP | 2 |  |



<a name="metaxisdata-v1-ReportSource"></a>

### ReportSource
ReportSource is what produced the report.

| Name | Number | Description |
| ---- | ------ | ----------- |
| REPORT_SOURCE_UNSPECIFIED | 0 |  |
| REPORT_SOURCE_AGENT | 1 | An agent tool published a workspace file. |
| REPORT_SOURCE_SYSTEM | 2 | A server-side generator rendered the document (patrol report, quality export). |
| REPORT_SOURCE_USER | 3 | A person created it. |



<a name="metaxisdata-v1-ReportViewer"></a>

### ReportViewer
ReportViewer is how a client should render the report. A value the client
does not know falls back to REPORT_VIEWER_DOWNLOAD.

| Name | Number | Description |
| ---- | ------ | ----------- |
| REPORT_VIEWER_UNSPECIFIED | 0 |  |
| REPORT_VIEWER_MARKDOWN | 1 |  |
| REPORT_VIEWER_HTML | 2 |  |
| REPORT_VIEWER_DOWNLOAD | 3 |  |


 

 


<a name="metaxisdata-v1-ReportService"></a>

### ReportService
ReportService serves the durable reports an agent publishes to its owner.

A report is an immutable document: a title, a format (content type), the
exact bytes an agent wrote, and the owner it was published for. It has a
stable URL and it outlives the conversation that delivered it. Reading a
report is a bulk read of evidence, so the content RPC is separate from the
metadata read and every method is permission-gated by the reports family.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetReport | [GetReportRequest](#metaxisdata-v1-GetReportRequest) | [Report](#metaxisdata-v1-Report) | Read one report&#39;s metadata. The owner and administrators may read; a caller who may not read the report gets NotFound. |
| ListReports | [ListReportsRequest](#metaxisdata-v1-ListReportsRequest) | [ListReportsResponse](#metaxisdata-v1-ListReportsResponse) | List reports the caller may read. Members see the reports they own; an administrator may list every report in the workspace. |
| GetReportContent | [GetReportContentRequest](#metaxisdata-v1-GetReportContentRequest) | [GetReportContentResponse](#metaxisdata-v1-GetReportContentResponse) | Read one report&#39;s exact bytes. Only a READY, non-deleted report answers; the response is bounded by the format&#39;s content limit. |
| SetReportSharing | [SetReportSharingRequest](#metaxisdata-v1-SetReportSharingRequest) | [Report](#metaxisdata-v1-Report) | Replace a report&#39;s sharing: the member list and the workspace-visible switch. The owner and administrators may share; the write is audited. |
| DeleteReport | [DeleteReportRequest](#metaxisdata-v1-DeleteReportRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Soft-delete one report: it disappears from every read and the conversation card becomes a tombstone. The owner and administrators may delete; sharing links stop working immediately and a maintenance pass reclaims the row and its bytes after a grace window. The write is audited. |
| SaveQualityReport | [SaveQualityReportRequest](#metaxisdata-v1-SaveQualityReportRequest) | [Report](#metaxisdata-v1-Report) | Save one rendered quality report as a durable report, so a target&#39;s evidence can be forwarded and annotated like any other report. It reuses the export read (the target&#39;s own permission) and never changes what ExportQualityReport returns: a retried save deduplicates on the rendered content. The write is audited. |
| ListReportShareCandidates | [ListReportShareCandidatesRequest](#metaxisdata-v1-ListReportShareCandidatesRequest) | [ListReportShareCandidatesResponse](#metaxisdata-v1-ListReportShareCandidatesResponse) | Search the members a report may be shared with. This is the owner-facing picker&#39;s directory read: it returns display names and canonical member strings, never credentials, and is bounded. |
| CreateReportShareLink | [CreateReportShareLinkRequest](#metaxisdata-v1-CreateReportShareLinkRequest) | [CreateReportShareLinkResponse](#metaxisdata-v1-CreateReportShareLinkResponse) | Create or rotate the report&#39;s anonymous public link. The owner and administrators may create one, and only while the workspace allows public links; a second call rotates, so the previous token stops working. The token is returned once and is redacted from the audit ledger. |
| RevokeReportShareLink | [RevokeReportShareLinkRequest](#metaxisdata-v1-RevokeReportShareLinkRequest) | [RevokeReportShareLinkResponse](#metaxisdata-v1-RevokeReportShareLinkResponse) | Revoke the report&#39;s public link. Revoking a link that does not exist is a no-op, so an owner cannot use this call to probe another report. |
| GetSharedReport | [GetSharedReportRequest](#metaxisdata-v1-GetSharedReportRequest) | [SharedReport](#metaxisdata-v1-SharedReport) | Read a public link&#39;s report without a credential. The token travels in the POST body, never in a URL a proxy or access log would record. An invalid, expired or revoked token, a deleted report, and a workspace that has public links switched off all answer NotFound, so the caller learns nothing. |
| GetSharedReportContent | [GetSharedReportContentRequest](#metaxisdata-v1-GetSharedReportContentRequest) | [GetSharedReportContentResponse](#metaxisdata-v1-GetSharedReportContentResponse) | Read a public link&#39;s exact bytes. Authorized by the token only, and bounded like the signed-in content RPC. |
| ListReportComments | [ListReportCommentsRequest](#metaxisdata-v1-ListReportCommentsRequest) | [ListReportCommentsResponse](#metaxisdata-v1-ListReportCommentsResponse) | List one report&#39;s comment threads: newest root first, each with its replies in creation order; the page token continues after the last thread read, so a thread deleted between pages does not shift the next page. Reading needs only the report&#39;s own read rule. |
| CreateReportComment | [CreateReportCommentRequest](#metaxisdata-v1-CreateReportCommentRequest) | [ReportComment](#metaxisdata-v1-ReportComment) | Create one anchored comment or reply. The caller must be able to read the report and the report must have commenting switched on; the write is audited and its text is redacted from the ledger by field name. |
| UpdateReportComment | [UpdateReportCommentRequest](#metaxisdata-v1-UpdateReportCommentRequest) | [ReportComment](#metaxisdata-v1-ReportComment) | Edit one&#39;s own comment inside the edit window. The body is audited and redacted, and an edited comment is marked as edited on every read. |
| DeleteReportComment | [DeleteReportCommentRequest](#metaxisdata-v1-DeleteReportCommentRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Delete one&#39;s own comment; the report&#39;s owner and administrators may delete any comment. The row is a tombstone, so a deleted thread stops being listed. |
| ResolveReportComment | [ResolveReportCommentRequest](#metaxisdata-v1-ResolveReportCommentRequest) | [ReportComment](#metaxisdata-v1-ReportComment) | Resolve or reopen one thread. The thread&#39;s author, the report&#39;s owner and administrators may resolve it; a reply&#39;s author may not. |

 



<a name="v1_llm_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/llm_service.proto



<a name="metaxisdata-v1-CreateLLMProviderProfileRequest"></a>

### CreateLLMProviderProfileRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| profile | [LlmProviderProfile](#metaxisdata-v1-LlmProviderProfile) |  |  |






<a name="metaxisdata-v1-DeleteLLMProviderProfileRequest"></a>

### DeleteLLMProviderProfileRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  |  |






<a name="metaxisdata-v1-FetchLLMModelsRequest"></a>

### FetchLLMModelsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | An existing profile whose stored base URL and API key are used when the request does not carry its own. |
| api_key | [string](#string) |  | Overrides the API key stored on the named profile. |
| provider_type | [LLMProviderType](#metaxisdata-v1-LLMProviderType) |  |  |
| base_url | [string](#string) |  | Overrides the profile&#39;s stored base URL. A custom provider has no default, so the request must carry one when no profile is named. |






<a name="metaxisdata-v1-FetchLLMModelsResponse"></a>

### FetchLLMModelsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| models | [LlmDiscoveredModel](#metaxisdata-v1-LlmDiscoveredModel) | repeated |  |






<a name="metaxisdata-v1-ListLLMProviderProfilesRequest"></a>

### ListLLMProviderProfilesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page_size | [int32](#int32) |  |  |
| page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListLLMProviderProfilesResponse"></a>

### ListLLMProviderProfilesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| profiles | [LlmProviderProfile](#metaxisdata-v1-LlmProviderProfile) | repeated |  |
| definitions | [LlmProviderDefinition](#metaxisdata-v1-LlmProviderDefinition) | repeated |  |
| next_page_token | [string](#string) |  |  |
| limits | [LlmProviderLimits](#metaxisdata-v1-LlmProviderLimits) |  |  |






<a name="metaxisdata-v1-LlmDiscoveredModel"></a>

### LlmDiscoveredModel
One model an endpoint disclosed. The capacity fields are advisory: an
endpoint that lists no capacities leaves them zero.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  |  |
| context_window | [int32](#int32) |  |  |
| max_output_tokens | [int32](#int32) |  |  |






<a name="metaxisdata-v1-LlmProviderDefinition"></a>

### LlmProviderDefinition



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| label | [string](#string) |  |  |
| description | [string](#string) |  |  |
| default_base_url | [string](#string) |  |  |






<a name="metaxisdata-v1-LlmProviderLimits"></a>

### LlmProviderLimits
The server-owned capacity contract the provider settings page renders:
defaults and bounds for the per-model fields. It is output-only.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| default_max_output_tokens | [int32](#int32) |  |  |
| min_max_output_tokens | [int32](#int32) |  |  |
| max_max_output_tokens | [int32](#int32) |  |  |
| default_context_window | [int32](#int32) |  |  |
| min_context_window | [int32](#int32) |  | Positive-integer floor; the server imposes no larger product minimum. |
| max_context_window | [int32](#int32) |  | Sanity ceiling for the int32 config and the UI; not a model claim. |






<a name="metaxisdata-v1-LlmProviderModel"></a>

### LlmProviderModel



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  |  |
| enabled | [bool](#bool) |  |  |
| context_window | [int32](#int32) |  | The largest combined request and response context this model accepts, in tokens. Zero means the server default; an explicit value must be a positive integer. The quality agent derives its compaction trigger from this value. |
| max_output_tokens | [int32](#int32) |  | The answer budget one model call requests from this model, in output tokens. Zero means the server default; an explicit value must be between 256 and 131072 and leave a positive message budget inside the context window. |






<a name="metaxisdata-v1-LlmProviderModelRef"></a>

### LlmProviderModelRef
LlmProviderModelRef names one exact model of one provider profile. The model
is never inferred from the profile: one profile can enable several models at
different prices and capacities, so a feature that runs on a model names both.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| provider_profile | [string](#string) |  | The provider profile, as a profile resource name (&#34;llm-provider-profiles/{id}&#34;). |
| model | [string](#string) |  | The model name as the provider profile records it. |






<a name="metaxisdata-v1-LlmProviderProfile"></a>

### LlmProviderProfile



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  |  |
| title | [string](#string) |  |  |
| type | [LLMProviderType](#metaxisdata-v1-LLMProviderType) |  |  |
| base_url | [string](#string) |  |  |
| api_key | [string](#string) |  |  |
| models | [LlmProviderModel](#metaxisdata-v1-LlmProviderModel) | repeated |  |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| update_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| masked_api_key | [string](#string) |  |  |






<a name="metaxisdata-v1-UpdateLLMProviderProfileRequest"></a>

### UpdateLLMProviderProfileRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| profile | [LlmProviderProfile](#metaxisdata-v1-LlmProviderProfile) |  |  |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  |  |





 


<a name="metaxisdata-v1-LLMProviderType"></a>

### LLMProviderType


| Name | Number | Description |
| ---- | ------ | ----------- |
| LLM_PROVIDER_TYPE_UNSPECIFIED | 0 |  |
| LLM_PROVIDER_TYPE_OPENAI | 1 |  |
| LLM_PROVIDER_TYPE_DEEPSEEK | 2 |  |
| LLM_PROVIDER_TYPE_OPENROUTER | 3 |  |
| LLM_PROVIDER_TYPE_CUSTOM | 4 |  |


 

 


<a name="metaxisdata-v1-LLMService"></a>

### LLMService


| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| ListLLMProviderProfiles | [ListLLMProviderProfilesRequest](#metaxisdata-v1-ListLLMProviderProfilesRequest) | [ListLLMProviderProfilesResponse](#metaxisdata-v1-ListLLMProviderProfilesResponse) |  |
| CreateLLMProviderProfile | [CreateLLMProviderProfileRequest](#metaxisdata-v1-CreateLLMProviderProfileRequest) | [LlmProviderProfile](#metaxisdata-v1-LlmProviderProfile) |  |
| UpdateLLMProviderProfile | [UpdateLLMProviderProfileRequest](#metaxisdata-v1-UpdateLLMProviderProfileRequest) | [LlmProviderProfile](#metaxisdata-v1-LlmProviderProfile) |  |
| DeleteLLMProviderProfile | [DeleteLLMProviderProfileRequest](#metaxisdata-v1-DeleteLLMProviderProfileRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) |  |
| FetchLLMModels | [FetchLLMModelsRequest](#metaxisdata-v1-FetchLLMModelsRequest) | [FetchLLMModelsResponse](#metaxisdata-v1-FetchLLMModelsResponse) |  |

 



<a name="v1_setting_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/setting_service.proto



<a name="metaxisdata-v1-DataQualitySetting"></a>

### DataQualitySetting
DataQualitySetting configures the data quality subsystem for the workspace.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| enable_llm_analysis | [bool](#bool) |  | Whether the model-backed paths are enabled: the rule drafts, failure explanations and column labels, and the quality agents&#39; model wakes. Off by default: the rule engine and the agents&#39; deterministic paths are fully offline. |
| llm_provider_profile | [string](#string) |  | The LLM provider profile the quality analyses use, as a profile resource name. Set together with llm_provider_model; both empty means the first enabled model of the first enabled profile. |
| llm_provider_model | [string](#string) |  | The model the quality analyses use, as the provider profile records it. Set together with llm_provider_profile; the model is never inferred from the profile because one profile can enable several models at different prices and capacities. |
| store_failure_samples | [bool](#bool) |  | Whether failed checks keep the sampled rows as evidence. Off means a result records its counts but no values. |
| failure_sample_limit | [int32](#int32) |  | How many failed rows a result keeps. Zero means the server default (20); capped at 100. |
| default_schedule_interval | [google.protobuf.Duration](#google-protobuf-Duration) |  | The schedule interval a target starts with when it gets its first rule. Zero means the server default (one hour). Existing targets keep their own schedule. |
| daily_execution_limit | [int32](#int32) |  | The workspace&#39;s daily execution ceiling; 0 means the server default (10000). |
| daily_column_analysis_limit | [int32](#int32) |  | The workspace&#39;s daily column-analysis ceiling; 0 means the server default. |
| max_columns_per_analysis | [int32](#int32) |  | The maximum number of columns one analysis may cover; 0 means the server default (50). |
| send_sample_values_to_llm | [bool](#bool) |  | Whether raw sample values may be sent to the LLM. Off by default: only aggregate profiles leave the deployment. |
| daily_llm_analysis_limit | [int32](#int32) |  | The workspace&#39;s daily L1&#43;L2 LLM analysis ceiling (rule drafts and failure explanations). Zero means the server default (10000); capped at 1000000. |
| llm_concurrency_limit | [int32](#int32) |  | How many data quality LLM analyses may run at once in this process. Zero means the server default (8); accepted range 1-64. |
| weekly_digest | [QualityDigestSetting](#metaxisdata-v1-QualityDigestSetting) |  | The weekly data quality digest. The digest is one workspace-level summary delivered through the outbound channels that name NOTIFICATION_TYPE_DATA_QUALITY_DIGEST explicitly; it has no per-recipient inbox copy. A data_quality update that omits this nested message keeps the stored schedule (so a client that predates the digest cannot clear it); sending the message explicitly replaces it, including with enabled=false. |
| time_zone | [string](#string) |  | The IANA time zone (for example &#34;Asia/Shanghai&#34;) the time variables of check filters and custom SQL are resolved in: ${today}, ${yesterday} and the ${now} family. Empty means UTC. It does not affect a check&#39;s schedule, which belongs to the target. |
| agent_runner_enabled | [bool](#bool) |  | Whether the built-in quality agent runner may run sessions. Off by default: turning it off stops agent wakes, reports and failure events. Scope lives on the agent; the workspace&#39;s single monthly token limit bounds its spend. |
| agent_sandbox_enabled | [bool](#bool) |  | Whether quality agents may use the sandbox workspace (file tools and report publishing). Off by default: agent tool sets do not grow unless an administrator turns it on. |
| report_public_links_enabled | [bool](#bool) |  | Whether the workspace allows anonymous public links to reports. Off by default: a public link is readable by anyone holding it, so an administrator opts in deliberately. Turning it off makes every existing link answer NotFound without revoking it. |
| default_baseline_sensitivity | [QualityBaselineSensitivity](#metaxisdata-v1-QualityBaselineSensitivity) |  | The defaults a check&#39;s learned baseline falls back to when the check itself leaves the policy unset. Zero and UNSPECIFIED each mean the server default (STANDARD sensitivity, a 14-day window, seven observations), so an unset field never narrows the policy a check inherits. |
| default_baseline_window_days | [int32](#int32) |  |  |
| default_baseline_min_samples | [int32](#int32) |  |  |
| quality_agent_im_enabled | [bool](#bool) |  | Whether the server processes external agent-channel traffic: it opens the enabled channels&#39; long connections, consumes the inbound event inbox and drains the outbound queue. Off by default; stored data is retained when it is turned off. |
| feishu_guest_read_only | [bool](#bool) |  | Deprecated: use im_guest_read_only. Kept so an older client or stored row keeps its value while both fields are read together. |
| quality_agent_room_retention_days | [int32](#int32) |  | How many days a group room keeps message history. Zero means the server default (90); accepted range 0-3650. Cleanup only removes messages the agent has already processed; unread work is never deleted. |
| quality_agent_event_retention_days | [int32](#int32) |  | How many days terminal inbound event rows are kept after processing. Zero means the server default (30); accepted range 0-3650. |
| quality_agent_outbound_retention_days | [int32](#int32) |  | How many days terminal outbound message rows are kept after their last send attempt. Zero means the server default (30); accepted range 0-3650. |
| im_guest_read_only | [bool](#bool) |  | Whether unlinked members of an internal group may read an agent as a guest when the group binding also allows guests. Off by default. A stored legacy feishu_guest_read_only=true is read as true. |
| agent_monthly_token_limit | [int64](#int64) |  | The workspace&#39;s monthly token limit for every quality agent. Zero means the server default (1,000,000,000). It covers every model call of every agent in the workspace and resets at the start of each calendar month in time_zone. Once spent, no further model call starts until an administrator raises the limit or the month rolls over. Negative values are rejected. |






<a name="metaxisdata-v1-EmailSetting"></a>

### EmailSetting
EmailSetting configures the SMTP server workspace notifications are emailed
through. There is one per workspace: a channel of kind EMAIL delivers through
it, and an email channel fails while it is unset.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| from | [string](#string) |  | The From address. It must be an address the SMTP server is allowed to send as. Empty means email delivery is not configured. |
| from_name | [string](#string) |  | The display name shown beside the From address. |
| smtp | [SMTPConfig](#metaxisdata-v1-SMTPConfig) |  | The SMTP server. |
| password_set | [bool](#bool) |  | Whether a password is stored. The password itself is never returned. |






<a name="metaxisdata-v1-GetDebugConfigRequest"></a>

### GetDebugConfigRequest







<a name="metaxisdata-v1-GetDebugConfigResponse"></a>

### GetDebugConfigResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| enabled | [bool](#bool) |  | Whether runtime debug mode is currently enabled. |






<a name="metaxisdata-v1-GetEmailSettingRequest"></a>

### GetEmailSettingRequest







<a name="metaxisdata-v1-GetQuietHoursSettingRequest"></a>

### GetQuietHoursSettingRequest







<a name="metaxisdata-v1-GetWorkspaceProfileSettingRequest"></a>

### GetWorkspaceProfileSettingRequest







<a name="metaxisdata-v1-MaintenanceWindow"></a>

### MaintenanceWindow
MaintenanceWindow is one absolute quiet window, for planned maintenance.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| start | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| end | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="metaxisdata-v1-QualityDigestSetting"></a>

### QualityDigestSetting
QualityDigestSetting is the schedule of the weekly data quality digest.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| enabled | [bool](#bool) |  | Whether the weekly digest is sent. |
| day_of_week | [DayOfWeek](#metaxisdata-v1-DayOfWeek) |  | The weekday the digest is sent on. UNSPECIFIED while enabled is rejected. |
| time | [string](#string) |  | The time of day the digest is sent at, &#34;HH:MM&#34;, in timezone. |
| timezone | [string](#string) |  | The IANA time zone the schedule is evaluated in, for example &#34;Asia/Shanghai&#34;. Required while enabled. |






<a name="metaxisdata-v1-QuietHoursSetting"></a>

### QuietHoursSetting
QuietHoursSetting is the workspace schedule during which outbound
notifications are held rather than delivered. Held deliveries keep their
place and are sent once the window ends; a channel that sets bypass_quiet_hours
keeps delivering during the window.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| enabled | [bool](#bool) |  | Whether quiet hours are on. A disabled schedule is kept but selects nothing. |
| timezone | [string](#string) |  | The IANA time zone the windows are evaluated in, for example &#34;Asia/Shanghai&#34;. Required while enabled. |
| windows | [QuietWindow](#metaxisdata-v1-QuietWindow) | repeated | Recurring weekly windows. At least one window or maintenance window is required while enabled. |
| maintenance_windows | [MaintenanceWindow](#metaxisdata-v1-MaintenanceWindow) | repeated | One-off absolute windows for planned maintenance. A window whose end has passed is inert and can be removed. |






<a name="metaxisdata-v1-QuietWindow"></a>

### QuietWindow
QuietWindow is one recurring weekly quiet window.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| days | [DayOfWeek](#metaxisdata-v1-DayOfWeek) | repeated | The days the window starts on. A window whose end is at or before its start crosses midnight into the following day. |
| start | [string](#string) |  | &#34;HH:MM&#34; in the setting&#39;s time zone. |
| end | [string](#string) |  | &#34;HH:MM&#34; in the setting&#39;s time zone. |






<a name="metaxisdata-v1-SMTPConfig"></a>

### SMTPConfig



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| host | [string](#string) |  | The SMTP server host name. |
| port | [int32](#int32) |  | The SMTP server port: usually 587 for STARTTLS, 465 for implicit TLS, or 25 on a trusted network. |
| encryption | [SMTPEncryption](#metaxisdata-v1-SMTPEncryption) |  |  |
| authentication | [SMTPAuthentication](#metaxisdata-v1-SMTPAuthentication) |  |  |
| username | [string](#string) |  | The user name the login authenticates as. Required unless authentication is NONE. |
| password | [string](#string) |  | The login password. It is write-only: an empty value on update keeps the stored password, and no read returns it. |






<a name="metaxisdata-v1-SendTestEmailRequest"></a>

### SendTestEmailRequest







<a name="metaxisdata-v1-SendTestEmailResponse"></a>

### SendTestEmailResponse







<a name="metaxisdata-v1-UpdateDebugConfigRequest"></a>

### UpdateDebugConfigRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| enabled | [bool](#bool) |  | Whether to enable runtime debug mode. |






<a name="metaxisdata-v1-UpdateDebugConfigResponse"></a>

### UpdateDebugConfigResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| enabled | [bool](#bool) |  | The resulting runtime debug mode. |






<a name="metaxisdata-v1-UpdateEmailSettingRequest"></a>

### UpdateEmailSettingRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| setting | [EmailSetting](#metaxisdata-v1-EmailSetting) |  | The setting to update. |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The list of fields to update: from, from_name, smtp, or one of smtp.host, smtp.port, smtp.encryption, smtp.authentication, smtp.username, smtp.password. |






<a name="metaxisdata-v1-UpdateQuietHoursSettingRequest"></a>

### UpdateQuietHoursSettingRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| setting | [QuietHoursSetting](#metaxisdata-v1-QuietHoursSetting) |  | The schedule to update. |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The list of fields to update: enabled, timezone, windows or maintenance_windows. |






<a name="metaxisdata-v1-UpdateWorkspaceProfileSettingRequest"></a>

### UpdateWorkspaceProfileSettingRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| setting | [WorkspaceProfileSetting](#metaxisdata-v1-WorkspaceProfileSetting) |  | The setting to update. |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The list of fields to update. |






<a name="metaxisdata-v1-WorkspaceProfileSetting"></a>

### WorkspaceProfileSetting



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| external_url | [string](#string) |  | The external URL used for the SSO authentication callback. |
| disallow_signup | [bool](#bool) |  | Disallow self-service signup. When enabled, only a workspace admin can create users. |
| disallow_password_signin | [bool](#bool) |  | Disallow password signin. Workspace admins are exempt. |
| openlineage_retention_days | [int32](#int32) |  | The number of days persisted OpenLineage runs are kept. Zero (the default) keeps them forever. |
| domains | [string](#string) | repeated | The email domains (for example &#34;example.com&#34;) whose users may sign up and sign in. Only enforced when enforce_identity_domain is on; an empty list disables the restriction. |
| enforce_identity_domain | [bool](#bool) |  | Whether to restrict signup and signin to the domains above. |
| allowed_llm_provider_models | [LlmProviderModelRef](#metaxisdata-v1-LlmProviderModelRef) | repeated | The LLM provider models Explain SQL may use, as exact profile &#43; model pairs. Empty means every enabled model is allowed. The data quality analyses and the quality agents choose their model in their own settings, so this list does not restrict them. |
| mcp_enabled | [bool](#bool) |  | Whether the MCP endpoint and its OAuth 2.1 authorization server are served. Off by default, and only usable once external_url is configured. |
| data_quality | [DataQualitySetting](#metaxisdata-v1-DataQualitySetting) |  | Data quality settings. They are read by the quality subsystem and written on the data quality settings page; every zero value means the server&#39;s default, which is why the reader resolves defaults instead of trusting the wire value. |





 


<a name="metaxisdata-v1-DayOfWeek"></a>

### DayOfWeek
DayOfWeek is an ISO 8601 weekday: 1 is Monday and 7 is Sunday.

| Name | Number | Description |
| ---- | ------ | ----------- |
| DAY_OF_WEEK_UNSPECIFIED | 0 |  |
| DAY_OF_WEEK_MONDAY | 1 |  |
| DAY_OF_WEEK_TUESDAY | 2 |  |
| DAY_OF_WEEK_WEDNESDAY | 3 |  |
| DAY_OF_WEEK_THURSDAY | 4 |  |
| DAY_OF_WEEK_FRIDAY | 5 |  |
| DAY_OF_WEEK_SATURDAY | 6 |  |
| DAY_OF_WEEK_SUNDAY | 7 |  |



<a name="metaxisdata-v1-QualityBaselineSensitivity"></a>

### QualityBaselineSensitivity
QualityBaselineSensitivity is how many spreads of history a learned data
quality bound may deviate before it reports a warning or a failure. It is
declared here because the workspace default lives in DataQualitySetting; the
check-level message in data_quality_service.proto reuses it.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_BASELINE_SENSITIVITY_UNSPECIFIED | 0 |  |
| QUALITY_BASELINE_SENSITIVITY_LOOSE | 1 |  |
| QUALITY_BASELINE_SENSITIVITY_STANDARD | 2 |  |
| QUALITY_BASELINE_SENSITIVITY_STRICT | 3 |  |



<a name="metaxisdata-v1-SMTPAuthentication"></a>

### SMTPAuthentication
SMTPAuthentication is the login mechanism of the SMTP connection.

| Name | Number | Description |
| ---- | ------ | ----------- |
| SMTP_AUTHENTICATION_UNSPECIFIED | 0 |  |
| SMTP_AUTHENTICATION_NONE | 1 | No login; only for a server that accepts mail from trusted hosts. |
| SMTP_AUTHENTICATION_PLAIN | 2 |  |
| SMTP_AUTHENTICATION_LOGIN | 3 |  |
| SMTP_AUTHENTICATION_CRAM_MD5 | 4 |  |



<a name="metaxisdata-v1-SMTPEncryption"></a>

### SMTPEncryption
SMTPEncryption is the transport security of the SMTP connection.

| Name | Number | Description |
| ---- | ------ | ----------- |
| SMTP_ENCRYPTION_UNSPECIFIED | 0 |  |
| SMTP_ENCRYPTION_NONE | 1 | No transport encryption. Only for a server on a trusted network. |
| SMTP_ENCRYPTION_STARTTLS | 2 | Upgrade the connection with STARTTLS after the greeting. |
| SMTP_ENCRYPTION_SSL_TLS | 3 | Implicit TLS from the first byte, usually port 465. |


 

 


<a name="metaxisdata-v1-SettingService"></a>

### SettingService


| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetWorkspaceProfileSetting | [GetWorkspaceProfileSettingRequest](#metaxisdata-v1-GetWorkspaceProfileSettingRequest) | [WorkspaceProfileSetting](#metaxisdata-v1-WorkspaceProfileSetting) | Get the workspace profile setting. Permissions required: None

This method is readable without credentials because the login page needs to know whether self-service signup is enabled. |
| UpdateWorkspaceProfileSetting | [UpdateWorkspaceProfileSettingRequest](#metaxisdata-v1-UpdateWorkspaceProfileSettingRequest) | [WorkspaceProfileSetting](#metaxisdata-v1-WorkspaceProfileSetting) | Update the workspace profile setting. |
| GetDebugConfig | [GetDebugConfigRequest](#metaxisdata-v1-GetDebugConfigRequest) | [GetDebugConfigResponse](#metaxisdata-v1-GetDebugConfigResponse) | Get the workspace runtime debug config. |
| UpdateDebugConfig | [UpdateDebugConfigRequest](#metaxisdata-v1-UpdateDebugConfigRequest) | [UpdateDebugConfigResponse](#metaxisdata-v1-UpdateDebugConfigResponse) | Update the workspace runtime debug config.

Enabling it switches the process-wide log level to debug, gates the verbose request logging emitted by the debug interceptor, exposes /debug/pprof, and allows panic handlers to return stack traces to the caller. Disabling it restores info-level logging and generic panic errors. |
| GetEmailSetting | [GetEmailSettingRequest](#metaxisdata-v1-GetEmailSettingRequest) | [EmailSetting](#metaxisdata-v1-EmailSetting) | Get the workspace email setting. It is returned empty when email delivery is not configured, so the settings page can render one form either way. |
| UpdateEmailSetting | [UpdateEmailSettingRequest](#metaxisdata-v1-UpdateEmailSettingRequest) | [EmailSetting](#metaxisdata-v1-EmailSetting) | Update the workspace email setting. The password is write-only: an empty one on update keeps the stored password, and no read returns it. |
| SendTestEmail | [SendTestEmailRequest](#metaxisdata-v1-SendTestEmailRequest) | [SendTestEmailResponse](#metaxisdata-v1-SendTestEmailResponse) | Send a test email to the caller&#39;s own address through the configured SMTP server. It is not audited: it changes nothing, and it is a diagnostic probe the settings page can repeat while an administrator types the server in. |
| GetQuietHoursSetting | [GetQuietHoursSettingRequest](#metaxisdata-v1-GetQuietHoursSettingRequest) | [QuietHoursSetting](#metaxisdata-v1-QuietHoursSetting) | Get the workspace quiet-hours schedule for outbound notifications. |
| UpdateQuietHoursSetting | [UpdateQuietHoursSettingRequest](#metaxisdata-v1-UpdateQuietHoursSettingRequest) | [QuietHoursSetting](#metaxisdata-v1-QuietHoursSetting) | Update the workspace quiet-hours schedule. Any update releases the deliveries the previous schedule was holding, so shortening or disabling it takes effect immediately; held rows are then re-evaluated by the next dispatcher tick. |

 



<a name="v1_data_quality_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/data_quality_service.proto



<a name="metaxisdata-v1-AcceptedValuesConfig"></a>

### AcceptedValuesConfig
AcceptedValuesConfig counts rows whose column value is outside the accepted
set. The set comes from exactly one source: the fixed list, another column of
the same target, or a single-column query.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| column | [string](#string) |  |  |
| values | [string](#string) | repeated | At most 200 values, encoded as strings and converted by the column&#39;s type. |
| allow_null | [bool](#bool) |  | When false (the default), a NULL value is a violation. |
| fail_threshold | [double](#double) | optional |  |
| warn_threshold | [double](#double) | optional |  |
| field | [string](#string) |  | A column of the same target whose distinct values are the accepted set. Mutually exclusive with values and query. |
| query | [AcceptedValuesQuery](#metaxisdata-v1-AcceptedValuesQuery) |  | A query whose values are the accepted set. Mutually exclusive with values and field. The reference side is read over the target&#39;s own read-only data source, so it may name another database or schema of that instance but not another instance. |






<a name="metaxisdata-v1-AcceptedValuesQuery"></a>

### AcceptedValuesQuery
AcceptedValuesQuery is the accepted set a single-column query returns.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| sql | [string](#string) |  | One SELECT or WITH statement of at most 8 KiB. It is parsed before it runs; time variables are rendered the same way a custom SQL check renders them. |
| value_column | [string](#string) |  | The column the query returns. Named explicitly because the server tests it for NULL (a NULL in the set would make NOT IN unknown for every row). |






<a name="metaxisdata-v1-AcknowledgeQualityTargetSchemaRequest"></a>

### AcknowledgeQualityTargetSchemaRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| target_guid | [string](#string) |  | The target&#39;s metadata GUID. Required. |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  | The target&#39;s object type. Optional when the target has rules: they carry it. |






<a name="metaxisdata-v1-AcknowledgeQualityTargetSchemaResponse"></a>

### AcknowledgeQualityTargetSchemaResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| baselined_rule_count | [int32](#int32) |  | How many checks were re-baselined. Zero means they were already current. |






<a name="metaxisdata-v1-AdoptQualityAgentPendingSuggestionsRequest"></a>

### AdoptQualityAgentPendingSuggestionsRequest
AdoptQualityAgentPendingSuggestionsRequest asks the server to create checks from
the agent&#39;s pending rule drafts as the caller&#39;s decision.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent} |
| target_guid | [string](#string) |  | Restrict the approval to one target. Empty approves every pending draft. |
| drafts | [string](#string) | repeated | The drafts to approve, by resource name; at most 200 are accepted. Empty approves every pending draft in scope (the whole agent, or target_guid). A named draft must belong to this agent: a name that does not is refused before anything is written, while a draft no longer pending (decided, withdrawn or superseded) is skipped. |






<a name="metaxisdata-v1-AdoptQualityAgentPendingSuggestionsResponse"></a>

### AdoptQualityAgentPendingSuggestionsResponse
AdoptQualityAgentPendingSuggestionsResponse reports one approval pass.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| adopted | [int32](#int32) |  |  |
| skipped | [int32](#int32) |  |  |
| failed | [int32](#int32) |  |  |
| remaining_pending | [int32](#int32) |  | What the approval left pending: the agent&#39;s queue, the target&#39;s queue when target_guid was named, or the agent&#39;s queue for named drafts. |






<a name="metaxisdata-v1-AggregateConfig"></a>

### AggregateConfig
AggregateConfig bounds the value one aggregate over one column produces.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| column | [string](#string) |  |  |
| function | [QualityAggregateFunction](#metaxisdata-v1-QualityAggregateFunction) |  |  |
| percentile | [double](#double) | optional | The percentile, 0-100, for QUALITY_AGGREGATE_FUNCTION_PERCENTILE. |
| min | [double](#double) | optional | At least one fail bound is required; warn bounds are optional and must sit inside the fail range. |
| max | [double](#double) | optional |  |
| warn_min | [double](#double) | optional |  |
| warn_max | [double](#double) | optional |  |
| inclusive | [bool](#bool) |  | Whether the bounds are inclusive. Default false, i.e. open on both ends. |






<a name="metaxisdata-v1-BatchCreateQualityRuleResult"></a>

### BatchCreateQualityRuleResult



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| rule | [QualityRule](#metaxisdata-v1-QualityRule) |  | The created rule; unset when this item failed. |
| error | [string](#string) |  | Empty on success; otherwise why this rule could not be created. |
| suggestion | [string](#string) |  | The suggestion named by the request item, echoed so a client does not have to trust the index alone. Empty for an item that named no suggestion. Format: workspaces/{workspace}/qualitySuggestions/{quality_suggestion} |






<a name="metaxisdata-v1-BatchCreateQualityRulesRequest"></a>

### BatchCreateQualityRulesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| requests | [CreateQualityRuleRequest](#metaxisdata-v1-CreateQualityRuleRequest) | repeated | The rules to create, at most 200, in submission order. Each item is created independently, so one rejected rule does not block the others. |






<a name="metaxisdata-v1-BatchCreateQualityRulesResponse"></a>

### BatchCreateQualityRulesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| results | [BatchCreateQualityRuleResult](#metaxisdata-v1-BatchCreateQualityRuleResult) | repeated | One result per request, in request order. |






<a name="metaxisdata-v1-BatchUpdateQualityRuleResult"></a>

### BatchUpdateQualityRuleResult



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| rule | [QualityRule](#metaxisdata-v1-QualityRule) |  | The updated rule; unset when this item failed. |
| error | [string](#string) |  | Empty on success; otherwise why this rule could not be updated. |
| name | [string](#string) |  | The rule name named by the request item, echoed so a client does not have to trust the index alone. Format: workspaces/{workspace}/qualityRules/{quality_rule} |






<a name="metaxisdata-v1-BatchUpdateQualityRulesRequest"></a>

### BatchUpdateQualityRulesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| requests | [UpdateQualityRuleRequest](#metaxisdata-v1-UpdateQualityRuleRequest) | repeated | The updates to apply, at most 200, in submission order. Each item names one rule and is applied independently, so one rejected update does not block the others. |






<a name="metaxisdata-v1-BatchUpdateQualityRulesResponse"></a>

### BatchUpdateQualityRulesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| results | [BatchUpdateQualityRuleResult](#metaxisdata-v1-BatchUpdateQualityRuleResult) | repeated | One result per request, in request order. |






<a name="metaxisdata-v1-BatchUpdateQualitySuggestionResult"></a>

### BatchUpdateQualitySuggestionResult



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| suggestion | [QualitySuggestion](#metaxisdata-v1-QualitySuggestion) |  | The decided suggestion; unset when this decision failed. |
| error | [string](#string) |  | Empty on success; otherwise why this suggestion could not be decided. |
| name | [string](#string) |  | The suggestion name named by the request item, echoed so a client does not have to trust the index alone. Format: workspaces/{workspace}/qualitySuggestions/{quality_suggestion} |






<a name="metaxisdata-v1-BatchUpdateQualitySuggestionsRequest"></a>

### BatchUpdateQualitySuggestionsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| requests | [UpdateQualitySuggestionRequest](#metaxisdata-v1-UpdateQualitySuggestionRequest) | repeated | The decisions to apply, at most 200, in submission order. Each request names one suggestion and is applied independently. |






<a name="metaxisdata-v1-BatchUpdateQualitySuggestionsResponse"></a>

### BatchUpdateQualitySuggestionsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| results | [BatchUpdateQualitySuggestionResult](#metaxisdata-v1-BatchUpdateQualitySuggestionResult) | repeated | One result per request, in request order. |






<a name="metaxisdata-v1-CelExpressionConfig"></a>

### CelExpressionConfig
CelExpressionConfig evaluates an expression over a sample of rows in Go. It is
v1.1; the message exists so that the config shape does not change then.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| expression | [string](#string) |  |  |
| columns | [string](#string) | repeated | The columns the expression reads. They must all exist on the target. |
| sample_rows | [int32](#int32) |  |  |
| fail_threshold | [double](#double) | optional |  |
| warn_threshold | [double](#double) | optional |  |






<a name="metaxisdata-v1-ColumnProfile"></a>

### ColumnProfile
ColumnProfile is the cached deterministic statistics of one column plus how
they were measured.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| table_guid | [string](#string) |  | The globally unique metadata GUID of the profiled table. |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| column | [string](#string) |  |  |
| profile | [ColumnProfileStats](#metaxisdata-v1-ColumnProfileStats) |  |  |
| sample_method | [string](#string) |  | How the values were sampled, e.g. &#34;full&#34; or &#34;sample&#34;. |
| sample_rows | [int64](#int64) |  |  |
| truncated | [bool](#bool) |  |  |
| engine_version | [string](#string) |  | The engine version that measured it, so a changed measurement is traceable. |
| profiled_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="metaxisdata-v1-ColumnProfileStats"></a>

### ColumnProfileStats
ColumnProfileStats is the deterministic statistics of one column, measured
without a model. It is the evidence a semantic label cites.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| total_rows | [int64](#int64) |  |  |
| null_count | [int64](#int64) |  |  |
| distinct_count | [int64](#int64) |  |  |
| distinct_estimated | [bool](#bool) |  | True when an exact distinct count was unavailable — the column&#39;s type has no SQL equality for one, or the database refused it — and the value came from a sample. |
| min_value | [string](#string) |  | Display forms of the observed extremes, truncated; empty when the column has no comparable values. |
| max_value | [string](#string) |  |  |
| min_length | [int64](#int64) | optional | Unset for non-string columns. |
| max_length | [int64](#int64) | optional |  |
| top_values | [ProfileValue](#metaxisdata-v1-ProfileValue) | repeated | The most frequent values, at most ten, each truncated. |
| patterns | [string](#string) | repeated | Shape summaries such as &#34;numeric&#34;, &#34;alpha&#34;, &#34;date-like&#34;, &#34;mixed&#34;. |






<a name="metaxisdata-v1-ColumnSemanticLabel"></a>

### ColumnSemanticLabel
ColumnSemanticLabel is the semantic type a column is asserted to hold, who
asserted it and the evidence behind it.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| table_guid | [string](#string) |  | The globally unique metadata GUID of the table. |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| column | [string](#string) |  |  |
| label | [QualitySemanticType](#metaxisdata-v1-QualitySemanticType) |  |  |
| source | [QualityLabelSource](#metaxisdata-v1-QualityLabelSource) |  |  |
| status | [QualityLabelStatus](#metaxisdata-v1-QualityLabelStatus) |  |  |
| confidence | [double](#double) |  |  |
| evidence | [SemanticLabelEvidence](#metaxisdata-v1-SemanticLabelEvidence) |  |  |
| accepted_by | [string](#string) |  | Who accepted it. Format: users/{user}. Empty for a suggestion. |
| accepted_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| update_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="metaxisdata-v1-ColumnValue"></a>

### ColumnValue
ColumnValue is one column of a sampled failed row. Values are truncated before
they are returned, so a wide text column cannot bloat the response.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| column | [string](#string) |  |  |
| value | [string](#string) |  | The value rendered as display text. Empty for a SQL NULL and for an empty string; is_null tells the two apart. |
| is_null | [bool](#bool) | optional | Whether the value was SQL NULL. A sample recorded before this field existed has no marker, and its NULLs are indistinguishable from empty strings. |
| masked | [bool](#bool) | optional | Whether the server redacted the value before returning it. A masked value is a display form only: for a resident ID card number the division prefix and the last four characters stay visible while the birth date and sequence digits are replaced. The raw value is never returned. |






<a name="metaxisdata-v1-CreateQualityAgentRequest"></a>

### CreateQualityAgentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| display_name | [string](#string) |  |  |
| description | [string](#string) |  |  |
| owner | [string](#string) |  | Format: users/{user}. Required; the agent&#39;s owner and only conversationalist. |
| databases | [string](#string) | repeated | Database resource names in scope; at least one is required. |
| capabilities | [string](#string) | repeated | Capability ids; at least one is required. |
| report_schedule | [QualityAgentReportSchedule](#metaxisdata-v1-QualityAgentReportSchedule) |  |  |
| adoption | [QualityAgentAdoptionSetting](#metaxisdata-v1-QualityAgentAdoptionSetting) |  |  |
| start | [bool](#bool) |  | Whether to start the agent immediately; default false keeps it DRAFT. |
| language | [string](#string) |  | BCP-47 language for owner-visible prose; empty defaults to the owner&#39;s profile language, then en-US. |
| provider_profile | [string](#string) |  | The LLM provider profile the agent runs on (&#34;llm-provider-profiles/{id}&#34;). Required and set together with provider_model; that profile must currently enable the model. |
| provider_model | [string](#string) |  | The model the agent runs on. Required and set together with provider_profile. |






<a name="metaxisdata-v1-CreateQualityAgentResponse"></a>

### CreateQualityAgentResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| agent | [QualityAgent](#metaxisdata-v1-QualityAgent) |  |  |






<a name="metaxisdata-v1-CreateQualityCodeTableRequest"></a>

### CreateQualityCodeTableRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| quality_code_table | [QualityCodeTable](#metaxisdata-v1-QualityCodeTable) |  | The table to create. Its name is assigned by the server. |






<a name="metaxisdata-v1-CreateQualityRuleRequest"></a>

### CreateQualityRuleRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| rule | [QualityRule](#metaxisdata-v1-QualityRule) |  | The rule to create. Its name is assigned by the server. |
| suggestion | [string](#string) |  | The suggestion this rule is created from, if any. When set, the rule&#39;s target is taken from the suggestion: a request target that names a different target is rejected rather than silently ignored, so a caller cannot create a rule for one table while accepting another table&#39;s draft. The suggestion is marked accepted once the rule exists. A decision that cannot be written does not roll the created rule back; it is logged and the suggestion can be decided explicitly. |






<a name="metaxisdata-v1-CreateQualityRuleTemplateRequest"></a>

### CreateQualityRuleTemplateRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| quality_rule_template | [QualityRuleTemplate](#metaxisdata-v1-QualityRuleTemplate) |  | The template to create. Its name is assigned by the server. |






<a name="metaxisdata-v1-CrossColumnConfig"></a>

### CrossColumnConfig
CrossColumnConfig counts rows where two columns of the same row do not satisfy
the comparison.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| left_column | [string](#string) |  |  |
| right_column | [string](#string) |  |  |
| op | [QualityComparisonOperator](#metaxisdata-v1-QualityComparisonOperator) |  |  |
| tolerance | [double](#double) | optional | Tolerance subtracted/added to the comparison to absorb floating point noise. Only meaningful for numeric columns. |
| fail_threshold | [double](#double) | optional |  |
| warn_threshold | [double](#double) | optional |  |






<a name="metaxisdata-v1-CrossTableConfig"></a>

### CrossTableConfig
CrossTableConfig reconciles one aggregate of the rule&#39;s table with one
aggregate of a reference relation, which may live in another database or
another instance. A reference in the target&#39;s own database is read in the
same statement as the target side; anything else is read over its own
read-only connection.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| left_function | [QualityAggregateFunction](#metaxisdata-v1-QualityAggregateFunction) |  | The left (target) aggregate; COUNT ignores left_column. |
| left_column | [string](#string) |  |  |
| right_function | [QualityAggregateFunction](#metaxisdata-v1-QualityAggregateFunction) |  | The right (reference) aggregate; COUNT ignores right_column. |
| right_column | [string](#string) |  |  |
| tolerance | [double](#double) | optional | The absolute difference tolerated before the thresholds apply: the observed value is max(0, |left - right| - tolerance). |
| fail_threshold | [double](#double) | optional | Difference beyond the tolerance that fails, and the warning level inside it. The fail threshold defaults to zero. |
| warn_threshold | [double](#double) | optional |  |
| reference | [CrossTableReference](#metaxisdata-v1-CrossTableReference) |  | The reference relation; required. |
| right_filter | [QualityFilter](#metaxisdata-v1-QualityFilter) |  | Rows the reference side reads, bounded like the rule&#39;s own filter. The rule&#39;s filter and the target contract&#39;s filter never apply to the reference side; this is the only filter it sees. |






<a name="metaxisdata-v1-CrossTableReference"></a>

### CrossTableReference
CrossTableReference names the relation a reconciliation compares against, as
a registry target. Unlike a table name it can point at any database and
instance of the workspace.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| meta_guid | [string](#string) |  | The registry GUID of the reference relation. |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| path | [QualityTargetPath](#metaxisdata-v1-QualityTargetPath) |  | Where the reference lived when the rule was saved: display metadata, not identity. The GUID and its meta type are the identity. |






<a name="metaxisdata-v1-CustomSQLConfig"></a>

### CustomSQLConfig
CustomSQLConfig counts the rows a read-only statement returns as failures. The
statement is single SELECT/WITH, at most 8 KiB, and is never rewritten.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| sql | [string](#string) |  |  |
| fail_threshold | [double](#double) | optional |  |
| warn_threshold | [double](#double) | optional |  |






<a name="metaxisdata-v1-DeleteQualityCodeTableRequest"></a>

### DeleteQualityCodeTableRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityCodeTables/{quality_code_table} |






<a name="metaxisdata-v1-DeleteQualityRuleRequest"></a>

### DeleteQualityRuleRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityRules/{quality_rule} |






<a name="metaxisdata-v1-DeleteQualityRuleTemplateRequest"></a>

### DeleteQualityRuleTemplateRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityRuleTemplates/{quality_rule_template} |






<a name="metaxisdata-v1-DisableQualityAgentRequest"></a>

### DisableQualityAgentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent} |






<a name="metaxisdata-v1-DownloadQualityAgentFileRequest"></a>

### DownloadQualityAgentFileRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentFiles/{quality_agent_file} |






<a name="metaxisdata-v1-DownloadQualityAgentFileResponse"></a>

### DownloadQualityAgentFileResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| data | [bytes](#bytes) |  | A slice of the file; the document is the concatenation of every slice. A slice may split a multi-byte sequence. |
| received_bytes | [int64](#int64) |  | Cumulative bytes sent so far; the last value equals QualityAgentFile.size_bytes. |






<a name="metaxisdata-v1-ExplainQualityExecutionRequest"></a>

### ExplainQualityExecutionRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityExecutions/{quality_execution} |
| language | [string](#string) |  | The language the explanation is written in, e.g. &#34;en&#34; or &#34;zh-CN&#34;. |
| force_regenerate | [bool](#bool) |  | Regenerate even when a cached explanation exists. |






<a name="metaxisdata-v1-ExplainQualityExecutionResponse"></a>

### ExplainQualityExecutionResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| content | [string](#string) |  |  |
| progress | [ExplainSQLProgress](#metaxisdata-v1-ExplainSQLProgress) |  |  |
| metadata | [ExplainSQLMetadata](#metaxisdata-v1-ExplainSQLMetadata) |  |  |






<a name="metaxisdata-v1-ExportQualityDataChunk"></a>

### ExportQualityDataChunk
ExportQualityDataChunk is one slice of a streamed CSV export. A client
concatenates the slices into a file: the first slice starts with a UTF-8 BOM
and the header row, so the file opens cleanly in a spreadsheet without a
manual encoding choice.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| data | [bytes](#bytes) |  | A slice of the CSV bytes. A slice may end in the middle of a value&#39;s UTF-8 sequence; the document is only meaningful once every slice is concatenated. |
| row_count | [int64](#int64) |  | The total number of data rows written so far, across all slices. It is monotonic and the last value is the export&#39;s row count, which lets a client report progress without counting the document. |
| truncated | [bool](#bool) |  | Whether max_rows cut the export short: the document is complete as a CSV file, but it does not hold the whole selection. Set on the final slice only. |






<a name="metaxisdata-v1-ExportQualityExecutionsRequest"></a>

### ExportQualityExecutionsRequest
ExportQualityExecutionsRequest selects the executions to export. The filters
carry the same meaning as their ListQualityExecutions counterparts.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| state | [QualityExecutionState](#metaxisdata-v1-QualityExecutionState) |  |  |
| outcome | [QualityStatus](#metaxisdata-v1-QualityStatus) |  |  |
| trigger | [QualityExecutionTrigger](#metaxisdata-v1-QualityExecutionTrigger) |  |  |
| rule | [string](#string) |  | Format: workspaces/{workspace}/qualityRules/{quality_rule} |
| target_guid | [string](#string) |  | The exact target GUID. |
| instance | [string](#string) |  | Format: instances/{instance} |
| initiator | [string](#string) |  | Format: users/{user} |
| start_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Only executions started at or after this time. |
| end_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Only executions started before this time. |
| run | [string](#string) |  | Format: workspaces/{workspace}/qualityRuns/{quality_run} |
| max_rows | [int32](#int32) |  | The row ceiling. Zero or negative means the server default (100000); values above that maximum are coerced to it. |






<a name="metaxisdata-v1-ExportQualityIssuesRequest"></a>

### ExportQualityIssuesRequest
ExportQualityIssuesRequest selects the issues to export. The filters carry the
same meaning as their ListQualityIssues counterparts.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| status | [QualityIssueStatus](#metaxisdata-v1-QualityIssueStatus) |  |  |
| severity | [QualitySeverity](#metaxisdata-v1-QualitySeverity) |  |  |
| rule | [string](#string) |  | Format: workspaces/{workspace}/qualityRules/{quality_rule} |
| target_guid | [string](#string) |  | The exact target GUID. |
| owner | [string](#string) |  | Format: users/{user} |
| start_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Only issues first seen at or after this time. |
| end_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Only issues first seen at or before this time. |
| max_rows | [int32](#int32) |  | The row ceiling. Zero or negative means the server default (100000); values above that maximum are coerced to it. |






<a name="metaxisdata-v1-ExportQualityReportRequest"></a>

### ExportQualityReportRequest
ExportQualityReportRequest asks for one target&#39;s report.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| target_guid | [string](#string) |  | The target&#39;s metadata GUID. Required. |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  | The target&#39;s object type. Optional when rules already exist, because their own target carries it. |
| trend_days | [int32](#int32) |  | How many days of execution history the report covers. Zero means 30; the report is capped at the 90-day execution retention. |
| language | [string](#string) |  | The language the report text is written in: &#34;zh-CN&#34; or &#34;en-US&#34;. Empty means &#34;en-US&#34;. |






<a name="metaxisdata-v1-ExportQualityReportResponse"></a>

### ExportQualityReportResponse
ExportQualityReportResponse is the finished report file.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| file_name | [string](#string) |  | The download name, for example &#34;quality-report-20261031T120000Z.html&#34;. |
| html_content | [string](#string) |  | The complete self-contained HTML document.

Named html_content rather than content on purpose: the audit interceptor stores a response payload, and the audit layer redacts this field by name. A report carries failed-sample-derived data, so it must never enter the permanent ledger. |






<a name="metaxisdata-v1-ExportQualityTargetsRequest"></a>

### ExportQualityTargetsRequest
ExportQualityTargetsRequest selects the targets to export. The filters carry
the same meaning as their ListQualityTargets counterparts.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| instance | [string](#string) |  | The following four filters are GUID path prefixes, the same shape as ListQualityTargets. |
| database | [string](#string) |  |  |
| schema | [string](#string) |  |  |
| table | [string](#string) |  |  |
| search | [string](#string) |  | A case-insensitive substring over the target&#39;s path and GUID. |
| worst_status | [QualityStatus](#metaxisdata-v1-QualityStatus) |  | Only targets whose worst latest result is this status. UNSPECIFIED keeps every target, including those whose rules have not run yet. |
| has_open_issue | [bool](#bool) |  | Only targets with at least one unresolved issue. |
| has_pending_draft | [bool](#bool) |  | Only targets with at least one pending AI draft. |
| order_by | [QualityTargetOrder](#metaxisdata-v1-QualityTargetOrder) |  | The order the exported rows are written in, matching the directory&#39;s sort. |
| max_rows | [int32](#int32) |  | The row ceiling. Zero or negative means the server default (100000); values above that maximum are coerced to it. |
| failing_only | [bool](#bool) |  | Only targets that are failing, i.e. whose worst latest result is FAIL or ERROR. The directory offers this as one switch while worst_status filters a single state, so the export has to express the pair itself. It must not be combined with worst_status. |






<a name="metaxisdata-v1-FailureSample"></a>

### FailureSample
FailureSample is one failed row, already truncated.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| columns | [ColumnValue](#metaxisdata-v1-ColumnValue) | repeated |  |






<a name="metaxisdata-v1-FreshnessConfig"></a>

### FreshnessConfig
FreshnessConfig measures how long ago the newest timestamp is. A NULL newest
timestamp follows on_empty.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| timestamp_column | [string](#string) |  |  |
| max_lag_seconds | [int32](#int32) |  |  |
| warn_lag_seconds | [int32](#int32) | optional |  |






<a name="metaxisdata-v1-GetQualityAgentActivityRequest"></a>

### GetQualityAgentActivityRequest
GetQualityAgentActivityRequest reads the live activity of one agent&#39;s lead
conversation.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent} |






<a name="metaxisdata-v1-GetQualityAgentAskRequest"></a>

### GetQualityAgentAskRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentAsks/{quality_agent_ask} |






<a name="metaxisdata-v1-GetQualityAgentDecisionRequestRequest"></a>

### GetQualityAgentDecisionRequestRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentRequests/{quality_agent_request} |






<a name="metaxisdata-v1-GetQualityAgentRequest"></a>

### GetQualityAgentRequest
GetQualityAgentRequest reads one agent with its configuration.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent} |






<a name="metaxisdata-v1-GetQualityAgentSessionRequest"></a>

### GetQualityAgentSessionRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentSessions/{quality_agent_session} |






<a name="metaxisdata-v1-GetQualityAgentUsageRequest"></a>

### GetQualityAgentUsageRequest
GetQualityAgentUsageRequest reads one agent&#39;s model-token consumption.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent} |
| days | [int32](#int32) |  | Daily buckets to return, ending with today. 0 means 30; values above 90 are clamped to 90. |






<a name="metaxisdata-v1-GetQualityCodeTableRequest"></a>

### GetQualityCodeTableRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityCodeTables/{quality_code_table} |






<a name="metaxisdata-v1-GetQualityConsumptionCoverageRequest"></a>

### GetQualityConsumptionCoverageRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| page_size | [int32](#int32) |  | How many gaps to return, 0-100. Zero means 20; a larger value is coerced to 100. The counts always cover the whole workspace. |






<a name="metaxisdata-v1-GetQualityConsumptionCoverageResponse"></a>

### GetQualityConsumptionCoverageResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| consumed_asset_count | [int32](#int32) |  | Registry assets that at least one other object&#39;s lineage reads, under a live instance and of the four object types a check can watch. This denominator is not the overview&#39;s: there, every monitorable object counts. |
| monitored_asset_count | [int32](#int32) |  | Of those, assets with at least one enabled check. |
| gap_count | [int32](#int32) |  | How many consumed assets have no enabled check. |
| gaps | [QualityConsumptionGap](#metaxisdata-v1-QualityConsumptionGap) | repeated | The gaps with the most direct readers, highest first, at most page_size. |






<a name="metaxisdata-v1-GetQualityContractRequest"></a>

### GetQualityContractRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| target_guid | [string](#string) |  |  |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  | The target&#39;s object type. Optional when rules already exist. |






<a name="metaxisdata-v1-GetQualityContractRevisionRequest"></a>

### GetQualityContractRevisionRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| target_guid | [string](#string) |  |  |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| version | [int32](#int32) |  |  |






<a name="metaxisdata-v1-GetQualityContractRevisionResponse"></a>

### GetQualityContractRevisionResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| revision | [QualityContractRevision](#metaxisdata-v1-QualityContractRevision) |  |  |
| checks | [QualityContractCheck](#metaxisdata-v1-QualityContractCheck) | repeated |  |






<a name="metaxisdata-v1-GetQualityExecutionRequest"></a>

### GetQualityExecutionRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityExecutions/{quality_execution} |






<a name="metaxisdata-v1-GetQualityGateRequest"></a>

### GetQualityGateRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| target_guids | [string](#string) | repeated | The targets to decide, 1 to 50 metadata GUIDs. A GUID the metadata registry does not know is NOT_FOUND rather than a vacuous pass: a typo in a pipeline definition has to fail loudly, because the whole point of the call is to notice when nothing is watching. |
| max_age_seconds | [int64](#int64) |  | How old a passing result may be and still count as a decision, in seconds. 0 means age never invalidates a result. A FAIL is never invalidated by age. |






<a name="metaxisdata-v1-GetQualityIssueRequest"></a>

### GetQualityIssueRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityIssues/{quality_issue} |






<a name="metaxisdata-v1-GetQualityLLMUsageRequest"></a>

### GetQualityLLMUsageRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |






<a name="metaxisdata-v1-GetQualityOverviewRequest"></a>

### GetQualityOverviewRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| trend_days | [int32](#int32) |  | How many days the trend covers, 1-30. Zero means seven. |






<a name="metaxisdata-v1-GetQualityRuleRequest"></a>

### GetQualityRuleRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityRules/{quality_rule} |






<a name="metaxisdata-v1-GetQualityRuleTemplateRequest"></a>

### GetQualityRuleTemplateRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityRuleTemplates/{quality_rule_template} |






<a name="metaxisdata-v1-GetQualityRuleTrendRequest"></a>

### GetQualityRuleTrendRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityRules/{quality_rule} |
| limit | [int32](#int32) |  | How many of the check&#39;s most recent judged executions to read. Omitted or non-positive means the default of 30; values above 90 are coerced to 90, the execution retention window in days. |






<a name="metaxisdata-v1-GetQualityRunRequest"></a>

### GetQualityRunRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityRuns/{quality_run} |






<a name="metaxisdata-v1-GetQualitySuggestionRequest"></a>

### GetQualitySuggestionRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualitySuggestions/{quality_suggestion} |






<a name="metaxisdata-v1-GetQualityTargetImpactRequest"></a>

### GetQualityTargetImpactRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| target | [QualityTargetKey](#metaxisdata-v1-QualityTargetKey) |  | The target whose impact to read. The target does not have to be monitored or to still resolve: lineage recorded before it disappeared is still walked. |
| depth | [int32](#int32) |  | How many lineage levels downstream to walk, 0-3. Zero means two; a larger value is coerced to three. The upstream walk behind the root causes is always two levels. |
| as_of | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The instant the root-cause window ends: the start of the failure being explained. Zero means now; a value in the future is read as now. |
| window_hours | [int32](#int32) |  | How far back root-cause evidence is looked for, in hours 0-168. Zero means 24; a larger value is coerced to 168. |






<a name="metaxisdata-v1-GetQualityTargetImpactResponse"></a>

### GetQualityTargetImpactResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| downstream_assets | [QualityImpactAsset](#metaxisdata-v1-QualityImpactAsset) | repeated | The assets the target&#39;s data reaches downstream, nearest first. Only the object types a check can watch are listed; a reported statement, an external dataset or an object that no longer exists is walked through but counted in omitted_downstream_count instead. |
| root_causes | [QualityRootCauseCandidate](#metaxisdata-v1-QualityRootCauseCandidate) | repeated | Upstream targets with root-cause evidence inside the window, strongest first: a target with failing checks outranks one whose structure changed, then the nearer one wins, then the more recent evidence. |
| depth_reached | [int32](#int32) |  | The largest distance a downstream asset was found at; 0 when nothing is recorded downstream. |
| downstream_truncated | [bool](#bool) |  | Whether the node or time budget cut the downstream walk short. |
| omitted_downstream_count | [int32](#int32) |  | How many walked downstream objects are not listed as assets. A floor when downstream_truncated is true. |
| upstream_truncated | [bool](#bool) |  | Whether the two-level upstream walk was cut short by its node budget. |
| omitted_root_cause_count | [int32](#int32) |  | How many root-cause candidates were found beyond the twenty returned. |
| window_start | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The window the root causes were read from: [window_start, window_end]. |
| window_end | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="metaxisdata-v1-GetQualityTargetRequest"></a>

### GetQualityTargetRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| target_guid | [string](#string) |  | The target&#39;s metadata GUID. Required. |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  | The target&#39;s object type. Optional when rules already exist, because their own target carries it; required to resolve a target that has no rules yet. |






<a name="metaxisdata-v1-GetQualityTargetResponse"></a>

### GetQualityTargetResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| summary | [QualityTargetSummary](#metaxisdata-v1-QualityTargetSummary) |  | The target&#39;s health summary, the same shape the directory lists. |
| quality_rules | [QualityRule](#metaxisdata-v1-QualityRule) | repeated | Every live rule on the target, with its latest result. |
| open_issues | [QualityIssue](#metaxisdata-v1-QualityIssue) | repeated | Unresolved issues (OPEN or ACKNOWLEDGED) opened by the target&#39;s rules.

AI drafts are deliberately absent: reading them needs the suggest permission, which this RPC does not require, so the client reads the queue separately when it holds it. |
| orphaned_reason | [string](#string) |  | Why the target no longer resolves; empty while healthy. The rules stay readable when it is set, because their target path is a snapshot. |
| rule_history | [QualityRuleHistory](#metaxisdata-v1-QualityRuleHistory) | repeated | Each rule&#39;s recent completed executions, newest first, so the workspace can draw a per-rule history strip without one request per rule. Rules with no completed execution are absent. |
| target_columns | [QualityTargetColumn](#metaxisdata-v1-QualityTargetColumn) | repeated | The target&#39;s current columns, from the resolved metadata. The workspace uses them for the coverage card and the check dialog&#39;s column fields; unlike ListMetadata(COLUMN) this also covers views and external tables. |






<a name="metaxisdata-v1-GetQualityTargetScheduleRequest"></a>

### GetQualityTargetScheduleRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| target_guid | [string](#string) |  | The target&#39;s metadata GUID. Required. |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  | The target&#39;s object type. Optional when rules already exist, because their own target carries it; required to resolve a target that has no rules yet. |






<a name="metaxisdata-v1-GroupCheckConfig"></a>

### GroupCheckConfig
GroupCheckConfig bounds the row count of each group a set of columns forms.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| columns | [string](#string) | repeated | The grouping columns, 1-5 of them. |
| min_rows_per_group | [int64](#int64) | optional | At least one bound is required. |
| max_rows_per_group | [int64](#int64) | optional |  |
| fail_threshold | [double](#double) | optional | Groups outside the bounds tolerated, measured per threshold_metric. |
| warn_threshold | [double](#double) | optional |  |






<a name="metaxisdata-v1-ListColumnLabelsRequest"></a>

### ListColumnLabelsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| page_size | [int32](#int32) |  | The maximum number of labels to return. If unspecified, at most 50 are returned. The maximum value is 1000; values above 1000 are coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous ListColumnLabels call. Provide this to retrieve the subsequent page. |
| table_guid | [string](#string) |  | The globally unique metadata GUID of the table. |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| columns | [string](#string) | repeated | The columns to read; empty means every labeled column. |






<a name="metaxisdata-v1-ListColumnLabelsResponse"></a>

### ListColumnLabelsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| column_labels | [ColumnSemanticLabel](#metaxisdata-v1-ColumnSemanticLabel) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListColumnProfilesRequest"></a>

### ListColumnProfilesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| page_size | [int32](#int32) |  | The maximum number of profiles to return. If unspecified, at most 50 are returned. The maximum value is 1000; values above 1000 are coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous ListColumnProfiles call. Provide this to retrieve the subsequent page. |
| table_guid | [string](#string) |  | The globally unique metadata GUID of the table. |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| columns | [string](#string) | repeated | The columns to read; empty means every profiled column. |






<a name="metaxisdata-v1-ListColumnProfilesResponse"></a>

### ListColumnProfilesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| column_profiles | [ColumnProfile](#metaxisdata-v1-ColumnProfile) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityAgentAsksRequest"></a>

### ListQualityAgentAsksRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent} |
| status | [QualityAgentAskStatus](#metaxisdata-v1-QualityAgentAskStatus) |  | UNSPECIFIED lists open and answered asks. |
| page_size | [int32](#int32) |  |  |
| page_token | [string](#string) |  |  |
| statuses | [QualityAgentAskStatus](#metaxisdata-v1-QualityAgentAskStatus) | repeated | When non-empty, lists these statuses instead of status. It lets the owner conversation read one history page covering answered, resolved and dismissed. |






<a name="metaxisdata-v1-ListQualityAgentAsksResponse"></a>

### ListQualityAgentAsksResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_agent_asks | [QualityAgentAsk](#metaxisdata-v1-QualityAgentAsk) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityAgentCaseActionsRequest"></a>

### ListQualityAgentCaseActionsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent} |
| case | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentCases/{quality_agent_case}. Emitting it narrows the read to one work item&#39;s timeline; leaving it empty lists every write the agent made, which no product screen shows any more. |
| page_size | [int32](#int32) |  | The maximum number of actions to return. If unspecified, at most 50 are returned. The maximum value is 200; values above 200 are coerced to 200. |
| page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityAgentCaseActionsResponse"></a>

### ListQualityAgentCaseActionsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_agent_case_actions | [QualityAgentCaseAction](#metaxisdata-v1-QualityAgentCaseAction) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityAgentCasesRequest"></a>

### ListQualityAgentCasesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent} |
| states | [QualityAgentCaseState](#metaxisdata-v1-QualityAgentCaseState) | repeated | Restrict the list to these states; empty lists every state. |
| page_size | [int32](#int32) |  | The maximum number of cases to return. If unspecified, at most 50 are returned. The maximum value is 200; values above 200 are coerced to 200. |
| page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityAgentCasesResponse"></a>

### ListQualityAgentCasesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_agent_cases | [QualityAgentCase](#metaxisdata-v1-QualityAgentCase) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityAgentConversationMessagesRequest"></a>

### ListQualityAgentConversationMessagesRequest
ListQualityAgentConversationMessagesRequest reads the agent&#39;s conversation.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent} |
| page_size | [int32](#int32) |  |  |
| page_token | [string](#string) |  | A page token from a previous response; walks the newest page towards older ones. It is an offset, so a live append can repeat or skip a boundary row; walk history with before_seq while replies are still arriving. Mutually exclusive with after_seq and before_seq. |
| after_seq | [int64](#int64) |  | Return messages with seq greater than this, ascending; the polling watermark. Mutually exclusive with page_token and before_seq. |
| before_seq | [int64](#int64) |  | Return the page of messages with seq less than this, in chronological order (oldest first). It is how the UI walks older history while a live reply appends rows; the offset page_token cannot stay anchored under appends. The page carries no next_page_token: keep asking with the oldest loaded seq for as long as the page comes back full. Mutually exclusive with page_token and after_seq. |






<a name="metaxisdata-v1-ListQualityAgentConversationMessagesResponse"></a>

### ListQualityAgentConversationMessagesResponse
ListQualityAgentConversationMessagesResponse is one chronological page.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_agent_conversation_messages | [QualityAgentSessionMessage](#metaxisdata-v1-QualityAgentSessionMessage) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityAgentDraftsRequest"></a>

### ListQualityAgentDraftsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent} |
| page_size | [int32](#int32) |  | The maximum number of drafts to return. If unspecified, at most 50 are returned. The maximum value is 200; values above 200 are coerced to 200. |
| page_token | [string](#string) |  | A page token, received from a previous ListQualityAgentDrafts call. Provide this to retrieve the subsequent page. |
| status | [QualitySuggestionStatus](#metaxisdata-v1-QualitySuggestionStatus) |  | UNSPECIFIED lists every status; the drafts page opens on PENDING. |
| target_guid | [string](#string) |  | Restrict the list to one target&#39;s drafts, matched exactly or as a GUID prefix like the review queue&#39;s target filter. Empty lists every target the agent proposed for, including targets that have since left its database scope. |






<a name="metaxisdata-v1-ListQualityAgentDraftsResponse"></a>

### ListQualityAgentDraftsResponse
ListQualityAgentDraftsResponse returns the review queue&#39;s suggestion resources, not children of
the request&#39;s parent, so each name is a qualitySuggestions name.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_suggestions | [QualitySuggestion](#metaxisdata-v1-QualitySuggestion) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityAgentReportsRequest"></a>

### ListQualityAgentReportsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent} |
| page_size | [int32](#int32) |  |  |
| page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityAgentReportsResponse"></a>

### ListQualityAgentReportsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_agent_reports | [QualityAgentReport](#metaxisdata-v1-QualityAgentReport) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityAgentRequestsRequest"></a>

### ListQualityAgentRequestsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent} |
| status | [QualityAgentRequestStatus](#metaxisdata-v1-QualityAgentRequestStatus) |  | UNSPECIFIED lists open and forwarded requests. |
| target_guid | [string](#string) |  |  |
| page_size | [int32](#int32) |  |  |
| page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityAgentRequestsResponse"></a>

### ListQualityAgentRequestsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_agent_requests | [QualityAgentRequest](#metaxisdata-v1-QualityAgentRequest) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityAgentSessionMessagesRequest"></a>

### ListQualityAgentSessionMessagesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentSessions/{quality_agent_session} |
| page_size | [int32](#int32) |  |  |
| page_token | [string](#string) |  | A page token from a previous response; walks the newest page towards older ones. It is an offset, so a live append can repeat or skip a boundary row; walk history with before_seq while rows are still arriving. Mutually exclusive with after_seq and before_seq. |
| after_seq | [int64](#int64) |  | Return messages with seq greater than this, ascending; the polling watermark. Mutually exclusive with page_token and before_seq. |
| before_seq | [int64](#int64) |  | Return the page of messages with seq less than this, in chronological order (oldest first). It is how the UI walks older history while a live wake appends rows; the offset page_token cannot stay anchored under appends. The page carries no next_page_token: keep asking with the oldest loaded seq for as long as the page comes back full. Mutually exclusive with page_token and after_seq. |






<a name="metaxisdata-v1-ListQualityAgentSessionMessagesResponse"></a>

### ListQualityAgentSessionMessagesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_agent_session_messages | [QualityAgentSessionMessage](#metaxisdata-v1-QualityAgentSessionMessage) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityAgentSessionsRequest"></a>

### ListQualityAgentSessionsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| state | [QualityAgentSessionState](#metaxisdata-v1-QualityAgentSessionState) |  | UNSPECIFIED lists every non-archived session. |
| database | [string](#string) |  |  |
| target_guid | [string](#string) |  |  |
| page_size | [int32](#int32) |  |  |
| page_token | [string](#string) |  |  |
| mode | [QualityAgentSessionMode](#metaxisdata-v1-QualityAgentSessionMode) |  | UNSPECIFIED keeps both monitor and triage sessions. |
| agent | [string](#string) |  | Keep only this agent&#39;s sessions. An administrator may omit it to read every session in the workspace; an owner must set it to an agent they own. |
| role | [QualityAgentSessionRole](#metaxisdata-v1-QualityAgentSessionRole) |  | UNSPECIFIED keeps the target work sessions (the subagent roster). |
| parent_session | [string](#string) |  | Keep only the subagents of this lead. Format: workspaces/{workspace}/qualityAgentSessions/{session}. |
| subagent_name | [string](#string) |  | Keep only the subagent with this model-facing name. |
| query | [string](#string) |  | Case-insensitive match against the subagent name or target GUID. |






<a name="metaxisdata-v1-ListQualityAgentSessionsResponse"></a>

### ListQualityAgentSessionsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_agent_sessions | [QualityAgentSession](#metaxisdata-v1-QualityAgentSession) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityAgentsRequest"></a>

### ListQualityAgentsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| page_size | [int32](#int32) |  |  |
| page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityAgentsResponse"></a>

### ListQualityAgentsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_agents | [QualityAgent](#metaxisdata-v1-QualityAgent) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityCodeTablesRequest"></a>

### ListQualityCodeTablesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| page_size | [int32](#int32) |  | The maximum number of tables to return. If unspecified, at most 50 are returned. The maximum value is 1000; values above 1000 are coerced to 1000. |
| page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityCodeTablesResponse"></a>

### ListQualityCodeTablesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_code_tables | [QualityCodeTable](#metaxisdata-v1-QualityCodeTable) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityContractRevisionsRequest"></a>

### ListQualityContractRevisionsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| target_guid | [string](#string) |  |  |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| page_size | [int32](#int32) |  |  |
| page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityContractRevisionsResponse"></a>

### ListQualityContractRevisionsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| revisions | [QualityContractRevision](#metaxisdata-v1-QualityContractRevision) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityCoverageGapsRequest"></a>

### ListQualityCoverageGapsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| page_size | [int32](#int32) |  |  |
| page_token | [string](#string) |  |  |
| instance | [string](#string) |  |  |
| database | [string](#string) |  |  |
| schema | [string](#string) |  |  |
| table | [string](#string) |  |  |
| search | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityCoverageGapsResponse"></a>

### ListQualityCoverageGapsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| gaps | [QualityCoverageGap](#metaxisdata-v1-QualityCoverageGap) | repeated |  |
| next_page_token | [string](#string) |  |  |
| total_size | [int32](#int32) |  |  |






<a name="metaxisdata-v1-ListQualityExecutionsRequest"></a>

### ListQualityExecutionsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| page_size | [int32](#int32) |  | The maximum number of executions to return. If unspecified, at most 50 are returned. The maximum value is 1000; values above 1000 are coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous ListQualityExecutions call. Provide this to retrieve the subsequent page. |
| state | [QualityExecutionState](#metaxisdata-v1-QualityExecutionState) |  | The execution lifecycle to filter by, e.g. only PENDING executions. |
| outcome | [QualityStatus](#metaxisdata-v1-QualityStatus) |  | The quality outcome to filter by, e.g. only failed executions. Matches completed executions only. |
| trigger | [QualityExecutionTrigger](#metaxisdata-v1-QualityExecutionTrigger) |  |  |
| rule | [string](#string) |  | Only the executions of this rule. Format: workspaces/{workspace}/qualityRules/{quality_rule} |
| target_guid | [string](#string) |  | The exact target GUID. |
| instance | [string](#string) |  | Only the executions of rules of this instance. Format: instances/{instance} |
| initiator | [string](#string) |  | Only the executions this principal started. Format: users/{user}. |
| start_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Only the executions started at or after this time. |
| end_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Only the executions started before this time. |
| run | [string](#string) |  | Only the executions planned by this run. Format: workspaces/{workspace}/qualityRuns/{quality_run} |






<a name="metaxisdata-v1-ListQualityExecutionsResponse"></a>

### ListQualityExecutionsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_executions | [QualityExecution](#metaxisdata-v1-QualityExecution) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityIssuesRequest"></a>

### ListQualityIssuesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| page_size | [int32](#int32) |  | The maximum number of issues to return. If unspecified, at most 50 are returned. The maximum value is 1000; values above 1000 are coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous ListQualityIssues call. Provide this to retrieve the subsequent page. |
| status | [QualityIssueStatus](#metaxisdata-v1-QualityIssueStatus) |  |  |
| severity | [QualitySeverity](#metaxisdata-v1-QualitySeverity) |  |  |
| rule | [string](#string) |  | Format: workspaces/{workspace}/qualityRules/{quality_rule} |
| target_guid | [string](#string) |  | The exact target GUID. |
| owner | [string](#string) |  | Only issues of rules owned by this principal. Format: users/{user} |
| start_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Only issues first seen at or after this time. |
| end_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Only issues first seen at or before this time. |






<a name="metaxisdata-v1-ListQualityIssuesResponse"></a>

### ListQualityIssuesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_issues | [QualityIssue](#metaxisdata-v1-QualityIssue) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityPlansRequest"></a>

### ListQualityPlansRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| page_size | [int32](#int32) |  |  |
| page_token | [string](#string) |  |  |
| instance | [string](#string) |  |  |
| database | [string](#string) |  |  |
| schema | [string](#string) |  |  |
| table | [string](#string) |  |  |
| search | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityPlansResponse"></a>

### ListQualityPlansResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| plans | [QualityPlan](#metaxisdata-v1-QualityPlan) | repeated |  |
| next_page_token | [string](#string) |  |  |
| total_size | [int32](#int32) |  |  |






<a name="metaxisdata-v1-ListQualityRuleTemplatesRequest"></a>

### ListQualityRuleTemplatesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| page_size | [int32](#int32) |  | The maximum number of templates to return. If unspecified, at most 50 are returned. The maximum value is 1000; values above 1000 are coerced to 1000. |
| page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityRuleTemplatesResponse"></a>

### ListQualityRuleTemplatesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_rule_templates | [QualityRuleTemplate](#metaxisdata-v1-QualityRuleTemplate) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityRulesRequest"></a>

### ListQualityRulesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| page_size | [int32](#int32) |  | The maximum number of rules to return. If unspecified, at most 50 are returned. The maximum value is 1000; values above 1000 are coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous ListQualityRules call. Provide this to retrieve the subsequent page. |
| instance | [string](#string) |  | The following four filters are GUID path prefixes, not name matches: a rule matches when its target GUID starts with the given prefix. &#34;instance_1&#34; therefore selects every rule in that instance, whatever database or table it watches. |
| database | [string](#string) |  |  |
| schema | [string](#string) |  |  |
| table | [string](#string) |  |  |
| target_guid | [string](#string) |  | The exact target GUID. |
| dimension | [QualityDimension](#metaxisdata-v1-QualityDimension) |  |  |
| rule_type | [QualityRuleType](#metaxisdata-v1-QualityRuleType) |  |  |
| severity | [QualitySeverity](#metaxisdata-v1-QualitySeverity) |  |  |
| state | [QualityRuleState](#metaxisdata-v1-QualityRuleState) |  |  |
| owner | [string](#string) |  | Format: users/{user}. Empty means every owner. |
| search | [string](#string) |  | A substring match over the title and description. |
| owner_unassigned | [bool](#bool) |  | When true, only rules with no owner are returned. It cannot be combined with a non-empty owner. |






<a name="metaxisdata-v1-ListQualityRulesResponse"></a>

### ListQualityRulesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_rules | [QualityRule](#metaxisdata-v1-QualityRule) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityRunsRequest"></a>

### ListQualityRunsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| page_size | [int32](#int32) |  | The maximum number of runs to return. If unspecified, at most 50 are returned. The maximum value is 1000; values above 1000 are coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous ListQualityRuns call. |
| target_guid | [string](#string) |  | Only runs that belong to this target GUID. |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  | The target&#39;s object type. Optional when the caller only knows the GUID; the target workspace passes it because a GUID is not unique across object types. |
| instance | [string](#string) |  | Only runs admitted against this instance. Format: instances/{instance} |
| trigger | [QualityExecutionTrigger](#metaxisdata-v1-QualityExecutionTrigger) |  |  |
| state | [QualityExecutionState](#metaxisdata-v1-QualityExecutionState) |  |  |
| outcome | [QualityStatus](#metaxisdata-v1-QualityStatus) |  |  |
| start_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Only runs started at or after this time. |
| end_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Only runs started before this time. |






<a name="metaxisdata-v1-ListQualityRunsResponse"></a>

### ListQualityRunsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_runs | [QualityRun](#metaxisdata-v1-QualityRun) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualitySuggestionsRequest"></a>

### ListQualitySuggestionsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| page_size | [int32](#int32) |  | The maximum number of suggestions to return. If unspecified, at most 50 are returned. The maximum value is 1000; values above 1000 are coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous ListQualitySuggestions call. Provide this to retrieve the subsequent page. |
| status | [QualitySuggestionStatus](#metaxisdata-v1-QualitySuggestionStatus) |  |  |
| kind | [QualitySuggestionKind](#metaxisdata-v1-QualitySuggestionKind) |  |  |
| source | [QualitySuggestionSource](#metaxisdata-v1-QualitySuggestionSource) |  |  |
| target_guid | [string](#string) |  | The exact target GUID. |
| instance | [string](#string) |  | The following four filters are GUID path prefixes, the same shape as ListQualityRules: a suggestion matches when its target GUID starts with the given prefix, so &#34;instance_1&#34; selects every suggestion for that instance. |
| database | [string](#string) |  |  |
| schema | [string](#string) |  |  |
| table | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualitySuggestionsResponse"></a>

### ListQualitySuggestionsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_suggestions | [QualitySuggestion](#metaxisdata-v1-QualitySuggestion) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityTargetsRequest"></a>

### ListQualityTargetsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| page_size | [int32](#int32) |  | The maximum number of targets to return. If unspecified, at most 50 are returned. The maximum value is 1000; values above 1000 are coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous ListQualityTargets call. |
| instance | [string](#string) |  | The following four filters are GUID path prefixes, the same shape as ListQualityRules: a target matches when its GUID starts with the prefix. |
| database | [string](#string) |  |  |
| schema | [string](#string) |  |  |
| table | [string](#string) |  |  |
| search | [string](#string) |  | A case-insensitive substring over the target&#39;s path and GUID. |
| worst_status | [QualityStatus](#metaxisdata-v1-QualityStatus) |  | Only targets whose worst latest result is this status. UNSPECIFIED keeps every target, including those whose rules have not run yet. |
| has_open_issue | [bool](#bool) |  | Only targets with at least one unresolved issue. |
| has_pending_draft | [bool](#bool) |  | Only targets with at least one pending AI draft. |
| order_by | [QualityTargetOrder](#metaxisdata-v1-QualityTargetOrder) |  |  |
| targets | [QualityTargetKey](#metaxisdata-v1-QualityTargetKey) | repeated | The exact targets to return, in addition to the filters above. It is how the metadata browser reads the trust signals of the objects it lists in one call. At most 200 keys are accepted. A selection is not paged: page_size, page_token and order_by are ignored, the response keeps the request order, and a key with no non-archived check is absent — that target is not monitored. A target whose checks are all paused is still returned, with enabled_rule_count = 0. |






<a name="metaxisdata-v1-ListQualityTargetsResponse"></a>

### ListQualityTargetsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_targets | [QualityTargetSummary](#metaxisdata-v1-QualityTargetSummary) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-NullPercentConfig"></a>

### NullPercentConfig
NullPercentConfig bounds a column&#39;s nulls. Exactly one of the count pair and
the percentage pair carries the fail threshold; each pair&#39;s warn field is
optional and must not exceed the fail threshold.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| column | [string](#string) |  |  |
| max_null_count | [int64](#int64) | optional |  |
| warn_null_count | [int64](#int64) | optional |  |
| max_null_pct | [double](#double) | optional |  |
| warn_null_pct | [double](#double) | optional |  |
| null_values | [string](#string) | repeated | Values that also count as missing, besides SQL NULL. Encoded as strings and converted with the column&#39;s type; at most 20. |






<a name="metaxisdata-v1-PauseQualityAgentRequest"></a>

### PauseQualityAgentRequest
PauseQualityAgentRequest pauses an active agent without disabling its identity.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent} |






<a name="metaxisdata-v1-PreviewQualityRuleRequest"></a>

### PreviewQualityRuleRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| rule | [QualityRule](#metaxisdata-v1-QualityRule) |  | The rule to validate, typically one that has not been saved yet. |






<a name="metaxisdata-v1-PreviewQualityRuleResponse"></a>

### PreviewQualityRuleResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| compiled_sql | [string](#string) |  | The SQL the rule compiles to, for the editor&#39;s query preview. |
| referenced_columns | [string](#string) | repeated | The target columns the compiled SQL reads. |
| parameters | [string](#string) | repeated | The filter values the compiler bound, encoded for display, in the order the placeholders appear in compiled_sql. |
| reference_sql | [string](#string) |  | The statement that reads a reconciliation&#39;s reference side alone, when the reference needs its own connection. Empty when both sides compile to compiled_sql, which is the case whenever they share a connection. |
| reference_parameters | [string](#string) | repeated | The values bound to reference_sql, in placeholder order. |






<a name="metaxisdata-v1-ProfileColumnsRequest"></a>

### ProfileColumnsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| table_guid | [string](#string) |  | The globally unique metadata GUID of the table. |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| columns | [string](#string) | repeated | The columns to profile; empty means every column of the table. At most 50. |






<a name="metaxisdata-v1-ProfileColumnsResponse"></a>

### ProfileColumnsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| column_profiles | [ColumnProfile](#metaxisdata-v1-ColumnProfile) | repeated |  |






<a name="metaxisdata-v1-ProfileValue"></a>

### ProfileValue
ProfileValue is one frequent value of a low-cardinality column.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| value | [string](#string) |  |  |
| count | [int64](#int64) |  |  |






<a name="metaxisdata-v1-PublishQualityContractRequest"></a>

### PublishQualityContractRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| target_guid | [string](#string) |  |  |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| note | [string](#string) |  | Why this version exists; shown in the history. |






<a name="metaxisdata-v1-PublishQualityContractResponse"></a>

### PublishQualityContractResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| contract | [QualityContract](#metaxisdata-v1-QualityContract) |  |  |
| revision | [QualityContractRevision](#metaxisdata-v1-QualityContractRevision) |  |  |
| no_changes | [bool](#bool) |  | True when the live state already matched the newest published version, so no new version was created. |






<a name="metaxisdata-v1-QualityAgent"></a>

### QualityAgent
QualityAgent is one built-in quality agent: a service-account identity that exists
only as the in-process runner&#39;s IAM and audit actor, plus the runtime configuration
an administrator edits. There is no token or external API surface.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent} |
| display_name | [string](#string) |  |  |
| description | [string](#string) |  |  |
| created_by | [string](#string) |  | Format: users/{user}. Empty when unknown. |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| state | [QualityAgentState](#metaxisdata-v1-QualityAgentState) |  | Runtime state; DISABLED is permanent. |
| owner | [string](#string) |  | Format: users/{user}. The owner is the only caller who may talk to the agent. |
| databases | [string](#string) | repeated | Database resource names in scope: instances/{instance}/databases/{database}. |
| capabilities | [string](#string) | repeated | Capability ids: &#34;suggest&#34;, &#34;adopt&#34;, &#34;patrol&#34;; extensible server-side. |
| report_schedule | [QualityAgentReportSchedule](#metaxisdata-v1-QualityAgentReportSchedule) |  |  |
| adoption | [QualityAgentAdoptionSetting](#metaxisdata-v1-QualityAgentAdoptionSetting) |  |  |
| conversation | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentSessions/{session}. The agent&#39;s conversation session, created lazily. |
| update_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| language | [string](#string) |  | BCP-47 tag of the language the agent writes owner-visible prose in. Empty follows the owner&#39;s profile language; supported values are en-US and zh-CN. |
| adoption_status | [QualityAgentAdoptionStatus](#metaxisdata-v1-QualityAgentAdoptionStatus) |  | What auto-adoption has actually done recently; read-only. |
| provider_profile | [string](#string) |  | The LLM provider profile this agent&#39;s model calls use, as a profile resource name (&#34;llm-provider-profiles/{id}&#34;). Required and set together with provider_model, which that profile must currently enable. |
| provider_model | [string](#string) |  | The model this agent runs on, as the provider profile records it. Required and set together with provider_profile; one profile can enable several models at different prices, so the model is never inferred. |
| viewer_permissions | [QualityAgentViewerPermissions](#metaxisdata-v1-QualityAgentViewerPermissions) |  | Permissions computed by the server for the calling user. Clients must read these instead of deriving chat/management rights from the owner string. |
| owner_display_name | [string](#string) |  | The owner&#39;s display name, resolved server-side so a client without the user-directory permission can still show a name. Empty when unknown. |






<a name="metaxisdata-v1-QualityAgentActivity"></a>

### QualityAgentActivity
QualityAgentActivity is the live runtime projection of one agent: what its lead
conversation is doing, why it is idle, and one count of background work. It is
not the lifecycle state and it is never stored.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| conversation | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentSessions/{session}. The lead conversation; empty before it exists. |
| activity | [QualityAgentSessionActivity](#metaxisdata-v1-QualityAgentSessionActivity) |  | What the lead conversation is doing; IDLE when it is not running. |
| runner_enabled | [bool](#bool) |  | The workspace switch that gates every wake; false means no session can start. |
| pending | [bool](#bool) |  | The lead is due but no wake has claimed it yet. A due wake is claimed within a tick; a saturated or blocked runtime can delay it. |
| running_subagents | [int32](#int32) |  | Target sessions with a live lease. A background digest, not the status. |
| next_wake_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The lead&#39;s scheduled wake. A message or a subagent request moves it to now, so this is a floor, not a promise. |
| blocked_code | [string](#string) |  | A runtime block that stops the lead from waking; empty when it can run. |
| blocked_reason | [string](#string) |  |  |
| observed_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The server time the projection was taken at. |






<a name="metaxisdata-v1-QualityAgentAdoptionSetting"></a>

### QualityAgentAdoptionSetting
QualityAgentAdoptionSetting is the guardrail configuration of the adopt capability.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| mode | [QualityAgentAdoptionMode](#metaxisdata-v1-QualityAgentAdoptionMode) |  |  |
| rule_types | [QualityRuleType](#metaxisdata-v1-QualityRuleType) | repeated | Rule types eligible for automatic adoption; empty means the server default low-risk set. |
| confidence_threshold | [double](#double) |  | Minimum confidence (0..1) a draft needs; 0 means the server default (0.7). |
| max_per_day | [int32](#int32) |  | Daily adoption ceiling; 0 means the server default (10). |
| allow_critical | [bool](#bool) |  | Whether critical assets may be auto-adopted; default false. |






<a name="metaxisdata-v1-QualityAgentAdoptionStatus"></a>

### QualityAgentAdoptionStatus
QualityAgentAdoptionStatus is the effective outcome of the configured guardrails,
so an owner can tell &#34;nothing was eligible&#34; from &#34;the write kept failing&#34;.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| adopted_last_24h | [int32](#int32) |  | Adoptions the agent started on its own or through the owner-requested tool; the value the daily autonomous ceiling counts. A person&#39;s approval is approved_last_24h, not this. |
| failed_last_24h | [int32](#int32) |  |  |
| pending_draft_count | [int32](#int32) |  |  |
| last_failure_reason | [string](#string) |  | The most recent write failure, with its error class; empty when none. |
| last_failure_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| approved_last_24h | [int32](#int32) |  | Checks a person approved from the agent page in the last 24 hours. It is recorded for the owner&#39;s accounting but never spends the autonomous ceiling. |






<a name="metaxisdata-v1-QualityAgentAnswer"></a>

### QualityAgentAnswer
QualityAgentAnswer is the owner&#39;s answer to one QualityAgentQuestion. Selected
holds option labels; custom replaces a single choice and supplements a
multi-select answer. Empty selected and empty custom is an explicit skip.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  | The answered QualityAgentQuestion.id. |
| selected | [string](#string) | repeated | Selected option labels; each must be one of the question&#39;s offered labels. |
| custom | [string](#string) |  | Free-form answer. |






<a name="metaxisdata-v1-QualityAgentAsk"></a>

### QualityAgentAsk
QualityAgentAsk is one owner-facing question from the lead. It can cover several
requests through their ask link.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentAsks/{quality_agent_ask} |
| agent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent} |
| kind | [QualityAgentAskKind](#metaxisdata-v1-QualityAgentAskKind) |  |  |
| status | [QualityAgentAskStatus](#metaxisdata-v1-QualityAgentAskStatus) |  |  |
| title | [string](#string) |  |  |
| question | [string](#string) |  |  |
| conversation | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentSessions/{session}; the lead conversation the question was written into. |
| message_seq | [int64](#int64) |  | The transcript seq of the question. |
| answered_by | [string](#string) |  | Format: users/{user}; empty until the owner answers. |
| answer_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| answer_message_seq | [int64](#int64) |  | The transcript seq of the owner&#39;s answer. |
| resolve_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| update_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| targets | [QualityTarget](#metaxisdata-v1-QualityTarget) | repeated | The targets whose requests this question covers. |
| request_count | [int32](#int32) |  | How many requests the answer covers. |
| questions | [QualityAgentQuestion](#metaxisdata-v1-QualityAgentQuestion) | repeated | The structured questions. A legacy ask has none and falls back to question. |
| answers | [QualityAgentAnswer](#metaxisdata-v1-QualityAgentAnswer) | repeated | The owner&#39;s structured answers; empty until the ask is answered. |
| check_refs | [QualityAgentCheckRef](#metaxisdata-v1-QualityAgentCheckRef) | repeated | The checks the ask&#39;s requests name, resolved from their work items so the owner can open the check a question is about instead of reading a resource name in the prose. |






<a name="metaxisdata-v1-QualityAgentCase"></a>

### QualityAgentCase
QualityAgentCase is one durable work item: a check the agent could not settle by itself, the
failure class that explains why, and the state the next wake resumes from. It is not the issue
ledger — a FAIL is a conclusion about the data and becomes an issue, while a check that cannot
produce a verdict becomes a case.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentCases/{quality_agent_case} |
| agent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent} |
| target | [QualityTarget](#metaxisdata-v1-QualityTarget) |  |  |
| check | [string](#string) |  | Format: workspaces/{workspace}/qualityRules/{quality_rule}; empty for a target-level case. |
| class | [string](#string) |  | The failure class this case is about (store FailureClass); empty until diagnosed. |
| state | [QualityAgentCaseState](#metaxisdata-v1-QualityAgentCaseState) |  |  |
| attempts | [int32](#int32) |  | Attempts is how many repairs have been spent on this case, and max_attempts is the budget; reaching it freezes the case. |
| max_attempts | [int32](#int32) |  |  |
| field | [string](#string) |  | The config field the diagnosis named, in dotted form, e.g. range.min. |
| summary | [string](#string) |  | One sentence naming the check and explaining the failure, for a person reading the board. |
| resolution | [string](#string) |  | How the case ended, empty while it is open. |
| next_action_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the next look is due: a case waiting for a verification run names the instant instead of sleeping until the session&#39;s idle cadence. |
| execution | [string](#string) |  | Format: workspaces/{workspace}/qualityExecutions/{quality_execution}; the run the case was opened on. |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| update_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| check_ref | [QualityAgentCheckRef](#metaxisdata-v1-QualityAgentCheckRef) |  |  |






<a name="metaxisdata-v1-QualityAgentCaseAction"></a>

### QualityAgentCaseAction
QualityAgentCaseAction is one write an agent made to one check: what it did, to which field, from
which definition revision to which, and which execution it planned. Only applied writes are
recorded — a refused write is a metric, not a ledger row.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentCaseActions/{quality_agent_case_action} |
| agent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent} |
| case | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentCases/{quality_agent_case}; empty when the write belonged to no work item (an owner-requested run). |
| check | [string](#string) |  | Format: workspaces/{workspace}/qualityRules/{quality_rule}; empty when the check has since been hard-deleted. |
| target | [QualityTarget](#metaxisdata-v1-QualityTarget) |  |  |
| action | [QualityAgentCaseActionKind](#metaxisdata-v1-QualityAgentCaseActionKind) |  |  |
| field | [string](#string) |  | The config field a REVISE or PROPOSE named, in dotted form. |
| from_revision | [int32](#int32) |  | The definition revisions the write produced; equal for an action that wrote no definition. |
| to_revision | [int32](#int32) |  |  |
| execution | [string](#string) |  | Format: workspaces/{workspace}/qualityExecutions/{quality_execution}; the run the write planned, when it planned one. |
| reason | [string](#string) |  | The action&#39;s own note; only a CONTROL carries one (the requested control action). |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| check_ref | [QualityAgentCheckRef](#metaxisdata-v1-QualityAgentCheckRef) |  |  |






<a name="metaxisdata-v1-QualityAgentCheckRef"></a>

### QualityAgentCheckRef
QualityAgentCheckRef is the readable identity of one check an owner-facing row is about: a work
item, one write, or a question. The rows store the check&#39;s numeric row id, so the service resolves
it here and no reader is handed an internal id.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| number | [int64](#int64) |  | The public citation number an owner writes as #3501. |
| title | [string](#string) |  |  |
| rule | [string](#string) |  | Format: workspaces/{workspace}/qualityRules/{quality_rule} |
| path | [QualityTargetPath](#metaxisdata-v1-QualityTargetPath) |  | Where the check&#39;s target lived when the check was saved. |






<a name="metaxisdata-v1-QualityAgentFieldPatch"></a>

### QualityAgentFieldPatch
QualityAgentFieldPatch is one change an agent proposes to a check: the config field, the
value it would take, and why. The agent may not apply it, so the patch is what a person
reads before editing: the value already passed the same validation a save runs.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| field | [string](#string) |  | The dotted config path, e.g. range.min. |
| value | [string](#string) |  | The value the field would take. |
| base_revision | [int32](#int32) |  | The revision the proposal was computed from; zero when the check has no revision. |
| effect | [string](#string) |  | SUBJECT, CRITERION or EXECUTABILITY: what the change touches. It is derived from the failure the case diagnosed, never sent by the agent. |
| rationale | [string](#string) |  | Why the agent proposes it. |






<a name="metaxisdata-v1-QualityAgentFile"></a>

### QualityAgentFile
QualityAgentFile is one file the quality agent copied out of its sandbox
workspace and delivered to a person. It is the metadata projection of the
stored file; the bytes are fetched with DownloadQualityAgentFile.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentFiles/{quality_agent_file} |
| display_name | [string](#string) |  | The name a person sees and the download&#39;s file name. |
| content_type | [string](#string) |  |  |
| size_bytes | [int64](#int64) |  |  |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="metaxisdata-v1-QualityAgentQuestion"></a>

### QualityAgentQuestion
QualityAgentQuestion is one decision in an ask. The id is stable within the ask
and is echoed by the answer, so several questions in one ask stay routable.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  | Stable within the ask; echoed by QualityAgentAnswer.id. |
| header | [string](#string) |  | Optional short heading, such as &#34;Confirm&#34; or &#34;Choose Mode&#34;. |
| question | [string](#string) |  |  |
| detail | [string](#string) |  | Supporting detail rendered with the question but kept out of option labels. |
| options | [QualityAgentQuestionOption](#metaxisdata-v1-QualityAgentQuestionOption) | repeated | Choices a UI can render as buttons. Empty means a free-text answer. |
| multi_select | [bool](#bool) |  | Whether more than one option may be selected. Defaults to single-select. |
| requests | [string](#string) | repeated | Request resource names this question decides. In a multi-question ask every question names a non-empty subset and the subsets are disjoint and cover the ask&#39;s requests; one question may leave it empty to cover them all. |






<a name="metaxisdata-v1-QualityAgentQuestionOption"></a>

### QualityAgentQuestionOption
QualityAgentQuestionOption is one selectable answer offered to the owner. The
label is both the user-facing text and the model-facing answer value, so an
option is data the answer can name, not presentation the server has to parse.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| label | [string](#string) |  |  |
| description | [string](#string) |  | Optional supporting text rendered beside the label. Never enters the answer. |






<a name="metaxisdata-v1-QualityAgentReport"></a>

### QualityAgentReport
QualityAgentReport is one deterministic patrol report over an agent&#39;s scope.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentReports/{quality_agent_report} |
| agent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent} |
| period_kind | [QualityAgentReportPeriod](#metaxisdata-v1-QualityAgentReportPeriod) |  |  |
| period_key | [string](#string) |  | Stable period identity: YYYY-MM-DD for daily, ISO year-week for weekly. |
| period_start | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| period_end | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| databases | [string](#string) | repeated | Database resource names the report covers. |
| target_count | [int32](#int32) |  |  |
| covered_target_count | [int32](#int32) |  |  |
| rule_count | [int32](#int32) |  |  |
| execution_count | [int32](#int32) |  |  |
| passed_count | [int32](#int32) |  |  |
| warned_count | [int32](#int32) |  |  |
| failed_count | [int32](#int32) |  |  |
| errored_count | [int32](#int32) |  |  |
| new_issue_count | [int32](#int32) |  |  |
| open_issue_count | [int32](#int32) |  |  |
| pending_proposal_count | [int32](#int32) |  |  |
| body_markdown | [string](#string) |  |  |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| generate_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| repaired_count | [int32](#int32) |  | Work items the agent closed by itself inside the period, and the ones it escalated or froze. They are the report&#39;s answer to &#34;what did it fix&#34; and &#34;what is waiting for me&#34;; both were counted from the agent&#39;s own cases, not from the checks. |
| escalated_count | [int32](#int32) |  |  |
| open_case_count | [int32](#int32) |  | Work items still in progress when the report was generated. Not period-bounded. |
| report | [string](#string) |  | The durable report artifact this row generated, when one exists. Format: workspaces/{workspace}/reports/{report}; empty for a legacy row that only carries body_markdown. |






<a name="metaxisdata-v1-QualityAgentReportSchedule"></a>

### QualityAgentReportSchedule
QualityAgentReportSchedule is the agent&#39;s patrol report cadence.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| frequency | [QualityAgentReportFrequency](#metaxisdata-v1-QualityAgentReportFrequency) |  |  |
| time | [string](#string) |  | &#34;HH:MM&#34; in timezone. |
| timezone | [string](#string) |  |  |
| day_of_week | [DayOfWeek](#metaxisdata-v1-DayOfWeek) |  |  |






<a name="metaxisdata-v1-QualityAgentRequest"></a>

### QualityAgentRequest
QualityAgentRequest is one subagent&#39;s decision request to the lead. It is the
coordination record behind an ask; the owner sees the ask, not this row.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentRequests/{quality_agent_request} |
| agent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent} |
| target | [QualityTarget](#metaxisdata-v1-QualityTarget) |  |  |
| kind | [QualityAgentRequestKind](#metaxisdata-v1-QualityAgentRequestKind) |  |  |
| status | [QualityAgentRequestStatus](#metaxisdata-v1-QualityAgentRequestStatus) |  |  |
| title | [string](#string) |  |  |
| question | [string](#string) |  |  |
| case | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentCases/{quality_agent_case}; empty when the request is not about one work item. |
| suggested_patch | [QualityAgentFieldPatch](#metaxisdata-v1-QualityAgentFieldPatch) |  | The concrete change a proposal asks for; empty for other kinds. |
| origin_session | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentSessions/{session}; the subagent that raised it. |
| ask | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentAsks/{quality_agent_ask}; empty until the lead forwards it. |
| resolution | [string](#string) |  | The lead&#39;s or owner&#39;s answer, once answered. |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| update_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| options | [QualityAgentQuestionOption](#metaxisdata-v1-QualityAgentQuestionOption) | repeated | Choices the subagent offered for this question. The lead may forward them unchanged when it forwards the request as the owner&#39;s ask. |
| multi_select | [bool](#bool) |  |  |






<a name="metaxisdata-v1-QualityAgentSession"></a>

### QualityAgentSession
QualityAgentSession is one target&#39;s long-lived agent conversation and wake
schedule. &#34;Running&#34; is derived from lease_expire_time, never from state.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentSessions/{quality_agent_session} |
| target | [QualityTarget](#metaxisdata-v1-QualityTarget) |  |  |
| database | [string](#string) |  | The database allowlist entry this session is scoped to. |
| agent | [string](#string) |  | Format: users/{user}. The agent principal that runs the session. |
| state | [QualityAgentSessionState](#metaxisdata-v1-QualityAgentSessionState) |  |  |
| blocked_code | [string](#string) |  | Stable blocked code and its explanation; empty unless blocked. |
| blocked_reason | [string](#string) |  |  |
| revision | [int32](#int32) |  | Incremented by every mutation; human mutations carry the revision they saw. |
| wake_count | [int32](#int32) |  |  |
| next_wake_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| last_activity_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The newest transcript entry, used as a heartbeat. |
| lease_expire_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| restart_count | [int32](#int32) |  |  |
| running | [bool](#bool) |  | True when the lease is live; a crash leaves it live for at most the lease duration, so a client must treat last_activity_time as the heartbeat. |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| update_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| archive_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| mode | [QualityAgentSessionMode](#metaxisdata-v1-QualityAgentSessionMode) |  | MONITOR reviews a covered target; TRIAGE analyses an uncovered one. |
| context_usage | [QualityAgentSessionContextUsage](#metaxisdata-v1-QualityAgentSessionContextUsage) |  | The last model input the engine measured; empty until the first model wake. |
| role | [QualityAgentSessionRole](#metaxisdata-v1-QualityAgentSessionRole) |  | The session&#39;s place in the agent tree. |
| parent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentSessions/{session}; empty for the lead. |
| subagent_name | [string](#string) |  | The model-facing name of a subagent (&#34;orders&#34;); empty for the lead. |






<a name="metaxisdata-v1-QualityAgentSessionActivity"></a>

### QualityAgentSessionActivity
QualityAgentSessionActivity is what one session is doing at this instant. It is a
runtime projection of the session row, not its durable state.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| state | [QualityAgentActivityState](#metaxisdata-v1-QualityAgentActivityState) |  |  |
| detail | [string](#string) |  | The tools the wake is executing, comma-separated; empty otherwise. |
| turn | [int32](#int32) |  | The model turn of the wake; 0 before the first call. |
| heartbeat_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The last heartbeat the runner recorded while the wake was in flight. |






<a name="metaxisdata-v1-QualityAgentSessionContextUsage"></a>

### QualityAgentSessionContextUsage
QualityAgentSessionContextUsage is the session&#39;s last measured model input:
the provider-reported prompt size (or the engine&#39;s text estimate) against the
pinned model&#39;s context window. It is a runtime observability sample, not the
session&#39;s token spend.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| used_tokens | [int32](#int32) |  |  |
| context_window | [int32](#int32) |  |  |
| max_output_tokens | [int32](#int32) |  |  |
| compaction_trigger_tokens | [int32](#int32) |  | The pressure threshold at which the engine compacts; 0 when the pair cannot. It is measured on the transcript pressure, while used_tokens is the full model input, so the two are close but not identical. |
| model | [string](#string) |  |  |
| wake | [int32](#int32) |  |  |
| turn | [int32](#int32) |  |  |
| measured_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| estimated | [bool](#bool) |  | True when used_tokens is an estimate rather than a provider prompt count. |






<a name="metaxisdata-v1-QualityAgentSessionMessage"></a>

### QualityAgentSessionMessage
QualityAgentSessionMessage is one append-only transcript entry of a session. (The
internal store row type is QualityAgentTranscriptMessage; the v1 resource is named
after the session so a message always carries its parent in the name.)


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentSessions/{session}/messages/{seq} |
| seq | [int64](#int64) |  |  |
| wake | [int32](#int32) |  | The wake and LLM turn the message belongs to. |
| turn | [int32](#int32) |  |  |
| role | [QualityAgentMessageRole](#metaxisdata-v1-QualityAgentMessageRole) |  |  |
| origin | [QualityAgentMessageOrigin](#metaxisdata-v1-QualityAgentMessageOrigin) |  |  |
| content | [string](#string) |  |  |
| tool_calls | [QualityToolCall](#metaxisdata-v1-QualityToolCall) | repeated | Present on assistant messages: the tool calls the model made. |
| tool_call_id | [string](#string) |  | Present on tool messages: which call the result answers. |
| tool_name | [string](#string) |  |  |
| tokens | [int32](#int32) |  | The usage the model call behind this row reported: an assistant row carries its turn&#39;s call, a tool row carries a model call the tool made inside itself (the triage drafting call), and a compaction row carries the summary call. Zero when the provider reported none. |
| truncated | [bool](#bool) |  |  |
| error | [string](#string) |  |  |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| reference | [string](#string) |  | The object an event or wake is about (for example a quality execution resource name); empty for model and runner messages. |
| reasoning | [string](#string) |  | Display-only model reasoning for this assistant turn. Empty when the provider returned none; never sent back to the provider. |
| sender | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentSessions/{session}; empty for the owner. |
| sender_name | [string](#string) |  | &#34;lead&#34;, a target&#39;s subagent name, or empty for the owner. |
| intent | [QualityAgentMessageIntent](#metaxisdata-v1-QualityAgentMessageIntent) |  |  |
| audience | [QualityAgentMessageAudience](#metaxisdata-v1-QualityAgentMessageAudience) |  |  |
| reply_to | [string](#string) |  | The ask or request this message answers; empty otherwise. |
| attachments | [QualityAgentFile](#metaxisdata-v1-QualityAgentFile) | repeated | The files this message delivers, in render order. Only an owner-visible assistant row carries attachments; the field is a read projection of the stored file rows, and a file that was uploaded but never attached is not readable through the API. |
| reports | [Report](#metaxisdata-v1-Report) | repeated | The reports this message delivers, in render order. Only an owner-visible assistant row carries reports; the field is a read projection of the message/report join, and a report that was created but never delivered is not readable through this field. |






<a name="metaxisdata-v1-QualityAgentUsage"></a>

### QualityAgentUsage
QualityAgentUsage is one agent&#39;s token accounting. Every token count is the sum
of the usage providers reported for the model calls the agent made: a wake turn,
a compaction call, or the drafting call inside draft_checks. A provider that
reported no usage contributes zero, and a failed or dropped call may not be
attributed, so the totals are a lower bound rather than a bill.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| time_zone | [string](#string) |  | IANA zone the daily buckets are cut in: the workspace check time zone. |
| days | [int32](#int32) |  | The number of daily buckets returned after clamping. |
| observed_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| today | [QualityAgentUsageTotals](#metaxisdata-v1-QualityAgentUsageTotals) |  | Today&#39;s totals. They equal daily[last]; today is a partial day. |
| daily | [QualityAgentUsageDay](#metaxisdata-v1-QualityAgentUsageDay) | repeated | Oldest to newest. The last bucket is today. |
| live | [QualityAgentUsageLive](#metaxisdata-v1-QualityAgentUsageLive) |  |  |
| sessions | [QualityAgentUsageSession](#metaxisdata-v1-QualityAgentUsageSession) | repeated | Today&#39;s most expensive sessions; bounded, so sessions_truncated says the list is not the whole roster (the Team page is). |
| sessions_truncated | [bool](#bool) |  |  |






<a name="metaxisdata-v1-QualityAgentUsageDay"></a>

### QualityAgentUsageDay
QualityAgentUsageDay is one calendar day cut in the response&#39;s time_zone.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| date | [string](#string) |  | YYYY-MM-DD in time_zone. |
| total_tokens | [int64](#int64) |  |  |
| lead_tokens | [int64](#int64) |  |  |
| subagent_tokens | [int64](#int64) |  |  |
| wakes | [int32](#int32) |  | Wakes in the day, the lead included. |
| active_sessions | [int32](#int32) |  | Sessions that appended at least one transcript row that day. |






<a name="metaxisdata-v1-QualityAgentUsageLive"></a>

### QualityAgentUsageLive
QualityAgentUsageLive is the runtime snapshot beside the day&#39;s accounting.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| running_sessions | [int32](#int32) |  | Sessions with a live lease right now, the lead included. |
| blocked_sessions | [int32](#int32) |  | Blocked sessions that are not currently leased. |
| workspace_token_budget | [QualityAgentWorkspaceTokenBudget](#metaxisdata-v1-QualityAgentWorkspaceTokenBudget) |  | The workspace&#39;s monthly quality-agent token limit and its month-to-date spend. |






<a name="metaxisdata-v1-QualityAgentUsageSession"></a>

### QualityAgentUsageSession
QualityAgentUsageSession is one session&#39;s share of today&#39;s spend.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| session | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentSessions/{session} |
| target | [QualityTarget](#metaxisdata-v1-QualityTarget) |  |  |
| role | [QualityAgentSessionRole](#metaxisdata-v1-QualityAgentSessionRole) |  |  |
| subagent_name | [string](#string) |  | The model-facing name of a subagent; empty for the lead. |
| state | [QualityAgentSessionState](#metaxisdata-v1-QualityAgentSessionState) |  |  |
| running | [bool](#bool) |  |  |
| blocked_code | [string](#string) |  |  |
| last_activity_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The session&#39;s last heartbeat (quality_agent_session.activity_at, preserved when the session goes idle), not the last message of today. |
| today_tokens | [int64](#int64) |  |  |
| today_wakes | [int32](#int32) |  |  |






<a name="metaxisdata-v1-QualityAgentUsageTotals"></a>

### QualityAgentUsageTotals
QualityAgentUsageTotals is one day&#39;s totals.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| total_tokens | [int64](#int64) |  |  |
| lead_tokens | [int64](#int64) |  |  |
| subagent_tokens | [int64](#int64) |  |  |
| wakes | [int32](#int32) |  | Wakes in the day, the lead included. |
| active_sessions | [int32](#int32) |  |  |






<a name="metaxisdata-v1-QualityAgentViewerPermissions"></a>

### QualityAgentViewerPermissions
QualityAgentViewerPermissions is what the calling user may do with one agent.
It is computed on every read and never stored.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| can_send_owner_dm | [bool](#bool) |  | The caller is the active owner, or an administrator acting for an ownerless agent, and may send the owner a message. |
| can_read_conversation | [bool](#bool) |  | The caller may read the owner conversation. |
| can_start_or_pause | [bool](#bool) |  | The caller may start or pause the agent. |
| can_manage_adoption | [bool](#bool) |  | The caller may change the agent&#39;s automatic adoption mode. |
| can_manage_agent | [bool](#bool) |  | The caller may edit the agent&#39;s configuration. Administrators only. |
| can_manage_channels | [bool](#bool) |  | The caller may create, update, test or delete channels. Administrators only. |
| can_manage_agent_channel | [bool](#bool) |  | The caller may bind or unbind the agent&#39;s channel. Owner or administrator. |
| can_transfer_ownership | [bool](#bool) |  | The caller may transfer the agent to another owner. |
| can_manage_group_bindings | [bool](#bool) |  | The caller may suspend or revoke group bindings as an emergency action. |
| can_approve_group_bindings | [bool](#bool) |  | The caller may approve a pending group binding. The owner, or an administrator when the agent has no active owner. |
| can_approve_action_approvals | [bool](#bool) |  | The caller may approve or deny an action approval. The current owner, or an administrator when the agent has no active owner. |






<a name="metaxisdata-v1-QualityAgentWorkspaceTokenBudget"></a>

### QualityAgentWorkspaceTokenBudget
QualityAgentWorkspaceTokenBudget is the one workspace-wide spend limit all
quality agents share. The window is the calendar month in the workspace check
time zone.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| limit | [int64](#int64) |  | Effective monthly limit; zero in the stored setting means the server default. |
| used | [int64](#int64) |  | Tokens all quality agents in the workspace spent since period_start. |
| period_start | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | First instant of the current month in the workspace check time zone. |
| resets_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | First instant of the next month, when the limit resets. |






<a name="metaxisdata-v1-QualityBaseline"></a>

### QualityBaseline
QualityBaseline configures the learned bounds of a BASELINE-mode check. The
zeros all mean &#34;use the workspace default&#34;.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| sensitivity | [QualityBaselineSensitivity](#metaxisdata-v1-QualityBaselineSensitivity) |  |  |
| direction | [QualityBaselineDirection](#metaxisdata-v1-QualityBaselineDirection) |  | Which side to bound. A one-sided check type may only be UPPER: a save that asks for another direction is refused rather than silently narrowed. |
| window_days | [int32](#int32) |  | How far back the observations may be. 0 reads as the workspace default. |
| min_samples | [int32](#int32) |  | How many observations the bounds need before they judge anything. Below it the check reports NOT_EVALUATED. 0 reads as the workspace default. |
| reset_after_unix_ms | [int64](#int64) |  | Observations started before this instant are ignored, so a person can drop a history the data no longer resembles. It lives in the config, so setting it is a definition edit like any other and writes a revision; the check&#39;s next run is the first to honour it. |






<a name="metaxisdata-v1-QualityCodeTable"></a>

### QualityCodeTable
QualityCodeTable is a workspace-defined list of accepted codes used by a
standard-code check, for example an industry-standard code set that is not
bundled with the server.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityCodeTables/{quality_code_table} |
| title | [string](#string) |  |  |
| description | [string](#string) |  |  |
| values | [string](#string) | repeated | The accepted codes, sorted and de-duplicated by the server. Empty in a list response, which carries value_count instead. At most 5000 values, each at most 256 bytes. |
| value_count | [int32](#int32) |  |  |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| update_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| created_by | [string](#string) |  | Format: users/{user}. Empty when the author is unknown. |
| updated_by | [string](#string) |  | Format: users/{user}. Empty when the last editor is unknown. |






<a name="metaxisdata-v1-QualityConsumptionGap"></a>

### QualityConsumptionGap
QualityConsumptionGap is an asset another asset&#39;s lineage reads with no
enabled check watching it.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| target | [QualityTarget](#metaxisdata-v1-QualityTarget) |  | The unwatched asset. |
| downstream_asset_count | [int32](#int32) |  | How many distinct assets its lineage reaches directly. It ranks how much depends on the asset, not how important the asset is. |






<a name="metaxisdata-v1-QualityContract"></a>

### QualityContract
QualityContract is the target-level layer above the rules: defaults, the
published version and whether the live rules have drifted from it. It is a
projection, not a second source of truth: editing a rule changes the live
contract immediately, and publishing records that state as a version.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| target | [QualityTarget](#metaxisdata-v1-QualityTarget) |  |  |
| settings | [QualityContractSettings](#metaxisdata-v1-QualityContractSettings) |  |  |
| published_version | [int32](#int32) |  | The newest published version; 0 means the target has never been published. |
| published_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| published_by | [string](#string) |  | Format: users/{user}. Empty when the publisher is unknown. |
| publish_note | [string](#string) |  |  |
| check_count | [int32](#int32) |  | How many live (non-archived) rules the target has. |
| change_summary | [QualityContractChangeSummary](#metaxisdata-v1-QualityContractChangeSummary) |  | The live rules compared with the published snapshot. Zero counts when the target has never been published. |
| has_unpublished_changes | [bool](#bool) |  | True when the live rules or settings differ from the published snapshot (or nothing has been published yet and the target has content). |
| plan | [QualityPlan](#metaxisdata-v1-QualityPlan) |  | The target&#39;s monitoring plan as derived from the live rules and the contract. |
| staged_plan | [QualityPlan](#metaxisdata-v1-QualityPlan) |  | The plan declaration the target currently holds, published or not. Absent when the target has none; an empty declaration clears it and returns the target to the projection derived from the intent and the live rules. |
| staged_base_version | [int32](#int32) |  | The newest published version the declaration is aligned to. It always equals published_version after a publish, so a client echoes it back as the base of its next declaration edit. |
| diff | [QualityContractDiff](#metaxisdata-v1-QualityContractDiff) |  | How the working state (the draft when one exists, otherwise the live projection) differs from the newest published version. |






<a name="metaxisdata-v1-QualityContractChangeSummary"></a>

### QualityContractChangeSummary
QualityContractChangeSummary counts how the live rules differ from the
published snapshot.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| added | [int32](#int32) |  |  |
| modified | [int32](#int32) |  |  |
| removed | [int32](#int32) |  |  |






<a name="metaxisdata-v1-QualityContractCheck"></a>

### QualityContractCheck
QualityContractCheck is one rule as a published version records it.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| rule | [string](#string) |  | Format: workspaces/{workspace}/qualityRules/{quality_rule} |
| rule_revision | [int32](#int32) |  |  |
| title | [string](#string) |  |  |
| rule_type | [QualityRuleType](#metaxisdata-v1-QualityRuleType) |  |  |
| severity | [QualitySeverity](#metaxisdata-v1-QualitySeverity) |  |  |
| column | [string](#string) |  | The column the rule watches; empty for a table-level rule. |






<a name="metaxisdata-v1-QualityContractDiff"></a>

### QualityContractDiff
QualityContractDiff compares the working state with the newest published version.
The check diff is QualityContract.change_summary; this message carries the two
sections the version&#39;s plan payload made comparable.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| intent_changed | [bool](#bool) |  | True when the live intent differs from the published version&#39;s. |
| plan_changes | [QualityPlanChange](#metaxisdata-v1-QualityPlanChange) | repeated | The declaration changes the working plan would publish. |
| plan_not_recorded | [bool](#bool) |  | True when the newest published version predates the plan payload, so a plan diff cannot be shown. It is not the same as &#34;no plan changes&#34;. |






<a name="metaxisdata-v1-QualityContractIntent"></a>

### QualityContractIntent
QualityContractIntent is the target&#39;s declaration above the checks: its
criticality, the properties it commits to, its dependents and the requirements
it explicitly waived. Editing it is part of UpdateQualityContract, and it is
versioned with the contract on every publish.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| criticality | [QualityAssetCriticality](#metaxisdata-v1-QualityAssetCriticality) |  |  |
| statements | [QualityContractIntentStatement](#metaxisdata-v1-QualityContractIntentStatement) | repeated |  |
| dependents | [string](#string) | repeated | Downstream assets or external tags that depend on this one. Recorded only; they feed impact and criticality derivation later. |
| exemptions | [QualityContractIntentExemption](#metaxisdata-v1-QualityContractIntentExemption) | repeated |  |
| effective_from | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the declaration is meant to take effect; unset means unset. Recorded only: plan derivation does not evaluate it yet. |
| source | [QualityContractIntentSource](#metaxisdata-v1-QualityContractIntentSource) |  |  |
| domain_ref | [string](#string) |  | Reserved for domain-level intent; stored, not resolved in this phase. |






<a name="metaxisdata-v1-QualityContractIntentExemption"></a>

### QualityContractIntentExemption
QualityContractIntentExemption waives one declared requirement: the requirement
stays visible, produces no gap, and never counts as satisfied.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| property | [QualityCoverageProperty](#metaxisdata-v1-QualityCoverageProperty) |  |  |
| column | [string](#string) |  |  |
| reason | [string](#string) |  |  |
| approved_by | [string](#string) |  | Format: users/{user}. Empty when the editor is unknown. |
| expires_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | 0 means the exemption never expires. |






<a name="metaxisdata-v1-QualityContractIntentStatement"></a>

### QualityContractIntentStatement
QualityContractIntentStatement is one property the target promises for a scope.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| property | [QualityCoverageProperty](#metaxisdata-v1-QualityCoverageProperty) |  |  |
| column | [string](#string) |  | The column the promise is scoped to; empty means the whole table. |
| tolerance | [string](#string) |  | A free-text tolerance kept for reviewers. It is not evaluated yet. |






<a name="metaxisdata-v1-QualityContractRevision"></a>

### QualityContractRevision
QualityContractRevision is one published version&#39;s metadata.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| version | [int32](#int32) |  |  |
| published_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| published_by | [string](#string) |  | Format: users/{user}. |
| note | [string](#string) |  |  |
| check_count | [int32](#int32) |  |  |
| change_summary | [QualityContractChangeSummary](#metaxisdata-v1-QualityContractChangeSummary) |  |  |
| intent | [QualityContractIntent](#metaxisdata-v1-QualityContractIntent) |  | The intent this version recorded. Absent when the version recorded none, including every version published before intent existed; this conversion cannot tell the two apart. |
| change_kind | [QualityContractChangeKind](#metaxisdata-v1-QualityContractChangeKind) |  | Which sections of this version changed against its predecessor. |
| plan | [QualityPlan](#metaxisdata-v1-QualityPlan) |  | The plan this version recorded. Absent on a version published before plan payloads existed. |






<a name="metaxisdata-v1-QualityContractSettings"></a>

### QualityContractSettings
QualityContractSettings is the target-level layer&#39;s mutable configuration.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| filter | [QualityFilter](#metaxisdata-v1-QualityFilter) |  | Applied to every rule on the target, ANDed with the rule&#39;s own filter. |
| default_severity | [QualitySeverity](#metaxisdata-v1-QualitySeverity) |  | The severity a newly authored rule starts with; UNSPECIFIED means no default. |
| intent | [QualityContractIntent](#metaxisdata-v1-QualityContractIntent) |  | What the target promises above its checks. |






<a name="metaxisdata-v1-QualityCoverageBreakdown"></a>

### QualityCoverageBreakdown
QualityCoverageBreakdown is one instance&#39;s or one environment&#39;s share of the
workspace coverage. The key/title pair names the row; the counts use the same
denominator as QualityOverview.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  | The instance resource id, or the environment id. Empty when the environment is unassigned. |
| title | [string](#string) |  | The instance or environment title. Empty when the environment is unassigned or the id no longer resolves. |
| total_table_count | [int32](#int32) |  |  |
| monitored_table_count | [int32](#int32) |  |  |
| total_column_count | [int32](#int32) |  |  |
| covered_column_count | [int32](#int32) |  |  |






<a name="metaxisdata-v1-QualityCoverageGap"></a>

### QualityCoverageGap
QualityCoverageGap is one required property a target&#39;s plan does not satisfy.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| target | [QualityTarget](#metaxisdata-v1-QualityTarget) |  |  |
| property | [QualityCoverageProperty](#metaxisdata-v1-QualityCoverageProperty) |  |  |
| criticality | [QualityAssetCriticality](#metaxisdata-v1-QualityAssetCriticality) |  |  |
| column | [string](#string) |  | The scope column; empty means the whole table. |






<a name="metaxisdata-v1-QualityCoverageRequirement"></a>

### QualityCoverageRequirement
QualityCoverageRequirement is one required property and whether a live rule
currently satisfies it. Gap = required, not satisfied and not exempted.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| property | [QualityCoverageProperty](#metaxisdata-v1-QualityCoverageProperty) |  |  |
| satisfied | [bool](#bool) |  |  |
| column | [string](#string) |  | The scope column; empty means the whole table. |
| source | [QualityCoverageSource](#metaxisdata-v1-QualityCoverageSource) |  |  |
| exempted | [bool](#bool) |  | A declared exemption waives the gap without counting the requirement as satisfied. |






<a name="metaxisdata-v1-QualityDimensionScore"></a>

### QualityDimensionScore
QualityDimensionScore is the quality score rolled up by quality dimension.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| dimension | [QualityDimension](#metaxisdata-v1-QualityDimension) |  |  |
| rule_count | [int32](#int32) |  | Enabled rules of this dimension that still resolve to a registry row. |
| scored_rule_count | [int32](#int32) |  | Of those, rules whose latest result is judged / FAIL. |
| failing_rule_count | [int32](#int32) |  |  |
| quality_score | [double](#double) | optional | 0-100; unset when no rule of this dimension has a judged result. |






<a name="metaxisdata-v1-QualityExecution"></a>

### QualityExecution
QualityExecution is one rule checked once: the durable unit of the data
quality engine. A scheduled tick or a manual request plans one execution per
rule; the runner then executes it and records the verdict and its evidence on
the same row.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityExecutions/{quality_execution}. The last segment is the row id, which is immutable for the row&#39;s lifetime. |
| rule | [string](#string) |  | Format: workspaces/{workspace}/qualityRules/{quality_rule} |
| rule_revision | [int32](#int32) |  | The rule revision the check was judged with. |
| rule_engine_version | [string](#string) |  | The engine version that produced the verdict, so a changed judgment is traceable to a changed implementation. |
| target | [QualityTarget](#metaxisdata-v1-QualityTarget) |  | The target as it was when the execution was planned. |
| state | [QualityExecutionState](#metaxisdata-v1-QualityExecutionState) |  |  |
| outcome | [QualityStatus](#metaxisdata-v1-QualityStatus) |  | The quality verdict: PASS, WARN, FAIL, ERROR, SKIPPED or NOT_EVALUATED. Unset while the execution is PENDING or RUNNING; an ABANDONED execution never produced one. |
| trigger | [QualityExecutionTrigger](#metaxisdata-v1-QualityExecutionTrigger) |  |  |
| initiator | [string](#string) |  | The principal that asked for the execution. Format: users/{user}. Empty for a scheduled execution. |
| instance | [string](#string) |  | The instance the target lives in. Format: instances/{instance} |
| observed_value | [double](#double) |  | The observed value; its unit is observed_kind. |
| observed_kind | [QualityObservedKind](#metaxisdata-v1-QualityObservedKind) |  |  |
| thresholds | [QualityThresholds](#metaxisdata-v1-QualityThresholds) |  | The thresholds that were applied, snapshotted. |
| failed_rows | [int64](#int64) |  |  |
| total_rows | [int64](#int64) |  |  |
| sampled | [bool](#bool) |  | True when the observation was made over a sample rather than every row. |
| sample_rows | [int64](#int64) |  |  |
| truncated | [bool](#bool) |  | True when the samples were cut off by the sample limit. |
| samples | [FailureSample](#metaxisdata-v1-FailureSample) | repeated | Failed rows kept as evidence, already truncated per value. |
| executed_sql | [string](#string) |  | The SQL that was executed. Kept so an execution can be re-checked by hand. |
| error_code | [string](#string) |  | A machine-readable failure class: CONNECTION, AUTH, TIMEOUT, PERMISSION, UNSUPPORTED, SQL_SYNTAX, BAD_DATA, LIMIT_EXCEEDED or ORPHANED. Empty unless outcome is ERROR. |
| error_message | [string](#string) |  | A human-readable failure message. Empty unless outcome is ERROR. |
| duration | [google.protobuf.Duration](#google-protobuf-Duration) |  |  |
| start_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| finish_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Unset while the execution is PENDING or RUNNING. |
| run | [string](#string) |  | The dispatch batch that planned this execution, so the execution directory can group checks by the run that produced them. Format: workspaces/{workspace}/qualityRuns/{quality_run} |
| attempt | [int32](#int32) |  | The scheduled attempt number in the target&#39;s current due cycle: 1 for the first attempt, 2&#43; for a retry after an abandoned attempt. Manual executions always use 1. A retry is planned only while the attempt budget lasts. |
| baseline_value | [double](#double) | optional | The row count a row_count_change check compared against. Unset for every other type, and for a first observation that had no recent baseline to compare with; the verdict then follows on_empty, which a new count-change check defaults to PASS so the first run only records the baseline. |
| baseline_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When that baseline was measured. Unset whenever baseline_value is. |
| reference_executed_sql | [string](#string) |  | The statement that read a reconciliation&#39;s reference side, when the reference needed its own connection. Empty for every other execution and for a reconciliation whose two sides share the target&#39;s connection. |
| passing_samples | [FailureSample](#metaxisdata-v1-FailureSample) | repeated | Rows that passed the same check, kept beside the failed rows so a reviewer can compare the two populations. Only the row-level check types whose passing rows are a row predicate keep them, and only when the verdict was WARN or FAIL (a passing verdict has no failed rows to compare against). |
| segment_evidence | [SegmentObservation](#metaxisdata-v1-SegmentObservation) |  | The segment set a segment check observed, compared with its baseline. Unset for every other check type. |
| number | [int64](#int64) |  | The public citation number an owner writes as &#34;#4339&#34;. It is allocated from the one shared sequence, is never reused, and is deliberately not the row id that name carries. |






<a name="metaxisdata-v1-QualityExecutionReference"></a>

### QualityExecutionReference



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| outcome | [QualityStatus](#metaxisdata-v1-QualityStatus) |  |  |
| state | [QualityExecutionState](#metaxisdata-v1-QualityExecutionState) |  |  |
| finish_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| duration_ms | [int32](#int32) |  |  |






<a name="metaxisdata-v1-QualityExecutionSummary"></a>

### QualityExecutionSummary
QualityExecutionSummary is the compact projection of the latest execution
that a rule list shows. It is not a stored entity.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| status | [QualityStatus](#metaxisdata-v1-QualityStatus) |  |  |
| observed_value | [double](#double) |  |  |
| observed_kind | [QualityObservedKind](#metaxisdata-v1-QualityObservedKind) |  |  |
| failed_rows | [int64](#int64) |  |  |
| total_rows | [int64](#int64) |  |  |
| execution | [string](#string) |  | Format: workspaces/{workspace}/qualityExecutions/{quality_execution} |
| finish_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| execution_number | [int64](#int64) |  | The execution&#39;s public citation number, when the read had it at hand. |






<a name="metaxisdata-v1-QualityFilter"></a>

### QualityFilter
QualityFilter is the AND filter a rule applies before observing. Values are
encoded as strings and converted by the compiler using the column&#39;s type; no
user text reaches SQL unparameterized.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| clauses | [QualityFilterClause](#metaxisdata-v1-QualityFilterClause) | repeated |  |






<a name="metaxisdata-v1-QualityFilterClause"></a>

### QualityFilterClause
QualityFilterClause is one comparison in a QualityFilter.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| column | [string](#string) |  |  |
| op | [QualityFilterOperator](#metaxisdata-v1-QualityFilterOperator) |  |  |
| values | [string](#string) | repeated | Unused by IS_NULL / IS_NOT_NULL, at most 100 values for IN / NOT_IN. |






<a name="metaxisdata-v1-QualityGate"></a>

### QualityGate



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| verdict | [QualityGateVerdict](#metaxisdata-v1-QualityGateVerdict) |  |  |
| checks | [QualityGateCheck](#metaxisdata-v1-QualityGateCheck) | repeated | One entry per blocking check of the requested targets, whatever the verdict. |
| blocking_check_count | [int32](#int32) |  | How many blocking checks were read. Zero means nothing on these targets can block, which is UNDECIDED rather than a pass. |
| evaluate_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the verdict was computed. |






<a name="metaxisdata-v1-QualityGateCheck"></a>

### QualityGateCheck
QualityGateCheck is one blocking check and the evidence behind its outcome.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| target_guid | [string](#string) |  |  |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| rule | [string](#string) |  | Format: workspaces/{workspace}/qualityRules/{quality_rule} |
| title | [string](#string) |  |  |
| severity | [QualitySeverity](#metaxisdata-v1-QualitySeverity) |  |  |
| outcome | [QualityGateOutcome](#metaxisdata-v1-QualityGateOutcome) |  |  |
| status | [QualityStatus](#metaxisdata-v1-QualityStatus) |  | The newest completed result&#39;s verdict and when it finished. The status is absent when the check has never completed a run. |
| finish_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| stale | [bool](#bool) |  | True when the newest result is not evidence about the current rule: it judged an older revision, or it is older than max_age_seconds. A stale FAIL still blocks, because a failure nobody rechecked is the last thing known about it. |
| paused | [bool](#bool) |  | True when the rule is paused: it is not running, so it cannot decide. |






<a name="metaxisdata-v1-QualityImpactAsset"></a>

### QualityImpactAsset
QualityImpactAsset is one asset downstream of a target, with its monitoring
state.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| target | [QualityTarget](#metaxisdata-v1-QualityTarget) |  | The asset. Its path is built from the GUID, so it names where the object lives now rather than a value a rule once saved. |
| distance | [int32](#int32) |  | How many lineage hops downstream of the target it sits: 1 is a direct dependent, 2 a dependent of a dependent. |
| summary | [QualityTargetSummary](#metaxisdata-v1-QualityTargetSummary) |  | The asset&#39;s quality state, read through the same exact-target selection the metadata browser uses. Unset when the asset has no non-archived check, which is &#34;unmonitored&#34;, not &#34;healthy&#34;; a target whose checks are all paused is present with enabled_rule_count = 0. |






<a name="metaxisdata-v1-QualityIssue"></a>

### QualityIssue
QualityIssue is the durable problem behind a rule&#39;s failures. A rule has at
most one unresolved issue; a later failing run touches it instead of opening
another, and a resolved issue is never reopened.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityIssues/{quality_issue} |
| rule | [string](#string) |  | Format: workspaces/{workspace}/qualityRules/{quality_rule} |
| target | [QualityTarget](#metaxisdata-v1-QualityTarget) |  | The target as it was when the issue was opened. |
| status | [QualityIssueStatus](#metaxisdata-v1-QualityIssueStatus) |  |  |
| severity | [QualitySeverity](#metaxisdata-v1-QualitySeverity) |  |  |
| first_seen_execution | [string](#string) |  | The execution that opened the issue. Unset when it was opened without one. |
| last_seen_execution | [string](#string) |  | The newest execution that observed the problem again. |
| first_seen_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| last_seen_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| resolved_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the issue was resolved. Unset while it is open or acknowledged. |
| resolution_reason | [QualityResolutionReason](#metaxisdata-v1-QualityResolutionReason) |  |  |
| resolution_note | [string](#string) |  | The note recorded with the resolution. |
| acknowledged_by | [string](#string) |  | Who acknowledged it. Format: users/{user}. Empty when never acknowledged. |
| acknowledged_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| muted_until | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Issue-level mute: notifications are suppressed until it passes, while the rule keeps running and results keep being recorded. |
| occurrence_count | [int32](#int32) |  | How many runs observed the problem while the issue was unresolved. |
| number | [int64](#int64) |  | The public citation number an owner writes as &#34;#125&#34;. It is allocated from the one shared sequence, is never reused, and is deliberately not the resource id or the row id. |






<a name="metaxisdata-v1-QualityIssueReference"></a>

### QualityIssueReference



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| status | [QualityIssueStatus](#metaxisdata-v1-QualityIssueStatus) |  |  |
| severity | [QualitySeverity](#metaxisdata-v1-QualitySeverity) |  |  |
| occurrence_count | [int32](#int32) |  |  |
| last_seen_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| resolved_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="metaxisdata-v1-QualityLLMUsage"></a>

### QualityLLMUsage
QualityLLMUsage is one process&#39;s view of the data quality LLM budget: today&#39;s
counters, the effective limits from the workspace settings, and the in-flight
analyses. A restart resets the counters.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| daily_analysis_used | [int32](#int32) |  |  |
| daily_analysis_limit | [int32](#int32) |  |  |
| daily_column_analysis_used | [int32](#int32) |  |  |
| daily_column_analysis_limit | [int32](#int32) |  |  |
| in_flight | [int32](#int32) |  |  |
| concurrency_limit | [int32](#int32) |  |  |
| resets_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the daily counters roll over (the next 00:00 UTC). |






<a name="metaxisdata-v1-QualityOverview"></a>

### QualityOverview
QualityOverview is the workspace-level summary the overview page renders. It
aggregates the tables instead of listing rows, so the page costs a handful of
queries rather than paging through every result.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| rule_count | [int32](#int32) |  | Rules by lifecycle state. |
| enabled_rule_count | [int32](#int32) |  |  |
| paused_rule_count | [int32](#int32) |  |  |
| monitored_table_count | [int32](#int32) |  | Coverage. The denominator is every registry object this workspace can monitor — a table, external table, view or materialized view under a live instance. The numerator is the distinct target at least one enabled rule watches and whose target still resolves; a covered column only counts when it still exists in the target&#39;s current registry column list. The formula is documented in docs/data-quality.md. |
| total_table_count | [int32](#int32) |  |  |
| covered_column_count | [int32](#int32) |  |  |
| total_column_count | [int32](#int32) |  |  |
| judged_table_count | [int32](#int32) |  | Monitored targets with at least one judged result (PASS, WARN or FAIL) among their latest execution per enabled rule. A target whose checks never ran is monitored but not judged: no checks is never a 100% score. |
| quality_score | [double](#double) | optional | The workspace quality score, 0-100. Unset when no enabled rule has a judged result; see docs/data-quality.md for the formula. |
| scored_rule_count | [int32](#int32) |  | Enabled rules whose latest result is judged / not judged. They partition the enabled rules the score covers; a rule whose target no longer resolves is in neither. |
| unscored_rule_count | [int32](#int32) |  |  |
| coverage_by_instance | [QualityCoverageBreakdown](#metaxisdata-v1-QualityCoverageBreakdown) | repeated | Coverage and score by instance, environment, dimension and owner. Rows with no objects are absent; unassigned environment/owner is a row with an empty key. |
| coverage_by_environment | [QualityCoverageBreakdown](#metaxisdata-v1-QualityCoverageBreakdown) | repeated |  |
| score_by_dimension | [QualityDimensionScore](#metaxisdata-v1-QualityDimensionScore) | repeated |  |
| score_by_owner | [QualityOwnerScore](#metaxisdata-v1-QualityOwnerScore) | repeated |  |
| open_warning_count | [int32](#int32) |  | Issues currently open (status OPEN or ACKNOWLEDGED) by severity. |
| open_error_count | [int32](#int32) |  |  |
| open_critical_count | [int32](#int32) |  |  |
| failing_rule_count | [int32](#int32) |  | The last 24 hours: how many rules failed at least once, how many executions were planned (any lifecycle state), and how the completed ones tallied. |
| execution_count | [int32](#int32) |  |  |
| last_day_counts | [QualityStatusCounts](#metaxisdata-v1-QualityStatusCounts) |  |  |
| trend | [QualityTrendPoint](#metaxisdata-v1-QualityTrendPoint) | repeated | The per-day tallies of the trend window, oldest first. |
| trend_days | [int32](#int32) |  | How many days the trend covers. |
| cannot_run_rule_count | [int32](#int32) |  | Enabled rules whose latest completed execution is ERROR: the check could not run, so its data was not judged. These are not failing rules and are not scored; the UI shows them as their own &#34;cannot run&#34; count so a broken check is visible without being mistaken for bad data. |






<a name="metaxisdata-v1-QualityOwnerScore"></a>

### QualityOwnerScore
QualityOwnerScore is the quality score rolled up by rule owner.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| owner | [string](#string) |  | Format: users/{user}. Empty for rules with no owner. |
| rule_count | [int32](#int32) |  | Enabled rules of this owner that still resolve to a registry row. |
| scored_rule_count | [int32](#int32) |  |  |
| failing_rule_count | [int32](#int32) |  |  |
| quality_score | [double](#double) | optional | 0-100; unset when none of the owner&#39;s rules has a judged result. |






<a name="metaxisdata-v1-QualityPlan"></a>

### QualityPlan
QualityPlan is the read-only projection of a target&#39;s monitoring plan: its
state, derived criticality, the checks that implement it and the declared
coverage it currently satisfies.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| target | [QualityTarget](#metaxisdata-v1-QualityTarget) |  |  |
| state | [QualityPlanState](#metaxisdata-v1-QualityPlanState) |  |  |
| criticality | [QualityAssetCriticality](#metaxisdata-v1-QualityAssetCriticality) |  |  |
| check_count | [int32](#int32) |  |  |
| requirements | [QualityCoverageRequirement](#metaxisdata-v1-QualityCoverageRequirement) | repeated |  |
| gap_count | [int32](#int32) |  |  |
| coverage | [QualityPlanCoverage](#metaxisdata-v1-QualityPlanCoverage) | repeated | The declarations the plan is built from (template plus intent statements), as a published version records them. |
| cadence | [QualityPlanCadence](#metaxisdata-v1-QualityPlanCadence) |  | The cadence a published version recorded. Absent in the live projection, which reads the target&#39;s current schedule instead. |






<a name="metaxisdata-v1-QualityPlanCadence"></a>

### QualityPlanCadence
QualityPlanCadence is the target schedule a plan version recorded. It is a
projection of the target&#39;s schedule; editing the schedule is still the only
way to change it.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| interval_seconds | [int64](#int64) |  | Seconds between runs; 0 only when the target has no schedule. A cron target records the expression&#39;s nominal gap here and its expression in cron. |
| cron | [string](#string) |  |  |
| timezone | [string](#string) |  |  |






<a name="metaxisdata-v1-QualityPlanChange"></a>

### QualityPlanChange
QualityPlanChange is one declaration added, removed or modified by the working
plan (the staged declaration, or the projection derived from the intent and the
live rules when nothing is staged).


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| kind | [QualityPlanChange.Kind](#metaxisdata-v1-QualityPlanChange-Kind) |  |  |
| coverage | [QualityPlanCoverage](#metaxisdata-v1-QualityPlanCoverage) |  |  |






<a name="metaxisdata-v1-QualityPlanCoverage"></a>

### QualityPlanCoverage
QualityPlanCoverage is one required property at one scope, as a published plan
records it.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| property | [QualityCoverageProperty](#metaxisdata-v1-QualityCoverageProperty) |  |  |
| column | [string](#string) |  | The scope column; empty means the whole table. |
| min_checks | [int32](#int32) |  | How many checks the declaration needs; 0 reads as one. |
| source | [QualityCoverageSource](#metaxisdata-v1-QualityCoverageSource) |  |  |






<a name="metaxisdata-v1-QualityReference"></a>

### QualityReference
QualityReference is the projection one public citation number resolves to: the
entity kind, the resource it names, the route it opens and the compact facts a
hover card shows. It is a read model over the stored entity, never a stored row.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| number | [int64](#int64) |  |  |
| kind | [QualityReferenceKind](#metaxisdata-v1-QualityReferenceKind) |  |  |
| name | [string](#string) |  | The resource name of the entity the number resolved to. |
| route | [string](#string) |  | The in-app route the number opens. The server builds it; a model never does. |
| display | [string](#string) |  | The readable identity, &#34;&lt;title&gt; — &lt;target path&gt;&#34;, bounded. |
| issue | [QualityIssueReference](#metaxisdata-v1-QualityIssueReference) |  |  |
| execution | [QualityExecutionReference](#metaxisdata-v1-QualityExecutionReference) |  |  |
| suggestion | [QualitySuggestionReference](#metaxisdata-v1-QualitySuggestionReference) |  |  |
| check | [QualityRuleReference](#metaxisdata-v1-QualityRuleReference) |  |  |






<a name="metaxisdata-v1-QualityRootCauseCandidate"></a>

### QualityRootCauseCandidate
QualityRootCauseCandidate is one upstream target that may explain a failure.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| target | [QualityTarget](#metaxisdata-v1-QualityTarget) |  | The upstream target. |
| distance | [int32](#int32) |  | How many lineage hops upstream: -1 is a direct source, -2 a source of a source. |
| failing_rule_count | [int32](#int32) |  | The target&#39;s checks that completed with a FAIL verdict inside the window. |
| failing_execution_count | [int32](#int32) |  |  |
| recent_failing_executions | [string](#string) | repeated | The newest failing executions inside the window, newest first, at most three. Format: workspaces/{workspace}/qualityExecutions/{quality_execution} |
| latest_failure_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the newest of those failures started. Unset when no check of the target failed in the window. |
| structure_changed_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the target&#39;s structure fingerprint last changed, inside the window. Unset when its shape did not change in the window; an object created inside the window is a new object rather than a structure change, and is not reported here. |






<a name="metaxisdata-v1-QualityRule"></a>

### QualityRule
QualityRule is one data quality check.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityRules/{quality_rule} |
| title | [string](#string) |  | The human-readable title, shown in lists and notifications. |
| description | [string](#string) |  |  |
| dimension | [QualityDimension](#metaxisdata-v1-QualityDimension) |  |  |
| rule_type | [QualityRuleType](#metaxisdata-v1-QualityRuleType) |  |  |
| target | [QualityTarget](#metaxisdata-v1-QualityTarget) |  |  |
| config | [QualityRuleConfig](#metaxisdata-v1-QualityRuleConfig) |  |  |
| severity | [QualitySeverity](#metaxisdata-v1-QualitySeverity) |  |  |
| state | [QualityRuleState](#metaxisdata-v1-QualityRuleState) |  |  |
| owner | [string](#string) |  | Format: users/{user}. Empty when the rule has no owner. |
| revision | [int32](#int32) |  | The current revision. Every semantic edit increments it and appends a revision row. |
| target_schema_changed | [bool](#bool) |  | True when the target&#39;s current structure fingerprint differs from the one recorded when the rule was saved, i.e. the target&#39;s schema changed underneath it. |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| update_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| last_result | [QualityExecutionSummary](#metaxisdata-v1-QualityExecutionSummary) |  | The most recent execution, for the list view. It is not part of the rule and is only populated by reads, never persisted on write. |
| orphaned_reason | [string](#string) |  | Why the target can no longer be resolved, e.g. because the table was dropped. Empty while the target is healthy. |
| mute_until | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Rule-level mute. It only silences issue notifications; executions still run and results are still recorded. |
| tags | [string](#string) | repeated |  |
| viewer_permissions | [string](#string) | repeated | The permissions the caller holds on this rule&#39;s target, e.g. &#34;metaxisdata.dataQuality.rules.update&#34;. Output only; a page uses it to gate row actions without a second request. |
| frequency_tier | [QualityFrequencyTier](#metaxisdata-v1-QualityFrequencyTier) |  | How often this check needs to run inside the target&#39;s schedule. The target tick is the floor, so a tier denser than the target is a no-op; a manual run is not affected. It is scheduling metadata, not part of the rule definition: editing it does not append a revision. |
| manual_lock | [bool](#bool) |  | A person manages this check. The agent may still read it and propose changes, but it never rewrites it: the lock is the explicit, revocable way to take a check out of the agent&#39;s reach, and the only one — editing a check never creates a lock. |
| pinned_fields | [string](#string) | repeated | Config paths a person pinned, in dotted form (&#34;range.min&#34;). A pin on a parent path covers everything below it. Both this and manual_lock are head-only metadata: they are not part of the definition and write no revision. |
| number | [int64](#int64) |  | The public citation number an owner writes as &#34;#42&#34;. It is allocated from the one shared sequence, is never reused, and is deliberately not the resource id or the row id. |
| enforcement | [QualityRuleEnforcement](#metaxisdata-v1-QualityRuleEnforcement) |  | What a failing result may do. UNSPECIFIED reads as WARN_ONLY, so a rule is harmless until someone decides it should not be. A BLOCK rule is what the target&#39;s gate reports on; it changes nothing about how the check runs, how loudly it alerts or whether it opens an issue. |






<a name="metaxisdata-v1-QualityRuleConfig"></a>

### QualityRuleConfig
QualityRuleConfig is the typed parameters of one rule. Exactly one arm of the
oneof is set, and it must correspond to the rule&#39;s type; the filter, the empty
behavior and the count/percent metric are shared by every type.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| row_count | [RowCountConfig](#metaxisdata-v1-RowCountConfig) |  |  |
| row_count_change | [RowCountChangeConfig](#metaxisdata-v1-RowCountChangeConfig) |  |  |
| null_percent | [NullPercentConfig](#metaxisdata-v1-NullPercentConfig) |  |  |
| unique | [UniqueConfig](#metaxisdata-v1-UniqueConfig) |  |  |
| unique_combination | [UniqueCombinationConfig](#metaxisdata-v1-UniqueCombinationConfig) |  |  |
| accepted_values | [AcceptedValuesConfig](#metaxisdata-v1-AcceptedValuesConfig) |  |  |
| range | [RangeConfig](#metaxisdata-v1-RangeConfig) |  |  |
| regex | [RegexConfig](#metaxisdata-v1-RegexConfig) |  |  |
| string_length | [StringLengthConfig](#metaxisdata-v1-StringLengthConfig) |  |  |
| referential_integrity | [ReferentialIntegrityConfig](#metaxisdata-v1-ReferentialIntegrityConfig) |  |  |
| cross_column | [CrossColumnConfig](#metaxisdata-v1-CrossColumnConfig) |  |  |
| freshness | [FreshnessConfig](#metaxisdata-v1-FreshnessConfig) |  |  |
| custom_sql | [CustomSQLConfig](#metaxisdata-v1-CustomSQLConfig) |  |  |
| cel_expression | [CelExpressionConfig](#metaxisdata-v1-CelExpressionConfig) |  | v1.1. |
| schema_drift | [SchemaDriftConfig](#metaxisdata-v1-SchemaDriftConfig) |  | v1.1 first batch: metadata drift and grouped row-count bounds. |
| group_check | [GroupCheckConfig](#metaxisdata-v1-GroupCheckConfig) |  |  |
| aggregate | [AggregateConfig](#metaxisdata-v1-AggregateConfig) |  | v1.1 second batch: aggregates and cross-table reconciliation. |
| cross_table | [CrossTableConfig](#metaxisdata-v1-CrossTableConfig) |  |  |
| standard_code | [StandardCodeConfig](#metaxisdata-v1-StandardCodeConfig) |  | v1.2: national and industry standard codes. |
| segment_check | [SegmentCheckConfig](#metaxisdata-v1-SegmentCheckConfig) |  | v1.2: segment identity tracking across executions. |
| threshold_metric | [QualityThresholdMetric](#metaxisdata-v1-QualityThresholdMetric) |  |  |
| filter | [QualityFilter](#metaxisdata-v1-QualityFilter) |  |  |
| on_empty | [QualityEmptyBehavior](#metaxisdata-v1-QualityEmptyBehavior) |  |  |
| timeout_seconds | [int32](#int32) |  | How long one query of this check may run, in seconds. Zero means the server default (60); the accepted range is 1-300. A scheduled check still ends with its batch, so a long limit can be cut short by the batch&#39;s own deadline. |
| sampling | [QualityRuleSampling](#metaxisdata-v1-QualityRuleSampling) |  | How much of the target the check reads. Absent means every row the filter selects. This is the only sampling knob: which SQL mechanism implements a method depends on the target engine. |
| threshold_mode | [QualityThresholdMode](#metaxisdata-v1-QualityThresholdMode) |  | Where the bounds come from. UNSPECIFIED reads as STATIC. |
| baseline | [QualityBaseline](#metaxisdata-v1-QualityBaseline) |  | The learned-bounds settings, read only in BASELINE mode. |






<a name="metaxisdata-v1-QualityRuleDraftConfig"></a>

### QualityRuleDraftConfig
QualityRuleDraftConfig is one model-proposed rule, already validated into the
typed config. It is never executed without a human saving it as a rule.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| config | [QualityRuleConfig](#metaxisdata-v1-QualityRuleConfig) |  |  |
| severity | [QualitySeverity](#metaxisdata-v1-QualitySeverity) |  |  |
| title | [string](#string) |  |  |
| rationale | [string](#string) |  |  |
| confidence | [double](#double) |  |  |






<a name="metaxisdata-v1-QualityRuleHistory"></a>

### QualityRuleHistory
QualityRuleHistory is one rule&#39;s recent completed executions.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| rule | [string](#string) |  | Format: workspaces/{workspace}/qualityRules/{quality_rule} |
| executions | [QualityExecutionSummary](#metaxisdata-v1-QualityExecutionSummary) | repeated | Newest first. At most 20 are returned. |






<a name="metaxisdata-v1-QualityRuleReference"></a>

### QualityRuleReference



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| state | [QualityRuleState](#metaxisdata-v1-QualityRuleState) |  |  |
| severity | [QualitySeverity](#metaxisdata-v1-QualitySeverity) |  |  |
| orphaned_reason | [string](#string) |  | Why the target can no longer be resolved; empty while it is healthy. |






<a name="metaxisdata-v1-QualityRuleSampling"></a>

### QualityRuleSampling
QualityRuleSampling bounds how much of the target one execution reads. The two
methods are user intents: &#34;read a share of the rows&#34; and &#34;read at most this
many rows&#34;. The editor only offers the methods the target engine can express,
and the server refuses one it cannot, so a check never silently degrades to a
different sample.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| max_rows | [int64](#int64) |  | Read at most this many rows of the filtered relation. Every engine can express it, and the read cost is bounded; the rows are an arbitrary prefix, so the sample is not random. |
| percent | [double](#double) |  | Read approximately this percent (1-99) of the relation. The engine&#39;s own sampling clause decides the exact behavior; it is approximately random, and its cost depends on the engine. |






<a name="metaxisdata-v1-QualityRuleTemplate"></a>

### QualityRuleTemplate
QualityRuleTemplate is a reusable check definition: a check type with its
parameters, without a target or the columns a target owns. Applying one
prefills a check editor; the check still has to be saved.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityRuleTemplates/{quality_rule_template} |
| title | [string](#string) |  |  |
| description | [string](#string) |  |  |
| rule_type | [QualityRuleType](#metaxisdata-v1-QualityRuleType) |  |  |
| config | [QualityRuleConfig](#metaxisdata-v1-QualityRuleConfig) |  | The parameters to prefill. Target-bound fields (the checked column or columns, the filter, a schema-drift snapshot) are empty: a template names no table and no column. The config&#39;s oneof arm must match rule_type. |
| severity | [QualitySeverity](#metaxisdata-v1-QualitySeverity) |  |  |
| dimension | [QualityDimension](#metaxisdata-v1-QualityDimension) |  |  |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| update_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| created_by | [string](#string) |  | Format: users/{user}. Empty when the author is unknown. |
| updated_by | [string](#string) |  | Format: users/{user}. Empty when the last editor is unknown. |






<a name="metaxisdata-v1-QualityRuleTrend"></a>

### QualityRuleTrend
QualityRuleTrend is one check&#39;s measured history, oldest point first so a chart
draws left to right. Points come from the check&#39;s executions against its
current target: executions of an earlier rule definition that had a different
rule type are not comparable and are left out.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| rule | [string](#string) |  | Format: workspaces/{workspace}/qualityRules/{quality_rule} |
| unit | [QualityTrendUnit](#metaxisdata-v1-QualityTrendUnit) |  | The unit the points and both threshold bounds are expressed in. |
| points | [QualityRuleTrendPoint](#metaxisdata-v1-QualityRuleTrendPoint) | repeated |  |
| thresholds | [QualityThresholds](#metaxisdata-v1-QualityThresholds) |  | The band the check judges against now. It is set only when the newest point was judged with the rule&#39;s current revision, so the drawn band always describes the rule this trend was read with; a check edited since its last run draws no band and explains why in band_notice. |
| band_notice | [QualityTrendNotice](#metaxisdata-v1-QualityTrendNotice) |  |  |
| suggestion | [QualityThresholdSuggestion](#metaxisdata-v1-QualityThresholdSuggestion) |  | A threshold derived from the same history, offered to the editor. Nothing is applied by reading it; a person fills the form and saves the check. |
| history_restarted | [bool](#bool) |  | True when executions from an earlier rule type were left out, i.e. the drawn history starts at a type change. The window is then shorter than the requested limit even when older judged executions exist. |






<a name="metaxisdata-v1-QualityRuleTrendPoint"></a>

### QualityRuleTrendPoint
QualityRuleTrendPoint is one judged execution of the check.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| execution | [string](#string) |  | Format: workspaces/{workspace}/qualityExecutions/{quality_execution} |
| start_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| status | [QualityStatus](#metaxisdata-v1-QualityStatus) |  |  |
| value | [double](#double) |  | The quantity the check judged, in the trend&#39;s unit. For a PERCENT check this is failed rows over total rows; a row_count_change check plots its row count. |
| failed_rows | [int64](#int64) |  |  |
| total_rows | [int64](#int64) |  |  |
| sampled | [bool](#bool) |  | True when the observation was made over a sample rather than every row. |
| rule_revision | [int32](#int32) |  | The rule revision the execution was judged with. |






<a name="metaxisdata-v1-QualityRun"></a>

### QualityRun
QualityRun is one dispatch batch that belongs to one target: the executions a
scheduler tick or a manual request planned for that target together. It is a
projection over quality_run and the executions it planned, not a second source
of truth; the execution remains the per-check unit and the evidence. The batch
counts and outcome are therefore the target&#39;s counts and outcome.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityRuns/{quality_run}. The last segment is the row id, which is immutable for the row&#39;s lifetime. |
| instance | [string](#string) |  | The instance whose connection budget admitted the batch. Format: instances/{instance} |
| trigger | [QualityExecutionTrigger](#metaxisdata-v1-QualityExecutionTrigger) |  |  |
| state | [QualityExecutionState](#metaxisdata-v1-QualityExecutionState) |  | The batch lifecycle: PENDING, RUNNING, COMPLETED or ABANDONED. A COMPLETED batch may still have failed checks; outcome carries what it found. |
| outcome | [QualityStatus](#metaxisdata-v1-QualityStatus) |  | The worst verdict among the batch&#39;s terminal executions. Unset while the batch is queued or running, and on an abandoned batch. |
| counts | [QualityStatusCounts](#metaxisdata-v1-QualityStatusCounts) |  | The batch-wide tally. total counts every planned execution; the per-verdict fields count only the ones that reached that verdict. |
| initiator | [string](#string) |  | The principal that started a manual batch. Empty for a scheduled batch. Format: users/{user} |
| start_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| finish_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Unset while the batch is PENDING or RUNNING. |
| target | [QualityTarget](#metaxisdata-v1-QualityTarget) |  | Scheduling is a property of the target, so each batch belongs to exactly one target; a manual selection that spans targets is split into one batch per target. |
| rule_revision_min | [int32](#int32) |  | The range of rule revisions the batch&#39;s executions actually judged, so two batches are only compared when they ran the same definitions. Zero while no execution has run. |
| rule_revision_max | [int32](#int32) |  |  |
| retry_count | [int32](#int32) |  | How many scheduled attempts in this batch were retries, i.e. executions whose attempt number is greater than one. Zero for a batch whose checks all ran on their first attempt and for manual batches. |






<a name="metaxisdata-v1-QualityStatusCounts"></a>

### QualityStatusCounts
QualityStatusCounts is the six-state tally of a set of executions.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| total | [int32](#int32) |  |  |
| pass | [int32](#int32) |  |  |
| warn | [int32](#int32) |  |  |
| fail | [int32](#int32) |  |  |
| error | [int32](#int32) |  |  |
| skipped | [int32](#int32) |  |  |
| not_evaluated | [int32](#int32) |  |  |






<a name="metaxisdata-v1-QualitySuggestion"></a>

### QualitySuggestion
QualitySuggestion is one model-proposed rule draft or semantic label waiting
for a reviewer. Nothing here is a rule: accepting a suggestion goes through the
normal rule or label path.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualitySuggestions/{quality_suggestion} |
| kind | [QualitySuggestionKind](#metaxisdata-v1-QualitySuggestionKind) |  |  |
| source | [QualitySuggestionSource](#metaxisdata-v1-QualitySuggestionSource) |  |  |
| target | [QualityTarget](#metaxisdata-v1-QualityTarget) |  | The target the suggestion is about. |
| payload | [QualitySuggestionPayload](#metaxisdata-v1-QualitySuggestionPayload) |  |  |
| status | [QualitySuggestionStatus](#metaxisdata-v1-QualitySuggestionStatus) |  |  |
| provider | [string](#string) |  | The model that produced it. |
| model | [string](#string) |  |  |
| prompt_version | [string](#string) |  |  |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| decided_by | [string](#string) |  | Who decided it. Format: users/{user}. Empty while pending and on a WITHDRAWN suggestion, which no reviewer decided; a withdrawal&#39;s reason is in decision_note. |
| decide_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the reviewer decided it, or when the proposing agent withdrew it. |
| decision_note | [string](#string) |  |  |
| refresh_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When a later generation pass refreshed this pending proposal&#39;s payload. Unset when the proposal has not been refreshed. |
| viewer_permissions | [string](#string) | repeated | The permissions the caller holds on this suggestion&#39;s target, e.g. &#34;metaxisdata.dataQuality.rules.create&#34;. Output only; a page uses it to gate the row&#39;s create-rule and decision actions without a second request. |
| concern | [string](#string) |  | The proposing agent&#39;s own objection to this draft. A draft carrying one is never adopted automatically: the model that drafted it can see false positives the adoption gate cannot, and the review queue shows the doubt beside the draft it is about. |
| number | [int64](#int64) |  | The public citation number an owner writes as &#34;#87&#34;. It is allocated from the one shared sequence, is never reused, and is deliberately not the resource id or the row id. |






<a name="metaxisdata-v1-QualitySuggestionPayload"></a>

### QualitySuggestionPayload
QualitySuggestionPayload is the review-queue payload: a rule draft the reviewer
can load into the editor, or a semantic label awaiting confirmation.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| rule | [QualityRuleDraftConfig](#metaxisdata-v1-QualityRuleDraftConfig) |  |  |
| label | [SemanticLabelSuggestion](#metaxisdata-v1-SemanticLabelSuggestion) |  |  |






<a name="metaxisdata-v1-QualitySuggestionQueueSummary"></a>

### QualitySuggestionQueueSummary
QualitySuggestionQueueSummary is what one generation pass did to the review
queue. Generation reconciles proposals with the facts and with the live queue
instead of appending rows, so a pass can create, refresh, close or skip
proposals; these counts let the client explain the result.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| created | [int32](#int32) |  | Proposals that did not exist before this pass. |
| refreshed | [int32](#int32) |  | Pending proposals whose payload this pass updated. |
| superseded | [int32](#int32) |  | Pending proposals the pass closed because their fact now exists. |
| skipped_existing_fact | [int32](#int32) |  | Skipped because the fact already exists: the column has a label, or a rule with the same identity exists. |
| skipped_pending | [int32](#int32) |  | Skipped because an equivalent proposal is already pending; the default mode leaves it untouched instead of spending another analysis. |
| skipped_decided | [int32](#int32) |  | Skipped because the same proposal was already accepted or rejected and the request did not force regeneration. |
| skipped_columns | [string](#string) | repeated | The columns a generation pass derived no proposal for, so the client can name them. A label pass lists columns it left out because they already had a label or a live proposal; a deterministic recommendation lists columns no check could be derived for. A column whose candidate lost the pass&#39;s per-type budget is not listed, because a proposal for it was derived. |
| rejected_drafts | [QualitySuggestionRejection](#metaxisdata-v1-QualitySuggestionRejection) | repeated | Drafts the model proposed that the rule pipeline refused, with the reason. The model&#39;s answer can name a value the target cannot hold (an accepted value that is not one of an enum column&#39;s labels, for example); reporting the refusal lets the client explain the smaller queue instead of leaving it unexplained. It is empty when every draft was usable. |






<a name="metaxisdata-v1-QualitySuggestionReference"></a>

### QualitySuggestionReference



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| kind | [QualitySuggestionKind](#metaxisdata-v1-QualitySuggestionKind) |  |  |
| status | [QualitySuggestionStatus](#metaxisdata-v1-QualitySuggestionStatus) |  |  |






<a name="metaxisdata-v1-QualitySuggestionRejection"></a>

### QualitySuggestionRejection
QualitySuggestionRejection is one model draft a generation pass refused before
queueing it.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| title | [string](#string) |  | The draft&#39;s title. |
| reason | [string](#string) |  | The server&#39;s reason, in the server&#39;s wording. |






<a name="metaxisdata-v1-QualityTarget"></a>

### QualityTarget
QualityTarget is what a rule observes.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| meta_guid | [string](#string) |  | The globally unique metadata GUID of the target table. |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| path | [QualityTargetPath](#metaxisdata-v1-QualityTargetPath) |  | Where the target lived when the rule was saved. It is display metadata, not identity: the GUID and its meta type are the identity. |
| columns | [string](#string) | repeated | The columns the rule reads, as a snapshot for display. The column named in the config is authoritative; validation requires them to agree. |






<a name="metaxisdata-v1-QualityTargetColumn"></a>

### QualityTargetColumn
QualityTargetColumn is one column of a resolved target.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  |  |
| type | [string](#string) |  |  |
| nullable | [bool](#bool) |  |  |






<a name="metaxisdata-v1-QualityTargetKey"></a>

### QualityTargetKey
QualityTargetKey names one target by the only pair that identifies it: the
metadata GUID and the object type. It is an address, not a snapshot — the
metadata browser sends the objects it is showing so one call returns their
trust signals.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| target_guid | [string](#string) |  | The target&#39;s metadata GUID. Required. |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  | The target&#39;s object type. Required, because a GUID alone does not identify a registry row across object types. |






<a name="metaxisdata-v1-QualityTargetPath"></a>

### QualityTargetPath
QualityTargetPath is the display snapshot of where a target lived when the
rule was saved.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| instance | [string](#string) |  |  |
| database | [string](#string) |  |  |
| schema | [string](#string) |  |  |
| object | [string](#string) |  |  |
| column | [string](#string) |  | Display snapshot only. The checked column is the one named in the rule&#39;s typed config; this field may be empty for rules written before it was populated, and is empty for a table-level rule. |






<a name="metaxisdata-v1-QualityTargetSchedule"></a>

### QualityTargetSchedule
QualityTargetSchedule is a target&#39;s one schedule: the cadence every enabled
check of the target runs at, and when the target next comes due. Scheduling is
per target, so all of its checks are planned and executed together. A target
runs either on a fixed interval or on a cron expression, never both.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| schedule_interval | [google.protobuf.Duration](#google-protobuf-Duration) |  | How often the target&#39;s enabled checks run, between 15 minutes and 7 days. A cron target keeps the expression&#39;s nominal gap here as the cadence it falls back to when the expression is cleared, so the editor can seed interval mode from it; cron decides the actual occurrence. |
| next_run_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the scheduler next considers the target due. Unset while the target has no enabled check. |
| cron | [string](#string) |  | A standard five-field cron expression evaluated in timezone, for example &#34;0 2 * * *&#34; for every day at 02:00. Empty when the target runs on schedule_interval instead. |
| timezone | [string](#string) |  | The IANA time zone the cron expression is evaluated in, for example &#34;Asia/Shanghai&#34;. Empty for an interval schedule. When a request leaves it empty, the server resolves it to the workspace&#39;s check time zone at save time and stores the resolved zone. |






<a name="metaxisdata-v1-QualityTargetSummary"></a>

### QualityTargetSummary
QualityTargetSummary is one row of the target directory: the target identity
plus the counts and health the row and the workspace header render.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| target | [QualityTarget](#metaxisdata-v1-QualityTarget) |  | The target, named by GUID and object type. Its path is the snapshot stored with the rules; the column list is empty here. |
| rule_count | [int32](#int32) |  | Live rules only; archived rules are excluded. |
| enabled_rule_count | [int32](#int32) |  |  |
| paused_rule_count | [int32](#int32) |  |  |
| column_count | [int32](#int32) |  | Distinct columns the target&#39;s rules read. |
| open_issue_count | [int32](#int32) |  |  |
| pending_draft_count | [int32](#int32) |  |  |
| pending_label_count | [int32](#int32) |  |  |
| worst_status | [QualityStatus](#metaxisdata-v1-QualityStatus) |  | The worst latest result across the target&#39;s rules; UNSPECIFIED when no rule has run yet. ERROR outranks FAIL: a check that could not run needs attention more than one whose data failed. |
| last_run_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| schema_changed | [bool](#bool) |  | Whether at least one rule was saved against a different target structure fingerprint than the registry currently records. |
| orphaned | [bool](#bool) |  | Whether the target can no longer be resolved (the registry row, instance or database is gone). The rows stay readable because their target path is a snapshot, but runs are skipped. |
| latest_run | [QualityRun](#metaxisdata-v1-QualityRun) |  | The target&#39;s most recent run. A run belongs to one target, so it is the per-target batch summary the directory and the workspace show; unset when the target has never run. |
| run_count | [int32](#int32) |  | How many dispatch batches belong to this target. |
| schedule | [QualityTargetSchedule](#metaxisdata-v1-QualityTargetSchedule) |  | The target&#39;s schedule and next run. A target with rules always has a schedule; a target whose checks are all paused has an interval but no next run. |
| quality_score | [double](#double) | optional | The target&#39;s quality score, 0-100, over its enabled rules&#39; latest judged results. Unset when no enabled rule has been judged. The formula is the workspace&#39;s; see docs/data-quality.md. |
| scored_rule_count | [int32](#int32) |  |  |
| recent_pass_rate | [double](#double) | optional | The pass share of the target&#39;s most recent completed executions (at most 20): PASS / (PASS &#43; WARN &#43; FAIL). ERROR, SKIPPED and NOT_EVALUATED are excluded because they are not verdicts. Unset when none of them is judged; recent_execution_count is how many were. |
| recent_execution_count | [int32](#int32) |  |  |
| covered_column_count | [int32](#int32) |  | Column coverage: how many of the target&#39;s current registry columns at least one ENABLED check reads, and the target&#39;s current registry column count. A check that names no column, a paused check and a column that no longer exists in the registry cover nothing, so covered_column_count never exceeds total_column_count; both come from one registry read, which is what keeps that true while schema sync is rewriting the column list. A target whose registry row no longer resolves reports 0/0. The formula is the workspace coverage&#39;s; see docs/data-quality.md. |
| total_column_count | [int32](#int32) |  |  |






<a name="metaxisdata-v1-QualityThresholdBaseline"></a>

### QualityThresholdBaseline
QualityThresholdBaseline is the evidence behind a learned bound, so a result
can be explained after the check&#39;s history moved on.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| median | [double](#double) |  |  |
| mad | [double](#double) |  | The median absolute deviation, before the normal-consistency factor. It is raw so a reader can redo the arithmetic the bound came from. |
| sample_size | [int32](#int32) |  | How many observations the bounds were derived from. |
| window_start_unix_ms | [int64](#int64) |  |  |
| window_end_unix_ms | [int64](#int64) |  |  |
| sensitivity | [QualityBaselineSensitivity](#metaxisdata-v1-QualityBaselineSensitivity) |  |  |
| direction | [QualityBaselineDirection](#metaxisdata-v1-QualityBaselineDirection) |  |  |
| fail_lower | [double](#double) | optional | The bounds that actually judged this execution. A side the direction does not bound is unset. |
| fail_upper | [double](#double) | optional |  |
| warn_lower | [double](#double) | optional |  |
| warn_upper | [double](#double) | optional |  |






<a name="metaxisdata-v1-QualityThresholdSuggestion"></a>

### QualityThresholdSuggestion
QualityThresholdSuggestion is a threshold derived from the check&#39;s history. It
is a starting point for the editor, never a verdict: the values are rounded for
display, the method is stated, and nothing is written until the check is saved.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| thresholds | [QualityThresholds](#metaxisdata-v1-QualityThresholds) |  | The suggested bounds, in the trend&#39;s unit and shaped like the snapshot the check itself records: fail_value/warn_value for a single upper bound, and the fail/warn pairs for the two-sided row-count bounds. Unset when no suggestion could be derived; notice then says why. |
| sample_size | [int32](#int32) |  | How many judged executions the suggestion was derived from. |
| method | [QualityThresholdSuggestionMethod](#metaxisdata-v1-QualityThresholdSuggestionMethod) |  |  |
| notice | [QualityTrendNotice](#metaxisdata-v1-QualityTrendNotice) |  |  |






<a name="metaxisdata-v1-QualityThresholds"></a>

### QualityThresholds
QualityThresholds is the threshold snapshot a result records, so a historical
result can be explained after the rule&#39;s thresholds changed. For
GREATER_THAN / LESS_THAN only value fields are set; for the range comparisons
the lower and upper bounds are.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| warn_value | [double](#double) | optional | Unset means the rule has no warning level. |
| fail_value | [double](#double) | optional |  |
| warn_value_upper | [double](#double) | optional |  |
| fail_value_upper | [double](#double) | optional |  |
| comparison | [QualityComparison](#metaxisdata-v1-QualityComparison) |  |  |
| on_empty | [QualityEmptyBehavior](#metaxisdata-v1-QualityEmptyBehavior) |  |  |
| baseline | [QualityThresholdBaseline](#metaxisdata-v1-QualityThresholdBaseline) |  | The baseline this execution judged with. Set only for a BASELINE-mode check, and only when the bounds were actually learned; a cold-start execution records no bounds and reports NOT_EVALUATED. |






<a name="metaxisdata-v1-QualityToolCall"></a>

### QualityToolCall
QualityToolCall is one tool invocation in an assistant message.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| name | [string](#string) |  |  |
| arguments | [string](#string) |  |  |






<a name="metaxisdata-v1-QualityTrendPoint"></a>

### QualityTrendPoint
QualityTrendPoint is one day of result tallies.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| date | [string](#string) |  | The day, as YYYY-MM-DD in UTC. |
| pass | [int32](#int32) |  |  |
| warn | [int32](#int32) |  |  |
| fail | [int32](#int32) |  |  |
| error | [int32](#int32) |  |  |
| skipped | [int32](#int32) |  |  |
| not_evaluated | [int32](#int32) |  |  |
| total | [int32](#int32) |  |  |






<a name="metaxisdata-v1-RangeConfig"></a>

### RangeConfig
RangeConfig counts rows outside a bound pair. At least one bound is required;
the values are strings parsed with the column&#39;s type.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| column | [string](#string) |  |  |
| min | [string](#string) | optional |  |
| max | [string](#string) | optional |  |
| inclusive | [bool](#bool) |  | Whether both bounds are inclusive. Default false, i.e. the interval is open on both ends. |
| fail_threshold | [double](#double) | optional |  |
| warn_threshold | [double](#double) | optional |  |






<a name="metaxisdata-v1-RecommendQualityChecksRequest"></a>

### RecommendQualityChecksRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| table_guid | [string](#string) |  | The globally unique metadata GUID of the table. |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| columns | [string](#string) | repeated | The columns to consider for column-level checks; empty means every column of the table. At most 50. Table-level checks (row count, freshness) describe the relation as a whole, so they are considered regardless of this list. |
| language | [string](#string) |  | The language the draft titles and rationales are written in, e.g. &#34;en&#34; or &#34;zh-CN&#34;. |
| force_regenerate | [bool](#bool) |  | Regenerate proposals that already have a pending proposal, or were already decided. Regeneration still never duplicates: it refreshes the one pending proposal per identity. |






<a name="metaxisdata-v1-RecommendQualityChecksResponse"></a>

### RecommendQualityChecksResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_suggestions | [QualitySuggestion](#metaxisdata-v1-QualitySuggestion) | repeated | The rule drafts this pass queued, created or refreshed. |
| summary | [QualitySuggestionQueueSummary](#metaxisdata-v1-QualitySuggestionQueueSummary) |  | What the pass did to the queue, including the columns no check was derived for. |






<a name="metaxisdata-v1-ReferentialIntegrityConfig"></a>

### ReferentialIntegrityConfig
ReferentialIntegrityConfig counts child rows with no matching parent row. The
parent must live in the same instance, database and schema.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| child_column | [string](#string) |  |  |
| parent_table | [string](#string) |  | The parent table as &#34;schema.table&#34;. |
| parent_column | [string](#string) |  |  |
| allow_null | [bool](#bool) |  | When true, a NULL child value is not an orphan. Default false. |
| fail_threshold | [double](#double) | optional |  |
| warn_threshold | [double](#double) | optional |  |






<a name="metaxisdata-v1-RegexConfig"></a>

### RegexConfig
RegexConfig counts rows whose column value does not match a regular
expression. The pattern is Go RE2 syntax and is also translated for the
engine&#39;s own regex operator.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| column | [string](#string) |  |  |
| pattern | [string](#string) |  |  |
| fail_threshold | [double](#double) | optional |  |
| warn_threshold | [double](#double) | optional |  |






<a name="metaxisdata-v1-ResolveQualityReferenceRequest"></a>

### ResolveQualityReferenceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| number | [int64](#int64) |  | The public citation number to resolve, e.g. 125 for &#34;#125&#34;. |






<a name="metaxisdata-v1-ResumeQualityAgentSessionRequest"></a>

### ResumeQualityAgentSessionRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  |  |
| expected_revision | [int32](#int32) |  |  |






<a name="metaxisdata-v1-RowCountChangeConfig"></a>

### RowCountChangeConfig
RowCountChangeConfig bounds the change against the rule&#39;s last successful
observation. Without a recent baseline the result is NOT_EVALUATED.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| max_increase_pct | [double](#double) | optional |  |
| max_decrease_pct | [double](#double) | optional |  |
| warn_increase_pct | [double](#double) | optional |  |
| warn_decrease_pct | [double](#double) | optional |  |






<a name="metaxisdata-v1-RowCountConfig"></a>

### RowCountConfig
RowCountConfig bounds the number of rows. At least one bound is required; a
warn bound makes the rule report WARN before it reports FAIL.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| min_rows | [int64](#int64) | optional |  |
| max_rows | [int64](#int64) | optional |  |
| exact_rows | [int64](#int64) | optional | When set, the row count must equal it exactly. |
| warn_min_rows | [int64](#int64) | optional |  |
| warn_max_rows | [int64](#int64) | optional |  |






<a name="metaxisdata-v1-RunQualityRulesRequest"></a>

### RunQualityRulesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| rules | [string](#string) | repeated | The rules to run, at most 200. At least one of rules, instance and target_guid must be set. |
| instance | [string](#string) |  | Restrict the selection to the enabled rules of one instance. Format: instances/{instance} |
| target_guid | [string](#string) |  | Restrict the selection to the enabled rules that watch this table. |






<a name="metaxisdata-v1-RunQualityRulesResponse"></a>

### RunQualityRulesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| executions | [QualityExecution](#metaxisdata-v1-QualityExecution) | repeated | One execution per selected rule, planned and queued for the runner. All of them are PENDING when the response is returned; poll GetQualityExecution. |






<a name="metaxisdata-v1-SchemaDriftColumn"></a>

### SchemaDriftColumn
SchemaDriftColumn is one column of the snapshot a schema-drift rule expects.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  |  |
| type | [string](#string) |  |  |
| nullable | [bool](#bool) | optional | Whether the column is nullable. Unset means the rule does not judge nullability for this column: a snapshot written before nullability was compared stays usable and does not report a false drift. The editor and the API&#39;s fill-from-target path always set it. |






<a name="metaxisdata-v1-SchemaDriftConfig"></a>

### SchemaDriftConfig
SchemaDriftConfig compares the live column list with the snapshot taken when
the rule was saved. The rule reads metadata only, so it costs the target
database nothing.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| expected_columns | [SchemaDriftColumn](#metaxisdata-v1-SchemaDriftColumn) | repeated | The snapshot. The API fills it from the current columns when a rule is created without one, and the editor lets a user adjust it. |
| check_types | [bool](#bool) | optional | Whether a changed column type or nullability is drift. Unset means true: either change is drift unless the rule author turns the check off. |
| check_order | [bool](#bool) |  | Whether a changed column order is drift. Default false. |
| allow_extra_columns | [bool](#bool) |  | Whether a column the snapshot does not name is drift. Default false. |
| fail_threshold | [double](#double) | optional | Drift items tolerated. The metric is always COUNT here. |
| warn_threshold | [double](#double) | optional |  |






<a name="metaxisdata-v1-SegmentCheckConfig"></a>

### SegmentCheckConfig
SegmentCheckConfig fails when a segment that the check&#39;s recent executions
observed is missing from the current one. A segment is the distinct
combination of the grouping columns.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| columns | [string](#string) | repeated | The columns that identify a segment (1-5). |
| baseline_runs | [int32](#int32) |  | How many previous judged executions form the baseline. 0 means the default (3); the accepted range is 1-10. Executions judged against another target, or recorded before segment evidence existed, are skipped. |
| min_occurrences | [int32](#int32) |  | How many of the baseline executions a segment must appear in to be expected in the current one. 0 means the default (2). It is clamped to the number of baseline runs actually available, so the second execution already judges. |
| fail_threshold | [double](#double) | optional |  |
| warn_threshold | [double](#double) | optional |  |






<a name="metaxisdata-v1-SegmentObservation"></a>

### SegmentObservation
SegmentObservation is the segment set one segment-check execution observed,
kept as the baseline the following executions are judged against.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| observed | [SegmentRecord](#metaxisdata-v1-SegmentRecord) | repeated | The segments this execution saw, largest first. Bounded by a fixed cap, so a truncated observation carries only the largest segments. |
| new_segments | [SegmentRecord](#metaxisdata-v1-SegmentRecord) | repeated | The observed segments the baseline did not have. They are evidence only: a new segment does not fail the check. |
| truncated | [bool](#bool) |  | True when the observed set was cut off by the segment cap. |
| baseline_runs | [int32](#int32) |  | How many previous executions formed the baseline; 0 means there was none. |
| expected_count | [int64](#int64) |  | How many segments the baseline expected. |
| disappeared | [SegmentRecord](#metaxisdata-v1-SegmentRecord) | repeated | The expected segments the current execution did not observe: the ones that failed the check. Each carries the last baseline run that saw it and its row count then. Empty when the check passed. |






<a name="metaxisdata-v1-SegmentRecord"></a>

### SegmentRecord
SegmentRecord is one segment: its key values and row count.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| values | [string](#string) | repeated | One display-rendered value per grouping column, in the rule&#39;s column order. |
| row_count | [int64](#int64) |  |  |
| last_seen | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the baseline last observed the segment. Unset for a segment this execution observed. |
| is_null | [bool](#bool) | repeated | Whether the matching value in values is SQL NULL. The list is parallel to values; a missing entry reads as not null. |
| masked | [bool](#bool) | repeated | Whether the matching value in values was redacted before storage. The list is parallel to values; a missing entry reads as not redacted. |
| value_digests | [string](#string) | repeated | A digest of the full value behind each entry of values, hex encoded. Values are truncated for display; the digest is what tells two segments with the same 128-byte prefix apart across executions. The list is parallel to values; a missing entry reads as empty (fall back to the value). |






<a name="metaxisdata-v1-SemanticLabelEvidence"></a>

### SemanticLabelEvidence
SemanticLabelEvidence is why a label was assigned. It cites the inputs the
labeler saw so a reviewer can check the reasoning without re-running it.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| columns | [string](#string) | repeated | Columns whose values or context the label derives from. |
| metrics | [string](#string) | repeated | Profile facts such as &#34;null_rate=0.02&#34; or &#34;distinct=12&#34;. |
| lineage | [string](#string) | repeated | Lineage relations that motivated the label, e.g. &#34;join key of orders&#34;. |
| rationale | [string](#string) |  |  |






<a name="metaxisdata-v1-SemanticLabelSuggestion"></a>

### SemanticLabelSuggestion
SemanticLabelSuggestion is a model-proposed semantic label for one column.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| column | [string](#string) |  |  |
| label | [QualitySemanticType](#metaxisdata-v1-QualitySemanticType) |  |  |
| confidence | [double](#double) |  |  |
| evidence | [SemanticLabelEvidence](#metaxisdata-v1-SemanticLabelEvidence) |  |  |
| suggested_rule_types | [QualityRuleType](#metaxisdata-v1-QualityRuleType) | repeated | The rule types the deterministic mapping would suggest for this label, in display order. The model may rank types but may not invent one. |






<a name="metaxisdata-v1-SendQualityAgentMessageRequest"></a>

### SendQualityAgentMessageRequest
SendQualityAgentMessageRequest appends the owner&#39;s message and wakes the agent.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent} |
| message_body | [string](#string) |  | The owner&#39;s prose: a free-form message, or the custom text of an answer that does not use the structured answers field. Empty for a structured answer. The field name is deliberately not `content`: the audit redaction list matches field names and this body must not enter the ledger. |
| request_id | [string](#string) |  | A client-generated idempotency id; repeating it returns the existing message. |
| reply_to | [string](#string) |  | The ask this message answers, when it is a reply to a question. Format: workspaces/{workspace}/qualityAgentAsks/{quality_agent_ask}. When set, the ask is answered atomically and the answer is delivered to the requests behind it. |
| intent | [QualityAgentMessageIntent](#metaxisdata-v1-QualityAgentMessageIntent) |  | MESSAGE for free text, ANSWER for a reply_to, DISMISS to close the ask without answering it. UNSPECIFIED behaves as MESSAGE/ANSWER from reply_to. |
| answers | [QualityAgentAnswer](#metaxisdata-v1-QualityAgentAnswer) | repeated | The structured answer to reply_to. When empty and the ask has one question, message_body is taken as that question&#39;s custom answer. When the ask offers options or has several questions, this field is required. |






<a name="metaxisdata-v1-SetQualityAgentAdoptionRequest"></a>

### SetQualityAgentAdoptionRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent} |
| adoption | [QualityAgentAdoptionSetting](#metaxisdata-v1-QualityAgentAdoptionSetting) |  |  |






<a name="metaxisdata-v1-StandardCodeConfig"></a>

### StandardCodeConfig
StandardCodeConfig validates one column against a national or industry
standard code. The standard fixes the value shape, the check digit where one
exists, and whether the value must exist in the standard&#39;s built-in code
table. The rule reads a bounded sample of the column and validates every row
in process, so its verdict is a sample verdict like cel_expression&#39;s.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| column | [string](#string) |  |  |
| standard | [QualityStandardCode](#metaxisdata-v1-QualityStandardCode) |  |  |
| allow_null | [bool](#bool) |  | When false (the default), a NULL value is a violation. |
| sample_rows | [int32](#int32) |  | How many rows of the filtered relation one execution reads. 0 means the default (10000); the accepted range is 1-100000. |
| fail_threshold | [double](#double) | optional |  |
| warn_threshold | [double](#double) | optional |  |
| code_table | [string](#string) |  | Optional workspace code table the value must also exist in, as a &#34;workspaces/{workspace}/qualityCodeTables/{quality_code_table}&#34; resource name. Required for QUALITY_STANDARD_CODE_CUSTOM_CODE_TABLE; for a built-in standard it narrows the accepted values (for example a customer&#39;s current division list). |






<a name="metaxisdata-v1-StartQualityAgentRequest"></a>

### StartQualityAgentRequest
StartQualityAgentRequest activates a draft or paused agent.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent} |






<a name="metaxisdata-v1-StringLengthConfig"></a>

### StringLengthConfig
StringLengthConfig counts rows whose string length is outside the bounds.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| column | [string](#string) |  |  |
| min_len | [int64](#int64) | optional |  |
| max_len | [int64](#int64) | optional |  |
| fail_threshold | [double](#double) | optional |  |
| warn_threshold | [double](#double) | optional |  |






<a name="metaxisdata-v1-SuggestColumnLabelsRequest"></a>

### SuggestColumnLabelsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| table_guid | [string](#string) |  | The globally unique metadata GUID of the table. |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| columns | [string](#string) | repeated | The columns to label; empty means every column of the table. At most 50. |
| language | [string](#string) |  | The language the evidence and rationale are written in, e.g. &#34;en&#34; or &#34;zh-CN&#34;. |
| force_regenerate | [bool](#bool) |  | Re-analyze columns that are already labeled, already have a pending proposal, or were already decided. Regeneration still never duplicates: it refreshes the one pending proposal per column. |






<a name="metaxisdata-v1-SuggestColumnLabelsResponse"></a>

### SuggestColumnLabelsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_suggestions | [QualitySuggestion](#metaxisdata-v1-QualitySuggestion) | repeated | The label and rule-draft proposals this pass queued, created or refreshed. |
| summary | [QualitySuggestionQueueSummary](#metaxisdata-v1-QualitySuggestionQueueSummary) |  | What the pass did to the queue, including the columns it left out. |






<a name="metaxisdata-v1-SuggestQualityRuleRequest"></a>

### SuggestQualityRuleRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| table_guid | [string](#string) |  | The globally unique metadata GUID of the table. |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| columns | [string](#string) | repeated | The columns the intent is about; empty means the rule may use any column. |
| intent | [string](#string) |  | The natural-language intent, e.g. &#34;email must not be empty&#34;. |
| language | [string](#string) |  | The language the intent and the draft are written in, e.g. &#34;en&#34; or &#34;zh-CN&#34;. |
| force_regenerate | [bool](#bool) |  | Re-propose drafts that were already accepted or rejected, and re-analyze columns that already have a fact. The queue is still deduplicated by identity: regeneration refreshes an existing pending proposal instead of appending a duplicate. |






<a name="metaxisdata-v1-SuggestQualityRuleResponse"></a>

### SuggestQualityRuleResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_suggestions | [QualitySuggestion](#metaxisdata-v1-QualitySuggestion) | repeated | The drafts this pass queued, created or refreshed. Empty when every draft was already covered by a fact, was already decided, or failed validation. |
| summary | [QualitySuggestionQueueSummary](#metaxisdata-v1-QualitySuggestionQueueSummary) |  | What the pass did to the queue. |






<a name="metaxisdata-v1-TransferQualityAgentOwnershipRequest"></a>

### TransferQualityAgentOwnershipRequest
TransferQualityAgentOwnershipRequest hands one agent to another member.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent} |
| owner | [string](#string) |  | Format: users/{user}. The new owner must be an active human member. |






<a name="metaxisdata-v1-UniqueCombinationConfig"></a>

### UniqueCombinationConfig
UniqueCombinationConfig counts duplicated tuples across several columns, or
across every column of the table when all_columns is set.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| columns | [string](#string) | repeated |  |
| all_columns | [bool](#bool) |  | Use every column of the target table instead of the list above. That makes the rule a whole-row duplicate check. |
| count_nulls | [bool](#bool) |  |  |
| fail_threshold | [double](#double) | optional |  |
| warn_threshold | [double](#double) | optional |  |






<a name="metaxisdata-v1-UniqueConfig"></a>

### UniqueConfig
UniqueConfig counts duplicated non-NULL values in one column. The threshold is
measured per threshold_metric; the default fail threshold is zero.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| column | [string](#string) |  |  |
| count_nulls | [bool](#bool) |  | When true, NULL values are treated as a value: more than one NULL is a duplicate. The default is false, matching SQL uniqueness. |
| fail_threshold | [double](#double) | optional |  |
| warn_threshold | [double](#double) | optional |  |






<a name="metaxisdata-v1-UpdateColumnLabelRequest"></a>

### UpdateColumnLabelRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| table_guid | [string](#string) |  | The globally unique metadata GUID of the table. |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| column | [string](#string) |  |  |
| label | [QualitySemanticType](#metaxisdata-v1-QualitySemanticType) |  | The label to accept. Required by ACCEPT and ignored by CLEAR. |
| action | [ColumnLabelAction](#metaxisdata-v1-ColumnLabelAction) |  |  |






<a name="metaxisdata-v1-UpdateColumnLabelResponse"></a>

### UpdateColumnLabelResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| column_label | [ColumnSemanticLabel](#metaxisdata-v1-ColumnSemanticLabel) |  | The stored label, unset after CLEAR. |






<a name="metaxisdata-v1-UpdateQualityAgentRequest"></a>

### UpdateQualityAgentRequest
UpdateQualityAgentRequest replaces the masked configuration fields.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_agent | [QualityAgent](#metaxisdata-v1-QualityAgent) |  |  |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | Fields to replace: display_name, description, owner, language, databases, capabilities, provider_profile, provider_model, report_schedule, adoption. |






<a name="metaxisdata-v1-UpdateQualityCodeTableRequest"></a>

### UpdateQualityCodeTableRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_code_table | [QualityCodeTable](#metaxisdata-v1-QualityCodeTable) |  |  |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The fields to replace: &#34;title&#34;, &#34;description&#34;, &#34;values&#34;. |






<a name="metaxisdata-v1-UpdateQualityContractRequest"></a>

### UpdateQualityContractRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| target_guid | [string](#string) |  |  |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| settings | [QualityContractSettings](#metaxisdata-v1-QualityContractSettings) |  | The complete settings; the update replaces them rather than patching fields. |
| draft | [QualityPlan](#metaxisdata-v1-QualityPlan) |  | The complete plan draft, when the caller is editing the plan. Absent leaves the staged draft untouched; an empty draft clears it. A draft only changes the staged state: publishing is still PublishQualityContract. |
| staged_base_version | [int32](#int32) |  | The published version the draft was written against. Required when draft is set; a stale value is refused with Aborted instead of rebasing silently. |






<a name="metaxisdata-v1-UpdateQualityIssueRequest"></a>

### UpdateQualityIssueRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| issue | [QualityIssue](#metaxisdata-v1-QualityIssue) |  | The issue to update. Its name identifies it. |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The fields to change: status (RESOLVED only), resolution_reason, resolution_note, acknowledged or muted_until. |
| acknowledged | [bool](#bool) |  | Whether to acknowledge the issue. Acknowledgement is an action rather than a stored field of QualityIssue, so the update mask path &#34;acknowledged&#34; reads this value; false is rejected because clearing an acknowledgement is not a supported transition. |






<a name="metaxisdata-v1-UpdateQualityRuleRequest"></a>

### UpdateQualityRuleRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| rule | [QualityRule](#metaxisdata-v1-QualityRule) |  | The rule to update. Its name identifies it; only the fields named by update_mask are written. |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  |  |






<a name="metaxisdata-v1-UpdateQualityRuleTemplateRequest"></a>

### UpdateQualityRuleTemplateRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_rule_template | [QualityRuleTemplate](#metaxisdata-v1-QualityRuleTemplate) |  |  |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The fields to replace: &#34;title&#34;, &#34;description&#34;, &#34;severity&#34;, &#34;dimension&#34;, &#34;config&#34;. |






<a name="metaxisdata-v1-UpdateQualitySuggestionRequest"></a>

### UpdateQualitySuggestionRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualitySuggestions/{quality_suggestion} |
| decision | [QualitySuggestionStatus](#metaxisdata-v1-QualitySuggestionStatus) |  | The decision: ACCEPTED or REJECTED. A suggestion starts PENDING and a decision is final. |
| decision_note | [string](#string) |  | Why it was decided, shown in the review history. |






<a name="metaxisdata-v1-UpdateQualityTargetScheduleRequest"></a>

### UpdateQualityTargetScheduleRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| target_guid | [string](#string) |  | The target&#39;s metadata GUID. Required. |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  | The target&#39;s object type. Optional when rules already exist, because their own target carries it. |
| schedule_interval | [google.protobuf.Duration](#google-protobuf-Duration) |  | How often the target&#39;s enabled checks run. Exactly one of schedule_interval and cron is set: a fixed interval between 15 minutes and 7 days, or a cron expression. |
| cron | [string](#string) |  | A standard five-field cron expression (&#34;minute hour day-of-month month day-of-week&#34;) evaluated in timezone, for example &#34;0 2 * * *&#34; for every day at 02:00. The gap between two of its occurrences must be at least 15 minutes; there is no upper bound. |
| timezone | [string](#string) |  | The IANA time zone the cron expression is evaluated in, for example &#34;Asia/Shanghai&#34;. Empty resolves to the workspace&#39;s check time zone, and the resolved zone is what the target stores and what reads return. |





 


<a name="metaxisdata-v1-ColumnLabelAction"></a>

### ColumnLabelAction
ColumnLabelAction is what UpdateColumnLabel does with one column&#39;s label.

| Name | Number | Description |
| ---- | ------ | ----------- |
| COLUMN_LABEL_ACTION_UNSPECIFIED | 0 |  |
| COLUMN_LABEL_ACTION_ACCEPT | 1 | Store the given semantic label as a manually accepted one. |
| COLUMN_LABEL_ACTION_CLEAR | 2 | Remove the column&#39;s label. |



<a name="metaxisdata-v1-QualityAgentActivityState"></a>

### QualityAgentActivityState
QualityAgentActivityState is what an agent&#39;s lead conversation is doing at this
instant. IDLE through REVIEWING are the stored phases; STALE is derived by the
server from the heartbeat and is never stored.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_ACTIVITY_STATE_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_ACTIVITY_STATE_IDLE | 1 | No wake is in flight. |
| QUALITY_AGENT_ACTIVITY_STATE_STARTING | 2 | A wake is claimed and has not reached its first boundary. |
| QUALITY_AGENT_ACTIVITY_STATE_THINKING | 3 | Waiting on the model. |
| QUALITY_AGENT_ACTIVITY_STATE_ACTING | 4 | Executing the model&#39;s tool calls. |
| QUALITY_AGENT_ACTIVITY_STATE_REVIEWING | 5 | A deterministic pass: the daily review or the no-model survey. |
| QUALITY_AGENT_ACTIVITY_STATE_STALE | 6 | Leased but without a heartbeat for over two minutes. Derived, never stored. |



<a name="metaxisdata-v1-QualityAgentAdoptionMode"></a>

### QualityAgentAdoptionMode
QualityAgentAdoptionMode says what happens to a low-risk suggestion an agent
auto-adopts. PAUSED creates the check disabled for the owner to enable; ACTIVE
creates it enabled. Both require the adopt capability.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_ADOPTION_MODE_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_ADOPTION_MODE_OFF | 1 |  |
| QUALITY_AGENT_ADOPTION_MODE_PAUSED | 2 |  |
| QUALITY_AGENT_ADOPTION_MODE_ACTIVE | 3 |  |



<a name="metaxisdata-v1-QualityAgentAskKind"></a>

### QualityAgentAskKind
QualityAgentAskKind is what the lead is telling the owner.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_ASK_KIND_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_ASK_KIND_QUESTION | 1 |  |
| QUALITY_AGENT_ASK_KIND_ANOMALY | 2 |  |
| QUALITY_AGENT_ASK_KIND_APPROVAL | 3 |  |



<a name="metaxisdata-v1-QualityAgentAskStatus"></a>

### QualityAgentAskStatus
QualityAgentAskStatus is the ask&#39;s lifecycle.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_ASK_STATUS_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_ASK_STATUS_OPEN | 1 |  |
| QUALITY_AGENT_ASK_STATUS_ANSWERED | 2 |  |
| QUALITY_AGENT_ASK_STATUS_RESOLVED | 3 |  |
| QUALITY_AGENT_ASK_STATUS_DISMISSED | 4 |  |
| QUALITY_AGENT_ASK_STATUS_CANCELLED | 5 | The lead withdrew the question; the requests behind it returned to the lead. |



<a name="metaxisdata-v1-QualityAgentCaseActionKind"></a>

### QualityAgentCaseActionKind
QualityAgentCaseActionKind is the write one ledger row records. A proposal writes no check; it is
listed because &#34;what did the agent decide&#34; is part of the record.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_CASE_ACTION_KIND_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_CASE_ACTION_KIND_REVISE | 1 |  |
| QUALITY_AGENT_CASE_ACTION_KIND_CONTROL | 2 |  |
| QUALITY_AGENT_CASE_ACTION_KIND_RUN | 3 |  |
| QUALITY_AGENT_CASE_ACTION_KIND_PROPOSE | 4 |  |



<a name="metaxisdata-v1-QualityAgentCaseState"></a>

### QualityAgentCaseState
QualityAgentCaseState is where one work item stands. The last three are terminal and release
the case&#39;s subject, so a later occurrence opens a new case instead of staying invisible.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_CASE_STATE_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_CASE_STATE_OPEN | 1 |  |
| QUALITY_AGENT_CASE_STATE_DIAGNOSED | 2 |  |
| QUALITY_AGENT_CASE_STATE_ACTED | 3 |  |
| QUALITY_AGENT_CASE_STATE_AWAITING_VERIFICATION | 4 |  |
| QUALITY_AGENT_CASE_STATE_RESOLVED | 5 |  |
| QUALITY_AGENT_CASE_STATE_FROZEN | 6 |  |
| QUALITY_AGENT_CASE_STATE_ESCALATED | 7 |  |



<a name="metaxisdata-v1-QualityAgentMessageAudience"></a>

### QualityAgentMessageAudience
QualityAgentMessageAudience says who may read a message.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_MESSAGE_AUDIENCE_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER | 1 |  |
| QUALITY_AGENT_MESSAGE_AUDIENCE_INTERNAL | 2 |  |
| QUALITY_AGENT_MESSAGE_AUDIENCE_CONVERSATION | 3 | A product message of a group conversation. |



<a name="metaxisdata-v1-QualityAgentMessageIntent"></a>

### QualityAgentMessageIntent
QualityAgentMessageIntent classifies an agent-to-agent message.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_MESSAGE_INTENT_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_MESSAGE_INTENT_MESSAGE | 1 |  |
| QUALITY_AGENT_MESSAGE_INTENT_REPORT | 2 |  |
| QUALITY_AGENT_MESSAGE_INTENT_QUESTION | 3 |  |
| QUALITY_AGENT_MESSAGE_INTENT_ANSWER | 4 |  |
| QUALITY_AGENT_MESSAGE_INTENT_ASSIGN | 5 |  |
| QUALITY_AGENT_MESSAGE_INTENT_NOTICE | 6 |  |
| QUALITY_AGENT_MESSAGE_INTENT_DISMISS | 7 | The owner is dismissing the ask, not answering it. |



<a name="metaxisdata-v1-QualityAgentMessageOrigin"></a>

### QualityAgentMessageOrigin
QualityAgentMessageOrigin says what produced a user or engine message.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_MESSAGE_ORIGIN_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_MESSAGE_ORIGIN_WAKE | 1 |  |
| QUALITY_AGENT_MESSAGE_ORIGIN_EVENT | 2 |  |
| QUALITY_AGENT_MESSAGE_ORIGIN_ASK | 3 |  |
| QUALITY_AGENT_MESSAGE_ORIGIN_RUNNER | 4 |  |
| QUALITY_AGENT_MESSAGE_ORIGIN_MODEL | 5 |  |
| QUALITY_AGENT_MESSAGE_ORIGIN_COMPACTION | 6 |  |
| QUALITY_AGENT_MESSAGE_ORIGIN_AGENT | 7 | Added for value parity with the store enum: agent relay, runner notice and external channel input. |
| QUALITY_AGENT_MESSAGE_ORIGIN_NOTICE | 8 |  |
| QUALITY_AGENT_MESSAGE_ORIGIN_CHANNEL | 9 |  |



<a name="metaxisdata-v1-QualityAgentMessageRole"></a>

### QualityAgentMessageRole
QualityAgentMessageRole is one entry in a session&#39;s conversation.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_MESSAGE_ROLE_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_MESSAGE_ROLE_SYSTEM | 1 |  |
| QUALITY_AGENT_MESSAGE_ROLE_USER | 2 |  |
| QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT | 3 |  |
| QUALITY_AGENT_MESSAGE_ROLE_TOOL | 4 |  |
| QUALITY_AGENT_MESSAGE_ROLE_ENGINE | 5 | Runner/UI bookkeeping; never sent back to the model. |
| QUALITY_AGENT_MESSAGE_ROLE_COMPACTION | 6 | A compaction checkpoint that replaces the covered messages in model context. |



<a name="metaxisdata-v1-QualityAgentReportFrequency"></a>

### QualityAgentReportFrequency
QualityAgentReportFrequency is how often an agent&#39;s patrol report is generated.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_REPORT_FREQUENCY_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_REPORT_FREQUENCY_OFF | 1 |  |
| QUALITY_AGENT_REPORT_FREQUENCY_DAILY | 2 |  |
| QUALITY_AGENT_REPORT_FREQUENCY_WEEKLY | 3 |  |



<a name="metaxisdata-v1-QualityAgentReportPeriod"></a>

### QualityAgentReportPeriod
QualityAgentReportPeriod is the report&#39;s period shape.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_REPORT_PERIOD_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_REPORT_PERIOD_DAILY | 1 |  |
| QUALITY_AGENT_REPORT_PERIOD_WEEKLY | 2 |  |



<a name="metaxisdata-v1-QualityAgentRequestKind"></a>

### QualityAgentRequestKind
QualityAgentRequestKind is why a subagent needs the lead.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_REQUEST_KIND_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_REQUEST_KIND_DECISION | 1 |  |
| QUALITY_AGENT_REQUEST_KIND_PROPOSAL | 2 |  |
| QUALITY_AGENT_REQUEST_KIND_BLOCKED | 3 |  |
| QUALITY_AGENT_REQUEST_KIND_FROZEN | 4 |  |
| QUALITY_AGENT_REQUEST_KIND_ANOMALY | 5 |  |
| QUALITY_AGENT_REQUEST_KIND_QUESTION | 6 |  |



<a name="metaxisdata-v1-QualityAgentRequestStatus"></a>

### QualityAgentRequestStatus
QualityAgentRequestStatus is the request&#39;s lifecycle.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_REQUEST_STATUS_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_REQUEST_STATUS_OPEN | 1 |  |
| QUALITY_AGENT_REQUEST_STATUS_FORWARDED | 2 |  |
| QUALITY_AGENT_REQUEST_STATUS_ANSWERED | 3 |  |
| QUALITY_AGENT_REQUEST_STATUS_RESOLVED | 4 |  |
| QUALITY_AGENT_REQUEST_STATUS_DISMISSED | 5 |  |



<a name="metaxisdata-v1-QualityAgentSessionMode"></a>

### QualityAgentSessionMode
QualityAgentSessionMode is what a wake does for the target. MONITOR reviews an
already-covered target; TRIAGE analyses a target that has no quality coverage and
proposes a plan and checks for a person to approve.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_SESSION_MODE_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_SESSION_MODE_MONITOR | 1 |  |
| QUALITY_AGENT_SESSION_MODE_TRIAGE | 2 |  |



<a name="metaxisdata-v1-QualityAgentSessionRole"></a>

### QualityAgentSessionRole
QualityAgentSessionRole is the session&#39;s place in the agent tree. LEAD is the
owner-facing coordinator; SUBAGENT owns exactly one target.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_SESSION_ROLE_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_SESSION_ROLE_LEAD | 1 |  |
| QUALITY_AGENT_SESSION_ROLE_SUBAGENT | 2 |  |
| QUALITY_AGENT_SESSION_ROLE_COLLAB | 3 | The group collaboration lane&#39;s single conversation per agent. |



<a name="metaxisdata-v1-QualityAgentSessionState"></a>

### QualityAgentSessionState
QualityAgentSessionState is the durable lifecycle of one target&#39;s agent session.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_SESSION_STATE_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_SESSION_STATE_ENABLED | 1 |  |
| QUALITY_AGENT_SESSION_STATE_BLOCKED | 3 |  |
| QUALITY_AGENT_SESSION_STATE_ARCHIVED | 4 |  |



<a name="metaxisdata-v1-QualityAgentState"></a>

### QualityAgentState
QualityAgentState is the runtime lifecycle of one quality agent.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_STATE_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_STATE_DRAFT | 1 |  |
| QUALITY_AGENT_STATE_ACTIVE | 2 |  |
| QUALITY_AGENT_STATE_PAUSED | 3 |  |
| QUALITY_AGENT_STATE_DISABLED | 4 |  |



<a name="metaxisdata-v1-QualityAggregateFunction"></a>

### QualityAggregateFunction
QualityAggregateFunction is the aggregate an aggregate or reconciliation rule
computes. COUNT is only meaningful for a cross-table reconciliation, and
PERCENTILE only for an aggregate rule.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGGREGATE_FUNCTION_UNSPECIFIED | 0 |  |
| QUALITY_AGGREGATE_FUNCTION_COUNT | 1 |  |
| QUALITY_AGGREGATE_FUNCTION_SUM | 2 |  |
| QUALITY_AGGREGATE_FUNCTION_AVG | 3 |  |
| QUALITY_AGGREGATE_FUNCTION_MIN | 4 |  |
| QUALITY_AGGREGATE_FUNCTION_MAX | 5 |  |
| QUALITY_AGGREGATE_FUNCTION_STDDEV | 6 |  |
| QUALITY_AGGREGATE_FUNCTION_PERCENTILE | 7 |  |



<a name="metaxisdata-v1-QualityAssetCriticality"></a>

### QualityAssetCriticality
QualityAssetCriticality ranks a target for the plan&#39;s criticality and the
adoption guardrail. Derived
criticality is a display/policy input, never written back to the contract.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_ASSET_CRITICALITY_UNSPECIFIED | 0 |  |
| QUALITY_ASSET_CRITICALITY_EXPERIMENTAL | 1 |  |
| QUALITY_ASSET_CRITICALITY_IMPORTANT | 2 |  |
| QUALITY_ASSET_CRITICALITY_CRITICAL | 3 |  |



<a name="metaxisdata-v1-QualityBaselineDirection"></a>

### QualityBaselineDirection
QualityBaselineDirection is which side of the learned center a baseline bounds.
A check type that can only get worse in one direction ignores this field.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_BASELINE_DIRECTION_UNSPECIFIED | 0 |  |
| QUALITY_BASELINE_DIRECTION_UPPER | 1 |  |
| QUALITY_BASELINE_DIRECTION_LOWER | 2 |  |
| QUALITY_BASELINE_DIRECTION_BOTH | 3 |  |



<a name="metaxisdata-v1-QualityComparison"></a>

### QualityComparison
QualityComparison is how the observed value is compared with a threshold.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_COMPARISON_UNSPECIFIED | 0 |  |
| QUALITY_COMPARISON_GREATER_THAN | 1 | The rule fails when the observed value is greater than the threshold: counts of invalid rows, ratios, and freshness lag. |
| QUALITY_COMPARISON_LESS_THAN | 2 | The rule fails when the observed value is less than the threshold. |
| QUALITY_COMPARISON_OUTSIDE_RANGE | 3 | The rule fails when the observed value falls outside [lower, upper]: row count bounds. |
| QUALITY_COMPARISON_INSIDE_RANGE | 4 | The rule fails when the observed value falls inside [lower, upper]: an accepted range expressed as a pass band. |



<a name="metaxisdata-v1-QualityComparisonOperator"></a>

### QualityComparisonOperator
QualityComparisonOperator is the SQL comparison a cross-column rule applies
between two columns of the same row.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_COMPARISON_OPERATOR_UNSPECIFIED | 0 |  |
| QUALITY_COMPARISON_OPERATOR_EQ | 1 |  |
| QUALITY_COMPARISON_OPERATOR_NE | 2 |  |
| QUALITY_COMPARISON_OPERATOR_LT | 3 |  |
| QUALITY_COMPARISON_OPERATOR_LTE | 4 |  |
| QUALITY_COMPARISON_OPERATOR_GT | 5 |  |
| QUALITY_COMPARISON_OPERATOR_GTE | 6 |  |



<a name="metaxisdata-v1-QualityContractChangeKind"></a>

### QualityContractChangeKind
QualityContractChangeKind says which sections of a version changed against its
predecessor.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_CONTRACT_CHANGE_KIND_UNSPECIFIED | 0 |  |
| QUALITY_CONTRACT_CHANGE_KIND_INTENT | 1 |  |
| QUALITY_CONTRACT_CHANGE_KIND_PLAN | 2 |  |
| QUALITY_CONTRACT_CHANGE_KIND_CHECKS | 3 |  |
| QUALITY_CONTRACT_CHANGE_KIND_BOTH | 4 | More than one section changed. |



<a name="metaxisdata-v1-QualityContractIntentSource"></a>

### QualityContractIntentSource
QualityContractIntentSource records who wrote the intent.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_CONTRACT_INTENT_SOURCE_UNSPECIFIED | 0 |  |
| QUALITY_CONTRACT_INTENT_SOURCE_HUMAN | 1 |  |
| QUALITY_CONTRACT_INTENT_SOURCE_AGENT_DRAFT | 2 |  |
| QUALITY_CONTRACT_INTENT_SOURCE_IMPORTED | 3 |  |



<a name="metaxisdata-v1-QualityCoverageProperty"></a>

### QualityCoverageProperty
QualityCoverageProperty is one kind of monitoring an intent promise or a plan
declaration can require.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_COVERAGE_PROPERTY_UNSPECIFIED | 0 |  |
| QUALITY_COVERAGE_PROPERTY_VOLUME | 1 |  |
| QUALITY_COVERAGE_PROPERTY_FRESHNESS | 2 |  |
| QUALITY_COVERAGE_PROPERTY_UNIQUENESS | 3 |  |
| QUALITY_COVERAGE_PROPERTY_SCHEMA_STABILITY | 4 |  |
| QUALITY_COVERAGE_PROPERTY_NULL_RATE | 5 |  |
| QUALITY_COVERAGE_PROPERTY_ACCEPTED_VALUES | 6 |  |
| QUALITY_COVERAGE_PROPERTY_FORMAT | 7 |  |
| QUALITY_COVERAGE_PROPERTY_RANGE | 8 |  |



<a name="metaxisdata-v1-QualityCoverageSource"></a>

### QualityCoverageSource
QualityCoverageSource says where a requirement came from: the criticality
template or an explicit intent statement.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_COVERAGE_SOURCE_UNSPECIFIED | 0 |  |
| QUALITY_COVERAGE_SOURCE_TEMPLATE | 1 |  |
| QUALITY_COVERAGE_SOURCE_INTENT | 2 |  |



<a name="metaxisdata-v1-QualityDimension"></a>

### QualityDimension
QualityDimension is the data quality dimension a rule measures. It is display
metadata and is used for grouping.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_DIMENSION_UNSPECIFIED | 0 |  |
| QUALITY_DIMENSION_COMPLETENESS | 1 |  |
| QUALITY_DIMENSION_VALIDITY | 2 |  |
| QUALITY_DIMENSION_UNIQUENESS | 3 |  |
| QUALITY_DIMENSION_CONSISTENCY | 4 |  |
| QUALITY_DIMENSION_TIMELINESS | 5 |  |
| QUALITY_DIMENSION_ACCURACY | 6 |  |



<a name="metaxisdata-v1-QualityEmptyBehavior"></a>

### QualityEmptyBehavior
QualityEmptyBehavior is what a rule does when the query succeeded but produced
nothing to judge: no rows at all, a NULL timestamp, no baseline to compare
with. The default is NOT_EVALUATED so an empty table never looks like a pass.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_EMPTY_BEHAVIOR_UNSPECIFIED | 0 |  |
| QUALITY_EMPTY_BEHAVIOR_NOT_EVALUATED | 1 |  |
| QUALITY_EMPTY_BEHAVIOR_PASS | 2 |  |
| QUALITY_EMPTY_BEHAVIOR_FAIL | 3 |  |



<a name="metaxisdata-v1-QualityExecutionState"></a>

### QualityExecutionState
QualityExecutionState is the lifecycle of one execution. It is separate from
the quality outcome, which is only known once the check finishes.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_EXECUTION_STATE_UNSPECIFIED | 0 |  |
| QUALITY_EXECUTION_STATE_PENDING | 1 | Planned and waiting for the runner. |
| QUALITY_EXECUTION_STATE_RUNNING | 2 | The runner is executing the rule. |
| QUALITY_EXECUTION_STATE_COMPLETED | 3 | The check reached a verdict; outcome holds it. |
| QUALITY_EXECUTION_STATE_ABANDONED | 4 | A restart discarded the execution before it finished. It is not retried. |



<a name="metaxisdata-v1-QualityExecutionTrigger"></a>

### QualityExecutionTrigger
QualityExecutionTrigger is what started one execution.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_EXECUTION_TRIGGER_UNSPECIFIED | 0 |  |
| QUALITY_EXECUTION_TRIGGER_MANUAL | 1 |  |
| QUALITY_EXECUTION_TRIGGER_SCHEDULED | 2 |  |



<a name="metaxisdata-v1-QualityFilterOperator"></a>

### QualityFilterOperator
QualityFilterOperator is one comparison in a rule&#39;s AND filter.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_FILTER_OPERATOR_UNSPECIFIED | 0 |  |
| QUALITY_FILTER_OPERATOR_EQ | 1 |  |
| QUALITY_FILTER_OPERATOR_NE | 2 |  |
| QUALITY_FILTER_OPERATOR_LT | 3 |  |
| QUALITY_FILTER_OPERATOR_LTE | 4 |  |
| QUALITY_FILTER_OPERATOR_GT | 5 |  |
| QUALITY_FILTER_OPERATOR_GTE | 6 |  |
| QUALITY_FILTER_OPERATOR_IN | 7 |  |
| QUALITY_FILTER_OPERATOR_NOT_IN | 8 |  |
| QUALITY_FILTER_OPERATOR_IS_NULL | 9 |  |
| QUALITY_FILTER_OPERATOR_IS_NOT_NULL | 10 |  |



<a name="metaxisdata-v1-QualityFrequencyTier"></a>

### QualityFrequencyTier
QualityFrequencyTier is how often one check needs to run inside its target&#39;s
schedule. The target&#39;s own cadence is the floor: a check never runs more often
than its target, and a tier denser than the target is a no-op. The tier bounds
scheduled runs only; a manual run always runs the check.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_FREQUENCY_TIER_UNSPECIFIED | 0 | Follow the target: the check runs in every target cycle. |
| QUALITY_FREQUENCY_TIER_HOURLY | 1 | At most once an hour. |
| QUALITY_FREQUENCY_TIER_DAILY | 2 | At most once a day. |
| QUALITY_FREQUENCY_TIER_WEEKLY | 3 | At most once a week. |



<a name="metaxisdata-v1-QualityGateOutcome"></a>

### QualityGateOutcome
QualityGateOutcome is what one blocking check contributed to the verdict.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_GATE_OUTCOME_UNSPECIFIED | 0 |  |
| QUALITY_GATE_OUTCOME_PASS | 1 |  |
| QUALITY_GATE_OUTCOME_FAIL | 2 |  |
| QUALITY_GATE_OUTCOME_UNDECIDED | 3 |  |



<a name="metaxisdata-v1-QualityGateVerdict"></a>

### QualityGateVerdict
QualityGateVerdict is the gate&#39;s answer. UNDECIDED exists because &#34;nothing
decided&#34; is not the same answer as &#34;it passed&#34;: one is a missing signal, the
other is a signal.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_GATE_VERDICT_UNSPECIFIED | 0 |  |
| QUALITY_GATE_VERDICT_PASSED | 1 | Every blocking check produced a current result and none of them failed. |
| QUALITY_GATE_VERDICT_BLOCKED | 2 | At least one blocking check&#39;s newest result is FAIL. |
| QUALITY_GATE_VERDICT_UNDECIDED | 3 | Nothing failed, but at least one blocking check could not decide: it has no completed result, it is paused, its result is older than max_age_seconds, or its result judged an older revision of the rule. A target with no blocking check at all is UNDECIDED too — an ungated target has not passed, it has never been asked. |



<a name="metaxisdata-v1-QualityIssueStatus"></a>

### QualityIssueStatus
QualityIssueStatus is the lifecycle of a persistent problem behind a rule&#39;s
failures. RESOLVED is terminal: the next failing run opens a new issue rather
than reopening one.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_ISSUE_STATUS_UNSPECIFIED | 0 |  |
| QUALITY_ISSUE_STATUS_OPEN | 1 |  |
| QUALITY_ISSUE_STATUS_ACKNOWLEDGED | 2 |  |
| QUALITY_ISSUE_STATUS_RESOLVED | 3 |  |



<a name="metaxisdata-v1-QualityLabelSource"></a>

### QualityLabelSource
QualityLabelSource is who asserted a column&#39;s semantic label.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_LABEL_SOURCE_UNSPECIFIED | 0 |  |
| QUALITY_LABEL_SOURCE_MANUAL | 1 |  |
| QUALITY_LABEL_SOURCE_LLM | 2 |  |



<a name="metaxisdata-v1-QualityLabelStatus"></a>

### QualityLabelStatus
QualityLabelStatus is whether a semantic label is in effect.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_LABEL_STATUS_UNSPECIFIED | 0 |  |
| QUALITY_LABEL_STATUS_SUGGESTED | 1 |  |
| QUALITY_LABEL_STATUS_ACCEPTED | 2 |  |
| QUALITY_LABEL_STATUS_REJECTED | 3 |  |



<a name="metaxisdata-v1-QualityObservedKind"></a>

### QualityObservedKind
QualityObservedKind is the unit of the observed value a result records.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_OBSERVED_KIND_UNSPECIFIED | 0 |  |
| QUALITY_OBSERVED_KIND_COUNT | 1 |  |
| QUALITY_OBSERVED_KIND_RATIO | 2 |  |
| QUALITY_OBSERVED_KIND_SECONDS | 3 |  |
| QUALITY_OBSERVED_KIND_TIMESTAMP | 4 |  |
| QUALITY_OBSERVED_KIND_NUMBER | 5 |  |



<a name="metaxisdata-v1-QualityPlanChange-Kind"></a>

### QualityPlanChange.Kind


| Name | Number | Description |
| ---- | ------ | ----------- |
| KIND_UNSPECIFIED | 0 |  |
| KIND_ADDED | 1 |  |
| KIND_REMOVED | 2 |  |
| KIND_MODIFIED | 3 |  |



<a name="metaxisdata-v1-QualityPlanState"></a>

### QualityPlanState
QualityPlanState says whether a target has a plan at all. A target with rules
but no contract row is UNPLANNED: its checks are real, but nothing records
what it promised.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_PLAN_STATE_UNSPECIFIED | 0 |  |
| QUALITY_PLAN_STATE_PLANNED | 1 |  |
| QUALITY_PLAN_STATE_UNPLANNED | 2 |  |



<a name="metaxisdata-v1-QualityReferenceKind"></a>

### QualityReferenceKind
QualityReferenceKind is what a public citation number points at. Its values are
the kind column of the quality_numbered_entity view, so the conversion is a
cast rather than a second mapping to keep in sync.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_REFERENCE_KIND_UNSPECIFIED | 0 |  |
| QUALITY_REFERENCE_KIND_ISSUE | 1 |  |
| QUALITY_REFERENCE_KIND_EXECUTION | 2 |  |
| QUALITY_REFERENCE_KIND_SUGGESTION | 3 |  |
| QUALITY_REFERENCE_KIND_RULE | 4 |  |



<a name="metaxisdata-v1-QualityResolutionReason"></a>

### QualityResolutionReason
QualityResolutionReason is why an issue was closed.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_RESOLUTION_REASON_UNSPECIFIED | 0 |  |
| QUALITY_RESOLUTION_REASON_FIXED | 1 |  |
| QUALITY_RESOLUTION_REASON_EXPECTED | 2 |  |
| QUALITY_RESOLUTION_REASON_NO_ACTION_NEEDED | 3 |  |
| QUALITY_RESOLUTION_REASON_DUPLICATE | 4 |  |
| QUALITY_RESOLUTION_REASON_AUTO_RECOVERED | 5 |  |



<a name="metaxisdata-v1-QualityRuleEnforcement"></a>

### QualityRuleEnforcement
QualityRuleEnforcement is what a failing result is allowed to do. It is
orthogonal to QualitySeverity: severity decides how loudly the failure is
announced, enforcement decides whether it can stop anything.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_RULE_ENFORCEMENT_UNSPECIFIED | 0 | Reads as WARN_ONLY. |
| QUALITY_RULE_ENFORCEMENT_WARN_ONLY | 1 |  |
| QUALITY_RULE_ENFORCEMENT_BLOCK | 2 |  |



<a name="metaxisdata-v1-QualityRuleState"></a>

### QualityRuleState
QualityRuleState is whether a rule is scheduled. ARCHIVED is the soft-delete
state: the rule, its revisions and results stay readable.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_RULE_STATE_UNSPECIFIED | 0 |  |
| QUALITY_RULE_STATE_ENABLED | 1 |  |
| QUALITY_RULE_STATE_PAUSED | 2 |  |
| QUALITY_RULE_STATE_ARCHIVED | 3 |  |



<a name="metaxisdata-v1-QualityRuleType"></a>

### QualityRuleType
QualityRuleType is the observation a rule makes. The value is immutable for a
rule: changing the type is a different rule and a new revision.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_RULE_TYPE_UNSPECIFIED | 0 |  |
| QUALITY_RULE_TYPE_ROW_COUNT | 1 |  |
| QUALITY_RULE_TYPE_ROW_COUNT_CHANGE | 2 |  |
| QUALITY_RULE_TYPE_NULL_PERCENT | 3 |  |
| QUALITY_RULE_TYPE_UNIQUE | 4 |  |
| QUALITY_RULE_TYPE_UNIQUE_COMBINATION | 5 |  |
| QUALITY_RULE_TYPE_ACCEPTED_VALUES | 6 |  |
| QUALITY_RULE_TYPE_RANGE | 7 |  |
| QUALITY_RULE_TYPE_REGEX | 8 |  |
| QUALITY_RULE_TYPE_STRING_LENGTH | 9 |  |
| QUALITY_RULE_TYPE_REFERENTIAL_INTEGRITY | 10 |  |
| QUALITY_RULE_TYPE_CROSS_COLUMN | 11 |  |
| QUALITY_RULE_TYPE_FRESHNESS | 12 |  |
| QUALITY_RULE_TYPE_CUSTOM_SQL | 13 |  |
| QUALITY_RULE_TYPE_CEL_EXPRESSION | 14 | v1.1. The value is reserved so that the v1 and store enum definitions stay value-compatible; this API never accepts it yet. |
| QUALITY_RULE_TYPE_SCHEMA_DRIFT | 15 | v1.1: compares the live column list with a snapshot taken when the rule was saved. It reads metadata only and never queries the target database. |
| QUALITY_RULE_TYPE_GROUP_CHECK | 16 | v1.1: groups rows and bounds each group&#39;s row count. |
| QUALITY_RULE_TYPE_AGGREGATE | 17 | v1.1: aggregates one column and bounds the value. |
| QUALITY_RULE_TYPE_CROSS_TABLE | 18 | v1.1: reconciles one aggregate of this table with one of another table in the same instance and database. |
| QUALITY_RULE_TYPE_STANDARD_CODE | 19 | v1.2: validates a column against a national or industry standard code. The rule reads a bounded sample of the column and checks the values in process. |
| QUALITY_RULE_TYPE_SEGMENT_CHECK | 20 | v1.2: tracks the distinct segments of one or more columns and fails when a segment the previous executions observed is missing from the current one. |



<a name="metaxisdata-v1-QualitySemanticType"></a>

### QualitySemanticType
QualitySemanticType is the closed vocabulary a column may be labeled with. It
is the input to the deterministic semantic-type-to-rule mapping, so a model may
only choose from these values.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_SEMANTIC_TYPE_UNSPECIFIED | 0 |  |
| QUALITY_SEMANTIC_TYPE_EMAIL | 1 |  |
| QUALITY_SEMANTIC_TYPE_PHONE | 2 |  |
| QUALITY_SEMANTIC_TYPE_URL | 3 |  |
| QUALITY_SEMANTIC_TYPE_UUID | 4 |  |
| QUALITY_SEMANTIC_TYPE_IP | 5 |  |
| QUALITY_SEMANTIC_TYPE_COUNTRY_CODE | 6 |  |
| QUALITY_SEMANTIC_TYPE_CURRENCY | 7 |  |
| QUALITY_SEMANTIC_TYPE_AMOUNT | 8 |  |
| QUALITY_SEMANTIC_TYPE_QUANTITY | 9 |  |
| QUALITY_SEMANTIC_TYPE_PERCENTAGE | 10 |  |
| QUALITY_SEMANTIC_TYPE_ID | 11 |  |
| QUALITY_SEMANTIC_TYPE_BUSINESS_KEY | 12 |  |
| QUALITY_SEMANTIC_TYPE_TIMESTAMP | 13 |  |
| QUALITY_SEMANTIC_TYPE_DATE | 14 |  |
| QUALITY_SEMANTIC_TYPE_ENUM | 15 |  |
| QUALITY_SEMANTIC_TYPE_FREE_TEXT | 16 |  |
| QUALITY_SEMANTIC_TYPE_UNKNOWN | 17 |  |
| QUALITY_SEMANTIC_TYPE_UNIFIED_SOCIAL_CREDIT_CODE | 18 |  |
| QUALITY_SEMANTIC_TYPE_ORGANIZATION_CODE | 19 |  |
| QUALITY_SEMANTIC_TYPE_RESIDENT_ID_CARD | 20 |  |
| QUALITY_SEMANTIC_TYPE_ADMINISTRATIVE_DIVISION | 21 |  |
| QUALITY_SEMANTIC_TYPE_INDUSTRY_CLASSIFICATION | 22 |  |



<a name="metaxisdata-v1-QualitySeverity"></a>

### QualitySeverity
QualitySeverity is how much an issue on this rule matters.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_SEVERITY_UNSPECIFIED | 0 |  |
| QUALITY_SEVERITY_WARNING | 1 |  |
| QUALITY_SEVERITY_ERROR | 2 |  |
| QUALITY_SEVERITY_CRITICAL | 3 |  |



<a name="metaxisdata-v1-QualityStandardCode"></a>

### QualityStandardCode
QualityStandardCode is the standard a standard-code rule validates against.
Each value fixes the value shape, the check digit (where the standard defines
one) and whether membership in a built-in code table applies.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_STANDARD_CODE_UNSPECIFIED | 0 |  |
| QUALITY_STANDARD_CODE_UNIFIED_SOCIAL_CREDIT_CODE | 1 | GB 32100-2015: 18 characters, MOD 31 check digit. |
| QUALITY_STANDARD_CODE_ORGANIZATION_CODE | 2 | GB/T 11714-1997: 8 characters plus a MOD 11 check digit; one hyphen before the check digit is accepted. |
| QUALITY_STANDARD_CODE_RESIDENT_ID_CARD | 3 | GB 11643-1999: 18 digits, MOD 11 check digit, a real birth date and a valid administrative-division prefix. |
| QUALITY_STANDARD_CODE_ADMINISTRATIVE_DIVISION | 4 | GB/T 2260: a 6-digit code that exists in the built-in division table. |
| QUALITY_STANDARD_CODE_INDUSTRY_CLASSIFICATION | 5 | GB/T 4754-2017: a section letter plus 2 to 4 digits that exists in the built-in classification table. |
| QUALITY_STANDARD_CODE_CUSTOM_CODE_TABLE | 6 | A workspace-defined code table: the value must exist in the referenced quality code table. Use it for standard code sets that are not bundled with the server (for example an industry or municipal code set). |



<a name="metaxisdata-v1-QualityStatus"></a>

### QualityStatus
QualityStatus is the outcome of one rule execution. ERROR is not FAIL: ERROR
means the check could not be evaluated at all, FAIL means the data failed it.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_STATUS_UNSPECIFIED | 0 |  |
| QUALITY_STATUS_PASS | 1 |  |
| QUALITY_STATUS_WARN | 2 |  |
| QUALITY_STATUS_FAIL | 3 |  |
| QUALITY_STATUS_ERROR | 4 |  |
| QUALITY_STATUS_SKIPPED | 5 |  |
| QUALITY_STATUS_NOT_EVALUATED | 6 |  |



<a name="metaxisdata-v1-QualitySuggestionKind"></a>

### QualitySuggestionKind
QualitySuggestionKind is what a suggestion proposes.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_SUGGESTION_KIND_UNSPECIFIED | 0 |  |
| QUALITY_SUGGESTION_KIND_RULE_DRAFT | 1 |  |
| QUALITY_SUGGESTION_KIND_LABEL | 2 |  |



<a name="metaxisdata-v1-QualitySuggestionSource"></a>

### QualitySuggestionSource
QualitySuggestionSource is what produced a suggestion.

PROFILE is the model-assisted label pass, which reads profiles and asks the
model for semantic types; RECOMMENDATION is the deterministic pass that derives
checks and thresholds from the profile alone. They are separate values because a
generation pass may only refresh a pending proposal it produced itself (unless
it is forced), and because the review queue shows the source to the reviewer.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_SUGGESTION_SOURCE_UNSPECIFIED | 0 |  |
| QUALITY_SUGGESTION_SOURCE_NATURAL_LANGUAGE | 1 |  |
| QUALITY_SUGGESTION_SOURCE_PROFILE | 2 |  |
| QUALITY_SUGGESTION_SOURCE_RECOMMENDATION | 3 |  |



<a name="metaxisdata-v1-QualitySuggestionStatus"></a>

### QualitySuggestionStatus
QualitySuggestionStatus is where a suggestion is in the review queue.

PENDING is the one live state. ACCEPTED and REJECTED are human decisions and
final. SUPERSEDED means the server closed the proposal because its fact already
exists (the column now has a label, or a rule with the same identity exists) or
the target changed; it was never decided, and the same proposal may be queued
again later. WITHDRAWN means the agent that proposed it took it back before a
person decided; it is not a reviewer&#39;s decision either, and the same proposal
may be queued again later.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_SUGGESTION_STATUS_UNSPECIFIED | 0 |  |
| QUALITY_SUGGESTION_STATUS_PENDING | 1 |  |
| QUALITY_SUGGESTION_STATUS_ACCEPTED | 2 |  |
| QUALITY_SUGGESTION_STATUS_REJECTED | 3 |  |
| QUALITY_SUGGESTION_STATUS_SUPERSEDED | 4 |  |
| QUALITY_SUGGESTION_STATUS_WITHDRAWN | 5 |  |



<a name="metaxisdata-v1-QualityTargetOrder"></a>

### QualityTargetOrder
QualityTargetOrder is how the target directory is ordered.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_TARGET_ORDER_UNSPECIFIED | 0 |  |
| QUALITY_TARGET_ORDER_ATTENTION | 1 | Worst latest result first, then open issues, then pending drafts. |
| QUALITY_TARGET_ORDER_NAME | 2 | The target&#39;s object name, ascending. |
| QUALITY_TARGET_ORDER_RULE_COUNT | 3 | Most rules first. |
| QUALITY_TARGET_ORDER_LAST_RUN | 4 | Most recent run first; targets that never ran come last. |



<a name="metaxisdata-v1-QualityThresholdMetric"></a>

### QualityThresholdMetric
QualityThresholdMetric selects what a count-type rule&#39;s threshold is compared
against: the number of failed rows, or failed rows divided by total rows.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_THRESHOLD_METRIC_UNSPECIFIED | 0 |  |
| QUALITY_THRESHOLD_METRIC_COUNT | 1 |  |
| QUALITY_THRESHOLD_METRIC_PERCENT | 2 |  |



<a name="metaxisdata-v1-QualityThresholdMode"></a>

### QualityThresholdMode
QualityThresholdMode is where a check&#39;s bounds come from.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_THRESHOLD_MODE_UNSPECIFIED | 0 |  |
| QUALITY_THRESHOLD_MODE_STATIC | 1 | The bounds the config carries are the bounds the check judges with. This is the default. |
| QUALITY_THRESHOLD_MODE_BASELINE | 2 | The bounds are learned from the check&#39;s own recent observations. The config&#39;s threshold fields are not read in this mode; they are kept so switching back to STATIC restores them. |



<a name="metaxisdata-v1-QualityThresholdSuggestionMethod"></a>

### QualityThresholdSuggestionMethod
QualityThresholdSuggestionMethod names the arithmetic behind a suggestion, so
the editor can say how the number was reached.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_THRESHOLD_SUGGESTION_METHOD_UNSPECIFIED | 0 |  |
| QUALITY_THRESHOLD_SUGGESTION_METHOD_P95_P99 | 1 | A single upper bound: warn = p95 and fail = p99 of the judged values. |
| QUALITY_THRESHOLD_SUGGESTION_METHOD_OBSERVED_RANGE | 2 | Two-sided row-count bounds: the observed range widened by a margin, with the warn bounds at the observed extremes. |



<a name="metaxisdata-v1-QualityTrendNotice"></a>

### QualityTrendNotice
QualityTrendNotice explains why a trend has no threshold band or no suggestion.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_TREND_NOTICE_UNSPECIFIED | 0 |  |
| QUALITY_TREND_NOTICE_NO_JUDGED_EXECUTION | 1 | The check has no judged execution in the window. |
| QUALITY_TREND_NOTICE_EDITED_SINCE_LAST_RUN | 2 | The check was edited after its newest judged execution, so its current thresholds never judged any of the drawn points. |
| QUALITY_TREND_NOTICE_UNIT_NOT_COMPARABLE | 3 | The plotted value is not the quantity the thresholds bound: a row count against percent-change bounds. |
| QUALITY_TREND_NOTICE_UNSUPPORTED_RULE_TYPE | 4 | The rule type has no numeric observation or no threshold shape this read model can suggest. |
| QUALITY_TREND_NOTICE_INSUFFICIENT_HISTORY | 5 | Fewer judged executions than the suggestion needs (five). |
| QUALITY_TREND_NOTICE_UNSUPPORTED_CONFIG | 6 | The rule type could be suggested, but its current config has no bound to fill in. |



<a name="metaxisdata-v1-QualityTrendUnit"></a>

### QualityTrendUnit
QualityTrendUnit is the unit of a trend&#39;s values and threshold bounds.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_TREND_UNIT_UNSPECIFIED | 0 |  |
| QUALITY_TREND_UNIT_COUNT | 1 | A number of rows: failed rows, a row count, a group count. |
| QUALITY_TREND_UNIT_PERCENT | 2 | Already a percentage in 0-100, never a 0-1 ratio: a PERCENT threshold metric&#39;s failed rows over total rows, or a null percentage. |
| QUALITY_TREND_UNIT_SECONDS | 3 | A lag in seconds. |
| QUALITY_TREND_UNIT_NUMBER | 4 | An aggregate value or a table-to-table difference. |


 

 


<a name="metaxisdata-v1-DataQualityService"></a>

### DataQualityService
DataQualityService manages the checks that watch the data itself: rules and
their executions.

A rule observes one target — a table, or one column of it — with a typed
check (row count, null percent, uniqueness, accepted values, ...). Scheduling
belongs to the target: every enabled check on a target runs together when the
target&#39;s schedule comes due, and a check can also run on demand. An execution
is one rule checked once: it is planned asynchronously, executed by the
runner, and polled until it reaches a state or an outcome. Batching rules for
scheduling is an internal concern and is not exposed as a resource.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| ListQualityRules | [ListQualityRulesRequest](#metaxisdata-v1-ListQualityRulesRequest) | [ListQualityRulesResponse](#metaxisdata-v1-ListQualityRulesResponse) | List rules, newest first. |
| GetQualityRule | [GetQualityRuleRequest](#metaxisdata-v1-GetQualityRuleRequest) | [QualityRule](#metaxisdata-v1-QualityRule) | Read one rule, including its current revision and a summary of its most recent result. |
| CreateQualityRule | [CreateQualityRuleRequest](#metaxisdata-v1-CreateQualityRuleRequest) | [QualityRule](#metaxisdata-v1-QualityRule) | Create a rule. The rule is validated and compiled before it is stored; a rejected rule is never persisted. |
| BatchCreateQualityRules | [BatchCreateQualityRulesRequest](#metaxisdata-v1-BatchCreateQualityRulesRequest) | [BatchCreateQualityRulesResponse](#metaxisdata-v1-BatchCreateQualityRulesResponse) | Create a batch of rules in one call, optionally from the suggestions they came from. Each item is validated and stored independently: a failure is reported in its own result and does not abort the other items. |
| BatchUpdateQualityRules | [BatchUpdateQualityRulesRequest](#metaxisdata-v1-BatchUpdateQualityRulesRequest) | [BatchUpdateQualityRulesResponse](#metaxisdata-v1-BatchUpdateQualityRulesResponse) | Update a batch of rules in one call. Each item is applied independently: a failure is reported in its own result and does not abort the other items. An item that names a stale revision fails on its own rather than overwriting a concurrent edit. |
| UpdateQualityRule | [UpdateQualityRuleRequest](#metaxisdata-v1-UpdateQualityRuleRequest) | [QualityRule](#metaxisdata-v1-QualityRule) | Update a rule. Every semantic edit appends a revision, so a historical result always stays explainable by the definition that produced it. |
| DeleteQualityRule | [DeleteQualityRuleRequest](#metaxisdata-v1-DeleteQualityRuleRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Delete a rule. The rule, its revisions and results are only archived, never physically removed, so history stays readable. |
| ListQualityRuleTemplates | [ListQualityRuleTemplatesRequest](#metaxisdata-v1-ListQualityRuleTemplatesRequest) | [ListQualityRuleTemplatesResponse](#metaxisdata-v1-ListQualityRuleTemplatesResponse) | List the workspace&#39;s custom rule templates, newest first. Built-in templates are served by the client catalogue and are not part of this resource. |
| GetQualityRuleTemplate | [GetQualityRuleTemplateRequest](#metaxisdata-v1-GetQualityRuleTemplateRequest) | [QualityRuleTemplate](#metaxisdata-v1-QualityRuleTemplate) | Read one custom rule template. |
| CreateQualityRuleTemplate | [CreateQualityRuleTemplateRequest](#metaxisdata-v1-CreateQualityRuleTemplateRequest) | [QualityRuleTemplate](#metaxisdata-v1-QualityRuleTemplate) | Create a custom rule template. A template is a check type and its parameters: target-bound fields (columns, filter) are cleared by the server before it is stored. |
| UpdateQualityRuleTemplate | [UpdateQualityRuleTemplateRequest](#metaxisdata-v1-UpdateQualityRuleTemplateRequest) | [QualityRuleTemplate](#metaxisdata-v1-QualityRuleTemplate) | Update a custom rule template&#39;s title, description, severity, dimension or parameters. The same target-bound fields are cleared. |
| DeleteQualityRuleTemplate | [DeleteQualityRuleTemplateRequest](#metaxisdata-v1-DeleteQualityRuleTemplateRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Delete a custom rule template. Checks already created from it are unaffected. |
| ListQualityCodeTables | [ListQualityCodeTablesRequest](#metaxisdata-v1-ListQualityCodeTablesRequest) | [ListQualityCodeTablesResponse](#metaxisdata-v1-ListQualityCodeTablesResponse) | List the workspace&#39;s code tables. A list response carries each table&#39;s value count but not its values; read one table with GetQualityCodeTable. |
| GetQualityCodeTable | [GetQualityCodeTableRequest](#metaxisdata-v1-GetQualityCodeTableRequest) | [QualityCodeTable](#metaxisdata-v1-QualityCodeTable) | Read one code table including its values. |
| CreateQualityCodeTable | [CreateQualityCodeTableRequest](#metaxisdata-v1-CreateQualityCodeTableRequest) | [QualityCodeTable](#metaxisdata-v1-QualityCodeTable) | Create a workspace code table. Values are sorted, de-duplicated and capped by the server, so an import is idempotent. |
| UpdateQualityCodeTable | [UpdateQualityCodeTableRequest](#metaxisdata-v1-UpdateQualityCodeTableRequest) | [QualityCodeTable](#metaxisdata-v1-QualityCodeTable) | Update a code table&#39;s title, description or values. Replacing the values is the import path. |
| DeleteQualityCodeTable | [DeleteQualityCodeTableRequest](#metaxisdata-v1-DeleteQualityCodeTableRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Delete a code table. A table still referenced by a rule or a template is refused with FailedPrecondition rather than silently breaking those checks. |
| PreviewQualityRule | [PreviewQualityRuleRequest](#metaxisdata-v1-PreviewQualityRuleRequest) | [PreviewQualityRuleResponse](#metaxisdata-v1-PreviewQualityRuleResponse) | Validate and compile a rule without saving it: config validation, filter validation and a `LIMIT 0` probe against the target&#39;s read-only data source. It writes nothing and creates no run. |
| RunQualityRules | [RunQualityRulesRequest](#metaxisdata-v1-RunQualityRulesRequest) | [RunQualityRulesResponse](#metaxisdata-v1-RunQualityRulesResponse) | Execute rules now. One execution is planned per selected rule; the call returns them all as PENDING after queueing them. Clients poll GetQualityExecution for each execution&#39;s state and outcome. |
| ListQualityExecutions | [ListQualityExecutionsRequest](#metaxisdata-v1-ListQualityExecutionsRequest) | [ListQualityExecutionsResponse](#metaxisdata-v1-ListQualityExecutionsResponse) | List executions, newest first. |
| GetQualityExecution | [GetQualityExecutionRequest](#metaxisdata-v1-GetQualityExecutionRequest) | [QualityExecution](#metaxisdata-v1-QualityExecution) | Read one execution: its state, verdict, and the evidence behind it. |
| ResolveQualityReference | [ResolveQualityReferenceRequest](#metaxisdata-v1-ResolveQualityReferenceRequest) | [QualityReference](#metaxisdata-v1-QualityReference) | Resolve one public citation number (&#34;#125&#34;) into the entity it names and the compact facts a hover card shows. It is a read: an unknown number and a number the caller may not read (a draft outside their suggest scope) answer NotFound, so the call cannot be used to probe for entities. |
| GetQualityRuleTrend | [GetQualityRuleTrendRequest](#metaxisdata-v1-GetQualityRuleTrendRequest) | [QualityRuleTrend](#metaxisdata-v1-QualityRuleTrend) | Read one check&#39;s judged values over its recent executions, the band its current thresholds draw, and a threshold suggestion derived from that history. It is a read model over the stored executions: nothing is written, audited or measured against the target database.

Only executions that reached a judged verdict (PASS, WARN or FAIL) carry a value, so only those appear as points; a check that has never been judged has no trend rather than a fabricated flat line. |
| ExportQualityExecutions | [ExportQualityExecutionsRequest](#metaxisdata-v1-ExportQualityExecutionsRequest) | [ExportQualityDataChunk](#metaxisdata-v1-ExportQualityDataChunk) stream | Export the executions the same filters select as ListQualityExecutions as one CSV document, streamed in slices. This is a file download, not a list: it stops at max_rows and reports the running row count on every slice.

Rows are read page by page, so the file is not a consistent snapshot: a row written while the export runs may fall in this file or the next. A stream error means the file is incomplete and must be discarded — only a completed stream is a document.

No (google.api.http) annotation: this is a server-streaming method, and the REST gateway cannot carry one. The browser reaches the Connect endpoint directly, the way it does for ExplainSQL. |
| ListQualityRuns | [ListQualityRunsRequest](#metaxisdata-v1-ListQualityRunsRequest) | [ListQualityRunsResponse](#metaxisdata-v1-ListQualityRunsResponse) | List runs, newest first. A run is one dispatch batch that belongs to one target: the executions one scheduler tick or one manual request planned for that target. Runs are the batch-level read model the execution directory groups by target; the run itself carries the target and its counts. |
| GetQualityRun | [GetQualityRunRequest](#metaxisdata-v1-GetQualityRunRequest) | [QualityRun](#metaxisdata-v1-QualityRun) | Read one run: its target, state, verdict and counts. |
| GetQualityGate | [GetQualityGateRequest](#metaxisdata-v1-GetQualityGateRequest) | [QualityGate](#metaxisdata-v1-QualityGate) | Decide whether the requested targets may be used, from the newest results of their blocking checks. It runs nothing and writes nothing, so the answer is only as fresh as those results; max_age_seconds is how old a passing result may be and still count as a decision. A caller wired to this call is what blocks a pipeline — the server never cancels anything itself. |
| ListQualityIssues | [ListQualityIssuesRequest](#metaxisdata-v1-ListQualityIssuesRequest) | [ListQualityIssuesResponse](#metaxisdata-v1-ListQualityIssuesResponse) | List quality issues, newest first. |
| GetQualityIssue | [GetQualityIssueRequest](#metaxisdata-v1-GetQualityIssueRequest) | [QualityIssue](#metaxisdata-v1-QualityIssue) | Read one quality issue. |
| ExportQualityIssues | [ExportQualityIssuesRequest](#metaxisdata-v1-ExportQualityIssuesRequest) | [ExportQualityDataChunk](#metaxisdata-v1-ExportQualityDataChunk) stream | Export the issues the same filters select as ListQualityIssues as one CSV document, streamed in slices. This is a file download, not a list: it stops at max_rows and reports the running row count on every slice.

Rows are read page by page, so the file is not a consistent snapshot: a row written while the export runs may fall in this file or the next. A stream error means the file is incomplete and must be discarded — only a completed stream is a document.

No (google.api.http) annotation, for the same reason as ExportQualityExecutions. |
| UpdateQualityIssue | [UpdateQualityIssueRequest](#metaxisdata-v1-UpdateQualityIssueRequest) | [QualityIssue](#metaxisdata-v1-QualityIssue) | Acknowledge, resolve or mute one quality issue. |
| ListQualitySuggestions | [ListQualitySuggestionsRequest](#metaxisdata-v1-ListQualitySuggestionsRequest) | [ListQualitySuggestionsResponse](#metaxisdata-v1-ListQualitySuggestionsResponse) | List the review queue of model-proposed rule drafts and semantic labels, newest first. |
| GetQualitySuggestion | [GetQualitySuggestionRequest](#metaxisdata-v1-GetQualitySuggestionRequest) | [QualitySuggestion](#metaxisdata-v1-QualitySuggestion) | Read one queued suggestion. The queue is paged with ListQualitySuggestions; this exists so a deep link can open one draft without reading the pages. |
| UpdateQualitySuggestion | [UpdateQualitySuggestionRequest](#metaxisdata-v1-UpdateQualitySuggestionRequest) | [QualitySuggestion](#metaxisdata-v1-QualitySuggestion) | Accept or reject one queued suggestion. A decision is final: the store refuses a second one. |
| BatchUpdateQualitySuggestions | [BatchUpdateQualitySuggestionsRequest](#metaxisdata-v1-BatchUpdateQualitySuggestionsRequest) | [BatchUpdateQualitySuggestionsResponse](#metaxisdata-v1-BatchUpdateQualitySuggestionsResponse) | Accept or reject many queued suggestions in one call. Each decision is independent: a failure is reported in its own result and does not abort the rest. |
| ListColumnProfiles | [ListColumnProfilesRequest](#metaxisdata-v1-ListColumnProfilesRequest) | [ListColumnProfilesResponse](#metaxisdata-v1-ListColumnProfilesResponse) | List the cached deterministic profiles of columns. Profiles are read-only measurements; there is no get or update. |
| ListColumnLabels | [ListColumnLabelsRequest](#metaxisdata-v1-ListColumnLabelsRequest) | [ListColumnLabelsResponse](#metaxisdata-v1-ListColumnLabelsResponse) | List the semantic labels asserted on columns. |
| UpdateColumnLabel | [UpdateColumnLabelRequest](#metaxisdata-v1-UpdateColumnLabelRequest) | [UpdateColumnLabelResponse](#metaxisdata-v1-UpdateColumnLabelResponse) | Accept a proposed semantic label or clear the label of one column. |
| ProfileColumns | [ProfileColumnsRequest](#metaxisdata-v1-ProfileColumnsRequest) | [ProfileColumnsResponse](#metaxisdata-v1-ProfileColumnsResponse) | Measure the deterministic statistics of up to 50 columns of one table. |
| SuggestQualityRule | [SuggestQualityRuleRequest](#metaxisdata-v1-SuggestQualityRuleRequest) | [SuggestQualityRuleResponse](#metaxisdata-v1-SuggestQualityRuleResponse) | Turn a natural-language intent into queued rule drafts. |
| SuggestColumnLabels | [SuggestColumnLabelsRequest](#metaxisdata-v1-SuggestColumnLabelsRequest) | [SuggestColumnLabelsResponse](#metaxisdata-v1-SuggestColumnLabelsResponse) | Propose semantic labels for up to 50 columns of one table. |
| RecommendQualityChecks | [RecommendQualityChecksRequest](#metaxisdata-v1-RecommendQualityChecksRequest) | [RecommendQualityChecksResponse](#metaxisdata-v1-RecommendQualityChecksResponse) | Recommend checks for one table from its stored column profiles. The pass is deterministic: it needs no model, no provider configuration and no connection to the target database. Like every other generation pass it queues PENDING rule drafts only; a reviewer still decides which drafts become checks. The request refuses columns without a fresh profile, pointing at ProfileColumns. |
| ExplainQualityExecution | [ExplainQualityExecutionRequest](#metaxisdata-v1-ExplainQualityExecutionRequest) | [ExplainQualityExecutionResponse](#metaxisdata-v1-ExplainQualityExecutionResponse) stream | Explain one failed execution as a stream of hypotheses.

No (google.api.http) annotation: this is a server-streaming method, and the REST gateway cannot carry one. The browser reaches the Connect endpoint directly, the way it does for ExplainSQL. |
| GetQualityOverview | [GetQualityOverviewRequest](#metaxisdata-v1-GetQualityOverviewRequest) | [QualityOverview](#metaxisdata-v1-QualityOverview) | Read the workspace&#39;s quality summary: how many rules and issues exist, how the last day went, and the per-day tallies the overview chart draws. |
| GetQualityConsumptionCoverage | [GetQualityConsumptionCoverageRequest](#metaxisdata-v1-GetQualityConsumptionCoverageRequest) | [GetQualityConsumptionCoverageResponse](#metaxisdata-v1-GetQualityConsumptionCoverageResponse) | Read how much of the data other assets consume is watched. Unlike the overview&#39;s coverage, whose denominator is every monitorable registry object, this answers a consumption question: of the assets whose lineage shows another object reading them, how many have an enabled check? The two ratios have different denominators and are deliberately not combined.

It is a separate read because answering it costs one grouped scan of the lineage table, which the overview must not pay on every load. |
| ListQualityTargets | [ListQualityTargetsRequest](#metaxisdata-v1-ListQualityTargetsRequest) | [ListQualityTargetsResponse](#metaxisdata-v1-ListQualityTargetsResponse) | List the targets (tables or views) that have quality rules, one row per target. The counts, the worst latest result and the pending draft tally are aggregated by the database, so the directory does not page through every rule to answer &#34;which table needs attention?&#34;. |
| ExportQualityTargets | [ExportQualityTargetsRequest](#metaxisdata-v1-ExportQualityTargetsRequest) | [ExportQualityDataChunk](#metaxisdata-v1-ExportQualityDataChunk) stream | Export the targets the same filters select as ListQualityTargets as one CSV document, streamed in slices. This is a file download, not a list: it stops at max_rows and reports the running row count on every slice.

Rows are read page by page, so the file is not a consistent snapshot: a row written while the export runs may fall in this file or the next. A stream error means the file is incomplete and must be discarded — only a completed stream is a document.

No (google.api.http) annotation, for the same reason as ExportQualityExecutions. |
| GetQualityTarget | [GetQualityTargetRequest](#metaxisdata-v1-GetQualityTargetRequest) | [GetQualityTargetResponse](#metaxisdata-v1-GetQualityTargetResponse) | Read one target&#39;s workspace: its rules (with their latest results), the unresolved issues and the target&#39;s columns, in one call. AI drafts are not part of the response (reading them needs the suggest permission). The target is named by GUID because a target is not a resource of its own. |
| GetQualityTargetImpact | [GetQualityTargetImpactRequest](#metaxisdata-v1-GetQualityTargetImpactRequest) | [GetQualityTargetImpactResponse](#metaxisdata-v1-GetQualityTargetImpactResponse) | Explain a target&#39;s quality state by its lineage: the assets its data reaches downstream, and the upstream targets whose checks failed or whose structure changed in the window before a reference instant. Both lists are bounded walks over the recorded lineage, so a target with no recorded edges has no impact to report — which is not the same as having no consumers. |
| AcknowledgeQualityTargetSchema | [AcknowledgeQualityTargetSchemaRequest](#metaxisdata-v1-AcknowledgeQualityTargetSchemaRequest) | [AcknowledgeQualityTargetSchemaResponse](#metaxisdata-v1-AcknowledgeQualityTargetSchemaResponse) | Acknowledge that a target&#39;s structure changed and re-baseline its checks. Every non-archived check whose saved structure snapshot differs from the target&#39;s current fingerprint gets the current fingerprint, which clears the schema-changed signal. The checks themselves are untouched: re-baselining is a fact about which shape the checks were reviewed against, not a change to their definition, so it does not write a rule revision. Idempotent: a second call with nothing to do returns zero. |
| ExportQualityReport | [ExportQualityReportRequest](#metaxisdata-v1-ExportQualityReportRequest) | [ExportQualityReportResponse](#metaxisdata-v1-ExportQualityReportResponse) | Render one target&#39;s quality report as a self-contained HTML document: the current state, the recent trend, the checks, the unresolved problems, a capped sample summary and the monitoring basis. The document carries its own styles and chart and loads nothing external, so it can be forwarded as a file. The export is audited because it is a bulk read of quality evidence.

The report includes real sample values from failed checks (capped), so it is a wider disclosure than the rules.list permission usually implies; the document itself warns about forwarding it. Its HTML body never enters the audit ledger (see ExportQualityReportResponse.html_content). |
| UpdateQualityTargetSchedule | [UpdateQualityTargetScheduleRequest](#metaxisdata-v1-UpdateQualityTargetScheduleRequest) | [QualityTargetSchedule](#metaxisdata-v1-QualityTargetSchedule) | Update one target&#39;s schedule: how often its enabled checks run. Scheduling is per target, so this replaces the per-check schedule; a change takes effect from the next slot and never runs the target immediately. |
| GetQualityTargetSchedule | [GetQualityTargetScheduleRequest](#metaxisdata-v1-GetQualityTargetScheduleRequest) | [QualityTargetSchedule](#metaxisdata-v1-QualityTargetSchedule) | Read one target&#39;s schedule without the target&#39;s rules, results and issues. A rule lifecycle change can move the target&#39;s next run; the workspace re-reads just this instead of the whole target after every check edit. |
| GetQualityContract | [GetQualityContractRequest](#metaxisdata-v1-GetQualityContractRequest) | [QualityContract](#metaxisdata-v1-QualityContract) | Read one target&#39;s contract: its target-level defaults, the published version, and whether the live rules differ from that snapshot. |
| ListQualityPlans | [ListQualityPlansRequest](#metaxisdata-v1-ListQualityPlansRequest) | [ListQualityPlansResponse](#metaxisdata-v1-ListQualityPlansResponse) | ListQualityPlans lists the read-only monitoring plan projection for every target with live rules. It is the directory the plan write path will grow from; it does not write anything. |
| ListQualityCoverageGaps | [ListQualityCoverageGapsRequest](#metaxisdata-v1-ListQualityCoverageGapsRequest) | [ListQualityCoverageGapsResponse](#metaxisdata-v1-ListQualityCoverageGapsResponse) | ListQualityCoverageGaps flattens the plan projection to the unsatisfied declared coverage: one row per target property that a live rule does not implement. Read-only, like ListQualityPlans. |
| UpdateQualityContract | [UpdateQualityContractRequest](#metaxisdata-v1-UpdateQualityContractRequest) | [QualityContract](#metaxisdata-v1-QualityContract) | Update the target-level defaults. The filter is ANDed into every rule on the target at compile time; the default severity only seeds newly authored rules and never rewrites an existing rule. The target&#39;s schedule is updated through UpdateQualityTargetSchedule. |
| PublishQualityContract | [PublishQualityContractRequest](#metaxisdata-v1-PublishQualityContractRequest) | [PublishQualityContractResponse](#metaxisdata-v1-PublishQualityContractResponse) | Publish the live rules and settings as the target&#39;s next contract version. Republishing an unchanged contract is a no-op that returns the existing version (no_changes=true). |
| CreateQualityAgent | [CreateQualityAgentRequest](#metaxisdata-v1-CreateQualityAgentRequest) | [CreateQualityAgentResponse](#metaxisdata-v1-CreateQualityAgentResponse) | Create an internal quality agent with its runtime configuration. The agent&#39;s service-account principal exists only as the IAM/audit actor for the in-process runner; there is no external bearer-token surface. Administrator only. |
| GetQualityAgent | [GetQualityAgentRequest](#metaxisdata-v1-GetQualityAgentRequest) | [QualityAgent](#metaxisdata-v1-QualityAgent) | Read one agent with its runtime configuration. |
| GetQualityAgentActivity | [GetQualityAgentActivityRequest](#metaxisdata-v1-GetQualityAgentActivityRequest) | [QualityAgentActivity](#metaxisdata-v1-QualityAgentActivity) | Read what an agent&#39;s lead conversation is doing right now: whether a wake is in flight, which phase it is in, why it is idle, and how many targets are working in the background. The owner and administrators may read; it is not audited. |
| GetQualityAgentUsage | [GetQualityAgentUsageRequest](#metaxisdata-v1-GetQualityAgentUsageRequest) | [QualityAgentUsage](#metaxisdata-v1-QualityAgentUsage) | Read one agent&#39;s model-token consumption: today&#39;s totals and per-session breakdown, the daily history, the live runtime snapshot, and the workspace monthly token limit that bounds it. The owner and administrators may read; it is a product read, so it is not audited. The counts are provider-reported and are a lower bound, not a bill. |
| SendQualityAgentMessage | [SendQualityAgentMessageRequest](#metaxisdata-v1-SendQualityAgentMessageRequest) | [QualityAgentSessionMessage](#metaxisdata-v1-QualityAgentSessionMessage) | Append the owner&#39;s message to the agent&#39;s conversation and wake it. Only the agent&#39;s owner may send; administrators may read but not talk. |
| ListQualityAgentConversationMessages | [ListQualityAgentConversationMessagesRequest](#metaxisdata-v1-ListQualityAgentConversationMessagesRequest) | [ListQualityAgentConversationMessagesResponse](#metaxisdata-v1-ListQualityAgentConversationMessagesResponse) | Read the agent&#39;s front-office conversation. The owner and administrators may read; only the owner may send. It pages like a work-session transcript: the newest page first, after_seq to poll for new replies, before_seq to walk older history while a live reply appends rows. |
| ListQualityAgentReports | [ListQualityAgentReportsRequest](#metaxisdata-v1-ListQualityAgentReportsRequest) | [ListQualityAgentReportsResponse](#metaxisdata-v1-ListQualityAgentReportsResponse) | List one agent&#39;s patrol reports, newest period first. |
| ListQualityAgentCases | [ListQualityAgentCasesRequest](#metaxisdata-v1-ListQualityAgentCasesRequest) | [ListQualityAgentCasesResponse](#metaxisdata-v1-ListQualityAgentCasesResponse) | List one agent&#39;s work items, the ones still open first. A case is the agent&#39;s durable record of a check it could not settle by itself; the owner and administrators may read it to see what the agent is working on and what it has given up on. |
| ListQualityAgentCaseActions | [ListQualityAgentCaseActionsRequest](#metaxisdata-v1-ListQualityAgentCaseActionsRequest) | [ListQualityAgentCaseActionsResponse](#metaxisdata-v1-ListQualityAgentCaseActionsResponse) | List the writes one agent made to checks, newest first: the applied-write ledger and the answer to &#34;what has it changed&#34;. A case narrows it to one work item&#39;s history. |
| ListQualityAgentDrafts | [ListQualityAgentDraftsRequest](#metaxisdata-v1-ListQualityAgentDraftsRequest) | [ListQualityAgentDraftsResponse](#metaxisdata-v1-ListQualityAgentDraftsResponse) | List one agent&#39;s check drafts, newest first: what its target subagents proposed, pending and already decided. It is the review queue&#39;s rows filtered by proposing agent, not a second queue, so a draft listed here is the same proposal a reviewer decides there. The owner and administrators may read. The read deliberately does not require the suggest permission the review queue asks for: approving a draft does not require it either, and an owner who could approve without being able to see what they were approving was the reason this read exists. |
| ListQualityAgentRequests | [ListQualityAgentRequestsRequest](#metaxisdata-v1-ListQualityAgentRequestsRequest) | [ListQualityAgentRequestsResponse](#metaxisdata-v1-ListQualityAgentRequestsResponse) | List one agent&#39;s decision requests. The owner and administrators may read; the requests are written by the agent&#39;s own tools. |
| GetQualityAgentDecisionRequest | [GetQualityAgentDecisionRequestRequest](#metaxisdata-v1-GetQualityAgentDecisionRequestRequest) | [QualityAgentRequest](#metaxisdata-v1-QualityAgentRequest) | Read one decision request. |
| ListQualityAgentAsks | [ListQualityAgentAsksRequest](#metaxisdata-v1-ListQualityAgentAsksRequest) | [ListQualityAgentAsksResponse](#metaxisdata-v1-ListQualityAgentAsksResponse) | List one agent&#39;s owner-facing questions. The owner and administrators may read. |
| GetQualityAgentAsk | [GetQualityAgentAskRequest](#metaxisdata-v1-GetQualityAgentAskRequest) | [QualityAgentAsk](#metaxisdata-v1-QualityAgentAsk) | Read one owner-facing question. |
| SetQualityAgentAdoption | [SetQualityAgentAdoptionRequest](#metaxisdata-v1-SetQualityAgentAdoptionRequest) | [QualityAgent](#metaxisdata-v1-QualityAgent) | Let the owner turn automatic adoption off or back to paused; administrators may also set ACTIVE. The rest of the configuration stays administrator-managed. |
| AdoptQualityAgentPendingSuggestions | [AdoptQualityAgentPendingSuggestionsRequest](#metaxisdata-v1-AdoptQualityAgentPendingSuggestionsRequest) | [AdoptQualityAgentPendingSuggestionsResponse](#metaxisdata-v1-AdoptQualityAgentPendingSuggestionsResponse) | Approve the agent&#39;s pending rule drafts as the caller&#39;s decision. The owner or an administrator may use it, and it does not require the caller&#39;s rule-write permission because it can only turn the agent&#39;s already-queued drafts into checks: the draft is accepted and the check attributed to the caller, and the check starts enabled. Neither the adoption allowlist, the confidence threshold, the critical switch nor the agent&#39;s daily autonomous adoption ceiling applies; the agent&#39;s database scope is the agent&#39;s guardrail, not the person&#39;s. A target GUID narrows the approval to one target; empty approves every pending draft. Named drafts approve exactly those, and a target GUID additionally restricts them to that target. |
| UpdateQualityAgent | [UpdateQualityAgentRequest](#metaxisdata-v1-UpdateQualityAgentRequest) | [QualityAgent](#metaxisdata-v1-QualityAgent) | Replace the masked configuration of one agent. Administrator only. The owner is not editable here: a change to the owner path is refused, and ownership moves through TransferQualityAgentOwnership so the report move and direct-message revocation cannot be skipped. |
| StartQualityAgent | [StartQualityAgentRequest](#metaxisdata-v1-StartQualityAgentRequest) | [QualityAgent](#metaxisdata-v1-QualityAgent) | Activate a DRAFT or PAUSED agent. The owner or an administrator may start it. |
| PauseQualityAgent | [PauseQualityAgentRequest](#metaxisdata-v1-PauseQualityAgentRequest) | [QualityAgent](#metaxisdata-v1-QualityAgent) | Pause an ACTIVE agent. The owner and administrators may pause; only an administrator may edit the configuration. |
| ListQualityAgents | [ListQualityAgentsRequest](#metaxisdata-v1-ListQualityAgentsRequest) | [ListQualityAgentsResponse](#metaxisdata-v1-ListQualityAgentsResponse) | List the workspace&#39;s agents. Administrators see every agent; other members see the agents they own. |
| DisableQualityAgent | [DisableQualityAgentRequest](#metaxisdata-v1-DisableQualityAgentRequest) | [QualityAgent](#metaxisdata-v1-QualityAgent) | Disable an agent permanently. The row stays for the audit trail; a disabled agent is never re-enabled (create a new one instead). |
| TransferQualityAgentOwnership | [TransferQualityAgentOwnershipRequest](#metaxisdata-v1-TransferQualityAgentOwnershipRequest) | [QualityAgent](#metaxisdata-v1-QualityAgent) | Transfer an agent to another owner. The current owner or a workspace administrator may transfer it. The owner, the agent&#39;s reports and the right to answer its remaining asks move in one transaction; the previous owner&#39;s Feishu direct-message binding is revoked and pending outbound messages are cancelled, so the new owner must link Feishu again. The old owner loses access immediately; an administrator who is also the old owner keeps only the administrator reads. Use this RPC instead of the former owner field of UpdateQualityAgent. |
| ListQualityContractRevisions | [ListQualityContractRevisionsRequest](#metaxisdata-v1-ListQualityContractRevisionsRequest) | [ListQualityContractRevisionsResponse](#metaxisdata-v1-ListQualityContractRevisionsResponse) | List the target&#39;s published contract versions, newest first. |
| GetQualityContractRevision | [GetQualityContractRevisionRequest](#metaxisdata-v1-GetQualityContractRevisionRequest) | [GetQualityContractRevisionResponse](#metaxisdata-v1-GetQualityContractRevisionResponse) | Read one published contract version with its ordered checks, so a client can show a diff without downloading every version. |
| GetQualityLLMUsage | [GetQualityLLMUsageRequest](#metaxisdata-v1-GetQualityLLMUsageRequest) | [QualityLLMUsage](#metaxisdata-v1-QualityLLMUsage) | Read today&#39;s data quality LLM usage and the effective limits (the workspace settings, with server defaults resolved). The counters are process state: a restart resets them and they roll over at 00:00 UTC. |
| GetQualityAgentSession | [GetQualityAgentSessionRequest](#metaxisdata-v1-GetQualityAgentSessionRequest) | [QualityAgentSession](#metaxisdata-v1-QualityAgentSession) | Read one session&#39;s durable state. A target work session is readable by the agent&#39;s owner and administrators; the agent&#39;s lead session is a developer read, served only to administrators while the process runtime debug switch is on and NotFound otherwise. The list and detail of a session are product reads, so they are not audited. |
| ListQualityAgentSessions | [ListQualityAgentSessionsRequest](#metaxisdata-v1-ListQualityAgentSessionsRequest) | [ListQualityAgentSessionsResponse](#metaxisdata-v1-ListQualityAgentSessionsResponse) | List the workspace&#39;s sessions by newest activity first. An administrator sees every session; the owner must filter by an agent they own. |
| ResumeQualityAgentSession | [ResumeQualityAgentSessionRequest](#metaxisdata-v1-ResumeQualityAgentSessionRequest) | [QualityAgentSession](#metaxisdata-v1-QualityAgentSession) | Resume a stuck session. Administrator-only recovery, used from the work-session detail after a restart-limit/internal-error block; it is not a product action. |
| ListQualityAgentSessionMessages | [ListQualityAgentSessionMessagesRequest](#metaxisdata-v1-ListQualityAgentSessionMessagesRequest) | [ListQualityAgentSessionMessagesResponse](#metaxisdata-v1-ListQualityAgentSessionMessagesResponse) | Read one session&#39;s transcript. after_seq polls for new messages. A target work session is product data readable by the agent&#39;s owner and administrators; the lead session&#39;s internal transcript is an administrator-only developer read served only while the process runtime debug switch is on. Reads are not audited, while waking a stuck session above remains the audited administrator action. |
| DownloadQualityAgentFile | [DownloadQualityAgentFileRequest](#metaxisdata-v1-DownloadQualityAgentFileRequest) | [DownloadQualityAgentFileResponse](#metaxisdata-v1-DownloadQualityAgentFileResponse) stream | Download one delivered file&#39;s bytes, streamed in slices. Only the agent&#39;s owner and the workspace administrators may call it, and only for a file an owner-visible message attaches; an uploaded-but-undelivered file is NotFound. The document is the concatenation of every response; a stream error means the download is incomplete and must be discarded.

No (google.api.http) annotation: the REST gateway cannot carry a server-streaming method (the same reason the CSV exports have none). The browser calls the Connect endpoint directly. |

 



<a name="v1_environment_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/environment_service.proto



<a name="metaxisdata-v1-CreateEnvironmentRequest"></a>

### CreateEnvironmentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| environment | [Environment](#metaxisdata-v1-Environment) |  | The environment to create. The title is required; name and color are ignored on create (the server derives them). |






<a name="metaxisdata-v1-DeleteEnvironmentRequest"></a>

### DeleteEnvironmentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The environment resource name. Format: environments/{id}. |






<a name="metaxisdata-v1-Environment"></a>

### Environment



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The resource name. Format: environments/{id}. Output only: the id is derived from the title on create and cannot be changed afterwards. |
| title | [string](#string) |  | The display name, e.g. &#34;Production&#34;. |
| color | [string](#string) |  | A preset palette key controlling the badge color. One of: slate, blue, green, amber, orange, red, violet, pink. Empty on create lets the server pick a stable default. |
| tags | [Environment.TagsEntry](#metaxisdata-v1-Environment-TagsEntry) | repeated | Free-form labels attached to the environment. |
| instance_count | [int32](#int32) |  | The number of live instances assigned to this environment. Output only, and populated by ListEnvironments only. DeleteEnvironment is refused while it is non-zero. |






<a name="metaxisdata-v1-Environment-TagsEntry"></a>

### Environment.TagsEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [string](#string) |  |  |






<a name="metaxisdata-v1-ListEnvironmentsRequest"></a>

### ListEnvironmentsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page_size | [int32](#int32) |  |  |
| page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListEnvironmentsResponse"></a>

### ListEnvironmentsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| environments | [Environment](#metaxisdata-v1-Environment) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-UpdateEnvironmentRequest"></a>

### UpdateEnvironmentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| environment | [Environment](#metaxisdata-v1-Environment) |  | The environment to update. |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The fields to update: title, color, tags. |





 

 

 


<a name="metaxisdata-v1-EnvironmentService"></a>

### EnvironmentService
EnvironmentService manages the workspace&#39;s environments. An environment is a
small, workspace-scoped resource (&#34;environments/{id}&#34;) that instances are
tagged with; databases inherit their instance&#39;s environment.

Environments are stored in the ENVIRONMENT workspace setting, not in a table
of their own. The id is derived from the title on create and is immutable:
instances store the raw id, so renaming only changes the display title.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| ListEnvironments | [ListEnvironmentsRequest](#metaxisdata-v1-ListEnvironmentsRequest) | [ListEnvironmentsResponse](#metaxisdata-v1-ListEnvironmentsResponse) | List the workspace environments.

Readable by every workspace member: the instance forms and the metadata filters need the list, and those pages are open to every member. |
| CreateEnvironment | [CreateEnvironmentRequest](#metaxisdata-v1-CreateEnvironmentRequest) | [Environment](#metaxisdata-v1-Environment) | Create an environment. |
| UpdateEnvironment | [UpdateEnvironmentRequest](#metaxisdata-v1-UpdateEnvironmentRequest) | [Environment](#metaxisdata-v1-Environment) | Update an environment. Only title, color and tags are mutable; the resource name (the id) is not. |
| DeleteEnvironment | [DeleteEnvironmentRequest](#metaxisdata-v1-DeleteEnvironmentRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Delete an environment. An environment still assigned to a live instance cannot be deleted. |

 



<a name="v1_group_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/group_service.proto



<a name="metaxisdata-v1-CreateGroupRequest"></a>

### CreateGroupRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group | [Group](#metaxisdata-v1-Group) |  |  |






<a name="metaxisdata-v1-DeleteGroupRequest"></a>

### DeleteGroupRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The resource name of the group, in the form `groups/{email}`. |






<a name="metaxisdata-v1-GetGroupRequest"></a>

### GetGroupRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The resource name of the group, in the form `groups/{email}`. |






<a name="metaxisdata-v1-Group"></a>

### Group
Group is a set of users that can be bound to roles in the IAM policy as a
single principal (`groups/{email}`).


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The resource name of the group, in the form `groups/{email}`. |
| title | [string](#string) |  | Human-readable title. |
| description | [string](#string) |  |  |
| members | [GroupMember](#metaxisdata-v1-GroupMember) | repeated | The group&#39;s members. |






<a name="metaxisdata-v1-GroupMember"></a>

### GroupMember
GroupMember is a user&#39;s membership in a group.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| member | [string](#string) |  | The member, in the form `users/{userUID}`. |
| role | [GroupMember.Role](#metaxisdata-v1-GroupMember-Role) |  |  |






<a name="metaxisdata-v1-ListGroupsRequest"></a>

### ListGroupsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page_size | [int32](#int32) |  | The maximum number of groups to return. |
| page_token | [string](#string) |  | A page token, received from a previous `ListGroups` call. |






<a name="metaxisdata-v1-ListGroupsResponse"></a>

### ListGroupsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| groups | [Group](#metaxisdata-v1-Group) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-UpdateGroupRequest"></a>

### UpdateGroupRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group | [Group](#metaxisdata-v1-Group) |  |  |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  |  |





 


<a name="metaxisdata-v1-GroupMember-Role"></a>

### GroupMember.Role


| Name | Number | Description |
| ---- | ------ | ----------- |
| ROLE_UNSPECIFIED | 0 |  |
| OWNER | 1 |  |
| MEMBER | 2 |  |


 

 


<a name="metaxisdata-v1-GroupService"></a>

### GroupService
GroupService manages groups. A group is an IAM principal: the workspace IAM
policy may bind roles to `groups/{email}`, which grants every member the
role. Each RPC is gated by the IAM interceptor with the metaxisdata.groups.*
permissions.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetGroup | [GetGroupRequest](#metaxisdata-v1-GetGroupRequest) | [Group](#metaxisdata-v1-Group) | Get a group. |
| ListGroups | [ListGroupsRequest](#metaxisdata-v1-ListGroupsRequest) | [ListGroupsResponse](#metaxisdata-v1-ListGroupsResponse) | List all groups. |
| CreateGroup | [CreateGroupRequest](#metaxisdata-v1-CreateGroupRequest) | [Group](#metaxisdata-v1-Group) | Create a group. |
| UpdateGroup | [UpdateGroupRequest](#metaxisdata-v1-UpdateGroupRequest) | [Group](#metaxisdata-v1-Group) | Update a group. |
| DeleteGroup | [DeleteGroupRequest](#metaxisdata-v1-DeleteGroupRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Delete a group. The group must not be referenced by any IAM binding. |

 



<a name="v1_iam_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/iam_service.proto



<a name="metaxisdata-v1-Binding"></a>

### Binding
Binding binds one role to a set of principals. It is the v1 view of the
stored IAM binding; the workspace IAM policy is written whole through
IamService.SetWorkspaceIamPolicy.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| role | [string](#string) |  | The role that is assigned to the members. Format: roles/{role} |
| members | [string](#string) | repeated | The principals requesting access. For users: users/{userUID}; for groups: groups/{email}; the pseudo-member allUsers matches every authenticated principal, including the ones who register later, so it is accepted only on the roles/workspaceMember baseline binding. That binding is server-managed: it cannot be edited or dropped, and a Set whose policy omits it is rejected. |
| condition | [google.type.Expr](#google-type-Expr) |  | The condition that is associated with this binding. When present the binding applies only while the condition evaluates to true. |






<a name="metaxisdata-v1-CheckPermissionsRequest"></a>

### CheckPermissionsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| resource_type | [string](#string) |  | The resource type name: &#34;instance&#34;, &#34;database&#34;, &#34;table&#34;, &#34;view&#34;, &#34;external_table&#34;, &#34;schema&#34;, or another resource.Type name. A derived type (quality_rule, quality_issue, ...) has no scope resolver, so only an exact grant on that type can answer true. |
| resource_id | [string](#string) |  | The resource id. For metadata resources, the GUID. For an instance or a database, either the resource name (instances/{id}, instances/{id}/databases/{name}) or the bare id / stored GUID; the handler normalizes both forms. |
| permissions | [string](#string) | repeated | The permissions to answer. A permission the server always checks at the workspace (settings, users, IAM, catalog administration, ...) answers false: a scoped grant cannot satisfy it. |






<a name="metaxisdata-v1-CheckPermissionsResponse"></a>

### CheckPermissionsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| allowed | [bool](#bool) | repeated | Parallel to the request&#39;s permissions. |






<a name="metaxisdata-v1-CreateIamGrantRequest"></a>

### CreateIamGrantRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| grant | [IamGrant](#metaxisdata-v1-IamGrant) |  |  |






<a name="metaxisdata-v1-DeleteIamGrantRequest"></a>

### DeleteIamGrantRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: iamGrants/{iam_grant} |






<a name="metaxisdata-v1-GetWorkspaceIamPolicyRequest"></a>

### GetWorkspaceIamPolicyRequest







<a name="metaxisdata-v1-IamGrant"></a>

### IamGrant
IamGrant binds one role to one member at one resource scope. The workspace
policy remains the root; a grant is additive over the resource subtree.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: iamGrants/{iam_grant} |
| resource | [string](#string) |  | The scoped resource: instances/{instance} or instances/{instance}/databases/{database}. The server maps it to the resource type and id the ledger stores. |
| role | [string](#string) |  | Format: roles/{role}. The role&#39;s permissions must all be satisfiable at a resource scope: a role carrying a workspace-checked permission (settings, users, IAM, ...) is refused rather than stored as a grant that cannot work. |
| member | [string](#string) |  | Format: users/{id} or groups/{email}. allUsers is the workspace read baseline and is not accepted as a scoped grant member. |
| condition | [google.type.Expr](#google-type-Expr) |  | The condition associated with this grant. When present the grant applies only while the condition evaluates to true; only request.time is bound. |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| created_by | [string](#string) |  | Format: users/{user}. Empty when the creator is no longer resolvable. |






<a name="metaxisdata-v1-IamPolicy"></a>

### IamPolicy



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| bindings | [Binding](#metaxisdata-v1-Binding) | repeated | A binding binds one role to one or more members. |






<a name="metaxisdata-v1-IamPolicyView"></a>

### IamPolicyView
IamPolicyView is an IAM policy together with its etag. The etag is returned
by Get and must be supplied on Set for optimistic concurrency: a Set whose
etag does not match the stored policy&#39;s etag is rejected with
connect.CodeAborted so the caller can re-fetch and retry. An empty etag
skips the check (first write).


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| policy | [IamPolicy](#metaxisdata-v1-IamPolicy) |  |  |
| etag | [string](#string) |  |  |






<a name="metaxisdata-v1-ListIamGrantsRequest"></a>

### ListIamGrantsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| resource | [string](#string) |  | Restrict to one scope; empty lists every scoped grant. |
| page_size | [int32](#int32) |  |  |
| page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListIamGrantsResponse"></a>

### ListIamGrantsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| grants | [IamGrant](#metaxisdata-v1-IamGrant) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-SetWorkspaceIamPolicyRequest"></a>

### SetWorkspaceIamPolicyRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| policy | [IamPolicy](#metaxisdata-v1-IamPolicy) |  |  |
| etag | [string](#string) |  | The etag from the last GetWorkspaceIamPolicy. Empty means &#34;do not check&#34;. |





 

 

 


<a name="metaxisdata-v1-IamService"></a>

### IamService
IamService exposes the workspace IAM policy for management. Get reads the
whole policy; Set replaces it whole, guarded by the etag. Both RPCs are gated
by metaxisdata.iam.getPolicy / metaxisdata.iam.setPolicy.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetWorkspaceIamPolicy | [GetWorkspaceIamPolicyRequest](#metaxisdata-v1-GetWorkspaceIamPolicyRequest) | [IamPolicyView](#metaxisdata-v1-IamPolicyView) | Get the workspace IAM policy. |
| SetWorkspaceIamPolicy | [SetWorkspaceIamPolicyRequest](#metaxisdata-v1-SetWorkspaceIamPolicyRequest) | [IamPolicyView](#metaxisdata-v1-IamPolicyView) | Set the workspace IAM policy (full replace, etag-guarded). |
| ListIamGrants | [ListIamGrantsRequest](#metaxisdata-v1-ListIamGrantsRequest) | [ListIamGrantsResponse](#metaxisdata-v1-ListIamGrantsResponse) | List the scoped grants, optionally narrowed to one resource. |
| CreateIamGrant | [CreateIamGrantRequest](#metaxisdata-v1-CreateIamGrantRequest) | [IamGrant](#metaxisdata-v1-IamGrant) | Add one scoped grant. Additive to the workspace policy. |
| DeleteIamGrant | [DeleteIamGrantRequest](#metaxisdata-v1-DeleteIamGrantRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Delete one scoped grant. |
| CheckPermissions | [CheckPermissionsRequest](#metaxisdata-v1-CheckPermissionsRequest) | [CheckPermissionsResponse](#metaxisdata-v1-CheckPermissionsResponse) | Check the caller&#39;s own permissions on one resource. Unannotated: it is a self-service query, the caller&#39;s identity is the only input, and the handler authenticates before answering. |

 



<a name="v1_identity_provider_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/identity_provider_service.proto



<a name="metaxisdata-v1-CreateIdentityProviderRequest"></a>

### CreateIdentityProviderRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| identity_provider | [IdentityProvider](#metaxisdata-v1-IdentityProvider) |  | The identity provider to create. |
| identity_provider_id | [string](#string) |  | The id to use, which becomes the final segment of the resource name. Format: a lower-case letter followed by up to 62 lower-case letters, digits or hyphens. |






<a name="metaxisdata-v1-DeleteIdentityProviderRequest"></a>

### DeleteIdentityProviderRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the identity provider to delete. Format: idps/{idp} |






<a name="metaxisdata-v1-FeishuIdentityProviderConfig"></a>

### FeishuIdentityProviderConfig
FeishuIdentityProviderConfig configures a Feishu self-built application for
web OAuth sign-in. The app is independent of every Agent channel app; a user&#39;s
union_id is shared across the tenant&#39;s self-built apps, while open_id is
app-scoped.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| app_id | [string](#string) |  | The Feishu self-built application&#39;s App ID. Required. |
| app_secret | [string](#string) |  | The app secret. Required on create. Never returned by a read, and an empty value on update keeps the stored one. Stored encrypted with the deployment&#39;s data key. |
| oauth_domain | [string](#string) |  | Override the accounts host. Empty uses https://accounts.feishu.cn. |
| base_domain | [string](#string) |  | Override the open API host. Empty uses https://open.feishu.cn. |
| scopes | [string](#string) | repeated | Optional additional OAuth scopes to request, for example &#34;contact:user.email:readonly&#34; so the provider returns the email claim used by automatic account claiming. |
| link_preview_enabled | [bool](#bool) | optional | Whether this Feishu application also serves the workspace-level link preview connection. The app is independent of every Agent channel app; it must be published with the link preview capability and own the workspace External URL&#39;s URL rule in the Feishu console. On update, unset keeps the stored value; set false explicitly to turn previews off. |






<a name="metaxisdata-v1-FeishuLinkPreviewStatus"></a>

### FeishuLinkPreviewStatus
FeishuLinkPreviewStatus is the process-local runtime state of one Feishu
identity provider&#39;s link-preview connection. It is not stored and is not a
promise about another replica.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: idps/{idp} |
| connected | [bool](#bool) |  | Whether the preview long connection is currently established. |
| connection_error | [string](#string) |  | The last connection failure. Empty when connected, and also empty when no failure was recorded in this process. |
| connection_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the connection state last changed. |
| last_preview_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the last url.preview.get callback was handled in this process. |
| last_preview_result | [string](#string) |  | The last callback&#39;s result label: ok, unlinked, denied, unknown, error, timeout or overloaded. |
| last_preview_kind | [string](#string) |  | The last callback&#39;s link kind: issue, report or other. |






<a name="metaxisdata-v1-GetFeishuLinkPreviewStatusRequest"></a>

### GetFeishuLinkPreviewStatusRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: idps/{idp} |






<a name="metaxisdata-v1-GetIdentityProviderRequest"></a>

### GetIdentityProviderRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the identity provider to get. Format: idps/{idp} |






<a name="metaxisdata-v1-IdentityProvider"></a>

### IdentityProvider
IdentityProvider is a configured SSO provider.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The resource name. Format: idps/{idp}. Output only: the id is set on create and cannot change, because accounts are bound to (id, subject) pairs. |
| title | [string](#string) |  | The display title, e.g. &#34;Acme SSO&#34;. The login page shows it on the button. |
| domain | [string](#string) |  | Optional descriptive email domain for this provider, e.g. &#34;example.com&#34;. It does not synthesize an address: only a valid email claim returned by the provider can auto-claim an account or become the new account&#39;s address. |
| type | [IdentityProviderType](#metaxisdata-v1-IdentityProviderType) |  | The protocol: OAUTH2 or FEISHU. No other value can be created. |
| config | [IdentityProviderConfig](#metaxisdata-v1-IdentityProviderConfig) |  | The protocol configuration. |






<a name="metaxisdata-v1-IdentityProviderConfig"></a>

### IdentityProviderConfig



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| oauth2_config | [OAuth2IdentityProviderConfig](#metaxisdata-v1-OAuth2IdentityProviderConfig) |  |  |
| feishu_config | [FeishuIdentityProviderConfig](#metaxisdata-v1-FeishuIdentityProviderConfig) |  |  |






<a name="metaxisdata-v1-ListIdentityProvidersRequest"></a>

### ListIdentityProvidersRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page_size | [int32](#int32) |  | The maximum number of identity providers to return. If unspecified, at most 50 are returned. The maximum value is 1000; values above 1000 are coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous ListIdentityProviders call. Provide this to retrieve the subsequent page. |






<a name="metaxisdata-v1-ListIdentityProvidersResponse"></a>

### ListIdentityProvidersResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| identity_providers | [IdentityProvider](#metaxisdata-v1-IdentityProvider) | repeated |  |
| next_page_token | [string](#string) |  | A token, which can be sent as page_token to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="metaxisdata-v1-OAuth2IdentityProviderConfig"></a>

### OAuth2IdentityProviderConfig
OAuth2IdentityProviderConfig is an OAuth2 provider&#39;s configuration.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| auth_url | [string](#string) |  | The authorization endpoint the browser is sent to. The server builds the authorize URL from it, including state and the PKCE challenge. |
| token_url | [string](#string) |  | The token endpoint. Required. |
| user_info_url | [string](#string) |  | The userinfo endpoint. Required: the login reads the claims from here. |
| client_id | [string](#string) |  | The client id. Required. Not a secret; it travels in the authorize URL. |
| client_secret | [string](#string) |  | The client secret. Required on create. Never returned by a read, and an empty value on update keeps the stored one.

It is stored encrypted with the deployment&#39;s data key (see `backend/common/crypto`), so a database reader without the key cannot authenticate as this application to the provider. |
| scopes | [string](#string) | repeated | The scopes to request. |
| field_mapping | [FieldMapping](#metaxisdata-v1-FieldMapping) |  | The claim mapping. |
| skip_tls_verify | [bool](#bool) |  | Whether to skip TLS certificate verification on the provider&#39;s endpoints.

Off by default and off is the only safe setting: with it on, anyone able to intercept the connection can forge the userinfo response and take over every account bound to this provider. The settings page warns when it is enabled. |
| auth_style | [OAuth2AuthStyle](#metaxisdata-v1-OAuth2AuthStyle) |  | How the client id and secret are sent to the token endpoint. |






<a name="metaxisdata-v1-StartIdentityProviderTestRequest"></a>

### StartIdentityProviderTestRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the stored identity provider to test. Format: idps/{idp} |






<a name="metaxisdata-v1-UpdateIdentityProviderRequest"></a>

### UpdateIdentityProviderRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| identity_provider | [IdentityProvider](#metaxisdata-v1-IdentityProvider) |  | The identity provider to update. Its `name` field identifies the row. |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The fields to update. Only `title`, `domain` and `config` are mutable. |





 


<a name="metaxisdata-v1-IdentityProviderType"></a>

### IdentityProviderType


| Name | Number | Description |
| ---- | ------ | ----------- |
| IDENTITY_PROVIDER_TYPE_UNSPECIFIED | 0 |  |
| OAUTH2 | 1 | OAuth 2.0 authorization-code flow. |
| FEISHU | 2 | A Feishu self-built application used for web OAuth sign-in. |


 

 


<a name="metaxisdata-v1-IdentityProviderService"></a>

### IdentityProviderService
IdentityProviderService is the admin surface for SSO.

It is the write path for the `idp` table: before it existed the only way to
configure a provider was to insert SQL by hand, so the login page had nothing
to point at and `client_secret` could not be encrypted on write.

ListIdentityProviders is deliberately readable without credentials: the login
page renders one button per configured provider before the visitor has a
session. It never returns a secret, so a provider&#39;s non-secret half (auth URL,
client id, scopes, mapping) is what an anonymous caller can see.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetIdentityProvider | [GetIdentityProviderRequest](#metaxisdata-v1-GetIdentityProviderRequest) | [IdentityProvider](#metaxisdata-v1-IdentityProvider) | Get an identity provider, including the non-secret half of its config. |
| ListIdentityProviders | [ListIdentityProvidersRequest](#metaxisdata-v1-ListIdentityProvidersRequest) | [ListIdentityProvidersResponse](#metaxisdata-v1-ListIdentityProvidersResponse) | List every configured identity provider. Public so the login page can render the enabled SSO targets without credentials.

The `permission` annotation is kept beside `allow_without_credential`, as on `SettingService.GetWorkspaceProfileSetting`: the latter wins in the interceptor, and the annotation is what records the permission this read belongs to in the catalog. |
| CreateIdentityProvider | [CreateIdentityProviderRequest](#metaxisdata-v1-CreateIdentityProviderRequest) | [IdentityProvider](#metaxisdata-v1-IdentityProvider) | Create an identity provider. The id becomes the final segment of the resource name and is immutable, so it is derived from the title by the client and checked here. |
| UpdateIdentityProvider | [UpdateIdentityProviderRequest](#metaxisdata-v1-UpdateIdentityProviderRequest) | [IdentityProvider](#metaxisdata-v1-IdentityProvider) | Update an identity provider. Only title, domain and config are mutable; the resource name is not. An empty secret in the config means &#34;keep the stored one&#34;, because the read path never hands the stored secret back. |
| GetFeishuLinkPreviewStatus | [GetFeishuLinkPreviewStatusRequest](#metaxisdata-v1-GetFeishuLinkPreviewStatusRequest) | [FeishuLinkPreviewStatus](#metaxisdata-v1-FeishuLinkPreviewStatus) | Get the process-local link-preview runtime state of a Feishu identity provider: whether its preview long connection is established, the last connection error, and the last url.preview.get callback it handled. This is operational status, not configuration; it resets when the server restarts and is served by the replica handling the request. |
| DeleteIdentityProvider | [DeleteIdentityProviderRequest](#metaxisdata-v1-DeleteIdentityProviderRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Delete an identity provider.

Accounts bound to it keep their binding rows but can no longer sign in through it: the binding records the subject the provider assigned, which no longer resolves to a configured provider. Re-creating the provider with the same id makes those accounts reachable again, which is why the id matters. |
| StartIdentityProviderTest | [StartIdentityProviderTestRequest](#metaxisdata-v1-StartIdentityProviderTestRequest) | [StartOAuthResponse](#metaxisdata-v1-StartOAuthResponse) | StartIdentityProviderTest starts a real authorization-code exchange against a stored provider. The callback is the normal CompleteOAuth flow, whose test outcome reports the resolved identity without changing the administrator&#39;s session. The stored client secret is used server-side; the browser never sees it. The same `{external_url}/oauth/callback` redirect URI is reused, so no extra callback has to be registered with the provider. |

 



<a name="v1_lineage_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/lineage_service.proto



<a name="metaxisdata-v1-AnalysisScope"></a>

### AnalysisScope
AnalysisScope is one resolution context for a SQL statement: a named database
(MySQL family) or schema (PostgreSQL-like). `name` is an opaque
caller-supplied label that is echoed back so results can be attributed; the
server attaches no meaning to it.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  |  |
| guid | [string](#string) |  | The metadata GUID of the database or schema the statement is resolved against, e.g. &#34;instance_1;db2&#34; or &#34;instance_1;db2;public&#34;. It only supplies the default instance/database/schema for unqualified names; the existence of the database or schema is not validated. |






<a name="metaxisdata-v1-AnalyzeSQLDiagnostic"></a>

### AnalyzeSQLDiagnostic
AnalyzeSQLDiagnostic is one thing an analysis could not represent.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| category | [DiagnosticCategory](#metaxisdata-v1-DiagnosticCategory) |  |  |
| subject | [string](#string) |  | What the diagnostic is about, the way the analyzer names it: the statement or clause shape it does not model (&#34;MERGE&#34;, &#34;WITH before INSERT&#34;), or the clause a reference was written in (&#34;a CTE body&#34;). |
| reference | [string](#string) |  | The identifier a reference diagnostic could not resolve, written the way the SQL writes it (&#34;t.c&#34;, &#34;t&#34;, &#34;c&#34;). Empty when the diagnostic is about a shape. |
| detail | [string](#string) |  | The cause, for a diagnostic that needs one: the parser defect behind a skipped clause, or the catalog error behind a degraded lookup. |






<a name="metaxisdata-v1-AnalyzeSQLRelation"></a>

### AnalyzeSQLRelation



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| source_guid | [string](#string) |  | The table-level GUID of the source column, with instance/database/schema filled in from the scope. It is reported even when the object is not in the metadata registry. |
| source_column | [string](#string) |  |  |
| source_type | [MetaType](#metaxisdata-v1-MetaType) |  | TABLE/VIEW/... when the object is found in the metadata registry. |
| target_guid | [string](#string) |  | Empty when the target is a synthetic object that only exists inside the statement (the result of a bare SELECT, a CTE, a subquery). In that case target_column is the output alias of the query and is_temp is true. |
| target_column | [string](#string) |  |  |
| target_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| relation_type | [RelationType](#metaxisdata-v1-RelationType) |  |  |
| transformations | [Transformation](#metaxisdata-v1-Transformation) | repeated |  |
| is_temp | [bool](#bool) |  |  |






<a name="metaxisdata-v1-AnalyzeSQLRequest"></a>

### AnalyzeSQLRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| scopes | [AnalysisScope](#metaxisdata-v1-AnalysisScope) | repeated | The scopes to resolve the statement against, at most 10. The statement is analyzed once per scope, independently: the scopes may live on different instances and even different engines, and their results are not merged. Selecting several scopes does not discover cross-scope relations that are absent from the metadata. |
| sql_text | [string](#string) |  | The SQL statement to analyze. |






<a name="metaxisdata-v1-AnalyzeSQLResponse"></a>

### AnalyzeSQLResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| results | [AnalyzeSQLResult](#metaxisdata-v1-AnalyzeSQLResult) | repeated | One result per requested scope, in the same order. |
| warnings | [string](#string) | repeated | Warnings that apply to the request as a whole. |






<a name="metaxisdata-v1-AnalyzeSQLResult"></a>

### AnalyzeSQLResult



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| scope_name | [string](#string) |  | The scope name from the request, echoed back. |
| scope_guid | [string](#string) |  |  |
| relations | [AnalyzeSQLRelation](#metaxisdata-v1-AnalyzeSQLRelation) | repeated |  |
| warnings | [string](#string) | repeated | Warnings that only affect this scope, such as an engine without a lineage analyzer. They never fail the whole request. |
| diagnostics | [AnalyzeSQLDiagnostic](#metaxisdata-v1-AnalyzeSQLDiagnostic) | repeated | What the analysis could not represent. relations is everything it did resolve; a diagnostic says why an edge may be missing, which the relations alone cannot say. An analyzer that cannot parse the statement is not reported here: that fails the scope instead. |
| omitted_diagnostic_count | [int32](#int32) |  | How many diagnostics the server&#39;s per-analysis bound left out, so a caller can tell a complete list from a truncated one. |






<a name="metaxisdata-v1-ExternalDatasetInfo"></a>

### ExternalDatasetInfo
ExternalDatasetInfo provides metadata for a dataset outside of managed instances.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| guid | [string](#string) |  |  |
| namespace | [string](#string) |  | The OpenLineage namespace, e.g. &#34;postgres://host:5432&#34;. |
| name | [string](#string) |  | The dataset name, e.g. &#34;db.schema.table&#34; or &#34;s3://bucket/path&#34;. |
| dataset_type | [string](#string) |  | The dataset type, e.g. &#34;s3&#34;, &#34;kafka&#34;, &#34;database&#34;. |






<a name="metaxisdata-v1-GetLineageCountsRequest"></a>

### GetLineageCountsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| guids | [string](#string) | repeated | The metadata GUIDs to count for, at most 1000. A GUID the registry has no relations for is reported with zero counts rather than failing the batch. |






<a name="metaxisdata-v1-GetLineageCountsResponse"></a>

### GetLineageCountsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| counts | [LineageCount](#metaxisdata-v1-LineageCount) | repeated | One entry per distinct requested GUID, in the order first requested. |






<a name="metaxisdata-v1-GetLineageForContextRequest"></a>

### GetLineageForContextRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| guid | [string](#string) |  | The global unique id for metadata view: &#34;instance_1;db2;schema3;view1&#34; |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| page_size | [int32](#int32) |  | The maximum number of relations to return. The service may return fewer than this value. If unspecified, at most 500 relations are returned. The maximum value is 5000; values above 5000 will be coerced to 5000. |
| page_token | [string](#string) |  | A page token, received from a previous `GetLineageForContext` call. Provide this to retrieve the subsequent page.

When paginating, all other parameters provided to `GetLineageForContext` must match the call that provided the page token. |






<a name="metaxisdata-v1-GetLineageForContextResponse"></a>

### GetLineageForContextResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| relations | [LineageRelation](#metaxisdata-v1-LineageRelation) | repeated | The list of lineage relations for the given metadata. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="metaxisdata-v1-GetLineageGraphRequest"></a>

### GetLineageGraphRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| guid | [string](#string) |  | The global unique id for metadata table: &#34;instance_1;db2;schema3;table4&#34; |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| lineage_type | [LineageType](#metaxisdata-v1-LineageType) |  | Which direction to walk: SOURCE looks upstream only, TARGET downstream only, and leaving it unset walks both. |
| depth | [int32](#int32) |  | How many hops to expand, 1 to 10. Defaults to 3. |






<a name="metaxisdata-v1-GetLineageGraphResponse"></a>

### GetLineageGraphResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| root_guid | [string](#string) |  |  |
| nodes | [LineageNode](#metaxisdata-v1-LineageNode) | repeated | The table-, view- and dataset-level objects in the graph. |
| edges | [LineageRelation](#metaxisdata-v1-LineageRelation) | repeated | The column-level edges between those objects. |
| external_datasets | [ExternalDatasetInfo](#metaxisdata-v1-ExternalDatasetInfo) | repeated | Metadata for external datasets referenced in the edges. |
| depth_reached | [int32](#int32) |  | The number of hops actually expanded. |
| truncated | [bool](#bool) |  | Whether a node, edge or time budget stopped the expansion early. |
| openlineage_sources | [OpenLineageSourceInfo](#metaxisdata-v1-OpenLineageSourceInfo) | repeated | The OpenLineage integrations of the jobs and runs in the graph. |






<a name="metaxisdata-v1-GetLineageRequest"></a>

### GetLineageRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| guid | [string](#string) |  | The global unique id for metadata table: &#34;instance_1;db2;schema3;table4&#34; |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| lineage_type | [LineageType](#metaxisdata-v1-LineageType) |  | The lineage type to query, source or target. If not specified, both source and target lineage will be returned. |
| page_size | [int32](#int32) |  | The maximum number of relations to return. The service may return fewer than this value. page_size applies to relations_source and relations_target separately. If unspecified, at most 500 relations are returned per list. The maximum value is 5000; values above 5000 will be coerced to 5000. |
| page_token | [string](#string) |  | A page token, received from a previous `GetLineage` call. Provide this to retrieve the subsequent page.

When paginating, all other parameters provided to `GetLineage` must match the call that provided the page token. |






<a name="metaxisdata-v1-GetLineageResponse"></a>

### GetLineageResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| relations_source | [LineageRelation](#metaxisdata-v1-LineageRelation) | repeated | The list of lineage relations for the given metadata. |
| relations_target | [LineageRelation](#metaxisdata-v1-LineageRelation) | repeated |  |
| external_datasets | [ExternalDatasetInfo](#metaxisdata-v1-ExternalDatasetInfo) | repeated | Metadata for external datasets referenced in the lineage relations. |
| next_page_token | [string](#string) |  | A token, which can be sent as `page_token` to retrieve the next page. If this field is omitted, there are no subsequent pages. |
| openlineage_sources | [OpenLineageSourceInfo](#metaxisdata-v1-OpenLineageSourceInfo) | repeated | The OpenLineage integrations of the jobs and runs referenced by the relations, so a client can label them by tool instead of by protocol. |






<a name="metaxisdata-v1-LineageCount"></a>

### LineageCount
LineageCount is one object&#39;s degree in the stored graph, at table level: how
many distinct objects its column-level relations connect it to. The count is
of objects, not of relations, so two tables joined on five columns are one
upstream object rather than five.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| guid | [string](#string) |  |  |
| upstream_count | [int32](#int32) |  |  |
| downstream_count | [int32](#int32) |  |  |






<a name="metaxisdata-v1-LineageNode"></a>

### LineageNode
LineageNode is one object in the multi-level graph. Only column-level edges
are stored, so the table-level relations are the collapse of those edges: an
object whose definition yields no column-level relation at all (for example a
bare `SELECT count(*)`, or an object that was never synced) does not appear.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| guid | [string](#string) |  |  |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| name | [string](#string) |  | The object name; the dataset name for an external dataset. |
| database | [string](#string) |  |  |
| schema | [string](#string) |  |  |
| instance_id | [string](#string) |  |  |
| distance | [int32](#int32) |  | Hops from the root: negative upstream, positive downstream. |






<a name="metaxisdata-v1-LineageRelation"></a>

### LineageRelation



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [int64](#int64) |  |  |
| meta_guid | [string](#string) |  |  |
| meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| source_guid | [string](#string) |  |  |
| source_column | [string](#string) |  |  |
| source_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| target_guid | [string](#string) |  |  |
| target_column | [string](#string) |  |  |
| target_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| relation_type | [RelationType](#metaxisdata-v1-RelationType) |  |  |
| transformations | [Transformation](#metaxisdata-v1-Transformation) | repeated |  |
| updated_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="metaxisdata-v1-OpenLineageSourceInfo"></a>

### OpenLineageSourceInfo
OpenLineageSourceInfo names the integration behind an OpenLineage job or run
GUID. A GUID without an entry falls back to the OpenLineage name.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| guid | [string](#string) |  |  |
| integration | [string](#string) |  | The integration the OpenLineage event declared, e.g. &#34;AIRFLOW&#34;, &#34;DBT&#34; or &#34;FLINK&#34;. |






<a name="metaxisdata-v1-Transformation"></a>

### Transformation
Transformation describes one step of how a source column becomes a target
column, derived from the view&#39;s SQL.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| operation | [string](#string) |  | The transformation kind: DELETE, UNION, PROJECT, FUNCTION, AGGREGATE, WINDOW, OPERATOR or CASE. |
| expression | [string](#string) |  | The text representation of the expression (most kinds). |
| function_name | [string](#string) |  | The function name (FUNCTION, AGGREGATE, WINDOW). |
| arguments | [string](#string) | repeated | The function arguments (FUNCTION). |
| group_keys | [string](#string) | repeated | The GROUP BY keys (AGGREGATE). |
| partition_by | [string](#string) | repeated | The PARTITION BY columns (WINDOW). |
| order_by | [string](#string) | repeated | The ORDER BY columns (WINDOW). |
| op_type | [string](#string) |  | The operator type, e.g. &#34;&#43;&#34;, &#34;=&#34; (OPERATOR). |
| condition | [string](#string) |  | The WHERE condition (DELETE). |
| all | [bool](#bool) |  | Whether a set operation keeps duplicate rows: true for UNION ALL, INTERSECT ALL and EXCEPT ALL, false for their plain forms (UNION, INTERSECT, EXCEPT). |





 


<a name="metaxisdata-v1-DiagnosticCategory"></a>

### DiagnosticCategory
DiagnosticCategory classifies what an analysis could not represent. The
categories call for different action: a shape the analyzer does not model is a
coverage gap in the analyzer, while a reference that does not resolve is
usually the SQL naming something the analyzer cannot see.

| Name | Number | Description |
| ---- | ------ | ----------- |
| DIAGNOSTIC_CATEGORY_UNSPECIFIED | 0 |  |
| DIAGNOSTIC_CATEGORY_NOT_MODELLED | 1 | A statement or clause shape the analyzer does not model yet. |
| DIAGNOSTIC_CATEGORY_UNRESOLVED_REFERENCE | 2 | A reference that resolved to nothing. |
| DIAGNOSTIC_CATEGORY_AMBIGUOUS_REFERENCE | 3 | A reference a single-valued position could not choose between, which is an unqualified name several relations in scope own. |
| DIAGNOSTIC_CATEGORY_CATALOG_UNAVAILABLE | 4 | A metadata lookup that failed. The analysis carried on with the relation&#39;s columns unknown, so its edges are degraded rather than complete. |



<a name="metaxisdata-v1-LineageType"></a>

### LineageType


| Name | Number | Description |
| ---- | ------ | ----------- |
| LINEAGE_TYPE_UNSPECIFIED | 0 |  |
| SOURCE | 1 |  |
| TARGET | 2 |  |



<a name="metaxisdata-v1-RelationType"></a>

### RelationType


| Name | Number | Description |
| ---- | ------ | ----------- |
| RELATION_TYPE_UNSPECIFIED | 0 |  |
| DIRECT | 1 | DIRECT means the source column is directly used in the target column without transformation. For example: select source_column as target_column from table. |
| INDIRECT | 2 | INDIRECT means the source column is used in the target column with transformation. For example: select concat(source_column, &#39;abc&#39;) as target_column |
| JOIN | 3 | JOIN means the source column is a join key: it decides which rows the target receives without its value reaching the target column. The target column is empty, because the influence is on the rows rather than on one column. |
| GROUP | 4 | GROUP means the source column was aggregated into the target column. For example: select count(source_column) as target_column from table |
| UNION | 5 | UNION, INTERSECT and EXCEPT mean the source column is one arm of the set operation that produced the target column. |
| INTERSECT | 6 |  |
| EXCEPT | 7 |  |
| UNKNOWN | 8 | UNKNOWN is carried so a stored relation of an unrecognized kind round-trips. No analyzer produces it. |


 

 


<a name="metaxisdata-v1-LineageService"></a>

### LineageService


| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetLineage | [GetLineageRequest](#metaxisdata-v1-GetLineageRequest) | [GetLineageResponse](#metaxisdata-v1-GetLineageResponse) | GetLineage returns the lineage relations for the given metadata. The lineage relations can be either source lineage or target lineage, depending on the lineage_type specified in the request. If lineage_type is not specified, both source and target lineage will be returned. |
| GetLineageCounts | [GetLineageCountsRequest](#metaxisdata-v1-GetLineageCountsRequest) | [GetLineageCountsResponse](#metaxisdata-v1-GetLineageCountsResponse) | GetLineageCounts returns how many distinct objects each requested object has upstream and downstream. A node&#39;s degree cannot be read off its neighbours&#39; relations, so a graph that labels every node it draws would otherwise cost one GetLineage per node; this answers a whole set from two aggregates. Only the counts are returned, never the relations themselves. |
| GetLineageForContext | [GetLineageForContextRequest](#metaxisdata-v1-GetLineageForContextRequest) | [GetLineageForContextResponse](#metaxisdata-v1-GetLineageForContextResponse) | GetLineageForContext retrieves the field-level lineage graph derived from a specific SQL context (e.g., view, stored procedure). |
| AnalyzeSQL | [AnalyzeSQLRequest](#metaxisdata-v1-AnalyzeSQLRequest) | [AnalyzeSQLResponse](#metaxisdata-v1-AnalyzeSQLResponse) | AnalyzeSQL parses an arbitrary SQL statement and returns its column-level relations, resolved against one or more analysis scopes. The analysis is stateless: nothing is persisted and no lineage runner is triggered, so the result describes this statement only and is not part of the stored graph. |
| GetLineageGraph | [GetLineageGraphRequest](#metaxisdata-v1-GetLineageGraphRequest) | [GetLineageGraphResponse](#metaxisdata-v1-GetLineageGraphResponse) | GetLineageGraph returns the multi-level lineage graph around one metadata object in a single call, instead of expanding it one hop at a time with GetLineage. |

 



<a name="v1_notification_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/notification_service.proto



<a name="metaxisdata-v1-BatchMarkNotificationsReadRequest"></a>

### BatchMarkNotificationsReadRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| names | [string](#string) | repeated | Format: workspaces/{workspace}/notifications/{id} |






<a name="metaxisdata-v1-CreateNotificationChannelRequest"></a>

### CreateNotificationChannelRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace} |
| channel | [NotificationChannel](#metaxisdata-v1-NotificationChannel) |  |  |
| secret | [NotificationChannelSecret](#metaxisdata-v1-NotificationChannelSecret) |  |  |






<a name="metaxisdata-v1-CreateNotificationRouteRequest"></a>

### CreateNotificationRouteRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace} |
| route | [NotificationRoute](#metaxisdata-v1-NotificationRoute) |  |  |






<a name="metaxisdata-v1-DataQualityDetail"></a>

### DataQualityDetail
DataQualityDetail reports one data quality event. The message carries facts
only; the client renders the localized sentence from the kind and these fields.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| kind | [DataQualityNotificationKind](#metaxisdata-v1-DataQualityNotificationKind) |  |  |
| rule | [string](#string) |  | Format: workspaces/{workspace}/qualityRules/{quality_rule} |
| rule_title | [string](#string) |  |  |
| target_guid | [string](#string) |  | The registry GUID of the rule&#39;s target. |
| target_path | [string](#string) |  | The display path: instance/database/schema/table[.column]. |
| from_status | [QualityStatus](#metaxisdata-v1-QualityStatus) |  |  |
| to_status | [QualityStatus](#metaxisdata-v1-QualityStatus) |  |  |
| severity | [QualitySeverity](#metaxisdata-v1-QualitySeverity) |  |  |
| observed_value | [double](#double) |  | The observed value and its unit (&#34;rows&#34;, &#34;%&#34;, &#34;s&#34;, &#34;timestamp&#34;). |
| observed_unit | [string](#string) |  |  |
| issue | [string](#string) |  | Format: workspaces/{workspace}/qualityIssues/{quality_issue} |
| execution | [string](#string) |  | Format: workspaces/{workspace}/qualityExecutions/{quality_execution} |
| failed_rows | [int64](#int64) |  |  |
| total_rows | [int64](#int64) |  |  |
| error_code | [string](#string) |  | The machine-readable failure class for EXECUTION_FAILED. |
| failed_rule_count | [int32](#int32) |  | The tallies a STORM_SUMMARY merged. |
| total_rule_count | [int32](#int32) |  |  |
| instance | [string](#string) |  | The instance whose dispatch batch the summary describes. Format: instances/{instance}. Empty for the per-execution kinds. |






<a name="metaxisdata-v1-DeleteNotificationChannelRequest"></a>

### DeleteNotificationChannelRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/notificationChannels/{notification_channel} |






<a name="metaxisdata-v1-DeleteNotificationRequest"></a>

### DeleteNotificationRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/notifications/{id} |






<a name="metaxisdata-v1-DeleteNotificationRouteRequest"></a>

### DeleteNotificationRouteRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/notificationRoutes/{notification_route} |






<a name="metaxisdata-v1-DingTalkChannelConfig"></a>

### DingTalkChannelConfig



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| sign | [bool](#bool) |  | Whether the robot request is signed with the channel&#39;s signing secret. |






<a name="metaxisdata-v1-EmailChannelConfig"></a>

### EmailChannelConfig
EmailChannelConfig decides who receives the email for an event.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| addresses | [string](#string) | repeated | Addresses that receive every event the channel subscribes to, for example a team or on-call list. |
| include_audience | [bool](#bool) |  | Whether the people the event concerns also receive the email: the rule&#39;s owner, the initiator of a sync operation, or the workspace administrators for an event that concerns nobody in particular. At least one address or this flag is required. |






<a name="metaxisdata-v1-FeishuChannelConfig"></a>

### FeishuChannelConfig



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| sign | [bool](#bool) |  | Whether the bot request is signed with the channel&#39;s signing secret. |






<a name="metaxisdata-v1-GetNotificationChannelRequest"></a>

### GetNotificationChannelRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/notificationChannels/{notification_channel} |






<a name="metaxisdata-v1-GetNotificationRouteRequest"></a>

### GetNotificationRouteRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/notificationRoutes/{notification_route} |






<a name="metaxisdata-v1-GetUnreadNotificationCountRequest"></a>

### GetUnreadNotificationCountRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |






<a name="metaxisdata-v1-GetUnreadNotificationCountResponse"></a>

### GetUnreadNotificationCountResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| unread_count | [int32](#int32) |  |  |
| unseen_count | [int32](#int32) |  | The subset of unread_count written after the caller last opened the inbox. This is the number the badge shows: opening the inbox clears it without marking anything read, so an unread message stays unread until it is clicked. |






<a name="metaxisdata-v1-KeepAlive"></a>

### KeepAlive
KeepAlive is the notification stream&#39;s heartbeat. It carries no data.






<a name="metaxisdata-v1-ListNotificationChannelsRequest"></a>

### ListNotificationChannelsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace} |






<a name="metaxisdata-v1-ListNotificationChannelsResponse"></a>

### ListNotificationChannelsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| notification_channels | [NotificationChannel](#metaxisdata-v1-NotificationChannel) | repeated |  |






<a name="metaxisdata-v1-ListNotificationDeliveriesRequest"></a>

### ListNotificationDeliveriesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace} |
| channel | [string](#string) |  | Optional channel filter. Format: workspaces/{workspace}/notificationChannels/{notification_channel} |
| state | [NotificationDeliveryState](#metaxisdata-v1-NotificationDeliveryState) |  |  |
| page_size | [int32](#int32) |  | Default 50, maximum 1000. |
| page_token | [string](#string) |  | The token from the previous response; a follow-up keeps the page size the token was issued with when page_size is unset. |






<a name="metaxisdata-v1-ListNotificationDeliveriesResponse"></a>

### ListNotificationDeliveriesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| notification_deliveries | [NotificationDelivery](#metaxisdata-v1-NotificationDelivery) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListNotificationRoutesRequest"></a>

### ListNotificationRoutesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace} |






<a name="metaxisdata-v1-ListNotificationRoutesResponse"></a>

### ListNotificationRoutesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| notification_routes | [NotificationRoute](#metaxisdata-v1-NotificationRoute) | repeated |  |






<a name="metaxisdata-v1-ListNotificationsRequest"></a>

### ListNotificationsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |
| page_size | [int32](#int32) |  | The maximum number of notifications to return. If unspecified, at most 50 are returned. The maximum value is 1000; values above 1000 are coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous ListNotifications call. Provide this to retrieve the subsequent page. |
| unread_only | [bool](#bool) |  | Return only unread notifications. |






<a name="metaxisdata-v1-ListNotificationsResponse"></a>

### ListNotificationsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| notifications | [Notification](#metaxisdata-v1-Notification) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-MarkAllNotificationsReadRequest"></a>

### MarkAllNotificationsReadRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |






<a name="metaxisdata-v1-MarkNotificationsSeenRequest"></a>

### MarkNotificationsSeenRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |






<a name="metaxisdata-v1-Notification"></a>

### Notification
Notification is one in-app message for one recipient.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/notifications/{id} |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| type | [NotificationType](#metaxisdata-v1-NotificationType) |  |  |
| severity | [NotificationSeverity](#metaxisdata-v1-NotificationSeverity) |  |  |
| read_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the recipient read it. Unset means unread. |
| schema_sync | [SchemaSyncDetail](#metaxisdata-v1-SchemaSyncDetail) |  |  |
| openlineage | [OpenLineageDetail](#metaxisdata-v1-OpenLineageDetail) |  |  |
| data_quality | [DataQualityDetail](#metaxisdata-v1-DataQualityDetail) |  |  |
| quality_agent_ask | [QualityAgentAskDetail](#metaxisdata-v1-QualityAgentAskDetail) |  |  |
| report | [ReportDetail](#metaxisdata-v1-ReportDetail) |  |  |
| quality_agent_ownership | [QualityAgentOwnershipDetail](#metaxisdata-v1-QualityAgentOwnershipDetail) |  |  |
| quality_agent_group_binding | [QualityAgentGroupBindingDetail](#metaxisdata-v1-QualityAgentGroupBindingDetail) |  |  |
| quality_agent_action_approval | [QualityAgentActionApprovalDetail](#metaxisdata-v1-QualityAgentActionApprovalDetail) |  |  |






<a name="metaxisdata-v1-NotificationChannel"></a>

### NotificationChannel
NotificationChannel is one configured outbound destination. The credential is
write-only: reads report only whether one is stored.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/notificationChannels/{notification_channel} |
| display_name | [string](#string) |  | The administrator-facing name, for example &#34;Data quality on-call&#34;. |
| kind | [NotificationChannelKind](#metaxisdata-v1-NotificationChannelKind) |  |  |
| enabled | [bool](#bool) |  | A disabled channel is kept but receives no new deliveries. |
| event_types | [NotificationType](#metaxisdata-v1-NotificationType) | repeated | The notification types this channel subscribes to. Empty means every type, with one exception: the data quality digest is opt-in and is delivered only to a channel that names NOTIFICATION_TYPE_DATA_QUALITY_DIGEST explicitly, because it is a periodic workspace summary rather than an event and existing channels predate it. |
| min_severity | [NotificationSeverity](#metaxisdata-v1-NotificationSeverity) |  | The lowest severity this channel delivers. UNSPECIFIED means every severity. |
| language | [string](#string) |  | BCP-47 tag the outbound text is written in. Empty means the server default. |
| config | [NotificationChannelConfig](#metaxisdata-v1-NotificationChannelConfig) |  | The kind&#39;s configuration. The oneof case must match kind and cannot change: the kind is immutable, and a config of another case has no delivery path. |
| secret_set | [bool](#bool) |  | Whether a credential is stored. The credential itself is never returned. |
| bypass_quiet_hours | [bool](#bool) |  | Whether the channel ignores the workspace quiet-hours schedule. An on-call channel that must page during a maintenance window sets it. |
| routed_only | [bool](#bool) |  | Whether the channel receives only events a routing rule selected. A team channel sets it so it does not also receive every event its subscription filter would otherwise admit. |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| update_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="metaxisdata-v1-NotificationChannelConfig"></a>

### NotificationChannelConfig



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| webhook | [WebhookChannelConfig](#metaxisdata-v1-WebhookChannelConfig) |  |  |
| dingtalk | [DingTalkChannelConfig](#metaxisdata-v1-DingTalkChannelConfig) |  |  |
| wecom | [WeComChannelConfig](#metaxisdata-v1-WeComChannelConfig) |  |  |
| feishu | [FeishuChannelConfig](#metaxisdata-v1-FeishuChannelConfig) |  |  |
| email | [EmailChannelConfig](#metaxisdata-v1-EmailChannelConfig) |  |  |






<a name="metaxisdata-v1-NotificationChannelSecret"></a>

### NotificationChannelSecret
NotificationChannelSecret is the write-only credential of a channel.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| endpoint | [string](#string) |  | The endpoint to POST to. Required when creating a webhook-like channel (webhook, DingTalk, WeCom or Feishu); an unset secret on update keeps the stored one. |
| signing_secret | [string](#string) |  | The signing key: the HMAC-SHA256 key of a webhook body, or the robot&#39;s signing secret. Required when the channel&#39;s config signs, and ignored otherwise. |






<a name="metaxisdata-v1-NotificationDelivery"></a>

### NotificationDelivery
NotificationDelivery is one outbound attempt at one notification event for one
channel. A failing event fans out to as many deliveries as channels it matched.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/notificationDeliveries/{notification_delivery}. The last segment is the row id. |
| channel | [string](#string) |  | Format: workspaces/{workspace}/notificationChannels/{notification_channel} |
| channel_name | [string](#string) |  | The channel display name as it was when the delivery was queued. |
| event_type | [NotificationType](#metaxisdata-v1-NotificationType) |  |  |
| severity | [NotificationSeverity](#metaxisdata-v1-NotificationSeverity) |  |  |
| state | [NotificationDeliveryState](#metaxisdata-v1-NotificationDeliveryState) |  |  |
| attempts | [int32](#int32) |  | How many automatic attempts were made. |
| last_error | [string](#string) |  | Why the last attempt failed. Empty unless it did. |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| next_attempt_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the next automatic attempt is due. Set while the delivery is PENDING or SENDING (where it is the lease deadline); unset for SENT and DEAD. |
| sent_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When it was delivered. Unset unless it was. |






<a name="metaxisdata-v1-NotificationEvent"></a>

### NotificationEvent



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| notification | [Notification](#metaxisdata-v1-Notification) |  |  |
| unread_count | [int32](#int32) | optional | The recipient&#39;s unread count after this notification was written. Absent when it could not be read, in which case the client asks for the count itself rather than showing a wrong number. |
| unseen_count | [int32](#int32) | optional | The recipient&#39;s unseen count after this notification was written — see GetUnreadNotificationCountResponse.unseen_count. Absent under the same condition as unread_count. |






<a name="metaxisdata-v1-NotificationRoute"></a>

### NotificationRoute
NotificationRoute is one owner/team routing rule. When an event&#39;s in-app
audience matches the rule, the rule&#39;s channels receive the event even if they
are routed_only; a channel that is not routed_only keeps receiving events from
its own subscription as before.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/notificationRoutes/{notification_route} |
| display_name | [string](#string) |  | The administrator-facing name, for example &#34;Data platform team&#34;. |
| enabled | [bool](#bool) |  | A disabled route selects no channel and keeps its configuration. |
| match | [NotificationRouteMatch](#metaxisdata-v1-NotificationRouteMatch) |  |  |
| channels | [string](#string) | repeated | The channels the route delivers to, as channel resource names. A deleted channel is ignored; the rule&#39;s other channels still receive the event. |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| update_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="metaxisdata-v1-NotificationRouteMatch"></a>

### NotificationRouteMatch
NotificationRouteMatch is who and what a route selects. An empty field is a
wildcard: a route with no event types, severity floor, owners and groups
selects every event. Routes never select the data quality digest: it is a
scheduled workspace summary with no audience to match.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| event_types | [NotificationType](#metaxisdata-v1-NotificationType) | repeated | The notification types this route selects. Empty means every type that has an in-app audience; the digest has none and is not routed. |
| min_severity | [NotificationSeverity](#metaxisdata-v1-NotificationSeverity) |  | The lowest severity this route selects. UNSPECIFIED means every severity. |
| owners | [string](#string) | repeated | Audience filters, as users/{user} resource names. Empty means any audience. |
| groups | [string](#string) | repeated | Audience filters, as group emails of IAM groups. Empty means any audience. |






<a name="metaxisdata-v1-OpenLineageDetail"></a>

### OpenLineageDetail
OpenLineageDetail reports an OpenLineage ingestion failure, or a dataset that
fell through to an external dataset.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| kind | [OpenLineageFailureKind](#metaxisdata-v1-OpenLineageFailureKind) |  |  |
| namespace | [string](#string) |  | The namespace named by the event. Empty when the event did not parse. |
| job | [string](#string) |  |  |
| run_id | [string](#string) |  |  |
| dataset | [string](#string) |  | The dataset that did not resolve. Only set for NAMESPACE_UNMAPPED. |
| api_key | [string](#string) |  | The masked identifier of the ingestion key that submitted the request, never the key itself. |
| received_count | [int32](#int32) |  | How many events the request carried and how many of them failed. |
| failed_count | [int32](#int32) |  |  |
| error | [string](#string) |  |  |






<a name="metaxisdata-v1-QualityAgentActionApprovalDetail"></a>

### QualityAgentActionApprovalDetail
QualityAgentActionApprovalDetail tells an agent owner that a frozen action
plan waits for a decision.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| agent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent} |
| agent_name | [string](#string) |  |  |
| approval | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent}/actionApprovals/{approval} |
| conversation_title | [string](#string) |  |  |
| action | [string](#string) |  | run_check, repair_check, control_check or adopt_pending_drafts. |
| summary | [string](#string) |  |  |
| requester_name | [string](#string) |  |  |
| expires_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="metaxisdata-v1-QualityAgentAskDetail"></a>

### QualityAgentAskDetail
QualityAgentAskDetail reports one owner-facing question from the lead. The client
renders the prose; the server stores only identities and the bounded text.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| agent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent} |
| ask | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentAsks/{quality_agent_ask} |
| kind | [int32](#int32) |  | 1 QUESTION, 2 ANOMALY, 3 APPROVAL (QualityAgentAskKind). |
| title | [string](#string) |  |  |
| question | [string](#string) |  |  |
| request_count | [int32](#int32) |  | How many subagent requests this question covers. |
| targets | [string](#string) | repeated | Display paths of the affected targets, bounded by the server. |
| options | [string](#string) | repeated | Option labels the question offered, bounded by the server. Empty for a free-text question. |






<a name="metaxisdata-v1-QualityAgentGroupBindingDetail"></a>

### QualityAgentGroupBindingDetail
QualityAgentGroupBindingDetail tells an agent owner that a group chat
binding needs a decision or was withdrawn. The client renders the prose from
state and reason; the server stores no sentences.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| agent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent} |
| agent_name | [string](#string) |  | The agent&#39;s display name. |
| group_binding | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent}/groupBindings/{group_binding} |
| chat_title | [string](#string) |  | The external group chat&#39;s title at the time of the notice; may be empty. |
| state | [string](#string) |  | pending, active, suspended or revoked. |
| reason | [string](#string) |  | awaiting_approval, approved, external, removed, dissolved, expired or suspended. |






<a name="metaxisdata-v1-QualityAgentOwnershipDetail"></a>

### QualityAgentOwnershipDetail
QualityAgentOwnershipDetail tells a member that an agent was handed to them.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| agent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{quality_agent} |
| agent_name | [string](#string) |  | The agent&#39;s display name at transfer time. |
| previous_owner_name | [string](#string) |  | The previous owner&#39;s display name; empty when there was none. |
| new_owner_name | [string](#string) |  | The new owner&#39;s display name. |






<a name="metaxisdata-v1-ReportDetail"></a>

### ReportDetail
ReportDetail reports one report activity. The client renders the sentence
from the kind and these fields; the server stores no prose.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| kind | [ReportNotificationKind](#metaxisdata-v1-ReportNotificationKind) |  |  |
| report | [string](#string) |  | Format: workspaces/{workspace}/reports/{report} |
| report_title | [string](#string) |  |  |
| actor_display_name | [string](#string) |  | The person whose action produced the notification, for display. |
| comment | [string](#string) |  | Format: workspaces/{workspace}/reports/{report}/comments/{comment}; empty for a share. |
| quoted_text | [string](#string) |  | A bounded excerpt of the anchored text. |
| resolved | [bool](#bool) |  | True when the thread was resolved rather than reopened. |






<a name="metaxisdata-v1-RetryNotificationDeliveryRequest"></a>

### RetryNotificationDeliveryRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/notificationDeliveries/{notification_delivery} |






<a name="metaxisdata-v1-SchemaSyncDetail"></a>

### SchemaSyncDetail
SchemaSyncDetail reports one sync operation: the instance metadata step plus
every database that operation queued.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| instance | [string](#string) |  | Format: instances/{instance} |
| instance_title | [string](#string) |  | The instance&#39;s display name, so the client can render the message without a second read. |
| trigger | [SyncTrigger](#metaxisdata-v1-SyncTrigger) |  |  |
| instance_error | [string](#string) |  | Why the instance metadata step failed. Empty when it succeeded. |
| databases | [SyncDatabaseResult](#metaxisdata-v1-SyncDatabaseResult) | repeated | The databases this message names, each with its outcome: the ones that failed or never reported for an instance-wide sync, and the database itself for a sync of one database. Successful databases are counted rather than listed. |
| succeeded_count | [int32](#int32) |  |  |
| failed_count | [int32](#int32) |  |  |
| unfinished_count | [int32](#int32) |  |  |






<a name="metaxisdata-v1-SubscribeNotificationsRequest"></a>

### SubscribeNotificationsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}. &#34;workspaces/-&#34; is the current workspace. |






<a name="metaxisdata-v1-SubscribeNotificationsResponse"></a>

### SubscribeNotificationsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| notification | [NotificationEvent](#metaxisdata-v1-NotificationEvent) |  | A notification written while the caller was connected. |
| keep_alive | [KeepAlive](#metaxisdata-v1-KeepAlive) |  | An empty message sent while nothing happens, so a proxy does not end an idle stream — nginx would after proxy_read_timeout, which is 60 seconds by default. The client ignores it. |






<a name="metaxisdata-v1-SyncDatabaseResult"></a>

### SyncDatabaseResult
SyncDatabaseResult is one database&#39;s outcome in a schema sync operation.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| database | [string](#string) |  | Format: instances/{instance}/databases/{database} |
| state | [SyncDatabaseState](#metaxisdata-v1-SyncDatabaseState) |  |  |
| error | [string](#string) |  | The sync error. Empty for UNFINISHED. |






<a name="metaxisdata-v1-TestNotificationChannelRequest"></a>

### TestNotificationChannelRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/notificationChannels/{notification_channel} |






<a name="metaxisdata-v1-TestNotificationChannelResponse"></a>

### TestNotificationChannelResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| response | [string](#string) |  | The endpoint&#39;s answer, trimmed for display. |






<a name="metaxisdata-v1-UpdateNotificationChannelRequest"></a>

### UpdateNotificationChannelRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| channel | [NotificationChannel](#metaxisdata-v1-NotificationChannel) |  |  |
| secret | [NotificationChannelSecret](#metaxisdata-v1-NotificationChannelSecret) |  |  |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  |  |






<a name="metaxisdata-v1-UpdateNotificationRouteRequest"></a>

### UpdateNotificationRouteRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| route | [NotificationRoute](#metaxisdata-v1-NotificationRoute) |  |  |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  |  |






<a name="metaxisdata-v1-WeComChannelConfig"></a>

### WeComChannelConfig
WeComChannelConfig has no options: the robot key is the endpoint&#39;s query.






<a name="metaxisdata-v1-WebhookChannelConfig"></a>

### WebhookChannelConfig



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| sign | [bool](#bool) |  | Whether the delivery body is signed with the channel&#39;s signing secret. |





 


<a name="metaxisdata-v1-DataQualityNotificationKind"></a>

### DataQualityNotificationKind
DataQualityNotificationKind is the event a data quality notification reports.

| Name | Number | Description |
| ---- | ------ | ----------- |
| DATA_QUALITY_NOTIFICATION_KIND_UNSPECIFIED | 0 |  |
| DATA_QUALITY_NOTIFICATION_KIND_ISSUE_OPENED | 1 | A rule started failing: an issue was opened. |
| DATA_QUALITY_NOTIFICATION_KIND_ISSUE_RECOVERED | 2 | A previously failing rule passes again: its issue resolved itself. |
| DATA_QUALITY_NOTIFICATION_KIND_EXECUTION_FAILED | 3 | A rule could not be executed at all. This is not a data failure. |
| DATA_QUALITY_NOTIFICATION_KIND_STORM_SUMMARY | 4 | One run failed so many rules that the individual messages were merged. |
| DATA_QUALITY_NOTIFICATION_KIND_TARGET_SCHEMA_CHANGED | 5 | A monitored target&#39;s structure changed since its checks were saved. It is a registry fact, not a data failure: the checks were written against a shape that has moved, so they are worth reviewing. The detail names the target and no rule, because one change is one event for every check on the target. |



<a name="metaxisdata-v1-NotificationChannelKind"></a>

### NotificationChannelKind
NotificationChannelKind is the protocol one outbound channel speaks. The kind
decides the config shape and which credential fields are required.

| Name | Number | Description |
| ---- | ------ | ----------- |
| NOTIFICATION_CHANNEL_KIND_UNSPECIFIED | 0 |  |
| NOTIFICATION_CHANNEL_KIND_WEBHOOK | 1 | A generic HTTP endpoint that receives the delivery JSON, optionally signed. |
| NOTIFICATION_CHANNEL_KIND_DINGTALK | 2 | A DingTalk group robot, optionally signed. |
| NOTIFICATION_CHANNEL_KIND_WECOM | 3 | A WeCom group robot. Its bot key is part of the endpoint. |
| NOTIFICATION_CHANNEL_KIND_FEISHU | 4 | A Feishu custom bot, optionally signed. |
| NOTIFICATION_CHANNEL_KIND_EMAIL | 5 | An email sent through the workspace email setting. |



<a name="metaxisdata-v1-NotificationDeliveryState"></a>

### NotificationDeliveryState
NotificationDeliveryState is the lifecycle of one outbound delivery.

| Name | Number | Description |
| ---- | ------ | ----------- |
| NOTIFICATION_DELIVERY_STATE_UNSPECIFIED | 0 |  |
| NOTIFICATION_DELIVERY_STATE_PENDING | 1 | Waiting for its next attempt, or for a retry an administrator asked for. |
| NOTIFICATION_DELIVERY_STATE_SENDING | 2 | Leased by a dispatcher. |
| NOTIFICATION_DELIVERY_STATE_SENT | 3 | Delivered. Terminal. |
| NOTIFICATION_DELIVERY_STATE_DEAD | 4 | Out of automatic attempts; an administrator can retry it. |



<a name="metaxisdata-v1-NotificationSeverity"></a>

### NotificationSeverity
NotificationSeverity ranks a notification for its recipient.

| Name | Number | Description |
| ---- | ------ | ----------- |
| NOTIFICATION_SEVERITY_UNSPECIFIED | 0 |  |
| NOTIFICATION_SEVERITY_INFO | 1 |  |
| NOTIFICATION_SEVERITY_WARNING | 2 |  |
| NOTIFICATION_SEVERITY_ERROR | 3 |  |



<a name="metaxisdata-v1-NotificationType"></a>

### NotificationType
NotificationType is what a notification is about. It selects which detail
message the notification carries.

| Name | Number | Description |
| ---- | ------ | ----------- |
| NOTIFICATION_TYPE_UNSPECIFIED | 0 |  |
| NOTIFICATION_TYPE_SCHEMA_SYNC | 1 | The outcome of one schema sync operation. |
| NOTIFICATION_TYPE_OPENLINEAGE | 2 | An OpenLineage ingestion failure, or a dataset that could not be matched to a registered instance. |
| NOTIFICATION_TYPE_DATA_QUALITY | 3 | A data quality rule opened, recovered, failed to execute, or failed in a storm that was merged into one summary. |
| NOTIFICATION_TYPE_DATA_QUALITY_DIGEST | 4 | The workspace&#39;s scheduled data quality digest: one summary of the period&#39;s executions, problems and owners. It has no in-app copy; only the outbound channels subscribed to this type receive it. |
| NOTIFICATION_TYPE_DATA_QUALITY_AGENT | 5 | A quality agent escalated a session or a proposal to its owner. |
| NOTIFICATION_TYPE_REPORT | 6 | A report was shared with the recipient, or somebody commented on, replied to or resolved a comment on a report the recipient can read. |
| NOTIFICATION_TYPE_QUALITY_AGENT_OWNERSHIP | 7 | A quality agent was transferred to the recipient as its new owner. |
| NOTIFICATION_TYPE_QUALITY_AGENT_GROUP_BINDING | 8 | A bound group chat is waiting for the agent owner&#39;s approval, or the agent&#39;s group access was suspended or revoked. |
| NOTIFICATION_TYPE_QUALITY_AGENT_ACTION_APPROVAL | 9 | A group member asked for a quality action; the agent owner must approve or deny the frozen plan. |



<a name="metaxisdata-v1-OpenLineageFailureKind"></a>

### OpenLineageFailureKind
OpenLineageFailureKind is why an OpenLineage request produced no lineage.

| Name | Number | Description |
| ---- | ------ | ----------- |
| OPENLINEAGE_FAILURE_KIND_UNSPECIFIED | 0 |  |
| OPENLINEAGE_FAILURE_KIND_INVALID_EVENT | 1 | The event could not be parsed, or crossed a per-event limit. |
| OPENLINEAGE_FAILURE_KIND_LIMIT_EXCEEDED | 2 | The request body or the batch crossed a transport limit. |
| OPENLINEAGE_FAILURE_KIND_SCOPE_MISMATCH | 3 | The event&#39;s namespace is not the one the ingestion key is scoped to. |
| OPENLINEAGE_FAILURE_KIND_PERSIST_FAILED | 4 | The event could not be persisted. |
| OPENLINEAGE_FAILURE_KIND_PROCESS_FAILED | 5 | The event was persisted but its lineage could not be derived. |
| OPENLINEAGE_FAILURE_KIND_NAMESPACE_UNMAPPED | 6 | The dataset matched no registered instance and was stored as an external dataset, so any lineage naming it points at something the registry does not describe. Check the instance&#39;s data source host and port, or add a namespace mapping. |



<a name="metaxisdata-v1-ReportNotificationKind"></a>

### ReportNotificationKind
ReportNotificationKind is the event a report notification reports.

| Name | Number | Description |
| ---- | ------ | ----------- |
| REPORT_NOTIFICATION_KIND_UNSPECIFIED | 0 |  |
| REPORT_NOTIFICATION_KIND_SHARED | 1 | The report was shared with the recipient. |
| REPORT_NOTIFICATION_KIND_COMMENTED | 2 | Somebody commented on a report the recipient owns or can manage. |
| REPORT_NOTIFICATION_KIND_REPLIED | 3 | Somebody replied to the recipient&#39;s comment. |
| REPORT_NOTIFICATION_KIND_RESOLVED | 4 | A thread the recipient took part in was resolved or reopened. |



<a name="metaxisdata-v1-SyncDatabaseState"></a>

### SyncDatabaseState
SyncDatabaseState is one database&#39;s outcome within a sync operation.

| Name | Number | Description |
| ---- | ------ | ----------- |
| SYNC_DATABASE_STATE_UNSPECIFIED | 0 |  |
| SYNC_DATABASE_STATE_SUCCEEDED | 1 |  |
| SYNC_DATABASE_STATE_FAILED | 2 |  |
| SYNC_DATABASE_STATE_UNFINISHED | 3 | The operation ended before this database produced a result, because its deadline passed or its instance disappeared. |



<a name="metaxisdata-v1-SyncTrigger"></a>

### SyncTrigger
SyncTrigger is what started the sync operation a notification reports.

| Name | Number | Description |
| ---- | ------ | ----------- |
| SYNC_TRIGGER_UNSPECIFIED | 0 |  |
| SYNC_TRIGGER_MANUAL | 1 | A user asked for it. The initiator is the recipient. |
| SYNC_TRIGGER_BACKGROUND | 2 | The periodic scan asked for it, so there is no initiator and the workspace administrators are the recipients. |


 

 


<a name="metaxisdata-v1-NotificationService"></a>

### NotificationService
NotificationService serves the caller&#39;s own in-app messages — the outcome of
a sync operation they asked for, and the ingestion failures a workspace
administrator needs to see — and the workspace&#39;s outbound delivery channels,
which administrators configure.

The inbox methods carry no (metaxisdata.v1.permission) annotation and none is
reachable without credentials: an inbox belongs to one principal, which the
workspace-scoped IAM catalog cannot express, so every handler scopes its query
by the authenticated caller&#39;s id, the same way UserService&#39;s self-service
paths do. The outbound methods are workspace configuration and carry the
settings permissions: reads use settings.get, writes, the test send and the
delivery retry use settings.update.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| ListNotifications | [ListNotificationsRequest](#metaxisdata-v1-ListNotificationsRequest) | [ListNotificationsResponse](#metaxisdata-v1-ListNotificationsResponse) | List the caller&#39;s notifications, newest first. |
| GetUnreadNotificationCount | [GetUnreadNotificationCountRequest](#metaxisdata-v1-GetUnreadNotificationCountRequest) | [GetUnreadNotificationCountResponse](#metaxisdata-v1-GetUnreadNotificationCountResponse) | Count the caller&#39;s unread notifications, and the subset of them written since the caller last opened the inbox. |
| MarkNotificationsSeen | [MarkNotificationsSeenRequest](#metaxisdata-v1-MarkNotificationsSeenRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Record that the caller has opened the inbox, which clears the badge. No notification is marked read: a message stays unread until it is clicked or the caller marks everything read. |
| BatchMarkNotificationsRead | [BatchMarkNotificationsReadRequest](#metaxisdata-v1-BatchMarkNotificationsReadRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Mark the named notifications read. Already-read notifications are left alone, so the call is idempotent. |
| MarkAllNotificationsRead | [MarkAllNotificationsReadRequest](#metaxisdata-v1-MarkAllNotificationsReadRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Mark every unread notification of the caller read. |
| DeleteNotification | [DeleteNotificationRequest](#metaxisdata-v1-DeleteNotificationRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Delete one of the caller&#39;s notifications. |
| SubscribeNotifications | [SubscribeNotificationsRequest](#metaxisdata-v1-SubscribeNotificationsRequest) | [SubscribeNotificationsResponse](#metaxisdata-v1-SubscribeNotificationsResponse) stream | Stream the caller&#39;s notifications as they are written, until the connection ends or the server ends it.

No (google.api.http) annotation: this is a server-streaming method, and the REST gateway cannot carry one — it answers &#34;streaming calls are not yet supported in the in-process transport&#34;, as the generated ExplainSQL gateway route does. The browser reaches the Connect endpoint directly, the way it does for ExplainSQL. |
| ListNotificationChannels | [ListNotificationChannelsRequest](#metaxisdata-v1-ListNotificationChannelsRequest) | [ListNotificationChannelsResponse](#metaxisdata-v1-ListNotificationChannelsResponse) | List the outbound channels administrators have configured. The list is not paginated: a workspace configures a handful of destinations, and the delivery path reads the whole set anyway. |
| GetNotificationChannel | [GetNotificationChannelRequest](#metaxisdata-v1-GetNotificationChannelRequest) | [NotificationChannel](#metaxisdata-v1-NotificationChannel) | Read one outbound channel. The credential is never returned. |
| CreateNotificationChannel | [CreateNotificationChannelRequest](#metaxisdata-v1-CreateNotificationChannelRequest) | [NotificationChannel](#metaxisdata-v1-NotificationChannel) | Create one outbound channel. The secret is write-only: it is encrypted before it is stored and is never returned. |
| UpdateNotificationChannel | [UpdateNotificationChannelRequest](#metaxisdata-v1-UpdateNotificationChannelRequest) | [NotificationChannel](#metaxisdata-v1-NotificationChannel) | Update one outbound channel. An omitted secret keeps the stored one; a present secret replaces it. |
| DeleteNotificationChannel | [DeleteNotificationChannelRequest](#metaxisdata-v1-DeleteNotificationChannelRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Delete one outbound channel and the deliveries still queued for it. |
| TestNotificationChannel | [TestNotificationChannelRequest](#metaxisdata-v1-TestNotificationChannelRequest) | [TestNotificationChannelResponse](#metaxisdata-v1-TestNotificationChannelResponse) | Post a test message through one stored channel and report what the endpoint answered. An email channel sends the message through the workspace SMTP setting instead, and its answer is empty. It queues no delivery and is not audited: it is a diagnostic probe that changes nothing, and the endpoint&#39;s answer is third-party text that does not belong in the permanent ledger. |
| ListNotificationDeliveries | [ListNotificationDeliveriesRequest](#metaxisdata-v1-ListNotificationDeliveriesRequest) | [ListNotificationDeliveriesResponse](#metaxisdata-v1-ListNotificationDeliveriesResponse) | List outbound deliveries, newest first, for administrators to diagnose a channel. |
| RetryNotificationDelivery | [RetryNotificationDeliveryRequest](#metaxisdata-v1-RetryNotificationDeliveryRequest) | [NotificationDelivery](#metaxisdata-v1-NotificationDelivery) | Requeue one delivery: a DEAD delivery becomes PENDING again and a delivered or waiting one is left as it is. |
| ListNotificationRoutes | [ListNotificationRoutesRequest](#metaxisdata-v1-ListNotificationRoutesRequest) | [ListNotificationRoutesResponse](#metaxisdata-v1-ListNotificationRoutesResponse) | List the owner/team routing rules. A route selects extra channels for the events whose in-app audience matches it. |
| GetNotificationRoute | [GetNotificationRouteRequest](#metaxisdata-v1-GetNotificationRouteRequest) | [NotificationRoute](#metaxisdata-v1-NotificationRoute) | Read one routing rule. |
| CreateNotificationRoute | [CreateNotificationRouteRequest](#metaxisdata-v1-CreateNotificationRouteRequest) | [NotificationRoute](#metaxisdata-v1-NotificationRoute) | Create one routing rule. |
| UpdateNotificationRoute | [UpdateNotificationRouteRequest](#metaxisdata-v1-UpdateNotificationRouteRequest) | [NotificationRoute](#metaxisdata-v1-NotificationRoute) | Update one routing rule: a masked update, or a full update of its mutable fields when the mask is empty. |
| DeleteNotificationRoute | [DeleteNotificationRouteRequest](#metaxisdata-v1-DeleteNotificationRouteRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Delete one routing rule. |

 



<a name="v1_oauth_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/oauth_service.proto



<a name="metaxisdata-v1-ApproveOAuthAuthorizationRequestRequest"></a>

### ApproveOAuthAuthorizationRequestRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: oauthAuthorizationRequests/{request_id} |
| approve | [bool](#bool) |  | approve records the decision; false denies the request. |






<a name="metaxisdata-v1-GetOAuthAuthorizationRequestRequest"></a>

### GetOAuthAuthorizationRequestRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the pending request. Format: oauthAuthorizationRequests/{request_id} |






<a name="metaxisdata-v1-OAuthAuthorizationRequest"></a>

### OAuthAuthorizationRequest
OAuthAuthorizationRequest is one pending OAuth 2.1 authorization request. It
is display-only: the server trusts nothing the consent page sends back except
the approve decision, and never exposes the authorization code, the PKCE
challenge or the client&#39;s polling state here.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: oauthAuthorizationRequests/{request_id} |
| client_name | [string](#string) |  | The client&#39;s self-reported name, as registered. It is not verified: it is shown so the user can tell clients apart, not relied upon. |
| redirect_uri | [string](#string) |  | Where the authorization code will be delivered. Shown in full so the user can recognise a redirect they did not expect. |
| resource | [string](#string) |  | The resource the client asked for, which must be this deployment&#39;s MCP endpoint. |
| scopes | [string](#string) | repeated | The scopes the client asked for. |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| expire_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| request_ip | [string](#string) |  | The source address the request came from, as the server sees it (it follows the trusted-proxy rules). |





 

 

 


<a name="metaxisdata-v1-OAuthService"></a>

### OAuthService
OAuthService serves the browser-facing half of the OAuth 2.1 authorization
server. The protocol endpoints themselves -- /oauth/authorize,
/oauth/authorize/complete, /oauth/token and /oauth/register -- are plain HTTP,
because OAuth clients do not speak ConnectRPC; this service carries only what
the SPA consent page needs.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetOAuthAuthorizationRequest | [GetOAuthAuthorizationRequestRequest](#metaxisdata-v1-GetOAuthAuthorizationRequestRequest) | [OAuthAuthorizationRequest](#metaxisdata-v1-OAuthAuthorizationRequest) | GetOAuthAuthorizationRequest returns one pending authorization request so the consent page can show what is being approved. The caller must be signed in; the request carries no permission annotation, like the device login confirmation it mirrors. Permissions required: None |
| ApproveOAuthAuthorizationRequest | [ApproveOAuthAuthorizationRequestRequest](#metaxisdata-v1-ApproveOAuthAuthorizationRequestRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | ApproveOAuthAuthorizationRequest records the signed-in user&#39;s decision. The approver becomes the identity the access token will be issued for. The browser then goes to /oauth/authorize/complete, which mints the authorization code and redirects it to the client, so the code never passes through an RPC response or through the page&#39;s own JavaScript. Permissions required: None |

 



<a name="v1_openlineage_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/openlineage_service.proto



<a name="metaxisdata-v1-APIKey"></a>

### APIKey



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the API key. Format: openlineage/apiKeys/{api_key} |
| masked_key | [string](#string) |  |  |
| description | [string](#string) |  |  |
| created_by | [string](#string) |  |  |
| created_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| last_used_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| revoked_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Non-empty only when the key is revoked. |
| scope_namespace | [string](#string) |  | The OpenLineage namespace this key may write to. Empty means the key is unscoped and may submit events for any namespace. Ingestion rejects an event whose job or dataset namespace differs from the scope. |






<a name="metaxisdata-v1-CreateAPIKeyRequest"></a>

### CreateAPIKeyRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| description | [string](#string) |  |  |
| scope_namespace | [string](#string) |  | Optional OpenLineage namespace to restrict the key to. Empty creates an unscoped key, which is what the previous behavior always did. |






<a name="metaxisdata-v1-CreateAPIKeyResponse"></a>

### CreateAPIKeyResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  | The plain-text API key. Only returned once at creation time. |
| api_key | [APIKey](#metaxisdata-v1-APIKey) |  |  |






<a name="metaxisdata-v1-CreateNamespaceMappingRequest"></a>

### CreateNamespaceMappingRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| mapping | [NamespaceMapping](#metaxisdata-v1-NamespaceMapping) |  | The mapping to create. The server assigns its resource ID. |






<a name="metaxisdata-v1-DeleteNamespaceMappingRequest"></a>

### DeleteNamespaceMappingRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the mapping to delete. Format: openlineage/namespaceMappings/{namespace_mapping} |






<a name="metaxisdata-v1-GetOpenLineageDatasetRequest"></a>

### GetOpenLineageDatasetRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| guid | [string](#string) |  |  |






<a name="metaxisdata-v1-GetOpenLineageRunRequest"></a>

### GetOpenLineageRunRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the run to retrieve. Format: openlineage/runs/{run} |






<a name="metaxisdata-v1-GetOpenLineageTaskRequest"></a>

### GetOpenLineageTaskRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the task to retrieve. Format: openlineage/tasks/{task} |






<a name="metaxisdata-v1-ListAPIKeysRequest"></a>

### ListAPIKeysRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page_size | [int32](#int32) |  | The maximum number of API keys to return. If unspecified, at most 50 are returned. The maximum value is 1000; values above 1000 are coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous ListAPIKeys call. Provide this to retrieve the subsequent page. |






<a name="metaxisdata-v1-ListAPIKeysResponse"></a>

### ListAPIKeysResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| api_keys | [APIKey](#metaxisdata-v1-APIKey) | repeated |  |
| next_page_token | [string](#string) |  | A token, which can be sent as page_token to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="metaxisdata-v1-ListNamespaceMappingsRequest"></a>

### ListNamespaceMappingsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page_size | [int32](#int32) |  | The maximum number of namespace mappings to return. If unspecified, at most 50 are returned. The maximum value is 1000; values above 1000 are coerced to 1000. |
| page_token | [string](#string) |  | A page token, received from a previous ListNamespaceMappings call. Provide this to retrieve the subsequent page. |






<a name="metaxisdata-v1-ListNamespaceMappingsResponse"></a>

### ListNamespaceMappingsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| mappings | [NamespaceMapping](#metaxisdata-v1-NamespaceMapping) | repeated |  |
| next_page_token | [string](#string) |  | A token, which can be sent as page_token to retrieve the next page. If this field is omitted, there are no subsequent pages. |






<a name="metaxisdata-v1-ListOpenLineageDatasetsRequest"></a>

### ListOpenLineageDatasetsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page_size | [int32](#int32) |  |  |
| page_token | [string](#string) |  |  |
| search | [string](#string) |  |  |
| namespace | [string](#string) |  |  |
| integration | [string](#string) |  |  |
| source | [string](#string) |  |  |
| dataset_scope | [OpenLineageDatasetScope](#metaxisdata-v1-OpenLineageDatasetScope) |  |  |
| column_lineage_only | [bool](#bool) |  | When true, return only datasets for which supports_column_lineage is true. |






<a name="metaxisdata-v1-ListOpenLineageDatasetsResponse"></a>

### ListOpenLineageDatasetsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| datasets | [OpenLineageDatasetResource](#metaxisdata-v1-OpenLineageDatasetResource) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListOpenLineageFilterOptionsRequest"></a>

### ListOpenLineageFilterOptionsRequest







<a name="metaxisdata-v1-ListOpenLineageFilterOptionsResponse"></a>

### ListOpenLineageFilterOptionsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| job_namespaces | [OpenLineageFilterOption](#metaxisdata-v1-OpenLineageFilterOption) | repeated | Job namespaces, from the runs the Jobs and Events pages list. |
| job_types | [OpenLineageFilterOption](#metaxisdata-v1-OpenLineageFilterOption) | repeated | Job types, from the aggregated jobs the Jobs page lists. |
| event_types | [OpenLineageFilterOption](#metaxisdata-v1-OpenLineageFilterOption) | repeated | Event types, from the runs the Events page lists. |
| dataset_namespaces | [OpenLineageFilterOption](#metaxisdata-v1-OpenLineageFilterOption) | repeated | Dataset namespaces, integrations and sources, from the runs that carry the inputs and outputs the Datasets page aggregates. |
| integrations | [OpenLineageFilterOption](#metaxisdata-v1-OpenLineageFilterOption) | repeated |  |
| sources | [OpenLineageFilterOption](#metaxisdata-v1-OpenLineageFilterOption) | repeated |  |
| total_runs | [int64](#int64) |  | Totals across the whole registry, for the index pages&#39; summary cards. They are counted rather than summed over the capped lists above, so a workspace with more namespaces than the cap still reports the truth. |
| total_jobs | [int64](#int64) |  |  |
| total_job_namespaces | [int64](#int64) |  |  |






<a name="metaxisdata-v1-ListOpenLineageRunsRequest"></a>

### ListOpenLineageRunsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page_size | [int32](#int32) |  |  |
| page_token | [string](#string) |  |  |
| search | [string](#string) |  | Case-insensitive substring matched against the run&#39;s job name, namespace, run id, event type, producer and source. The equality filters below each narrow one dimension; this is the free-text box. |
| job_namespace | [string](#string) |  |  |
| job_name | [string](#string) |  |  |
| task_guid | [string](#string) |  |  |
| job_type | [string](#string) |  |  |
| event_type | [string](#string) |  |  |
| has_lineage | [bool](#bool) |  |  |






<a name="metaxisdata-v1-ListOpenLineageRunsResponse"></a>

### ListOpenLineageRunsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| runs | [OpenLineageRun](#metaxisdata-v1-OpenLineageRun) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListOpenLineageTasksRequest"></a>

### ListOpenLineageTasksRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page_size | [int32](#int32) |  |  |
| page_token | [string](#string) |  |  |
| search | [string](#string) |  | Case-insensitive substring matched against the job&#39;s name, namespace, type, integration, processing type and latest run id. The equality filters below each narrow one dimension; this is the free-text box. |
| job_namespace | [string](#string) |  |  |
| job_name | [string](#string) |  |  |
| job_type | [string](#string) |  |  |
| lineage_only | [bool](#bool) |  |  |






<a name="metaxisdata-v1-ListOpenLineageTasksResponse"></a>

### ListOpenLineageTasksResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| tasks | [OpenLineageTask](#metaxisdata-v1-OpenLineageTask) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-NamespaceMapping"></a>

### NamespaceMapping



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the namespace mapping. Format: openlineage/namespaceMappings/{namespace_mapping} |
| namespace | [string](#string) |  |  |
| instance_resource_id | [string](#string) |  |  |
| database_name | [string](#string) |  |  |
| created_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| updated_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="metaxisdata-v1-OpenLineageDatasetDetailResource"></a>

### OpenLineageDatasetDetailResource



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| dataset | [OpenLineageDatasetResource](#metaxisdata-v1-OpenLineageDatasetResource) |  |  |
| schema_fields | [OpenLineageDatasetField](#metaxisdata-v1-OpenLineageDatasetField) | repeated |  |
| related_jobs | [OpenLineageDatasetJobResource](#metaxisdata-v1-OpenLineageDatasetJobResource) | repeated |  |
| recent_runs | [OpenLineageDatasetRunResource](#metaxisdata-v1-OpenLineageDatasetRunResource) | repeated |  |






<a name="metaxisdata-v1-OpenLineageDatasetField"></a>

### OpenLineageDatasetField



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  |  |
| type | [string](#string) |  |  |
| description | [string](#string) |  |  |
| column_lineage_ready | [bool](#bool) |  |  |






<a name="metaxisdata-v1-OpenLineageDatasetJobResource"></a>

### OpenLineageDatasetJobResource



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| task_guid | [string](#string) |  |  |
| job_namespace | [string](#string) |  |  |
| job_name | [string](#string) |  |  |
| job_type | [string](#string) |  |  |
| integration | [string](#string) |  |  |
| last_seen | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| run_count | [int32](#int32) |  |  |
| reads_dataset | [bool](#bool) |  |  |
| writes_dataset | [bool](#bool) |  |  |






<a name="metaxisdata-v1-OpenLineageDatasetResource"></a>

### OpenLineageDatasetResource



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| guid | [string](#string) |  |  |
| namespace | [string](#string) |  |  |
| name | [string](#string) |  |  |
| dataset_type | [string](#string) |  |  |
| resolved_target | [string](#string) |  |  |
| resolved_meta_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| internal | [bool](#bool) |  |  |
| supports_column_lineage | [bool](#bool) |  | Whether the dataset has stored column-level lineage: the object its namespace and name resolve to is an endpoint of at least one lineage edge that names a column on at least one side. Derived from the lineage store, not from a producer-declared facet. |
| last_seen | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| source_job_count | [int32](#int32) |  |  |
| target_job_count | [int32](#int32) |  |  |
| integrations | [string](#string) | repeated |  |
| sources | [string](#string) | repeated |  |






<a name="metaxisdata-v1-OpenLineageDatasetRunResource"></a>

### OpenLineageDatasetRunResource



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| guid | [string](#string) |  |  |
| task_guid | [string](#string) |  |  |
| run_id | [string](#string) |  |  |
| job_namespace | [string](#string) |  |  |
| job_name | [string](#string) |  |  |
| job_type | [string](#string) |  |  |
| event_type | [string](#string) |  |  |
| event_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| has_lineage | [bool](#bool) |  |  |
| reads_dataset | [bool](#bool) |  |  |
| writes_dataset | [bool](#bool) |  |  |






<a name="metaxisdata-v1-OpenLineageFilterOption"></a>

### OpenLineageFilterOption
One filterable value and how many records carry it. Each list is ordered by
that count and capped, so the values a reader is most likely to want come
first and the answer stays bounded.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| value | [string](#string) |  |  |
| count | [int64](#int64) |  |  |






<a name="metaxisdata-v1-OpenLineageRun"></a>

### OpenLineageRun



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the run. Format: openlineage/runs/{guid} |
| guid | [string](#string) |  | The run identifier, equal to the last segment of `name`. |
| task_guid | [string](#string) |  |  |
| run_id | [string](#string) |  |  |
| job_namespace | [string](#string) |  |  |
| job_name | [string](#string) |  |  |
| job_type | [string](#string) |  |  |
| event_type | [string](#string) |  |  |
| event_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| producer | [string](#string) |  |  |
| source | [string](#string) |  |  |
| integration | [string](#string) |  |  |
| processing_type | [string](#string) |  |  |
| parent_job_namespace | [string](#string) |  |  |
| parent_job_name | [string](#string) |  |  |
| parent_run_id | [string](#string) |  |  |
| root_job_namespace | [string](#string) |  |  |
| root_job_name | [string](#string) |  |  |
| root_run_id | [string](#string) |  |  |
| input_count | [int32](#int32) |  |  |
| output_count | [int32](#int32) |  |  |
| has_lineage | [bool](#bool) |  |  |
| created_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| updated_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| raw_payload | [string](#string) |  | The OpenLineage event as JSON text, exactly as it was received and stored in the `raw_payload` JSONB column. |
| airflow_dag_url | [string](#string) |  |  |
| airflow_run_log_url | [string](#string) |  |  |
| input_datasets | [OpenLineageRunDataset](#metaxisdata-v1-OpenLineageRunDataset) | repeated | The input and output datasets the run&#39;s stored references name, ordered by namespace and name. The raw payload holds only the latest event, which for producers such as Flink is a dataset-less terminal state, so the run detail reads these persisted references instead of reparsing the payload. |
| output_datasets | [OpenLineageRunDataset](#metaxisdata-v1-OpenLineageRunDataset) | repeated |  |






<a name="metaxisdata-v1-OpenLineageRunDataset"></a>

### OpenLineageRunDataset



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| namespace | [string](#string) |  |  |
| name | [string](#string) |  |  |






<a name="metaxisdata-v1-OpenLineageTask"></a>

### OpenLineageTask



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the task. Format: openlineage/tasks/{guid} |
| guid | [string](#string) |  | The task identifier, equal to the last segment of `name`. |
| job_namespace | [string](#string) |  |  |
| job_name | [string](#string) |  |  |
| job_type | [string](#string) |  |  |
| integration | [string](#string) |  |  |
| processing_type | [string](#string) |  |  |
| parent_job_namespace | [string](#string) |  |  |
| parent_job_name | [string](#string) |  |  |
| root_job_namespace | [string](#string) |  |  |
| root_job_name | [string](#string) |  |  |
| latest_run_guid | [string](#string) |  |  |
| latest_run_id | [string](#string) |  |  |
| latest_event_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| latest_producer | [string](#string) |  |  |
| latest_source | [string](#string) |  |  |
| run_count | [int32](#int32) |  |  |
| lineage_run_count | [int32](#int32) |  |  |
| created_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| updated_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| airflow_dag_url | [string](#string) |  |  |
| latest_event_type | [string](#string) |  |  |
| input_datasets | [OpenLineageTaskDataset](#metaxisdata-v1-OpenLineageTaskDataset) | repeated | The input and output datasets the job&#39;s runs referenced, aggregated across runs and ordered by namespace and name. A task has no dataset lineage of its own, so this is what its detail page and lineage graph are built from. |
| output_datasets | [OpenLineageTaskDataset](#metaxisdata-v1-OpenLineageTaskDataset) | repeated |  |






<a name="metaxisdata-v1-OpenLineageTaskDataset"></a>

### OpenLineageTaskDataset



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| namespace | [string](#string) |  |  |
| name | [string](#string) |  |  |
| run_count | [int32](#int32) |  |  |






<a name="metaxisdata-v1-RevokeAPIKeyRequest"></a>

### RevokeAPIKeyRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The name of the API key to revoke. Format: openlineage/apiKeys/{api_key} |






<a name="metaxisdata-v1-UpdateNamespaceMappingRequest"></a>

### UpdateNamespaceMappingRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| mapping | [NamespaceMapping](#metaxisdata-v1-NamespaceMapping) |  | The mapping to update. Its `name` field identifies the row. |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  | The list of fields to update. When omitted, the fields the request carries are updated; `database_name` is always written so it can be cleared. |





 


<a name="metaxisdata-v1-OpenLineageDatasetScope"></a>

### OpenLineageDatasetScope


| Name | Number | Description |
| ---- | ------ | ----------- |
| OPENLINEAGE_DATASET_SCOPE_UNSPECIFIED | 0 |  |
| OPENLINEAGE_DATASET_SCOPE_ALL | 1 |  |
| OPENLINEAGE_DATASET_SCOPE_INTERNAL | 2 |  |
| OPENLINEAGE_DATASET_SCOPE_EXTERNAL | 3 |  |


 

 


<a name="metaxisdata-v1-OpenLineageService"></a>

### OpenLineageService


| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| ListOpenLineageTasks | [ListOpenLineageTasksRequest](#metaxisdata-v1-ListOpenLineageTasksRequest) | [ListOpenLineageTasksResponse](#metaxisdata-v1-ListOpenLineageTasksResponse) |  |
| ListOpenLineageDatasets | [ListOpenLineageDatasetsRequest](#metaxisdata-v1-ListOpenLineageDatasetsRequest) | [ListOpenLineageDatasetsResponse](#metaxisdata-v1-ListOpenLineageDatasetsResponse) |  |
| GetOpenLineageDataset | [GetOpenLineageDatasetRequest](#metaxisdata-v1-GetOpenLineageDatasetRequest) | [OpenLineageDatasetDetailResource](#metaxisdata-v1-OpenLineageDatasetDetailResource) |  |
| GetOpenLineageTask | [GetOpenLineageTaskRequest](#metaxisdata-v1-GetOpenLineageTaskRequest) | [OpenLineageTask](#metaxisdata-v1-OpenLineageTask) |  |
| ListOpenLineageRuns | [ListOpenLineageRunsRequest](#metaxisdata-v1-ListOpenLineageRunsRequest) | [ListOpenLineageRunsResponse](#metaxisdata-v1-ListOpenLineageRunsResponse) |  |
| GetOpenLineageRun | [GetOpenLineageRunRequest](#metaxisdata-v1-GetOpenLineageRunRequest) | [OpenLineageRun](#metaxisdata-v1-OpenLineageRun) |  |
| ListOpenLineageFilterOptions | [ListOpenLineageFilterOptionsRequest](#metaxisdata-v1-ListOpenLineageFilterOptionsRequest) | [ListOpenLineageFilterOptionsResponse](#metaxisdata-v1-ListOpenLineageFilterOptionsResponse) | Lists the distinct values the OpenLineage index pages offer in their filter menus. Those pages page their tables from the server, so a menu built from the rows on screen would only ever offer the values of the current page. |
| CreateNamespaceMapping | [CreateNamespaceMappingRequest](#metaxisdata-v1-CreateNamespaceMappingRequest) | [NamespaceMapping](#metaxisdata-v1-NamespaceMapping) |  |
| ListNamespaceMappings | [ListNamespaceMappingsRequest](#metaxisdata-v1-ListNamespaceMappingsRequest) | [ListNamespaceMappingsResponse](#metaxisdata-v1-ListNamespaceMappingsResponse) |  |
| UpdateNamespaceMapping | [UpdateNamespaceMappingRequest](#metaxisdata-v1-UpdateNamespaceMappingRequest) | [NamespaceMapping](#metaxisdata-v1-NamespaceMapping) |  |
| DeleteNamespaceMapping | [DeleteNamespaceMappingRequest](#metaxisdata-v1-DeleteNamespaceMappingRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) |  |
| CreateAPIKey | [CreateAPIKeyRequest](#metaxisdata-v1-CreateAPIKeyRequest) | [CreateAPIKeyResponse](#metaxisdata-v1-CreateAPIKeyResponse) |  |
| ListAPIKeys | [ListAPIKeysRequest](#metaxisdata-v1-ListAPIKeysRequest) | [ListAPIKeysResponse](#metaxisdata-v1-ListAPIKeysResponse) |  |
| RevokeAPIKey | [RevokeAPIKeyRequest](#metaxisdata-v1-RevokeAPIKeyRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) |  |

 



<a name="v1_quality_agent_im_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/quality_agent_im_service.proto



<a name="metaxisdata-v1-ApproveQualityAgentActionApprovalRequest"></a>

### ApproveQualityAgentActionApprovalRequest
ApproveQualityAgentActionApprovalRequest approves a pending frozen plan.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent}/actionApprovals/{approval} |
| expected_revision | [int32](#int32) |  | Optional compare-and-set revision from the read; zero accepts the current row. |






<a name="metaxisdata-v1-DenyQualityAgentActionApprovalRequest"></a>

### DenyQualityAgentActionApprovalRequest
DenyQualityAgentActionApprovalRequest denies a pending frozen plan.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent}/actionApprovals/{approval} |
| expected_revision | [int32](#int32) |  | Optional compare-and-set revision from the read; zero accepts the current row. |






<a name="metaxisdata-v1-GetQualityAgentActionApprovalRequest"></a>

### GetQualityAgentActionApprovalRequest
GetQualityAgentActionApprovalRequest reads one action approval.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent}/actionApprovals/{approval} |






<a name="metaxisdata-v1-GetQualityAgentConversationRequest"></a>

### GetQualityAgentConversationRequest
GetQualityAgentConversationRequest reads one conversation.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent}/conversations/{conversation} |






<a name="metaxisdata-v1-ListQualityAgentActionApprovalsRequest"></a>

### ListQualityAgentActionApprovalsRequest
ListQualityAgentActionApprovalsRequest lists one agent&#39;s action approvals.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent} |
| page_size | [int32](#int32) |  | Maximum number to return; defaults to 50, at most 100. |
| page_token | [string](#string) |  | A page token from a previous response. |
| statuses | [QualityAgentActionApprovalStatus](#metaxisdata-v1-QualityAgentActionApprovalStatus) | repeated | Optional status filter; default lists every status. |
| action | [QualityAgentActionKind](#metaxisdata-v1-QualityAgentActionKind) |  | Optional action filter; default lists every action. |
| conversation | [string](#string) |  | Optional conversation (room) resource name filter. |






<a name="metaxisdata-v1-ListQualityAgentActionApprovalsResponse"></a>

### ListQualityAgentActionApprovalsResponse
ListQualityAgentActionApprovalsResponse is one page of action approvals.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_agent_action_approvals | [QualityAgentActionApproval](#metaxisdata-v1-QualityAgentActionApproval) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityAgentConversationsRequest"></a>

### ListQualityAgentConversationsRequest
ListQualityAgentConversationsRequest lists one agent&#39;s conversations.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent} |
| page_size | [int32](#int32) |  | Maximum number of conversations to return; defaults to 50, at most 100. |
| page_token | [string](#string) |  | A page token from a previous response. |
| kind | [QualityAgentConversationKind](#metaxisdata-v1-QualityAgentConversationKind) |  | Optional kind filter. Default lists every kind. |






<a name="metaxisdata-v1-ListQualityAgentConversationsResponse"></a>

### ListQualityAgentConversationsResponse
ListQualityAgentConversationsResponse is one page of conversations.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_agent_conversations | [QualityAgentConversation](#metaxisdata-v1-QualityAgentConversation) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-ListQualityAgentRoomMessagesRequest"></a>

### ListQualityAgentRoomMessagesRequest
ListQualityAgentRoomMessagesRequest lists one room&#39;s messages.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| parent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent}/conversations/{conversation} |
| page_size | [int32](#int32) |  | Maximum number of messages to return; defaults to 50, at most 200. |
| page_token | [string](#string) |  | A page token from a previous response; walks the newest page towards older ones. It is an offset, so a live append can repeat or skip a boundary row; walk history with before_version while messages are still arriving. Mutually exclusive with after_version and before_version. |
| after_version | [int64](#int64) |  | Return messages with room_version greater than this, ascending; the polling watermark. Mutually exclusive with page_token and before_version. |
| before_version | [int64](#int64) |  | Return the page of messages with room_version less than this, in chronological order (oldest first). It is how the UI walks older history while messages append rows. Mutually exclusive with page_token and after_version. |






<a name="metaxisdata-v1-ListQualityAgentRoomMessagesResponse"></a>

### ListQualityAgentRoomMessagesResponse
ListQualityAgentRoomMessagesResponse is one chronological page.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| quality_agent_room_messages | [QualityAgentRoomMessage](#metaxisdata-v1-QualityAgentRoomMessage) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-QualityAgentActionApproval"></a>

### QualityAgentActionApproval
QualityAgentActionApproval is one frozen action plan waiting for or decided
by the agent owner. It is distinct from an old approval-kind ask, which is
about adopting pending drafts through the review queue.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent}/actionApprovals/{approval} |
| agent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent} |
| conversation | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent}/conversations/{conversation} |
| conversation_title | [string](#string) |  |  |
| request_message | [string](#string) |  | Format: .../conversations/{conversation}/roomMessages/{room_message} |
| requester | [string](#string) |  | Format: users/{user}; empty for an external requester. |
| requester_name | [string](#string) |  |  |
| action | [QualityAgentActionKind](#metaxisdata-v1-QualityAgentActionKind) |  |  |
| plan | [QualityAgentActionPlan](#metaxisdata-v1-QualityAgentActionPlan) |  |  |
| summary | [string](#string) |  |  |
| risk | [string](#string) |  |  |
| status | [QualityAgentActionApprovalStatus](#metaxisdata-v1-QualityAgentActionApprovalStatus) |  |  |
| decided_by | [string](#string) |  | Format: users/{user}; empty until decided or when the actor was removed. |
| decided_by_name | [string](#string) |  |  |
| decided_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| execution_started_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| executed_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| expires_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| execution_result | [QualityAgentActionExecutionResult](#metaxisdata-v1-QualityAgentActionExecutionResult) |  |  |
| error | [string](#string) |  |  |
| status_reason | [string](#string) |  |  |
| revision | [int32](#int32) |  | Row revision for compare-and-set decisions. |
| plan_hash | [string](#string) |  |  |
| can_decide | [bool](#bool) |  | True when the caller may approve or deny this pending approval. |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| update_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="metaxisdata-v1-QualityAgentActionExecutionResult"></a>

### QualityAgentActionExecutionResult
QualityAgentActionExecutionResult is what one frozen-plan execution did.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| summary | [string](#string) |  |  |
| check | [string](#string) |  |  |
| check_number | [int64](#int64) |  |  |
| execution_number | [int64](#int64) |  |  |
| revision | [int32](#int32) |  |  |
| state | [string](#string) |  |  |
| field | [string](#string) |  |  |
| from | [string](#string) |  |  |
| to | [string](#string) |  |  |
| draft_ids | [string](#string) | repeated |  |
| adopted_drafts | [string](#string) | repeated |  |
| skipped_drafts | [string](#string) | repeated |  |
| failed_drafts | [string](#string) | repeated |  |
| room_message_id | [string](#string) |  |  |






<a name="metaxisdata-v1-QualityAgentActionPlan"></a>

### QualityAgentActionPlan
QualityAgentActionPlan is the frozen action the owner approves: the target,
check and field, the current and proposed values, the drafts, and the facts
the executor rechecks before applying it.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| target | [string](#string) |  | The target GUID; empty when an adoption spans targets. |
| target_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| target_display | [string](#string) |  |  |
| case | [string](#string) |  | Format: workspaces/{workspace}/qualityAgentCases/{case} |
| case_display | [string](#string) |  |  |
| check | [string](#string) |  | Format: workspaces/{workspace}/qualityRules/{rule} |
| check_number | [int64](#int64) |  |  |
| check_title | [string](#string) |  |  |
| field | [string](#string) |  |  |
| current_value | [string](#string) |  |  |
| proposed_value | [string](#string) |  |  |
| draft_ids | [string](#string) | repeated |  |
| drafts | [QualityAgentPlannedDraft](#metaxisdata-v1-QualityAgentPlannedDraft) | repeated |  |
| expected_rule_revision | [int32](#int32) |  |  |
| expected_target_meta_hash | [string](#string) |  |  |
| expected_case_state | [QualityAgentCaseState](#metaxisdata-v1-QualityAgentCaseState) |  |  |
| expected_case_attempts | [int32](#int32) |  |  |
| expected_rule_state | [QualityRuleState](#metaxisdata-v1-QualityRuleState) |  |  |
| expected_manual_lock | [bool](#bool) |  |  |
| expected_pinned_fields | [string](#string) | repeated |  |
| expected_participation | [string](#string) |  |  |
| control_action | [string](#string) |  |  |
| summary | [string](#string) |  |  |
| impact | [string](#string) |  |  |
| risk | [string](#string) |  |  |






<a name="metaxisdata-v1-QualityAgentConversation"></a>

### QualityAgentConversation
QualityAgentConversation is one room: the owner direct message or a bound
group chat, with its access policy and unread count.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent}/conversations/{conversation} |
| kind | [QualityAgentConversationKind](#metaxisdata-v1-QualityAgentConversationKind) |  |  |
| title | [string](#string) |  | The external chat title for a group; empty for the owner direct message. |
| version | [int64](#int64) |  | Monotonic room version. |
| agent | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent} |
| binding | [QualityAgentGroupBinding](#metaxisdata-v1-QualityAgentGroupBinding) |  | The external chat binding. For a group it is the group binding; for the owner direct message it is the p2p binding (name empty) when one exists. |
| processed_version | [int64](#int64) |  | The version the agent has processed; equal to version when caught up. |
| unread_count | [int32](#int32) |  | Relevant unread messages for the agent. Zero for the owner direct message. |
| last_message | [QualityAgentRoomMessage](#metaxisdata-v1-QualityAgentRoomMessage) |  | The newest room message. Unset for an empty room. |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| update_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="metaxisdata-v1-QualityAgentPlannedDraft"></a>

### QualityAgentPlannedDraft
QualityAgentPlannedDraft is one pending draft a frozen adoption plan names.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  | Format: workspaces/{workspace}/qualitySuggestions/{suggestion} |
| title | [string](#string) |  |  |
| number | [int64](#int64) |  |  |
| target | [string](#string) |  | The target GUID the draft belongs to. |
| target_type | [MetaType](#metaxisdata-v1-MetaType) |  |  |
| summary | [string](#string) |  |  |






<a name="metaxisdata-v1-QualityAgentRoomMessage"></a>

### QualityAgentRoomMessage
QualityAgentRoomMessage is one append-only room-history message.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent}/conversations/{conversation}/roomMessages/{room_message} |
| room_version | [int64](#int64) |  | Monotonic within the conversation; ordering and conflict detection use it. |
| sender_kind | [QualityAgentRoomSenderKind](#metaxisdata-v1-QualityAgentRoomSenderKind) |  |  |
| sender | [string](#string) |  | Format: users/{user}. Empty for a guest, external user, system row or the agent itself. |
| sender_name | [string](#string) |  |  |
| content | [string](#string) |  |  |
| mentioned_bot | [bool](#bool) |  | True when the agent&#39;s bot was @mentioned in this message. |
| source | [string](#string) |  | WEB, FEISHU, ... |
| thread_root | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent}/conversations/{conversation}/roomMessages/{room_message}. Empty for a top-level message. |
| create_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="metaxisdata-v1-ShareQualityAgentReportRequest"></a>

### ShareQualityAgentReportRequest
ShareQualityAgentReportRequest shares one report summary and link to a group.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| report | [string](#string) |  | Format: workspaces/{workspace}/reports/{report} |
| conversation | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent}/conversations/{conversation} |






<a name="metaxisdata-v1-ShareQualityAgentReportResponse"></a>

### ShareQualityAgentReportResponse
ShareQualityAgentReportResponse names the message that was queued.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| report | [string](#string) |  | Format: workspaces/{workspace}/reports/{report} |
| conversation | [string](#string) |  | Format: workspaces/{workspace}/qualityAgents/{agent}/conversations/{conversation} |
| room_message | [string](#string) |  | Format: .../conversations/{conversation}/roomMessages/{room_message} |
| link | [string](#string) |  | The product link included when external_url is configured; empty otherwise. |





 


<a name="metaxisdata-v1-QualityAgentActionApprovalStatus"></a>

### QualityAgentActionApprovalStatus
QualityAgentActionApprovalStatus is the action approval lifecycle.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_ACTION_APPROVAL_STATUS_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_ACTION_APPROVAL_STATUS_PENDING | 1 |  |
| QUALITY_AGENT_ACTION_APPROVAL_STATUS_APPROVED | 2 |  |
| QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXECUTING | 3 |  |
| QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXECUTED | 4 |  |
| QUALITY_AGENT_ACTION_APPROVAL_STATUS_FAILED | 5 |  |
| QUALITY_AGENT_ACTION_APPROVAL_STATUS_STALE | 6 |  |
| QUALITY_AGENT_ACTION_APPROVAL_STATUS_DENIED | 7 |  |
| QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXPIRED | 8 |  |
| QUALITY_AGENT_ACTION_APPROVAL_STATUS_CANCELLED | 9 |  |



<a name="metaxisdata-v1-QualityAgentActionKind"></a>

### QualityAgentActionKind
QualityAgentActionKind is the frozen-plan action a group member requested.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_ACTION_KIND_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_ACTION_KIND_RUN_CHECK | 1 |  |
| QUALITY_AGENT_ACTION_KIND_REPAIR_CHECK | 2 |  |
| QUALITY_AGENT_ACTION_KIND_CONTROL_CHECK | 3 |  |
| QUALITY_AGENT_ACTION_KIND_ADOPT_PENDING_DRAFTS | 4 |  |



<a name="metaxisdata-v1-QualityAgentConversationKind"></a>

### QualityAgentConversationKind
QualityAgentConversationKind is the kind of a quality-agent conversation
(room). OWNER_DM is the agent&#39;s single owner conversation; GROUP is one bound
external group chat.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_CONVERSATION_KIND_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_CONVERSATION_KIND_OWNER_DM | 1 |  |
| QUALITY_AGENT_CONVERSATION_KIND_GROUP | 2 |  |



<a name="metaxisdata-v1-QualityAgentRoomSenderKind"></a>

### QualityAgentRoomSenderKind
QualityAgentRoomSenderKind says who authored a room message. Guests and
external users have no product principal; AGENT is the agent itself; SYSTEM
rows are room lifecycle notes.

| Name | Number | Description |
| ---- | ------ | ----------- |
| QUALITY_AGENT_ROOM_SENDER_KIND_UNSPECIFIED | 0 |  |
| QUALITY_AGENT_ROOM_SENDER_KIND_USER | 1 |  |
| QUALITY_AGENT_ROOM_SENDER_KIND_AGENT | 2 |  |
| QUALITY_AGENT_ROOM_SENDER_KIND_SYSTEM | 3 |  |
| QUALITY_AGENT_ROOM_SENDER_KIND_GUEST | 4 |  |
| QUALITY_AGENT_ROOM_SENDER_KIND_EXTERNAL | 5 |  |


 

 


<a name="metaxisdata-v1-QualityAgentImService"></a>

### QualityAgentImService
QualityAgentImService exposes a quality agent&#39;s external channel rooms and
their collaboration controls: the owner&#39;s room view, the action approvals
that group members can ask for, and explicit report sharing to a group.
Reads are open to the agent&#39;s owner and to administrators; decisions and
sharing require the current owner (or an administrator acting for an
ownerless agent). Handlers enforce that boundary because agents.get is a
workspace baseline permission. Group members have no product-side view in
this release.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| ListQualityAgentConversations | [ListQualityAgentConversationsRequest](#metaxisdata-v1-ListQualityAgentConversationsRequest) | [ListQualityAgentConversationsResponse](#metaxisdata-v1-ListQualityAgentConversationsResponse) | List one agent&#39;s conversations (its owner direct message and its bound groups), newest activity first. |
| GetQualityAgentConversation | [GetQualityAgentConversationRequest](#metaxisdata-v1-GetQualityAgentConversationRequest) | [QualityAgentConversation](#metaxisdata-v1-QualityAgentConversation) | Read one conversation with its binding state and latest message. |
| ListQualityAgentRoomMessages | [ListQualityAgentRoomMessagesRequest](#metaxisdata-v1-ListQualityAgentRoomMessagesRequest) | [ListQualityAgentRoomMessagesResponse](#metaxisdata-v1-ListQualityAgentRoomMessagesResponse) | List one room&#39;s messages. Use after_version to poll for new messages or before_version to walk older history while the room is still receiving messages; page_token pages from the newest message and is an offset. |
| ListQualityAgentActionApprovals | [ListQualityAgentActionApprovalsRequest](#metaxisdata-v1-ListQualityAgentActionApprovalsRequest) | [ListQualityAgentActionApprovalsResponse](#metaxisdata-v1-ListQualityAgentActionApprovalsResponse) | List one agent&#39;s action approvals, newest first. |
| GetQualityAgentActionApproval | [GetQualityAgentActionApprovalRequest](#metaxisdata-v1-GetQualityAgentActionApprovalRequest) | [QualityAgentActionApproval](#metaxisdata-v1-QualityAgentActionApproval) | Read one action approval with its frozen plan and execution result. |
| ApproveQualityAgentActionApproval | [ApproveQualityAgentActionApprovalRequest](#metaxisdata-v1-ApproveQualityAgentActionApprovalRequest) | [QualityAgentActionApproval](#metaxisdata-v1-QualityAgentActionApproval) | Approve a pending frozen plan. The owner (or an ownerless administrator) only; the independent executor runs the plan once afterwards. |
| DenyQualityAgentActionApproval | [DenyQualityAgentActionApprovalRequest](#metaxisdata-v1-DenyQualityAgentActionApprovalRequest) | [QualityAgentActionApproval](#metaxisdata-v1-QualityAgentActionApproval) | Deny a pending frozen plan; nothing executes. |
| ShareQualityAgentReport | [ShareQualityAgentReportRequest](#metaxisdata-v1-ShareQualityAgentReportRequest) | [ShareQualityAgentReportResponse](#metaxisdata-v1-ShareQualityAgentReportResponse) | Share a ready report&#39;s summary and product link to one bound group room. The owner (or an ownerless administrator) only; no file is uploaded. |

 



<a name="v1_role_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v1/role_service.proto



<a name="metaxisdata-v1-CreateRoleRequest"></a>

### CreateRoleRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| role | [Role](#metaxisdata-v1-Role) |  |  |






<a name="metaxisdata-v1-DeleteRoleRequest"></a>

### DeleteRoleRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The resource name of the role, in the form `roles/{role}`. |






<a name="metaxisdata-v1-GetRoleRequest"></a>

### GetRoleRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The resource name of the role, in the form `roles/{role}`. |






<a name="metaxisdata-v1-ListRolesRequest"></a>

### ListRolesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page_size | [int32](#int32) |  | The maximum number of roles to return. |
| page_token | [string](#string) |  | A page token, received from a previous `ListRoles` call. |






<a name="metaxisdata-v1-ListRolesResponse"></a>

### ListRolesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| roles | [Role](#metaxisdata-v1-Role) | repeated |  |
| next_page_token | [string](#string) |  |  |






<a name="metaxisdata-v1-Role"></a>

### Role
Role is a named bundle of permissions. Predefined roles (workspaceAdmin,
workspaceMember) are defined in Go and never stored in the DB; custom roles
live in the role table. Both resolve identically in the IAM engine.
Predefined roles are read-only over this API.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | The resource name of the role, in the form `roles/{role}`. |
| title | [string](#string) |  | Human-readable title. |
| description | [string](#string) |  | Longer description of what the role grants. |
| permissions | [string](#string) | repeated | Permissions bundled into the role, each a `metaxisdata.&lt;resource&gt;.&lt;verb&gt;` string from the permission catalog. |
| predefined | [bool](#bool) |  | Output only. Whether the role is predefined (defined in Go, read-only). |






<a name="metaxisdata-v1-UpdateRoleRequest"></a>

### UpdateRoleRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| role | [Role](#metaxisdata-v1-Role) |  |  |
| update_mask | [google.protobuf.FieldMask](#google-protobuf-FieldMask) |  |  |





 

 

 


<a name="metaxisdata-v1-RoleService"></a>

### RoleService
RoleService manages custom roles. Predefined roles are read-only over this
API: create/update/delete refuse a resource ID that collides with a
predefined role. Each RPC is gated by the IAM interceptor with the
metaxisdata.roles.* permissions.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetRole | [GetRoleRequest](#metaxisdata-v1-GetRoleRequest) | [Role](#metaxisdata-v1-Role) | Get a role. |
| ListRoles | [ListRolesRequest](#metaxisdata-v1-ListRolesRequest) | [ListRolesResponse](#metaxisdata-v1-ListRolesResponse) | List all roles (predefined and custom). |
| CreateRole | [CreateRoleRequest](#metaxisdata-v1-CreateRoleRequest) | [Role](#metaxisdata-v1-Role) | Create a custom role. |
| UpdateRole | [UpdateRoleRequest](#metaxisdata-v1-UpdateRoleRequest) | [Role](#metaxisdata-v1-Role) | Update a custom role. |
| DeleteRole | [DeleteRoleRequest](#metaxisdata-v1-DeleteRoleRequest) | [.google.protobuf.Empty](#google-protobuf-Empty) | Delete a custom role. |

 



## Scalar Value Types

| .proto Type | Notes | C++ | Java | Python | Go | C# | PHP | Ruby |
| ----------- | ----- | --- | ---- | ------ | -- | -- | --- | ---- |
| <a name="double" /> double |  | double | double | float | float64 | double | float | Float |
| <a name="float" /> float |  | float | float | float | float32 | float | float | Float |
| <a name="int32" /> int32 | Uses variable-length encoding. Inefficient for encoding negative numbers – if your field is likely to have negative values, use sint32 instead. | int32 | int | int | int32 | int | integer | Bignum or Fixnum (as required) |
| <a name="int64" /> int64 | Uses variable-length encoding. Inefficient for encoding negative numbers – if your field is likely to have negative values, use sint64 instead. | int64 | long | int/long | int64 | long | integer/string | Bignum |
| <a name="uint32" /> uint32 | Uses variable-length encoding. | uint32 | int | int/long | uint32 | uint | integer | Bignum or Fixnum (as required) |
| <a name="uint64" /> uint64 | Uses variable-length encoding. | uint64 | long | int/long | uint64 | ulong | integer/string | Bignum or Fixnum (as required) |
| <a name="sint32" /> sint32 | Uses variable-length encoding. Signed int value. These more efficiently encode negative numbers than regular int32s. | int32 | int | int | int32 | int | integer | Bignum or Fixnum (as required) |
| <a name="sint64" /> sint64 | Uses variable-length encoding. Signed int value. These more efficiently encode negative numbers than regular int64s. | int64 | long | int/long | int64 | long | integer/string | Bignum |
| <a name="fixed32" /> fixed32 | Always four bytes. More efficient than uint32 if values are often greater than 2^28. | uint32 | int | int | uint32 | uint | integer | Bignum or Fixnum (as required) |
| <a name="fixed64" /> fixed64 | Always eight bytes. More efficient than uint64 if values are often greater than 2^56. | uint64 | long | int/long | uint64 | ulong | integer/string | Bignum |
| <a name="sfixed32" /> sfixed32 | Always four bytes. | int32 | int | int | int32 | int | integer | Bignum or Fixnum (as required) |
| <a name="sfixed64" /> sfixed64 | Always eight bytes. | int64 | long | int/long | int64 | long | integer/string | Bignum |
| <a name="bool" /> bool |  | bool | boolean | boolean | bool | bool | boolean | TrueClass/FalseClass |
| <a name="string" /> string | A string must always contain UTF-8 encoded or 7-bit ASCII text. | string | String | str/unicode | string | string | string | String (UTF-8) |
| <a name="bytes" /> bytes | May contain any arbitrary sequence of bytes. | string | ByteString | str | []byte | ByteString | string | String (ASCII-8BIT) |

