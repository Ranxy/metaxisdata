package scope

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/model"
)

func TestNewScope(t *testing.T) {
	scope := NewScope(nil)
	require.NotNil(t, scope)
	require.Nil(t, scope.Parent())
	require.Empty(t, scope.GetOutputColumns())
	require.Empty(t, scope.Tables())
	_, ok := scope.FindCTE("missing")
	require.False(t, ok)
}

func TestScope_AddTable(t *testing.T) {
	scope := NewScope(nil)

	table := &TableRef{
		Schema: "mydb",
		Table:  "users",
		Alias:  "u",
	}

	scope.AddTable(table)

	// Should be findable by alias
	found, ok := scope.FindTable("u")
	require.True(t, ok)
	require.Equal(t, table, found)

	// Should not be findable by table name when alias is set
	_, ok = scope.FindTable("users")
	require.False(t, ok)
}

func TestScope_AddTable_NoAlias(t *testing.T) {
	scope := NewScope(nil)

	table := &TableRef{
		Schema: "mydb",
		Table:  "users",
		Alias:  "", // No alias
	}

	scope.AddTable(table)

	// Should be findable by table name
	found, ok := scope.FindTable("users")
	require.True(t, ok)
	require.Equal(t, table, found)
}

func TestScope_AddCTE(t *testing.T) {
	scope := NewScope(nil)

	cte := &CTEDefinition{
		Name:    "my_cte",
		Columns: []string{"id", "name"},
	}

	scope.AddCTE(cte)

	found, ok := scope.FindCTE("my_cte")
	require.True(t, ok)
	require.Equal(t, cte, found)
}

func TestScope_AddOutputColumn(t *testing.T) {
	scope := NewScope(nil)

	col := OutputColumn{
		Alias: "user_id",
		Sources: []ColumnSource{
			{Ref: ColumnRef{Schema: "mydb", Table: "users", Column: "id"}},
		},
		IsDerived: false,
	}

	scope.AddOutputColumn(col)

	outputs := scope.GetOutputColumns()
	require.Len(t, outputs, 1)
	require.Equal(t, col, outputs[0])
}

// Two relations can carry the same name when they come from different
// qualifiers. Both stay addressable, and a qualified reference picks the one its
// qualifier names instead of whichever was registered last.
func TestScope_SameNameDifferentQualifier(t *testing.T) {
	scope := NewScope(nil)
	db1 := &TableRef{Schema: "db1", Table: "t", Alias: "t"}
	db2 := &TableRef{Schema: "db2", Table: "t", Alias: "t"}
	scope.AddTable(db1)
	scope.AddTable(db2)

	require.Len(t, scope.Tables(), 2, "both relations have to stay in scope")

	resolved, err := scope.ResolveColumn(ColumnRef{Schema: "db1", Table: "t", Column: "a"})
	require.NoError(t, err)
	require.Equal(t, "db1", resolved.Schema)
	require.Equal(t, "t", resolved.Table)
	require.Equal(t, "a", resolved.Column)

	resolved, err = scope.ResolveColumn(ColumnRef{Schema: "db2", Table: "t", Column: "b"})
	require.NoError(t, err)
	require.Equal(t, "db2", resolved.Schema)

	// A qualifier no relation carries must not silently bind to one of them.
	_, err = scope.ResolveColumn(ColumnRef{Schema: "other", Table: "t", Column: "a"})
	require.ErrorContains(t, err, "table not found")
}

// Registering the same address twice stays idempotent, so a repeated
// registration replaces the earlier reference instead of duplicating it.
func TestScope_AddTable_SameAddressReplaces(t *testing.T) {
	scope := NewScope(nil)
	scope.AddTable(&TableRef{Schema: "db", Table: "t", Alias: "t"})
	replacement := &TableRef{Schema: "db", Table: "t", Alias: "t"}
	scope.AddTable(replacement)

	require.Len(t, scope.Tables(), 1)
	found, ok := scope.FindRelation(RelationKey{Qualifier: "db", Name: "t"})
	require.True(t, ok)
	require.Same(t, replacement, found)
}

// A reference may qualify a relation that its FROM clause left unqualified: the
// analyzer does not know which database that clause resolves in, so any
// qualifier is accepted for it.
func TestScope_QualifiedReferenceMatchesUnqualifiedRelation(t *testing.T) {
	scope := NewScope(nil)
	scope.AddTable(&TableRef{Table: "users", Alias: "users"})

	resolved, err := scope.ResolveColumn(ColumnRef{Schema: "mydb", Table: "users", Column: "id"})
	require.NoError(t, err)
	require.Equal(t, "id", resolved.Column)
}

