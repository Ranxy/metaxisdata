package cmd

import (
	"context"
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

var qualityFlags struct {
	targets  []string
	maxAge   time.Duration
	failOn   string
	failOpen bool
}

func newQualityCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "quality",
		Short: "Ask what a target's blocking quality checks decided",
	}
	cmd.AddCommand(newQualityGateCmd(), newQualityRunCmd())
	return cmd
}

// qualityPollInterval is how often a waiting run asks the server whether the
// checks finished. The server answers from one row per execution, so a short
// interval costs almost nothing and keeps a pipeline step responsive.
const qualityPollInterval = 2 * time.Second

var qualityRunFlags struct {
	targets     []string
	failOn      string
	failOpen    bool
	waitTimeout time.Duration
}

func newQualityRunCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "run",
		Short: "Run a target's checks now, wait for them, then apply the gate",
		Long: `Run every enabled check of a target now and wait for the results.

This is the command to put in a pipeline when the checks have to judge the data
that was just loaded, rather than whatever the target's own schedule last ran. It
composes the two halves: queue the checks, poll them to a verdict, then ask the gate
the same question ` + "`mxd quality gate`" + ` asks and exit the same way.

The run uses the target's enabled checks, so a paused check is not executed and does
not gate anything either.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			failOn, err := parseGateFailOn(qualityRunFlags.failOn)
			if err != nil {
				return err
			}
			if len(qualityRunFlags.targets) == 0 {
				return client.Usage("at least one --target is required")
			}
			if qualityRunFlags.waitTimeout <= 0 {
				return client.Usage("--wait-timeout must be positive")
			}

			connection, err := current.connect()
			if err != nil {
				return err
			}

			queued, err := queueQualityRuns(cmd.Context(), connection, qualityRunFlags.targets)
			if err != nil {
				if qualityRunFlags.failOpen {
					current.out.WriteError(output.Error{Code: output.CodeOf(err), Message: err.Error()})
					current.out.Progress("--fail-open: the checks could not be run, not failing the step")
					return nil
				}
				return err
			}
			completed, err := waitForQualityExecutions(cmd.Context(), connection, queued, qualityRunFlags.waitTimeout)
			if err != nil {
				return err
			}

			gate, err := fetchQualityGate(cmd.Context(), connection, qualityRunFlags.targets, 0)
			if err != nil {
				if qualityRunFlags.failOpen {
					current.out.WriteError(output.Error{Code: output.CodeOf(err), Message: err.Error()})
					current.out.Progress("--fail-open: the gate could not be evaluated, not failing the step")
					return nil
				}
				return err
			}

			executions, err := output.ProtoValues(completed)
			if err != nil {
				return err
			}
			if err := current.out.Envelope(map[string]any{
				"executions": executions,
				"gate":       gateEnvelope(gate),
			}, append(qualityExecutionRows(completed), gateRows(gate)...)); err != nil {
				return err
			}
			current.out.Progress("%s", gateSummary(gate))
			return gateExitError(gate, failOn)
		},
	}

	cmd.Flags().StringArrayVar(&qualityRunFlags.targets, "target", nil, "metadata GUID of a target whose checks should run; repeat for several")
	cmd.Flags().DurationVar(&qualityRunFlags.waitTimeout, "wait-timeout", 15*time.Minute, "how long to wait for the checks to finish")
	cmd.Flags().StringVar(&qualityRunFlags.failOn, "fail-on", string(failOnBlock), "which gate verdict fails the command: block, undecided or never")
	cmd.Flags().BoolVar(&qualityRunFlags.failOpen, "fail-open", false, "exit successfully when the checks or the gate cannot be evaluated")
	return cmd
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
// It is the one place a pipeline step blocks, so the deadline is the caller's and a
// timeout is reported as a timeout rather than as a failure of the data.
func waitForQualityExecutions(ctx context.Context, connection *client.Client, executions []*v1pb.QualityExecution, timeout time.Duration) ([]*v1pb.QualityExecution, error) {
	currentState := make([]*v1pb.QualityExecution, len(executions))
	copy(currentState, executions)
	deadline := time.Now().Add(timeout)
	for {
		remaining := 0
		for index, execution := range currentState {
			if qualityExecutionIsTerminal(execution.GetState()) {
				continue
			}
			response, err := connection.DataQuality.GetQualityExecution(ctx, connect.NewRequest(&v1pb.GetQualityExecutionRequest{
				Name: execution.GetName(),
			}))
			if err != nil {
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
		if time.Now().After(deadline) {
			// The wait is a deadline, so it maps to the timeout exit code: a retry
			// may well finish, and that is a different situation from bad data.
			return nil, errors.Wrapf(context.DeadlineExceeded, "the checks did not finish within %s", timeout)
		}
		if err := sleepOrCancel(ctx, qualityPollInterval); err != nil {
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
func fetchQualityGate(ctx context.Context, connection *client.Client, targets []string, maxAgeSeconds int64) (*v1pb.QualityGate, error) {
	response, err := connection.DataQuality.GetQualityGate(ctx, connect.NewRequest(&v1pb.GetQualityGateRequest{
		Parent:        "workspaces/-",
		TargetGuids:   targets,
		MaxAgeSeconds: maxAgeSeconds,
	}))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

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
command itself could not run, which a retry may fix; --fail-open turns those into a
success for a pipeline that must not stop on infrastructure trouble.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			failOn, err := parseGateFailOn(qualityFlags.failOn)
			if err != nil {
				return err
			}
			if len(qualityFlags.targets) == 0 {
				return client.Usage("at least one --target is required")
			}
			if qualityFlags.maxAge < 0 {
				return client.Usage("--max-age must not be negative")
			}

			connection, err := current.connect()
			if err != nil {
				return err
			}
			response, err := connection.DataQuality.GetQualityGate(cmd.Context(), connect.NewRequest(&v1pb.GetQualityGateRequest{
				Parent:        "workspaces/-",
				TargetGuids:   qualityFlags.targets,
				MaxAgeSeconds: int64(qualityFlags.maxAge / time.Second),
			}))
			if err != nil {
				if qualityFlags.failOpen {
					// The envelope goes to stderr and the invocation succeeds: the
					// caller asked not to be stopped by the command's own trouble.
					current.out.WriteError(output.Error{Code: output.CodeOf(err), Message: err.Error()})
					current.out.Progress("--fail-open: the gate could not be evaluated, not failing the run")
					return nil
				}
				return err
			}

			if err := current.out.Envelope(gateEnvelope(response.Msg), gateRows(response.Msg)); err != nil {
				return err
			}
			current.out.Progress("%s", gateSummary(response.Msg))
			return gateExitError(response.Msg, failOn)
		},
	}

	cmd.Flags().StringArrayVar(&qualityFlags.targets, "target", nil, "metadata GUID of a target to decide; repeat for several")
	cmd.Flags().DurationVar(&qualityFlags.maxAge, "max-age", 24*time.Hour, "how old a passing result may be and still count; 0 accepts any age")
	cmd.Flags().StringVar(&qualityFlags.failOn, "fail-on", string(failOnBlock), "which verdict fails the command: block, undecided or never")
	cmd.Flags().BoolVar(&qualityFlags.failOpen, "fail-open", false, "exit successfully when the gate itself cannot be evaluated")
	return cmd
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
	// A verdict this build does not recognise cannot be read as a pass: it is
	// treated like "could not tell", which is what it actually says.
	case v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_UNDECIDED,
		v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_UNSPECIFIED:
		if failOn != failOnUndecided {
			return nil
		}
		return &client.GateFailedError{
			Verdict:   gateVerdictName(gate.GetVerdict()),
			Undecided: undecidedCheckCount(gate),
		}
	case v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_PASSED:
		return nil
	default:
		return nil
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
func gateEnvelope(gate *v1pb.QualityGate) map[string]any {
	checks, err := output.ProtoValues(gate.GetChecks())
	if err != nil {
		checks = nil
	}
	return map[string]any{
		// The envelope's verdict is the proto enum name, like every other enum value
		// this CLI prints, so a consumer parses one vocabulary. The short names are
		// for the table and the summary line, which a person reads.
		"verdict":            gate.GetVerdict().String(),
		"blockingCheckCount": gate.GetBlockingCheckCount(),
		"evaluateTime":       gate.GetEvaluateTime(),
		"maxAgeSeconds":      int64(qualityFlags.maxAge / time.Second),
		"failOn":             string(qualityFlags.failOn),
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

// gateCheckEvidence says why the outcome is what it is, which for an undecided
// check is the only useful thing in the row.
func gateCheckEvidence(check *v1pb.QualityGateCheck) string {
	switch {
	case check.GetPaused():
		return "paused"
	case check.GetFinishTime() == nil:
		return "never ran"
	case check.GetOutcome() == v1pb.QualityGateOutcome_QUALITY_GATE_OUTCOME_UNDECIDED:
		return "stale " + qualityStatusName(check.GetStatus())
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
