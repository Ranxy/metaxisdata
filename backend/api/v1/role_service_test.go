package v1

import (
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/permission"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// The v1 view sorts permissions and flags predefined roles; the client renders
// a predefined role read-only from the flag, so both are part of the contract.
func TestToV1RoleSortsAndFlagsPredefined(t *testing.T) {
	t.Parallel()

	custom := toV1Role(&store.RoleMessage{
		ResourceID: "analyst",
		Name:       "Analyst",
		Permissions: map[permission.Permission]bool{
			permission.UsersGet:             true,
			permission.DataQualityRulesList: true,
			permission.DataQualityRulesGet:  true,
		},
	})
	require.Equal(t, "roles/analyst", custom.GetName())
	require.False(t, custom.GetPredefined())
	require.Equal(t, []string{
		string(permission.DataQualityRulesGet),
		string(permission.DataQualityRulesList),
		string(permission.UsersGet),
	}, custom.GetPermissions())

	predefined := toV1Role(&store.RoleMessage{ResourceID: common.WorkspaceMember})
	require.True(t, predefined.GetPredefined())
	require.Equal(t, "roles/"+common.WorkspaceMember, predefined.GetName())
}

// A role may only carry catalog permissions: an unknown string is a client
// error, never a stored capability the engine cannot grant.
func TestToPermissionMapRejectsUnknownPermission(t *testing.T) {
	t.Parallel()

	granted, err := toPermissionMap([]string{string(permission.UsersGet)})
	require.NoError(t, err)
	require.Equal(t, map[permission.Permission]bool{permission.UsersGet: true}, granted)

	_, err = toPermissionMap([]string{"metaxisdata.notARealPermission"})
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}
