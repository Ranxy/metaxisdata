package qualityrunner

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// baselineUniqueConfig is a unique check over one column, optionally filtered,
// which is what distinguishes "the same measurement" from "another one".
func baselineUniqueConfig(column string, filter string) *storepb.QualityRuleConfig {
	config := &storepb.QualityRuleConfig{
		Config: &storepb.QualityRuleConfig_Unique{Unique: &storepb.UniqueConfig{Column: column}},
	}
	if filter != "" {
		config.Filter = &storepb.QualityFilter{Clauses: []*storepb.QualityFilterClause{{
			Column: "region",
			Op:     storepb.QualityFilterOperator_QUALITY_FILTER_OPERATOR_EQ,
			Values: []string{filter},
		}}}
	}
	return config
}

// revisionRow is one stored definition snapshot at its revision number.
func revisionRow(revision int32, config *storepb.QualityRuleConfig) *store.QualityRuleRevisionMessage {
	return &store.QualityRuleRevisionMessage{Revision: revision, Config: config}
}

// TestWalkMeasurementRevisionsStopsAtTheChange pins the reason the walk exists: an
// older revision measured something else, so every revision past it is incomparable
// and the baseline must not read it.
func TestWalkMeasurementRevisionsStopsAtTheChange(t *testing.T) {
	t.Parallel()

	current := baselineUniqueConfig("email", "")
	revisions := []*store.QualityRuleRevisionMessage{
		revisionRow(4, current),
		revisionRow(3, baselineUniqueConfig("email", "")),
		revisionRow(2, baselineUniqueConfig("email", "emea")),
		revisionRow(1, baselineUniqueConfig("email", "")),
	}
	require.Equal(t, []int32{4, 3}, walkMeasurementRevisions(4, current, revisions))
}

// TestWalkMeasurementRevisionsKeepsAThresholdOnlyEdit pins the other half: editing
// a bound measures nothing new, so the history survives.
func TestWalkMeasurementRevisionsKeepsAThresholdOnlyEdit(t *testing.T) {
	t.Parallel()

	threshold := 5.0
	current := baselineUniqueConfig("email", "")
	loosened := baselineUniqueConfig("email", "")
	loosened.GetUnique().FailThreshold = &threshold
	revisions := []*store.QualityRuleRevisionMessage{
		revisionRow(2, current),
		revisionRow(1, loosened),
	}
	require.Equal(t, []int32{2, 1}, walkMeasurementRevisions(2, current, revisions))
}

// TestWalkMeasurementRevisionsSkipsARevisionNewerThanTheSnapshot pins the
// plan-versus-run race: a check edited between planning and running has a newer
// revision that this execution did not judge with, and it must not be skipped
// wholesale — the walk continues to the older, comparable ones.
func TestWalkMeasurementRevisionsSkipsARevisionNewerThanTheSnapshot(t *testing.T) {
	t.Parallel()

	current := baselineUniqueConfig("email", "")
	revisions := []*store.QualityRuleRevisionMessage{
		revisionRow(6, baselineUniqueConfig("phone", "")),
		revisionRow(5, current),
		revisionRow(4, baselineUniqueConfig("email", "")),
	}
	require.Equal(t, []int32{5, 4}, walkMeasurementRevisions(5, current, revisions))
}

// TestWalkMeasurementRevisionsFallsBackToTheCurrentRevision pins the empty and
// unreadable cases: a baseline with no comparable revision still names the one
// revision it is always comparable with, instead of returning nothing.
func TestWalkMeasurementRevisionsFallsBackToTheCurrentRevision(t *testing.T) {
	t.Parallel()

	current := baselineUniqueConfig("email", "")
	require.Equal(t, []int32{7}, walkMeasurementRevisions(7, current, nil))
	require.Equal(t, []int32{7}, walkMeasurementRevisions(7, current, []*store.QualityRuleRevisionMessage{
		revisionRow(3, baselineUniqueConfig("phone", "")),
	}))
}

// TestWalkMeasurementRevisionsKeepsAnUnreadableRevisionAsComparable pins the
// documented leniency: a revision row this build cannot read carries no config, and
// treating it as a change would silently disable a baseline for a reason the reader
// never sees.
func TestWalkMeasurementRevisionsKeepsAnUnreadableRevisionAsComparable(t *testing.T) {
	t.Parallel()

	current := baselineUniqueConfig("email", "")
	revisions := []*store.QualityRuleRevisionMessage{
		revisionRow(2, current),
		{Revision: 1},
	}
	require.Equal(t, []int32{2, 1}, walkMeasurementRevisions(2, current, revisions))
}
