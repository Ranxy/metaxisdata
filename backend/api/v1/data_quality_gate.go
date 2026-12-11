package v1

import (
	"context"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/common/permission"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// maxQualityGateTargets bounds one gate call. It is a read for a pipeline step, not
// a directory query: a caller asking about more targets than this is building a
// report and should use the target directory instead.
const maxQualityGateTargets = 50

// maxQualityGateMaxAge is the longest age limit the gate accepts. Any longer and the
// conversion to a duration overflows; a caller who means "never expire" passes 0.
const maxQualityGateMaxAge = 100 * 365 * 24 * time.Hour

// GetQualityGate decides whether the requested targets may be used, from the newest
// results of their blocking checks.
//
// It refuses a target the metadata registry does not know rather than reporting that
// target as passing: the whole point of the call is to notice when nothing is
// watching, and a mistyped GUID in a pipeline definition would otherwise produce
// exactly the same answer as a table nobody gated.
func (s *DataQualityService) GetQualityGate(ctx context.Context, req *connect.Request[v1pb.GetQualityGateRequest]) (*connect.Response[v1pb.QualityGate], error) {
	workspaceID, err := s.workspaceID(ctx, req.Msg.GetParent())
	if err != nil {
		return nil, err
	}
	guids := qualityGateTargetGUIDs(req.Msg.GetTargetGuids())
	if len(guids) == 0 {
		return nil, connectErrorInvalid("at least one target is required")
	}
	if len(guids) > maxQualityGateTargets {
		return nil, connectErrorInvalid("at most %d targets may be asked about at once", maxQualityGateTargets)
	}
	if req.Msg.GetMaxAgeSeconds() < 0 {
		return nil, connectErrorInvalid("max_age_seconds must not be negative")
	}
	// Beyond this the multiplication below would overflow into a short duration and
	// silently expire every passing result, so an absurd age is refused rather than
	// read as "no limit" — 0 already means that.
	if req.Msg.GetMaxAgeSeconds() > int64(maxQualityGateMaxAge/time.Second) {
		return nil, connectErrorInvalid("max_age_seconds must be at most %d", int64(maxQualityGateMaxAge/time.Second))
	}

	// The permission is asked per target, the same way every other scoped quality
	// method asks. `rules.list` sits in the workspaceMember baseline, so this admits a
	// member for any target today — which is the same reach ListQualityRules has, and
	// deliberate: the gate reads evidence a member can already list. The loop is the
	// declared check, and it becomes the narrower boundary on the day that permission
	// leaves the baseline.
	for _, guid := range guids {
		if err := s.requireQualityTargetPermission(ctx, permission.DataQualityRulesList, guid); err != nil {
			return nil, err
		}
	}

	targets, err := s.qualityGateTargets(ctx, guids)
	if err != nil {
		return nil, err
	}
	rules, err := s.qualityGateRules(ctx, targets)
	if err != nil {
		return nil, err
	}
	// Only completed executions count: a planned run is not a result, which is why
	// the store's latest form filters on the COMPLETED lifecycle.
	latest, err := s.latestQualityExecutions(ctx, rules)
	if err != nil {
		return nil, err
	}

	evaluated := time.Now().UTC()
	verdict, checks := dataquality.EvaluateGate(targets, rules, latest, dataquality.GateOptions{
		MaxAge: time.Duration(req.Msg.GetMaxAgeSeconds()) * time.Second,
		Now:    evaluated,
	})

	response := &v1pb.QualityGate{
		Verdict:            convertQualityGateVerdict(verdict),
		BlockingCheckCount: int32(len(checks)),
		EvaluateTime:       timestamppb.New(evaluated),
	}
	for _, check := range checks {
		response.Checks = append(response.Checks, convertQualityGateCheck(workspaceID, check))
	}
	return connect.NewResponse(response), nil
}

// qualityGateTargetGUIDs trims, drops empty entries and de-duplicates the requested
// GUIDs while keeping the caller's order, so the per-target permission checks run
// once per target and the request cannot be inflated by repeats.
func qualityGateTargetGUIDs(requested []string) []string {
	guids := make([]string, 0, len(requested))
	seen := make(map[string]struct{}, len(requested))
	for _, guid := range requested {
		trimmed := strings.TrimSpace(guid)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		guids = append(guids, trimmed)
	}
	return guids
}

// qualityGateTargets resolves the requested GUIDs to their targets and refuses one
// the registry does not know.
func (s *DataQualityService) qualityGateTargets(ctx context.Context, guids []string) ([]dataquality.GateTarget, error) {
	resources, err := s.store.ListMetaRegistry(ctx, &store.FindMetaRegistryResourceMessage{GUIDs: &guids})
	if err != nil {
		return nil, errors.Wrap(err, "failed to resolve the gate targets")
	}
	// A GUID may name more than one object type, and every row becomes a target in
	// its own right: gating a name that is registered twice and watched once is
	// undecided rather than passed, which is the safe reading of an ambiguous name.
	byGUID := make(map[string][]storepb.MetaType, len(guids))
	for _, resource := range resources {
		byGUID[resource.GUID] = append(byGUID[resource.GUID], resource.ObjectType)
	}
	targets := make([]dataquality.GateTarget, 0, len(guids))
	for _, guid := range guids {
		types := byGUID[guid]
		if len(types) == 0 {
			return nil, connect.NewError(connect.CodeNotFound, errors.Errorf(
				"target %q is not in the metadata registry; it may have been dropped, or the GUID is wrong", guid))
		}
		for _, metaType := range types {
			targets = append(targets, dataquality.GateTarget{GUID: guid, MetaType: metaType})
		}
	}
	return targets, nil
}

// qualityGateRules reads the live rules of the requested targets. Archived rules are
// excluded by the store's default, because an archived check does not gate anything.
func (s *DataQualityService) qualityGateRules(ctx context.Context, targets []dataquality.GateTarget) ([]*store.QualityRuleMessage, error) {
	keys := make([]store.MetaGUIDKey, 0, len(targets))
	for _, target := range targets {
		keys = append(keys, store.MetaGUIDKey{GUID: target.GUID, ObjectType: target.MetaType})
	}
	rules, err := s.store.ListQualityRulesByTargets(ctx, keys)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the gate targets' quality rules")
	}
	return rules, nil
}

