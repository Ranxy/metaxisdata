package agentrunner

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/permission"
	"github.com/Ranxy/metaxisdata/backend/common/resource"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const (
	// maxWhoamiChecks bounds the owned-check list in one whoami result.
	maxWhoamiChecks = 20
	// maxWhoamiScopes bounds the scope list in one whoami result.
	maxWhoamiScopes = 20
)

// whoamiCheck is one in-scope check the verified speaker owns. It deliberately
// omits the owner/principal id: every row is the speaker's own check.
type whoamiCheck struct {
	Name   string `json:"name"`
	Number int64  `json:"number"`
	Title  string `json:"title"`
	Target string `json:"target"`
	State  string `json:"state"`
}

// whoamiScope is a readable quality-management scope. Database and instance
// scopes are rendered as product resource names, not internal principal data.
type whoamiScope struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

// whoamiQualityScopeReader is the slice of the IAM authorizer the owner-lane
// whoami needs to report the speaker's own scoped grants.
type whoamiQualityScopeReader interface {
	Scopes(ctx context.Context, principal *store.UserMessage, perm permission.Permission) (resource.ScopeSet, error)
}

// whoamiCapability is one capability label and the permission that grants it.
type whoamiCapability struct {
	label string
	perm  permission.Permission
}

var whoamiCapabilities = []whoamiCapability{
	{label: "manage_checks", perm: permission.DataQualityRulesCreate},
	{label: "run_checks", perm: permission.DataQualityRulesRun},
	{label: "review_issues", perm: permission.DataQualityIssuesUpdate},
	{label: "publish_contracts", perm: permission.DataQualityContractsPublish},
	{label: "suggest_checks", perm: permission.DataQualitySuggest},
	{label: "manage_agents", perm: permission.DataQualityAgentsManage},
}

// whoami is the owner-lane identity read. It reports the verified speaker of the
// current wake, their relation to the agent and the scope facts the model may
// state: owned checks inside this agent's database scope, quality-management
// scopes, owned agents and a short capability summary. It never returns a
// principal id, contact data, IAM groups or raw grants, and never turns the
// speaker into authority for a tool call.
func (e *Engine) whoami(ctx context.Context, session *store.QualityAgentSessionMessage, agent *store.QualityAgentMessage, arguments string, control *wakeControl) (string, error) {
	if isCollabSession(session) {
		return e.groupWhoami(ctx, session, agent, arguments)
	}
	if !isLeadSession(session) {
		return "", errors.New("whoami is available in the owner conversation or a bound group room")
	}
	var input struct{}
	if err := decodeWhoamiArguments(arguments, &input); err != nil {
		return "", err
	}
	if control == nil || len(control.ownerSpeakers) != 1 {
		return marshalJSON(map[string]any{
			"status":  "no_single_speaker",
			"message": "This wake has no single verified human speaker; whoami cannot identify a person here. Do not assume the owner spoke.",
		})
	}
	speaker := control.ownerSpeakers[0]
	payload := map[string]any{"relation": string(speaker.Relation)}
	if name := strings.TrimSpace(common.TruncateUTF8Bytes(strings.TrimSpace(speaker.DisplayName), maxSpeakerNameBytes)); name != "" {
		payload["display_name"] = name
	}
	if !speaker.active() {
		payload["message"] = "This speaker's account is no longer an active workspace member."
		return marshalJSON(payload)
	}
	user, err := e.store.GetUserByID(ctx, int(speaker.PrincipalID))
	if err != nil {
		return "", errors.Wrap(err, "failed to read the wake speaker")
	}
	if user == nil || user.MemberDeleted || user.Type != storepb.PrincipalType_END_USER {
		payload["relation"] = string(speakerIsInactive)
		payload["message"] = "This speaker's account is no longer an active workspace member."
		return marshalJSON(payload)
	}

	checks, checkCount, err := e.whoamiOwnedChecks(ctx, session.WorkspaceID, agent, speaker.PrincipalID)
	if err != nil {
		return "", err
	}
	payload["owned_checks"] = map[string]any{
		"count":     checkCount,
		"items":     checks,
		"truncated": checkCount > len(checks),
	}

	scopes, err := e.whoamiQualityScopes(ctx, user)
	if err != nil {
		return "", err
	}
	if scopes != nil {
		payload["quality_scopes"] = scopes
	}

	agents, err := e.store.ListQualityAgents(ctx)
	if err != nil {
		return "", errors.Wrap(err, "failed to read the agent owners")
	}
	ownedAgents := 0
	for _, owned := range agents {
		if owned != nil && owned.OwnerPrincipalID != nil && *owned.OwnerPrincipalID == speaker.PrincipalID {
			ownedAgents++
		}
	}
	payload["owned_agents"] = ownedAgents

	capabilities, err := e.whoamiCan(ctx, user)
	if err != nil {
		return "", err
	}
	payload["can"] = capabilities
	return marshalJSON(payload)
}

// decodeWhoamiArguments accepts no fields for the owner lane and only
// room_message for the group lane; an unknown or user-shaped argument is refused
// instead of silently ignored, so whoami cannot become a member lookup.
func decodeWhoamiArguments(arguments string, target any) error {
	trimmed := strings.TrimSpace(arguments)
	if trimmed == "" {
		return nil
	}
	decoder := json.NewDecoder(strings.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return errors.Wrap(err, "invalid whoami arguments")
	}
	return nil
}

