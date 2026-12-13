// Package clickhouse is the plugin for the ClickHouse driver.
//
// ClickHouse addresses objects as database.table, so this driver follows the
// MySQL family: the database is the metadata layer's database and the schema
// segment of an object's GUID is empty. That is what lets the OpenLineage
// resolver, the data-quality target resolver and the lineage analysis context
// work for it once their engine lists name it.
package clickhouse

import (
	"context"
	"crypto/tls"
	"database/sql"
	"net"
	"strings"
	"time"

	clickhouse "github.com/ClickHouse/clickhouse-go/v2"
	"github.com/pkg/errors"
	"go.uber.org/multierr"
	"golang.org/x/crypto/ssh"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/db"
	"github.com/Ranxy/metaxisdata/backend/plugin/db/util"
)

var (
	_ db.Driver                 = (*Driver)(nil)
	_ db.ObjectDefinitionReader = (*Driver)(nil)
	_ db.ReadOnlyQueryer        = (*Driver)(nil)
)

// protocolParam is the extra-connection-parameter that selects the wire
// protocol. Native TCP is the default because a ClickHouse server always
// exposes it; HTTP is opt-in, for a deployment that fronts ClickHouse with a
// proxy or terminates TLS at a gateway.
const protocolParam = "protocol"

// defaultMaxExecutionTime bounds one server-side statement, in seconds. The
// server default is unlimited, so a catalog read against a pathological schema
// could otherwise hold a connection until the client gives up.
const defaultMaxExecutionTime = 300

func init() {
	db.Register(storepb.Engine_CLICKHOUSE, newDriver)
}

// Driver is the ClickHouse driver.
type Driver struct {
	db           *sql.DB
	databaseName string
	sshClient    *ssh.Client
}

func newDriver() db.Driver {
	return &Driver{}
}

// Open opens a ClickHouse driver.
//
// The connection is not verified here: a server that is down, a rejected login
// and a database that does not exist all surface on the first statement. Ping
// runs one, which is what the "test connection" path relies on.
func (d *Driver) Open(ctx context.Context, _ storepb.Engine, connCfg db.ConnectionConfig) (db.Driver, error) {
	opts, sshClient, err := buildOptions(ctx, connCfg)
	if err != nil {
		return nil, err
	}
	// OpenDB cannot fail: it builds a database/sql handle around the client and
	// defers every connection decision to the first query. The options are
	// validated here, which is where a bad protocol or TLS material is caught.
	db := clickhouse.OpenDB(opts)
	db.SetMaxOpenConns(50)
	db.SetMaxIdleConns(15)
	db.SetConnMaxLifetime(2 * time.Hour)

	d.db = db
	d.databaseName = databaseName(connCfg)
	if sshClient != nil {
		d.sshClient = sshClient
	}
	return d, nil
}

