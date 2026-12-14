package hive

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/beltran/gohive/v2"
	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/plugin/db"
	"github.com/Ranxy/metaxisdata/backend/plugin/db/util"
)

// The extra_connection_parameters keys that name a connection setting instead of
// a Hive session property. A deployment configures the SASL mechanism and the
// Thrift transport here because the data source has no field of its own for them;
// every other entry is a session configuration.
const (
	paramAuth      = "auth"
	paramTransport = "transport"
	paramHTTPPath  = "http_path"
	paramService   = "service"
)

// The settings a data source that names neither mechanism gets, and the mechanism
// the pinned gohive accepts but this build cannot use. See checkedAuth.
const (
	defaultAuth          = "NONE"
	defaultTransportMode = "binary"
	kerberosAuth         = "KERBEROS"
)

// transportModes is the closed set of Thrift transports the pinned gohive
// implements, and authMechanisms the SASL mechanisms it implements for each. The
// dependency switches on the exact string and panics — rather than answering an
// error — past either list, so neither value may reach it unchecked.
//
// KERBEROS is deliberately absent even though gohive accepts it: its GSSAPI client
// comes from gosasl, which compiles it only under that module's `kerberos` build
// tag, so reaching that branch in this build panics.
var (
	transportModes = []string{"binary", "http"}
	authMechanisms = map[string][]string{
		"binary": {"CUSTOM", "DIGEST-MD5", "LDAP", "NONE", "NOSASL"},
		"http":   {"NONE"},
	}
)

// unsupportedParameterError reports an extra_connection_parameters value this
// driver will not pass to gohive, together with the values it accepts. The message
// is what reaches the user — a test connection or the sync's log — and the fields
// let this package's tests assert which value was refused and what was offered.
type unsupportedParameterError struct {
	parameter string
	value     string
	accepted  []string
	// reason explains a rejection that is not about the value being unknown, such
	// as a mechanism this build cannot compile.
	reason string
}

func (e *unsupportedParameterError) Error() string {
	message := fmt.Sprintf("unsupported %s %q", e.parameter, e.value)
	if e.reason != "" {
		message += ": " + e.reason
	}
	return message + "; accepted values are " + strings.Join(e.accepted, ", ")
}

// connectionConfig maps the stored data source onto gohive's connection settings.
func connectionConfig(connCfg db.ConnectionConfig) (gohive.Config, error) {
	dataSource := connCfg.DataSource
	if dataSource == nil {
		return gohive.Config{}, errors.New("data source must be set")
	}
	// gohive keeps its dialer in an unexported connect configuration, so this
	// driver cannot route the connection through an SSH tunnel the way the
	// MySQL-family drivers do. Refusing is clearer than ignoring the stored tunnel
	// and connecting to the server directly.
	if dataSource.GetSshHost() != "" {
		return gohive.Config{}, errors.New("Hive does not support an SSH tunnel; forward a local port to HiveServer2 and name the forwarded address in the data source instead")
	}
	port, err := parsePort(dataSource.GetPort())
	if err != nil {
		return gohive.Config{}, err
	}
	tlsConfig, err := util.GetTLSConfig(dataSource)
	if err != nil {
		return gohive.Config{}, err
	}

	params := dataSource.GetExtraConnectionParameters()
	transportMode, err := checkedParameter(paramTransport, parameterValue(params, paramTransport, defaultTransportMode), transportModes)
	if err != nil {
		return gohive.Config{}, err
	}
	auth, err := checkedAuth(parameterValue(params, paramAuth, defaultAuth), transportMode)
	if err != nil {
		return gohive.Config{}, err
	}
	config := gohive.Config{
		Host:     dataSource.GetHost(),
		Port:     port,
		Username: dataSource.GetUsername(),
		Password: connCfg.Password,
		Database: connCfg.ConnectionContext.DatabaseName,
		// NONE is Hive's plain SASL exchange, which is what a development server
		// and most managed deployments behind a proxy answer.
		Auth:          auth,
		TransportMode: transportMode,
		HTTPPath:      parameterValue(params, paramHTTPPath, ""),
		Service:       parameterValue(params, paramService, "hive"),
		TLSConfig:     tlsConfig,
	}
	for key, value := range params {
		if isConnectionParameter(key) {
			continue
		}
		if config.HiveConfiguration == nil {
			config.HiveConfiguration = map[string]string{}
		}
		config.HiveConfiguration[key] = value
	}
	return config, nil
}

func parsePort(port string) (int, error) {
	if port == "" {
		return defaultPort, nil
	}
	number, err := strconv.Atoi(port)
	if err != nil || number <= 0 || number > 65535 {
		return 0, errors.Errorf("invalid port %q", port)
	}
	return number, nil
}

// isConnectionParameter reports whether an extra_connection_parameters entry names a
// setting that maps onto a gohive field rather than a Hive session property.
func isConnectionParameter(key string) bool {
	switch strings.ToLower(key) {
	case paramAuth, paramTransport, paramHTTPPath, paramService:
		return true
	default:
		return false
	}
}

// checkedAuth validates the SASL mechanism against the ones this build can use on
// the chosen transport, and answers Kerberos with the reason it is refused: the
// dependency would panic inside gosasl's GSSAPI stub instead.
func checkedAuth(value, transportMode string) (string, error) {
	accepted := authMechanisms[transportMode]
	if strings.EqualFold(value, kerberosAuth) {
		return "", &unsupportedParameterError{
			parameter: paramAuth,
			value:     kerberosAuth,
			accepted:  accepted,
			reason:    "kerberos is not supported by this build, because gohive's GSSAPI client is compiled only under the kerberos build tag",
		}
	}
	return checkedParameter(paramAuth, value, accepted)
}

// checkedParameter matches a setting against the values the dependency implements
// and answers the dependency's own spelling of it, so a mechanism a data source
// spelled in another case still reaches the switch that recognizes it.
func checkedParameter(parameter, value string, accepted []string) (string, error) {
	for _, candidate := range accepted {
		if strings.EqualFold(candidate, value) {
			return candidate, nil
		}
	}
	return "", &unsupportedParameterError{parameter: parameter, value: value, accepted: accepted}
}

// parameterValue reads a connection parameter by name, case-insensitively, and
// falls back when the data source does not set it. An empty value falls back too,
// so a parameter left blank in a form does not turn into an empty mechanism.
func parameterValue(params map[string]string, name, fallback string) string {
	for key, value := range params {
		if strings.EqualFold(key, name) {
			if value == "" {
				return fallback
			}
			return value
		}
	}
	return fallback
}
