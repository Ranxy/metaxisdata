package store

import (
	"context"
	"time"

	"github.com/lib/pq"
	"github.com/pkg/errors"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// QualityEntityKind is the kind column of the quality_numbered_entity view: what
// a public citation number points at. Its values are the ones the API's
// QualityReferenceKind enum declares, so the conversion is a cast.
type QualityEntityKind int16

const (
	QualityEntityKindIssue      QualityEntityKind = 1
	QualityEntityKindExecution  QualityEntityKind = 2
	QualityEntityKindSuggestion QualityEntityKind = 3
	QualityEntityKindRule       QualityEntityKind = 4
)

// qualityNumberedEntityColumns is the projection every quality_numbered_entity
// read returns, in the order scanQualityNumberedEntity consumes it. The view is
// the single enumeration of the number space: a numbered table that is missing
// from the view is a number that cannot be resolved.
const qualityNumberedEntityColumns = `kind, number, entity_id, COALESCE(resource_id, ''), target_guid, target_type, created_at`

// QualityNumberedEntity is one row of the quality_numbered_entity view: the
// public citation number and the entity it names. The view derives it from the
// four numbered tables, so it is a read model and never a second source of
// identity to keep in sync.
type QualityNumberedEntity struct {
	Kind     QualityEntityKind
	Number   int64
	EntityID int64
	// ResourceID is the entity's public resource id. It is empty for an
	// execution, whose resource name is built from its row id instead.
	ResourceID string
	TargetGUID string
	TargetType storepb.MetaType
	CreatedAt  time.Time
}

// scanQualityNumberedEntity maps one view row. The projection and this scan are
// one contract; qualityNumberedEntityColumns pins the order.
func scanQualityNumberedEntity(row rowScanner) (*QualityNumberedEntity, error) {
	var (
		entity QualityNumberedEntity
		kind   int16
	)
	if err := row.Scan(
		&kind, &entity.Number, &entity.EntityID, &entity.ResourceID,
		&entity.TargetGUID, &entity.TargetType, &entity.CreatedAt,
	); err != nil {
		return nil, err
	}
	entity.Kind = QualityEntityKind(kind)
	return &entity, nil
}

// FindQualityNumberedEntities resolves public citation numbers to the entities
// they name. A number is allocated from one sequence, so a number appearing
// twice is an inconsistency in the data rather than a choice the caller may
// make: the caller compares the result count with the requested count.
func (s *Store) FindQualityNumberedEntities(ctx context.Context, numbers []int64) ([]*QualityNumberedEntity, error) {
	if len(numbers) == 0 {
		return nil, nil
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT `+qualityNumberedEntityColumns+`
		FROM quality_numbered_entity
		WHERE number = ANY($1::bigint[])
		ORDER BY number
	`, pq.Array(numbers))
	if err != nil {
		return nil, errors.Wrap(err, "failed to resolve quality citation numbers")
	}
	defer rows.Close()

	entities := make([]*QualityNumberedEntity, 0, len(numbers))
	for rows.Next() {
		entity, err := scanQualityNumberedEntity(rows)
		if err != nil {
			return nil, errors.Wrap(err, "failed to scan a quality numbered entity")
		}
		entities = append(entities, entity)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate quality numbered entities")
	}
	return entities, nil
}
