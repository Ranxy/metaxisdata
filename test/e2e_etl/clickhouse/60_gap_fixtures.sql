-- Deliberately awkward ClickHouse objects. Each one is here to make the chain
-- show a boundary it would otherwise hide.
--
-- Apply with: tools/clickhouse_client.sh clickhouse/60_gap_fixtures.sql
--
-- A wildcard transformer is valid ClickHouse SQL whose output columns are not
-- modelled by the definition analyzer; each of these two views must store the
-- documented gap (`not modelled: a wildcard transformer`) instead of guessing a
-- column list. They are created last because they read the landing table the
-- DataX load filled.
--
-- The dictionary is the other boundary: schema sync has no metadata model for a
-- dictionary and must skip it rather than file it as a table. Its SOURCE(NULL())
-- is credential-free and names no table, so it has no dependency that would
-- block a DROP DATABASE (a dictionary over a table does, with Code 630).

DROP VIEW IF EXISTS e2e_ads.v_gap_apply;
DROP VIEW IF EXISTS e2e_ads.v_gap_replace;
DROP DICTIONARY IF EXISTS e2e_ods.kind_dict;

-- `* APPLY` transforms every column's value; the output names are the
-- transformed expressions, not columns of the source.
CREATE VIEW e2e_ads.v_gap_apply
AS
SELECT * APPLY (toString)
FROM e2e_ods.dwd_customer_360;

-- `* REPLACE` renames one output expression back onto its source column; the
-- replaced expression is not a column reference the analyzer can resolve.
CREATE VIEW e2e_ads.v_gap_replace
AS
SELECT * REPLACE (lifetime_net * 2 AS lifetime_net)
FROM e2e_ods.dwd_customer_360;

-- A dictionary in e2e_ods that the schema sync must skip rather than register as
-- a table. SOURCE(NULL()) keeps it free of any table dependency.
CREATE DICTIONARY e2e_ods.kind_dict
(
    kind String,
    label String
)
PRIMARY KEY kind
SOURCE(NULL())
LAYOUT(FLAT())
LIFETIME(0);
