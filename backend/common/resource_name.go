//nolint:revive
package common

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/pkg/errors"
)

var resourceIDMatcher = regexp.MustCompile("^[a-z]([a-z0-9-]{0,61}[a-z0-9])?$")

// IsValidResourceID reports whether id is a syntactically valid resource ID.
func IsValidResourceID(id string) bool {
	return resourceIDMatcher.MatchString(id)
}

// nolint:revive
const (
	WorkspacePrefix            = "workspaces/"
	EnvironmentNamePrefix      = "environments/"
	InstanceNamePrefix         = "instances/"
	DatabaseIDPrefix           = "databases/"
	UserNamePrefix             = "users/"
	IdentityProviderNamePrefix = "idps/"
	RolePrefix                 = "roles/"
	GroupPrefix                = "groups/"
	DataSourceIDPrefix         = "dataSources/"
	NamespaceMappingPrefix     = "openlineage/namespaceMappings/"
	OpenLineageRunPrefix       = "openlineage/runs/"
	OpenLineageTaskPrefix      = "openlineage/tasks/"
	APIKeyPrefix               = "openlineage/apiKeys/"
	ApplicationNamePrefix      = "applications/"
	ConnectedAppNamePrefix     = "connectedApps/"
	// ExternalAccountPrefix is the collection segment of a linked external
	// account's resource name: users/{user}/externalAccounts/{account}.
	ExternalAccountPrefix      = "externalAccounts/"
	NotificationPrefix         = "notifications/"
	NotificationChannelPrefix  = "notificationChannels/"
	NotificationDeliveryPrefix = "notificationDeliveries/"
	NotificationRoutePrefix    = "notificationRoutes/"
	// QualityAgentFilePrefix is the collection segment of a delivered file's
	// resource name: workspaces/{workspace}/qualityAgentFiles/{file}.
	QualityAgentFilePrefix = "qualityAgentFiles/"
	// ReportPrefix is the collection segment of a report's resource name:
	// workspaces/{workspace}/reports/{report}.
	ReportPrefix = "reports/"
	// ReportCommentPrefix is the collection segment of a report comment's name:
	// workspaces/{workspace}/reports/{report}/comments/{comment}.
	ReportCommentPrefix = "comments/"
)

// GetOpenLineageToken returns the last segment of an OpenLineage resource name.
func GetOpenLineageToken(name, prefix string) (string, error) {
	if !strings.HasPrefix(name, prefix) {
		return "", errors.Errorf("invalid prefix %q in request %q", prefix, name)
	}
	token := strings.TrimPrefix(name, prefix)
	if token == "" || strings.Contains(token, "/") {
		return "", errors.Errorf("invalid request %q", name)
	}
	return token, nil
}

// GetOpenLineageIntID returns the numeric resource ID of a top-level OpenLineage
// resource name.
func GetOpenLineageIntID(name, prefix string) (int64, error) {
	token, err := GetOpenLineageToken(name, prefix)
	if err != nil {
		return 0, err
	}
	id, err := strconv.ParseInt(token, 10, 64)
	if err != nil {
		return 0, errors.Errorf("invalid ID %q", token)
	}
	return id, nil
}

// GetNamespaceMappingID returns the namespace mapping ID from its resource name.
func GetNamespaceMappingID(name string) (int64, error) {
	return GetOpenLineageIntID(name, NamespaceMappingPrefix)
}

// GetOpenLineageRunGUID returns the run GUID from its resource name.
func GetOpenLineageRunGUID(name string) (string, error) {
	return GetOpenLineageToken(name, OpenLineageRunPrefix)
}

// GetOpenLineageTaskGUID returns the task GUID from its resource name.
func GetOpenLineageTaskGUID(name string) (string, error) {
	return GetOpenLineageToken(name, OpenLineageTaskPrefix)
}

// GetAPIKeyID returns the API key ID from its resource name.
func GetAPIKeyID(name string) (int64, error) {
	return GetOpenLineageIntID(name, APIKeyPrefix)
}

// FormatNamespaceMapping formats a namespace mapping resource name.
func FormatNamespaceMapping(id int64) string {
	return fmt.Sprintf("%s%d", NamespaceMappingPrefix, id)
}

