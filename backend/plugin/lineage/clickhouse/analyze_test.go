package clickhouse

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/catalog"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/model"
)

// fakeCatalog answers the registry lookups an analysis makes, so a wildcard can be
// expanded and a target's columns known without a database.
type fakeCatalog map[string][]string

func (f fakeCatalog) GetTable(_ context.Context, id model.ObjectIdentifier) (*catalog.TableMeta, error) {
	columns, ok := f[id.FullName()]
	if !ok {
		return nil, nil
	}
	meta := &catalog.TableMeta{ID: id}
	for _, column := range columns {
		meta.Columns = append(meta.Columns, catalog.ColumnMeta{Name: column})
	}
	return meta, nil
}

// analyzeRelations analyzes one statement in database `acc` and returns its edges.
func analyzeRelations(t *testing.T, sql string, cat catalog.Provide) []model.ColumnRelation {
	t.Helper()
	ctx := catalog.WithAnalysisContext(context.Background(), catalog.AnalysisContext{
		InstanceID: "ins1",
		Database:   "acc",
	})
	relations, err := Analyze(ctx, sql, cat)
	require.NoError(t, err, "analysis of %q", sql)
	return relations
}

// edgeSet renders one statement's edges as "source -> target [operations]", which is
// the shape a reader can check against the SQL rather than against the AST.
func edgeSet(t *testing.T, sql string, cat catalog.Provide) []string {
	t.Helper()
	relations := analyzeRelations(t, sql, cat)
	out := make([]string, 0, len(relations))
	for _, relation := range relations {
		out = append(out, fmt.Sprintf("%s -> %s [%s]",
			edgeName(relation.Source), edgeName(relation.Target), operations(relation.Transformation)))
	}
	return out
}

// edgeSetWithTemp renders the same shape with the target's temporary flag, which is
// the field a consumer reads to tell a stored target from the statement's own result.
func edgeSetWithTemp(t *testing.T, sql string) []string {
	t.Helper()
	return edgeStringsWithTemp(analyzeRelations(t, sql, nil))
}

// edgeStringsWithTemp renders edges as "source -> target [operations] is_temp=…" so a
// case that also expects a gap can assert the edges without the helper refusing it.
func edgeStringsWithTemp(relations []model.ColumnRelation) []string {
	out := make([]string, 0, len(relations))
	for _, relation := range relations {
		out = append(out, fmt.Sprintf("%s -> %s [%s] is_temp=%t",
			edgeName(relation.Source), edgeName(relation.Target), operations(relation.Transformation), relation.IsTemp))
	}
	return out
}

// analyzeWithGap analyzes one statement that reports a gap and returns the edges beside
// that error, so a case asserts both what the analysis found and what it said it could
// not represent.
func analyzeWithGap(t *testing.T, sql string) ([]model.ColumnRelation, error) {
	t.Helper()
	ctx := catalog.WithAnalysisContext(context.Background(), catalog.AnalysisContext{
		InstanceID: "ins1",
		Database:   "acc",
	})
	relations, err := Analyze(ctx, sql, nil)
	require.Error(t, err, "analysis of %q", sql)
	return relations, err
}

func edgeName(column model.Column) string {
	name := column.Table.FullName()
	if column.Name == "" {
		// A predicate decides the rows, not a column's value; the model records it
		// against an empty target column.
		return name + ".__rows__"
	}
	return name + "." + column.Name
}

func operations(transformations []model.Transformation) string {
	names := ""
	for i, transformation := range transformations {
		if i > 0 {
			names += ","
		}
		names += string(transformation.Operation)
	}
	return names
}

// The registration binds the engine and states the one dialect fact the scope resolver
// obeys: ClickHouse compares an identifier byte for byte.
func TestRegistration(t *testing.T) {
	t.Parallel()

	registration := Registration()
	require.Equal(t, storepb.Engine_CLICKHOUSE, registration.Engine)
	require.NotNil(t, registration.Analyze)
	require.NotNil(t, registration.Split)
	require.False(t, registration.FoldIdentifierNames,
		"ClickHouse binds `Foo` and `foo` as two objects")
}

func TestSplitStatements(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		script string
		want   []string
	}{
		{name: "empty", script: ""},
		{name: "one statement", script: "SELECT 1", want: []string{"SELECT 1"}},
		{
			name:   "two statements",
			script: "SELECT 1; SELECT 2;",
			want:   []string{"SELECT 1", "SELECT 2"},
		},
		{
			name:   "a semicolon in a string does not split",
			script: "SELECT 'a;b' AS v; SELECT 2",
			want:   []string{"SELECT 'a;b' AS v", "SELECT 2"},
		},
		{
			name:   "a heredoc string does not split",
			script: "SELECT $$a;b$$ AS v; SELECT 2",
			want:   []string{"SELECT $$a;b$$ AS v", "SELECT 2"},
		},
		{
			name:   "a comment-only segment is dropped",
			script: "SELECT 1; -- trailing note\n; SELECT 2",
			want:   []string{"SELECT 1; -- trailing note", "SELECT 2"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, SplitStatements(tc.script))
		})
	}
}

