package clickhouse

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	clickhouse "github.com/ClickHouse/clickhouse-go/v2"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/db"
)

// The server's own catalogs have to be excluded by name: 22 objects under
// `system` are ordinary MergeTree tables, so the engine cannot tell them from a
// user's, and a login may see information_schema spelled either way.
func TestSystemDatabase(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"system", "SYSTEM", "information_schema", "INFORMATION_SCHEMA"} {
		assert.True(t, systemDatabase(name), "%s is the server's", name)
	}
	for _, name := range []string{"default", "acc", "system_logs", "information"} {
		assert.False(t, systemDatabase(name), "%s is a user database", name)
	}
}

// A sorting key is a list of expressions, so a plain comma split would cut a
// function call in half and store two keys the server never had.
func TestSplitKeyExpressions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"id", []string{"id"}},
		{"id, uid", []string{"id", "uid"}},
		{"toDate(ts), id", []string{"toDate(ts)", "id"}},
		{"tuple(a, b), c", []string{"tuple(a, b)", "c"}},
		{"cityHash64(a, b), toStartOfDay(ts)", []string{"cityHash64(a, b)", "toStartOfDay(ts)"}},
		{"arrayJoin([1, 2])", []string{"arrayJoin([1, 2])"}},
		{"concat('a,b', c)", []string{"concat('a,b', c)"}},
		{"`odd,name`", []string{"`odd,name`"}},
	}
	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, splitKeyExpressions(tc.in))
		})
	}
}

// A column's default and its generation are different facts, and ClickHouse
// reports both through column_default: only `extra` says which one it is. Reading
// it wrong would show a MATERIALIZED column as a column with a default.
func TestNewColumnMetadata(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		defaultVal sql.NullString
		nullable   bool
		extra      string
		wantKind   storepb.GenerationMetadata_Type
		wantExpr   string
		wantDeft   string
	}{
		{name: "plain", extra: ""},
		{name: "default", defaultVal: sql.NullString{String: "'x'", Valid: true}, extra: "DEFAULT_GENERATED", wantDeft: "'x'"},
		{name: "default function", defaultVal: sql.NullString{String: "now()", Valid: true}, extra: "DEFAULT_GENERATED", wantDeft: "now()"},
		{name: "materialized", defaultVal: sql.NullString{String: "1", Valid: true}, extra: "STORED GENERATED", wantKind: storepb.GenerationMetadata_TYPE_STORED, wantExpr: "1"},
		{name: "alias", defaultVal: sql.NullString{String: "id * 2", Valid: true}, extra: "VIRTUAL GENERATED", wantKind: storepb.GenerationMetadata_TYPE_VIRTUAL, wantExpr: "id * 2"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			column := newColumnMetadata("c", 3, tc.defaultVal, tc.nullable, "Nullable(String)", "", tc.extra)
			require.Equal(t, "c", column.GetName())
			require.Equal(t, int32(3), column.GetPosition())
			require.Equal(t, "Nullable(String)", column.GetType())
			require.Equal(t, tc.wantDeft, column.GetDefault())
			if tc.wantKind == storepb.GenerationMetadata_TYPE_UNSPECIFIED {
				require.Nil(t, column.GetGeneration())
				return
			}
			require.NotNil(t, column.GetGeneration())
			require.Equal(t, tc.wantKind, column.GetGeneration().GetType())
			require.Equal(t, tc.wantExpr, column.GetGeneration().GetExpression())
		})
	}
}

// A ClickHouse setting has a declared type and rejects a string spelling for a
// numeric setting, so the parameter's value is converted where it can be.
func TestSettingValue(t *testing.T) {
	t.Parallel()

	require.Equal(t, int64(300), settingValue("300"))
	require.Equal(t, int64(-1), settingValue(" -1 "))
	require.Equal(t, 0.5, settingValue("0.5"))
	require.Equal(t, true, settingValue("true"))
	require.Equal(t, false, settingValue("false"))
	require.Equal(t, "system", settingValue("system"))
}

