package cmd

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"github.com/spf13/cobra"

	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/cli/client"
	"github.com/Ranxy/metaxisdata/cli/output"
)

// gateFailOn is which verdict the caller wants to fail the invocation.
type gateFailOn string

const (
	// failOnBlock fails on BLOCKED only: the gate exists to stop a run when a
	// blocking check failed, and nothing else is a finding about the data.
	failOnBlock gateFailOn = "block"
	// failOnUndecided also fails when the gate could not decide, which is the
	// setting a release pipeline wants: "I cannot tell" stops the release.
	failOnUndecided gateFailOn = "undecided"
	// failOnNever reports the verdict without failing, for a report step.
	failOnNever gateFailOn = "never"
)

const (
	// qualityPollInterval is how often a waiting run asks the server whether the
	// checks finished. The server answers from one row per execution, so a short
	// interval costs almost nothing and keeps a pipeline step responsive.
	qualityPollInterval = 2 * time.Second
	// defaultGateMaxAge is how old a passing result may be and still count as a
	// decision for `gate`. A day matches the tightest schedule the target cadence
	// allows and is loose enough for a nightly check called by a morning pipeline.
	defaultGateMaxAge = 24 * time.Hour
)

// gatePolicy is the two settings that decide how an invocation reports a verdict.
// It is a value rather than package-level flags because both subcommands produce one:
// a shared struct is how one command ends up printing the other's policy.
type gatePolicy struct {
	FailOn gateFailOn
	// MaxAge is how old a passing result may be and still count as a decision.
	MaxAge time.Duration
}

func newQualityCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "quality",
		Short: "Ask what a target's blocking quality checks decided",
	}
	cmd.AddCommand(newQualityGateCmd(), newQualityRunCmd())
	return cmd
}

// gateFlagSet is `quality gate`'s own flags, kept apart from the run command's.
type gateFlagSet struct {
	targets  []string
	maxAge   time.Duration
	failOn   string
	failOpen bool
}

var gateFlags gateFlagSet

func newQualityGateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "gate",
		Short: "Exit non-zero when a target's blocking checks did not pass",
		Long: `Decide whether one or more targets may be used, from their blocking checks.

A check only blocks when someone marked it for it; a check left alone announces
its failures and stops nothing. The gate reads the newest completed result of each
blocking check and answers one of three ways:

  PASSED     every blocking check has a current result and none of them failed
  BLOCKED    at least one blocking check's newest result is FAIL
  UNDECIDED  nothing failed, but something could not decide: a check that never
             ran, a paused check, a result older than --max-age, a result that
             judged an older revision of the check, or a target with no blocking
             check at all

A failure is never invalidated by age, because "I saw it broken" is evidence and
"I have not looked" is not evidence of health. Only a passing result expires.

Wire it into a scheduler as an ordinary shell step:

  mxd quality gate --target "$TABLE_GUID" --fail-on undecided

Exit status 7 means the gate did not pass. Any other non-zero status means the
command itself could not run, which a retry may fix; --fail-open turns the
transient kinds into a success for a pipeline that must not stop on infrastructure
trouble. It never covers a caller mistake such as a wrong GUID or a missing
permission, because swallowing those would disarm the gate exactly where it is
misconfigured.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			policy, err := gateFlags.policy()
			if err != nil {
				return err
			}
			connection, err := current.connect()
			if err != nil {
				return err
			}

			gate, err := fetchQualityGate(cmd.Context(), connection, gateFlags.targets, policy)
			if err != nil {
				if gateFlags.failOpen && gateFailOpenCovers(err) {
					return failOpen(gate, err, policy)
				}
				return err
			}
			if err := current.out.Envelope(gateEnvelope(gate, policy), gateRows(gate)); err != nil {
				return err
			}
			current.out.Progress("%s", gateSummary(gate))
			return gateExitError(gate, policy.FailOn)
		},
	}

	cmd.Flags().StringArrayVar(&gateFlags.targets, "target", nil, "metadata GUID of a target to decide; repeat for several")
	cmd.Flags().DurationVar(&gateFlags.maxAge, "max-age", defaultGateMaxAge, "how old a passing result may be and still count; 0 accepts any age")
	cmd.Flags().StringVar(&gateFlags.failOn, "fail-on", string(failOnBlock), "which verdict fails the command: block, undecided or never")
	cmd.Flags().BoolVar(&gateFlags.failOpen, "fail-open", false, "exit successfully when the gate cannot be evaluated for a transient reason")
	return cmd
}

// policy validates the gate's flags into the pair the reporting needs.
func (f gateFlagSet) policy() (gatePolicy, error) {
	failOn, err := parseGateFailOn(f.failOn)
	if err != nil {
		return gatePolicy{}, err
	}
	if len(f.targets) == 0 {
		return gatePolicy{}, client.Usage("at least one --target is required")
	}
	if f.maxAge < 0 {
		return gatePolicy{}, client.Usage("--max-age must not be negative")
	}
	return gatePolicy{FailOn: failOn, MaxAge: f.maxAge}, nil
}

// runFlagSet is `quality run`'s own flags, kept apart from the gate command's.
type runFlagSet struct {
	targets     []string
	failOn      string
	failOpen    bool
	waitTimeout time.Duration
}

var runFlags runFlagSet

func newQualityRunCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "run",
		Short: "Run a target's checks now, wait for them, then apply the gate",
		Long: `Run every enabled check of a target now and wait for the results.

