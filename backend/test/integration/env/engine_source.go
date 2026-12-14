package env

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	// Register the Hive driver: gohive implements database/sql, so the source's
	// readiness and fixture SQL stay on the same shape as every other engine's.
	_ "github.com/beltran/gohive/v2"

	// Register the ClickHouse native driver for the ClickHouse source and its
	// direct readiness, fixture and drop SQL.
	_ "github.com/ClickHouse/clickhouse-go/v2"
	"github.com/docker/go-connections/nat"

	// Register the MySQL driver for the MySQL-wire sources (MySQL, MariaDB,
	// TiDB, StarRocks, Doris).
	"github.com/go-sql-driver/mysql"
	// Register the PostgreSQL driver for the PostgreSQL source and its direct
	// readiness, create and drop SQL.
	_ "github.com/jackc/pgx/v5/stdlib"
	// Register the SQL Server driver for the harness' direct readiness and
	// fixture SQL.
	_ "github.com/microsoft/go-mssqldb"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/test/integration/dockerutil"
)

// Test-only credentials for the throwaway containers. They are not secrets and
// never reach a deployment.
const (
	mssqlSAUser     = "sa"
	mssqlSAPassword = "Integration!Passw0rd"

	// The ClickHouse image creates the default account and refuses a network
	// login without a password.
	clickhouseUser     = "default"
	clickhousePassword = "Integration!Passw0rd"
)

// EngineSource is the source database one engine conformance scenario runs
// against. Host and Port are always set; User, Password and Database carry the
// image defaults unless the environment overrides them.
type EngineSource struct {
	Engine storepb.Engine
	Host   string
	// Port is the port the engine's own protocol listens on.
	Port string
	// HTTPPort is the port its HTTP interface listens on, for the engines that have one and
	// a test that needs it.
	HTTPPort string
	User     string
	Password string
	Database string
}

// StartEngineSource starts (or connects to) the source for one engine. The
// container is terminated when the test finishes; an external service comes from
// the INTEGRATION_<ENGINE>_* variables.
func StartEngineSource(t *testing.T, engine storepb.Engine) EngineSource {
	t.Helper()

	switch engine {
	case storepb.Engine_MSSQL:
		return startMSSQLSource(context.Background(), t)
	case storepb.Engine_MYSQL:
		return startMySQLSource(context.Background(), t)
	case storepb.Engine_POSTGRES:
		return startPostgresSource(context.Background(), t)
	case storepb.Engine_MARIADB:
		return startMariaDBSource(context.Background(), t)
	case storepb.Engine_TIDB:
		return startTiDBSource(context.Background(), t)
	case storepb.Engine_STARROCKS:
		return startStarRocksSource(context.Background(), t)
	case storepb.Engine_DORIS:
		return startDorisSource(context.Background(), t)
	case storepb.Engine_CLICKHOUSE:
		return startClickHouseSource(context.Background(), t)
	case storepb.Engine_HIVE:
		return startHiveSource(context.Background(), t)
	default:
		t.Fatalf("engine %s has no standalone source starter", engine)
		return EngineSource{}
	}
}

func startMSSQLSource(ctx context.Context, t *testing.T) EngineSource {
	t.Helper()

	source := EngineSource{
		Engine:   storepb.Engine_MSSQL,
		User:     getenvDefault(integrationMSSQLUserEnv, mssqlSAUser),
		Password: getenvDefault(integrationMSSQLPasswordEnv, mssqlSAPassword),
		Database: os.Getenv(integrationMSSQLDBEnv),
	}
	if host := os.Getenv(integrationMSSQLHostEnv); host != "" {
		source.Host = host
		source.Port = os.Getenv(integrationMSSQLPortEnv)
		requireEngineReady(ctx, t, source)
		return source
	}

	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image: mssqlImage,
			Env: map[string]string{
				"ACCEPT_EULA":       "Y",
				"MSSQL_SA_PASSWORD": source.Password,
				"MSSQL_PID":         "Developer",
			},
			ExposedPorts: []string{"1433/tcp"},
			WaitingFor: wait.ForLog("SQL Server is now ready for client connections").
				WithStartupTimeout(180 * time.Second),
		},
		Started: true,
	})
	if err != nil {
		if dockerutil.IsUnavailable(err) {
			t.Skipf("skipping SQL Server integration test: docker is unavailable: %v", err)
		}
		require.NoError(t, err)
	}
	t.Cleanup(func() {
		_ = container.Terminate(context.Background())
	})

	host, err := container.Host(ctx)
	require.NoError(t, err)
	port, err := container.MappedPort(ctx, "1433/tcp")
	require.NoError(t, err)

	source.Host = host
	source.Port = port.Port()
	requireEngineReady(ctx, t, source)
	return source
}