// SyncDBSchema's contract asks a missing database to be reported as not-found, so
// a caller mirroring the target's inventory can tell a dropped database from a
// permission or connectivity failure.
func TestDatabaseNotExistError(t *testing.T) {
	t.Parallel()

	require.NoError(t, databaseNotExistError("db", nil))

	dropped := databaseNotExistError("db", &clickhouse.Exception{Code: unknownDatabase, Message: "Database db does not exist"})
	require.Equal(t, common.NotFound, common.ErrorCode(dropped))

	// Any other failure keeps its own identity: a permission error must not read
	// as "the database was dropped".
	denied := errors.New("access denied")
	require.Equal(t, denied, databaseNotExistError("db", denied))

	// Wrapped exceptions are still recognized.
	wrapped := databaseNotExistError("db", errors.Wrap(&clickhouse.Exception{Code: unknownDatabase}, "query failed"))
	require.Equal(t, common.NotFound, common.ErrorCode(wrapped))
}

// An object dropped between the listing and the definition read has no definition
// rather than a failure, so the caller drops the stale one instead of recording an
// error that would read as "this engine cannot produce DDL".
func TestObjectGone(t *testing.T) {
	t.Parallel()

	require.True(t, objectGone(&clickhouse.Exception{Code: unknownTable}))
	require.True(t, objectGone(&clickhouse.Exception{Code: cannotGetCreateTableQuery}))
	require.False(t, objectGone(&clickhouse.Exception{Code: unknownDatabase}))
	require.False(t, objectGone(errors.New("connection refused")))
}

// databaseName prefers the connection context (a sync opens one driver per
// database) and falls back to the data source for instance-level work.
func TestDatabaseName(t *testing.T) {
	t.Parallel()

	ds := &storepb.DataSource{Database: "from_source"}
	perDatabase := db.ConnectionConfig{DataSource: ds, ConnectionContext: db.ConnectionContext{DatabaseName: "from_database"}}
	require.Equal(t, "from_database", databaseName(perDatabase))
	instanceLevel := db.ConnectionConfig{DataSource: ds}
	require.Equal(t, "from_source", databaseName(instanceLevel))
}

// TestBuildOptionsProtocol pins which transport each `protocol` value selects.
//
// The client picks HTTPS over HTTP by the presence of a TLS config, not by the
// protocol value, so `https` is only HTTPS if this driver gives it one: a nil config
// dials the plaintext transport, sending the credentials in the clear while the
// operator believed the connection was encrypted.
func TestBuildOptionsProtocol(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		params     map[string]string
		wantProto  clickhouse.Protocol
		wantTLS    bool
		wantErrMsg string
	}{
		{name: "the default is the native protocol", wantProto: clickhouse.Native},
		{
			name:      "http selects the HTTP transport without TLS",
			params:    map[string]string{"protocol": "http"},
			wantProto: clickhouse.HTTP,
		},
		{
			name:      "https selects the HTTP transport with TLS",
			params:    map[string]string{"protocol": "https"},
			wantProto: clickhouse.HTTP,
			wantTLS:   true,
		},
		{
			name:       "an unknown protocol is refused",
			params:     map[string]string{"protocol": "grpc"},
			wantErrMsg: "unknown",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			opts, _, err := buildOptions(context.Background(), db.ConnectionConfig{
				DataSource: &storepb.DataSource{
					Host: "127.0.0.1", Port: "9000", Username: "default",
					ExtraConnectionParameters: tc.params,
				},
			})
			if tc.wantErrMsg != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.wantErrMsg)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.wantProto, opts.Protocol)
			require.Equal(t, tc.wantTLS, opts.TLS != nil)
		})
	}
}

