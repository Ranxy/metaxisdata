package dataquality

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

func TestTargetDisplayPathSkipsMissingContainers(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		path *storepb.QualityTargetPath
		want string
	}{
		{"nil", nil, ""},
		{"full", &storepb.QualityTargetPath{Instance: "prod", Database: "shop", Schema: "public", Object: "orders"}, "prod/shop/public/orders"},
		{"no schema", &storepb.QualityTargetPath{Instance: "prod", Database: "shop", Object: "orders"}, "prod/shop/orders"},
		{"column", &storepb.QualityTargetPath{Instance: "prod", Database: "shop", Object: "orders", Column: "id"}, "prod/shop/orders.id"},
		{"empty", &storepb.QualityTargetPath{}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, TargetDisplayPath(tc.path))
		})
	}
}

func TestTargetPathFromGUIDReconstructsTheSnapshot(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		guid string
		want *storepb.QualityTargetPath
	}{
		{"nil for a bare id", "orders", nil},
		{"three segments", "prod;shop;orders", &storepb.QualityTargetPath{Instance: "prod", Database: "shop", Object: "orders"}},
		{"four segments", "prod;shop;public;orders", &storepb.QualityTargetPath{Instance: "prod", Database: "shop", Schema: "public", Object: "orders"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, TargetPathFromGUID(tc.guid))
		})
	}
}

func TestRenderReferenceLabelKeepsTheReadableIdentity(t *testing.T) {
	t.Parallel()

	path := &storepb.QualityTargetPath{Instance: "prod", Database: "shop", Object: "orders"}

	label, ok := RenderReferenceLabel("Null rate", path)
	require.True(t, ok)
	require.Equal(t, "Null rate — prod/shop/orders", label)

	// A rule head without a snapshot still names the check.
	label, ok = RenderReferenceLabel("Null rate", nil)
	require.True(t, ok)
	require.Equal(t, "Null rate", label)

	// A missing title degrades to the target, not to the resource id.
	label, ok = RenderReferenceLabel("", path)
	require.True(t, ok)
	require.Equal(t, "prod/shop/orders", label)

	_, ok = RenderReferenceLabel("", nil)
	require.False(t, ok)
}

// A rule title is free user text; an unbounded one must not become the whole
// message, and the cut has to keep UTF-8 valid.
func TestRenderReferenceLabelBoundsTheTitle(t *testing.T) {
	t.Parallel()

	label, ok := RenderReferenceLabel(strings.Repeat("a", 200), nil)
	require.True(t, ok)
	require.LessOrEqual(t, len([]rune(label)), maxReferenceTitleRunes+1)
	require.True(t, strings.HasSuffix(label, "…"))

	label, ok = RenderReferenceLabel(strings.Repeat("数据", 200), nil)
	require.True(t, ok)
	require.LessOrEqual(t, len(label), maxReferenceLabelBytes)
	require.True(t, strings.HasSuffix(label, "…"))
}

func TestIssueReferenceBuildsTheAppRoute(t *testing.T) {
	t.Parallel()

	ref, ok := IssueReference("ws", "Rkur80IfwLi9", "Null rate",
		&storepb.QualityTargetPath{Instance: "prod", Database: "shop", Object: "orders"})
	require.True(t, ok)
	require.Equal(t, ReferenceIssue, ref.Kind)
	require.Equal(t, "Rkur80IfwLi9", ref.ResourceID)
	require.Equal(t, "qualityIssues/Rkur80IfwLi9", ref.Resource)
	require.Equal(t, "Null rate — prod/shop/orders", ref.Label)
	require.Equal(t, "/data-quality/issues/workspaces/ws/qualityIssues/Rkur80IfwLi9", ref.Path)

	_, ok = IssueReference("", "Rkur80IfwLi9", "Null rate", nil)
	require.False(t, ok, "a reference needs a workspace to build a route")
	_, ok = IssueReference("ws", "", "Null rate", nil)
	require.False(t, ok, "a reference needs a resource id")
}