// A query's column edges and its predicate edges are separate facts: a filter's columns
// reach the rows, not the value of any output column.
func TestQueryEdges(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sql  string
		want []string
	}{
		{
			name: "copy a column",
			sql:  "SELECT id FROM orders",
			want: []string{"orders.id -> __result__.id []"},
		},
		{
			name: "a computed column is a projection",
			sql:  "SELECT id + 1 AS next FROM orders",
			want: []string{"orders.id -> __result__.next [OPERATOR]"},
		},
		{
			name: "a join reads both sides and its condition decides rows",
			sql:  "SELECT o.id, u.name FROM orders o JOIN users u ON o.uid = u.id",
			want: []string{
				"orders.id -> __result__.id []",
				"users.name -> __result__.name []",
				"orders.uid -> __result__.__rows__ [JOIN]",
				"users.id -> __result__.__rows__ [JOIN]",
			},
		},
		{
			name: "PREWHERE is a filter too",
			sql:  "SELECT id FROM orders PREWHERE amt > 1",
			want: []string{
				"orders.id -> __result__.id []",
				"orders.amt -> __result__.__rows__ [FILTER]",
			},
		},
		{
			name: "a table-wide aggregate depends on the relation",
			sql:  "SELECT count() AS n FROM orders",
			want: []string{"orders.* -> __result__.n [AGGREGATE]"},
		},
		{
			name: "a named window's keys shape its frame",
			sql:  "SELECT row_number() OVER (PARTITION BY uid) AS rn FROM orders",
			want: []string{"orders.uid -> __result__.rn [WINDOW]"},
		},
		{
			name: "QUALIFY filters after the window",
			sql:  "SELECT id FROM orders QUALIFY row_number() OVER (PARTITION BY uid) = 1",
			want: []string{
				"orders.id -> __result__.id []",
				"orders.uid -> __result__.__rows__ [FILTER]",
			},
		},
		{
			name: "both union arms are labelled",
			sql:  "SELECT id FROM orders UNION ALL SELECT id FROM paid",
			want: []string{
				"orders.id -> __result__.id [UNION]",
				"paid.id -> __result__.id [UNION]",
			},
		},
		{
			// An arm's source columns are resolved before the operation merges them, so an
			// expression subquery in the first arm keeps its own source and transformation.
			name: "an expression subquery in the first union arm",
			sql:  "SELECT (SELECT max(amt) FROM paid) AS m UNION ALL SELECT id FROM orders",
			want: []string{
				"paid.amt -> __result__.m [UNION,AGGREGATE,PROJECT]",
				"orders.id -> __result__.m [UNION]",
			},
		},
		{
			// The same for an arm beyond the first, which has a relation namespace of its own.
			name: "an expression subquery in a later union arm",
			sql:  "SELECT id FROM orders UNION ALL SELECT (SELECT max(amt) FROM paid) AS m",
			want: []string{
				"orders.id -> __result__.id [UNION]",
				"paid.amt -> __result__.id [UNION,AGGREGATE,PROJECT]",
			},
		},
		{
			name: "a joined column in a union arm keeps its source",
			sql:  "SELECT tag FROM orders ARRAY JOIN tags AS tag UNION ALL SELECT id FROM paid",
			want: []string{
				"orders.tags -> __result__.tag [UNION,FUNCTION]",
				"paid.id -> __result__.tag [UNION]",
				"orders.tags -> __result__.__rows__ [FUNCTION]",
			},
		},
		{
			name: "a CTE is traced through to its source",
			sql:  "WITH p AS (SELECT id, amt FROM orders WHERE amt > 0) SELECT id FROM p",
			want: []string{
				"orders.id -> __result__.id []",
				"orders.amt -> __result__.__rows__ [FILTER]",
			},
		},
		{
			name: "a scalar subquery contributes its own source",
			sql:  "SELECT (SELECT max(amt) FROM paid) AS top FROM orders",
			want: []string{"paid.amt -> __result__.top [AGGREGATE,PROJECT]"},
		},
		{
			name: "a scalar WITH alias is an expression, not a column",
			sql:  "WITH 1 AS one SELECT id FROM orders WHERE uid = one",
			want: []string{
				"orders.id -> __result__.id []",
				"orders.uid -> __result__.__rows__ [FILTER]",
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, edgeSet(t, tc.sql, nil))
		})
	}
}

// expressionSubqueryCatalog describes the two relations the subquery cases read. A
// catalog makes the expansion concrete: `*` names one output column per column, so a
// relation the analysis invented for a subquery shows up as an edge instead of a
// wildcard.
var expressionSubqueryCatalog = fakeCatalog{
	"acc.orders": {"id", "tags"},
	"acc.paid":   {"id", "amt"},
}