// clickhouse-go's native dial takes its Options.DialContext branch before it
// looks at Options.TLS (see `dial` in conn.go), so a data source that combines
// use_ssl with an SSH tunnel would send the password and every query in clear
// text from the bastion to the server. The driver has to encrypt the tunnel
// connection itself: the first byte the server receives is a TLS ClientHello
// (0x16), not a native ClickHouse packet.
func TestNativeTLSWrapsTheTunnelConnection(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	bastion := startTestBastion(t)
	probe := startTLSProbe(t)
	_, port, err := net.SplitHostPort(probe.addr)
	require.NoError(t, err)

	opts, sshClient, err := buildOptions(ctx, db.ConnectionConfig{
		DataSource: &storepb.DataSource{
			Host:                 "localhost",
			Port:                 port,
			Username:             "default",
			UseSsl:               true,
			VerifyTlsCertificate: true,
			SslCa:                probe.certPEM,
			SshHost:              bastion.host,
			SshPort:              bastion.port,
			SshHostKey:           ssh.FingerprintSHA256(bastion.hostKey),
		},
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = sshClient.Close() })

	// The library ignores Options.TLS for a DialContext connection, so leaving it
	// set would describe encryption that does not happen.
	require.Nil(t, opts.TLS, "the library does not apply Options.TLS to the tunnel branch")
	require.NotNil(t, opts.DialContext)

	conn, err := opts.DialContext(ctx, opts.Addr[0])
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	// A native client's first packet starts with 0x00; through the returned
	// connection it has to arrive inside the TLS record stream.
	_, err = conn.Write([]byte{0x00})
	require.NoError(t, err)

	result := <-probe.result
	require.NoError(t, result.err)
	require.Equal(t, byte(0x16), result.firstByte, "the server has to receive a TLS ClientHello")
	require.Equal(t, "localhost", result.sni, "the handshake has to be addressed to the data source's host, not the bastion")
}

// The HTTP transport is not affected by the native dial's defect: dialHttp hands
// Options.TLS to http.Transport.TLSClientConfig and also wraps DialContext, so
// the library keeps ownership of TLS there and the driver must not wrap the
// tunnel a second time.
func TestHTTPTLSStaysWithTheLibraryWhenTunnelled(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	bastion := startTestBastion(t)
	opts, sshClient, err := buildOptions(ctx, db.ConnectionConfig{
		DataSource: &storepb.DataSource{
			Host:                      "127.0.0.1",
			Port:                      "8443",
			Username:                  "default",
			UseSsl:                    true,
			SshHost:                   bastion.host,
			SshPort:                   bastion.port,
			SshHostKey:                ssh.FingerprintSHA256(bastion.hostKey),
			ExtraConnectionParameters: map[string]string{"protocol": "https"},
		},
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = sshClient.Close() })

	require.Equal(t, clickhouse.HTTP, opts.Protocol)
	require.NotNil(t, opts.TLS, "the HTTP transport applies the TLS config itself")
	require.NotNil(t, opts.DialContext, "the connection still goes through the tunnel")
}

// A TLS handshake that does not complete must release the tunnel connection: the
// SSH channel is a bastion session held against the instance's limit.
func TestTunnelDialClosesTheTunnelWhenTheHandshakeFails(t *testing.T) {
	t.Parallel()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		_ = conn.Close()
	}()

	rawConn, err := net.Dial("tcp", listener.Addr().String())
	require.NoError(t, err)
	raw := &trackedConn{Conn: rawConn}
	dial := func(context.Context, string, string) (net.Conn, error) {
		return raw, nil
	}

	conn, err := tunnelDial(dial, listener.Addr().String(), &tls.Config{InsecureSkipVerify: true})(context.Background(), listener.Addr().String())
	require.Error(t, err)
	require.Nil(t, conn)
	require.True(t, raw.closed.Load(), "the failed handshake has to close the tunnel connection")
}

// testBastion is an in-process SSH server that forwards direct-tcpip channels to
// the address the driver asks for, which is what a bastion does for the drivers.
type testBastion struct {
	host    string
	port    string
	hostKey ssh.PublicKey
	wg      sync.WaitGroup
	mu      sync.Mutex
	clients []*ssh.ServerConn
}

func startTestBastion(t *testing.T) *testBastion {
	t.Helper()

	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromKey(privateKey)
	require.NoError(t, err)

	config := &ssh.ServerConfig{NoClientAuth: true}
	config.AddHostKey(signer)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	host, port, err := net.SplitHostPort(listener.Addr().String())
	require.NoError(t, err)

	bastion := &testBastion{host: host, port: port, hostKey: signer.PublicKey()}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			bastion.wg.Add(1)
			go bastion.serve(conn, config)
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		bastion.mu.Lock()
		for _, client := range bastion.clients {
			_ = client.Close()
		}
		bastion.mu.Unlock()
		done := make(chan struct{})
		go func() {
			bastion.wg.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	})
	return bastion
}

func (b *testBastion) serve(conn net.Conn, config *ssh.ServerConfig) {
	defer b.wg.Done()
	serverConn, chans, reqs, err := ssh.NewServerConn(conn, config)
	if err != nil {
		_ = conn.Close()
		return
	}
	b.mu.Lock()
	b.clients = append(b.clients, serverConn)
	b.mu.Unlock()
	defer func() { _ = serverConn.Close() }()

	go ssh.DiscardRequests(reqs)
	for newChannel := range chans {
		go forwardTestChannel(newChannel)
	}
}

