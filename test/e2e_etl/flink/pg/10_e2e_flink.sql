-- PostgreSQL target for the Flink SQL job: e2e.e2e_flink.customers.
-- Column names and order match the MySQL e2e_ods.customers source so the
-- OpenLineage schema facet can infer column-level lineage by same name.
-- Apply with: PGPASSWORD=dev psql -h localhost -U dev -d e2e -f 10_e2e_flink.sql

CREATE SCHEMA IF NOT EXISTS e2e_flink;

DROP TABLE IF EXISTS e2e_flink.customers;

CREATE TABLE e2e_flink.customers (
  customer_id   BIGINT        NOT NULL PRIMARY KEY,
  customer_code VARCHAR(20)   NOT NULL,
  full_name     VARCHAR(100)  NOT NULL,
  email         VARCHAR(200)  NULL,
  phone         VARCHAR(32)   NULL,
  city          VARCHAR(64)   NOT NULL,
  country       CHAR(2)       NOT NULL,
  signup_date   DATE          NOT NULL,
  status        VARCHAR(16)   NOT NULL,
  loyalty_tier  VARCHAR(16)   NOT NULL,
  credit_limit  DECIMAL(12,2) NOT NULL DEFAULT 0,
  created_at    TIMESTAMP     NOT NULL,
  updated_at    TIMESTAMP     NULL
);
