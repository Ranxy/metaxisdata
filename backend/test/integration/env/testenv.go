package env

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"

	"github.com/pkg/errors"
	"github.com/testcontainers/testcontainers-go"

	"github.com/Ranxy/metaxisdata/backend/test/integration/dockerutil"
)

const (
	postgresImage  = "postgres:16-alpine"
	mysqlImage     = "mysql:8.4"
	mariadbImage   = "mariadb:11.4"
	tidbImage      = "pingcap/tidb:v8.5.3"
	starrocksImage = "starrocks/allin1-ubuntu:4.1-latest"
	dorisImage     = "apache/doris:all-in-one-4.1.3"
	mssqlImage     = "mcr.microsoft.com/mssql/server:2019-latest"
	// The image runs HiveServer2 on an in-process Derby metastore with
	// SERVICE_NAME=hiveserver2 and DB_DRIVER=derby, so one container is enough.
	hiveImage       = "apache/hive:4.0.1"
	clickhouseImage = "clickhouse/clickhouse-server:26.3"

	integrationPostgresHostEnv       = "INTEGRATION_POSTGRES_HOST"
	integrationPostgresPortEnv       = "INTEGRATION_POSTGRES_PORT"
	integrationPostgresDBEnv         = "INTEGRATION_POSTGRES_DB"
	integrationPostgresUserEnv       = "INTEGRATION_POSTGRES_USER"
	integrationPostgresPasswordEnv   = "INTEGRATION_POSTGRES_PASSWORD"
	integrationMySQLHostEnv          = "INTEGRATION_MYSQL_HOST"
	integrationMySQLPortEnv          = "INTEGRATION_MYSQL_PORT"
	integrationMySQLUserEnv          = "INTEGRATION_MYSQL_USER"
	integrationMySQLPasswordEnv      = "INTEGRATION_MYSQL_PASSWORD"
	integrationMSSQLHostEnv          = "INTEGRATION_MSSQL_HOST"
	integrationMSSQLPortEnv          = "INTEGRATION_MSSQL_PORT"
	integrationMSSQLUserEnv          = "INTEGRATION_MSSQL_USER"
	integrationMSSQLPasswordEnv      = "INTEGRATION_MSSQL_PASSWORD"
	integrationMSSQLDBEnv            = "INTEGRATION_MSSQL_DB"
	integrationMariaDBHostEnv        = "INTEGRATION_MARIADB_HOST"
	integrationMariaDBPortEnv        = "INTEGRATION_MARIADB_PORT"
	integrationMariaDBUserEnv        = "INTEGRATION_MARIADB_USER"
	integrationMariaDBPasswordEnv    = "INTEGRATION_MARIADB_PASSWORD"
	integrationMariaDBDBEnv          = "INTEGRATION_MARIADB_DB"
	integrationTiDBHostEnv           = "INTEGRATION_TIDB_HOST"
	integrationTiDBPortEnv           = "INTEGRATION_TIDB_PORT"
	integrationTiDBUserEnv           = "INTEGRATION_TIDB_USER"
	integrationTiDBPasswordEnv       = "INTEGRATION_TIDB_PASSWORD"
	integrationTiDBDBEnv             = "INTEGRATION_TIDB_DB"
	integrationStarRocksHostEnv      = "INTEGRATION_STARROCKS_HOST"
	integrationStarRocksPortEnv      = "INTEGRATION_STARROCKS_PORT"
	integrationStarRocksUserEnv      = "INTEGRATION_STARROCKS_USER"
	integrationStarRocksPasswordEnv  = "INTEGRATION_STARROCKS_PASSWORD"
	integrationStarRocksDBEnv        = "INTEGRATION_STARROCKS_DB"
	integrationDorisHostEnv          = "INTEGRATION_DORIS_HOST"
	integrationDorisPortEnv          = "INTEGRATION_DORIS_PORT"
	integrationDorisUserEnv          = "INTEGRATION_DORIS_USER"
	integrationDorisPasswordEnv      = "INTEGRATION_DORIS_PASSWORD"
	integrationDorisDBEnv            = "INTEGRATION_DORIS_DB"
	integrationClickHouseHostEnv     = "INTEGRATION_CLICKHOUSE_HOST"
	integrationClickHousePortEnv     = "INTEGRATION_CLICKHOUSE_PORT"
	integrationClickHouseHTTPPortEnv = "INTEGRATION_CLICKHOUSE_HTTP_PORT"
	integrationClickHouseUserEnv     = "INTEGRATION_CLICKHOUSE_USER"
	integrationClickHousePasswordEnv = "INTEGRATION_CLICKHOUSE_PASSWORD"
	integrationClickHouseDBEnv       = "INTEGRATION_CLICKHOUSE_DB"
	integrationHiveHostEnv           = "INTEGRATION_HIVE_HOST"
	integrationHivePortEnv           = "INTEGRATION_HIVE_PORT"
	integrationHiveUserEnv           = "INTEGRATION_HIVE_USER"
	integrationHivePasswordEnv       = "INTEGRATION_HIVE_PASSWORD"
	integrationHiveDBEnv             = "INTEGRATION_HIVE_DB"
)