// A subquery written inside an expression is not a FROM item. The relation this analysis
// invents for it exists only to trace that expression's columns, and registering it in the
// outer scope let `*` expand it, let a table-wide aggregate depend on it, and let an
// unqualified name bind to it — so the analysis answered output columns the query never
// selects. MySQL answers the first statement below with the same four edges this pins.
func TestExpressionSubqueriesDoNotAddOutputColumns(t *testing.T) {
	t.Parallel()

	t.Run("a star expands the FROM relations only", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"acc.orders.* -> __result__.id []",
			"acc.orders.* -> __result__.tags []",
			"acc.orders.id -> __result__.__rows__ [FILTER]",
			"acc.paid.id -> __result__.__rows__ [FILTER]",
		}, edgeSet(t, "SELECT * FROM acc.orders WHERE id IN (SELECT id FROM acc.paid)", expressionSubqueryCatalog))
	})

	t.Run("a table-wide aggregate depends on the FROM relations only", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"acc.orders.* -> __result__.n [AGGREGATE]",
			"acc.orders.id -> __result__.__rows__ [FILTER]",
			"acc.paid.id -> __result__.__rows__ [FILTER]",
		}, edgeSet(t, "SELECT count() AS n FROM acc.orders WHERE id IN (SELECT id FROM acc.paid)", expressionSubqueryCatalog))
	})

	t.Run("a scalar subquery beside a star contributes its own output", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"acc.paid.amt -> __result__.m [AGGREGATE,PROJECT]",
			"acc.orders.* -> __result__.id []",
			"acc.orders.* -> __result__.tags []",
		}, edgeSet(t, "SELECT (SELECT max(amt) FROM acc.paid) AS m, * FROM acc.orders", expressionSubqueryCatalog))
	})

	t.Run("an unqualified name does not bind to the subquery's relation", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"acc.orders.id -> __result__.id []",
			"acc.orders.id -> __result__.__rows__ [FILTER]",
			"acc.paid.id -> __result__.__rows__ [FILTER]",
		}, edgeSet(t, "SELECT id FROM acc.orders WHERE id IN (SELECT id FROM acc.paid)", expressionSubqueryCatalog))
	})
}

// A lambda's parameters are its own binding, not columns of the query. ClickHouse reads
// the column `tags` in `arrayMap(x -> x + 1, tags)` and no column `x`: a relation that
// owns an `x` was read through the lambda, which recorded an edge for a value the query
// never reads, and a relation that owns none produced an unresolved gap that turned the
// whole analysis into a partial one.
func TestLambdaParametersAreNotColumns(t *testing.T) {
	t.Parallel()

	// Every parameter name is also described as a column, so a parameter read as a column
	// shows up as an edge rather than as a gap.
	cat := fakeCatalog{"acc.orders": {"id", "tags", "x", "y"}}

	t.Run("arrayMap", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{"acc.orders.tags -> __result__.mapped [FUNCTION]"},
			edgeSet(t, "SELECT arrayMap(x -> x + 1, tags) AS mapped FROM acc.orders", cat))
	})

	t.Run("arrayFilter", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{"acc.orders.tags -> __result__.kept [FUNCTION]"},
			edgeSet(t, "SELECT arrayFilter(x -> x > 1, tags) AS kept FROM acc.orders", cat))
	})

	t.Run("a nested lambda keeps the outer parameters bound", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{"acc.orders.tags -> __result__.mapped [FUNCTION]"},
			edgeSet(t, "SELECT arrayMap(x -> arrayMap(y -> x + y, tags), tags) AS mapped FROM acc.orders", cat))
	})
}

// ClickHouse spells a qualified column and a named-tuple member with the same dot, and
// the parser cannot tell them apart. The analyzer decides by the FROM relations, which is
// the only place the answer exists.
func TestDottedReferenceDisambiguation(t *testing.T) {
	t.Parallel()

	t.Run("a qualifier that names a relation is a column", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{"orders.id -> __result__.id []"},
			edgeSet(t, "SELECT o.id FROM orders o", nil))
	})

	t.Run("a database and a table qualify the column", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{"db.orders.id -> __result__.id []"},
			edgeSet(t, "SELECT db.orders.id FROM db.orders", nil))
	})

	t.Run("an unqualified path is a tuple member", func(t *testing.T) {
		t.Parallel()
		// `t` is a column of a tuple type, not a relation, so `t.a.b` reads column t.
		require.Equal(t, []string{"orders.t -> __result__.b []"},
			edgeSet(t, "SELECT t.a.b FROM orders", nil))
	})

	t.Run("a qualified member of a tuple column reads the column", func(t *testing.T) {
		t.Parallel()
		// `o.tup.1` selects a member of the tuple column `tup` of relation `o`. The
		// segment before the member names no relation, and reading the first one as the
		// column named the relation itself: `acc.txy.o -> __result__.t1`.
		require.Equal(t, []string{"acc.txy.tup -> __result__.t1 []"},
			edgeSet(t, "SELECT o.tup.1 AS t1 FROM acc.txy o", nil))
		require.Equal(t, []string{"acc.txy.tup -> __result__.b []"},
			edgeSet(t, "SELECT o.tup.b FROM acc.txy o", nil))
	})

	t.Run("a database-qualified member of a tuple column", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{"acc.txy.tup -> __result__.t1 []"},
			edgeSet(t, "SELECT acc.txy.tup.1 AS t1 FROM acc.txy", nil))
	})
}

