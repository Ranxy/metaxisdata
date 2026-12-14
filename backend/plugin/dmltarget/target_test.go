package dmltarget_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/dmltarget"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/engines"
)

var analyzer = lineage.NewAnalyzer(nil, engines.Registrations()...)

// TestTargetsCoversEveryZeroRelationWrite pins the shapes this package is asked about
// and nothing else. Each is a statement whose analysis comes back empty, so the
// extractor is the only thing that names the table being written.
func TestTargetsCoversEveryZeroRelationWrite(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		engine  storepb.Engine
		sql     string
		want    string
		dialect bool
	}{
		{"mysql single row", storepb.Engine_MYSQL, "INSERT INTO t (a, b) VALUES (1, 2)", "t", false},
		{"mysql many rows", storepb.Engine_MYSQL, "INSERT INTO t (a, b) VALUES (1, 2), (3, 4), (5, 6)", "t", false},
		{"mysql insert ignore", storepb.Engine_MYSQL, "INSERT IGNORE INTO t (a) VALUES (1)", "t", false},
		{"mysql replace", storepb.Engine_MYSQL, "REPLACE INTO t (a) VALUES (1)", "t", false},
		{"mysql qualified", storepb.Engine_MYSQL, "INSERT INTO db1.t (a) VALUES (1)", "db1.t", false},
		{"mysql insert set", storepb.Engine_MYSQL, "INSERT INTO t SET a = 1, b = 2", "t", false},
		{"mysql on duplicate key", storepb.Engine_MYSQL, "INSERT INTO t (a) VALUES (1) ON DUPLICATE KEY UPDATE a = 2", "t", false},
		{"mysql quoted identifier", storepb.Engine_MYSQL, "INSERT INTO `t` (`a`) VALUES (1)", "t", false},
		{"mysql function value", storepb.Engine_MYSQL, "INSERT INTO t (a) VALUES (NOW())", "t", false},
		{"mysql default value", storepb.Engine_MYSQL, "INSERT INTO t (a) VALUES (DEFAULT)", "t", false},
		{"mysql constant select", storepb.Engine_MYSQL, "INSERT INTO t (a) SELECT 1", "t", false},
		{"mysql bare delete", storepb.Engine_MYSQL, "DELETE FROM t", "t", false},
		{"mysql constant delete", storepb.Engine_MYSQL, "DELETE FROM t WHERE 1 = 1", "t", false},
		{"mysql qualified delete", storepb.Engine_MYSQL, "DELETE FROM db1.t", "db1.t", false},
		{"postgres single row", storepb.Engine_POSTGRES, "INSERT INTO t (a, b) VALUES (1, 2)", "t", false},
		{"postgres many rows", storepb.Engine_POSTGRES, "INSERT INTO t (a, b) VALUES (1, 2), (3, 4)", "t", false},
		{"postgres qualified", storepb.Engine_POSTGRES, `INSERT INTO "public"."t" ("a") VALUES (1)`, "public.t", false},
		{"postgres on conflict", storepb.Engine_POSTGRES, "INSERT INTO t VALUES (1) ON CONFLICT (a) DO NOTHING", "t", false},
		{"postgres default values", storepb.Engine_POSTGRES, "INSERT INTO t DEFAULT VALUES", "t", false},
		{"postgres bare delete", storepb.Engine_POSTGRES, "DELETE FROM t", "t", false},
		{"postgres constant delete", storepb.Engine_POSTGRES, "DELETE FROM t WHERE true", "t", false},
		{"starrocks single row", storepb.Engine_STARROCKS, "INSERT INTO t (a, b) VALUES (1, 2)", "t", false},
		{"starrocks many rows", storepb.Engine_STARROCKS, "INSERT INTO t VALUES (1), (2)", "t", false},
		{"starrocks bare delete", storepb.Engine_STARROCKS, "DELETE FROM t", "t", false},
		{"doris single row", storepb.Engine_DORIS, "INSERT INTO t (a, b) VALUES (1, 2)", "t", false},
		{"doris many rows", storepb.Engine_DORIS, "INSERT INTO t VALUES (1), (2)", "t", false},
		{"doris qualified", storepb.Engine_DORIS, "INSERT INTO db1.t (a) VALUES (1)", "db1.t", false},
		{"doris three part name", storepb.Engine_DORIS, "INSERT INTO catalog1.db1.t (a) VALUES (1)", "db1.t", false},
		{"doris quoted identifier", storepb.Engine_DORIS, "INSERT INTO `t` (`a`) VALUES (1)", "t", false},
		{"doris bare delete", storepb.Engine_DORIS, "DELETE FROM t", "t", false},
		{"clickhouse single row", storepb.Engine_CLICKHOUSE, "INSERT INTO t (a, b) VALUES (1, 2)", "t", false},
		{"clickhouse many rows", storepb.Engine_CLICKHOUSE, "INSERT INTO t VALUES (1), (2)", "t", false},
		{"clickhouse insert select", storepb.Engine_CLICKHOUSE, "INSERT INTO t SELECT id FROM src", "t", false},
		{"clickhouse qualified", storepb.Engine_CLICKHOUSE, "INSERT INTO db1.t (a) VALUES (1)", "db1.t", false},
		{"clickhouse quoted identifier", storepb.Engine_CLICKHOUSE, "INSERT INTO `t` (`a`) VALUES (1)", "t", false},
		{"clickhouse constant delete", storepb.Engine_CLICKHOUSE, "DELETE FROM t WHERE 1 = 1", "t", false},
		{"clickhouse constant update", storepb.Engine_CLICKHOUSE, "UPDATE t SET a = 1, b = 2 WHERE 1 = 1", "t", false},
		{"mssql single row", storepb.Engine_MSSQL, "INSERT INTO t (a, b) VALUES (1, 2)", "t", false},
		{"mssql many rows", storepb.Engine_MSSQL, "INSERT INTO t (a, b) VALUES (1, 2), (3, 4)", "t", false},
		{"mssql bracketed names", storepb.Engine_MSSQL, "INSERT INTO [dbo].[t] ([a]) VALUES (1)", "dbo.t", false},
		{"mssql three part name", storepb.Engine_MSSQL, "INSERT INTO db1.dbo.t (a) VALUES (1)", "db1.dbo.t", false},
		{"mssql constant select", storepb.Engine_MSSQL, "INSERT INTO t (a) SELECT 1", "t", false},
		{"mssql default values", storepb.Engine_MSSQL, "INSERT INTO t DEFAULT VALUES", "t", false},
		{"mssql merge insert of a constant", storepb.Engine_MSSQL, "MERGE INTO tgt USING src ON src.id = 1 WHEN NOT MATCHED THEN INSERT (a) VALUES (1);", "tgt", false},
		{"mssql select into a constant", storepb.Engine_MSSQL, "SELECT 1 AS x INTO t2", "t2", false},
		{"mssql select into a qualified table", storepb.Engine_MSSQL, "SELECT 1 INTO db1.dbo.t2", "db1.dbo.t2", false},
		{"mssql bare delete", storepb.Engine_MSSQL, "DELETE FROM t", "t", false},
		{"mssql constant delete", storepb.Engine_MSSQL, "DELETE FROM t WHERE 1 = 1", "t", false},
		{"hive insert values", storepb.Engine_HIVE, "INSERT INTO t (a, b) VALUES (1, 2)", "t", false},
		{"hive insert overwrite select", storepb.Engine_HIVE, "INSERT OVERWRITE TABLE db1.t SELECT 1", "db1.t", false},
		{"hive insert into a partition", storepb.Engine_HIVE, "INSERT INTO db1.t PARTITION (dt = 'x') VALUES (1)", "db1.t", false},
		{"hive insert if not exists", storepb.Engine_HIVE, "INSERT INTO TABLE IF NOT EXISTS t (a) VALUES (1)", "t", false},
		{"hive three part name", storepb.Engine_HIVE, "INSERT INTO catalog1.db1.t (a) VALUES (1)", "db1.t", false},
		{"hive quoted identifier", storepb.Engine_HIVE, "INSERT INTO `t` (`a`) VALUES (1)", "t", false},
		{"hive update", storepb.Engine_HIVE, "UPDATE t SET a = 1 WHERE b = 2", "t", false},
		{"hive bare delete", storepb.Engine_HIVE, "DELETE FROM t", "t", false},
		{"hive constant delete", storepb.Engine_HIVE, "DELETE FROM db1.t WHERE 1 = 1", "db1.t", false},
		{"hive load data", storepb.Engine_HIVE, "LOAD DATA INPATH '/stage/orders' INTO TABLE orders", "orders", false},
		{"hive load data into a partition", storepb.Engine_HIVE, "LOAD DATA LOCAL INPATH '/stage/orders' OVERWRITE INTO TABLE db1.orders PARTITION (dt = 'x')", "db1.orders", false},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			got, err := dmltarget.Targets(c.engine, c.sql)
			require.NoError(t, err)
			require.Len(t, got, 1)
			require.Equal(t, c.want, got[0].FullName())
			// A statement never names the instance; Complete fills it in.
			require.Empty(t, got[0].InstanceID)
		})
	}
}