func startMySQLSource(ctx context.Context, t *testing.T) EngineSource {
	t.Helper()

	source := EngineSource{
		Engine:   storepb.Engine_MYSQL,
		User:     getenvDefault(integrationMySQLUserEnv, "root"),
		Password: getenvDefault(integrationMySQLPasswordEnv, "root"),
	}
	if host := os.Getenv(integrationMySQLHostEnv); host != "" {
		source.Host = host
		source.Port = os.Getenv(integrationMySQLPortEnv)
		requireEngineReady(ctx, t, source)
		return source
	}

	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image: mysqlImage,
			Env: map[string]string{
				"MYSQL_ROOT_PASSWORD": source.Password,
			},
			ExposedPorts: []string{"3306/tcp"},
			WaitingFor: wait.ForListeningPort("3306/tcp").
				WithStartupTimeout(120 * time.Second),
		},
		Started: true,
	})
	if err != nil {
		skipOrFailContainerStart(t, "MySQL", err)
	}
	t.Cleanup(func() {
		_ = container.Terminate(context.Background())
	})
	source.Host, source.Port = containerHostPort(ctx, t, container, "3306/tcp")
	requireEngineReady(ctx, t, source)
	return source
}

func startPostgresSource(ctx context.Context, t *testing.T) EngineSource {
	t.Helper()

	source := EngineSource{
		Engine:   storepb.Engine_POSTGRES,
		User:     getenvDefault(integrationPostgresUserEnv, "postgres"),
		Password: getenvDefault(integrationPostgresPasswordEnv, "postgres"),
		Database: "postgres",
	}
	if host := os.Getenv(integrationPostgresHostEnv); host != "" {
		source.Host = host
		source.Port = os.Getenv(integrationPostgresPortEnv)
		requireEngineReady(ctx, t, source)
		return source
	}

	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image: postgresImage,
			Env: map[string]string{
				"POSTGRES_USER":     source.User,
				"POSTGRES_PASSWORD": source.Password,
			},
			ExposedPorts: []string{"5432/tcp"},
			WaitingFor: wait.ForLog("database system is ready to accept connections").
				WithStartupTimeout(120 * time.Second),
		},
		Started: true,
	})
	if err != nil {
		skipOrFailContainerStart(t, "PostgreSQL", err)
	}
	t.Cleanup(func() {
		_ = container.Terminate(context.Background())
	})
	source.Host, source.Port = containerHostPort(ctx, t, container, "5432/tcp")
	requireEngineReady(ctx, t, source)
	return source
}

func startMariaDBSource(ctx context.Context, t *testing.T) EngineSource {
	t.Helper()

	source := EngineSource{
		Engine:   storepb.Engine_MARIADB,
		User:     getenvDefault(integrationMariaDBUserEnv, "root"),
		Password: getenvDefault(integrationMariaDBPasswordEnv, "root"),
		Database: os.Getenv(integrationMariaDBDBEnv),
	}
	if host := os.Getenv(integrationMariaDBHostEnv); host != "" {
		source.Host = host
		source.Port = os.Getenv(integrationMariaDBPortEnv)
		requireEngineReady(ctx, t, source)
		return source
	}

	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image: mariadbImage,
			Env: map[string]string{
				"MARIADB_ROOT_PASSWORD": source.Password,
			},
			ExposedPorts: []string{"3306/tcp"},
			WaitingFor: wait.ForListeningPort("3306/tcp").
				WithStartupTimeout(120 * time.Second),
		},
		Started: true,
	})
	if err != nil {
		skipOrFailContainerStart(t, "MariaDB", err)
	}
	t.Cleanup(func() {
		_ = container.Terminate(context.Background())
	})
	source.Host, source.Port = containerHostPort(ctx, t, container, "3306/tcp")
	requireEngineReady(ctx, t, source)
	return source
}