This is the command to put in a pipeline when the checks have to judge the data
that was just loaded, rather than whatever the target's own schedule last ran. It
composes the two halves: queue the checks, poll them to a verdict, then ask the gate
the same question ` + "`mxd quality gate`" + ` asks and exit the same way.

The run uses the target's enabled checks, so a paused check is not executed — but a
paused check that is marked blocking still keeps the target undecided, exactly as it
does for ` + "`mxd quality gate`" + `. Only the results of this run count: a result
recorded before the run started is stale, so an abandoned check leaves the gate
undecided instead of letting an earlier pass answer for data nobody judged.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			failOn, err := parseGateFailOn(runFlags.failOn)
			if err != nil {
				return err
			}
			if len(runFlags.targets) == 0 {
				return client.Usage("at least one --target is required")
			}
			if runFlags.waitTimeout <= 0 {
				return client.Usage("--wait-timeout must be positive")
			}
			connection, err := current.connect()
			if err != nil {
				return err
			}

			started := time.Now()
			queued, err := queueQualityRuns(cmd.Context(), connection, runFlags.targets)
			if err != nil {
				return runFailure(err, policyForFailure(failOn, started))
			}
			completed, err := waitForQualityExecutions(cmd.Context(), connection, queued, runFlags.waitTimeout)
			if err != nil {
				return runFailure(err, policyForFailure(failOn, started))
			}
			// The gate must answer from this run's results. A result is fresh when it
			// finished after the run started, which is exactly max_age = the elapsed
			// window; anything older is evidence about data nobody just judged.
			policy := policyForFailure(failOn, started)
			gate, err := fetchQualityGate(cmd.Context(), connection, runFlags.targets, policy)
			if err != nil {
				return runFailure(err, policy)
			}

			executions, err := output.ProtoValues(completed)
			if err != nil {
				return err
			}
			rows := append(qualityExecutionRows(completed), output.Row{})
			if err := current.out.Envelope(map[string]any{
				"executions": executions,
				"gate":       gateEnvelope(gate, policy),
			}, append(rows, gateRows(gate)...)); err != nil {
				return err
			}
			current.out.Progress("%s", gateSummary(gate))
			return gateExitError(gate, failOn)
		},
	}

	cmd.Flags().StringArrayVar(&runFlags.targets, "target", nil, "metadata GUID of a target whose checks should run; repeat for several")
	cmd.Flags().DurationVar(&runFlags.waitTimeout, "wait-timeout", 15*time.Minute, "how long to wait for the checks to finish")
	cmd.Flags().StringVar(&runFlags.failOn, "fail-on", string(failOnBlock), "which gate verdict fails the command: block, undecided or never")
	cmd.Flags().BoolVar(&runFlags.failOpen, "fail-open", false, "exit successfully when the checks or the gate fail for a transient reason")
	return cmd
}

