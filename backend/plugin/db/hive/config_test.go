package hive

import (
	"slices"
	"testing"

	"github.com/beltran/gohive/v2"
	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/plugin/db"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

func dataSource(port string) *storepb.DataSource {
	return &storepb.DataSource{
		Id:       "admin",
		Host:     "hive.example.com",
		Port:     port,
		Username: "hive",
	}
}

func connectionConfigFor(t *testing.T, dataSource *storepb.DataSource) (gohive.Config, error) {
	t.Helper()
	return connectionConfig(db.ConnectionConfig{
		DataSource:        dataSource,
		Password:          "secret",
		ConnectionContext: db.ConnectionContext{DatabaseName: "hive_dev"},
	})
}

// TestConnectionConfigDefaults pins the settings a data source that names nothing
// beyond its address gets: HiveServer2's port, plain SASL, the binary transport and
// Hive's own service name.
func TestConnectionConfigDefaults(t *testing.T) {
	t.Parallel()

	config, err := connectionConfigFor(t, dataSource(""))
	require.NoError(t, err)
	require.Equal(t, "hive.example.com", config.Host)
	require.Equal(t, 10000, config.Port)
	require.Equal(t, "hive", config.Username)
	require.Equal(t, "secret", config.Password)
	require.Equal(t, "hive_dev", config.Database)
	require.Equal(t, "NONE", config.Auth)
	require.Equal(t, "binary", config.TransportMode)
	require.Empty(t, config.HTTPPath)
	require.Equal(t, "hive", config.Service)
	require.Nil(t, config.TLSConfig)
	require.Empty(t, config.HiveConfiguration)
}

// TestConnectionConfigMapsConnectionParameters pins that the four parameters with a
// meaning of their own are taken out of the session properties, matched without
// regard to case, and that everything else becomes one.
func TestConnectionConfigMapsConnectionParameters(t *testing.T) {
	t.Parallel()

	dataSource := dataSource("10001")
	dataSource.ExtraConnectionParameters = map[string]string{
		"AUTH":                     "LDAP",
		"transport":                "BINARY",
		"HTTP_PATH":                "/cliservice",
		"Service":                  "hiverserver2",
		"hive.exec.parallel":       "true",
		"hive.exec.reducers.max":   "10",
		"hive.server2.use.SSL":     "true",
		"hive.exec.dynamic.partit": "true",
	}
	config, err := connectionConfigFor(t, dataSource)
	require.NoError(t, err)
	require.Equal(t, "LDAP", config.Auth)
	// The mechanism and the transport reach gohive in the spelling its switch
	// matches, whichever case the data source used.
	require.Equal(t, "binary", config.TransportMode)
	require.Equal(t, "/cliservice", config.HTTPPath)
	require.Equal(t, "hiverserver2", config.Service)
	// The reserved keys are not repeated as session properties; every other entry is.
	require.Equal(t, map[string]string{
		"hive.exec.parallel":       "true",
		"hive.exec.reducers.max":   "10",
		"hive.server2.use.SSL":     "true",
		"hive.exec.dynamic.partit": "true",
	}, config.HiveConfiguration)
}

// TestConnectionConfigAcceptsEveryMechanismTheBuildSupports pins both directions
// of the allowlist: every value it names maps onto the connection, and no other
// value does. The rejected side is the defect this guards — gohive panics, rather
// than returning an error, on a mechanism or transport it does not recognize, and
// a panic is what a data source saved through the API would take a test connection
// or a sync down with.
func TestConnectionConfigAcceptsEveryMechanismTheBuildSupports(t *testing.T) {
	t.Parallel()

	for transportMode, mechanisms := range authMechanisms {
		for _, mechanism := range mechanisms {
			t.Run(transportMode+"/"+mechanism, func(t *testing.T) {
				t.Parallel()

				dataSource := dataSource("")
				dataSource.ExtraConnectionParameters = map[string]string{
					paramAuth:      mechanism,
					paramTransport: transportMode,
				}
				config, err := connectionConfigFor(t, dataSource)
				require.NoError(t, err)
				require.Equal(t, mechanism, config.Auth)
				require.Equal(t, transportMode, config.TransportMode)
			})
		}
	}
}

// TestConnectionConfigRejectsAMechanismItCannotUse pins that an unrecognized auth
// fails with an error naming the accepted values instead of reaching gohive.
func TestConnectionConfigRejectsAMechanismItCannotUse(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name      string
		transport string
		auth      string
		accepted  []string
	}{
		{
			name:     "unknown mechanism",
			auth:     "PLAIN",
			accepted: authMechanisms["binary"],
		},
		{
			name:      "mechanism the binary transport accepts but http does not",
			transport: "http",
			auth:      "NOSASL",
			accepted:  authMechanisms["http"],
		},
		{
			name:     "whitespace is not a mechanism",
			auth:     " ",
			accepted: authMechanisms["binary"],
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			dataSource := dataSource("")
			dataSource.ExtraConnectionParameters = map[string]string{paramAuth: testCase.auth}
			if testCase.transport != "" {
				dataSource.ExtraConnectionParameters[paramTransport] = testCase.transport
			}
			_, err := connectionConfigFor(t, dataSource)
			var unsupported *unsupportedParameterError
			require.ErrorAs(t, err, &unsupported)
			require.Equal(t, paramAuth, unsupported.parameter)
			require.Equal(t, testCase.auth, unsupported.value)
			require.Equal(t, testCase.accepted, unsupported.accepted)
			require.Contains(t, err.Error(), "accepted values are")
		})
	}
}

