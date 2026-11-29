package v1

import (
	"testing"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/component/state"
)

// A refused sync never opened a connection: another caller holds every slot, so
// the RPC is retryable rather than an internal failure. Every other failure keeps
// the syncer's own answer.
func TestInstanceSyncErrorMapsCapacityContention(t *testing.T) {
	t.Parallel()

	limitErr := errors.Wrapf(state.ErrInstanceConnectionLimit, "instance %q already has all of its outstanding connections", "inst-1")
	mapped := instanceSyncError("inst-1", limitErr)
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(mapped))
	require.Contains(t, mapped.Error(), "retry the sync shortly")
	require.Contains(t, mapped.Error(), `instance "inst-1"`)

	other := errors.New("connection refused")
	require.Equal(t, other, instanceSyncError("inst-1", other))
}