// policyForFailure builds the reporting policy for a run: its age bound is the
// elapsed window, so only a result recorded after the run started counts. The
// one-second floor matters — a sub-second run would otherwise report 0, which the
// server reads as "any age" and would let an arbitrary old pass answer for it.
func policyForFailure(failOn gateFailOn, started time.Time) gatePolicy {
	elapsed := time.Since(started)
	if elapsed < time.Second {
		elapsed = time.Second
	}
	return gatePolicy{FailOn: failOn, MaxAge: elapsed}
}

// runFailure applies --fail-open to a run's error.
func runFailure(err error, policy gatePolicy) error {
	if runFlags.failOpen && gateFailOpenCovers(err) {
		return failOpen(nil, err, policy)
	}
	return err
}

// gateFailOpenCovers reports whether an error is the command's own trouble rather
// than a statement about the data or the caller's input. Only the transient kinds
// qualify: a wrong GUID, a missing permission or a malformed request are the caller's
// to fix, and letting --fail-open swallow them would leave a gate silently disarmed.
func gateFailOpenCovers(err error) bool {
	switch output.CodeOf(err) {
	case "unavailable", "timeout", "internal", "resource_exhausted":
		return true
	default:
		return false
	}
}

// failOpen reports the error and succeeds, with a document on stdout so the promise
// that stdout carries exactly one JSON document holds on this path too.
func failOpen(gate *v1pb.QualityGate, err error, policy gatePolicy) error {
	document := gateEnvelope(gate, policy)
	document["failOpen"] = map[string]string{"code": output.CodeOf(err), "message": err.Error()}
	if err := current.out.Envelope(document, []output.Row{
		{"VERDICT", "NOT EVALUATED"},
		{"--fail-open stopped:", output.CodeOf(err)},
	}); err != nil {
		return err
	}
	current.out.WriteError(output.Error{Code: output.CodeOf(err), Message: err.Error()})
	current.out.Progress("--fail-open: the gate could not be evaluated, not failing the run")
	return nil
}

// parseGateFailOn validates the --fail-on value. An unknown value is the caller's
// mistake rather than "no threshold", because silently widening the check would
// hide the typo that disarmed a gate.
func parseGateFailOn(value string) (gateFailOn, error) {
	switch gateFailOn(strings.ToLower(strings.TrimSpace(value))) {
	case failOnBlock:
		return failOnBlock, nil
	case failOnUndecided:
		return failOnUndecided, nil
	case failOnNever:
		return failOnNever, nil
	default:
		return "", client.Usage("unknown --fail-on value %q, expected block, undecided or never", value)
	}
}

// gateExitError turns a verdict into the command's result. The mapping is the whole
// of the CLI's gate policy: which verdicts count as a failure is the caller's
// choice, and everything else about the verdict is the server's.
func gateExitError(gate *v1pb.QualityGate, failOn gateFailOn) error {
	switch gate.GetVerdict() {
	case v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_BLOCKED:
		if failOn == failOnNever {
			return nil
		}
		return &client.GateFailedError{Verdict: gateVerdictName(gate.GetVerdict())}
	case v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_PASSED:
		return nil
	default:
		// UNDECIDED, and anything else: a verdict this build cannot read is not a
		// pass, so it takes the same path as "could not tell".
		if failOn != failOnUndecided {
			return nil
		}
		return &client.GateFailedError{
			Verdict:   gateVerdictName(gate.GetVerdict()),
			Undecided: undecidedCheckCount(gate),
		}
	}
}

// undecidedCheckCount counts the checks that could not decide, so the failure
// message points at what is missing rather than restating the verdict.
func undecidedCheckCount(gate *v1pb.QualityGate) int {
	count := 0
	for _, check := range gate.GetChecks() {
		if check.GetOutcome() == v1pb.QualityGateOutcome_QUALITY_GATE_OUTCOME_UNDECIDED {
			count++
		}
	}
	return count
}

// gateEnvelope is the machine-readable result: the server's verdict plus the two
// settings that decided how the invocation treats it.
func gateEnvelope(gate *v1pb.QualityGate, policy gatePolicy) map[string]any {
	checks, err := output.ProtoValues(gate.GetChecks())
	if err != nil {
		checks = json.RawMessage("[]")
	}
	// A nil gate is what a failed evaluation has: the shape stays the same so a
	// consumer parses one document type on every path.
	verdict := v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_UNSPECIFIED.String()
	var evaluateTime any
	if gate != nil {
		verdict = gate.GetVerdict().String()
		evaluateTime, _ = output.ProtoValue(gate.GetEvaluateTime())
	}
	return map[string]any{
		// The envelope's verdict is the proto enum name, like every other enum value
		// this CLI prints, so a consumer parses one vocabulary. The short names are
		// for the table and the summary line, which a person reads.
		"verdict":            verdict,
		"blockingCheckCount": gate.GetBlockingCheckCount(),
		"evaluateTime":       evaluateTime,
		"maxAgeSeconds":      int64(policy.MaxAge / time.Second),
		"failOn":             string(policy.FailOn),
		"checks":             checks,
	}
}

