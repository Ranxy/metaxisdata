package store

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