// A member access on a tuple the query computes reads the columns that produced the
// tuple; it selects part of the value and adds no column of its own. The path's base is
// an expression rather than a name, so the reference cannot be flattened into one, and
// skipping it left the output column with no source and no gap — an output column
// computed from nothing.
func TestTupleMemberAccessOnAComputedValue(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sql  string
	}{
		{name: "a tuple constructor", sql: "SELECT tuple(x, y).1 AS pick FROM acc.txy"},
		{name: "a parenthesized tuple", sql: "SELECT (x, y).1 AS pick FROM acc.txy"},
		{name: "a cast tuple", sql: "SELECT CAST((x, y) AS Tuple(a Int32, b Int32)).1 AS pick FROM acc.txy"},
		{name: "a conditional tuple", sql: "SELECT if(x > 0, (x, y), (y, x)).1 AS pick FROM acc.txy"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, []string{
				"acc.txy.x -> __result__.pick [PROJECT]",
				"acc.txy.y -> __result__.pick [PROJECT]",
			}, edgeSet(t, tc.sql, nil))
		})
	}
}

// An ARRAY JOIN introduces a column of its own, and that column is a source of whatever
// reads it. Measured on ClickHouse 26.3.77.6: the introduced name answers the array's
// elements; it shadows a stored column of the same name for an unqualified reference;
// a qualified `t.name` still reads the stored column; and `*` never includes it.
func TestArrayJoinIntroducesColumns(t *testing.T) {
	t.Parallel()

	// `tag` is described as a column too, so a reference to the introduced name has to
	// choose between the join and the stored column.
	tagCatalog := fakeCatalog{"acc.orders": {"id", "tag", "tags"}}

	t.Run("an alias names the introduced column", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"acc.orders.tags -> __result__.tag [FUNCTION]",
			"acc.orders.tags -> __result__.__rows__ [FUNCTION]",
		}, edgeSet(t, "SELECT tag FROM acc.orders ARRAY JOIN tags AS tag", tagCatalog))
	})

	t.Run("without an alias the array's own name is introduced", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"acc.orders.tags -> __result__.tags [FUNCTION]",
			"acc.orders.tags -> __result__.__rows__ [FUNCTION]",
		}, edgeSet(t, "SELECT tags FROM acc.orders ARRAY JOIN tags", tagCatalog))
	})

	t.Run("every entry of a multi-column join contributes its own source", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"acc.orders.a -> __result__.x [FUNCTION]",
			"acc.orders.b -> __result__.y [FUNCTION]",
			"acc.orders.a -> __result__.__rows__ [FUNCTION]",
			"acc.orders.b -> __result__.__rows__ [FUNCTION]",
		}, edgeSet(t, "SELECT x, y FROM acc.orders ARRAY JOIN a AS x, b AS y",
			fakeCatalog{"acc.orders": {"id", "a", "b", "x"}}))
	})

	t.Run("a qualified reference still reads the stored column", func(t *testing.T) {
		t.Parallel()
		// Measured on 26.3.77.6: `SELECT t.tag FROM t ARRAY JOIN t.tags AS tag` answers the
		// stored column, so the shadow covers unqualified references only.
		require.Equal(t, []string{
			"acc.orders.tag -> __result__.tag []",
			"acc.orders.tags -> __result__.__rows__ [FUNCTION]",
		}, edgeSet(t, "SELECT t.tag FROM acc.orders t ARRAY JOIN t.tags AS tag", tagCatalog))
	})

	t.Run("a view's body maps the joined column onto the view", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"acc.orders.tags -> acc.v.tag [FUNCTION]",
			"acc.orders.tags -> acc.v.__rows__ [FUNCTION]",
		}, edgeSet(t, "CREATE VIEW acc.v AS SELECT tag FROM acc.orders ARRAY JOIN tags AS tag", tagCatalog))
	})
}

// A materialized view is a write trigger: its body's rows land in the table it feeds, so
// that table is the target, never the statement's own result.
func TestMaterializedViewTargetsTheTableItFeeds(t *testing.T) {
	t.Parallel()

	t.Run("a TO target receives the rows", func(t *testing.T) {
		t.Parallel()
		sql := "CREATE MATERIALIZED VIEW acc.mv TO acc.paid AS SELECT id, amt FROM acc.orders"
		require.Equal(t, []string{
			"acc.orders.id -> acc.paid.id []",
			"acc.orders.amt -> acc.paid.amt []",
		}, edgeSet(t, sql, nil))
	})

	t.Run("TO without a database uses the view's own", func(t *testing.T) {
		t.Parallel()
		sql := "CREATE MATERIALIZED VIEW acc.mv TO paid AS SELECT id FROM acc.orders"
		require.Equal(t, []string{"acc.orders.id -> acc.paid.id []"}, edgeSet(t, sql, nil))
	})

	t.Run("without TO the view's own storage receives them", func(t *testing.T) {
		t.Parallel()
		sql := "CREATE MATERIALIZED VIEW acc.mv ENGINE = MergeTree ORDER BY id AS SELECT id FROM acc.orders"
		require.Equal(t, []string{"acc.orders.id -> acc.mv.id []"}, edgeSet(t, sql, nil))
	})
}

