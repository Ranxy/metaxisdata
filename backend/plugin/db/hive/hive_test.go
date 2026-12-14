package hive

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/plugin/db"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// pingDriver answers Ping with one fixed error, so a refused session open can be
// rendered without a server.
type pingDriver struct{ err error }

func (d *pingDriver) Open(string) (driver.Conn, error) {
	return &pingConn{err: d.err}, nil
}

type pingConn struct{ err error }

func (*pingConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("prepare is not supported by the fake driver")
}

func (*pingConn) Close() error { return nil }

func (*pingConn) Begin() (driver.Tx, error) {
	return nil, errors.New("Hive has no client transaction")
}

func (c *pingConn) Ping(context.Context) error { return c.err }

// pingDriverFor opens a Hive driver over a session open that fails with err.
func pingDriverFor(t *testing.T, err error) *Driver {
	t.Helper()

	name := fmt.Sprintf("hive-ping-%s-%d", t.Name(), fakeHiveSequence.Add(1))
	sql.Register(name, &pingDriver{err: err})
	database, openErr := sql.Open(name, "")
	require.NoError(t, openErr)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	return &Driver{db: database}
}

// TestPingRendersTheServerMessage pins what a failed test connection shows. gohive
// renders a refused session open as the TStatus struct with its string fields as
// pointer addresses, so the raw error told a user nothing — the defect this branch
// records in .agents/docs/gohive-upstream-defects.md — while a failed statement was
// already rendered from the server's own message.
func TestPingRendersTheServerMessage(t *testing.T) {
	t.Parallel()

	driver := pingDriverFor(t, fakeServerError{
		error:     errors.New("gohive connect: Error while executing query: TStatus({StatusCode:ERROR_STATUS SqlState:0xc0001a2b3c})"),
		Message:   "Database does not exist: no_such_db",
		ErrorCode: errDatabaseNotExist,
	})

	err := driver.Ping(context.Background())
	require.ErrorContains(t, err, "Database does not exist: no_such_db")
	require.ErrorContains(t, err, "10072")
	require.NotContains(t, err.Error(), "TStatus")
	require.NotContains(t, err.Error(), "0xc000")
}

// TestPingKeepsAnErrorWithoutAServerStatus pins that a failure the server did not
// describe — an unreachable host, a refused connection — reaches the caller as
// gohive reported it rather than being swallowed by the rendering.
func TestPingKeepsAnErrorWithoutAServerStatus(t *testing.T) {
	t.Parallel()

	driver := pingDriverFor(t, errors.New("gohive connect: dial tcp 192.0.2.1:10000: connect: connection refused"))
	require.EqualError(t, driver.Ping(context.Background()), "gohive connect: dial tcp 192.0.2.1:10000: connect: connection refused")
}

// TestRegistersTheHiveEngine pins that the package claims the engine the server
// stores on an instance: db.Open resolves the driver through that registration, and
// an unregistered engine fails creation with "unknown driver".
func TestRegistersTheHiveEngine(t *testing.T) {
	t.Parallel()

	driver, err := db.Open(context.Background(), storepb.Engine_HIVE, db.ConnectionConfig{
		DataSource:        &storepb.DataSource{Id: "admin", Host: "192.0.2.1", Port: "10000", Username: "hive"},
		ConnectionContext: db.ConnectionContext{DatabaseName: "default"},
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, driver.Close(context.Background())) })
	require.IsType(t, &Driver{}, driver)

	// Open must not reach the server: the address above is TEST-NET-1 and nothing
	// answers on it. A validation (Ping) is the caller's separate round trip.
	require.NotNil(t, driver.GetDB())
}

// TestQueryReadOnlyRefusesBoundArguments pins the guard's position: Hive would
// receive the placeholders themselves, so a bound argument is refused before any
// statement runs. A zero-value driver has no connection, so reaching the query would
// panic rather than fail.
func TestQueryReadOnlyRefusesBoundArguments(t *testing.T) {
	t.Parallel()

	driver := &Driver{}
	_, err := driver.QueryReadOnly(context.Background(), "SELECT ?", []any{1}, db.QueryOptions{})
	require.ErrorContains(t, err, "does not support bound query parameters")
}
