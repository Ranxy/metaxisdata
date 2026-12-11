-- The other side of the boundary the gap fixtures pin: shapes the analyzer models
-- because the statement declares what it produces, not because the relation exposes it.
--
-- Every object here is expected to carry lineage and NO diagnostic. The gap fixtures
-- next door are the mirror image — an object whose boundary nobody wrote down is an
-- object whose lineage can quietly be half a graph, so both sides are pinned: what the
-- analyzer answers, and where it stops.
--
-- Apply with: sqlcmd -S 127.0.0.1 -U sa -C -b -d e2e -i 70_modelled_fixtures.sql
USE e2e;
GO

DROP VIEW IF EXISTS e2e_dwd.v_unpivot_passthrough;
DROP VIEW IF EXISTS e2e_dwd.v_openjson_schema;
DROP TABLE IF EXISTS e2e_dwd.t_unpivot_source;
DROP TABLE IF EXISTS e2e_dwd.t_rowset_source;
DROP TABLE IF EXISTS e2e_ads.kpi_audit;
GO

-- A small source of its own, because an UNPIVOT over a derived table has no registered
-- column list to carry anything through (that is the gap v_pivot_over_derived pins).
CREATE TABLE e2e_dwd.t_unpivot_source (
    id    INT           NOT NULL,
    label NVARCHAR(32)  NULL,
    x     DECIMAL(18,2) NULL,
    y     DECIMAL(18,2) NULL
);
GO

-- `id` and `label` are not in the IN list, so the statement passes them through as
-- grouping columns and the relation exposes them: a reference to one used to report an
-- unresolved reference and lose the column behind it. `amount` takes the value of
-- whichever of x/y it came from, and `axis` holds that column's name rather than its
-- value, so `axis` is expected to carry no edge.
CREATE OR ALTER VIEW e2e_dwd.v_unpivot_passthrough AS
SELECT u.id,
       u.label,
       u.amount,
       u.axis
FROM e2e_dwd.t_unpivot_source
UNPIVOT (amount FOR axis IN (x, y)) AS u;
GO

CREATE TABLE e2e_dwd.t_rowset_source (
    id       INT           NOT NULL,
    document NVARCHAR(400) NULL
);
GO

-- The WITH schema declares `kpi` and `kpi_value`; the document the call is given is
-- their source, and the JSON path beside each column selects what is read rather than
-- contributing a value. Both columns used to be unresolved: the schema arrives as a
-- list of a different node kind than an alias column list, and it was dropped whole.
CREATE OR ALTER VIEW e2e_dwd.v_openjson_schema AS
SELECT s.id,
       j.kpi,
       j.kpi_value
FROM e2e_dwd.t_rowset_source AS s
CROSS APPLY OPENJSON(s.document)
     WITH (kpi NVARCHAR(32) '$.kpi', kpi_value DECIMAL(18,2) '$.kpi_value') AS j;
GO

-- The table an OUTPUT ... INTO writes to. That clause is a DML statement rather than a
-- view body, so tools/trigger_manual_sql.py is what exercises it; the table exists so
-- the write has a registry object to land on.
CREATE TABLE e2e_ads.kpi_audit (
    units INT NULL
);
GO
