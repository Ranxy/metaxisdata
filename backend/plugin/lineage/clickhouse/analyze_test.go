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

// generatedCatalog answers a relation's column metadata including the generation flag
// the registry stores for a MATERIALIZED or ALIAS column, so a wildcard can be checked
// against ClickHouse's rule that `*` omits them.
type generatedCatalog map[string][]catalog.ColumnMeta

func (g generatedCatalog) GetTable(_ context.Context, id model.ObjectIdentifier) (*catalog.TableMeta, error) {
	columns, ok := g[id.FullName()]
	if !ok {
		return nil, nil
	}
	return &catalog.TableMeta{ID: id, Columns: columns}, nil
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

// edgeSet renders one statement's edges as "source -> target [operations] is_temp=…",
// which is the shape a reader can check against the SQL rather than against the AST.
//
// The temporary flag is part of every line. A consumer reads it to tell a stored target
// from the statement's own result, so a statement that writes a table has to pin it just
// as firmly as a bare SELECT does; comparing it only in the SELECT cases left every
// view, materialized view, INSERT and mutation free to flip it.
func edgeSet(t *testing.T, sql string, cat catalog.Provide) []string {
	t.Helper()
	return edgeStrings(analyzeRelations(t, sql, cat))
}

// edgeStrings renders already-analyzed edges, so a case that also expects a gap can
// assert the edges without the helper refusing the error.
func edgeStrings(relations []model.ColumnRelation) []string {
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
			want: []string{"orders.id -> __result__.id [] is_temp=true"},
		},
		{
			name: "a computed column is a projection",
			sql:  "SELECT id + 1 AS next FROM orders",
			want: []string{"orders.id -> __result__.next [OPERATOR] is_temp=true"},
		},
		{
			name: "a join reads both sides and its condition decides rows",
			sql:  "SELECT o.id, u.name FROM orders o JOIN users u ON o.uid = u.id",
			want: []string{
				"orders.id -> __result__.id [] is_temp=true",
				"users.name -> __result__.name [] is_temp=true",
				"orders.uid -> __result__.__rows__ [JOIN] is_temp=true",
				"users.id -> __result__.__rows__ [JOIN] is_temp=true",
			},
		},
		{
			name: "PREWHERE is a filter too",
			sql:  "SELECT id FROM orders PREWHERE amt > 1",
			want: []string{
				"orders.id -> __result__.id [] is_temp=true",
				"orders.amt -> __result__.__rows__ [FILTER] is_temp=true",
			},
		},
		{
			name: "a table-wide aggregate depends on the relation",
			sql:  "SELECT count() AS n FROM orders",
			want: []string{"orders.* -> __result__.n [AGGREGATE] is_temp=true"},
		},
		{
			name: "a named window's keys shape its frame",
			sql:  "SELECT row_number() OVER (PARTITION BY uid) AS rn FROM orders",
			want: []string{"orders.uid -> __result__.rn [WINDOW] is_temp=true"},
		},
		{
			name: "QUALIFY filters after the window",
			sql:  "SELECT id FROM orders QUALIFY row_number() OVER (PARTITION BY uid) = 1",
			want: []string{
				"orders.id -> __result__.id [] is_temp=true",
				"orders.uid -> __result__.__rows__ [FILTER] is_temp=true",
			},
		},
		{
			name: "both union arms are labelled",
			sql:  "SELECT id FROM orders UNION ALL SELECT id FROM paid",
			want: []string{
				"orders.id -> __result__.id [UNION] is_temp=true",
				"paid.id -> __result__.id [UNION] is_temp=true",
			},
		},
		{
			// An arm's source columns are resolved before the operation merges them, so an
			// expression subquery in the first arm keeps its own source and transformation.
			name: "an expression subquery in the first union arm",
			sql:  "SELECT (SELECT max(amt) FROM paid) AS m UNION ALL SELECT id FROM orders",
			want: []string{
				"paid.amt -> __result__.m [UNION,AGGREGATE,PROJECT] is_temp=true",
				"orders.id -> __result__.m [UNION] is_temp=true",
			},
		},
		{
			// The same for an arm beyond the first, which has a relation namespace of its own.
			name: "an expression subquery in a later union arm",
			sql:  "SELECT id FROM orders UNION ALL SELECT (SELECT max(amt) FROM paid) AS m",
			want: []string{
				"orders.id -> __result__.id [UNION] is_temp=true",
				"paid.amt -> __result__.id [UNION,AGGREGATE,PROJECT] is_temp=true",
			},
		},
		{
			name: "a joined column in a union arm keeps its source",
			sql:  "SELECT tag FROM orders ARRAY JOIN tags AS tag UNION ALL SELECT id FROM paid",
			want: []string{
				"orders.tags -> __result__.tag [UNION,FUNCTION] is_temp=true",
				"paid.id -> __result__.tag [UNION] is_temp=true",
				"orders.tags -> __result__.__rows__ [FUNCTION] is_temp=true",
			},
		},
		{
			name: "a CTE is traced through to its source",
			sql:  "WITH p AS (SELECT id, amt FROM orders WHERE amt > 0) SELECT id FROM p",
			want: []string{
				"orders.id -> __result__.id [] is_temp=true",
				"orders.amt -> __result__.__rows__ [FILTER] is_temp=true",
			},
		},
		{
			name: "a scalar subquery contributes its own source",
			sql:  "SELECT (SELECT max(amt) FROM paid) AS top FROM orders",
			want: []string{"paid.amt -> __result__.top [AGGREGATE,PROJECT] is_temp=true"},
		},
		{
			name: "a scalar WITH alias is an expression, not a column",
			sql:  "WITH 1 AS one SELECT id FROM orders WHERE uid = one",
			want: []string{
				"orders.id -> __result__.id [] is_temp=true",
				"orders.uid -> __result__.__rows__ [FILTER] is_temp=true",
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

// groupKeysOfAggregate returns the GROUP BY keys the aggregate output column `column`
// carries. The keys are checked through the edge a consumer reads, not through the AST
// helper, so a change that stops attaching them fails here.
func groupKeysOfAggregate(t *testing.T, sql, column string) []string {
	t.Helper()
	for _, relation := range analyzeRelations(t, sql, nil) {
		if relation.Target.Name != column {
			continue
		}
		for _, transformation := range relation.Transformation {
			if transformation.Operation == model.OperationAggregate {
				return transformation.GroupKeys
			}
		}
	}
	t.Fatalf("no aggregate relation for %q in %q", column, sql)
	return nil
}

// A GROUP BY key names the column or expression the query groups by, not the syntax
// that expands the groupings. `GROUPING SETS ((a, b), (a), ())` groups by a and b — the
// empty set names none — and a key that repeats across sets is recorded once, as Hive
// records its grouping keys. CUBE/ROLLUP and WITH CUBE/WITH ROLLUP already name their
// keys directly, and must keep doing so.
func TestGroupKeysNameTheGroupedColumns(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sql  string
		want []string
	}{
		{
			name: "grouping sets flatten, dedupe and drop the empty set",
			// The shape the server stores for a grouped view: omni keeps each set as a
			// parenthesized key or a tuple, and the empty set as an empty tuple.
			sql:  "SELECT region, customer_segment, sum(v) AS total FROM acc.orders GROUP BY GROUPING SETS ((region, customer_segment), (region), ())",
			want: []string{"region", "customer_segment"},
		},
		{
			name: "a key repeated across grouping sets is recorded once",
			sql:  "SELECT a, b, sum(v) AS total FROM acc.orders GROUP BY GROUPING SETS ((a), (a, b))",
			want: []string{"a", "b"},
		},
		{
			name: "a grouping set key that is an expression keeps its text",
			sql:  "SELECT toDate(ts) AS day, a, sum(v) AS total FROM acc.orders GROUP BY GROUPING SETS ((toDate(ts)), (a))",
			want: []string{"toDate(ts)", "a"},
		},
		{
			name: "a single expression key still reads as its expression",
			sql:  "SELECT toDate(ts) AS day, sum(v) AS total FROM acc.orders GROUP BY toDate(ts)",
			want: []string{"toDate(ts)"},
		},
		{
			name: "CUBE names its keys",
			sql:  "SELECT a, b, sum(v) AS total FROM acc.orders GROUP BY CUBE(a, b)",
			want: []string{"a", "b"},
		},
		{
			name: "ROLLUP names its keys",
			sql:  "SELECT a, b, sum(v) AS total FROM acc.orders GROUP BY ROLLUP(a, b)",
			want: []string{"a", "b"},
		},
		{
			name: "WITH ROLLUP keeps its keys",
			sql:  "SELECT a, b, sum(v) AS total FROM acc.orders GROUP BY a, b WITH ROLLUP",
			want: []string{"a", "b"},
		},
		{
			name: "WITH CUBE keeps its keys",
			sql:  "SELECT a, b, sum(v) AS total FROM acc.orders GROUP BY a, b WITH CUBE",
			want: []string{"a", "b"},
		},
		{
			name: "a plain grouped query keeps its keys",
			sql:  "SELECT a, sum(v) AS total FROM acc.orders GROUP BY a",
			want: []string{"a"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, groupKeysOfAggregate(t, tc.sql, "total"))
		})
	}
}

// A set operation merges its arms after each arm resolves its own sources, and the
// qualifier a source carries has to survive the merge. A source read through a
// query-local relation — a derived table, a CTE, an expression subquery, an ARRAY JOIN's
// introduced column — lost its database on the way out, so `db.orders` was recorded as
// `orders` and bound in the registry to whichever database happened to hold that name.
func TestDatabaseQualifiersSurviveSetOperations(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sql  string
		want []string
	}{
		{
			name: "a derived table in the first arm",
			sql:  "SELECT id FROM (SELECT id FROM db.orders) d UNION ALL SELECT id FROM db2.orders",
			want: []string{
				"db.orders.id -> __result__.id [UNION] is_temp=true",
				"db2.orders.id -> __result__.id [UNION] is_temp=true",
			},
		},
		{
			name: "a CTE in the first arm",
			sql:  "WITH p AS (SELECT id, amt FROM db.orders) SELECT id FROM p UNION ALL SELECT id FROM db2.orders",
			want: []string{
				"db.orders.id -> __result__.id [UNION] is_temp=true",
				"db2.orders.id -> __result__.id [UNION] is_temp=true",
			},
		},
		{
			name: "an ARRAY JOIN's introduced column",
			sql:  "SELECT tag FROM acc.orders ARRAY JOIN tags AS tag UNION ALL SELECT id FROM acc.paid",
			want: []string{
				"acc.orders.tags -> __result__.tag [UNION,FUNCTION] is_temp=true",
				"acc.paid.id -> __result__.tag [UNION] is_temp=true",
				"acc.orders.tags -> __result__.__rows__ [FUNCTION] is_temp=true",
			},
		},
		{
			name: "an expression subquery",
			sql:  "SELECT (SELECT max(amt) FROM db.orders) AS m UNION ALL SELECT id FROM db2.orders",
			want: []string{
				"db.orders.amt -> __result__.m [UNION,AGGREGATE,PROJECT] is_temp=true",
				"db2.orders.id -> __result__.m [UNION] is_temp=true",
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
			"acc.orders.* -> __result__.id [] is_temp=true",
			"acc.orders.* -> __result__.tags [] is_temp=true",
			"acc.orders.id -> __result__.__rows__ [FILTER] is_temp=true",
			"acc.paid.id -> __result__.__rows__ [FILTER] is_temp=true",
		}, edgeSet(t, "SELECT * FROM acc.orders WHERE id IN (SELECT id FROM acc.paid)", expressionSubqueryCatalog))
	})

	t.Run("a table-wide aggregate depends on the FROM relations only", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"acc.orders.* -> __result__.n [AGGREGATE] is_temp=true",
			"acc.orders.id -> __result__.__rows__ [FILTER] is_temp=true",
			"acc.paid.id -> __result__.__rows__ [FILTER] is_temp=true",
		}, edgeSet(t, "SELECT count() AS n FROM acc.orders WHERE id IN (SELECT id FROM acc.paid)", expressionSubqueryCatalog))
	})

	t.Run("a scalar subquery beside a star contributes its own output", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"acc.paid.amt -> __result__.m [AGGREGATE,PROJECT] is_temp=true",
			"acc.orders.* -> __result__.id [] is_temp=true",
			"acc.orders.* -> __result__.tags [] is_temp=true",
		}, edgeSet(t, "SELECT (SELECT max(amt) FROM acc.paid) AS m, * FROM acc.orders", expressionSubqueryCatalog))
	})

	t.Run("an unqualified name does not bind to the subquery's relation", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"acc.orders.id -> __result__.id [] is_temp=true",
			"acc.orders.id -> __result__.__rows__ [FILTER] is_temp=true",
			"acc.paid.id -> __result__.__rows__ [FILTER] is_temp=true",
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
		require.Equal(t, []string{"acc.orders.tags -> __result__.mapped [FUNCTION] is_temp=true"},
			edgeSet(t, "SELECT arrayMap(x -> x + 1, tags) AS mapped FROM acc.orders", cat))
	})

	t.Run("arrayFilter", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{"acc.orders.tags -> __result__.kept [FUNCTION] is_temp=true"},
			edgeSet(t, "SELECT arrayFilter(x -> x > 1, tags) AS kept FROM acc.orders", cat))
	})

	t.Run("a nested lambda keeps the outer parameters bound", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{"acc.orders.tags -> __result__.mapped [FUNCTION] is_temp=true"},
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
		require.Equal(t, []string{"orders.id -> __result__.id [] is_temp=true"},
			edgeSet(t, "SELECT o.id FROM orders o", nil))
	})

	t.Run("a database and a table qualify the column", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{"db.orders.id -> __result__.id [] is_temp=true"},
			edgeSet(t, "SELECT db.orders.id FROM db.orders", nil))
	})

	t.Run("an unqualified path is a tuple member", func(t *testing.T) {
		t.Parallel()
		// `t` is a column of a tuple type, not a relation, so `t.a.b` reads column t.
		require.Equal(t, []string{"orders.t -> __result__.t.a.b [] is_temp=true"},
			edgeSet(t, "SELECT t.a.b FROM orders", nil))
	})

	t.Run("a qualified member of a tuple column reads the column", func(t *testing.T) {
		t.Parallel()
		// `o.tup.1` selects a member of the tuple column `tup` of relation `o`. The
		// segment before the member names no relation, and reading the first one as the
		// column named the relation itself: `acc.txy.o -> __result__.t1`.
		require.Equal(t, []string{"acc.txy.tup -> __result__.t1 [] is_temp=true"},
			edgeSet(t, "SELECT o.tup.1 AS t1 FROM acc.txy o", nil))
		require.Equal(t, []string{"acc.txy.tup -> __result__.tup.b [] is_temp=true"},
			edgeSet(t, "SELECT o.tup.b FROM acc.txy o", nil))
	})

	t.Run("a database-qualified member of a tuple column", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{"acc.txy.tup -> __result__.t1 [] is_temp=true"},
			edgeSet(t, "SELECT acc.txy.tup.1 AS t1 FROM acc.txy", nil))
	})

	t.Run("an unaliased tuple member keeps the name the engine reports", func(t *testing.T) {
		t.Parallel()
		// Measured on 26.3.77.6 through system.tables.create_table_query: `tup.a` is
		// stored as the column `tup.a`, `o.tup.a` as `tup.a` and `tup.1` as the
		// `tupleElement(tup, 1)` call the engine folds it into. Naming the item after its
		// last segment put a column in the graph that the view does not have.
		require.Equal(t, []string{"acc.txy.tup -> __result__.tup.a [] is_temp=true"},
			edgeSet(t, "SELECT tup.a FROM acc.txy", nil))
		require.Equal(t, []string{"acc.txy.tup -> __result__.tupleElement(tup, 1) [] is_temp=true"},
			edgeSet(t, "SELECT tup.1 FROM acc.txy", nil))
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
				"acc.txy.x -> __result__.pick [PROJECT] is_temp=true",
				"acc.txy.y -> __result__.pick [PROJECT] is_temp=true",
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
			"acc.orders.tags -> __result__.tag [FUNCTION] is_temp=true",
			"acc.orders.tags -> __result__.__rows__ [FUNCTION] is_temp=true",
		}, edgeSet(t, "SELECT tag FROM acc.orders ARRAY JOIN tags AS tag", tagCatalog))
	})

	t.Run("without an alias the array's own name is introduced", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"acc.orders.tags -> __result__.tags [FUNCTION] is_temp=true",
			"acc.orders.tags -> __result__.__rows__ [FUNCTION] is_temp=true",
		}, edgeSet(t, "SELECT tags FROM acc.orders ARRAY JOIN tags", tagCatalog))
	})

	t.Run("every entry of a multi-column join contributes its own source", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"acc.orders.a -> __result__.x [FUNCTION] is_temp=true",
			"acc.orders.b -> __result__.y [FUNCTION] is_temp=true",
			"acc.orders.a -> __result__.__rows__ [FUNCTION] is_temp=true",
			"acc.orders.b -> __result__.__rows__ [FUNCTION] is_temp=true",
		}, edgeSet(t, "SELECT x, y FROM acc.orders ARRAY JOIN a AS x, b AS y",
			fakeCatalog{"acc.orders": {"id", "a", "b", "x"}}))
	})

	t.Run("a qualified reference still reads the stored column", func(t *testing.T) {
		t.Parallel()
		// Measured on 26.3.77.6: `SELECT t.tag FROM t ARRAY JOIN t.tags AS tag` answers the
		// stored column, so the shadow covers unqualified references only.
		require.Equal(t, []string{
			"acc.orders.tag -> __result__.tag [] is_temp=true",
			"acc.orders.tags -> __result__.__rows__ [FUNCTION] is_temp=true",
		}, edgeSet(t, "SELECT t.tag FROM acc.orders t ARRAY JOIN t.tags AS tag", tagCatalog))
	})

	t.Run("a view's body maps the joined column onto the view", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"acc.orders.tags -> acc.v.tag [FUNCTION] is_temp=false",
			"acc.orders.tags -> acc.v.__rows__ [FUNCTION] is_temp=false",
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
			"acc.orders.id -> acc.paid.id [] is_temp=false",
			"acc.orders.amt -> acc.paid.amt [] is_temp=false",
		}, edgeSet(t, sql, nil))
	})

	t.Run("TO without a database uses the view's own", func(t *testing.T) {
		t.Parallel()
		sql := "CREATE MATERIALIZED VIEW acc.mv TO paid AS SELECT id FROM acc.orders"
		require.Equal(t, []string{"acc.orders.id -> acc.paid.id [] is_temp=false"}, edgeSet(t, sql, nil))
	})

	t.Run("without TO the view's own storage receives them", func(t *testing.T) {
		t.Parallel()
		sql := "CREATE MATERIALIZED VIEW acc.mv ENGINE = MergeTree ORDER BY id AS SELECT id FROM acc.orders"
		require.Equal(t, []string{"acc.orders.id -> acc.mv.id [] is_temp=false"}, edgeSet(t, sql, nil))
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
			"acc.orders.x -> acc.v.x [] is_temp=false",
			"acc.orders.y -> acc.v.y [] is_temp=false",
			"acc.orders.z -> acc.v.z [] is_temp=false",
		}, edgeSet(t, sql, nil))
	})

	t.Run("a typed list the body does not name is positional", func(t *testing.T) {
		t.Parallel()
		// The server creates this view and lists `a`, `b` in DESCRIBE, so those are the
		// columns the registry holds; the body supplies their values in its own order.
		// Measured on 26.3.77.6: `CREATE VIEW v (`a` UInt64) AS SELECT x` exposes `a`
		// alone, and the list the engine generates for an unaliased expression is named
		// the way the engine reports it, which the body's text does not spell.
		sql := "CREATE VIEW acc.v (`a` UInt64, `b` Nullable(Decimal(10, 2))) AS SELECT id, amt FROM acc.orders"
		require.Equal(t, []string{
			"acc.orders.id -> acc.v.a [] is_temp=false",
			"acc.orders.amt -> acc.v.b [] is_temp=false",
		}, edgeSet(t, sql, nil))
	})

	t.Run("the typed list the server generates is read by position", func(t *testing.T) {
		t.Parallel()
		// The verbatim create_table_query of a view whose items are unaliased
		// expressions: the declared names are the engine's own, and the body's text names
		// the same columns differently, so only the positions agree.
		sql := "CREATE VIEW rv.v_expr (`plus(id, 1)` UInt64, `tup.a` UInt8) AS SELECT id + 1, tup.a FROM rv.t2"
		require.Equal(t, []string{
			"rv.t2.id -> rv.v_expr.plus(id, 1) [OPERATOR] is_temp=false",
			"rv.t2.tup -> rv.v_expr.tup.a [] is_temp=false",
		}, edgeSet(t, sql, nil))
	})

	t.Run("an untyped list renames the body's columns", func(t *testing.T) {
		t.Parallel()
		// The pinned grammar reads a column list only with a type per entry, so the
		// recovery blanks it and the engine's positional rename is applied.
		sql := "CREATE VIEW acc.v (`p`, `q`, `r`) AS SELECT x, y, z FROM acc.orders"
		require.Equal(t, []string{
			"acc.orders.x -> acc.v.p [] is_temp=false",
			"acc.orders.y -> acc.v.q [] is_temp=false",
			"acc.orders.z -> acc.v.r [] is_temp=false",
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
		}, edgeSet(t, "SELECT id FROM acc.orders WHERE amt > 0", nil))
	})

	t.Run("a view's filter reaches the stored view", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"acc.orders.id -> acc.v.id [] is_temp=false",
			"acc.orders.amt -> acc.v.__rows__ [FILTER] is_temp=false",
		}, edgeSet(t, "CREATE VIEW acc.v AS SELECT id FROM acc.orders WHERE amt > 0", nil))
	})

	t.Run("a materialized view's filter reaches the table it feeds", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"acc.orders.id -> acc.paid.id [] is_temp=false",
			"acc.orders.amt -> acc.paid.__rows__ [FILTER] is_temp=false",
		}, edgeSet(t, "CREATE MATERIALIZED VIEW acc.mv TO acc.paid AS SELECT id FROM acc.orders WHERE amt > 0", nil))
	})

	t.Run("an insert's filter reaches the written table", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"acc.orders.id -> acc.paid.id [] is_temp=false",
			"acc.orders.amt -> acc.paid.__rows__ [FILTER] is_temp=false",
		}, edgeSet(t, "INSERT INTO acc.paid (id) SELECT id FROM acc.orders WHERE amt > 0", nil))
	})
}