// TestConnectionConfigRejectsKerberosWithoutKerberosSupport pins the shape of the
// refusal: gohive accepts KERBEROS, and only then panics inside gosasl's
// build-tag-less GSSAPI stub, so the driver has to say why before the dependency
// sees it.
func TestConnectionConfigRejectsKerberosWithoutKerberosSupport(t *testing.T) {
	t.Parallel()

	for _, transportMode := range transportModes {
		dataSource := dataSource("")
		dataSource.ExtraConnectionParameters = map[string]string{
			paramAuth:      "kerberos",
			paramTransport: transportMode,
		}
		_, err := connectionConfigFor(t, dataSource)
		var unsupported *unsupportedParameterError
		require.ErrorAs(t, err, &unsupported)
		require.Equal(t, kerberosAuth, unsupported.value)
		require.Contains(t, err.Error(), "kerberos is not supported by this build")
		// The build cannot use it, so it must not be offered as an accepted value.
		require.NotContains(t, unsupported.accepted, kerberosAuth)
	}
}

// TestConnectionConfigRejectsATransportItCannotUse pins the same closed list for
// the Thrift transport: gohive's switch has two branches and panics past them.
func TestConnectionConfigRejectsATransportItCannotUse(t *testing.T) {
	t.Parallel()

	for _, transportMode := range []string{"https", "binaryy", "BINARY+HTTP", " "} {
		t.Run(transportMode, func(t *testing.T) {
			t.Parallel()

			dataSource := dataSource("")
			dataSource.ExtraConnectionParameters = map[string]string{paramTransport: transportMode}
			_, err := connectionConfigFor(t, dataSource)
			var unsupported *unsupportedParameterError
			require.ErrorAs(t, err, &unsupported)
			require.Equal(t, paramTransport, unsupported.parameter)
			require.Equal(t, transportModes, unsupported.accepted)
			require.True(t, slices.Contains(transportModes, "binary"))
		})
	}
}

// TestConnectionConfigRejectsAnSSHTunnel pins the refusal rather than a silent
// direct connection: the dependency exposes no dialer this driver could route
// through a tunnel.
func TestConnectionConfigRejectsAnSSHTunnel(t *testing.T) {
	t.Parallel()

	dataSource := dataSource("")
	dataSource.SshHost = "bastion.example.com"
	_, err := connectionConfigFor(t, dataSource)
	require.ErrorContains(t, err, "SSH tunnel")
}

// TestConnectionConfigRejectsABadPort pins that a port that is not a port fails
// before anything tries to dial it.
func TestConnectionConfigRejectsABadPort(t *testing.T) {
	t.Parallel()

	for _, port := range []string{"hive", "0", "-1", "70000"} {
		_, err := connectionConfigFor(t, dataSource(port))
		require.ErrorContains(t, err, "invalid port")
	}
}

// TestConnectionConfigEnablesTLS pins that the stored TLS settings reach the
// connection instead of being dropped.
func TestConnectionConfigEnablesTLS(t *testing.T) {
	t.Parallel()

	dataSource := dataSource("")
	dataSource.UseSsl = true
	config, err := connectionConfigFor(t, dataSource)
	require.NoError(t, err)
	require.NotNil(t, config.TLSConfig)
	// Verification is off unless the data source asks for it, matching the other
	// drivers' reading of verify_tls_certificate.
	require.True(t, config.TLSConfig.InsecureSkipVerify)
}

// TestConnectionConfigRequiresADataSource pins the contract of the factory: a
// driver is never built without a data source to build it from.
func TestConnectionConfigRequiresADataSource(t *testing.T) {
	t.Parallel()

	_, err := connectionConfig(db.ConnectionConfig{Password: "secret"})
	require.ErrorContains(t, err, "data source must be set")
}
