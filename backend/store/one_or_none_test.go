package store

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common"
)

// A Get's three outcomes are one contract: missing is (nil, nil), exactly one
// row is returned, and an ambiguous filter is a conflict the caller can fix
// rather than an internal failure.
func TestOneOrNoneContract(t *testing.T) {
	t.Parallel()

	filter := struct{ ID int }{ID: 7}

	none, err := oneOrNone([]*struct{ ID int }{}, filter, "records")
	require.NoError(t, err)
	require.Nil(t, none)

	one, err := oneOrNone([]*struct{ ID int }{{ID: 7}}, filter, "records")
	require.NoError(t, err)
	require.Equal(t, 7, one.ID)

	_, err = oneOrNone([]*struct{ ID int }{{ID: 7}, {ID: 8}}, filter, "records")
	require.Error(t, err)
	require.Equal(t, common.Conflict, common.ErrorCode(err))
	require.Contains(t, err.Error(), "found 2 records")
}
