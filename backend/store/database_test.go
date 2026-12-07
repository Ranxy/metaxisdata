package store

import (
	"testing"

	"github.com/lib/pq"
	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

func ptr[T any](value T) *T {
	return &value
}

// The batch soft delete is one statement scoped to one instance: it must never
// widen to another instance's databases, and the name list must bind to the
// second placeholder so the argument order in the method stays correct.
func TestBatchSoftDeleteDatabasesQueryScopesToOneInstance(t *testing.T) {
	t.Parallel()

	query := batchSoftDeleteDatabasesQuery
	require.Contains(t, query, "UPDATE db")
	require.Contains(t, query, "SET deleted = TRUE")
	require.Contains(t, query, "WHERE instance = $1 AND name = ANY($2)")
	require.NotContains(t, query, "instance.deleted")
	requirePlaceholdersMatchArgs(t, query, []any{"instance_1", pq.Array([]string{"db1", "db2"})})
}

func TestBuildListDatabaseQueryScopesToLiveRowsByDefault(t *testing.T) {
	query, args := buildListDatabaseQuery(&FindDatabaseMessage{
		InstanceID:   ptr("instance_1"),
		DatabaseName: ptr("db1"),
	})

	// ShowDeleted is the default, so both the instance and the database must be
	// filtered to live rows.
	require.Contains(t, query, "instance.deleted = $3")
	require.Contains(t, query, "db.deleted = $4")
	require.Contains(t, query, "db.instance = $1")
	require.Contains(t, query, "LOWER(db.name) = LOWER($2)")
	require.Equal(t, []any{"instance_1", "db1", false, false}, args)
	requirePlaceholdersMatchArgs(t, query, args)
}

func TestBuildListDatabaseQueryShowDeletedDropsDeletionGuards(t *testing.T) {
	query, args := buildListDatabaseQuery(&FindDatabaseMessage{
		InstanceID:  ptr("instance_1"),
		ShowDeleted: true,
	})

	require.NotContains(t, query, "instance.deleted =")
	require.NotContains(t, query, "db.deleted =")
	require.Equal(t, []any{"instance_1"}, args)
	requirePlaceholdersMatchArgs(t, query, args)
}

func TestBuildListDatabaseQueryCaseInsensitiveName(t *testing.T) {
	query, args := buildListDatabaseQuery(&FindDatabaseMessage{
		DatabaseName: ptr("DB1"),
	})
	require.Contains(t, query, "LOWER(db.name) = LOWER($1)")
	require.Equal(t, []any{"DB1", false, false}, args)

	query, args = buildListDatabaseQuery(&FindDatabaseMessage{
		DatabaseName:    ptr("DB1"),
		IsCaseSensitive: true,
	})
	require.Contains(t, query, "db.name = $1")
	require.NotContains(t, query, "LOWER(db.name)")
	require.Equal(t, []any{"DB1", false, false}, args)
}

func TestBuildListDatabaseQueryScopePredicates(t *testing.T) {
	query, args := buildListDatabaseQuery(&FindDatabaseMessage{
		EffectiveEnvironmentID: ptr("environments/prod"),
		InstanceID:             ptr("instance_1"),
		Engine:                 ptr(storepb.Engine_MYSQL),
		Limit:                  ptr(50),
		Offset:                 ptr(100),
	})

	// The effective environment is the database's own, falling back to the
	// instance's. Whitespace is not part of the predicate, so match it loosely.
	require.Regexp(t, `COALESCE\(\s*db\.environment,\s*instance\.environment\s*\) = \$1`, query)
	require.Contains(t, query, "db.instance = $2")
	// The engine predicate binds the protojson enum name, not the enum's number:
	// the column is text, so a number matched nothing.
	require.Contains(t, query, "instance.metadata->>'engine' = $3")
	require.Contains(t, query, " LIMIT 50")
	require.Contains(t, query, " OFFSET 100")
	require.Equal(t, []any{"environments/prod", "instance_1", "MYSQL", false, false}, args)
	requirePlaceholdersMatchArgs(t, query, args)
}

func TestBuildListDatabaseQueryNumbersFilterPlaceholdersAroundItsOwnArgs(t *testing.T) {
	// The filter already carries its own placeholders and args, so everything
	// appended afterwards must be renumbered by len(filter.Args).
	query, args := buildListDatabaseQuery(&FindDatabaseMessage{
		Filter: &ListResourceFilter{
			Where: "db.name <> $1",
			Args:  []any{"ignored"},
		},
		InstanceID: ptr("instance_1"),
	})

	require.Contains(t, query, "db.name <> $1")
	require.Contains(t, query, "db.instance = $2")
	require.Equal(t, []any{"ignored", "instance_1", false, false}, args)
	requirePlaceholdersMatchArgs(t, query, args)
}

// A negative LIMIT or OFFSET is rejected by PostgreSQL with SQLSTATE 2201W,
// which surfaces as an internal error instead of a page. The query builder
// clamps it: the store never emits a negative bound.
func TestBuildListDatabaseQueryClampsNegativePageBounds(t *testing.T) {
	t.Parallel()

	query, _ := buildListDatabaseQuery(&FindDatabaseMessage{
		Limit:  ptr(-1),
		Offset: ptr(-5),
	})
	require.Contains(t, query, "LIMIT 0")
	require.Contains(t, query, "OFFSET 0")
	require.NotContains(t, query, "LIMIT -1")
}
