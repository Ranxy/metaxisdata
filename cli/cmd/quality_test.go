package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	"github.com/Ranxy/metaxisdata/cli/client"
	"github.com/Ranxy/metaxisdata/cli/output"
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
			// A verdict this build does not recognise cannot be read as a pass: a
			// future server-side verdict must not quietly open a gate.
			name:    "an unspecified verdict fails a strict threshold",
			gate:    gateOf(v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_UNSPECIFIED),
			failOn:  failOnUndecided,
			failure: true,
		},
		{
			name:    "an unknown verdict fails a strict threshold",
			gate:    gateOf(v1pb.QualityGateVerdict(9)),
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
// and the operator has to see which. A check that merely could not run is not stale,
// and calling it stale would send the reader to the wrong place.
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
				Stale:      true,
			},
			want: "stale PASS",
		},
		{
			// A fresh error is undecided without being stale: it is a broken check,
			// not an old one, and the row has to say which.
			name: "a fresh error is not called stale",
			check: &v1pb.QualityGateCheck{
				Outcome:    v1pb.QualityGateOutcome_QUALITY_GATE_OUTCOME_UNDECIDED,
				Status:     v1pb.QualityStatus_QUALITY_STATUS_ERROR,
				FinishTime: finishedAt,
			},
			want: "ERROR",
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

// fakeQualityService answers the three calls the two commands make and remembers
// what reached it, so a test can assert the request rather than only the answer.
type fakeQualityService struct {
	v1connect.UnimplementedDataQualityServiceHandler

	mu      sync.Mutex
	gate    *v1pb.QualityGate
	gateErr error
	runErr  error
	// completeAfter is how many polls an execution needs before it reaches
	// finalState. One keeps a test from waiting on the poll interval at all.
	completeAfter int
	finalState    v1pb.QualityExecutionState
	polls         map[string]int

	gateRequests []*v1pb.GetQualityGateRequest
	runRequests  []*v1pb.RunQualityRulesRequest
}

func (f *fakeQualityService) GetQualityGate(_ context.Context, req *connect.Request[v1pb.GetQualityGateRequest]) (*connect.Response[v1pb.QualityGate], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gateRequests = append(f.gateRequests, req.Msg)
	if f.gateErr != nil {
		return nil, f.gateErr
	}
	return connect.NewResponse(f.gate), nil
}

func (f *fakeQualityService) RunQualityRules(_ context.Context, req *connect.Request[v1pb.RunQualityRulesRequest]) (*connect.Response[v1pb.RunQualityRulesResponse], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runRequests = append(f.runRequests, req.Msg)
	if f.runErr != nil {
		return nil, f.runErr
	}
	if f.polls == nil {
		f.polls = map[string]int{}
	}
	executions := make([]*v1pb.QualityExecution, 0, 1)
	name := "workspaces/default/qualityExecutions/" + req.Msg.GetTargetGuid()
	executions = append(executions, &v1pb.QualityExecution{
		Name:  name,
		Rule:  "workspaces/default/qualityRules/7",
		State: v1pb.QualityExecutionState_QUALITY_EXECUTION_STATE_PENDING,
	})
	return connect.NewResponse(&v1pb.RunQualityRulesResponse{Executions: executions}), nil
}

func (f *fakeQualityService) GetQualityExecution(_ context.Context, req *connect.Request[v1pb.GetQualityExecutionRequest]) (*connect.Response[v1pb.QualityExecution], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.polls[req.Msg.GetName()]++
	state := v1pb.QualityExecutionState_QUALITY_EXECUTION_STATE_RUNNING
	if f.polls[req.Msg.GetName()] >= f.completeAfter {
		state = f.finalState
	}
	return connect.NewResponse(&v1pb.QualityExecution{
		Name:  req.Msg.GetName(),
		Rule:  "workspaces/default/qualityRules/7",
		State: state,
	}), nil
}

// walkQualityCommand runs the real command tree against a server that answers the
// quality service and reports the document it wrote to stdout and the exit status it
// chose. What it covers is the wiring a unit test cannot see: flags into the request,
// the response into the envelope, and the verdict into the exit status.
func walkQualityCommand(t *testing.T, service v1connect.DataQualityServiceHandler, args ...string) (string, error) {
	t.Helper()

	path, handler := v1connect.NewDataQualityServiceHandler(service)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	original := os.Stdout
	reader, writer, err := os.Pipe()
	require.NoError(t, err)
	os.Stdout = writer
	t.Cleanup(func() { os.Stdout = original })

	root := newRootCmd()
	root.SetArgs(append(append([]string{}, args...),
		"--server", server.URL,
		"--token", "test-token",
		// A path that does not exist loads as empty credentials, which is what a
		// fresh machine looks like.
		"--config", filepath.Join(t.TempDir(), "credentials.json"),
	))
	runErr := root.Execute()
	require.NoError(t, writer.Close())
	os.Stdout = original
	payload, err := io.ReadAll(reader)
	require.NoError(t, err)
	return string(payload), runErr
}

// A blocked gate has to be visible in both channels: exit status 7 for the pipeline,
// and the verdict plus its evidence on stdout for whoever reads the log.
func TestQualityGateCommandReportsABlockedTarget(t *testing.T) {
	service := &fakeQualityService{gate: &v1pb.QualityGate{
		Verdict:            v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_BLOCKED,
		BlockingCheckCount: 1,
		EvaluateTime:       timestamppb.New(time.Date(2026, time.December, 11, 2, 0, 0, 0, time.UTC)),
		Checks: []*v1pb.QualityGateCheck{{
			TargetGuid: "inst;shop;orders",
			Rule:       "workspaces/default/qualityRules/7",
			Title:      "orders must have rows",
			Severity:   v1pb.QualitySeverity_QUALITY_SEVERITY_CRITICAL,
			Outcome:    v1pb.QualityGateOutcome_QUALITY_GATE_OUTCOME_FAIL,
			Status:     v1pb.QualityStatus_QUALITY_STATUS_FAIL,
			FinishTime: timestamppb.New(time.Date(2026, time.December, 11, 1, 58, 0, 0, time.UTC)),
		}},
	}}

	payload, err := walkQualityCommand(t, service, "quality", "gate", "--target", "inst;shop;orders")
	require.Error(t, err)
	require.Equal(t, client.ExitGateFailed, client.ExitCode(err))
	require.Equal(t, client.CodeGateFailed, output.CodeOf(err))

	// The request is part of the contract too: dropping a field from it used to
	// leave every assertion here green.
	require.Len(t, service.gateRequests, 1)
	require.Equal(t, []string{"inst;shop;orders"}, service.gateRequests[0].GetTargetGuids())
	require.Equal(t, int64(86400), service.gateRequests[0].GetMaxAgeSeconds())

	var document struct {
		Verdict            string `json:"verdict"`
		BlockingCheckCount int    `json:"blockingCheckCount"`
		FailOn             string `json:"failOn"`
		MaxAgeSeconds      int64  `json:"maxAgeSeconds"`
		EvaluateTime       string `json:"evaluateTime"`
		Checks             []struct {
			Rule    string `json:"rule"`
			Outcome string `json:"outcome"`
			Status  string `json:"status"`
			Stale   bool   `json:"stale"`
		} `json:"checks"`
	}
	require.NoError(t, json.Unmarshal([]byte(payload), &document), "stdout carries one JSON document")
	require.Equal(t, "QUALITY_GATE_VERDICT_BLOCKED", document.Verdict)
	require.Equal(t, 1, document.BlockingCheckCount)
	require.Equal(t, "block", document.FailOn)
	require.Equal(t, int64(86400), document.MaxAgeSeconds)
	require.Equal(t, "2026-12-11T02:00:00Z", document.EvaluateTime, "a timestamp renders as a timestamp, not as {seconds}")
	require.Len(t, document.Checks, 1)
	require.Equal(t, "QUALITY_GATE_OUTCOME_FAIL", document.Checks[0].Outcome)
	require.Equal(t, "QUALITY_STATUS_FAIL", document.Checks[0].Status)
}

// The same verdict is a report rather than a failure when the caller opted out, and
// a stricter threshold reaches the request as well as the exit status.
func TestQualityGateCommandCarriesItsThreshold(t *testing.T) {
	service := &fakeQualityService{gate: gateOf(v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_BLOCKED)}

	_, err := walkQualityCommand(t, service, "quality", "gate", "--target", "inst;shop;orders", "--fail-on", "never", "--max-age", "2h")
	require.NoError(t, err)
	require.Equal(t, int64(7200), service.gateRequests[0].GetMaxAgeSeconds())
}

// An undecided gate is a pass for a block-only threshold and a failure for a release
// step, so the flag has to reach the decision rather than being decoration.
func TestQualityGateCommandFailsOnUndecidedWhenAsked(t *testing.T) {
	service := &fakeQualityService{gate: gateOf(v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_UNDECIDED)}

	_, err := walkQualityCommand(t, service, "quality", "gate", "--target", "inst;shop;orders")
	require.NoError(t, err, "the default threshold tolerates an undecided gate")

	service.gateRequests = nil
	_, err = walkQualityCommand(t, service, "quality", "gate", "--target", "inst;shop;orders", "--fail-on", "undecided")
	require.Error(t, err)
	require.Equal(t, client.ExitGateFailed, client.ExitCode(err))
}

// --fail-open covers the command's own transient trouble. It must not swallow a
// wrong GUID: the server answers NOT_FOUND precisely so a typo cannot read as a pass.
func TestQualityGateCommandFailOpenCoversATransportError(t *testing.T) {
	broken := &fakeQualityService{gateErr: connect.NewError(connect.CodeInternal, errors.New("the store is unavailable"))}

	_, err := walkQualityCommand(t, broken, "quality", "gate", "--target", "inst;shop;orders")
	require.Error(t, err)
	require.Equal(t, client.ExitServerError, client.ExitCode(err))

	payload, err := walkQualityCommand(t, broken, "quality", "gate", "--target", "inst;shop;orders", "--fail-open")
	require.NoError(t, err, "--fail-open keeps a broken gate from stopping the run")
	var document struct {
		Verdict  string `json:"verdict"`
		FailOpen struct {
			Code string `json:"code"`
		} `json:"failOpen"`
	}
	require.NoError(t, json.Unmarshal([]byte(payload), &document), "the fail-open path still writes one document to stdout")
	require.Equal(t, "QUALITY_GATE_VERDICT_UNSPECIFIED", document.Verdict)
	require.Equal(t, "internal", document.FailOpen.Code)
}

func TestQualityGateCommandFailOpenDoesNotCoverAMistake(t *testing.T) {
	wrongGUID := &fakeQualityService{gateErr: connect.NewError(connect.CodeNotFound, errors.New("target \"nope\" is not in the metadata registry"))}

	_, err := walkQualityCommand(t, wrongGUID, "quality", "gate", "--target", "nope", "--fail-open")
	require.Error(t, err, "a wrong GUID is the caller's mistake, not infrastructure trouble")
	require.Equal(t, client.ExitNotFound, client.ExitCode(err))
}

// `run` waits for the checks and then asks the same question, and the answer must be
// about this run: the age bound it sends is the elapsed window, never "any age".
func TestQualityRunCommandWaitsThenGates(t *testing.T) {
	service := &fakeQualityService{
		gate:          gateOf(v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_BLOCKED),
		completeAfter: 1,
		finalState:    v1pb.QualityExecutionState_QUALITY_EXECUTION_STATE_COMPLETED,
	}

	payload, err := walkQualityCommand(t, service, "quality", "run", "--target", "inst;shop;orders")
	require.Error(t, err)
	require.Equal(t, client.ExitGateFailed, client.ExitCode(err))

	require.Len(t, service.runRequests, 1)
	require.Equal(t, "inst;shop;orders", service.runRequests[0].GetTargetGuid())
	require.Len(t, service.gateRequests, 1)
	require.GreaterOrEqual(t, service.gateRequests[0].GetMaxAgeSeconds(), int64(1),
		"a sub-second run must not send 0, which the server reads as 'any age'")

	var document struct {
		Executions []struct {
			State string `json:"state"`
		} `json:"executions"`
		Gate struct {
			Verdict      string `json:"verdict"`
			MaxAgeSecond int64  `json:"maxAgeSeconds"`
		} `json:"gate"`
	}
	require.NoError(t, json.Unmarshal([]byte(payload), &document))
	require.Len(t, document.Executions, 1)
	require.Equal(t, "QUALITY_EXECUTION_STATE_COMPLETED", document.Executions[0].State)
	require.Equal(t, "QUALITY_GATE_VERDICT_BLOCKED", document.Gate.Verdict)
}

// An abandoned execution never produced a verdict, so the gate has to answer from
// what it can and the caller's threshold decides. Waiting must still end.
func TestQualityRunCommandSeesAnAbandonedExecution(t *testing.T) {
	service := &fakeQualityService{
		gate:          gateOf(v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_UNDECIDED),
		completeAfter: 1,
		finalState:    v1pb.QualityExecutionState_QUALITY_EXECUTION_STATE_ABANDONED,
	}

	_, err := walkQualityCommand(t, service, "quality", "run", "--target", "inst;shop;orders", "--fail-on", "undecided")
	require.Error(t, err, "nothing decided, and the caller asked to fail on that")
	require.Equal(t, client.ExitGateFailed, client.ExitCode(err))
}

// A check that never finishes has to end the wait as a timeout, not as a hang and not
// as a verdict: the wrapper around the step would otherwise kill it with the wrong
// signal.
func TestQualityRunCommandTimesOut(t *testing.T) {
	service := &fakeQualityService{
		gate:          gateOf(v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_PASSED),
		completeAfter: 1 << 30,
		finalState:    v1pb.QualityExecutionState_QUALITY_EXECUTION_STATE_COMPLETED,
	}

	started := time.Now()
	_, err := walkQualityCommand(t, service, "quality", "run",
		"--target", "inst;shop;orders", "--wait-timeout", "50ms")
	require.Error(t, err)
	require.Equal(t, client.ExitTimeout, client.ExitCode(err))
	require.Less(t, time.Since(started), 5*time.Second, "the wait has to end when the timeout does")
}
