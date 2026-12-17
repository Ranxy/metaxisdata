-- Flink SQL job: MySQL e2e_ods.customers -> PostgreSQL e2e.e2e_flink.customers.
--
-- The 13 columns are identically named on both sides so the OpenLineage schema
-- facet makes the table-level lineage resolvable as column-level lineage by
-- same-name inference. The source is a mysql-cdc table (server-id 5405-5408, in
-- a range separate from the CDC pipeline's 5401-5404) and the sink is the JDBC
-- connector; PostgreSQL's dialect does not quote table-name, so
-- e2e_flink.customers is sent as schema.table. The sink declares the primary key
-- because a CDC source is a changelog: the planner refuses an append-only JDBC
-- sink for a query that can carry update/delete records, and the JDBC PostgreSQL
-- dialect turns the key into ON CONFLICT upserts.
--
-- Run with: /opt/flink/bin/sql-client.sh -f /opt/flink/e2e/sql/mysql_cdc_to_pg.sql
-- The statement submits detached; tools/flink_cdc_e2e.py finds the job by name
-- on the REST API, waits for 300 rows and cancels it.
SET 'pipeline.name' = 'e2e_flink_sql_mysql_cdc_to_pg';
SET 'execution.runtime-mode' = 'streaming';

CREATE TABLE IF NOT EXISTS mysql_cdc_customers (
  customer_id  BIGINT,
  customer_code STRING,
  full_name    STRING,
  email        STRING,
  phone        STRING,
  city         STRING,
  country      STRING,
  signup_date  DATE,
  status       STRING,
  loyalty_tier STRING,
  credit_limit DECIMAL(12, 2),
  created_at   TIMESTAMP(3),
  updated_at   TIMESTAMP(3),
  PRIMARY KEY (customer_id) NOT ENFORCED
) WITH (
  'connector' = 'mysql-cdc',
  'hostname' = '127.0.0.1',
  'port' = '4417',
  'username' = 'root',
  'password' = 'rootadmin',
  'database-name' = 'e2e_ods',
  'table-name' = 'customers',
  'server-id' = '5405-5408'
);

CREATE TABLE IF NOT EXISTS pg_e2e_flink_customers (
  customer_id  BIGINT,
  customer_code STRING,
  full_name    STRING,
  email        STRING,
  phone        STRING,
  city         STRING,
  country      STRING,
  signup_date  DATE,
  status       STRING,
  loyalty_tier STRING,
  credit_limit DECIMAL(12, 2),
  created_at   TIMESTAMP(3),
  updated_at   TIMESTAMP(3),
  PRIMARY KEY (customer_id) NOT ENFORCED
) WITH (
  'connector' = 'jdbc',
  'url' = 'jdbc:postgresql://127.0.0.1:5432/e2e',
  'table-name' = 'e2e_flink.customers',
  'username' = 'dev',
  'password' = 'dev'
);

INSERT INTO pg_e2e_flink_customers SELECT * FROM mysql_cdc_customers;
