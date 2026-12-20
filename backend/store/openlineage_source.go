package store

import (
	"context"

	"github.com/lib/pq"
	"github.com/pkg/errors"
)

// openLineageSourceIntegrationQuery reads the integration each requested task or
// run last stated. Task and run GUIDs live in different tables, so the batch
// lookup unions them instead of making the caller classify every GUID first.
const openLineageSourceIntegrationQuery = `
	SELECT guid, integration FROM openlineage_task
	WHERE guid = ANY($1) AND integration <> ''
	UNION ALL
	SELECT guid, integration FROM openlineage_run
	WHERE guid = ANY($1) AND integration <> ''
`

// ListOpenLineageSourceIntegrations returns the declared integration of every
// requested task or run GUID that has one. A GUID with no row, or no stored
// integration, is absent so the caller can fall back to the protocol name.
func (s *Store) ListOpenLineageSourceIntegrations(ctx context.Context, guids []string) (map[string]string, error) {
	integrations := make(map[string]string)
	if len(guids) == 0 {
		return integrations, nil
	}

	rows, err := s.GetDB().QueryContext(ctx, openLineageSourceIntegrationQuery, pq.Array(guids))
	if err != nil {
		return nil, errors.Wrap(err, "failed to list OpenLineage source integrations")
	}
	defer rows.Close()

	for rows.Next() {
		var guid, integration string
		if err := rows.Scan(&guid, &integration); err != nil {
			return nil, errors.Wrap(err, "failed to scan OpenLineage source integration")
		}
		integrations[guid] = integration
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to read OpenLineage source integrations")
	}
	return integrations, nil
}
