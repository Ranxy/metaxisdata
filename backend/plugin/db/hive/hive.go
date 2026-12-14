// Package hive is the Apache Hive driver. It reaches HiveServer2 over the Thrift
// TCLIService protocol through github.com/beltran/gohive/v2, which implements
// database/sql, so the shared query helpers apply unchanged.
//
// Three properties of the server shape this package, and none of them is visible
// from the code around it:
//
//   - Hive 4.0 answers no information_schema. A schema sync reads SHOW DATABASES,
//     SHOW TABLES and one DESCRIBE FORMATTED per object instead of catalog views,
//     so it costs one round trip per object.
//   - A HiveServer2 session is a server-side object and every *sql.DB connection
//     is one session, so the pool stays small.
//   - There is no client transaction: HiveServer2 4.0 refuses BEGIN, so the shared
//     RunReadOnlyQuery cannot run on this engine and QueryReadOnly runs its single
//     statement without one.
//
// Kerberos authentication needs gohive built with the kerberos tag, which pulls
// in a C library; this package passes the authentication mechanism through and
// does not require it.
package hive

import (
	"context"
	"database/sql"
	"strings"

	"github.com/beltran/gohive/v2"
	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/plugin/db"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

const (
	// defaultPort is the port HiveServer2 listens on unless the data source names
	// another one.
	defaultPort = 10000
	// defaultDatabase is the database a driver opened without one reads, matching
	// Hive's own default.
	defaultDatabase = "default"
	// maxOpenConnections keeps the session count small: the server holds each
	// session's resources until it closes and does not serve many concurrent
	// sessions well. The sync's per-object reads also run on this pool.
	maxOpenConnections = 5
	maxIdleConnections = 2
)

var _ db.Driver = (*Driver)(nil)

func init() {
	db.Register(storepb.Engine_HIVE, newDriver)
}

// Driver is the Hive driver: a pool of HiveServer2 sessions bound to one database.
type Driver struct {
	db           *sql.DB
	databaseName string
}

func newDriver() db.Driver {
	return &Driver{}
}

// Open opens a driver for the data source without reaching the server: database/sql
// dials lazily, so Ping is the only round trip a caller can rely on. That is what
// a data source validation expects.
func (d *Driver) Open(_ context.Context, _ storepb.Engine, connCfg db.ConnectionConfig) (db.Driver, error) {
	config, err := connectionConfig(connCfg)
	if err != nil {
		return nil, err
	}
	database := sql.OpenDB(gohive.NewConnector(config))
	database.SetMaxOpenConns(maxOpenConnections)
	database.SetMaxIdleConns(maxIdleConnections)
	// An idle session costs the server little and the client nothing worth
	// recycling, so connections stay for the life of the driver.
	database.SetConnMaxLifetime(0)

	d.db = database
	d.databaseName = connCfg.ConnectionContext.DatabaseName
	return d, nil
}

// Close closes the session pool.
func (d *Driver) Close(context.Context) error {
	return d.db.Close()
}

// Ping reaches the server. A refused session open carries gohive's rendering of the
// status — pointer addresses instead of the server's message — exactly as a failed
// statement does, so the error is rendered the same way a statement's is.
func (d *Driver) Ping(ctx context.Context) error {
	if err := d.db.PingContext(ctx); err != nil {
		return formatConnectError(err)
	}
	return nil
}

// GetDB returns the underlying handle.
func (d *Driver) GetDB() *sql.DB {
	return d.db
}

// getVersion reads the server version. Hive renders "4.0.1 <commit>", and the
// release number is the first token.
func (d *Driver) getVersion(ctx context.Context) (string, error) {
	const query = "SELECT version()"
	var rawVersion string
	if err := d.db.QueryRowContext(ctx, query).Scan(&rawVersion); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", common.FormatDBErrorEmptyRowWithQuery(query)
		}
		return "", formatQueryError(query, err)
	}
	version, _, _ := strings.Cut(rawVersion, " ")
	return version, nil
}