// gateRows is the human rendering: one line per blocking check and the evidence
// behind it, with the verdict as the last line so it stays visible after a long
// list.
func gateRows(gate *v1pb.QualityGate) []output.Row {
	rows := []output.Row{{"TARGET", "CHECK", "OUTCOME", "RESULT", "AGE"}}
	now := time.Now()
	for _, check := range gate.GetChecks() {
		rows = append(rows, output.Row{
			check.GetTargetGuid(),
			check.GetTitle(),
			gateCheckOutcomeName(check.GetOutcome()),
			gateCheckEvidence(check),
			gateCheckAge(check, now),
		})
	}
	return append(rows, output.Row{"VERDICT", gateVerdictName(gate.GetVerdict()), "", "", ""})
}

// gateCheckEvidence says why the outcome is what it is, which for an undecided check
// is the only useful thing in the row. The staleness flag comes first: a check that
// merely could not run is not stale, and calling it that would send the reader
// looking for a schedule problem instead of a broken one.
func gateCheckEvidence(check *v1pb.QualityGateCheck) string {
	switch {
	case check.GetPaused():
		return "paused"
	case check.GetFinishTime() == nil:
		return "never ran"
	case check.GetStale():
		return "stale " + qualityStatusName(check.GetStatus())
	default:
		return qualityStatusName(check.GetStatus())
	}
}

// gateCheckAge renders how long ago the evidence was recorded; a check that never
// ran has no age to show.
func gateCheckAge(check *v1pb.QualityGateCheck, now time.Time) string {
	if check.GetFinishTime() == nil {
		return ""
	}
	return now.Sub(check.GetFinishTime().AsTime()).Truncate(time.Minute).String()
}

// gateSummary is the one line a pipeline log keeps.
func gateSummary(gate *v1pb.QualityGate) string {
	summary := gateVerdictName(gate.GetVerdict())
	if gate.GetBlockingCheckCount() == 0 {
		return summary + ": nothing on these targets is marked as blocking"
	}
	return summary + ": " + strconv.Itoa(int(gate.GetBlockingCheckCount())) + " blocking check(s)"
}

// queueQualityRuns plans one dispatch batch per target and returns the executions
// the server queued.
func queueQualityRuns(ctx context.Context, connection *client.Client, targets []string) ([]*v1pb.QualityExecution, error) {
	queued := make([]*v1pb.QualityExecution, 0, len(targets))
	for _, target := range targets {
		response, err := connection.DataQuality.RunQualityRules(ctx, connect.NewRequest(&v1pb.RunQualityRulesRequest{
			Parent:     "workspaces/-",
			TargetGuid: target,
		}))
		if err != nil {
			return nil, err
		}
		queued = append(queued, response.Msg.GetExecutions()...)
	}
	return queued, nil
}

// waitForQualityExecutions polls every queued execution until it reaches a verdict.
// The timeout bounds the whole wait: it is the one place a pipeline step blocks, so
// it has to be reported as a timeout rather than left to a wrapper to kill.
func waitForQualityExecutions(ctx context.Context, connection *client.Client, executions []*v1pb.QualityExecution, timeout time.Duration) ([]*v1pb.QualityExecution, error) {
	deadlineCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	timeoutError := func() error {
		return errors.Wrapf(context.DeadlineExceeded, "the checks did not finish within %s", timeout)
	}

	currentState := make([]*v1pb.QualityExecution, len(executions))
	copy(currentState, executions)
	for {
		remaining := 0
		for index, execution := range currentState {
			if qualityExecutionIsTerminal(execution.GetState()) {
				continue
			}
			response, err := connection.DataQuality.GetQualityExecution(deadlineCtx, connect.NewRequest(&v1pb.GetQualityExecutionRequest{
				Name: execution.GetName(),
			}))
			if err != nil {
				if deadlineCtx.Err() != nil {
					return nil, timeoutError()
				}
				return nil, err
			}
			currentState[index] = response.Msg
			if !qualityExecutionIsTerminal(response.Msg.GetState()) {
				remaining++
			}
		}
		if remaining == 0 {
			return currentState, nil
		}
		if err := sleepOrCancel(deadlineCtx, qualityPollInterval); err != nil {
			if deadlineCtx.Err() != nil {
				return nil, timeoutError()
			}
			return nil, err
		}
	}
}