// integrationServiceGroup is one database an external-service deployment can
// supply. A group is configured only when both its host and port are set.
type integrationServiceGroup struct {
	hostEnv string
	portEnv string
}

var integrationServiceGroups = []integrationServiceGroup{
	{hostEnv: integrationPostgresHostEnv, portEnv: integrationPostgresPortEnv},
	{hostEnv: integrationMySQLHostEnv, portEnv: integrationMySQLPortEnv},
	{hostEnv: integrationMSSQLHostEnv, portEnv: integrationMSSQLPortEnv},
	{hostEnv: integrationMariaDBHostEnv, portEnv: integrationMariaDBPortEnv},
	{hostEnv: integrationTiDBHostEnv, portEnv: integrationTiDBPortEnv},
	{hostEnv: integrationStarRocksHostEnv, portEnv: integrationStarRocksPortEnv},
	{hostEnv: integrationDorisHostEnv, portEnv: integrationDorisPortEnv},
	{hostEnv: integrationClickHouseHostEnv, portEnv: integrationClickHousePortEnv},
	{hostEnv: integrationHiveHostEnv, portEnv: integrationHivePortEnv},
}

// ErrDockerUnavailable reports that no Docker-compatible container runtime could
// be reached. Callers turn it into a skip so that the suite behaves as
// documented on machines without Docker.
var ErrDockerUnavailable = dockerutil.ErrUnavailable

// ExternalServicesConfigured reports whether the harness was pointed at any
// already-running service through the INTEGRATION_* variables.
func ExternalServicesConfigured() bool {
	for _, group := range integrationServiceGroups {
		if os.Getenv(group.hostEnv) != "" {
			return true
		}
	}
	return false
}

// ValidateIntegrationEnv rejects a partial external-service configuration. Each
// group is validated on its own: a suite that needs only the metadata
// PostgreSQL may leave the source engines unset and start them with
// testcontainers, but half of one group is always a wiring mistake.
func ValidateIntegrationEnv() error {
	var problems []string
	for _, group := range integrationServiceGroups {
		host := os.Getenv(group.hostEnv)
		port := os.Getenv(group.portEnv)
		switch {
		case host != "" && port == "":
			problems = append(problems, fmt.Sprintf("%s is set but %s is missing", group.hostEnv, group.portEnv))
		case host == "" && port != "":
			problems = append(problems, fmt.Sprintf("%s is set but %s is missing", group.portEnv, group.hostEnv))
		default:
			// Both set is a configured service; both empty is testcontainers.
		}
	}
	if len(problems) > 0 {
		return errors.Errorf("partial integration service configuration: %s; set both variables of a service or neither",
			strings.Join(problems, "; "))
	}
	return nil
}

// DockerAvailable reports whether a Docker-compatible container runtime is reachable.
func DockerAvailable(ctx context.Context) bool {
	return dockerutil.Available(ctx)
}

// TestEnv owns real DB containers and pre-wired runner dependencies.
// TestEnv owns the database containers started for one integration test.
type TestEnv struct {
	containers []testcontainers.Container
}

func getenvDefault(envName, fallback string) string {
	value, ok := os.LookupEnv(envName)
	if !ok || value == "" {
		return fallback
	}
	return value
}