// whoamiOwnedChecks lists the checks the speaker owns inside the agent's
// database scope. Checks outside the scope are neither listed nor counted: whoami
// must not become a read path around the agent's scope.
func (e *Engine) whoamiOwnedChecks(ctx context.Context, workspaceID string, agent *store.QualityAgentMessage, principalID int32) ([]whoamiCheck, int, error) {
	empty := []whoamiCheck{}
	if agent == nil || agent.ID <= 0 || principalID <= 0 {
		return empty, 0, nil
	}
	databases, err := e.store.ListQualityAgentDatabases(ctx, agent.ID)
	if err != nil {
		return nil, 0, errors.Wrap(err, "failed to read the agent's database scope")
	}
	scopes := make([]resource.Scope, 0, len(databases))
	for _, databaseRef := range databases {
		instanceID, databaseName, parseErr := common.GetInstanceDatabaseID(databaseRef)
		if parseErr != nil {
			continue
		}
		scopes = append(scopes, resource.NewScope(resource.TypeDatabase, common.BuildMetaGUID(instanceID, databaseName)))
	}
	if len(scopes) == 0 {
		return empty, 0, nil
	}
	ownerID := principalID
	base := &store.FindQualityRuleMessage{OwnerID: &ownerID, Scopes: scopes}
	count, err := e.store.CountQualityRules(ctx, base)
	if err != nil {
		return nil, 0, errors.Wrap(err, "failed to count the speaker's checks")
	}
	limit := maxWhoamiChecks
	find := *base
	find.Limit = &limit
	rules, err := e.store.ListQualityRules(ctx, &find)
	if err != nil {
		return nil, 0, errors.Wrap(err, "failed to read the speaker's checks")
	}
	workspace := common.FormatWorkspace(workspaceID)
	items := make([]whoamiCheck, 0, len(rules))
	for _, rule := range rules {
		if rule == nil {
			continue
		}
		items = append(items, whoamiCheck{
			Name:   workspace + "/qualityRules/" + rule.ResourceID,
			Number: rule.Number,
			Title:  rule.Title,
			Target: rule.TargetGUID,
			State:  strings.TrimPrefix(rule.State.String(), "QUALITY_RULE_STATE_"),
		})
	}
	return items, count, nil
}

// whoamiQualityScopes reports the speaker's own quality-management scopes from
// the existing authorizer. A workspace-wide permission reads as one workspace
// scope; otherwise metadata scopes are rendered as product resource names. It
// returns nil when the process has no scope reader (focused tests).
func (e *Engine) whoamiQualityScopes(ctx context.Context, user *store.UserMessage) ([]whoamiScope, error) {
	reader, ok := e.checker.(whoamiQualityScopeReader)
	if !ok {
		return nil, nil
	}
	var scopes resource.ScopeSet
	for _, perm := range []permission.Permission{
		permission.DataQualityRulesCreate,
		permission.DataQualityRulesUpdate,
		permission.DataQualityRulesRun,
	} {
		next, err := reader.Scopes(ctx, user, perm)
		if err != nil {
			return nil, errors.Wrap(err, "failed to read the speaker's quality scopes")
		}
		scopes.Union(next)
	}
	if scopes.All {
		return []whoamiScope{{Type: "workspace", Name: "workspace"}}, nil
	}
	normalized := scopes.Normalize()
	items := make([]whoamiScope, 0, len(normalized.Scopes))
	seen := map[string]bool{}
	for _, scope := range normalized.MetadataScopes() {
		name := ""
		switch scope.Type {
		case resource.TypeDatabase:
			if parts := common.SplitMetaGUID(scope.ID); len(parts) >= 2 {
				name = common.FormatDatabase(parts[0], parts[1])
			} else {
				name = scope.ID
			}
		case resource.TypeInstance:
			name = common.FormatInstance(scope.ID)
		default:
			name = scope.Type.String() + ":" + scope.ID
		}
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		items = append(items, whoamiScope{Type: scope.Type.String(), Name: name})
	}
	slices.SortFunc(items, func(a, b whoamiScope) int {
		return strings.Compare(a.Name, b.Name)
	})
	if len(items) > maxWhoamiScopes {
		items = items[:maxWhoamiScopes]
	}
	return items, nil
}

// whoamiCan is the short capability summary for the speaker. Every active member
// has the workspace read baseline; the remaining labels follow the permissions
// the same authorizer the product uses would grant.
func (e *Engine) whoamiCan(ctx context.Context, user *store.UserMessage) ([]string, error) {
	capabilities := []string{"read_quality_data"}
	if e.checker == nil {
		return capabilities, nil
	}
	for _, capability := range whoamiCapabilities {
		ok, err := e.checker.CheckPermission(ctx, capability.perm, user)
		if err != nil {
			return nil, errors.Wrap(err, "failed to resolve the speaker's capabilities")
		}
		if ok {
			capabilities = append(capabilities, capability.label)
		}
	}
	return capabilities, nil
}