func startTiDBSource(ctx context.Context, t *testing.T) EngineSource {
	t.Helper()

	source := EngineSource{
		Engine:   storepb.Engine_TIDB,
		User:     getenvDefault(integrationTiDBUserEnv, "root"),
		Password: getenvDefault(integrationTiDBPasswordEnv, ""),
		Database: os.Getenv(integrationTiDBDBEnv),
	}
	if host := os.Getenv(integrationTiDBHostEnv); host != "" {
		source.Host = host
		source.Port = os.Getenv(integrationTiDBPortEnv)
		requireEngineReady(ctx, t, source)
		return source
	}

	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        tidbImage,
			ExposedPorts: []string{"4000/tcp"},
			// A single TiDB server over unistore is enough for a schema and SQL
			// conformance run; no PD or TiKV container is involved.
			Cmd: []string{"--store=unistore"},
			WaitingFor: wait.ForListeningPort("4000/tcp").
				WithStartupTimeout(180 * time.Second),
		},
		Started: true,
	})
	if err != nil {
		skipOrFailContainerStart(t, "TiDB", err)
	}
	t.Cleanup(func() {
		_ = container.Terminate(context.Background())
	})
	source.Host, source.Port = containerHostPort(ctx, t, container, "4000/tcp")
	requireEngineReady(ctx, t, source)
	return source
}

func startStarRocksSource(ctx context.Context, t *testing.T) EngineSource {
	t.Helper()

	source := EngineSource{
		Engine:   storepb.Engine_STARROCKS,
		User:     getenvDefault(integrationStarRocksUserEnv, "root"),
		Password: getenvDefault(integrationStarRocksPasswordEnv, ""),
		Database: os.Getenv(integrationStarRocksDBEnv),
	}
	if host := os.Getenv(integrationStarRocksHostEnv); host != "" {
		source.Host = host
		source.Port = os.Getenv(integrationStarRocksPortEnv)
		requireEngineReady(ctx, t, source)
		requireBackendStorageReady(ctx, t, source)
		return source
	}

	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        starrocksImage,
			ExposedPorts: []string{"9030/tcp"},
			// Port 9030 opens before the BE has registered, and a table create
			// then fails with "Cluster has no available capacity". The image's
			// health check waits for FE and BE to start; the backend's disk
			// report is a later message, so requireBackendStorageReady waits
			// for that too.
			WaitingFor: wait.ForHealthCheck().WithStartupTimeout(240 * time.Second),
		},
		Started: true,
	})
	if err != nil {
		skipOrFailContainerStart(t, "StarRocks", err)
	}
	t.Cleanup(func() {
		_ = container.Terminate(context.Background())
	})
	source.Host, source.Port = containerHostPort(ctx, t, container, "9030/tcp")
	requireEngineReady(ctx, t, source)
	requireBackendStorageReady(ctx, t, source)
	return source
}

