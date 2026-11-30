package v1

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// The view's kind column and the API enum are the same contract: one sequence
// numbers four tables, and the conversion is a cast. A renumbered enum would
// resolve a number to the wrong entity, so the mapping is pinned.
func TestConvertQualityEntityKindMatchesTheViewValues(t *testing.T) {
	t.Parallel()

	require.Equal(t, v1pb.QualityReferenceKind_QUALITY_REFERENCE_KIND_ISSUE,
		convertQualityEntityKind(store.QualityEntityKind(1)))
	require.Equal(t, v1pb.QualityReferenceKind_QUALITY_REFERENCE_KIND_EXECUTION,
		convertQualityEntityKind(store.QualityEntityKind(2)))
	require.Equal(t, v1pb.QualityReferenceKind_QUALITY_REFERENCE_KIND_SUGGESTION,
		convertQualityEntityKind(store.QualityEntityKind(3)))
	require.Equal(t, v1pb.QualityReferenceKind_QUALITY_REFERENCE_KIND_RULE,
		convertQualityEntityKind(store.QualityEntityKind(4)))
	require.Equal(t, v1pb.QualityReferenceKind_QUALITY_REFERENCE_KIND_UNSPECIFIED,
		convertQualityEntityKind(store.QualityEntityKind(0)))
	require.Equal(t, v1pb.QualityReferenceKind_QUALITY_REFERENCE_KIND_UNSPECIFIED,
		convertQualityEntityKind(store.QualityEntityKind(99)))
}

// A run's label tells two runs of one check apart by verdict and lifecycle, and a
// blank verdict is the absence of a verdict, not the enum name.
func TestQualityReferenceEnumNameTrimsTheProtoPrefix(t *testing.T) {
	t.Parallel()

	require.Equal(t, "FAIL", qualityReferenceEnumName("QUALITY_STATUS_FAIL", "QUALITY_STATUS_"))
	require.Equal(t, "COMPLETED", qualityReferenceEnumName("QUALITY_EXECUTION_STATE_COMPLETED", "QUALITY_EXECUTION_STATE_"))
	require.Empty(t, qualityReferenceEnumName("QUALITY_STATUS_UNSPECIFIED", "QUALITY_STATUS_"))
	require.Empty(t, qualityReferenceEnumName("UNSPECIFIED", "QUALITY_STATUS_"))
}

// An entity with no readable title and no target snapshot still resolves: the
// number is the citation identity, so the route is kept and the display degrades
// to the number instead of losing the link.
func TestDegradedQualityReferenceKeepsTheNumberAndRoute(t *testing.T) {
	t.Parallel()

	reference := degradedQualityReference(dataquality.ReferenceKindRule, 42, "/data-quality/rules/workspaces/ws/qualityRules/r1")
	require.Equal(t, dataquality.ReferenceKindRule, reference.Kind)
	require.Equal(t, int64(42), reference.Number)
	require.Equal(t, "#42", reference.Label)
	require.Equal(t, "/data-quality/rules/workspaces/ws/qualityRules/r1", reference.Path)
}