// A write's target columns come from the statement's list, or from the target's own
// columns when it declares none.
func TestWriteTargets(t *testing.T) {
	t.Parallel()

	t.Run("INSERT with a column list", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"orders.id -> paid.oid [] is_temp=false",
			"orders.amt -> paid.amount [] is_temp=false",
		}, edgeSet(t, "INSERT INTO paid (oid, amount) SELECT id, amt FROM orders", nil))
	})

	t.Run("INSERT without one reads the target's columns from the registry", func(t *testing.T) {
		t.Parallel()
		cat := fakeCatalog{"paid": {"oid", "amount"}}
		require.Equal(t, []string{
			"orders.id -> paid.oid [] is_temp=false",
			"orders.amt -> paid.amount [] is_temp=false",
		}, edgeSet(t, "INSERT INTO paid SELECT id, amt FROM orders", cat))
	})

	t.Run("a values insert records no source column", func(t *testing.T) {
		t.Parallel()
		require.Empty(t, edgeSet(t, "INSERT INTO paid (oid) VALUES (1)", nil))
	})

	t.Run("CREATE TABLE AS SELECT fills the created table", func(t *testing.T) {
		t.Parallel()
		sql := "CREATE TABLE acc.copy ENGINE = MergeTree ORDER BY tuple() AS SELECT id FROM acc.orders"
		require.Equal(t, []string{"acc.orders.id -> acc.copy.id [] is_temp=false"}, edgeSet(t, sql, nil))
	})
}