// ResolveColumnRef hands back the relation, so a caller does not have to look the
// name up again and guess.
func TestScope_ResolveColumnRef_ReturnsRelation(t *testing.T) {
	scope := NewScope(nil)
	table := &TableRef{Schema: "db1", Table: "t", Alias: "t"}
	scope.AddTable(table)

	resolved, ref, err := scope.ResolveColumnRef(ColumnRef{Schema: "db1", Table: "t", Column: "a"})
	require.NoError(t, err)
	require.Same(t, table, ref)
	require.Equal(t, "a", resolved.Column)
}

// A CTE that exists only as a definition is still presented as the relation a
// reference resolved to, so the caller handles it like any other temporary
// relation.
func TestScope_ResolveColumnRef_CTEDefinition(t *testing.T) {
	scope := NewScope(nil)
	scope.AddCTE(&CTEDefinition{Name: "c", Columns: []string{"id"}})

	resolved, ref, err := scope.ResolveColumnRef(ColumnRef{Table: "c", Column: "id"})
	require.NoError(t, err)
	require.NotNil(t, ref)
	require.True(t, ref.IsCTE)
	require.Equal(t, "c", ref.Table)
	require.Equal(t, "id", resolved.Column)
}

func TestScope_FindTable_InParentScope(t *testing.T) {
	parent := NewScope(nil)
	child := NewScope(parent)

	table := &TableRef{
		Schema: "mydb",
		Table:  "users",
		Alias:  "",
	}

	parent.AddTable(table)

	// Child should be able to find table in parent
	found, ok := child.FindTable("users")
	require.True(t, ok)
	require.Equal(t, table, found)
}

func TestScope_FindCTE_InParentScope(t *testing.T) {
	parent := NewScope(nil)
	child := NewScope(parent)

	cte := &CTEDefinition{
		Name:    "parent_cte",
		Columns: []string{"id"},
	}

	parent.AddCTE(cte)

	// Child should be able to find CTE in parent
	found, ok := child.FindCTE("parent_cte")
	require.True(t, ok)
	require.Equal(t, cte, found)
}

// TestScopeWithDefinitions separates the two namespaces: a clause reads the CTEs
// of the query it belongs to while resolving none of that query's relations. A
// column qualifier is not a way to name a CTE anywhere, so it stays unresolved
// even though the FROM path reaches the definition.
func TestScopeWithDefinitions(t *testing.T) {
	statement := NewScope(nil)
	statement.AddTable(&TableRef{Table: "s"})
	statement.AddCTE(&CTEDefinition{Name: "c", Columns: []string{"y"}})

	clause := NewScopeWithDefinitions(nil, statement)
	// The query's relation is out of reach ...
	_, ok := clause.FindRelation(RelationKey{Name: "s"})
	require.False(t, ok)
	// ... while its CTE is, for a FROM list to name.
	_, ok = clause.FindCTE("c")
	require.True(t, ok)
	// A qualifier never names a CTE, at this level ...
	_, err := clause.ResolveColumn(ColumnRef{Table: "c", Column: "y"})
	require.Error(t, err)

	// ... nor at a query level nested inside it, which reaches the definitions
	// through the clause rather than through its own parent.
	nested := NewScope(clause)
	_, ok = nested.FindCTE("c")
	require.True(t, ok)
	_, err = nested.ResolveColumn(ColumnRef{Table: "c", Column: "y"})
	require.Error(t, err)

	// The same constructor with the query as the parent keeps its relations.
	related := NewScopeWithDefinitions(statement, nil)
	_, ok = related.FindRelation(RelationKey{Name: "s"})
	require.True(t, ok)
}

func TestScope_ResolveColumn_Qualified(t *testing.T) {
	scope := NewScope(nil)

	table := &TableRef{
		Schema: "mydb",
		Table:  "users",
		Alias:  "u",
	}
	scope.AddTable(table)

	// Resolve qualified column reference
	colRef := ColumnRef{
		Table:  "u",
		Column: "id",
	}

	resolved, err := scope.ResolveColumn(colRef)
	require.NoError(t, err)
	require.NotNil(t, resolved)
	require.Equal(t, "mydb", resolved.Schema)
	require.Equal(t, "users", resolved.Table) // Should use alias for CTEs/subqueries check
	require.Equal(t, "id", resolved.Column)
}

