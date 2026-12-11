package tidb

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/testutil"
)

// thisEngine is this dialect's registration on its own. The process assembles the
// whole set; a test here only pins which engine this package claims, which is what
// keeps the runner and Explain SQL from needing an engine-specific branch.
var thisEngine = lineage.NewAnalyzer(nil, Registration())

// The package's Registration binds TIDB.
func TestRegistersEngine(t *testing.T) {
	t.Parallel()

	relations, err := thisEngine.Analyze(context.TODO(), storepb.Engine_TIDB, "SELECT a.id FROM users a")
	require.NoError(t, err)
	require.NotEmpty(t, relations)
}

// An engine this package does not serve must report the shared sentinel, so the
// runner can record a per-object skip instead of a failure. OceanBase is the one
// engine with a driver and no analyzer at all.
func TestUnsupportedEngineIsNotRegistered(t *testing.T) {
	t.Parallel()

	for _, engine := range []storepb.Engine{storepb.Engine_OCEANBASE} {
		_, err := thisEngine.Analyze(context.TODO(), engine, "SELECT id FROM t")
		require.ErrorIs(t, err, lineage.ErrorEngineNotSupported, "engine %s", engine)
	}
}

// TestKnownParserGapsAreStillGaps pins the skip list in both directions: a case
// listed as a parse failure must still fail to parse, a case listed as one whose
// expectation no longer holds must still not report the error the corpus expects,
// and every entry must still match a shared-corpus case. Without this the map could
// go on skipping a case long after the parser was fixed.
func TestKnownParserGapsAreStillGaps(t *testing.T) {
	t.Parallel()

	entries, err := os.ReadDir(sharedCorpusDir())
	require.NoError(t, err)

	seen := make(map[string]bool)
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".yaml" {
			continue
		}
		suite, err := testutil.LoadLineageTestSuiteFromYAML(filepath.Join(sharedCorpusDir(), entry.Name()))
		require.NoError(t, err)
		for _, tc := range suite.Cases {
			kind, skipped := knownParserGaps[tc.Name]
			if !skipped {
				continue
			}
			seen[tc.Name] = true
			_, err := analyzeSQL(tc.SQL, tc.Catalog)
			switch kind {
			case gapRefused:
				// This dialect's grammar refuses the statement, which is the right
				// answer for it; a parser that starts reading it would analyze SQL the
				// engine rejects, and the corpus case would then be the one to run.
				require.Error(t, err, "case %q parses now; remove it from knownParserGaps", tc.Name)
			case gapModelled:
				// The engine runs this statement and the analyzer models it, so the
				// shared corpus's expected gap must not appear again.
				require.NoError(t, err, "case %q reports a gap again; the modelling no longer stands", tc.Name)
			default:
				require.Failf(t, "unknown gap kind", "case %q records no direction", tc.Name)
			}
		}
	}

	for name := range knownParserGaps {
		require.True(t, seen[name], "knownParserGaps entry %q does not match any shared corpus case", name)
	}
}

// TestPinnedExecutableCommentDivergence pins a divergence the pinned TiDB lexer has
// from MySQL's and MariaDB's, so the shared corpus case it skips cannot be forgotten:
// `SELECT 1 /*! a /* b */ FROM t` is an unterminated executable comment for both of
// them and a syntax error, but the TiDB lexer reads it to the first `*/` and reports
// nothing, so the analyzer analyzes the truncated prefix. That is a silent partial
// result, the one outcome the analyzer's contract forbids; it is recorded with the
// other omni defects in .agents/docs/omni-upstream-defects.md, and the module is not
// patched.
func TestPinnedExecutableCommentDivergence(t *testing.T) {
	t.Parallel()

	relations, err := analyzeSQL("SELECT 1 /*! a /* b */ FROM t", nil)
	if err != nil {
		t.Fatalf("the pinned TiDB lexer now reports the unterminated executable comment (%v); restore the shared corpus case and remove the knownParserGaps entry", err)
	}
	require.Empty(t, relations, "the analyzer read something from the truncated prefix; the shared corpus case asserts the parse failure this dialect does not report")
}