// A deletion writes no column of its target, so its predicate reaches the model's
// deletion field rather than an empty target column.
func TestDeletionsRecordTheDeletionField(t *testing.T) {
	t.Parallel()

	want := []string{"orders.amt -> orders.__deletion__ [DELETE] is_temp=false"}
	require.Equal(t, want, edgeSet(t, "DELETE FROM orders WHERE amt < 0", nil))
	require.Equal(t, want, edgeSet(t, "ALTER TABLE orders DELETE WHERE amt < 0", nil))
}

// An update's assignments are modelled; its predicate is not, because the model has no
// column an unwritten row-set influence could reach.
func TestUpdateRecordsAssignments(t *testing.T) {
	t.Parallel()

	sql := "ALTER TABLE orders UPDATE total = amt * 2 WHERE id > 0"
	require.Equal(t, []string{"orders.amt -> orders.total [OPERATOR] is_temp=false"}, edgeSet(t, sql, nil))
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
			edgeStrings(relations))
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
		require.Equal(t, []string{"acc.a.x -> acc.a.__deletion__ [DELETE] is_temp=false"},
			edgeSet(t, "ALTER TABLE acc.a DELETE WHERE x < 0", nil))
		require.Equal(t, []string{"acc.a.x -> acc.a.y [OPERATOR] is_temp=false"},
			edgeSet(t, "ALTER TABLE acc.a UPDATE y = x + 1 WHERE id > 0", nil))
	})

	// A dotted path is either a member of one of the target's tuple columns or a
	// qualified reference, and the registry is what tells them apart. Reading the path
	// without a scope collapsed it to its first segment and recorded that as a column of
	// the target, so the reference was neither modelled nor reported.
	t.Run("a reference the target has no column for is reported", func(t *testing.T) {
		t.Parallel()
		ctx := catalog.WithAnalysisContext(context.Background(), catalog.AnalysisContext{InstanceID: "ins1", Database: "acc"})
		relations, err := Analyze(ctx, "ALTER TABLE acc.a DELETE WHERE b.x = 1",
			fakeCatalog{"acc.a": {"x", "y", "id"}})
		require.Error(t, err)
		require.Contains(t, err.Error(), "another relation")
		require.Empty(t, relations, "a mutation must not invent a column of the target")
	})

	t.Run("a member of one of the target's tuple columns is not another relation", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{"acc.a.tup -> acc.a.y [PROJECT] is_temp=false"},
			edgeSet(t, "ALTER TABLE acc.a UPDATE y = tup.a WHERE x > 0",
				fakeCatalog{"acc.a": {"x", "y", "id", "tup"}}))
	})

	t.Run("a reference qualified with the target itself is the target's column", func(t *testing.T) {
		t.Parallel()
		// Resolving the expression against the target's row is what lets this be read at
		// all; without a scope the first segment `a` was taken for a column of `acc.a`.
		require.Equal(t, []string{"acc.a.x -> acc.a.__deletion__ [DELETE] is_temp=false"},
			edgeSet(t, "ALTER TABLE acc.a DELETE WHERE a.x = 1", fakeCatalog{"acc.a": {"x", "y", "id"}}))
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
	}, edgeStrings(relations))

	t.Run("a declared column list needs no registry lookup", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{"acc.orders.id -> acc.missing.oid [] is_temp=false"},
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
	require.Equal(t, []string{"orders.id -> __result__.id [] is_temp=true"},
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
			"rv.src.id -> rv.mv.id [] is_temp=false",
			"rv.src.amt -> rv.mv.amt [] is_temp=false",
		}, edgeSet(t, "CREATE MATERIALIZED VIEW rv.mv REFRESH EVERY 1 MINUTE AS SELECT id, amt FROM rv.src", nil))
	})

	t.Run("the definition the server stores", func(t *testing.T) {
		t.Parallel()
		sql := "CREATE MATERIALIZED VIEW rv.mv REFRESH EVERY 1 MINUTE (`id` UInt64, `amt` Int64) " +
			"ENGINE = MergeTree ORDER BY tuple() SETTINGS index_granularity = 8192 " +
			"DEFINER = default SQL SECURITY DEFINER AS SELECT id, amt FROM rv.src"
		require.Equal(t, []string{
			"rv.src.id -> rv.mv.id [] is_temp=false",
			"rv.src.amt -> rv.mv.amt [] is_temp=false",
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

// A stored view or materialized view carries COMMENT before the body's AS, which the
// pinned grammar refuses: it reads COMMENT only after the body. The clause names no
// column, so the recovery blanks it like the refresh and access-control clauses. The
// shapes are the ones ClickHouse 26.3.77.6 stores in system.tables.create_table_query.
func TestStoredViewCommentIsRecovered(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sql  string
		want []string
	}{
		{
			name: "a view with a comment",
			sql:  "CREATE VIEW acc.v_comment (`id` UInt32, `v` Decimal(10, 2)) COMMENT 'view note' AS SELECT id, v FROM acc.src",
			want: []string{
				"acc.src.id -> acc.v_comment.id [] is_temp=false",
				"acc.src.v -> acc.v_comment.v [] is_temp=false",
			},
		},
		{
			name: "a materialized view with its own engine and a comment",
			sql:  "CREATE MATERIALIZED VIEW acc.mv_comment (`id` UInt32, `m` String) ENGINE = MergeTree ORDER BY id SETTINGS index_granularity = 8192 COMMENT 'mv note' AS SELECT id, toString(v) AS m FROM acc.src",
			want: []string{
				"acc.src.id -> acc.mv_comment.id [] is_temp=false",
				"acc.src.v -> acc.mv_comment.m [FUNCTION] is_temp=false",
			},
		},
		{
			name: "a materialized view with a TO target and a comment",
			sql:  "CREATE MATERIALIZED VIEW acc.mv_to_comment TO acc.tgt (`id` UInt32, `m` String) COMMENT 'mv to note' AS SELECT id, toString(v) AS m FROM acc.src",
			want: []string{
				"acc.src.id -> acc.tgt.id [] is_temp=false",
				"acc.src.v -> acc.tgt.m [FUNCTION] is_temp=false",
			},
		},
		{
			// The server stores a refreshable view with a TO target as REFRESH … TO …
			// (cols) DEFINER … SQL SECURITY … COMMENT '…' AS …; the access-control rule
			// blanks through COMMENT, and the union has to parse.
			name: "a refreshable materialized view with a TO target and a comment",
			sql:  "CREATE MATERIALIZED VIEW acc.mv_refresh_comment REFRESH EVERY 1 DAY TO acc.tgt (`id` UInt32, `m` String) DEFINER = default SQL SECURITY DEFINER COMMENT 'refresh note' AS SELECT id, toString(v) AS m FROM acc.src",
			want: []string{
				"acc.src.id -> acc.tgt.id [] is_temp=false",
				"acc.src.v -> acc.tgt.m [FUNCTION] is_temp=false",
			},
		},
		{
			// The server rewrites a refreshable view with its own engine to carry the same
			// access-control tail and places COMMENT after it.
			name: "a refreshable materialized view with its own engine and a comment",
			sql:  "CREATE MATERIALIZED VIEW acc.mv_refresh_own REFRESH EVERY 1 DAY (`id` UInt32) ENGINE = MergeTree ORDER BY id SETTINGS index_granularity = 8192 DEFINER = default SQL SECURITY DEFINER COMMENT 'r2 note' AS SELECT id FROM acc.src",
			want: []string{"acc.src.id -> acc.mv_refresh_own.id [] is_temp=false"},
		},
		{
			name: "a view with SQL SECURITY and a comment",
			sql:  "CREATE VIEW acc.v_sec_comment (`id` UInt32) SQL SECURITY INVOKER COMMENT 'view note' AS SELECT id FROM acc.src",
			want: []string{"acc.src.id -> acc.v_sec_comment.id [] is_temp=false"},
		},
		{
			name: "a view with DEFINER and a comment",
			sql:  "CREATE VIEW acc.v_def_comment (`id` UInt32) DEFINER = default SQL SECURITY DEFINER COMMENT 'view note' AS SELECT id FROM acc.src",
			want: []string{"acc.src.id -> acc.v_def_comment.id [] is_temp=false"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, edgeSet(t, tc.sql, nil))
		})
	}
}

// A COMMENT written inside a column definition or a body expression is data, not the
// view's comment clause. The recovery matches only a top-level COMMENT followed by a
// string literal before the body's AS: a column comment sits inside the typed list's
// parentheses, and an identifier spelled `comment` is followed by a type or a clause
// keyword, never by a string.
func TestViewCommentRecoveryLeavesColumnAndBodyCommentAlone(t *testing.T) {
	t.Parallel()

	t.Run("a column COMMENT in the typed column list", func(t *testing.T) {
		t.Parallel()
		sql := "CREATE VIEW acc.v_col_comment (`id` UInt64 COMMENT 'row id', `name` String COMMENT 'name col') AS SELECT id, name FROM acc.rich"
		require.Equal(t, []string{
			"acc.rich.id -> acc.v_col_comment.id [] is_temp=false",
			"acc.rich.name -> acc.v_col_comment.name [] is_temp=false",
		}, edgeSet(t, sql, nil))
	})

	t.Run("a column named comment in the header and body beside a real comment", func(t *testing.T) {
		t.Parallel()
		sql := "CREATE MATERIALIZED VIEW acc.mv_comment_col (`comment` String) ENGINE = MergeTree ORDER BY comment COMMENT 'mv note' AS SELECT comment FROM acc.t"
		require.Equal(t, []string{"acc.t.comment -> acc.mv_comment_col.comment [] is_temp=false"}, edgeSet(t, sql, nil))
	})

	t.Run("a header column named comment with no view comment", func(t *testing.T) {
		t.Parallel()
		sql := "CREATE MATERIALIZED VIEW acc.mv_comment_header (`comment` String) ENGINE = MergeTree ORDER BY comment AS SELECT comment FROM acc.t"
		require.Equal(t, []string{"acc.t.comment -> acc.mv_comment_header.comment [] is_temp=false"}, edgeSet(t, sql, nil))
	})

	t.Run("a body selecting a column named comment", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{"acc.t.comment -> acc.v.comment [] is_temp=false"},
			edgeSet(t, "CREATE VIEW acc.v AS SELECT comment FROM acc.t", nil))
	})

	t.Run("a COMMENT string in the body", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{"acc.src.id -> acc.v.id [] is_temp=false"},
			edgeSet(t, "CREATE VIEW acc.v AS SELECT id, 'COMMENT ''view''' AS note FROM acc.src", nil))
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
			"acc.t_sql.sql -> acc.mv.s [] is_temp=false",
			"acc.t_sql.definer -> acc.mv.d [] is_temp=false",
		}, edgeSet(t, "CREATE MATERIALIZED VIEW acc.mv REFRESH EVERY 10 MINUTE AS SELECT sql AS s, definer AS d FROM acc.t_sql", nil))
	})

	t.Run("a body that opens with WITH", func(t *testing.T) {
		t.Parallel()
		// The select list names the introduced column `sql`, aliased from the CTE's `id`.
		require.Equal(t, []string{"acc.t_sql.id -> acc.mv.s [] is_temp=false"},
			edgeSet(t, "CREATE MATERIALIZED VIEW acc.mv REFRESH EVERY 10 MINUTE AS WITH c AS (SELECT id AS sql FROM acc.t_sql) SELECT sql AS s FROM c", nil))
	})

	t.Run("a header column named sql is not the access-control clause", func(t *testing.T) {
		t.Parallel()
		// The server creates this view: `ORDER BY sql` names the body's output column, and
		// the access-control tail follows it.
		sql := "CREATE MATERIALIZED VIEW acc.mv (`sql` String) ENGINE = MergeTree ORDER BY sql " +
			"SETTINGS index_granularity = 8192 DEFINER = default SQL SECURITY DEFINER AS SELECT sql FROM acc.t_sql"
		require.Equal(t, []string{"acc.t_sql.sql -> acc.mv.sql [] is_temp=false"}, edgeSet(t, sql, nil))
	})

	t.Run("a statement that is not a view keeps its sql column", func(t *testing.T) {
		t.Parallel()
		// The leading-WITH INSERT recovery is the one that applies here; blanking the
		// select list's `sql` left no edge at all. The write states no column list, so
		// the registry supplies the target column.
		require.Equal(t, []string{"acc.t_sql.sql -> acc.dst.s [] is_temp=false"},
			edgeSet(t, "WITH c AS (SELECT sql FROM acc.t_sql) INSERT INTO acc.dst SELECT sql AS s FROM c",
				fakeCatalog{"acc.dst": {"s"}}))
	})

	t.Run("an access-control clause stands without the other", func(t *testing.T) {
		t.Parallel()
		// The server stores `SQL SECURITY INVOKER` alone for a view created that way, and
		// rewrites a bare `DEFINER` to carry both. The rule matches each by its own spelling,
		// so neither shape is left unreadable.
		require.Equal(t, []string{"acc.t_sql.id -> acc.v.id [] is_temp=false"},
			edgeSet(t, "CREATE VIEW acc.v SQL SECURITY INVOKER AS SELECT id FROM acc.t_sql", nil))
		require.Equal(t, []string{"acc.t_sql.id -> acc.v.id [] is_temp=false"},
			edgeSet(t, "CREATE VIEW acc.v DEFINER = default AS SELECT id FROM acc.t_sql", nil))
	})
}