// A view's declared column list is read two ways, and only the untyped form is
// positional. A typed list matches the body's output columns by name; a bare-name list
// renames them by position.
func TestViewColumnLists(t *testing.T) {
	t.Parallel()

	t.Run("a typed list names the body's output columns", func(t *testing.T) {
		t.Parallel()
		// The declaration only orders the view's columns: v.z is orders.z although z is
		// declared first, so a positional reading would move every source.
		sql := "CREATE VIEW acc.v (`z` UInt64, `y` UInt64, `x` UInt64) AS SELECT x, y, z FROM acc.orders"
		require.Equal(t, []string{
			"acc.orders.x -> acc.v.x []",
			"acc.orders.y -> acc.v.y []",
			"acc.orders.z -> acc.v.z []",
		}, edgeSet(t, sql, nil))
	})

	t.Run("a typed list the body does not produce is a gap", func(t *testing.T) {
		t.Parallel()
		// The server creates this view and every query against it answers
		// UNKNOWN_IDENTIFIER, so there is no target column to name.
		ctx := catalog.WithAnalysisContext(context.Background(), catalog.AnalysisContext{InstanceID: "ins1", Database: "acc"})
		relations, err := Analyze(ctx,
			"CREATE VIEW acc.v (`a` UInt64, `b` Nullable(Decimal(10, 2))) AS SELECT id, amt FROM acc.orders", nil)
		require.Error(t, err)
		require.Contains(t, err.Error(), "not modelled")
		require.Empty(t, relations, "a broken view must not be guessed by position")
	})

	t.Run("an untyped list renames the body's columns", func(t *testing.T) {
		t.Parallel()
		// The pinned grammar reads a column list only with a type per entry, so the
		// recovery blanks it and the engine's positional rename is applied.
		sql := "CREATE VIEW acc.v (`p`, `q`, `r`) AS SELECT x, y, z FROM acc.orders"
		require.Equal(t, []string{
			"acc.orders.x -> acc.v.p []",
			"acc.orders.y -> acc.v.q []",
			"acc.orders.z -> acc.v.r []",
		}, edgeSet(t, sql, nil))
	})
}

// A predicate decides the rows of the object the statement writes, and only the
// statement's own result is temporary. A consumer that keeps temporary targets out of
// the graph drops every predicate of a view, materialized view or INSERT otherwise.
func TestPredicateEdgesMarkOnlyTheResultTemporary(t *testing.T) {
	t.Parallel()

	t.Run("a bare select's filter reaches its own result", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"acc.orders.id -> __result__.id [] is_temp=true",
			"acc.orders.amt -> __result__.__rows__ [FILTER] is_temp=true",
		}, edgeSetWithTemp(t, "SELECT id FROM acc.orders WHERE amt > 0"))
	})

	t.Run("a view's filter reaches the stored view", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"acc.orders.id -> acc.v.id [] is_temp=false",
			"acc.orders.amt -> acc.v.__rows__ [FILTER] is_temp=false",
		}, edgeSetWithTemp(t, "CREATE VIEW acc.v AS SELECT id FROM acc.orders WHERE amt > 0"))
	})

	t.Run("a materialized view's filter reaches the table it feeds", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"acc.orders.id -> acc.paid.id [] is_temp=false",
			"acc.orders.amt -> acc.paid.__rows__ [FILTER] is_temp=false",
		}, edgeSetWithTemp(t, "CREATE MATERIALIZED VIEW acc.mv TO acc.paid AS SELECT id FROM acc.orders WHERE amt > 0"))
	})

	t.Run("an insert's filter reaches the written table", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"acc.orders.id -> acc.paid.id [] is_temp=false",
			"acc.orders.amt -> acc.paid.__rows__ [FILTER] is_temp=false",
		}, edgeSetWithTemp(t, "INSERT INTO acc.paid (id) SELECT id FROM acc.orders WHERE amt > 0"))
	})
}

// A write's target columns come from the statement's list, or from the target's own
// columns when it declares none.
func TestWriteTargets(t *testing.T) {
	t.Parallel()

	t.Run("INSERT with a column list", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"orders.id -> paid.oid []",
			"orders.amt -> paid.amount []",
		}, edgeSet(t, "INSERT INTO paid (oid, amount) SELECT id, amt FROM orders", nil))
	})

	t.Run("INSERT without one reads the target's columns from the registry", func(t *testing.T) {
		t.Parallel()
		cat := fakeCatalog{"paid": {"oid", "amount"}}
		require.Equal(t, []string{
			"orders.id -> paid.oid []",
			"orders.amt -> paid.amount []",
		}, edgeSet(t, "INSERT INTO paid SELECT id, amt FROM orders", cat))
	})

	t.Run("a values insert records no source column", func(t *testing.T) {
		t.Parallel()
		require.Empty(t, edgeSet(t, "INSERT INTO paid (oid) VALUES (1)", nil))
	})

	t.Run("CREATE TABLE AS SELECT fills the created table", func(t *testing.T) {
		t.Parallel()
		sql := "CREATE TABLE acc.copy ENGINE = MergeTree ORDER BY tuple() AS SELECT id FROM acc.orders"
		require.Equal(t, []string{"acc.orders.id -> acc.copy.id []"}, edgeSet(t, sql, nil))
	})
}

// A deletion writes no column of its target, so its predicate reaches the model's
// deletion field rather than an empty target column.
func TestDeletionsRecordTheDeletionField(t *testing.T) {
	t.Parallel()

	want := []string{"orders.amt -> orders.__deletion__ [DELETE]"}
	require.Equal(t, want, edgeSet(t, "DELETE FROM orders WHERE amt < 0", nil))
	require.Equal(t, want, edgeSet(t, "ALTER TABLE orders DELETE WHERE amt < 0", nil))
}