// sleepOrCancel waits for the poll interval or until the caller gives up, so a
// cancelled pipeline step stops promptly instead of sitting out the interval.
func sleepOrCancel(ctx context.Context, interval time.Duration) error {
	timer := time.NewTimer(interval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// qualityExecutionIsTerminal reports whether an execution will not change again.
func qualityExecutionIsTerminal(state v1pb.QualityExecutionState) bool {
	return state == v1pb.QualityExecutionState_QUALITY_EXECUTION_STATE_COMPLETED ||
		state == v1pb.QualityExecutionState_QUALITY_EXECUTION_STATE_ABANDONED
}

// qualityExecutionRows is the human rendering of what each check decided.
func qualityExecutionRows(executions []*v1pb.QualityExecution) []output.Row {
	rows := []output.Row{{"CHECK", "OUTCOME", "FAILED ROWS", "TOTAL ROWS"}}
	for _, execution := range executions {
		rows = append(rows, output.Row{
			execution.GetRule(),
			qualityStatusName(execution.GetOutcome()),
			strconv.FormatInt(execution.GetFailedRows(), 10),
			strconv.FormatInt(execution.GetTotalRows(), 10),
		})
	}
	return rows
}

// fetchQualityGate asks the server for the verdict over the targets.
func fetchQualityGate(ctx context.Context, connection *client.Client, targets []string, policy gatePolicy) (*v1pb.QualityGate, error) {
	response, err := connection.DataQuality.GetQualityGate(ctx, connect.NewRequest(&v1pb.GetQualityGateRequest{
		Parent:        "workspaces/-",
		TargetGuids:   targets,
		MaxAgeSeconds: int64(policy.MaxAge / time.Second),
	}))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

func gateVerdictName(verdict v1pb.QualityGateVerdict) string {
	switch verdict {
	case v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_PASSED:
		return "PASSED"
	case v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_BLOCKED:
		return "BLOCKED"
	case v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_UNDECIDED:
		return "UNDECIDED"
	case v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_UNSPECIFIED:
		return "UNSPECIFIED"
	default:
		return "UNSPECIFIED"
	}
}

func gateCheckOutcomeName(outcome v1pb.QualityGateOutcome) string {
	switch outcome {
	case v1pb.QualityGateOutcome_QUALITY_GATE_OUTCOME_PASS:
		return "PASS"
	case v1pb.QualityGateOutcome_QUALITY_GATE_OUTCOME_FAIL:
		return "FAIL"
	case v1pb.QualityGateOutcome_QUALITY_GATE_OUTCOME_UNDECIDED:
		return "UNDECIDED"
	case v1pb.QualityGateOutcome_QUALITY_GATE_OUTCOME_UNSPECIFIED:
		return ""
	default:
		return ""
	}
}

func qualityStatusName(status v1pb.QualityStatus) string {
	switch status {
	case v1pb.QualityStatus_QUALITY_STATUS_PASS:
		return "PASS"
	case v1pb.QualityStatus_QUALITY_STATUS_WARN:
		return "WARN"
	case v1pb.QualityStatus_QUALITY_STATUS_FAIL:
		return "FAIL"
	case v1pb.QualityStatus_QUALITY_STATUS_ERROR:
		return "ERROR"
	case v1pb.QualityStatus_QUALITY_STATUS_SKIPPED:
		return "SKIPPED"
	case v1pb.QualityStatus_QUALITY_STATUS_NOT_EVALUATED:
		return "NOT_EVALUATED"
	case v1pb.QualityStatus_QUALITY_STATUS_UNSPECIFIED:
		return ""
	default:
		return ""
	}
}