// A materialized view with neither a TO target nor an ENGINE is accepted by the server and
// stores its own rows, which is the same answer a view has — so the keyword is blanked
// rather than a clause invented.
func TestBareMaterializedViewIsRecovered(t *testing.T) {
	t.Parallel()

	require.Equal(t, []string{
		"rv.src.id -> rv.mv_bare.id [] is_temp=false",
		"rv.src.amt -> rv.mv_bare.amt [] is_temp=false",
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
	require.Equal(t, []string{"pv.id -> __result__.id [] is_temp=true"},
		edgeSet(t, "SELECT id FROM acc.pv(threshold = 5)", nil))

	t.Run("the parameter binds rather than reads a column", func(t *testing.T) {
		t.Parallel()
		// `threshold` names the view's parameter, not a column of the relation: reading
		// the whole binding recorded `pv.threshold -> __result__.__rows__`.
		require.Equal(t, []string{"pv.* -> __result__.* [] is_temp=true"},
			edgeSet(t, "SELECT * FROM acc.pv(threshold = 5)", nil))
	})

	t.Run("a qualifier naming another database is reported", func(t *testing.T) {
		t.Parallel()
		ctx := catalog.WithAnalysisContext(context.Background(), catalog.AnalysisContext{InstanceID: "ins1", Database: "acc"})
		_, err := Analyze(ctx, "SELECT id FROM other.pv(threshold = 5)", nil)
		require.Error(t, err)
		require.Contains(t, err.Error(), "other")
	})

	t.Run("a call by position is a gap", func(t *testing.T) {
		t.Parallel()
		// The server takes a parameterized view's argument by name only: measured on
		// 26.3.77.6, `SELECT id FROM pv(5)` answers Code 456 UNKNOWN_QUERY_PARAMETER. The
		// edges the relation's columns do carry are kept, and the call is reported
		// because it is a statement that never runs.
		relations, err := analyzeWithGap(t, "SELECT id FROM acc.pv(5)")
		require.Contains(t, err.Error(), "by position")
		require.Equal(t, []string{"pv.id -> __result__.id [] is_temp=true"}, edgeStrings(relations))
	})

	t.Run("the stored backticked qualified call keeps its database", func(t *testing.T) {
		t.Parallel()
		// The server stores a view calling a parameterized view as one backticked
		// qualified name: `e2e_dwd.v_region_summary`(region = 'EMEA'). omni reads that as a
		// function named `e2e_dwd.v_region_summary`, which the grammar accepts without an
		// error; the engine resolves it as database e2e_dwd and view v_region_summary, so
		// the relation is v_region_summary in the context database and never a table
		// literally named `e2e_dwd.v_region_summary`. The runner completes the source
		// with the analysis context's database, which is what the expected GUID pins.
		sql := "CREATE VIEW e2e_dwd.v_region_emea (`id` UInt32) AS SELECT * FROM `e2e_dwd.v_region_summary`(region = 'EMEA')"
		ctx := catalog.WithAnalysisContext(context.Background(), catalog.AnalysisContext{InstanceID: "clickhouse-dev-1", Database: "e2e_dwd"})
		relations, err := Analyze(ctx, sql, nil)
		require.NoError(t, err)
		require.Equal(t, []string{"v_region_summary.* -> e2e_dwd.v_region_emea.id [] is_temp=false"}, edgeStrings(relations))
		require.Len(t, relations, 1)
		ac := catalog.AnalysisContext{InstanceID: "clickhouse-dev-1", Database: "e2e_dwd"}
		require.Equal(t, "clickhouse-dev-1;e2e_dwd;;v_region_summary", ac.Complete(relations[0].Source.Table).GUID())
	})

	t.Run("the unquoted spelling gives the same relation", func(t *testing.T) {
		t.Parallel()
		sql := "CREATE VIEW acc.v_param_call (`id` UInt32) AS SELECT * FROM acc.v_param(p = 1)"
		require.Equal(t, []string{"v_param.* -> acc.v_param_call.id [] is_temp=false"}, edgeSet(t, sql, nil))
	})

	t.Run("a stored qualifier naming another database is reported", func(t *testing.T) {
		t.Parallel()
		sql := "CREATE VIEW acc.v_param_call (`id` UInt32) AS SELECT * FROM `other.v_param`(p = 1)"
		relations, err := analyzeWithGap(t, sql)
		require.Contains(t, err.Error(), "other")
		require.Equal(t, []string{"v_param.* -> acc.v_param_call.id [] is_temp=false"}, edgeStrings(relations))
	})
}

// A `*` transformer changes the columns the wildcard exposes, and the analysis reads the
// ones it can. Measured on 26.3.77.6: a bare name in `EXCEPT` removes that exact column,
// while a string is a regular expression — `* EXCEPT ('id')` also removes `paid` and
// `xid` — and `* APPLY (sum)` renames every column to `sum(<column>)`.
func TestStarTransformers(t *testing.T) {
	t.Parallel()

	cat := fakeCatalog{"acc.orders": {"id", "paid", "xid", "plain"}}

	t.Run("a bare name in EXCEPT is one column", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"acc.orders.* -> __result__.paid [] is_temp=true",
			"acc.orders.* -> __result__.xid [] is_temp=true",
			"acc.orders.* -> __result__.plain [] is_temp=true",
		}, edgeSet(t, "SELECT * EXCEPT (id) FROM acc.orders", cat))
	})

	t.Run("a string in EXCEPT is a pattern", func(t *testing.T) {
		t.Parallel()
		// The whole point of reading it as a pattern: a name this analysis would keep is
		// a column the engine does not report, and it reaches the registry that way.
		require.Equal(t, []string{"acc.orders.* -> __result__.plain [] is_temp=true"},
			edgeSet(t, "SELECT * EXCEPT ('id') FROM acc.orders", cat))
	})

	t.Run("a pattern that matches nothing keeps every column", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"acc.orders.* -> __result__.id [] is_temp=true",
			"acc.orders.* -> __result__.paid [] is_temp=true",
			"acc.orders.* -> __result__.xid [] is_temp=true",
			"acc.orders.* -> __result__.plain [] is_temp=true",
		}, edgeSet(t, "SELECT * EXCEPT ('^zzz') FROM acc.orders", cat))
	})

	t.Run("a qualified wildcard applies the exclusion too", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"acc.orders.* -> __result__.paid [] is_temp=true",
			"acc.orders.* -> __result__.xid [] is_temp=true",
			"acc.orders.* -> __result__.plain [] is_temp=true",
		}, edgeSet(t, "SELECT o.* EXCEPT (id) FROM acc.orders o", cat))
	})

	t.Run("APPLY renames every column and is reported", func(t *testing.T) {
		t.Parallel()
		// The engine reports `sum(id)`, `sum(paid)` and so on; naming the wildcard's own
		// columns would name columns the statement never produces.
		relations, err := analyzeWithGap(t, "SELECT * APPLY (sum) FROM acc.orders")
		require.Contains(t, err.Error(), "APPLY")
		require.NotEmpty(t, relations)
	})

	t.Run("REPLACE is reported", func(t *testing.T) {
		t.Parallel()
		_, err := analyzeWithGap(t, "SELECT * REPLACE (paid + 1 AS paid) FROM acc.orders")
		require.Contains(t, err.Error(), "REPLACE")
	})
}