func TestScope_ResolveColumn_Unqualified(t *testing.T) {
	scope := NewScope(nil)

	table := &TableRef{
		Schema: "mydb",
		Table:  "users",
		Alias:  "",
	}
	scope.AddTable(table)

	// Resolve unqualified column reference
	colRef := ColumnRef{
		Column: "id",
	}

	resolved, err := scope.ResolveColumn(colRef)
	require.NoError(t, err)
	require.NotNil(t, resolved)
	require.Equal(t, "mydb", resolved.Schema)
	require.Equal(t, "users", resolved.Table)
	require.Equal(t, "id", resolved.Column)
}

func TestScope_ResolveColumn_Unqualified_MultipleTablesAmbiguous(t *testing.T) {
	scope := NewScope(nil)

	table1 := &TableRef{
		Schema: "mydb",
		Table:  "users",
		Alias:  "",
	}
	table2 := &TableRef{
		Schema: "mydb",
		Table:  "orders",
		Alias:  "",
	}

	scope.AddTable(table1)
	scope.AddTable(table2)

	// Resolve unqualified column reference - should return first match
	colRef := ColumnRef{
		Column: "id",
	}

	resolved, err := scope.ResolveColumn(colRef)
	require.NoError(t, err)
	require.NotNil(t, resolved)
	// Should match one of the tables (implementation returns first match)
	require.Contains(t, []string{"users", "orders"}, resolved.Table)
}

// Catalog metadata disambiguates an unqualified column across several relations:
// the relation that owns the column wins instead of the first one in key order.
func TestScope_ResolveColumn_MetadataDisambiguates(t *testing.T) {
	scope := NewScope(nil)
	scope.AddTable(tableWithColumns("a", []string{"id", "x"}))
	scope.AddTable(tableWithColumns("b", []string{"id", "y"}))

	resolved, err := scope.ResolveColumn(ColumnRef{Column: "y"})
	require.NoError(t, err)
	require.Equal(t, "b", resolved.Table)
	require.Equal(t, "y", resolved.Column)
}

// A column no relation owns is unresolvable: it must not be attributed to an
// arbitrary relation.
func TestScope_ResolveColumn_MetadataRejectsUnknownColumn(t *testing.T) {
	scope := NewScope(nil)
	scope.AddTable(tableWithColumns("a", []string{"id"}))
	scope.AddTable(tableWithColumns("b", []string{"id"}))

	resolved, err := scope.ResolveColumn(ColumnRef{Column: "nope"})
	require.Error(t, err)
	require.Nil(t, resolved)
}

// A relation whose columns are unknown is the only one that can still own a name
// no described relation owns, so it answers before one the catalog confirms does
// not — including a temporary relation, which is why an unqualified name over a
// derived table reaches that table's own lineage.
func TestScope_ResolveColumn_UndescribedRelationAnswers(t *testing.T) {
	scope := NewScope(nil)
	scope.AddTable(tableWithColumns("a", []string{"id"}))
	scope.AddTable(&TableRef{Table: "b", Alias: "b"})

	resolved, err := scope.ResolveColumn(ColumnRef{Column: "z"})
	require.NoError(t, err)
	require.Equal(t, "b", resolved.Table)

	derived := NewScope(nil)
	derived.AddTable(tableWithColumns("a", []string{"id"}))
	derived.AddTable(&TableRef{Table: "d", Alias: "d", IsSubquery: true})

	resolved, err = derived.ResolveColumn(ColumnRef{Column: "z"})
	require.NoError(t, err)
	require.Equal(t, "d", resolved.Table)
}

// A single relation keeps the ordering rule: there is nothing to disambiguate,
// and stale metadata must not drop a column that does exist.
func TestScope_ResolveColumn_SingleTableKeepsFallback(t *testing.T) {
	scope := NewScope(nil)
	scope.AddTable(tableWithColumns("a", []string{"id"}))

	resolved, err := scope.ResolveColumn(ColumnRef{Column: "not_in_metadata"})
	require.NoError(t, err)
	require.Equal(t, "a", resolved.Table)
}

func tableWithColumns(name string, columns []string) *TableRef {
	ref := &TableRef{Table: name, Alias: name}
	ref.SetColumnLookup(func() []string { return columns })
	return ref
}