func startDorisSource(ctx context.Context, t *testing.T) EngineSource {
	t.Helper()

	source := EngineSource{
		Engine:   storepb.Engine_DORIS,
		User:     getenvDefault(integrationDorisUserEnv, "root"),
		Password: getenvDefault(integrationDorisPasswordEnv, ""),
		Database: os.Getenv(integrationDorisDBEnv),
	}
	if host := os.Getenv(integrationDorisHostEnv); host != "" {
		source.Host = host
		source.Port = os.Getenv(integrationDorisPortEnv)
		requireEngineReady(ctx, t, source)
		requireBackendStorageReady(ctx, t, source)
		return source
	}

	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        dorisImage,
			ExposedPorts: []string{"9030/tcp"},
			// The all-in-one image runs FE and BE in one container; its health
			// check only proves the FE sees the BE online, and port 9030 opens
			// even earlier. requireBackendStorageReady waits for the disk report.
			WaitingFor: wait.ForHealthCheck().WithStartupTimeout(240 * time.Second),
		},
		Started: true,
	})
	if err != nil {
		skipOrFailContainerStart(t, "Doris", err)
	}
	t.Cleanup(func() {
		_ = container.Terminate(context.Background())
	})
	source.Host, source.Port = containerHostPort(ctx, t, container, "9030/tcp")
	requireEngineReady(ctx, t, source)
	requireBackendStorageReady(ctx, t, source)
	return source
}

func startHiveSource(ctx context.Context, t *testing.T) EngineSource {
	t.Helper()

	source := EngineSource{
		Engine:   storepb.Engine_HIVE,
		User:     getenvDefault(integrationHiveUserEnv, "root"),
		Password: getenvDefault(integrationHivePasswordEnv, ""),
		Database: os.Getenv(integrationHiveDBEnv),
	}
	if host := os.Getenv(integrationHiveHostEnv); host != "" {
		source.Host = host
		source.Port = os.Getenv(integrationHivePortEnv)
		requireEngineReady(ctx, t, source)
		return source
	}

	// One container serves the whole engine: the image runs HiveServer2 on an
	// in-process Derby metastore. The wait is on the server accepting a session, not
	// on the port opening, because a port that answers before the metastore is ready
	// fails DESCRIBE with an error a caller cannot tell from a real one.
	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        hiveImage,
			ExposedPorts: []string{"10000/tcp"},
			Env: map[string]string{
				"SERVICE_NAME": "hiveserver2",
				"DB_DRIVER":    "derby",
			},
			WaitingFor: wait.ForLog("Hive Session ID").WithStartupTimeout(300 * time.Second),
		},
		Started: true,
	})
	if err != nil {
		skipOrFailContainerStart(t, "Hive", err)
	}
	t.Cleanup(func() {
		_ = container.Terminate(context.Background())
	})
	source.Host, source.Port = containerHostPort(ctx, t, container, "10000/tcp")
	requireEngineReady(ctx, t, source)
	return source
}

func startClickHouseSource(ctx context.Context, t *testing.T) EngineSource {
	t.Helper()

	source := EngineSource{
		Engine:   storepb.Engine_CLICKHOUSE,
		User:     getenvDefault(integrationClickHouseUserEnv, clickhouseUser),
		Password: getenvDefault(integrationClickHousePasswordEnv, clickhousePassword),
		Database: os.Getenv(integrationClickHouseDBEnv),
	}
	if host := os.Getenv(integrationClickHouseHostEnv); host != "" {
		source.Host = host
		source.Port = os.Getenv(integrationClickHousePortEnv)
		source.HTTPPort = getenvDefault(integrationClickHouseHTTPPortEnv, "8123")
		requireEngineReady(ctx, t, source)
		return source
	}

	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        clickhouseImage,
			Env:          map[string]string{"CLICKHOUSE_PASSWORD": source.Password},
			ExposedPorts: []string{"9000/tcp", "8123/tcp"},
			// The native port accepts TCP before the server answers a query, so
			// readiness runs one through the driver the source itself uses.
			WaitingFor: wait.ForSQL("9000/tcp", "clickhouse", func(host string, port nat.Port) string {
				return clickhouseDSN(host, port.Port(), "", source.User, source.Password)
			}).WithStartupTimeout(180 * time.Second),
		},
		Started: true,
	})
	if err != nil {
		skipOrFailContainerStart(t, "ClickHouse", err)
	}
	t.Cleanup(func() {
		_ = container.Terminate(context.Background())
	})
	source.Host, source.Port = containerHostPort(ctx, t, container, "9000/tcp")
	source.HTTPPort = httpPortOf(ctx, t, container, "8123/tcp")
	requireEngineReady(ctx, t, source)
	return source
}