// ClickHouse's `SELECT *` omits MATERIALIZED and ALIAS columns — measured on 26.3,
// DESCRIBE lists 22 columns for a table the registry stores 24 columns for — while an
// explicit reference to one still resolves. Expanding a wildcard over the registry's
// generated columns recorded target columns the view does not have.
func TestWildcardOmitsGeneratedColumns(t *testing.T) {
	t.Parallel()

	cat := generatedCatalog{"acc.rich": {
		{Name: "id", Type: "UInt64"},
		{Name: "name", Type: "String"},
		{Name: "loaded_at", Type: "DateTime"},
		{Name: "net_band", Type: "String", Generated: true},
		{Name: "customer_label", Type: "String", Generated: true},
	}}

	t.Run("a star omits generated columns", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"acc.rich.* -> acc.v.id [] is_temp=false",
			"acc.rich.* -> acc.v.name [] is_temp=false",
			"acc.rich.* -> acc.v.loaded_at [] is_temp=false",
		}, edgeSet(t, "CREATE VIEW acc.v AS SELECT * FROM acc.rich", cat))
	})

	t.Run("EXCEPT and the generated-column rule apply together", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"acc.rich.* -> acc.v.id [] is_temp=false",
			"acc.rich.* -> acc.v.name [] is_temp=false",
		}, edgeSet(t, "CREATE VIEW acc.v AS SELECT * EXCEPT (loaded_at) FROM acc.rich", cat))
	})

	t.Run("an explicit generated column still resolves", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{"acc.rich.net_band -> __result__.net_band [] is_temp=true"},
			edgeSet(t, "SELECT net_band FROM acc.rich", cat))
	})
}

