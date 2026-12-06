package store

import (
	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
)

// ListResourceFilter carries a translated CEL filter: the SQL fragment and the
// positional arguments that belong to it.
type ListResourceFilter struct {
	Args  []any
	Where string
	// NeedsDataSourcesJoin reports that the predicate reads the dataSources
	// JSONB array, so the query must join it. The translator sets this; the
	// store must not infer it by substring-matching the generated SQL.
	NeedsDataSourcesJoin bool
}

// ExtraArgs is one additional predicate appended to a meta registry query.
type ExtraArgs struct {
	Left  string
	Op    string
	Right any
}

// requireFind rejects a nil filter. A reader that builds its WHERE clause from
// the filter has nothing sensible to do with nil, and dereferencing it panics
// deep inside the query builder; one explicit policy keeps that a caller error.
func requireFind[T any](find *T, what string) error {
	if find == nil {
		return errors.Errorf("a %s filter is required", what)
	}
	return nil
}

// oneOrNone turns a list read into a Get: no row is (nil, nil), one row is
// returned, and more than one is a conflict naming the filter. An ambiguous
// filter is the caller's input, not a broken server, so it maps to Conflict.
func oneOrNone[T any](list []*T, filter any, what string) (*T, error) {
	switch len(list) {
	case 0:
		return nil, nil
	case 1:
		return list[0], nil
	default:
		return nil, common.Errorf(common.Conflict, "found %d %s with filter %+v, expect 1", len(list), what, filter)
	}
}