// convertQualityGateVerdict maps the component's decision onto its public value.
func convertQualityGateVerdict(verdict dataquality.GateVerdict) v1pb.QualityGateVerdict {
	switch verdict {
	case dataquality.GateVerdictPassed:
		return v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_PASSED
	case dataquality.GateVerdictBlocked:
		return v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_BLOCKED
	case dataquality.GateVerdictUndecided:
		return v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_UNDECIDED
	default:
		return v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_UNSPECIFIED
	}
}

// convertQualityGateCheck renders one blocking check and its evidence.
func convertQualityGateCheck(workspaceID string, check dataquality.GateCheck) *v1pb.QualityGateCheck {
	converted := &v1pb.QualityGateCheck{
		TargetGuid: check.Rule.TargetGUID,
		MetaType:   v1pb.MetaType(check.Rule.TargetType),
		Rule:       formatQualityRuleName(workspaceID, check.Rule.ResourceID),
		Title:      check.Rule.Title,
		Severity:   v1pb.QualitySeverity(check.Rule.Severity),
		Outcome:    convertQualityGateOutcome(check.Outcome),
		Stale:      check.Stale,
		Paused:     check.Paused,
	}
	if check.Execution != nil {
		converted.Status = v1pb.QualityStatus(check.Execution.Status)
		finishTime := check.Execution.FinishedAt
		if finishTime.IsZero() {
			finishTime = check.Execution.StartedAt
		}
		converted.FinishTime = timestamppb.New(finishTime)
	}
	return converted
}

// convertQualityGateOutcome maps one check's contribution onto its public value.
func convertQualityGateOutcome(outcome dataquality.GateCheckOutcome) v1pb.QualityGateOutcome {
	switch outcome {
	case dataquality.GateCheckPass:
		return v1pb.QualityGateOutcome_QUALITY_GATE_OUTCOME_PASS
	case dataquality.GateCheckFail:
		return v1pb.QualityGateOutcome_QUALITY_GATE_OUTCOME_FAIL
	case dataquality.GateCheckUndecided:
		return v1pb.QualityGateOutcome_QUALITY_GATE_OUTCOME_UNDECIDED
	default:
		return v1pb.QualityGateOutcome_QUALITY_GATE_OUTCOME_UNSPECIFIED
	}
}