// A view body's wildcard over a relation whose columns the registry does not describe
// is one output column in this analysis, while the engine expands it to the view's
// declared columns. The declared list names the target columns, so a wildcard covers
// every one of them it spans instead of mapping only to the positionally-paired entry.
// `v_customer_gold` is the stored shape that exposed it: a parameterized view has no
// registry columns, and the caller declares three columns.
func TestWildcardOverAnUnknownRelationFillsTheDeclaredViewColumns(t *testing.T) {
	t.Parallel()

	t.Run("the stored parameterized caller maps every declared column", func(t *testing.T) {
		t.Parallel()
		sql := "CREATE VIEW e2e_dwd.v_customer_gold (`customer_id` Int64, `customer_name` String, `lifetime_net` Decimal(14, 2)) AS SELECT * FROM `e2e_dwd.v_customer_by_segment`(segment = 'gold')"
		ac := catalog.AnalysisContext{InstanceID: "clickhouse-dev-1", Database: "e2e_dwd"}
		ctx := catalog.WithAnalysisContext(context.Background(), ac)
		relations, err := Analyze(ctx, sql, nil)
		require.NoError(t, err)
		require.Equal(t, []string{
			"v_customer_by_segment.* -> e2e_dwd.v_customer_gold.customer_id [] is_temp=false",
			"v_customer_by_segment.* -> e2e_dwd.v_customer_gold.customer_name [] is_temp=false",
			"v_customer_by_segment.* -> e2e_dwd.v_customer_gold.lifetime_net [] is_temp=false",
		}, edgeStrings(relations))
		for _, relation := range relations {
			require.Equal(t, "clickhouse-dev-1;e2e_dwd;;v_customer_by_segment", ac.Complete(relation.Source.Table).GUID())
			require.Equal(t, "clickhouse-dev-1;e2e_dwd;;v_customer_gold", ac.Complete(relation.Target.Table).GUID())
		}
	})

	t.Run("a wildcard after an explicit output covers the rest of the declaration", func(t *testing.T) {
		t.Parallel()
		sql := "CREATE VIEW acc.v_mixed (`id` UInt64, `a` String, `b` Int64) AS SELECT id, * FROM acc.unknown"
		require.Equal(t, []string{
			"acc.unknown.id -> acc.v_mixed.id [] is_temp=false",
			"acc.unknown.* -> acc.v_mixed.a [] is_temp=false",
			"acc.unknown.* -> acc.v_mixed.b [] is_temp=false",
		}, edgeSet(t, sql, nil))
	})

	t.Run("a wildcard before an explicit output leaves the last declared name for it", func(t *testing.T) {
		t.Parallel()
		sql := "CREATE VIEW acc.v_mixed (`a` UInt64, `b` UInt64, `c` UInt64) AS SELECT *, id FROM acc.unknown"
		require.Equal(t, []string{
			"acc.unknown.* -> acc.v_mixed.a [] is_temp=false",
			"acc.unknown.* -> acc.v_mixed.b [] is_temp=false",
			"acc.unknown.id -> acc.v_mixed.c [] is_temp=false",
		}, edgeSet(t, sql, nil))
	})

	t.Run("two wildcards each cover a declared span without repeating a name", func(t *testing.T) {
		t.Parallel()
		// The engine's split of the declared names between two unknown relations cannot
		// be known. Each relation keeps at least one name, and the names not reserved
		// for the outputs after a wildcard stay with it, so every declared column is
		// covered once and none is dropped. The first relation takes the extra names.
		sql := "CREATE VIEW acc.v_two (`a` UInt64, `b` UInt64, `c` UInt64) AS SELECT * FROM acc.r1, acc.r2"
		require.Equal(t, []string{
			"acc.r1.* -> acc.v_two.a [] is_temp=false",
			"acc.r1.* -> acc.v_two.b [] is_temp=false",
			"acc.r2.* -> acc.v_two.c [] is_temp=false",
		}, edgeSet(t, sql, nil))
	})

	t.Run("EXCEPT over unknown columns still covers the declared columns", func(t *testing.T) {
		t.Parallel()
		// The exclusion names a column the view does not declare, and the relation's
		// columns are unknown, so every declared column is attributed to the wildcard.
		sql := "CREATE VIEW acc.v_except (`id` UInt64, `name` String) AS SELECT * EXCEPT (x) FROM acc.unknown"
		require.Equal(t, []string{
			"acc.unknown.* -> acc.v_except.id [] is_temp=false",
			"acc.unknown.* -> acc.v_except.name [] is_temp=false",
		}, edgeSet(t, sql, nil))
	})

	t.Run("an untyped declared list expands the wildcard over its names", func(t *testing.T) {
		t.Parallel()
		sql := "CREATE VIEW acc.v_untyped (`p`, `q`, `r`) AS SELECT * FROM acc.unknown"
		require.Equal(t, []string{
			"acc.unknown.* -> acc.v_untyped.p [] is_temp=false",
			"acc.unknown.* -> acc.v_untyped.q [] is_temp=false",
			"acc.unknown.* -> acc.v_untyped.r [] is_temp=false",
		}, edgeSet(t, sql, nil))
	})

	t.Run("a view without a declared list keeps the bulk wildcard edge", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{"acc.unknown.* -> acc.v_star.* [] is_temp=false"},
			edgeSet(t, "CREATE VIEW acc.v_star AS SELECT * FROM acc.unknown", nil))
	})

	t.Run("a catalog-known wildcard over matching names keeps the declared mapping", func(t *testing.T) {
		t.Parallel()
		cat := fakeCatalog{"acc.known": {"id", "name"}}
		require.Equal(t, []string{
			"acc.known.* -> acc.v_known.id [] is_temp=false",
			"acc.known.* -> acc.v_known.name [] is_temp=false",
		}, edgeSet(t, "CREATE VIEW acc.v_known (`id` UInt64, `name` String) AS SELECT * FROM acc.known", cat))
	})

	t.Run("a catalog-known wildcard with a gap keeps one edge per column", func(t *testing.T) {
		t.Parallel()
		// The gap views (`* APPLY`, `* REPLACE`) have a catalog, so the wildcard expands
		// to the known columns; the declared names map one-to-one and their edge count
		// does not change.
		cat := fakeCatalog{"acc.known": {"a", "b"}}
		ctx := catalog.WithAnalysisContext(context.Background(), catalog.AnalysisContext{InstanceID: "ins1", Database: "acc"})
		relations, err := Analyze(ctx, "CREATE VIEW acc.v_gap (`a` String, `b` String) AS SELECT * APPLY (toString) FROM acc.known", cat)
		require.Error(t, err)
		require.Contains(t, err.Error(), "APPLY")
		require.Equal(t, []string{
			"acc.known.* -> acc.v_gap.a [] is_temp=false",
			"acc.known.* -> acc.v_gap.b [] is_temp=false",
		}, edgeStrings(relations))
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
			"rv.src.id -> rv.dst.oid [] is_temp=false",
			"rv.src.amt -> rv.dst.amount [] is_temp=false",
		}, edgeSet(t, "WITH c AS (SELECT id, amt FROM rv.src) INSERT INTO rv.dst (oid, amount) SELECT id, amt FROM c", nil))
	})

	t.Run("the CTE's predicate still reaches the written rows", func(t *testing.T) {
		t.Parallel()
		// The write states no column list, so its target columns come from the registry;
		// supplying it keeps this case pinning the recovered head alone.
		cat := fakeCatalog{"rv.dst": {"id", "amt"}}
		require.Equal(t, []string{
			"rv.src.id -> rv.dst.id [] is_temp=false",
			"rv.src.amt -> rv.dst.amt [] is_temp=false",
			"rv.src.amt -> rv.dst.__rows__ [FILTER] is_temp=false",
		}, edgeSet(t, "WITH c AS (SELECT id, amt FROM rv.src WHERE amt > 0) INSERT INTO rv.dst SELECT id, amt FROM c", cat))
	})

	t.Run("a plain insert is untouched", func(t *testing.T) {
		t.Parallel()
		cat := fakeCatalog{"rv.dst": {"id", "amt"}}
		require.Equal(t, []string{
			"rv.src.id -> rv.dst.id [] is_temp=false",
			"rv.src.amt -> rv.dst.amt [] is_temp=false",
		}, edgeSet(t, "INSERT INTO rv.dst SELECT id, amt FROM rv.src", cat))
	})
}