// FormatOpenLineageRun formats an OpenLineage run resource name.
func FormatOpenLineageRun(guid string) string {
	return fmt.Sprintf("%s%s", OpenLineageRunPrefix, guid)
}

// FormatOpenLineageTask formats an OpenLineage task resource name.
func FormatOpenLineageTask(guid string) string {
	return fmt.Sprintf("%s%s", OpenLineageTaskPrefix, guid)
}

// FormatAPIKey formats an API key resource name.
func FormatAPIKey(id int64) string {
	return fmt.Sprintf("%s%d", APIKeyPrefix, id)
}

// FormatApplication formats an application resource name.
func FormatApplication(applicationID string) string {
	return ApplicationNamePrefix + applicationID
}

// FormatApplicationAPIKey formats a reporting key's resource name, which is nested under the
// application that owns it.
func FormatApplicationAPIKey(applicationID string, keyID int64) string {
	return fmt.Sprintf("%s%s/%s%d", ApplicationNamePrefix, applicationID, "apiKeys/", keyID)
}

// GetApplicationID returns the application id from a resource name, for a report that names
// the credential's owner.
func GetApplicationID(name string) (string, error) {
	tokens, err := GetNameParentTokens(name, ApplicationNamePrefix)
	if err != nil {
		return "", err
	}
	return tokens[0], nil
}

// GetApplicationAPIKeyID returns the application id and the numeric key id from a key's
// resource name.
func GetApplicationAPIKeyID(name string) (string, int64, error) {
	tokens, err := GetNameParentTokens(name, ApplicationNamePrefix, "apiKeys/")
	if err != nil {
		return "", 0, err
	}
	id, err := strconv.ParseInt(tokens[1], 10, 64)
	if err != nil {
		return "", 0, errors.Errorf("invalid API key id %q", tokens[1])
	}
	return tokens[0], id, nil
}

// GetUIDFromName returns the UID from a resource name.
func GetUIDFromName(name, prefix string) (int, error) {
	tokens, err := GetNameParentTokens(name, prefix)
	if err != nil {
		return 0, err
	}
	uid, err := strconv.Atoi(tokens[0])
	if err != nil {
		return 0, errors.Errorf("invalid ID %q", tokens[0])
	}
	return uid, nil
}

// GetEnvironmentID returns the environment ID from a resource name.
func GetEnvironmentID(name string) (string, error) {
	tokens, err := GetNameParentTokens(name, EnvironmentNamePrefix)
	if err != nil {
		return "", err
	}
	return tokens[0], nil
}

// GetInstanceID returns the instance ID from a resource name.
func GetInstanceID(name string) (string, error) {
	// the instance request should be instances/{instance-id}
	tokens, err := GetNameParentTokens(name, InstanceNamePrefix)
	if err != nil {
		return "", err
	}
	return tokens[0], nil
}

// GetInstanceDatabaseID returns the instance ID and database ID from a resource name.
func GetInstanceDatabaseID(name string) (string, string, error) {
	// the instance request should be instances/{instance-id}/databases/{database-id}
	tokens, err := GetNameParentTokens(name, InstanceNamePrefix, DatabaseIDPrefix)
	if err != nil {
		return "", "", err
	}
	return tokens[0], tokens[1], nil
}

// GetUserID returns the user ID from a resource name.
func GetUserID(name string) (int, error) {
	return GetUIDFromName(name, UserNamePrefix)
}

// GetConnectedAppID returns the numeric id from a connected app resource name,
// in the form `connectedApps/{id}`.
func GetConnectedAppID(name string) (int64, error) {
	return GetOpenLineageIntID(name, ConnectedAppNamePrefix)
}

// GetUserEmail returns the user email from a resource name.
func GetUserEmail(name string) (string, error) {
	tokens, err := GetNameParentTokens(name, UserNamePrefix)
	if err != nil {
		return "", err
	}
	return tokens[0], nil
}

// GetInstanceDataSourceID returns the instance and data source IDs from a data
// source resource name.
func GetInstanceDataSourceID(name string) (string, string, error) {
	tokens, err := GetNameParentTokens(name, InstanceNamePrefix, DataSourceIDPrefix)
	if err != nil {
		return "", "", err
	}
	return tokens[0], tokens[1], nil
}

