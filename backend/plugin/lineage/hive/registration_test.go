package hive

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage"
)

// thisEngine is this dialect's registration on its own. The process assembles the
// whole set; a test here only pins which engine this package claims.
var thisEngine = lineage.NewAnalyzer(nil, Registration())

// The package's Registration binds Hive.
func TestRegistersHiveEngine(t *testing.T) {
	t.Parallel()

	relations, err := thisEngine.Analyze(context.TODO(), storepb.Engine_HIVE, "SELECT a.id FROM users a")
	require.NoError(t, err)
	require.NotEmpty(t, relations)
}

// A neighbouring engine is not claimed by this package: each dialect reads exactly
// the grammar of the engine it binds.
func TestDoesNotClaimAnotherEngine(t *testing.T) {
	t.Parallel()

	_, err := thisEngine.Analyze(context.TODO(), storepb.Engine_MYSQL, "SELECT id FROM t")
	require.ErrorIs(t, err, lineage.ErrorEngineNotSupported)
}