// TestScope_WholeRowReferences pins the rule an engine with a row type needs: a bare
// name that owns no column and does name a relation reads that relation's whole row, and
// every scope of the statement answers it the same way.
func TestScope_WholeRowReferences(t *testing.T) {
	documented := func() *Scope {
		s := NewScope(nil)
		s.SetWholeRowReferences(true)
		s.AddTable(tableWithColumns("docs", []string{"id"}))
		s.AddTable(&TableRef{Table: "u", Alias: "u"})
		return s
	}

	t.Run("a name that owns no column but names a relation is its whole row", func(t *testing.T) {
		resolved, err := documented().ResolveColumnRefs(ColumnRef{Column: "u"})
		require.NoError(t, err)
		require.Len(t, resolved, 1)
		require.Equal(t, model.WildcardColumn, resolved[0].Ref.Column)
		require.Equal(t, "u", resolved[0].Ref.Table)
		require.NotNil(t, resolved[0].Relation)
	})

	t.Run("a column is answered before a relation of the same name", func(t *testing.T) {
		resolved, err := documented().ResolveColumnRefs(ColumnRef{Column: "id"})
		require.NoError(t, err)
		require.Equal(t, "id", resolved[0].Ref.Column)
	})

	t.Run("a name that owns nothing keeps the reading the scope always had", func(t *testing.T) {
		// The rule is a name resolving to a relation, not every name resolving to one.
		s := NewScope(nil)
		s.SetWholeRowReferences(true)
		s.AddTable(tableWithColumns("docs", []string{"id"}))

		resolved, err := s.ResolveColumnRefs(ColumnRef{Column: "nope"})
		require.NoError(t, err)
		require.Equal(t, "nope", resolved[0].Ref.Column)
	})

	t.Run("a dialect that does not set it reads a column", func(t *testing.T) {
		s := NewScope(nil)
		s.AddTable(&TableRef{Table: "u", Alias: "u"})

		resolved, err := s.ResolveColumnRefs(ColumnRef{Column: "u"})
		require.NoError(t, err)
		require.Equal(t, "u", resolved[0].Ref.Column, "an engine without a row type has no whole row to read")
	})

	t.Run("a child scope inherits it", func(t *testing.T) {
		child := NewScope(documented())
		child.AddTable(tableWithColumns("other", []string{"id"}))

		resolved, err := child.ResolveColumnRefs(ColumnRef{Column: "u"})
		require.NoError(t, err)
		require.Equal(t, model.WildcardColumn, resolved[0].Ref.Column)
	})

	t.Run("a scope that borrows another's definitions inherits it too", func(t *testing.T) {
		// ON CONFLICT's scope has no relation parent, and the engine's name rules follow
		// the statement rather than the relation namespace: the scope answers names the
		// way the statement it belongs to does, for the relations it holds itself.
		borrowed := NewScopeWithDefinitions(nil, documented())
		borrowed.AddTable(&TableRef{Table: "docs", Alias: "docs"})

		resolved, err := borrowed.ResolveColumnRefs(ColumnRef{Column: "docs"})
		require.NoError(t, err)
		require.Equal(t, model.WildcardColumn, resolved[0].Ref.Column)
	})
}

// Several relations owning the name is not a guess to make: every one of them is
// a real source, which is what a coalesced USING or NATURAL JOIN column looks
// like.
func TestScope_ResolveColumnRefs_ReturnsEveryOwner(t *testing.T) {
	scope := NewScope(nil)
	scope.AddTable(tableWithColumns("a", []string{"id", "x"}))
	scope.AddTable(tableWithColumns("b", []string{"id", "y"}))

	resolved, err := scope.ResolveColumnRefs(ColumnRef{Column: "id"})
	require.NoError(t, err)
	require.Len(t, resolved, 2)
	require.Equal(t, "a", resolved[0].Ref.Table)
	require.Equal(t, "b", resolved[1].Ref.Table)
	require.Same(t, scope.Tables()[0], resolved[0].Relation)
	require.Same(t, scope.Tables()[1], resolved[1].Relation)

	// The singular accessor reports the first of them.
	first, err := scope.ResolveColumn(ColumnRef{Column: "id"})
	require.NoError(t, err)
	require.Equal(t, "a", first.Table)
}

