package dataquality

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// TestValidateRegexUsesHiveJavaDialect pins that Hive's RLIKE is checked with a
// Java-like dialect rather than Go's RE2: lookaround and (?<name>) are accepted,
// Go/Python (?P<name>) is refused, and the Go fallback keeps \Q...\E working.
func TestValidateRegexUsesHiveJavaDialect(t *testing.T) {
	t.Parallel()

	hive := validationTarget(storepb.Engine_HIVE)
	for _, pattern := range []string{
		`^[a-z]+$`,
		`(?=a)`,
		`(?<=a)b`,
		`(?<x>a)`,
		`\Qabc\E`,
	} {
		config := validationRegexConfig(&storepb.RegexConfig{Column: "name", Pattern: pattern})
		require.NoError(t, ValidateConfig(hive, storepb.QualityRuleType_QUALITY_RULE_TYPE_REGEX, config), pattern)
	}

	named := validationRegexConfig(&storepb.RegexConfig{Column: "name", Pattern: `(?P<x>a)`})
	require.ErrorContains(t, ValidateConfig(hive, storepb.QualityRuleType_QUALITY_RULE_TYPE_REGEX, named),
		"named groups")

	invalid := validationRegexConfig(&storepb.RegexConfig{Column: "name", Pattern: `([`})
	require.ErrorContains(t, ValidateConfig(hive, storepb.QualityRuleType_QUALITY_RULE_TYPE_REGEX, invalid),
		"Hive/Java regular expression")

	// A non-Hive target keeps Go regexp semantics: lookahead is not accepted.
	postgres := validationTarget(storepb.Engine_POSTGRES)
	lookahead := validationRegexConfig(&storepb.RegexConfig{Column: "name", Pattern: `(?=a)`})
	require.ErrorContains(t, ValidateConfig(postgres, storepb.QualityRuleType_QUALITY_RULE_TYPE_REGEX, lookahead),
		"does not compile")
}