// httpPortOf resolves an engine's HTTP port on the same host as its native one. A container
// whose HTTP interface did not come up leaves it empty, and the test that needs it skips
// rather than reporting the engine as broken.
func httpPortOf(ctx context.Context, t *testing.T, container testcontainers.Container, port string) string {
	t.Helper()

	bound, err := container.MappedPort(ctx, nat.Port(port))
	if err != nil || bound.Port() == "" {
		return ""
	}
	return bound.Port()
}

func containerHostPort(ctx context.Context, t *testing.T, container testcontainers.Container, port string) (string, string) {
	t.Helper()

	host, err := container.Host(ctx)
	require.NoError(t, err)
	mappedPort, err := container.MappedPort(ctx, nat.Port(port))
	require.NoError(t, err)
	return host, mappedPort.Port()
}

func skipOrFailContainerStart(t *testing.T, name string, err error) {
	t.Helper()

	if dockerutil.IsUnavailable(err) {
		t.Skipf("skipping %s integration test: docker is unavailable: %v", name, err)
	}
	require.NoError(t, err)
}

func requireEngineReady(ctx context.Context, t *testing.T, source EngineSource) {
	t.Helper()

	var lastErr error
	ready := assert.Eventually(t, func() bool {
		pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		lastErr = source.Ping(pingCtx)
		return lastErr == nil
	}, 90*time.Second, time.Second)
	if !ready {
		require.NoErrorf(t, lastErr, "%s at %s:%s did not become ready", source.Engine, source.Host, source.Port)
	}
}

// requireBackendStorageReady waits until the analytical cluster can place a
// replica. The all-in-one images' health check does not wait for a backend that
// can accept one: the backend reports its disks in a later, periodic message,
// and a table created in between fails with "Failed to find enough backend ...
// hdd disks count={}".
func requireBackendStorageReady(ctx context.Context, t *testing.T, source EngineSource) {
	t.Helper()

	// lastState carries the last observed backend row set or query error, so a
	// timeout reports what the cluster looked like instead of just the deadline.
	var lastState string
	ready := assert.Eventually(t, func() bool {
		queryCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		storageReady, state, err := source.reportedBackendStorage(queryCtx)
		if err != nil {
			lastState = err.Error()
			return false
		}
		lastState = state
		return storageReady
	}, 90*time.Second, time.Second)
	if !ready {
		if lastState == "" {
			lastState = "no backend rows"
		}
		require.Failf(t, "no reported backend storage",
			"%s at %s:%s did not list an alive backend with reported storage within %s: %s",
			source.Engine, source.Host, source.Port, 90*time.Second, lastState)
	}
}

// reportedBackendStorage reports whether SHOW BACKENDS lists an alive backend
// whose disks the FE has accepted, and describes what it saw. A backend that has
// registered but not yet reported its disks has a zero total capacity, which is
// the state that makes replica allocation fail.
func (s EngineSource) reportedBackendStorage(ctx context.Context) (bool, string, error) {
	db, err := s.open("")
	if err != nil {
		return false, "", err
	}
	defer db.Close()

	rows, err := db.QueryContext(ctx, "SHOW BACKENDS")
	if err != nil {
		return false, "", err
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		return false, "", err
	}
	values := make([]sql.NullString, len(columns))
	targets := make([]any, len(values))
	for i := range values {
		targets[i] = &values[i]
	}
	var observed []string
	for rows.Next() {
		if err := rows.Scan(targets...); err != nil {
			return false, "", err
		}
		observed = append(observed, fmt.Sprintf("alive=%t totalCapacity=%q",
			strings.EqualFold(columnValue(columns, values, "Alive"), "true"),
			columnValue(columns, values, "TotalCapacity")))
		if backendRowReady(columns, values) {
			return true, strings.Join(observed, "; "), nil
		}
	}
	if err := rows.Err(); err != nil {
		return false, "", err
	}
	return false, strings.Join(observed, "; "), nil
}

