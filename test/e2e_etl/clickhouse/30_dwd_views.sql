-- ClickHouse e2e_dwd: the views the ClickHouse definition analyzer reads.
--
-- Apply with: tools/clickhouse_client.sh clickhouse/30_dwd_views.sql
--
-- Every view here is an engine-valid definition the analyzer has to resolve;
-- none is a diagnostic fixture, because a definition the engine refuses never
-- reaches the registry. The shapes are ClickHouse's own: a CTE joined to a
-- derived aggregate with a window, a short column list on the view header,
-- `* EXCEPT`, a parameterized view called by a view, Map subscript + Tuple field
-- + ARRAY JOIN over the complex types, both grouping-clause spellings, PREWHERE
-- with a WHERE, UNION ALL, and QUALIFY over a window.

DROP VIEW IF EXISTS e2e_dwd.v_customer_value;
DROP VIEW IF EXISTS e2e_dwd.v_customer_columns;
DROP VIEW IF EXISTS e2e_dwd.v_customer_star;
DROP VIEW IF EXISTS e2e_dwd.v_customer_gold;
DROP VIEW IF EXISTS e2e_dwd.v_customer_by_segment;
DROP VIEW IF EXISTS e2e_dwd.v_event_props;
DROP VIEW IF EXISTS e2e_dwd.v_event_summary;
DROP VIEW IF EXISTS e2e_dwd.v_event_rollup;
DROP VIEW IF EXISTS e2e_dwd.v_sales_prewhere;
DROP VIEW IF EXISTS e2e_dwd.v_sales_union;
DROP VIEW IF EXISTS e2e_dwd.v_customer_qualified;

-- 1) A CTE aggregate joined back to the customer row, plus a window per segment.
--    The COMMENT sits before AS because that is where ClickHouse stores it.
CREATE VIEW e2e_dwd.v_customer_value
COMMENT 'customer value against its region'
AS
WITH region_sales AS (
    SELECT region, sum(lifetime_net) AS region_net
    FROM e2e_ods.dwd_customer_360
    GROUP BY region
)
SELECT c.customer_id,
       c.customer_name,
       c.customer_segment,
       c.lifetime_net,
       r.region_net,
       c.lifetime_net / nullIf(r.region_net, 0) AS region_share,
       row_number() OVER (PARTITION BY c.customer_segment ORDER BY c.lifetime_net DESC) AS value_rank_in_segment
FROM e2e_ods.dwd_customer_360 c
JOIN region_sales r ON c.region = r.region;

-- 2) A view whose header declares the output names (the "short column list"
--    shape). ClickHouse stores it as a typed list: cid Int64, cname String,
--    net Decimal(14, 2).
CREATE VIEW e2e_dwd.v_customer_columns
(
    cid,
    cname,
    net
)
AS
SELECT customer_id, customer_name, lifetime_net
FROM e2e_ods.dwd_customer_360;

-- 3) `* EXCEPT`: the wildcard expansion minus one column. loaded_at is not an
--    output column; the generated columns are not outputs of `*` either.
CREATE VIEW e2e_dwd.v_customer_star
AS
SELECT * EXCEPT (loaded_at)
FROM e2e_ods.dwd_customer_360;

-- 4) A parameterized view: the caller supplies `segment`. Querying it without
--    the call syntax has no columns, so it is only ever read through a caller.
CREATE VIEW e2e_dwd.v_customer_by_segment
AS
SELECT customer_id, customer_name, lifetime_net
FROM e2e_ods.dwd_customer_360
WHERE customer_segment = {segment:String};

-- 5) The parameterized caller. This is the stored shape the resolver has to read
--    as e2e_dwd.v_customer_by_segment (not as a phantom table named after the
--    qualified call).
CREATE VIEW e2e_dwd.v_customer_gold
AS
SELECT *
FROM e2e_dwd.v_customer_by_segment(segment = 'gold');

-- 6) Map subscript, Tuple field, ARRAY JOIN over the array column and a lambda
--    over it. The five seeded events the predicate keeps explode to six rows:
--    tags a,b (2) + a (1) + a,b (2) + c (1).
CREATE VIEW e2e_dwd.v_event_props
AS
SELECT event_id,
       user_id,
       event_type,
       props['channel'] AS channel,
       props['tier'] AS tier,
       geo.1 AS country,
       geo.2 AS longitude,
       tag,
       arrayMap(x -> upper(x), tags) AS upper_tags,
       value
FROM e2e_ods.event_props
ARRAY JOIN tags AS tag
WHERE kind = 'buy' OR props['channel'] = 'web';

-- 7) GROUPING SETS with explicit parenthesised sets: three type totals plus six
--    type/user pairs = nine rows. The grouping keys have to name the columns
--    (event_type, user_id), never the parenthesised sets.
CREATE VIEW e2e_dwd.v_event_summary
AS
SELECT event_type,
       user_id,
       count() AS events,
       sum(value) AS amount
FROM e2e_ods.event_props
GROUP BY GROUPING SETS ((event_type), (event_type, user_id));

-- 8) WITH ROLLUP: three types plus the total row = four rows.
CREATE VIEW e2e_dwd.v_event_rollup
AS
SELECT event_type,
       count() AS events
FROM e2e_ods.event_props
GROUP BY event_type WITH ROLLUP;

-- 9) PREWHERE and WHERE in one body: the PREWHERE filter is a column predicate,
--    the WHERE filter is on the measure. Both filters qualify the source because
--    the measure's output alias reuses its column name: an unqualified
--    `WHERE net_line_amount > 0` would resolve to the sum() alias and ClickHouse
--    26.3 rejects the self-reference with ILLEGAL_AGGREGATION.
CREATE VIEW e2e_dwd.v_sales_prewhere
AS
SELECT s.region,
       s.channel,
       sum(s.net_line_amount) AS net_line_amount
FROM e2e_ods.ads_daily_sales s
PREWHERE s.region != ''
WHERE s.net_line_amount > 0
GROUP BY s.region, s.channel;

-- 10) A set operation over two arms of the same landing table. The source's
--     channels are web, mobile_app, retail, sales_rep and partner; web (405 rows)
--     and mobile_app (388) make both arms return rows, 793 in total.
CREATE VIEW e2e_dwd.v_sales_union
AS
SELECT region, net_line_amount
FROM e2e_ods.ads_daily_sales
WHERE channel = 'web'
UNION ALL
SELECT region, net_line_amount
FROM e2e_ods.ads_daily_sales
WHERE channel = 'mobile_app';

-- 11) QUALIFY over a window: the top five customers per segment. Four segments
--     have at least five rows and prospect has one, so 21 rows come back.
CREATE VIEW e2e_dwd.v_customer_qualified
AS
SELECT customer_id,
       customer_segment,
       lifetime_net,
       row_number() OVER (PARTITION BY customer_segment ORDER BY lifetime_net DESC) AS rn
FROM e2e_ods.dwd_customer_360
QUALIFY rn <= 5;