// TestHiveMultiInsertWritesEveryTarget pins that a FROM-first script, the shape Hive
// writes several objects with, names each of them: the caller asks once per statement.
func TestHiveMultiInsertWritesEveryTarget(t *testing.T) {
	t.Parallel()

	got, err := dmltarget.Targets(storepb.Engine_HIVE, "FROM src INSERT OVERWRITE TABLE t1 SELECT 1 INSERT OVERWRITE TABLE t2 SELECT 2")
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.Equal(t, "t1", got[0].FullName())
	require.Equal(t, "t2", got[1].FullName())
}

// TestHiveSelectNamesNoTarget pins the other direction: a statement that only reads is
// not attributed to a table, so a caller can keep classifying it as a read.
func TestHiveSelectNamesNoTarget(t *testing.T) {
	t.Parallel()

	_, err := dmltarget.Targets(storepb.Engine_HIVE, "SELECT * FROM t")
	require.ErrorIs(t, err, dmltarget.ErrNoTarget)
}

// TestTargetsIsOnlyAskedWhenTheAnalysisIsEmpty pins the boundary from the other side:
// every shape the package refuses is one the analyzer already answers, so asking about
// it would be redundant rather than wrong. It also keeps the narrow population honest —
// if an analyzer change ever makes one of these yield no relation, this test fails
// rather than the gap going unnoticed. A shape the analyzer answers with a reported gap
// beside its relations still counts as answered, so the case states the gap it expects;
// a shape that lost its relations would fail the assertion below either way.
func TestTargetsIsOnlyAskedWhenTheAnalysisIsEmpty(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		engine storepb.Engine
		sql    string
		// gap is what the analysis reports beside the relations it did resolve, for a
		// shape whose predicate it cannot model. A multi-table DELETE states its row set
		// in the USING clause's join, which the query's own clauses never mention, so the
		// traversal reports it rather than guessing.
		gap string
	}{
		{"constant assignment", storepb.Engine_MYSQL, "UPDATE t SET a = 1, b = 2", ""},
		{"delete by column", storepb.Engine_MYSQL, "DELETE FROM t WHERE a = 1", ""},
		{"update over a join", storepb.Engine_MYSQL, "UPDATE orders o JOIN users u ON o.user_id = u.id SET o.user_name = u.name", ""},
		{"constant assignment over a join", storepb.Engine_MYSQL, "UPDATE orders o JOIN users u ON o.user_id = u.id SET o.discount = 0.1", ""},
		{"multi-table delete", storepb.Engine_MYSQL, "DELETE o FROM orders o JOIN users u ON o.user_id = u.id WHERE u.status = 'deleted'", "not modelled: a DELETE join"},
		{"create table as select", storepb.Engine_MYSQL, "CREATE TABLE summary AS SELECT category, COUNT(*) AS cnt FROM products GROUP BY category", ""},
		{"postgres update", storepb.Engine_POSTGRES, "UPDATE t SET a = 1 WHERE b = 2 AND c = 3", ""},
		{"doris constant assignment", storepb.Engine_DORIS, "UPDATE t SET a = 1, b = 2", ""},
		{"doris delete by column", storepb.Engine_DORIS, "DELETE FROM t WHERE a = 1", ""},
		{"mssql update", storepb.Engine_MSSQL, "UPDATE t SET a = 1 WHERE b = 2", ""},
		{"mssql delete by column", storepb.Engine_MSSQL, "DELETE FROM t WHERE a = 1", ""},
		{"mssql merge update", storepb.Engine_MSSQL, "MERGE INTO tgt AS t USING src AS s ON t.id = s.id WHEN MATCHED THEN UPDATE SET t.a = 1;", ""},
		{"mssql bulk insert", storepb.Engine_MSSQL, "BULK INSERT t FROM 'file.csv' WITH (FIELDTERMINATOR = ',')", ""},
		{"mssql select into", storepb.Engine_MSSQL, "SELECT a INTO t2 FROM t1", ""},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			relations, err := analyzer.Analyze(context.Background(), c.engine, c.sql)
			if c.gap == "" {
				require.NoError(t, err, c.sql)
			} else {
				var unsupported *lineage.UnsupportedStatementError
				require.ErrorAs(t, err, &unsupported, c.sql)
				require.Contains(t, unsupported.Error(), c.gap, c.sql)
			}
			require.NotEmpty(t, relations,
				"this shape now yields no relation, so the extractor has to handle it: %s", c.sql)
		})
	}
}