func seedMySQLSchema(ctx context.Context, host, port string) error {
	dsn := mysqlDSN(host, port)
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return err
	}
	defer db.Close()

	if _, err := db.ExecContext(ctx, "CREATE DATABASE IF NOT EXISTS it_app;\nUSE it_app;\n"+MySQLFixtureSeedDDL); err != nil {
		return err
	}

	return nil
}

func resetMySQLSchema(ctx context.Context, host, port string) error {
	dsn := mysqlDSN(host, port)
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return err
	}
	defer db.Close()

	if _, err := db.ExecContext(ctx, "DROP DATABASE IF EXISTS it_drop_me;\nCREATE DATABASE IF NOT EXISTS it_app;\nUSE it_app;\n"+MySQLFixtureResetDDL); err != nil {
		return err
	}

	return nil
}

func seedPostgresSchema(ctx context.Context, host, port string) error {
	adminDB, err := sql.Open("pgx", postgresDSN(host, port, "postgres"))
	if err != nil {
		return err
	}
	defer adminDB.Close()

	if err := ensurePostgresDatabase(ctx, adminDB, "it_app"); err != nil {
		return err
	}

	appDB, err := sql.Open("pgx", postgresDSN(host, port, "it_app"))
	if err != nil {
		return err
	}
	defer appDB.Close()

	if _, err := appDB.ExecContext(ctx, PostgresFixtureSeedDDL); err != nil {
		return err
	}

	return nil
}

func resetPostgresSchema(ctx context.Context, host, port string) error {
	adminDB, err := sql.Open("pgx", postgresDSN(host, port, "postgres"))
	if err != nil {
		return err
	}
	defer adminDB.Close()

	if _, err := adminDB.ExecContext(ctx, `
SELECT pg_terminate_backend(pid)
FROM pg_stat_activity
WHERE datname IN ('it_app', 'it_drop_me') AND pid <> pg_backend_pid();
`); err != nil {
		return err
	}
	if _, err := adminDB.ExecContext(ctx, `DROP DATABASE IF EXISTS it_drop_me`); err != nil {
		return err
	}
	if err := ensurePostgresDatabase(ctx, adminDB, "it_app"); err != nil {
		return err
	}

	appDB, err := sql.Open("pgx", postgresDSN(host, port, "it_app"))
	if err != nil {
		return err
	}
	defer appDB.Close()

	if _, err := appDB.ExecContext(ctx, PostgresFixtureResetDDL); err != nil {
		return err
	}

	return nil
}

func ensurePostgresDatabase(ctx context.Context, db *sql.DB, databaseName string) error {
	var exists bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname = $1)", databaseName).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}
	_, err := db.ExecContext(ctx, fmt.Sprintf("CREATE DATABASE %s", quotePostgresIdentifier(databaseName)))
	return err
}

func postgresDSN(host, port, database string) string {
	dsn := url.URL{
		Scheme: "postgres",
		User: url.UserPassword(
			getenvDefault(integrationPostgresUserEnv, "postgres"),
			getenvDefault(integrationPostgresPasswordEnv, "postgres"),
		),
		Host:     net.JoinHostPort(host, port),
		Path:     "/" + database,
		RawQuery: "sslmode=disable",
	}
	return dsn.String()
}

// mysqlDSN builds the DSN used by the harness' direct MySQL connections. The
// credentials come from INTEGRATION_MYSQL_USER/PASSWORD and default to the
// testcontainers image defaults. No database is selected: the setup SQL chooses
// its own with USE.
func mysqlDSN(host, port string) string {
	return fmt.Sprintf("%s:%s@tcp(%s)/?multiStatements=true&parseTime=true",
		getenvDefault(integrationMySQLUserEnv, "root"),
		getenvDefault(integrationMySQLPasswordEnv, "root"),
		net.JoinHostPort(host, port),
	)
}

func quotePostgresStringLiteral(value string) string {
	return strings.ReplaceAll(value, "'", "''")
}

func quotePostgresIdentifier(identifier string) string {
	return `"` + strings.ReplaceAll(identifier, `"`, `""`) + `"`
}

// CreateMySQLInstance stores an active MySQL instance with one ADMIN datasource.
// CreatePostgresInstance stores an active PostgreSQL instance with one ADMIN datasource.