// buildOptions translates the platform's data source into the client options.
// It returns the SSH client alongside them because the caller owns its lifetime.
func buildOptions(ctx context.Context, connCfg db.ConnectionConfig) (*clickhouse.Options, *ssh.Client, error) {
	ds := connCfg.DataSource
	if ds == nil {
		return nil, nil, errors.New("data source must be set")
	}
	params := ds.GetExtraConnectionParameters()
	opts := &clickhouse.Options{
		Addr: []string{net.JoinHostPort(ds.GetHost(), ds.GetPort())},
		Auth: clickhouse.Auth{
			Database: databaseName(connCfg),
			Username: ds.GetUsername(),
			Password: connCfg.Password,
		},
		Settings:    make(clickhouse.Settings, len(params)+1),
		DialTimeout: 10 * time.Second,
	}

	for key, value := range params {
		if key == protocolParam {
			continue
		}
		// clickhouse-go sends a setting as the string spelling of its value on
		// both transports: Settings.Encode in lib/proto writes
		// fmt.Sprint(Setting.Value), and the HTTP transport sets it as a query
		// parameter the same way. The operator's text is therefore what the
		// server reads, and a numeric setting accepts it — log_comment takes
		// "123" exactly as it takes int64(123) — so the value is passed through
		// unconverted.
		opts.Settings[key] = value
	}
	if _, ok := opts.Settings["max_execution_time"]; !ok {
		opts.Settings["max_execution_time"] = defaultMaxExecutionTime
	}

	protocol := strings.ToLower(strings.TrimSpace(params[protocolParam]))
	switch protocol {
	case "", "native", "tcp":
		opts.Protocol = clickhouse.Native
	case "http", "https":
		opts.Protocol = clickhouse.HTTP
	default:
		return nil, nil, errors.Errorf("unknown %s %q: use native, http or https", protocolParam, params[protocolParam])
	}

	tlsCfg, err := util.GetTLSConfig(ds)
	if err != nil {
		return nil, nil, errors.Wrap(err, "failed to build the TLS config")
	}
	if protocol == "https" && tlsCfg == nil {
		// The driver picks HTTPS over HTTP by the presence of a TLS config, so a nil one
		// would dial `protocol=https` in the clear — credentials included, while the operator
		// believed the connection was encrypted. The scheme therefore brings its own config,
		// which verifies the server against the system roots; a deployment with a private CA
		// states it through `use_ssl`, whose config wins.
		tlsCfg = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	opts.TLS = tlsCfg

	var sshClient *ssh.Client
	if ds.GetSshHost() != "" {
		sshClient, err = util.GetSSHClient(ctx, ds)
		if err != nil {
			return nil, nil, err
		}
		// The bastion reaches the server at the address it knows, so the
		// tunnelled dial ignores the address the client would have used.
		target := net.JoinHostPort(ds.GetHost(), ds.GetPort())
		dial := func(dialCtx context.Context, network, addr string) (net.Conn, error) {
			return util.DialThroughTunnel(dialCtx, sshClient, network, addr)
		}
		if opts.Protocol == clickhouse.Native && opts.TLS != nil {
			// clickhouse-go's native dial takes its Options.DialContext branch
			// before it looks at Options.TLS (see `dial` in conn.go), so the
			// library never encrypts a connection this driver opened through the
			// tunnel: the password and every query would travel in clear text
			// from the bastion to the server while the operator believed use_ssl
			// made the connection private. The driver therefore wraps the tunnel
			// connection in TLS itself (tunnelDial), and clears Options.TLS since
			// a TLS config the library ignores would tell the next reader that
			// the library encrypts this branch.
			//
			// The HTTP transport has no such gap: dialHttp hands Options.TLS to
			// http.Transport.TLSClientConfig and also wraps DialContext, so both
			// apply there and wrapping it here as well would encrypt twice.
			cfg := opts.TLS
			if cfg.ServerName == "" {
				// The tunnelled dial is addressed to the bastion's view of the
				// server, so a handshake that trusted the dial address would
				// verify the certificate against the wrong host.
				cfg.ServerName = ds.GetHost()
			}
			opts.DialContext = tunnelDial(dial, target, cfg)
			opts.TLS = nil
		} else {
			opts.DialContext = tunnelDial(dial, target, nil)
		}
	}
	return opts, sshClient, nil
}

// dialThroughTunnelFunc is util.DialThroughTunnel's signature.
type dialThroughTunnelFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// tunnelDial returns the DialContext clickhouse-go uses for a tunnelled
// connection. When cfg is non-nil the tunnel connection is wrapped in TLS here,
// because the library does not do it for this branch: the native dial switches
// on Options.DialContext before it considers Options.TLS. A failed handshake
// closes the tunnel connection, which is an SSH channel the bastion counts
// against its session limit.
func tunnelDial(dial dialThroughTunnelFunc, target string, cfg *tls.Config) func(ctx context.Context, _ string) (net.Conn, error) {
	return func(ctx context.Context, _ string) (net.Conn, error) {
		raw, err := dial(ctx, "tcp", target)
		if err != nil {
			return nil, err
		}
		if cfg == nil {
			return raw, nil
		}
		conn := tls.Client(raw, cfg)
		if err := conn.HandshakeContext(ctx); err != nil {
			_ = raw.Close()
			return nil, errors.Wrapf(err, "failed to complete the TLS handshake with %s through the SSH tunnel", target)
		}
		return conn, nil
	}
}

// Ping runs one statement instead of leaning on the protocol's ping. The native
// ping only proves the server answers; a data source that names a database the
// server does not have fails on the first real statement with UNKNOWN_DATABASE,
// so a ping that reported success for it would be a lie.
func (d *Driver) Ping(ctx context.Context) error {
	var one uint8
	return d.db.QueryRowContext(ctx, "SELECT 1").Scan(&one)
}

// GetDB gets the database.
func (d *Driver) GetDB() *sql.DB {
	return d.db
}

// Close closes the driver.
func (d *Driver) Close(context.Context) error {
	var err error
	if d.db != nil {
		err = multierr.Append(err, d.db.Close())
		d.db = nil
	}
	if d.sshClient != nil {
		err = multierr.Append(err, d.sshClient.Close())
		d.sshClient = nil
	}
	return err
}

// getVersion gets the server version as the server spells it.
func (d *Driver) getVersion(ctx context.Context) (string, error) {
	const query = "SELECT version()"
	var version string
	if err := d.db.QueryRowContext(ctx, query).Scan(&version); err != nil {
		return "", util.FormatErrorWithQuery(err, query)
	}
	return version, nil
}

// databaseName resolves the database the connection is scoped to. A schema sync
// opens the driver per database, so the connection context wins; the data
// source's own value is the instance-level fallback.
func databaseName(connCfg db.ConnectionConfig) string {
	if name := connCfg.ConnectionContext.DatabaseName; name != "" {
		return name
	}
	return connCfg.DataSource.GetDatabase()
}

// systemDatabase reports whether name is one of the server's own catalogs.
//
// Both names are compared exactly, because a database name is case-sensitive
// like every other ClickHouse identifier: `CREATE DATABASE System` and
// `CREATE DATABASE Information_Schema` both succeed, and the user's database
// then sits beside the server's. Folding case here would silently drop the
// user's database from the instance sync. The information schema is published
// under two spellings (`information_schema` and `INFORMATION_SCHEMA`), so both
// are listed. `system` is excluded by name rather than by engine: 22 of its
// objects are ordinary MergeTree tables, so their engine cannot tell them from
// a user's table.
func systemDatabase(name string) bool {
	return name == "system" || name == "information_schema" || name == "INFORMATION_SCHEMA"
}

// quoteIdentifier quotes one identifier with backticks, which ClickHouse accepts
// and which the rest of the MySQL-wire family already uses.
func quoteIdentifier(name string) string {
	return "`" + strings.ReplaceAll(name, "`", "``") + "`"
}

// sanitizeNUL removes U+0000 from a catalog string. The metadata store writes
// these values as JSONB, and PostgreSQL rejects `\u0000` outright, so one
// NUL-terminated comment would fail the whole database's sync.
func sanitizeNUL(s string) string {
	if !strings.ContainsRune(s, 0) {
		return s
	}
	return strings.ReplaceAll(s, "\x00", "")
}

// splitKeyExpressions splits a ClickHouse key expression list at its own top-level
// commas. A sorting key is a list of expressions ("id, toDate(ts)"), so a plain
// comma split would cut a function call in half and store two keys the server
// never had.
func splitKeyExpressions(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	var (
		parts   []string
		depth   int
		quote   rune
		escaped bool
		start   int
	)
	for i, r := range s {
		if quote != 0 {
			switch {
			case escaped:
				escaped = false
			case r == '\\':
				// ClickHouse escapes a quote inside a quoted literal with a
				// backslash (concat('it\'s, x')), so the character after one
				// belongs to the literal rather than ending it.
				escaped = true
			case r == quote:
				quote = 0
			default:
				// Any other character inside the literal is part of it.
			}
			continue
		}
		switch r {
		case '\'', '"', '`':
			quote = r
		case '(', '[':
			depth++
		case ')', ']':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		default:
			// An ordinary character opens nothing, closes nothing and separates
			// nothing.
		}
	}
	return append(parts, strings.TrimSpace(s[start:]))
}