// An update's assignments are modelled; its predicate is not, because the model has no
// column an unwritten row-set influence could reach.
func TestUpdateRecordsAssignments(t *testing.T) {
	t.Parallel()

	sql := "ALTER TABLE orders UPDATE total = amt * 2 WHERE id > 0"
	require.Equal(t, []string{"orders.amt -> orders.total [OPERATOR]"}, edgeSet(t, sql, nil))
}

// A mutation modifies one table, so a predicate that reads another relation can only do
// it through a subquery, and the model has no field for a row set another relation
// decided. Dropping it in silence left
// `ALTER TABLE a DELETE WHERE x IN (SELECT x FROM b)` reading as a deletion whose only
// input is a.x. The gap is reported instead, the same answer
// backend/plugin/lineage/AGENTS.md gives a multi-table DELETE's join.
func TestMutationReadsAnotherRelationAreReported(t *testing.T) {
	t.Parallel()

	t.Run("a delete predicate that reads a subquery", func(t *testing.T) {
		t.Parallel()
		relations, err := analyzeWithGap(t, "ALTER TABLE acc.a DELETE WHERE x IN (SELECT x FROM acc.b)")
		require.Contains(t, err.Error(), "subquery")
		require.Equal(t, []string{"acc.a.x -> acc.a.__deletion__ [DELETE] is_temp=false"},
			edgeStringsWithTemp(relations))
	})

	t.Run("an update assignment that reads a subquery", func(t *testing.T) {
		t.Parallel()
		relations, err := analyzeWithGap(t, "ALTER TABLE acc.a UPDATE x = (SELECT max(x) FROM acc.b) WHERE id > 0")
		require.Contains(t, err.Error(), "subquery")
		require.Empty(t, relations)
	})

	// The two statements a mutation does model keep their answer, so the new gap cannot
	// be caught by refusing the whole statement class.
	t.Run("the target's own columns are still modelled", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{"acc.a.x -> acc.a.__deletion__ [DELETE]"},
			edgeSet(t, "ALTER TABLE acc.a DELETE WHERE x < 0", nil))
		require.Equal(t, []string{"acc.a.x -> acc.a.y [OPERATOR]"},
			edgeSet(t, "ALTER TABLE acc.a UPDATE y = x + 1 WHERE id > 0", nil))
	})
}

// An INSERT without a column list takes the target's own columns, and the registry is
// where they come from. A target the registry does not describe leaves the mapping to
// fall back to the query's output names, which are not the target's, so the guess is
// reported: the edges still name the relation written, and the gap says the column names
// were taken from the query.
func TestInsertTargetWithoutRegistryColumnsIsReported(t *testing.T) {
	t.Parallel()

	relations, err := analyzeWithGap(t, "INSERT INTO acc.missing SELECT id, amt FROM acc.orders")
	require.Contains(t, err.Error(), "acc.missing")
	require.Equal(t, []string{
		"acc.orders.id -> acc.missing.id [] is_temp=false",
		"acc.orders.amt -> acc.missing.amt [] is_temp=false",
	}, edgeStringsWithTemp(relations))

	t.Run("a declared column list needs no registry lookup", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{"acc.orders.id -> acc.missing.oid []"},
			edgeSet(t, "INSERT INTO acc.missing (oid) SELECT id FROM acc.orders", nil))
	})
}

// A relation this analysis cannot name is reported as a gap, so an empty result never
// reads as "this statement has no lineage".
func TestUnnamedRelationIsReportedAsAGap(t *testing.T) {
	t.Parallel()

	ctx := catalog.WithAnalysisContext(context.Background(), catalog.AnalysisContext{InstanceID: "ins1", Database: "acc"})
	_, err := Analyze(ctx, "SELECT count() FROM url('http://example/x.csv')", nil)
	require.Error(t, err)
	// The error has to be the partial-analysis one, not merely an error: an assertion
	// against `interface{ Error() string }` accepts every error and pins nothing.
	var unsupported *lineage.UnsupportedStatementError
	require.ErrorAs(t, err, &unsupported)
	require.Contains(t, err.Error(), "table function")
}

// A statement that carries no column lineage is not a gap: saying "not modelled" about
// `OPTIMIZE TABLE` would make every such statement look like a coverage hole.
func TestStatementWithoutLineageIsSilent(t *testing.T) {
	t.Parallel()

	relations, err := Analyze(context.Background(), "OPTIMIZE TABLE orders FINAL", nil)
	require.NoError(t, err)
	require.Empty(t, relations)
}

// Case is significant: a column the statement spells one way is not the column the
// registry knows under another spelling, so the analyzer records the statement's own.
func TestIdentifiersAreCaseSensitive(t *testing.T) {
	t.Parallel()

	cat := fakeCatalog{"orders": {"ID"}}
	require.Equal(t, []string{"orders.id -> __result__.id []"},
		edgeSet(t, "SELECT id FROM orders", cat))
}