// GetIdentityProviderID returns the identity provider ID from a resource name.
func GetIdentityProviderID(name string) (string, error) {
	tokens, err := GetNameParentTokens(name, IdentityProviderNamePrefix)
	if err != nil {
		return "", err
	}
	return tokens[0], nil
}

// GetGroupEmail returns the group email.
func GetGroupEmail(name string) (string, error) {
	tokens, err := GetNameParentTokens(name, GroupPrefix)
	if err != nil {
		return "", err
	}
	return tokens[0], nil
}

// GetNameParentTokens returns the tokens from a resource name.
func GetNameParentTokens(name string, tokenPrefixes ...string) ([]string, error) {
	parts := strings.Split(name, "/")
	if len(parts) != 2*len(tokenPrefixes) {
		return nil, errors.Errorf("invalid request %q", name)
	}

	var tokens []string
	for i, tokenPrefix := range tokenPrefixes {
		if fmt.Sprintf("%s/", parts[2*i]) != tokenPrefix {
			return nil, errors.Errorf("invalid prefix %q in request %q", tokenPrefix, name)
		}
		if parts[2*i+1] == "" {
			return nil, errors.Errorf("empty token in request %q", name)
		}
		tokens = append(tokens, parts[2*i+1])
	}
	return tokens, nil
}

func FormatWorkspace(id string) string {
	return fmt.Sprintf("%s%s", WorkspacePrefix, id)
}

// FormatQualityAgentFile returns the resource name of one delivered file:
// workspaces/{workspace}/qualityAgentFiles/{file}.
func FormatQualityAgentFile(workspaceID, fileID string) string {
	return FormatWorkspace(workspaceID) + "/" + QualityAgentFilePrefix + fileID
}

// FormatReport returns the resource name of one report:
// workspaces/{workspace}/reports/{report}.
func FormatReport(workspaceID, reportID string) string {
	return FormatWorkspace(workspaceID) + "/" + ReportPrefix + reportID
}

// FormatReportComment returns the resource name of one report comment:
// workspaces/{workspace}/reports/{report}/comments/{comment}.
func FormatReportComment(workspaceID, reportID, commentID string) string {
	return FormatReport(workspaceID, reportID) + "/" + ReportCommentPrefix + commentID
}

// ParseReportCommentName splits a comment name into its workspace, report and
// comment ids. It is the one parser for the three-level name, so a route change
// cannot silently disagree with the API.
func ParseReportCommentName(name string) (workspaceID, reportID, commentID string, err error) {
	tokens, err := GetNameParentTokens(name, WorkspacePrefix, ReportPrefix, ReportCommentPrefix)
	if err != nil {
		return "", "", "", err
	}
	return tokens[0], tokens[1], tokens[2], nil
}

// GetNotificationID returns the notification ID from its resource name.
func GetNotificationID(name string) (int64, error) {
	tokens, err := GetNameParentTokens(name, WorkspacePrefix, NotificationPrefix)
	if err != nil {
		return 0, err
	}
	id, err := strconv.ParseInt(tokens[1], 10, 64)
	if err != nil {
		return 0, errors.Errorf("invalid notification ID %q", tokens[1])
	}
	return id, nil
}

// FormatNotification formats a notification resource name.
func FormatNotification(workspaceID string, id int64) string {
	return fmt.Sprintf("%s/%s%d", FormatWorkspace(workspaceID), NotificationPrefix, id)
}

func FormatUserUID(uid int) string {
	return fmt.Sprintf("%s%d", UserNamePrefix, uid)
}

// FormatExternalAccount returns the resource name of one user-linked external
// account: users/{user}/externalAccounts/{account}.
func FormatExternalAccount(userID int, accountID string) string {
	return fmt.Sprintf("%s%d/%s%s", UserNamePrefix, userID, ExternalAccountPrefix, accountID)
}

