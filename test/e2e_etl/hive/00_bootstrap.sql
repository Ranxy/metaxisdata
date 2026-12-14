-- e2e (Hive): the three databases this chain's Hive hop owns.
--
-- Hive has no schema level below a database, so `e2e_ods`, `e2e_dwd` and `e2e_ads`
-- carry the same names the PostgreSQL hop gives its schemas. Creating them here,
-- before the first sync, is what lets a full sync discover them: a sync only
-- discovers databases the instance answers with, and an instance with none
-- registered yet answers with the ones the metastore holds.
--
-- Apply with tools/hive_beeline.sh 00_bootstrap.sql.

CREATE DATABASE IF NOT EXISTS e2e_ods;
CREATE DATABASE IF NOT EXISTS e2e_dwd;
CREATE DATABASE IF NOT EXISTS e2e_ads;