// TestTargetsRefusesWhatItCannotName keeps the extractor from inventing a table. The
// statements it refuses divide in two: shapes that are not writes at all, and shapes
// whose target it cannot name without resolving aliases.
func TestTargetsRefusesWhatItCannotName(t *testing.T) {
	t.Parallel()

	cases := []struct {
		engine storepb.Engine
		sql    string
	}{
		{storepb.Engine_MYSQL, "SELECT a FROM t"},
		{storepb.Engine_MYSQL, "CREATE TABLE t (a INT)"},
		{storepb.Engine_MYSQL, "TRUNCATE TABLE t"},
		// This form writes the DELETE list as aliases, so the only honest answer is to
		// refuse: `o` is not a table.
		{storepb.Engine_MYSQL, "DELETE o FROM orders o JOIN users u ON o.user_id = u.id"},
		{storepb.Engine_MYSQL, "DELETE FROM orders USING users WHERE orders.uid = users.id"},
		{storepb.Engine_POSTGRES, "SELECT a FROM t"},
		{storepb.Engine_STARROCKS, "SELECT a FROM t"},
		{storepb.Engine_DORIS, "SELECT a FROM t"},
		{storepb.Engine_CLICKHOUSE, "SELECT a FROM t"},
		{storepb.Engine_MSSQL, "SELECT a FROM t"},
		{storepb.Engine_MSSQL, "TRUNCATE TABLE t"},
		// Neither a table variable nor a `#temp` table is a registry object, so there is no
		// table to name.
		{storepb.Engine_MSSQL, "INSERT INTO @tv (a) VALUES (1)"},
		{storepb.Engine_MSSQL, "INSERT INTO #stage (a) VALUES (1)"},
	}

	for _, c := range cases {
		got, err := dmltarget.Targets(c.engine, c.sql)
		require.ErrorIs(t, err, dmltarget.ErrNoTarget, "%s %s", c.engine, c.sql)
		require.Nil(t, got)
	}
}

// TestTargetsRefusesClickHouseOnlySyntax pins the boundary of answering ClickHouse with the
// MySQL reader: the shapes only ClickHouse has are outside that grammar, so the answer is an
// error rather than a table named from a guess. The caller reads any error as "not a
// writable target", so these yield no edge instead of a wrong one. A ClickHouse reader of
// its own would turn this test red, which is the decision it should force.
func TestTargetsRefusesClickHouseOnlySyntax(t *testing.T) {
	t.Parallel()

	for _, sql := range []string{
		// ClickHouse's mutation syntax, and its canonical `"…"` identifier quoting, which
		// the MySQL grammar reads as a string where a name belongs.
		"ALTER TABLE t DELETE WHERE a = 1",
		"ALTER TABLE t UPDATE a = 1 WHERE b = 2",
		`INSERT INTO "t" (a) VALUES (1)`,
		`INSERT INTO t FORMAT JSONEachRow {"a":1}`,
	} {
		got, err := dmltarget.Targets(storepb.Engine_CLICKHOUSE, sql)
		require.Error(t, err, sql)
		require.Nil(t, got, sql)
	}
}