// ParseExternalAccountName splits a linked external account resource name into
// its user id and account resource id. The account id must be a URL-path-safe
// resource id.
func ParseExternalAccountName(name string) (int, string, error) {
	tokens, err := GetNameParentTokens(name, UserNamePrefix, ExternalAccountPrefix)
	if err != nil {
		return 0, "", err
	}
	userID, err := strconv.Atoi(tokens[0])
	if err != nil {
		return 0, "", errors.Errorf("invalid user id %q", tokens[0])
	}
	if !IsValidResourceID(tokens[1]) {
		return 0, "", errors.Errorf("invalid external account id %q", tokens[1])
	}
	return userID, tokens[1], nil
}

func FormatGroupEmail(email string) string {
	return fmt.Sprintf("%s%s", GroupPrefix, email)
}

func FormatEnvironment(resourceID string) string {
	return fmt.Sprintf("%s%s", EnvironmentNamePrefix, resourceID)
}

func FormatInstance(resourceID string) string {
	return fmt.Sprintf("%s%s", InstanceNamePrefix, resourceID)
}

func FormatDatabase(instance string, database string) string {
	return fmt.Sprintf("%s/%s%s", FormatInstance(instance), DatabaseIDPrefix, database)
}

// FormatDataSource formats a data source resource name.
func FormatDataSource(instanceID, dataSourceID string) string {
	return fmt.Sprintf("%s/%s%s", FormatInstance(instanceID), DataSourceIDPrefix, dataSourceID)
}

func FormatRole(role string) string {
	return fmt.Sprintf("%s%s", RolePrefix, role)
}

// FormatIdentityProviderUID returns the idps/{idp} resource name of an identity
// provider, the form the settings API and the login request name one in.
func FormatIdentityProviderUID(idpID string) string {
	return fmt.Sprintf("%s%s", IdentityProviderNamePrefix, idpID)
}

// roleIDMatcher accepts the role IDs used in `roles/{role}`: a letter followed
// by letters, digits or hyphens. It deliberately allows uppercase because the
// predefined role IDs are camelCased (workspaceAdmin, workspaceMember), unlike
// the lowercased IsValidResourceID used for URL-path resource IDs.
var roleIDMatcher = regexp.MustCompile("^[a-zA-Z]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$")

// IsValidRoleID reports whether id is a syntactically valid role ID.
func IsValidRoleID(id string) bool {
	return roleIDMatcher.MatchString(id)
}

// GetRoleID returns the role ID from a role resource name (`roles/{role}`).
func GetRoleID(name string) (string, error) {
	tokens, err := GetNameParentTokens(name, RolePrefix)
	if err != nil {
		return "", err
	}
	if !IsValidRoleID(tokens[0]) {
		return "", errors.Errorf("invalid role ID %q", tokens[0])
	}
	return tokens[0], nil
}

// GetNotificationChannelID returns the resource id from
// workspaces/{workspace}/notificationChannels/{channel}.
func GetNotificationChannelID(name string) (string, error) {
	parts := strings.Split(name, "/")
	if len(parts) != 4 || parts[0] != "workspaces" || parts[1] == "" || parts[2] != "notificationChannels" {
		return "", errors.Errorf("invalid notification channel name %q", name)
	}
	if !IsValidResourceID(parts[3]) {
		return "", errors.Errorf("invalid notification channel id in %q", name)
	}
	return parts[3], nil
}

// GetNotificationRouteID returns the resource id from
// workspaces/{workspace}/notificationRoutes/{route}.
func GetNotificationRouteID(name string) (string, error) {
	parts := strings.Split(name, "/")
	if len(parts) != 4 || parts[0] != "workspaces" || parts[1] == "" || parts[2] != "notificationRoutes" {
		return "", errors.Errorf("invalid notification route name %q", name)
	}
	if !IsValidResourceID(parts[3]) {
		return "", errors.Errorf("invalid notification route id in %q", name)
	}
	return parts[3], nil
}

// GetNotificationDeliveryID returns the row id from
// workspaces/{workspace}/notificationDeliveries/{delivery}.
func GetNotificationDeliveryID(name string) (int64, error) {
	parts := strings.Split(name, "/")
	if len(parts) != 4 || parts[0] != "workspaces" || parts[1] == "" || parts[2] != "notificationDeliveries" {
		return 0, errors.Errorf("invalid notification delivery name %q", name)
	}
	id, err := strconv.ParseInt(parts[3], 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.Errorf("invalid notification delivery id in %q", name)
	}
	return id, nil
}
