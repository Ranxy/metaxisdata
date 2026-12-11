package cmd

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/cli/client"
)

// gateOf builds a gate result the way the server sends one.
func gateOf(verdict v1pb.QualityGateVerdict, checks ...*v1pb.QualityGateCheck) *v1pb.QualityGate {
	return &v1pb.QualityGate{Verdict: verdict, Checks: checks, BlockingCheckCount: int32(len(checks))}
}

// The exit code is the entire product of this command for a pipeline, so the
// mapping is a table: which verdict stops the run is the caller's choice, and every
// combination of verdict and --fail-on has to land somewhere deliberate.
func TestGateExitError(t *testing.T) {
	t.Parallel()

	undecided := []*v1pb.QualityGateCheck{{Outcome: v1pb.QualityGateOutcome_QUALITY_GATE_OUTCOME_UNDECIDED}}
	cases := []struct {
		name    string
		gate    *v1pb.QualityGate
		failOn  gateFailOn
		failure bool
	}{
		{
			name:   "a passed gate never fails",
			gate:   gateOf(v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_PASSED),
			failOn: failOnBlock,
		},
		{
			name:    "a blocked gate fails by default",
			gate:    gateOf(v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_BLOCKED),
			failOn:  failOnBlock,
			failure: true,
		},
		{
			name:   "a blocked gate still passes a report step",
			gate:   gateOf(v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_BLOCKED),
			failOn: failOnNever,
		},
		{
			// The default is deliberately forgiving: "I cannot tell" is not a finding
			// about the data, and failing on it by default would make every stale
			// schedule look like a defect in the tables.
			name:   "an undecided gate passes a block-only threshold",
			gate:   gateOf(v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_UNDECIDED, undecided...),
			failOn: failOnBlock,
		},
		{
			name:    "a strict threshold fails on undecided",
			gate:    gateOf(v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_UNDECIDED, undecided...),
			failOn:  failOnUndecided,
			failure: true,
		},
		{
			name:    "a strict threshold also fails on blocked",
			gate:    gateOf(v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_BLOCKED),
			failOn:  failOnUndecided,
			failure: true,
		},
		{
			// An older server that does not know the verdict must not silently pass.
			name:    "an unspecified verdict fails unless the caller opted out",
			gate:    gateOf(v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_UNSPECIFIED),
			failOn:  failOnUndecided,
			failure: true,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			err := gateExitError(testCase.gate, testCase.failOn)
			if !testCase.failure {
				require.NoError(t, err)
				return
			}
			var gateErr *client.GateFailedError
			require.True(t, errors.As(err, &gateErr), "a gate failure has to be distinguishable from a command failure")
			require.Equal(t, client.ExitGateFailed, client.ExitCode(err))
		})
	}
}

// The message names what is missing, because "undecided" alone tells an operator
// nothing about what to fix.
func TestGateFailureNamesTheUndecidedChecks(t *testing.T) {
	t.Parallel()

	gate := gateOf(v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_UNDECIDED,
		&v1pb.QualityGateCheck{Outcome: v1pb.QualityGateOutcome_QUALITY_GATE_OUTCOME_UNDECIDED},
		&v1pb.QualityGateCheck{Outcome: v1pb.QualityGateOutcome_QUALITY_GATE_OUTCOME_PASS},
		&v1pb.QualityGateCheck{Outcome: v1pb.QualityGateOutcome_QUALITY_GATE_OUTCOME_UNDECIDED},
	)

	err := gateExitError(gate, failOnUndecided)
	require.Error(t, err)
	require.Contains(t, err.Error(), "UNDECIDED")
	require.Equal(t, 2, undecidedCheckCount(gate))
	require.Contains(t, err.Error(), "2 blocking check(s) could not decide")
}

// A typo in --fail-on must be reported rather than quietly treated as "do not
// fail": that is exactly how a gate gets disarmed without anybody noticing.
func TestParseGateFailOn(t *testing.T) {
	t.Parallel()

	for _, value := range []string{"block", "BLOCK", " undecided ", "never"} {
		_, err := parseGateFailOn(value)
		require.NoError(t, err, value)
	}

	_, err := parseGateFailOn("warn")
	require.Error(t, err)
	require.Equal(t, client.ExitUsage, client.ExitCode(err))
}

// The row explains itself: an undecided outcome is caused by one of a few states,
// and the operator has to see which.
func TestGateCheckEvidence(t *testing.T) {
	t.Parallel()

	finishedAt := timestamppb.New(time.Date(2026, time.December, 11, 2, 0, 0, 0, time.UTC))
	cases := []struct {
		name  string
		check *v1pb.QualityGateCheck
		want  string
	}{
		{
			name:  "a paused check says so",
			check: &v1pb.QualityGateCheck{Paused: true, Outcome: v1pb.QualityGateOutcome_QUALITY_GATE_OUTCOME_UNDECIDED},
			want:  "paused",
		},
		{
			name:  "a check that never ran says so",
			check: &v1pb.QualityGateCheck{Outcome: v1pb.QualityGateOutcome_QUALITY_GATE_OUTCOME_UNDECIDED},
			want:  "never ran",
		},
		{
			name: "a stale pass names the result it is stale about",
			check: &v1pb.QualityGateCheck{
				Outcome:    v1pb.QualityGateOutcome_QUALITY_GATE_OUTCOME_UNDECIDED,
				Status:     v1pb.QualityStatus_QUALITY_STATUS_PASS,
				FinishTime: finishedAt,
			},
			want: "stale PASS",
		},
		{
			// A stale failure still blocks, and the row must say it is old news.
			name: "a stale fail is marked stale",
			check: &v1pb.QualityGateCheck{
				Outcome:    v1pb.QualityGateOutcome_QUALITY_GATE_OUTCOME_FAIL,
				Status:     v1pb.QualityStatus_QUALITY_STATUS_FAIL,
				FinishTime: finishedAt,
				Stale:      true,
			},
			want: "stale FAIL",
		},
		{
			name: "a fresh result is just its status",
			check: &v1pb.QualityGateCheck{
				Outcome:    v1pb.QualityGateOutcome_QUALITY_GATE_OUTCOME_PASS,
				Status:     v1pb.QualityStatus_QUALITY_STATUS_WARN,
				FinishTime: finishedAt,
			},
			want: "WARN",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, testCase.want, gateCheckEvidence(testCase.check))
		})
	}
}

// The summary line is what survives in a scheduler log, so an ungated target has to
// read as one instead of as a count of zero checks.
func TestGateSummaryNamesAnUngatedTarget(t *testing.T) {
	t.Parallel()

	require.Equal(t,
		"UNDECIDED: nothing on these targets is marked as blocking",
		gateSummary(gateOf(v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_UNDECIDED)))
	require.Equal(t,
		"BLOCKED: 2 blocking check(s)",
		gateSummary(&v1pb.QualityGate{
			Verdict:            v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_BLOCKED,
			BlockingCheckCount: 2,
		}))
}
