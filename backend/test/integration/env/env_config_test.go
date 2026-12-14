package env

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidateIntegrationEnv(t *testing.T) {
	vars := []string{
		integrationPostgresHostEnv,
		integrationPostgresPortEnv,
		integrationMySQLHostEnv,
		integrationMySQLPortEnv,
		integrationMSSQLHostEnv,
		integrationMSSQLPortEnv,
		integrationMariaDBHostEnv,
		integrationMariaDBPortEnv,
		integrationTiDBHostEnv,
		integrationTiDBPortEnv,
		integrationStarRocksHostEnv,
		integrationStarRocksPortEnv,
		integrationDorisHostEnv,
		integrationDorisPortEnv,
		integrationClickHouseHostEnv,
		integrationClickHousePortEnv,
		integrationHiveHostEnv,
		integrationHivePortEnv,
	}
	unset := func(t *testing.T) {
		t.Helper()
		for _, name := range vars {
			t.Setenv(name, "")
		}
	}

	t.Run("all unset starts containers", func(t *testing.T) {
		unset(t)
		require.NoError(t, ValidateIntegrationEnv())
		require.False(t, ExternalServicesConfigured())
	})

	t.Run("all set uses external services", func(t *testing.T) {
		for _, name := range vars {
			t.Setenv(name, "value")
		}
		require.NoError(t, ValidateIntegrationEnv())
		require.True(t, ExternalServicesConfigured())
	})

	t.Run("database name alone is not enough", func(t *testing.T) {
		unset(t)
		t.Setenv(integrationPostgresDBEnv, "metaxisdata")
		t.Setenv(integrationMSSQLDBEnv, "master")
		require.NoError(t, ValidateIntegrationEnv())
		require.False(t, ExternalServicesConfigured())
	})

	t.Run("partial configuration fails fast", func(t *testing.T) {
		unset(t)
		t.Setenv(integrationMySQLHostEnv, "127.0.0.1")
		require.ErrorContains(t, ValidateIntegrationEnv(), integrationMySQLPortEnv)
		require.True(t, ExternalServicesConfigured())
	})

	t.Run("a half-configured Hive source fails fast", func(t *testing.T) {
		unset(t)
		t.Setenv(integrationHivePortEnv, "10000")
		require.ErrorContains(t, ValidateIntegrationEnv(), integrationHiveHostEnv)
	})

	t.Run("one engine can be external on its own", func(t *testing.T) {
		unset(t)
		t.Setenv(integrationMSSQLHostEnv, "127.0.0.1")
		t.Setenv(integrationMSSQLPortEnv, "1433")
		require.NoError(t, ValidateIntegrationEnv())
		require.True(t, ExternalServicesConfigured())
	})

	t.Run("SQL Server partial configuration fails fast", func(t *testing.T) {
		unset(t)
		t.Setenv(integrationMSSQLHostEnv, "127.0.0.1")
		require.ErrorContains(t, ValidateIntegrationEnv(), integrationMSSQLPortEnv)
		require.True(t, ExternalServicesConfigured())
	})

	t.Run("StarRocks partial configuration fails fast", func(t *testing.T) {
		unset(t)
		t.Setenv(integrationStarRocksHostEnv, "127.0.0.1")
		require.ErrorContains(t, ValidateIntegrationEnv(), integrationStarRocksPortEnv)
		require.True(t, ExternalServicesConfigured())
	})

	t.Run("Doris partial configuration fails fast", func(t *testing.T) {
		unset(t)
		t.Setenv(integrationDorisHostEnv, "127.0.0.1")
		require.ErrorContains(t, ValidateIntegrationEnv(), integrationDorisPortEnv)
		require.True(t, ExternalServicesConfigured())
	})

	t.Run("ClickHouse partial configuration fails fast", func(t *testing.T) {
		unset(t)
		t.Setenv(integrationClickHouseHostEnv, "127.0.0.1")
		require.ErrorContains(t, ValidateIntegrationEnv(), integrationClickHousePortEnv)
		require.True(t, ExternalServicesConfigured())
	})

	t.Run("MariaDB and TiDB partial configuration fails fast", func(t *testing.T) {
		unset(t)
		t.Setenv(integrationMariaDBHostEnv, "127.0.0.1")
		t.Setenv(integrationTiDBPortEnv, "4000")
		err := ValidateIntegrationEnv()
		require.ErrorContains(t, err, integrationMariaDBPortEnv)
		require.ErrorContains(t, err, integrationTiDBHostEnv)
	})

	t.Run("PostgreSQL metadata alone is valid", func(t *testing.T) {
		unset(t)
		t.Setenv(integrationPostgresHostEnv, "127.0.0.1")
		t.Setenv(integrationPostgresPortEnv, "5432")
		require.NoError(t, ValidateIntegrationEnv())
		require.True(t, ExternalServicesConfigured())
	})
}
