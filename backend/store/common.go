package store

import "github.com/pkg/errors"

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
