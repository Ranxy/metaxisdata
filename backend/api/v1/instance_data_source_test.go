package v1

import (
	"errors"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// patchDataSource writes only the fields named in the update mask. A request
// built from a read never carries credentials, so an unmasked password, SSL
// material or TLS verification setting must survive the update — overwriting the
// stored entry blanked every password and reset TLS verification to false.
func TestPatchDataSourcePreservesUnmaskedFields(t *testing.T) {
	t.Parallel()

	stored := &storepb.DataSource{
		Id:                   "admin",
		Type:                 storepb.DataSourceType_ADMIN,
		Host:                 "old-host",
		Port:                 "3306",
		Username:             "root",
		Password:             "stored-password",
		PasswordCiphertext:   "ciphertext",
		UseSsl:               true,
		SslCa:                "stored-ca",
		SslKey:               "stored-key",
		VerifyTlsCertificate: true,
		SshHost:              "bastion",
		SshPort:              "22",
		SshUser:              "tunnel",
		SshPrivateKey:        "stored-private-key",
		SshHostKey:           "SHA256:stored-host-key",
		ExtraConnectionParameters: map[string]string{
			"timeout": "5s",
		},
	}
	requested := &v1pb.DataSource{
		Host:     "new-host",
		Port:     "3307",
		Password: "",
	}

	require.NoError(t, patchDataSource(stored, requested, []string{"host", "port"}))

	require.Equal(t, "new-host", stored.GetHost(), "a masked field is written")
	require.Equal(t, "3307", stored.GetPort())
	require.Equal(t, "stored-password", stored.GetPassword(), "an unmasked credential keeps its stored value")
	require.Equal(t, "ciphertext", stored.GetPasswordCiphertext())
	require.Equal(t, "stored-ca", stored.GetSslCa())
	require.Equal(t, "stored-key", stored.GetSslKey())
	require.True(t, stored.GetVerifyTlsCertificate(), "TLS verification must not be downgraded")
	require.Equal(t, "bastion", stored.GetSshHost())
	require.Equal(t, "22", stored.GetSshPort())
	require.Equal(t, "tunnel", stored.GetSshUser())
	require.Equal(t, "stored-private-key", stored.GetSshPrivateKey())
	require.Equal(t, "SHA256:stored-host-key", stored.GetSshHostKey())
	require.Equal(t, map[string]string{"timeout": "5s"}, stored.GetExtraConnectionParameters())
}

func TestPatchDataSourceWritesEverySupportedField(t *testing.T) {
	t.Parallel()

	stored := &storepb.DataSource{Id: "admin", Type: storepb.DataSourceType_ADMIN}
	requested := &v1pb.DataSource{
		Username:                  "new-user",
		Password:                  "new-password",
		SslCa:                     "new-ca",
		SslCert:                   "new-cert",
		SslKey:                    "new-key",
		Host:                      "new-host",
		Port:                      "3307",
		Database:                  "app",
		SshHost:                   "new-bastion",
		SshPort:                   "2222",
		SshUser:                   "new-tunnel",
		SshPassword:               "new-ssh-password",
		SshPrivateKey:             "new-private-key",
		SshHostKey:                "SHA256:new-host-key",
		UseSsl:                    true,
		ExtraConnectionParameters: map[string]string{"timeout": "9s"},
	}

	require.NoError(t, patchDataSource(stored, requested, []string{
		"username", "password", "ssl_ca", "ssl_cert", "ssl_key", "host", "port", "database",
		"ssh_host", "ssh_port", "ssh_user", "ssh_password", "ssh_private_key", "ssh_host_key", "use_ssl",
		"extra_connection_parameters",
	}))

	require.Equal(t, "new-user", stored.GetUsername())
	require.Equal(t, "new-password", stored.GetPassword())
	require.Equal(t, "new-ca", stored.GetSslCa())
	require.Equal(t, "new-cert", stored.GetSslCert())
	require.Equal(t, "new-key", stored.GetSslKey())
	require.Equal(t, "new-host", stored.GetHost())
	require.Equal(t, "3307", stored.GetPort())
	require.Equal(t, "app", stored.GetDatabase())
	require.Equal(t, "new-bastion", stored.GetSshHost())
	require.Equal(t, "2222", stored.GetSshPort())
	require.Equal(t, "new-tunnel", stored.GetSshUser())
	require.Equal(t, "new-ssh-password", stored.GetSshPassword())
	require.Equal(t, "new-private-key", stored.GetSshPrivateKey())
	require.Equal(t, "SHA256:new-host-key", stored.GetSshHostKey())
	require.True(t, stored.GetUseSsl())
	require.Equal(t, map[string]string{"timeout": "9s"}, stored.GetExtraConnectionParameters())
}

// The trusted host key must survive the store ↔ API round trip, or a data
// source created by an admin comes back without the key its connection needs.
func TestSSHHostKeySurvivesTheDataSourceConversion(t *testing.T) {
	t.Parallel()

	const hostKey = "SHA256:6jT77i5SySzYqkSNTNZ2fgeur57oj13dgZtHaqezfz4"
	stored, err := convertV1DataSource("inst1", &v1pb.DataSource{
		Name:       "instances/inst1/dataSources/admin",
		Type:       v1pb.DataSourceType_ADMIN,
		Host:       "db",
		Port:       "3306",
		Username:   "root",
		SshHost:    "bastion",
		SshPort:    "22",
		SshHostKey: hostKey,
	})
	require.NoError(t, err)
	require.Equal(t, hostKey, stored.GetSshHostKey())
	require.Equal(t, hostKey, convertDataSource("inst1", stored).GetSshHostKey())
}

// A failed test connection must name the data source and carry the driver's own
// cause; the earlier "invalid datasource ADMIN" told the user nothing.
func TestDataSourceConnectionErrorKeepsCause(t *testing.T) {
	t.Parallel()

	err := dataSourceConnectionError(
		&storepb.DataSource{Id: "admin", Type: storepb.DataSourceType_ADMIN},
		errors.New("dial tcp 10.0.0.1:3306: connect: connection refused"),
	)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	require.ErrorContains(t, err, `"admin"`)
	require.ErrorContains(t, err, "connection refused")

	// A data source whose ID is not known yet falls back to its type.
	err = dataSourceConnectionError(&storepb.DataSource{Type: storepb.DataSourceType_READ_ONLY}, errors.New("boom"))
	require.ErrorContains(t, err, "read_only")
}

func TestPatchDataSourceRejectsUnknownMaskPaths(t *testing.T) {
	t.Parallel()

	stored := &storepb.DataSource{Id: "admin", Host: "old-host"}

	require.ErrorContains(t, patchDataSource(stored, &v1pb.DataSource{}, []string{"name"}), "unsupported update_mask")
	require.ErrorContains(t, patchDataSource(stored, &v1pb.DataSource{}, []string{"type"}), "unsupported update_mask")
	require.Equal(t, "old-host", stored.GetHost(), "a rejected mask leaves the stored entry untouched")
}

func TestCheckInstanceDataSourcesRequiresOneAdmin(t *testing.T) {
	t.Parallel()

	service := &InstanceService{}
	instance := &store.InstanceMessage{}

	require.NoError(t, service.checkInstanceDataSources(instance, []*storepb.DataSource{
		{Id: "admin", Type: storepb.DataSourceType_ADMIN},
		{Id: "readonly", Type: storepb.DataSourceType_READ_ONLY},
	}))

	for _, dataSources := range [][]*storepb.DataSource{
		{},
		{{Id: "readonly", Type: storepb.DataSourceType_READ_ONLY}},
		{
			{Id: "admin-1", Type: storepb.DataSourceType_ADMIN},
			{Id: "admin-2", Type: storepb.DataSourceType_ADMIN},
		},
	} {
		err := service.checkInstanceDataSources(instance, dataSources)
		require.Error(t, err)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	}

	err := service.checkInstanceDataSources(instance, []*storepb.DataSource{
		{Id: "admin", Type: storepb.DataSourceType_ADMIN},
		{Id: "admin", Type: storepb.DataSourceType_READ_ONLY},
	})
	require.Error(t, err, "duplicate IDs are still rejected")
}

// Only the engines the server actually has a driver for may be stored; the
// proto enum also carries reserved values. The check runs both ways, so an
// engine added to the enum needs a decision here and one the server starts
// supporting cannot be accepted silently.
func TestIsSupportedStoreEngine(t *testing.T) {
	t.Parallel()

	supported := map[storepb.Engine]bool{
		storepb.Engine_MYSQL:      true,
		storepb.Engine_POSTGRES:   true,
		storepb.Engine_TIDB:       true,
		storepb.Engine_MARIADB:    true,
		storepb.Engine_OCEANBASE:  true,
		storepb.Engine_STARROCKS:  true,
		storepb.Engine_DORIS:      true,
		storepb.Engine_MSSQL:      true,
		storepb.Engine_CLICKHOUSE: true,
		storepb.Engine_HIVE:       true,
	}
	for number, name := range storepb.Engine_name {
		engine := storepb.Engine(number)
		require.Equal(t, supported[engine], isSupportedStoreEngine(engine), "engine %s", name)
	}
	require.False(t, isSupportedStoreEngine(storepb.Engine(28)), "a value outside the enum is not an engine")
}