// A recovered `WITH … INSERT` target list may name columns that are keywords: omni
// tokenizes `id`, `date`, `order`, `key`, `source` and `type` as keyword tokens, so
// accepting only identifier tokens dropped them from the list and mapped the remaining
// columns one position too early. Quoted names still arrive as quoted identifiers.
func TestLeadingWithInsertColumnListKeepsKeywordNames(t *testing.T) {
	t.Parallel()

	t.Run("the declared list keeps every position", func(t *testing.T) {
		t.Parallel()
		sql := "WITH recent AS (SELECT customer_id, customer_name, region FROM acc.dwd_customer_360 WHERE balance_due > 0) INSERT INTO acc.customer_value_stage (id, customer_id, customer_name, region) SELECT customer_id, customer_id, customer_name, region FROM recent"
		require.Equal(t, []string{
			"acc.dwd_customer_360.customer_id -> acc.customer_value_stage.id [] is_temp=false",
			"acc.dwd_customer_360.customer_id -> acc.customer_value_stage.customer_id [] is_temp=false",
			"acc.dwd_customer_360.customer_name -> acc.customer_value_stage.customer_name [] is_temp=false",
			"acc.dwd_customer_360.region -> acc.customer_value_stage.region [] is_temp=false",
			"acc.dwd_customer_360.balance_due -> acc.customer_value_stage.__rows__ [FILTER] is_temp=false",
		}, edgeSet(t, sql, nil))
	})

	t.Run("a keyword-spelled column at the end is not dropped", func(t *testing.T) {
		t.Parallel()
		sql := "WITH recent AS (SELECT id, amt FROM acc.src) INSERT INTO acc.dst (amt, id) SELECT amt, id FROM recent"
		require.Equal(t, []string{
			"acc.src.amt -> acc.dst.amt [] is_temp=false",
			"acc.src.id -> acc.dst.id [] is_temp=false",
		}, edgeSet(t, sql, nil))
	})

	t.Run("keyword-spelled and quoted names both map", func(t *testing.T) {
		t.Parallel()
		// The list is read from the blanked head, so every keyword token in it has to be
		// taken as a column name while punctuation is skipped.
		keywords := "WITH recent AS (SELECT id, date, key, source, type FROM acc.src) INSERT INTO acc.dst (id, date, key, source, type) SELECT id, date, key, source, type FROM recent"
		require.Equal(t, []string{
			"acc.src.id -> acc.dst.id [] is_temp=false",
			"acc.src.date -> acc.dst.date [] is_temp=false",
			"acc.src.key -> acc.dst.key [] is_temp=false",
			"acc.src.source -> acc.dst.source [] is_temp=false",
			"acc.src.type -> acc.dst.type [] is_temp=false",
		}, edgeSet(t, keywords, nil))
		quoted := "WITH recent AS (SELECT id, date FROM acc.src) INSERT INTO acc.dst (`id`, `date`) SELECT id, date FROM recent"
		require.Equal(t, []string{
			"acc.src.id -> acc.dst.id [] is_temp=false",
			"acc.src.date -> acc.dst.date [] is_temp=false",
		}, edgeSet(t, quoted, nil))
	})

	t.Run("order in the declared list is a column name", func(t *testing.T) {
		t.Parallel()
		// `order` cannot be written unquoted in the body's select list, so the body names
		// other columns; the head is blanked and never reaches the grammar.
		sql := "WITH recent AS (SELECT a, b, c, d, e, f FROM acc.src) INSERT INTO acc.dst (id, date, order, key, source, type) SELECT a, b, c, d, e, f FROM recent"
		require.Equal(t, []string{
			"acc.src.a -> acc.dst.id [] is_temp=false",
			"acc.src.b -> acc.dst.date [] is_temp=false",
			"acc.src.c -> acc.dst.order [] is_temp=false",
			"acc.src.d -> acc.dst.key [] is_temp=false",
			"acc.src.e -> acc.dst.source [] is_temp=false",
			"acc.src.f -> acc.dst.type [] is_temp=false",
		}, edgeSet(t, sql, nil))
	})
}