func forwardTestChannel(newChannel ssh.NewChannel) {
	if newChannel.ChannelType() != "direct-tcpip" {
		_ = newChannel.Reject(ssh.UnknownChannelType, "only direct-tcpip is supported")
		return
	}
	var payload struct {
		DestAddr   string
		DestPort   uint32
		OriginAddr string
		OriginPort uint32
	}
	if err := ssh.Unmarshal(newChannel.ExtraData(), &payload); err != nil {
		_ = newChannel.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	target, err := net.Dial("tcp", net.JoinHostPort(payload.DestAddr, strconv.Itoa(int(payload.DestPort))))
	if err != nil {
		_ = newChannel.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	channel, channelReqs, err := newChannel.Accept()
	if err != nil {
		_ = target.Close()
		return
	}
	go ssh.DiscardRequests(channelReqs)
	go func() {
		defer channel.Close()
		defer target.Close()
		_, _ = io.Copy(target, channel)
	}()
	go func() {
		defer channel.Close()
		defer target.Close()
		_, _ = io.Copy(channel, target)
	}()
}

// tlsProbe is a one-shot TLS server. It reports the first byte the client sent,
// which is 0x16 for a TLS ClientHello, and the handshake's SNI.
type tlsProbe struct {
	addr    string
	certPEM string
	result  chan tlsProbeResult
}

type tlsProbeResult struct {
	firstByte byte
	sni       string
	err       error
}

func startTLSProbe(t *testing.T) *tlsProbe {
	t.Helper()

	cert, certPEM := testTLSCertificate(t)
	listener, err := net.Listen("tcp", "localhost:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })

	probe := &tlsProbe{
		addr:    listener.Addr().String(),
		certPEM: certPEM,
		result:  make(chan tlsProbeResult, 1),
	}
	var sni string
	config := &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
		GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
			sni = hello.ServerName
			return nil, nil
		},
	}
	go func() {
		raw, err := listener.Accept()
		if err != nil {
			probe.result <- tlsProbeResult{err: err}
			return
		}
		defer func() { _ = raw.Close() }()
		_ = raw.SetReadDeadline(time.Now().Add(10 * time.Second))

		var first [1]byte
		if _, err := io.ReadFull(raw, first[:]); err != nil {
			probe.result <- tlsProbeResult{err: err}
			return
		}
		// A first byte other than 0x16 is not a TLS handshake, so there is
		// nothing to complete; report what arrived instead of waiting out the
		// handshake deadline.
		if first[0] != 0x16 {
			probe.result <- tlsProbeResult{firstByte: first[0]}
			return
		}
		conn := tls.Server(&prefixConn{Conn: raw, prefix: first[:]}, config)
		if err := conn.HandshakeContext(context.Background()); err != nil {
			probe.result <- tlsProbeResult{firstByte: first[0], sni: sni, err: err}
			return
		}
		// One application byte proves the native protocol travels inside the TLS
		// record stream.
		var app [1]byte
		_ = raw.SetReadDeadline(time.Now().Add(10 * time.Second))
		if _, err := io.ReadFull(conn, app[:]); err != nil {
			probe.result <- tlsProbeResult{firstByte: first[0], sni: sni, err: err}
			return
		}
		probe.result <- tlsProbeResult{firstByte: first[0], sni: sni}
	}()
	return probe
}

// prefixConn replays the byte read to detect the ClientHello before the TLS
// server consumes the stream.
type prefixConn struct {
	net.Conn
	prefix []byte
}

func (c *prefixConn) Read(p []byte) (int, error) {
	if len(c.prefix) > 0 {
		n := copy(p, c.prefix)
		c.prefix = c.prefix[n:]
		return n, nil
	}
	return c.Conn.Read(p)
}

func testTLSCertificate(t *testing.T) (tls.Certificate, string) {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "localhost"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		DNSNames:              []string{"localhost"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	return cert, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

type trackedConn struct {
	net.Conn
	closed atomic.Bool
}

func (c *trackedConn) Close() error {
	c.closed.Store(true)
	return c.Conn.Close()
}