// A scope whose relations are all known and none of which owns the name does not
// provide it, so the search continues in the enclosing scope: this is what makes
// a correlated reference to an outer column resolve instead of being dropped or
// attributed to an unrelated inner table.
func TestScope_ResolveColumn_CorrelatedOuterReference(t *testing.T) {
	outer := NewScope(nil)
	outer.AddTable(tableWithColumns("orders", []string{"id", "amount"}))
	inner := NewScope(outer)
	inner.AddTable(tableWithColumns("customers", []string{"id", "name"}))

	resolved, err := inner.ResolveColumn(ColumnRef{Column: "amount"})
	require.NoError(t, err)
	require.Equal(t, "orders", resolved.Table)
	require.Equal(t, "amount", resolved.Column)

	// A name the enclosing scope does not own either is not invented: the single
	// inner relation keeps it, because a lone candidate is not a guess.
	resolved, err = inner.ResolveColumn(ColumnRef{Column: "nosuch"})
	require.NoError(t, err)
	require.Equal(t, "customers", resolved.Table)
}

// The search reaches outward only when the current scope is known not to provide
// the name. An ambiguous or an undecidable scope answers locally even when an
// enclosing scope owns the name.
func TestScope_ResolveColumn_AmbiguousDoesNotReachOutward(t *testing.T) {
	outer := NewScope(nil)
	outer.AddTable(tableWithColumns("orders", []string{"id", "amount"}))
	inner := NewScope(outer)
	inner.AddTable(tableWithColumns("customers", []string{"id", "amount"}))
	inner.AddTable(tableWithColumns("regions", []string{"id", "amount"}))

	// Ambiguous: the enclosing scope's `amount` is not the answer.
	resolved, err := inner.ResolveColumn(ColumnRef{Column: "amount"})
	require.NoError(t, err)
	require.Equal(t, "customers", resolved.Table)

	// Undecidable: a relation whose columns are unknown may own the name, so it
	// answers here rather than the enclosing scope.
	undecidable := NewScope(outer)
	undecidable.AddTable(tableWithColumns("customers", []string{"id"}))
	undecidable.AddTable(&TableRef{Table: "zarchive", Alias: "zarchive"})
	resolved, err = undecidable.ResolveColumn(ColumnRef{Column: "amount"})
	require.NoError(t, err)
	require.Equal(t, "zarchive", resolved.Table)
}

// A relation the catalog confirms owns the name is preferred over a temporary
// relation that might also own it: the confirmed owner is a fact, the temporary
// relation's columns are not described here at all.
func TestScope_ResolveColumn_ConfirmedOwnerBeatsTemporary(t *testing.T) {
	scope := NewScope(nil)
	scope.AddTable(&TableRef{Table: "aaa", Alias: "aaa", IsCTE: true})
	scope.AddTable(tableWithColumns("zzz", []string{"id"}))

	resolved, err := scope.ResolveColumn(ColumnRef{Column: "id"})
	require.NoError(t, err)
	require.Equal(t, "zzz", resolved.Table)
}

// A qualified reference has exactly one resolution however many relations share
// the name.
func TestScope_ResolveColumnRefs_QualifiedIsSingle(t *testing.T) {
	scope := NewScope(nil)
	scope.AddTable(&TableRef{Schema: "db1", Table: "t", Alias: "t"})
	scope.AddTable(&TableRef{Schema: "db2", Table: "t", Alias: "t"})

	resolved, err := scope.ResolveColumnRefs(ColumnRef{Schema: "db2", Table: "t", Column: "id"})
	require.NoError(t, err)
	require.Len(t, resolved, 1)
	require.Equal(t, "db2", resolved[0].Ref.Schema)
	require.Equal(t, "db2", resolved[0].Relation.Schema)
}

func TestScope_ResolveColumn_NotFound(t *testing.T) {
	scope := NewScope(nil)

	table := &TableRef{
		Schema: "mydb",
		Table:  "users",
		Alias:  "u",
	}
	scope.AddTable(table)

	// Try to resolve column from non-existent table
	colRef := ColumnRef{
		Table:  "orders",
		Column: "id",
	}

	resolved, err := scope.ResolveColumn(colRef)
	require.Error(t, err)
	require.Nil(t, resolved)
	require.Contains(t, err.Error(), "table not found")
}

// A reference that was already resolved in the scope it came from must pass
// through unchanged, even though this scope has no matching table. This is what
// lets a merged set-operation arm or a flattened expression subquery keep the
// table it resolved to in a sibling scope.
func TestScope_ResolveColumn_ResolvedPassThrough(t *testing.T) {
	scope := NewScope(nil)

	colRef := ColumnRef{Schema: "db", Table: "t", Column: "c", Resolved: true}

	resolved, err := scope.ResolveColumn(colRef)
	require.NoError(t, err)
	require.Equal(t, colRef, *resolved)
}

