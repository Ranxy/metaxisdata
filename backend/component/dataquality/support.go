package dataquality

import (
	"strings"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// Supported reports whether this build can compile and run a rule type against an
// engine, and why not when it cannot. Validation rejects an unsupported
// combination when the rule is saved, so it never becomes a runtime ERROR. The
// engine gate is the descriptor table's; the dialect gate is global.
func Supported(engine storepb.Engine, ruleType storepb.QualityRuleType) (bool, string) {
	if _, err := DialectFor(engine); err != nil {
		return false, err.Error()
	}
	spec, ok := ruleTypeSpecFor(ruleType)
	if !ok {
		if ruleType == storepb.QualityRuleType_QUALITY_RULE_TYPE_UNSPECIFIED {
			return false, "the rule type is required"
		}
		return false, "unknown rule type"
	}
	if reason, refused := spec.EngineRefusals[engine]; refused {
		return false, reason
	}
	return true, ""
}

// RuleTypeForTarget reports whether a rule type may watch the given registry
// object type. Views and materialized views have no separate COLUMN registry
// rows, so only the types the descriptor marks view-capable run against them.
func RuleTypeForTarget(metaType storepb.MetaType, ruleType storepb.QualityRuleType) bool {
	switch metaType {
	case storepb.MetaType_TABLE, storepb.MetaType_EXTERNAL_TABLE:
		return true
	case storepb.MetaType_VIEW, storepb.MetaType_MATERIALIZED_VIEW:
		spec, ok := ruleTypeSpecFor(ruleType)
		return ok && spec.Views
	default:
		return false
	}
}

// AllowedRuleTypes lists the rule types this build can run against a target of the
// given registry type and engine, in proto enum order. It applies the same two
// gates RequireTarget does, so a caller can show a model what will be accepted
// instead of letting it propose a type the pipeline refuses.
func AllowedRuleTypes(metaType storepb.MetaType, engine storepb.Engine) []storepb.QualityRuleType {
	allowed := make([]storepb.QualityRuleType, 0, len(ruleTypeSpecs))
	for _, spec := range ruleTypeSpecs {
		if !RuleTypeForTarget(metaType, spec.Type) {
			continue
		}
		if ok, _ := Supported(engine, spec.Type); !ok {
			continue
		}
		allowed = append(allowed, spec.Type)
	}
	return allowed
}

// RuleTypeShortName renders the enum name without its proto prefix:
// "QUALITY_RULE_TYPE_UNIQUE" becomes "UNIQUE". Models read this spelling in
// evidence, target summaries, prompt vocabularies and refusal messages.
func RuleTypeShortName(ruleType storepb.QualityRuleType) string {
	return strings.TrimPrefix(ruleType.String(), "QUALITY_RULE_TYPE_")
}

// IsMetadataRule reports whether a rule type observes the metadata registry
// rather than querying the target database. Such a rule needs no read-only data
// source and compiles to no SQL.
func IsMetadataRule(ruleType storepb.QualityRuleType) bool {
	spec, ok := ruleTypeSpecFor(ruleType)
	return ok && spec.Metadata
}

// aggregateCountUnsupported is the save-time reason a single aggregate COUNT is
// refused: row_count already bounds the filtered row count, so a second rule type
// for the same observation would only split the catalog. cross_table still offers
// COUNT through crossTableFunctionSupported.
const aggregateCountUnsupported = "aggregate COUNT duplicates row_count; use a row_count rule"

// hivePercentileEndpointUnsupported explains why Hive cannot answer a percentile at
// either end of the 0–100 range.
const hivePercentileEndpointUnsupported = "Hive's approximate percentile needs a percentile strictly between 0 and 100; use MIN or MAX for the extremes"

// percentileEndpointSupported reports whether an engine can answer a percentile at the
// ends of the 0–100 range. PostgreSQL and SQL Server interpolate and ClickHouse's
// quantile accepts 0 and 1, so 0 and 100 are the column's minimum and maximum there.
// Hive has only percentile_approx, which requires its fraction strictly between 0
// and 1: measured on 4.0.1, it refuses 0 and 1 as integer arguments and 0.0 and 1.0
// as out of range, so the extremes have to be asked for as MIN and MAX.
func percentileEndpointSupported(engine storepb.Engine, percentile float64) error {
	if engine != storepb.Engine_HIVE {
		return nil
	}
	if percentile <= 0 || percentile >= 100 {
		return invalidConfig("%s", hivePercentileEndpointUnsupported)
	}
	return nil
}

// aggregateFunctionSupported reports whether one aggregate function can be
// compiled for an aggregate rule. SUM/AVG/MIN/MAX/STDDEV are available everywhere;
// PostgreSQL and SQL Server have an interpolating percentile, Hive an approximate
// histogram one and ClickHouse its reservoir-sampled quantile, so the MySQL family
// and StarRocks/Doris refuse PERCENTILE at save time. COUNT is not an aggregate
// rule's function (row_count observes the filtered count); cross_table has its own
// table for it.
func aggregateFunctionSupported(engine storepb.Engine, function storepb.QualityAggregateFunction) (bool, string) {
	switch function {
	case storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_SUM,
		storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_AVG,
		storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_MIN,
		storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_MAX,
		storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_STDDEV:
		return true, ""
	case storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_COUNT:
		return false, aggregateCountUnsupported
	case storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_PERCENTILE:
		switch engine {
		case storepb.Engine_POSTGRES, storepb.Engine_MSSQL, storepb.Engine_HIVE, storepb.Engine_CLICKHOUSE:
			return true, ""
		default:
			return false, "PERCENTILE is only supported on PostgreSQL, SQL Server, Hive and ClickHouse"
		}
	case storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_UNSPECIFIED:
		return false, "an aggregate function is required"
	default:
		return false, "unknown aggregate function"
	}
}

// crossTableFunctionSupported reports whether one side of a reconciliation may use
// a function. cross_table compares magnitudes, so STDDEV and PERCENTILE are not
// offered there.
func crossTableFunctionSupported(function storepb.QualityAggregateFunction) (bool, string) {
	switch function {
	case storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_COUNT,
		storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_SUM,
		storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_AVG,
		storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_MIN,
		storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_MAX:
		return true, ""
	case storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_UNSPECIFIED:
		return false, "a cross-table function is required"
	default:
		return false, "cross_table supports COUNT, SUM, AVG, MIN and MAX only"
	}
}

// ReferenceSharesConnection reports whether a reconciliation's reference side can
// be read in the same statement as the target side, which keeps the comparison in
// one snapshot and one read-only session. The two sides must live in the same
// instance, and either in the same database or in a family whose qualified names
// cross databases on one connection: the MySQL family and Hive name the database in
// the table reference, while PostgreSQL and SQL Server select the database on the
// connection and therefore need a second session for another database.
func ReferenceSharesConnection(target, reference ResolvedTarget) bool {
	if target.InstanceResourceID != reference.InstanceResourceID {
		return false
	}
	if target.Database == reference.Database {
		return true
	}
	return addressesTableByDatabase(target.Engine)
}
