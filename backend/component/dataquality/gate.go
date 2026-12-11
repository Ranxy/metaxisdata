package dataquality

import (
	"slices"
	"time"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// GateVerdict is the decision a gate returns. UNDECIDED is a first-class answer
// because "nothing decided" and "it passed" are different facts: the first is a
// missing signal, and reporting it as a pass is how a gate goes quiet without
// anybody noticing.
type GateVerdict int

const (
	// GateVerdictUndecided means no blocking check failed, but at least one could
	// not decide — or there is no blocking check at all.
	GateVerdictUndecided GateVerdict = iota
	// GateVerdictPassed means every blocking check has a current result and none
	// failed.
	GateVerdictPassed
	// GateVerdictBlocked means at least one blocking check's newest result is FAIL.
	GateVerdictBlocked
)

// GateCheckOutcome is what one blocking check contributed to a verdict.
type GateCheckOutcome int

const (
	// GateCheckUndecided means the check has no result that speaks about its
	// current definition and the run that would produce one has not happened.
	GateCheckUndecided GateCheckOutcome = iota
	GateCheckPass
	GateCheckFail
)

// GateTarget is one target the caller asked the gate about.
type GateTarget struct {
	GUID     string
	MetaType storepb.MetaType
}

// GateOptions are the inputs of a gate evaluation that are not a stored row.
type GateOptions struct {
	// MaxAge is how old a passing result may be and still count as a decision.
	// Zero means age never invalidates a result. It never invalidates a FAIL.
	MaxAge time.Duration
	// Now is the instant the verdict is computed at.
	Now time.Time
}

// GateCheck is one blocking check, the evidence behind its outcome and what that
// outcome is.
type GateCheck struct {
	Rule *store.QualityRuleMessage
	// Execution is the rule's newest completed execution; nil when it has none.
	Execution *store.QualityExecutionMessage
	Outcome   GateCheckOutcome
	// Stale reports that the execution does not speak about the rule as it stands:
	// it judged an older revision, or it is older than MaxAge. It is separate from
	// Outcome because a stale FAIL still fails.
	Stale bool
	// Paused reports that the rule is suspended, so it cannot decide.
	Paused bool
}

// EvaluateGate decides a set of targets from the newest results of their blocking
// checks. targets are the targets the caller asked about; rules are their live
// rules, including paused and non-blocking ones; latest is each rule's newest
// completed execution keyed by rule id, as Store.ListLatestQualityExecutions
// returns it.
//
// The verdict is the worst news among the blocking checks: any FAIL blocks, else
// any undecided check leaves the gate undecided, else it passed. A requested target
// with no blocking check at all is undecided rather than passed — nothing was asked
// about it, so nothing was answered.
func EvaluateGate(targets []GateTarget, rules []*store.QualityRuleMessage, latest map[int64]*store.QualityExecutionMessage, options GateOptions) (GateVerdict, []GateCheck) {
	checks := make([]GateCheck, 0, len(rules))
	for _, rule := range rules {
		if rule == nil || Enforcement(rule) != storepb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_BLOCK {
			continue
		}
		checks = append(checks, gateCheckFor(rule, gateEvidenceFor(rule, latest[rule.ID]), options))
	}
	// The order the store returns rules in is not part of the contract, so sort for
	// a stable answer: a gate output is compared between runs and by humans.
	slices.SortFunc(checks, func(left, right GateCheck) int {
		if left.Rule.TargetGUID != right.Rule.TargetGUID {
			if left.Rule.TargetGUID < right.Rule.TargetGUID {
				return -1
			}
			return 1
		}
		switch {
		case left.Rule.ID < right.Rule.ID:
			return -1
		case left.Rule.ID > right.Rule.ID:
			return 1
		default:
			return 0
		}
	})

	if len(targets) == 0 {
		// Nothing was asked about, so nothing was answered. The RPC refuses this,
		// but the function states it too: silence is never health.
		return GateVerdictUndecided, checks
	}
	verdict := GateVerdictPassed
	for _, check := range checks {
		switch check.Outcome {
		case GateCheckFail:
			return GateVerdictBlocked, checks
		case GateCheckPass:
		case GateCheckUndecided:
			verdict = GateVerdictUndecided
		default:
			// An outcome this build does not define is not a pass.
			verdict = GateVerdictUndecided
		}
	}
	// A target nobody guards is not covered by its neighbours' passes.
	gated := make(map[store.MetaGUIDKey]struct{}, len(checks))
	for _, check := range checks {
		gated[gateTargetKey(check.Rule)] = struct{}{}
	}
	for _, target := range targets {
		if _, ok := gated[store.MetaGUIDKey{GUID: target.GUID, ObjectType: target.MetaType}]; !ok {
			return GateVerdictUndecided, checks
		}
	}
	return verdict, checks
}

// gateTargetKey is the identity a rule targets: the GUID and its object type, which
// is the pair the store indexes.
func gateTargetKey(rule *store.QualityRuleMessage) store.MetaGUIDKey {
	return store.MetaGUIDKey{GUID: rule.TargetGUID, ObjectType: rule.TargetType}
}

// gateEvidenceFor drops an execution that judged a target the rule no longer
// watches. Moving a check to another table keeps its history, and the newest result
// then describes the old table: reporting a pre-move failure against the new one
// would block a table nothing has looked at, and reporting a pre-move pass would
// vouch for data that was never read.
func gateEvidenceFor(rule *store.QualityRuleMessage, execution *store.QualityExecutionMessage) *store.QualityExecutionMessage {
	if execution == nil {
		return nil
	}
	if execution.TargetGUID != rule.TargetGUID || execution.TargetType != rule.TargetType {
		return nil
	}
	return execution
}

// gateCheckFor decides one blocking check from its newest completed execution.
//
// The asymmetry is deliberate: a FAIL is never invalidated by age, because "I saw
// it broken" is evidence and "I have not looked" is not evidence of health. Only a
// passing result expires.
func gateCheckFor(rule *store.QualityRuleMessage, execution *store.QualityExecutionMessage, options GateOptions) GateCheck {
	check := GateCheck{
		Rule:      rule,
		Execution: execution,
		Paused:    rule.State == storepb.QualityRuleState_QUALITY_RULE_STATE_PAUSED,
	}
	if check.Paused {
		// A suspended check cannot decide anything. Reporting it as absent would let
		// a rule paused for a migration keep the gate passing forever.
		check.Outcome = GateCheckUndecided
		return check
	}
	if execution == nil {
		check.Outcome = GateCheckUndecided
		return check
	}
	check.Stale = gateCheckIsStale(rule, execution, options)
	if execution.Status == storepb.QualityStatus_QUALITY_STATUS_FAIL {
		// The failure still blocks; Stale tells the reader it is old news.
		check.Outcome = GateCheckFail
		return check
	}
	// The judged verdicts other than FAIL — PASS, and WARN which is inside the fail
	// bounds and therefore announced rather than enforced — are the ones that can
	// pass. Everything else, including a status this build does not know, means the
	// data was not judged, which is never a pass.
	if !isJudgedVerdict(execution.Status) {
		check.Outcome = GateCheckUndecided
		return check
	}
	if check.Stale {
		check.Outcome = GateCheckUndecided
		return check
	}
	check.Outcome = GateCheckPass
	return check
}

// gateCheckIsStale reports whether the execution is evidence about something other
// than the rule as it stands: an older revision of it, or a moment too long ago.
func gateCheckIsStale(rule *store.QualityRuleMessage, execution *store.QualityExecutionMessage, options GateOptions) bool {
	if execution.RuleRevision < rule.Revision {
		// The thresholds were edited after this result: it answered a different
		// question. Comparing to the current revision (not equality) also keeps a
		// result that outlived a rollback honest.
		return true
	}
	if options.MaxAge <= 0 {
		return false
	}
	return options.Now.Sub(gateExecutionTime(execution)) > options.MaxAge
}

// gateExecutionTime is when the execution reached its verdict, which is the moment
// the evidence is about. A completed execution always carries FinishedAt; the
// fallback keeps a row written before that column existed from reading as infinitely
// old.
func gateExecutionTime(execution *store.QualityExecutionMessage) time.Time {
	if !execution.FinishedAt.IsZero() {
		return execution.FinishedAt
	}
	return execution.StartedAt
}

// Enforcement reads a rule's enforcement, resolving UNSPECIFIED to WARN_ONLY. The
// column is never zero, but a message built in a test or by an older writer may be,
// and the safe reading of "nobody said" is "it must not block anything".
func Enforcement(rule *store.QualityRuleMessage) storepb.QualityRuleEnforcement {
	if rule.Enforcement == storepb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_BLOCK {
		return storepb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_BLOCK
	}
	return storepb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_WARN_ONLY
}