// backendRowReady reports whether one SHOW BACKENDS row is a backend the FE can
// place a replica on: alive, with its disks reported.
func backendRowReady(columns []string, row []sql.NullString) bool {
	return strings.EqualFold(columnValue(columns, row, "Alive"), "true") &&
		backendCapacityIsReported(columnValue(columns, row, "TotalCapacity"))
}

// columnValue reads one column of a SHOW BACKENDS row by header name: the
// engines order and spell the columns differently across versions.
func columnValue(columns []string, row []sql.NullString, name string) string {
	for i, column := range columns {
		if strings.EqualFold(column, name) {
			return row[i].String
		}
	}
	return ""
}

// backendCapacityIsReported distinguishes a reported capacity ("1006.854 GB",
// "1.000 B") from the placeholder a backend shows before its disk report
// ("0.000 "); only the number matters, not the unit.
func backendCapacityIsReported(value string) bool {
	fields := strings.Fields(value)
	if len(fields) == 0 {
		return false
	}
	amount, err := strconv.ParseFloat(fields[0], 64)
	return err == nil && amount > 0
}

// Ping verifies the source accepts a connection and a login.
func (s EngineSource) Ping(ctx context.Context) error {
	db, err := s.open("")
	if err != nil {
		return err
	}
	defer db.Close()
	// A native ClickHouse ping only proves the server answered the handshake, and
	// the server accepts connections before it serves queries, so the readiness
	// wait runs a real statement — the same thing the driver's own Ping does.
	if s.Engine == storepb.Engine_CLICKHOUSE {
		var one uint8
		return db.QueryRowContext(ctx, "SELECT 1").Scan(&one)
	}
	return db.PingContext(ctx)
}

// Exec runs one statement against database. An empty database uses the image
// default; use "master" for CREATE/DROP DATABASE on SQL Server.
func (s EngineSource) Exec(ctx context.Context, database, statement string) error {
	db, err := s.open(database)
	if err != nil {
		return err
	}
	defer db.Close()

	if _, err := db.ExecContext(ctx, statement); err != nil {
		return errors.Wrapf(err, "execute statement against database %q", database)
	}
	return nil
}

// ExecStatements runs several statements on one connection, so a SET that a
// statement depends on (SQL Server's QUOTED_IDENTIFIER for CREATE VIEW, for
// example) survives to the next statement.
func (s EngineSource) ExecStatements(ctx context.Context, database string, statements ...string) error {
	db, err := s.open(database)
	if err != nil {
		return err
	}
	defer db.Close()

	conn, err := db.Conn(ctx)
	if err != nil {
		return errors.Wrap(err, "open source connection")
	}
	defer conn.Close()

	for _, statement := range statements {
		if _, err := conn.ExecContext(ctx, statement); err != nil {
			return errors.Wrapf(err, "execute statement against database %q", database)
		}
	}
	return nil
}

// CreateDatabase creates the named database so the conformance fixture has its
// own container. It is a no-op when the database already exists.
func (s EngineSource) CreateDatabase(ctx context.Context, name string) error {
	switch s.Engine {
	case storepb.Engine_MYSQL, storepb.Engine_MARIADB, storepb.Engine_TIDB,
		storepb.Engine_STARROCKS, storepb.Engine_DORIS, storepb.Engine_CLICKHOUSE:
		return s.Exec(ctx, "", "CREATE DATABASE IF NOT EXISTS "+quoteMySQLIdentifier(name))
	case storepb.Engine_POSTGRES:
		return s.createPostgresDatabase(ctx, name)
	case storepb.Engine_MSSQL:
		return s.createMSSQLDatabase(ctx, name)
	case storepb.Engine_HIVE:
		return s.Exec(ctx, "", "CREATE DATABASE IF NOT EXISTS "+quoteMySQLIdentifier(name))
	default:
		return errors.Errorf("engine %s has no standalone database creation", s.Engine)
	}
}