func TestScope_ResolveColumn_InParentScope(t *testing.T) {
	parent := NewScope(nil)
	child := NewScope(parent)

	table := &TableRef{
		Schema: "mydb",
		Table:  "users",
		Alias:  "",
	}
	parent.AddTable(table)

	// Child should be able to resolve column from parent scope
	colRef := ColumnRef{
		Column: "id",
	}

	resolved, err := child.ResolveColumn(colRef)
	require.NoError(t, err)
	require.NotNil(t, resolved)
	require.Equal(t, "users", resolved.Table)
}

func TestScope_ResolveColumn_CTE(t *testing.T) {
	scope := NewScope(nil)

	cte := &CTEDefinition{
		Name:    "my_cte",
		Columns: []string{"id", "name"},
	}
	scope.AddCTE(cte)

	// Resolve column from CTE
	colRef := ColumnRef{
		Table:  "my_cte",
		Column: "id",
	}

	resolved, err := scope.ResolveColumn(colRef)
	require.NoError(t, err)
	require.NotNil(t, resolved)
	require.Equal(t, "", resolved.Schema)
	require.Equal(t, "my_cte", resolved.Table)
	require.Equal(t, "id", resolved.Column)
}

func TestScope_ResolveColumn_Subquery(t *testing.T) {
	scope := NewScope(nil)

	subquery := &TableRef{
		Schema:     "",
		Table:      "sq",
		Alias:      "sq",
		IsSubquery: true,
	}
	scope.AddTable(subquery)

	// Resolve column from subquery
	colRef := ColumnRef{
		Table:  "sq",
		Column: "total",
	}

	resolved, err := scope.ResolveColumn(colRef)
	require.NoError(t, err)
	require.NotNil(t, resolved)
	require.Equal(t, "sq", resolved.Table)
	require.Equal(t, "total", resolved.Column)
}

func TestScope_NestedScopes(t *testing.T) {
	// Create a hierarchy: root -> child1 -> child2
	root := NewScope(nil)
	child1 := NewScope(root)
	child2 := NewScope(child1)

	// Add tables at different levels
	rootTable := &TableRef{Schema: "db", Table: "root_table", Alias: ""}
	child1Table := &TableRef{Schema: "db", Table: "child1_table", Alias: ""}
	child2Table := &TableRef{Schema: "db", Table: "child2_table", Alias: ""}

	root.AddTable(rootTable)
	child1.AddTable(child1Table)
	child2.AddTable(child2Table)

	// child2 should find its own table
	found, ok := child2.FindTable("child2_table")
	require.True(t, ok)
	require.Equal(t, child2Table, found)

	// child2 should find child1's table
	found, ok = child2.FindTable("child1_table")
	require.True(t, ok)
	require.Equal(t, child1Table, found)

	// child2 should find root's table
	found, ok = child2.FindTable("root_table")
	require.True(t, ok)
	require.Equal(t, rootTable, found)

	// root should not find child1's table
	_, ok = root.FindTable("child1_table")
	require.False(t, ok)

	// root should not find child2's table
	_, ok = root.FindTable("child2_table")
	require.False(t, ok)
}

// TestScope_NamesCompareCaseSensitivelyByDefault pins the default every dialect but T-SQL
// keeps: a reference that differs in case from the relation's name addresses nothing. A
// case-sensitive engine really does name two objects with `t` and `T` — MySQL's table names on
// a case-sensitive filesystem, a PostgreSQL quoted alias — so a dialect has to ask for the
// other rule.
func TestScope_NamesCompareCaseSensitivelyByDefault(t *testing.T) {
	scope := NewScope(nil)
	scope.AddTable(&TableRef{Table: "t"})
	scope.AddTable(&TableRef{Table: "with alias", Alias: "x"})
	scope.AddCTE(&CTEDefinition{Name: "c"})

	_, ok := scope.FindRelation(RelationKey{Name: "T"})
	require.False(t, ok)
	_, ok = scope.FindRelation(RelationKey{Name: "X"})
	require.False(t, ok)
	_, ok = scope.FindCTE("C")
	require.False(t, ok)
	_, ok = scope.findCTEQualifier("C")
	require.False(t, ok)
}

