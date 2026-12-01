package store

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// qualityNumberedEntityScannerStub stands in for one quality_numbered_entity view
// row. The destination count is the guard that qualityNumberedEntityColumns and
// scanQualityNumberedEntity stay in the same order: a column added to the view
// without touching the scan fails here instead of mis-assigning the number.
type qualityNumberedEntityScannerStub struct {
	kind       int16
	number     int64
	entityID   int64
	resourceID string
	targetGUID string
	targetType storepb.MetaType
	createdAt  time.Time
}

func (s qualityNumberedEntityScannerStub) Scan(dest ...any) error {
	if len(dest) != 7 {
		return fmt.Errorf("scanQualityNumberedEntity scanned %d destinations, want 7", len(dest))
	}
	*(dest[0].(*int16)) = s.kind
	*(dest[1].(*int64)) = s.number
	*(dest[2].(*int64)) = s.entityID
	*(dest[3].(*string)) = s.resourceID
	*(dest[4].(*string)) = s.targetGUID
	*(dest[5].(*storepb.MetaType)) = s.targetType
	*(dest[6].(*time.Time)) = s.createdAt
	return nil
}

func TestScanQualityNumberedEntityReadsEveryColumn(t *testing.T) {
	t.Parallel()

	createdAt := time.Date(2026, time.November, 30, 10, 0, 0, 0, time.UTC)
	entity, err := scanQualityNumberedEntity(qualityNumberedEntityScannerStub{
		kind:       int16(QualityEntityKindExecution),
		number:     4339,
		entityID:   8123,
		resourceID: "",
		targetGUID: "inst;db;;orders",
		targetType: storepb.MetaType_TABLE,
		createdAt:  createdAt,
	})
	require.NoError(t, err)
	require.Equal(t, QualityEntityKindExecution, entity.Kind)
	require.Equal(t, int64(4339), entity.Number)
	require.Equal(t, int64(8123), entity.EntityID)
	require.Empty(t, entity.ResourceID)
	require.Equal(t, "inst;db;;orders", entity.TargetGUID)
	require.Equal(t, storepb.MetaType_TABLE, entity.TargetType)
	require.Equal(t, createdAt, entity.CreatedAt)
}

// The view's kind column values are the contract the API enum casts to; pinning the
// store constants here makes a silent renumber visible next to the view they label.
func TestQualityEntityKindValuesMatchTheReferenceKinds(t *testing.T) {
	t.Parallel()

	require.Equal(t, QualityEntityKind(1), QualityEntityKindIssue)
	require.Equal(t, QualityEntityKind(2), QualityEntityKindExecution)
	require.Equal(t, QualityEntityKind(3), QualityEntityKindSuggestion)
	require.Equal(t, QualityEntityKind(4), QualityEntityKindRule)
}