func (s EngineSource) createPostgresDatabase(ctx context.Context, name string) error {
	db, err := s.open("")
	if err != nil {
		return err
	}
	defer db.Close()

	var exists bool
	if err := db.QueryRowContext(ctx,
		"SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname = $1)", name,
	).Scan(&exists); err != nil {
		return errors.Wrap(err, "read database inventory")
	}
	if exists {
		return nil
	}
	_, err = db.ExecContext(ctx, "CREATE DATABASE "+quotePostgresIdentifier(name))
	return errors.Wrapf(err, "create database %q", name)
}

func (s EngineSource) createMSSQLDatabase(ctx context.Context, name string) error {
	db, err := s.open("master")
	if err != nil {
		return err
	}
	defer db.Close()

	var exists int
	if err := db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM sys.databases WHERE name = @p1", name,
	).Scan(&exists); err != nil {
		return errors.Wrap(err, "read database inventory")
	}
	if exists > 0 {
		return nil
	}
	_, err = db.ExecContext(ctx, "CREATE DATABASE "+quoteMSSQLIdentifier(name))
	return errors.Wrapf(err, "create database %q", name)
}

// DropDatabase removes the fixture database, disconnecting any connection the
// server still holds.
func (s EngineSource) DropDatabase(ctx context.Context, name string) error {
	switch s.Engine {
	case storepb.Engine_MYSQL, storepb.Engine_MARIADB, storepb.Engine_TIDB,
		storepb.Engine_STARROCKS, storepb.Engine_DORIS, storepb.Engine_CLICKHOUSE:
		return s.Exec(ctx, "", "DROP DATABASE IF EXISTS "+quoteMySQLIdentifier(name))
	case storepb.Engine_POSTGRES:
		return s.dropPostgresDatabase(ctx, name)
	case storepb.Engine_MSSQL:
		return s.dropMSSQLDatabase(ctx, name)
	case storepb.Engine_HIVE:
		// CASCADE is required to drop a database that still holds tables, which is
		// exactly the state a scenario leaves it in.
		return s.Exec(ctx, "", "DROP DATABASE IF EXISTS "+quoteMySQLIdentifier(name)+" CASCADE")
	default:
		return errors.Errorf("engine %s has no standalone database drop", s.Engine)
	}
}