// A CTE may rename the columns its body exposes. The pinned grammar reads a CTE only as
// `name AS (…)`, so the list is blanked and its names travel beside the rewrite; dropping
// them would leave every reference to the CTE unresolved. Measured on 26.3.77.6: the
// server accepts the query and reports the columns `a` and `b`.
func TestCTEColumnListIsRecovered(t *testing.T) {
	t.Parallel()

	require.Equal(t, []string{
		"rv.src.x -> __result__.a [] is_temp=true",
		"rv.src.y -> __result__.b [] is_temp=true",
	}, edgeSet(t, "WITH c(a, b) AS (SELECT x, y FROM rv.src) SELECT a, b FROM c", nil))

	t.Run("a second CTE carries its own list", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"rv.src.x -> __result__.p [] is_temp=true",
			"rv.src.y -> __result__.q [] is_temp=true",
		}, edgeSet(t, "WITH c(a, b) AS (SELECT x, y FROM rv.src), d(p, q) AS (SELECT a, b FROM c) SELECT p, q FROM d", nil))
	})

	t.Run("the list names a wildcard's columns", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"rv.src.x -> __result__.a [] is_temp=true",
			"rv.src.y -> __result__.b [] is_temp=true",
		}, edgeSet(t, "WITH c(a, b) AS (SELECT x, y FROM rv.src) SELECT * FROM c", nil))
	})

	t.Run("a CTE without a list is untouched", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{"rv.src.x -> __result__.x [] is_temp=true"},
			edgeSet(t, "WITH c AS (SELECT x FROM rv.src) SELECT x FROM c", nil))
	})

	// The list has to be one that renames a CTE, not any parenthesized name list that a
	// comma happens to precede. Only an `AS (` after the group makes it a definition.
	t.Run("a function call in a select list is not a CTE list", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"rv.src.x -> __result__.x [] is_temp=true",
			"rv.src.y -> __result__.n [AGGREGATE] is_temp=true",
		}, edgeSet(t, "SELECT x, count(y) AS n FROM rv.src GROUP BY x", nil))
	})
}
