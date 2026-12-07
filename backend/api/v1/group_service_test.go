package v1

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// A group crosses the store/API seam with its member roles; a wrong mapping
// silently downgrades an owner to a plain member.
func TestConvertToV1GroupKeepsMembersAndRoles(t *testing.T) {
	t.Parallel()

	converted := convertToV1Group(&store.GroupMessage{
		Email:       "team@example.com",
		Title:       "Team",
		Description: "the team",
		Payload: &storepb.GroupPayload{Members: []*storepb.GroupMember{
			{Member: "users/1", Role: storepb.GroupMember_OWNER},
			{Member: "users/2", Role: storepb.GroupMember_MEMBER},
		}},
	})

	require.Equal(t, "groups/team@example.com", converted.GetName())
	require.Equal(t, "Team", converted.GetTitle())
	require.Len(t, converted.GetMembers(), 2)
	require.Equal(t, "users/1", converted.GetMembers()[0].GetMember())
	require.Equal(t, v1pb.GroupMember_OWNER, converted.GetMembers()[0].GetRole())
	require.Equal(t, v1pb.GroupMember_MEMBER, converted.GetMembers()[1].GetRole())
}

// The two enums are separate generated types; every store value must survive a
// round trip and an unknown value must not fall through to a privileged role.
func TestGroupMemberRoleRoundTrips(t *testing.T) {
	t.Parallel()

	for _, role := range []storepb.GroupMember_Role{
		storepb.GroupMember_OWNER,
		storepb.GroupMember_MEMBER,
		storepb.GroupMember_ROLE_UNSPECIFIED,
	} {
		require.Equal(t, role, convertToStoreGroupMemberRole(convertToV1GroupMemberRole(role)))
	}
	require.Equal(t, v1pb.GroupMember_ROLE_UNSPECIFIED, convertToV1GroupMemberRole(storepb.GroupMember_Role(99)))
	require.Equal(t, storepb.GroupMember_ROLE_UNSPECIFIED, convertToStoreGroupMemberRole(v1pb.GroupMember_Role(99)))
}