// A refreshable materialized view is how ClickHouse writes the feature from 24.x on, and
// the pinned grammar refuses it. The recovery blanks the refresh clause and the
// access-control tail the server appends, so the body is read as an ordinary view over its
// own storage.
func TestRefreshableMaterializedViewIsRecovered(t *testing.T) {
	t.Parallel()

	t.Run("the statement as written", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"rv.src.id -> rv.mv.id []",
			"rv.src.amt -> rv.mv.amt []",
		}, edgeSet(t, "CREATE MATERIALIZED VIEW rv.mv REFRESH EVERY 1 MINUTE AS SELECT id, amt FROM rv.src", nil))
	})

	t.Run("the definition the server stores", func(t *testing.T) {
		t.Parallel()
		sql := "CREATE MATERIALIZED VIEW rv.mv REFRESH EVERY 1 MINUTE (`id` UInt64, `amt` Int64) " +
			"ENGINE = MergeTree ORDER BY tuple() SETTINGS index_granularity = 8192 " +
			"DEFINER = default SQL SECURITY DEFINER AS SELECT id, amt FROM rv.src"
		require.Equal(t, []string{
			"rv.src.id -> rv.mv.id []",
			"rv.src.amt -> rv.mv.amt []",
		}, edgeSet(t, sql, nil))
	})

	t.Run("a refresh trigger that names relations is reported", func(t *testing.T) {
		t.Parallel()
		// DEPENDS ON names the tables whose inserts trigger the refresh. The clause has to go
		// for the statement to parse, so the detail is a gap rather than a silent drop.
		sql := "CREATE MATERIALIZED VIEW rv.mv REFRESH EVERY 1 MINUTE DEPENDS ON rv.src AS SELECT id FROM rv.src"
		ctx := catalog.WithAnalysisContext(context.Background(), catalog.AnalysisContext{InstanceID: "ins1", Database: "rv"})
		relations, err := Analyze(ctx, sql, nil)
		require.Error(t, err)
		require.Contains(t, err.Error(), "refresh trigger")
		require.Len(t, relations, 1)
	})
}

// A recovery rule applies only to the statement shape it was written for, and it blanks a
// clause it recognized rather than the first token that happened to be spelled like one.
//
// The access-control tail is `DEFINER = user` and `SQL SECURITY …`, both before the body's
// `AS`. Searching for a bare `SQL` found a column named `sql` instead: the server accepts
// `CREATE MATERIALIZED VIEW mv … AS SELECT sql AS s …` and stores the body unchanged
// (measured on 26.3.77.6 through system.tables.create_table_query), but the rewrite blanked
// `sql AS`, omni read the bare `AS` as an identifier, and the analysis answered
// `t_sql.AS -> mv.s` with no diagnostic.
func TestRecoveryRulesMatchTheirStatementShape(t *testing.T) {
	t.Parallel()

	t.Run("a refreshable view whose body selects a column named sql", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"acc.t_sql.sql -> acc.mv.s []",
			"acc.t_sql.definer -> acc.mv.d []",
		}, edgeSet(t, "CREATE MATERIALIZED VIEW acc.mv REFRESH EVERY 10 MINUTE AS SELECT sql AS s, definer AS d FROM acc.t_sql", nil))
	})

	t.Run("a body that opens with WITH", func(t *testing.T) {
		t.Parallel()
		// The select list names the introduced column `sql`, aliased from the CTE's `id`.
		require.Equal(t, []string{"acc.t_sql.id -> acc.mv.s []"},
			edgeSet(t, "CREATE MATERIALIZED VIEW acc.mv REFRESH EVERY 10 MINUTE AS WITH c AS (SELECT id AS sql FROM acc.t_sql) SELECT sql AS s FROM c", nil))
	})

	t.Run("a header column named sql is not the access-control clause", func(t *testing.T) {
		t.Parallel()
		// The server creates this view: `ORDER BY sql` names the body's output column, and
		// the access-control tail follows it.
		sql := "CREATE MATERIALIZED VIEW acc.mv (`sql` String) ENGINE = MergeTree ORDER BY sql " +
			"SETTINGS index_granularity = 8192 DEFINER = default SQL SECURITY DEFINER AS SELECT sql FROM acc.t_sql"
		require.Equal(t, []string{"acc.t_sql.sql -> acc.mv.sql []"}, edgeSet(t, sql, nil))
	})

	t.Run("a statement that is not a view keeps its sql column", func(t *testing.T) {
		t.Parallel()
		// The leading-WITH INSERT recovery is the one that applies here; blanking the
		// select list's `sql` left no edge at all. The write states no column list, so
		// the registry supplies the target column.
		require.Equal(t, []string{"acc.t_sql.sql -> acc.dst.s []"},
			edgeSet(t, "WITH c AS (SELECT sql FROM acc.t_sql) INSERT INTO acc.dst SELECT sql AS s FROM c",
				fakeCatalog{"acc.dst": {"s"}}))
	})

	t.Run("an access-control clause stands without the other", func(t *testing.T) {
		t.Parallel()
		// The server stores `SQL SECURITY INVOKER` alone for a view created that way, and
		// rewrites a bare `DEFINER` to carry both. The rule matches each by its own spelling,
		// so neither shape is left unreadable.
		require.Equal(t, []string{"acc.t_sql.id -> acc.v.id []"},
			edgeSet(t, "CREATE VIEW acc.v SQL SECURITY INVOKER AS SELECT id FROM acc.t_sql", nil))
		require.Equal(t, []string{"acc.t_sql.id -> acc.v.id []"},
			edgeSet(t, "CREATE VIEW acc.v DEFINER = default AS SELECT id FROM acc.t_sql", nil))
	})
}