func (s EngineSource) dropPostgresDatabase(ctx context.Context, name string) error {
	db, err := s.open("")
	if err != nil {
		return err
	}
	defer db.Close()

	drop := "DROP DATABASE IF EXISTS " + quotePostgresIdentifier(name)
	var lastErr error
	deadline := time.Now().Add(transientSyncRetryWindow)
	for {
		if _, err := db.ExecContext(ctx, `
SELECT pg_terminate_backend(pid)
FROM pg_stat_activity
WHERE datname = $1 AND pid <> pg_backend_pid();
`, name); err != nil {
			return errors.Wrapf(err, "disconnect remaining connections to database %q", name)
		}
		_, lastErr = db.ExecContext(ctx, drop)
		if lastErr == nil || !strings.Contains(lastErr.Error(), "is being accessed by other users") || time.Now().After(deadline) {
			return errors.Wrapf(lastErr, "drop database %q", name)
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func (s EngineSource) dropMSSQLDatabase(ctx context.Context, name string) error {
	quoted := quoteMSSQLIdentifier(name)
	statement := fmt.Sprintf(`
IF DB_ID(N'%s') IS NOT NULL
BEGIN
  ALTER DATABASE %s SET SINGLE_USER WITH ROLLBACK IMMEDIATE;
  DROP DATABASE %s;
END`, quoteMSSQLStringLiteral(name), quoted, quoted)
	return s.Exec(ctx, "master", statement)
}

func (s EngineSource) open(database string) (*sql.DB, error) {
	switch s.Engine {
	case storepb.Engine_MSSQL:
		query := url.Values{}
		// The throwaway container's certificate is not trusted by the test host, and
		// the scenario tests the product's metadata behavior, not TLS.
		query.Set("encrypt", "disable")
		if database != "" {
			query.Set("database", database)
		}
		u := url.URL{
			Scheme:   "sqlserver",
			User:     url.UserPassword(s.User, s.Password),
			Host:     net.JoinHostPort(s.Host, s.Port),
			RawQuery: query.Encode(),
		}
		return sql.Open("sqlserver", u.String())
	case storepb.Engine_MYSQL, storepb.Engine_MARIADB, storepb.Engine_TIDB,
		storepb.Engine_STARROCKS, storepb.Engine_DORIS:
		config := mysql.NewConfig()
		config.User = s.User
		config.Passwd = s.Password
		config.Net = "tcp"
		config.Addr = net.JoinHostPort(s.Host, s.Port)
		config.DBName = database
		config.MultiStatements = true
		config.ParseTime = true
		return sql.Open("mysql", config.FormatDSN())
	case storepb.Engine_HIVE:
		return sql.Open("hive", s.hiveDSN(database))
	case storepb.Engine_POSTGRES:
		return sql.Open("pgx", s.postgresSourceDSN(database))
	case storepb.Engine_CLICKHOUSE:
		return sql.Open("clickhouse", clickhouseDSN(s.Host, s.Port, database, s.User, s.Password))
	default:
		return nil, errors.Errorf("engine %s has no standalone source connection", s.Engine)
	}
}

// clickhouseDSN builds the native-protocol DSN for a ClickHouse source. ClickHouse
// has no schema level, so the database is the path segment; an empty one leaves
// the server's default database.
func clickhouseDSN(host, port, database, user, password string) string {
	u := url.URL{
		Scheme: "clickhouse",
		User:   url.UserPassword(user, password),
		Host:   net.JoinHostPort(host, port),
	}
	if database != "" {
		u.Path = "/" + database
	}
	return u.String()
}

// hiveDSN builds the connection string gohive's database/sql driver parses. The
// plain SASL exchange is the one a HiveServer2 answering without Kerberos takes;
// a deployment that needs another mechanism sets it here.
func (s EngineSource) hiveDSN(database string) string {
	query := url.Values{}
	query.Set("auth", "NONE")
	u := url.URL{
		Scheme:   "hive",
		User:     url.UserPassword(s.User, s.Password),
		Host:     net.JoinHostPort(s.Host, s.Port),
		RawQuery: query.Encode(),
	}
	// gohive's DSN parser requires a database, so an empty one means Hive's own
	// default rather than no path at all.
	if database == "" {
		database = "default"
	}
	u.Path = "/" + database
	return u.String()
}

// postgresSourceDSN builds a DSN from this source's own credentials. The
// package-level postgresDSN reads the harness environment instead, which is the
// metadata PostgreSQL rather than a source started for one scenario.
func (s EngineSource) postgresSourceDSN(database string) string {
	if database == "" {
		database = "postgres"
	}
	query := url.Values{}
	query.Set("sslmode", "disable")
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(s.User, s.Password),
		Host:     net.JoinHostPort(s.Host, s.Port),
		Path:     "/" + database,
		RawQuery: query.Encode(),
	}
	return u.String()
}

// EngineDataSource builds one data source for an engine instance. The suffix is
// the resource name the product uses for that kind.
func EngineDataSource(instanceID string, source EngineSource, kind v1pb.DataSourceType) *v1pb.DataSource {
	suffix := "admin"
	if kind == v1pb.DataSourceType_READ_ONLY {
		suffix = "readonly"
	}
	return &v1pb.DataSource{
		Name:     common.FormatDataSource(instanceID, suffix),
		Type:     kind,
		Username: source.User,
		Password: source.Password,
		Host:     source.Host,
		Port:     source.Port,
		Database: source.Database,
	}
}

func quoteMSSQLIdentifier(name string) string {
	return "[" + strings.ReplaceAll(name, "]", "]]") + "]"
}

func quoteMSSQLStringLiteral(value string) string {
	return strings.ReplaceAll(value, "'", "''")
}

func quoteMySQLIdentifier(name string) string {
	return "`" + strings.ReplaceAll(name, "`", "``") + "`"
}