// TestScope_FoldNamesBindsCaseInsensitively pins the rule a case-insensitive engine needs, the
// one T-SQL turns on: `SELECT T.a FROM t` reads the table `t`, whichever case either side was
// written in, for a relation, an alias and a CTE alike. A child scope inherits the rule,
// because every query level of one statement is bound by the same collation.
func TestScope_FoldNamesBindsCaseInsensitively(t *testing.T) {
	root := NewScope(nil)
	root.SetFoldNames(true)
	root.AddTable(&TableRef{Table: "t"})
	root.AddTable(&TableRef{Table: "with alias", Alias: "x"})
	root.AddCTE(&CTEDefinition{Name: "c"})

	for _, tc := range []RelationKey{{Name: "T"}, {Name: "t"}} {
		ref, ok := root.FindRelation(tc)
		require.True(t, ok, tc)
		require.Equal(t, "t", ref.Table)
	}
	ref, ok := root.FindRelation(RelationKey{Name: "X"})
	require.True(t, ok)
	require.Equal(t, "with alias", ref.Table)
	_, ok = root.FindCTE("C")
	require.True(t, ok)
	_, ok = root.findCTEQualifier("C")
	require.True(t, ok)

	// A qualifier's case folds too: a schema is an identifier like any other.
	root.AddTable(&TableRef{Schema: "dbo", Table: "orders"})
	ref, ok = root.FindRelation(RelationKey{Qualifier: "DBO", Name: "ORDERS"})
	require.True(t, ok)
	require.Equal(t, "orders", ref.Table)

	child := NewScope(root)
	_, ok = child.FindRelation(RelationKey{Name: "T"})
	require.True(t, ok, "a child scope inherits the rule from its parent")
	_, ok = child.FindCTE("C")
	require.True(t, ok, "a child scope looks a CTE up under the same rule")

	// What is recorded keeps the spelling the statement wrote: folding decides which relation a
	// reference addresses, never how that relation is named on an edge.
	resolved, relation, err := root.ResolveColumnRef(ColumnRef{Table: "T", Column: "a"})
	require.NoError(t, err)
	require.Equal(t, "t", resolved.Table)
	require.Equal(t, "t", relation.Table)
}

// TestScope_FoldNamesRegistersOneRelation pins that a case-insensitive scope does not hold the
// same relation twice under two spellings: `FROM t, T` names one table, and two registrations
// would make a wildcard emit every column twice.
func TestScope_FoldNamesRegistersOneRelation(t *testing.T) {
	scope := NewScope(nil)
	scope.SetFoldNames(true)
	scope.AddTable(&TableRef{Table: "t"})
	scope.AddTable(&TableRef{Table: "T"})
	require.Len(t, scope.Tables(), 1)

	sensitive := NewScope(nil)
	sensitive.AddTable(&TableRef{Table: "t"})
	sensitive.AddTable(&TableRef{Table: "T"})
	require.Len(t, sensitive.Tables(), 2)
}

// TestScope_FoldedLookupsAreDeterministic pins that a folded lookup does not answer from Go's
// map order: two definitions that differ only in case are one definition to an engine that
// binds them the same way, and a scope that somehow holds both still has to answer the same
// way every time.
func TestScope_FoldedLookupsAreDeterministic(t *testing.T) {
	scope := NewScope(nil)
	scope.SetFoldNames(true)
	scope.AddCTE(&CTEDefinition{Name: "c", Columns: []string{"lower"}})
	scope.AddCTE(&CTEDefinition{Name: "C", Columns: []string{"upper"}})

	for i := 0; i < 100; i++ {
		cte, ok := scope.findCTEQualifier("c")
		require.True(t, ok)
		require.Equal(t, []string{"lower"}, cte.Columns)
	}
}