// A materialized view with neither a TO target nor an ENGINE is accepted by the server and
// stores its own rows, which is the same answer a view has — so the keyword is blanked
// rather than a clause invented.
func TestBareMaterializedViewIsRecovered(t *testing.T) {
	t.Parallel()

	require.Equal(t, []string{
		"rv.src.id -> rv.mv_bare.id []",
		"rv.src.amt -> rv.mv_bare.amt []",
	}, edgeSet(t, "CREATE MATERIALIZED VIEW rv.mv_bare AS SELECT id, amt FROM rv.src", nil))
}

// A parameterized view called behind a database qualifier is a relation. The qualifier is
// blanked for the statement to parse, so it is only trusted when it named the database the
// analysis is already in.
func TestParameterizedViewBehindAQualifier(t *testing.T) {
	t.Parallel()

	// The helper analyzes inside `acc`, so the qualifier has to name `acc` for the recovery
	// to be trusted. The server takes a parameterized view's arguments by name only —
	// measured on 26.3.77.6, `acc.pv(threshold = 5)` is accepted and the positional
	// `acc.pv(5)` answers UNKNOWN_QUERY_PARAMETER — so the case pins the named form.
	require.Equal(t, []string{"pv.id -> __result__.id []"},
		edgeSet(t, "SELECT id FROM acc.pv(threshold = 5)", nil))

	t.Run("the parameter binds rather than reads a column", func(t *testing.T) {
		t.Parallel()
		// `threshold` names the view's parameter, not a column of the relation: reading
		// the whole binding recorded `pv.threshold -> __result__.__rows__`.
		require.Equal(t, []string{"pv.* -> __result__.* []"},
			edgeSet(t, "SELECT * FROM acc.pv(threshold = 5)", nil))
	})

	t.Run("a qualifier naming another database is reported", func(t *testing.T) {
		t.Parallel()
		ctx := catalog.WithAnalysisContext(context.Background(), catalog.AnalysisContext{InstanceID: "ins1", Database: "acc"})
		_, err := Analyze(ctx, "SELECT id FROM other.pv(threshold = 5)", nil)
		require.Error(t, err)
		require.Contains(t, err.Error(), "other")
	})
}

// A recovery must not turn a statement nobody can read into a partial answer: the original
// failure stands when no rewrite applies.
func TestRecoveryLeavesAnUnreadableStatementFailing(t *testing.T) {
	t.Parallel()

	ctx := catalog.WithAnalysisContext(context.Background(), catalog.AnalysisContext{InstanceID: "ins1", Database: "rv"})
	_, err := Analyze(ctx, "SELECT FROM WHERE", nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "syntax error")
}

// A live view is refused by the analyzer because the server refuses it too: ClickHouse 26.3
// dropped the object kind, so the refusal is faithful rather than a coverage gap.
func TestLiveViewIsRefusedLikeTheServer(t *testing.T) {
	t.Parallel()

	ctx := catalog.WithAnalysisContext(context.Background(), catalog.AnalysisContext{InstanceID: "ins1", Database: "rv"})
	_, err := Analyze(ctx, "CREATE LIVE VIEW rv.lv AS SELECT id FROM rv.src", nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "syntax error")
}

// A CTE list in front of a write is refused by the grammar, and the write is the whole
// point of the statement: the recovery blanks the INSERT head and reads the rest as the
// query it already is, carrying the target on the analyzer.
func TestLeadingWithBeforeInsertIsRecovered(t *testing.T) {
	t.Parallel()

	t.Run("the target comes from the blanked head", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"rv.src.id -> rv.dst.oid []",
			"rv.src.amt -> rv.dst.amount []",
		}, edgeSet(t, "WITH c AS (SELECT id, amt FROM rv.src) INSERT INTO rv.dst (oid, amount) SELECT id, amt FROM c", nil))
	})

	t.Run("the CTE's predicate still reaches the written rows", func(t *testing.T) {
		t.Parallel()
		// The write states no column list, so its target columns come from the registry;
		// supplying it keeps this case pinning the recovered head alone.
		cat := fakeCatalog{"rv.dst": {"id", "amt"}}
		require.Equal(t, []string{
			"rv.src.id -> rv.dst.id []",
			"rv.src.amt -> rv.dst.amt []",
			"rv.src.amt -> rv.dst.__rows__ [FILTER]",
		}, edgeSet(t, "WITH c AS (SELECT id, amt FROM rv.src WHERE amt > 0) INSERT INTO rv.dst SELECT id, amt FROM c", cat))
	})

	t.Run("a plain insert is untouched", func(t *testing.T) {
		t.Parallel()
		cat := fakeCatalog{"rv.dst": {"id", "amt"}}
		require.Equal(t, []string{
			"rv.src.id -> rv.dst.id []",
			"rv.src.amt -> rv.dst.amt []",
		}, edgeSet(t, "INSERT INTO rv.dst SELECT id, amt FROM rv.src", cat))
	})
}
