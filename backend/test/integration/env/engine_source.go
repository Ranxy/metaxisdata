package env

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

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

// mssqlSAPassword is a test-only credential for the throwaway container. It is
// not a secret and never reaches a deployment.
const (
	mssqlSAUser     = "sa"
	mssqlSAPassword = "Integration!Passw0rd"
)

// EngineSource is the source database one engine conformance scenario runs
// against. Host and Port are always set; User, Password and Database carry the
// image defaults unless the environment overrides them.
type EngineSource struct {
	Engine   storepb.Engine
	Host     string
	Port     string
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
		requireMSSQLReady(ctx, t, source)
		return source
	}

	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image: mssqlImage,
			Env: map[string]string{
				"ACCEPT_EULA":       "Y",
				"MSSQL_SA_PASSWORD": mssqlSAPassword,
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
	requireMSSQLReady(ctx, t, source)
	return source
}

func requireMSSQLReady(ctx context.Context, t *testing.T, source EngineSource) {
	t.Helper()

	var lastErr error
	ready := assert.Eventually(t, func() bool {
		lastErr = source.Ping(ctx)
		return lastErr == nil
	}, 90*time.Second, time.Second)
	if !ready {
		require.NoErrorf(t, lastErr, "SQL Server at %s:%s did not become ready", source.Host, source.Port)
	}
}

// Ping verifies the source accepts a connection and a login.
func (s EngineSource) Ping(ctx context.Context) error {
	db, err := s.open("")
	if err != nil {
		return err
	}
	defer db.Close()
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
	if s.Engine != storepb.Engine_MSSQL {
		return nil, errors.Errorf("engine %s has no standalone source connection", s.Engine)
	}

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