// TestScope_VerifyQualifiedColumns pins the option a dialect sets when its engine
// reads a qualified reference against the catalog as well as against the relation
// it addresses. Off is the reading every other dialect keeps.
func TestScope_VerifyQualifiedColumns(t *testing.T) {
	described := func() *Scope {
		s := NewScope(nil)
		s.SetVerifyQualifiedColumns(true)
		s.AddTable(tableWithColumns("ev2", []string{"id", "name"}))
		return s
	}

	t.Run("a described relation that does not own the column resolves to nothing", func(t *testing.T) {
		resolved, err := described().ResolveColumnRefs(ColumnRef{Table: "ev2", Column: "nope"})
		require.ErrorContains(t, err, "column not found: ev2.nope")
		require.Empty(t, resolved)
	})

	t.Run("the same reference resolves when the dialect does not verify", func(t *testing.T) {
		// A partial catalog must not turn an edge into a gap on its own, so a scope
		// that never asks the question keeps the reading it had.
		s := NewScope(nil)
		s.AddTable(tableWithColumns("ev2", []string{"id", "name"}))

		resolved, err := s.ResolveColumnRefs(ColumnRef{Table: "ev2", Column: "nope"})
		require.NoError(t, err)
		require.Equal(t, "nope", resolved[0].Ref.Column)
	})

	t.Run("a column the relation owns resolves", func(t *testing.T) {
		resolved, err := described().ResolveColumnRefs(ColumnRef{Table: "ev2", Column: "name"})
		require.NoError(t, err)
		require.Equal(t, "name", resolved[0].Ref.Column)
	})

	t.Run("a column name is compared case-insensitively", func(t *testing.T) {
		resolved, err := described().ResolveColumnRefs(ColumnRef{Table: "ev2", Column: "NAME"})
		require.NoError(t, err)
		require.Equal(t, "NAME", resolved[0].Ref.Column)
	})

	t.Run("an undescribed relation keeps the lenient reading", func(t *testing.T) {
		s := NewScope(nil)
		s.SetVerifyQualifiedColumns(true)
		s.AddTable(&TableRef{Table: "ev2", Alias: "ev2"})

		resolved, err := s.ResolveColumnRefs(ColumnRef{Table: "ev2", Column: "nope"})
		require.NoError(t, err)
		require.Equal(t, "nope", resolved[0].Ref.Column)
	})

	t.Run("a relation whose lookup answers with no names is unknown, not empty", func(t *testing.T) {
		for _, names := range [][]string{nil, {}} {
			s := NewScope(nil)
			s.SetVerifyQualifiedColumns(true)
			s.AddTable(tableWithColumns("ev2", names))

			resolved, err := s.ResolveColumnRefs(ColumnRef{Table: "ev2", Column: "nope"})
			require.NoError(t, err, "names=%v", names)
			require.Equal(t, "nope", resolved[0].Ref.Column)
		}
	})

	t.Run("a wildcard names columns rather than a column", func(t *testing.T) {
		resolved, err := described().ResolveColumnRefs(ColumnRef{Table: "ev2", Column: model.WildcardColumn})
		require.NoError(t, err)
		require.Equal(t, model.WildcardColumn, resolved[0].Ref.Column)
	})

	t.Run("a reference with no column is not verified", func(t *testing.T) {
		resolved, err := described().ResolveColumnRefs(ColumnRef{Table: "ev2"})
		require.NoError(t, err)
		require.Empty(t, resolved[0].Ref.Column)
	})

	t.Run("an already-resolved reference is not verified", func(t *testing.T) {
		// It was resolved against the scope it came from, which is the only scope
		// that can answer the question.
		resolved, err := described().ResolveColumnRefs(ColumnRef{Table: "ev2", Column: "nope", Resolved: true})
		require.NoError(t, err)
		require.Equal(t, "nope", resolved[0].Ref.Column)
	})

	t.Run("a query-local relation is not verified", func(t *testing.T) {
		// Its column list is the analyzer's own account of what the query exposes,
		// not what the engine accepts, so it is not evidence for a gap.
		s := NewScope(nil)
		s.SetVerifyQualifiedColumns(true)
		derived := tableWithColumns("d", []string{"a"})
		derived.IsSubquery = true
		s.AddTable(derived)

		resolved, err := s.ResolveColumnRefs(ColumnRef{Table: "d", Column: "b"})
		require.NoError(t, err)
		require.Equal(t, "b", resolved[0].Ref.Column)

		cte := tableWithColumns("c", []string{"a"})
		cte.IsCTE = true
		withCTE := NewScope(nil)
		withCTE.SetVerifyQualifiedColumns(true)
		withCTE.AddTable(cte)

		resolved, err = withCTE.ResolveColumnRefs(ColumnRef{Table: "c", Column: "b"})
		require.NoError(t, err)
		require.Equal(t, "b", resolved[0].Ref.Column)
	})

	t.Run("a child scope inherits the rule", func(t *testing.T) {
		child := NewScope(described())
		_, err := child.ResolveColumnRefs(ColumnRef{Table: "ev2", Column: "nope"})
		require.ErrorContains(t, err, "column not found: ev2.nope")
	})

	t.Run("a qualifier that addresses no relation still names the qualifier", func(t *testing.T) {
		_, err := described().ResolveColumnRefs(ColumnRef{Table: "ev3", Column: "nope"})
		require.ErrorContains(t, err, "table not found: ev3")
	})
}
