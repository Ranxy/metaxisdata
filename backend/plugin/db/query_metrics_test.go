package db

import (
	"context"
	"database/sql/driver"
	"errors"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/metrics"
)

// TestRunReadOnlyQueryRecordsPurposeAndOutcome pins the single instrumentation
// layer for target queries: the shared implementation reports the purpose its
// caller passed and whether the statement succeeded.
func TestRunReadOnlyQueryRecordsPurposeAndOutcome(t *testing.T) {
	t.Parallel()

	registry := prometheus.NewRegistry()
	m := metrics.New()
	require.NoError(t, m.Register(registry))

	driver := &fakeDriver{
		columns:         []string{"n"},
		columnTypeNames: []string{"BIGINT"},
		values:          [][]driver.Value{{int64(1)}},
	}
	database := openFakeDB(t, driver)

	_, err := RunReadOnlyQuery(context.Background(), database, "SELECT 1", nil, QueryOptions{
		Purpose: metrics.QueryPurposeRuleAggregate,
		Metrics: m,
	}, ReadOnlyQueryHooks{})
	require.NoError(t, err)

	require.Equal(t, 1.0, gatheredQueryCounter(t, registry, map[string]string{
		"purpose": metrics.QueryPurposeRuleAggregate,
		"outcome": "success",
	}))
	require.Equal(t, uint64(1), gatheredQueryHistogramCount(t, registry, map[string]string{
		"purpose": metrics.QueryPurposeRuleAggregate,
	}))
}

// An empty purpose must not create an empty label value: it is folded into the
// bounded "unspecified" sentinel, and a failed query reports outcome=failure.
func TestRunReadOnlyQueryLabelsAnEmptyPurposeAndAFailure(t *testing.T) {
	t.Parallel()

	registry := prometheus.NewRegistry()
	m := metrics.New()
	require.NoError(t, m.Register(registry))

	// A nil database fails before touching any statement, so only the outcome and
	// purpose labels are exercised.
	_, err := RunReadOnlyQuery(context.Background(), nil, "SELECT 1", nil, QueryOptions{
		Purpose: metrics.QueryPurposeDryRunProbe,
		Metrics: m,
	}, ReadOnlyQueryHooks{})
	require.Error(t, err)

	require.Equal(t, 1.0, gatheredQueryCounter(t, registry, map[string]string{
		"purpose": metrics.QueryPurposeDryRunProbe,
		"outcome": "failure",
	}))

	driver := &fakeDriver{
		columns:         []string{"n"},
		columnTypeNames: []string{"BIGINT"},
		values:          [][]driver.Value{{int64(1)}},
	}
	_, err = RunReadOnlyQuery(context.Background(), openFakeDB(t, driver), "SELECT 1", nil, QueryOptions{Metrics: m}, ReadOnlyQueryHooks{})
	require.NoError(t, err)
	require.Equal(t, 1.0, gatheredQueryCounter(t, registry, map[string]string{
		"purpose": queryPurposeUnspecified,
		"outcome": "success",
	}))
}

// TestRunReadOnlyQueryWithoutTransactionRecordsPurposeAndNormalizesValues pins what
// an engine with no client transaction relies on the helper for: the same
// measurement the transactional sibling emits, the same normalized rows, and no
// transaction opened — the reason the variant exists at all. Hive is the caller, and
// a regression that drops the metric or the scan would leave the data-quality
// executor blind on that engine while every hermetic scan test still passed.
func TestRunReadOnlyQueryWithoutTransactionRecordsPurposeAndNormalizesValues(t *testing.T) {
	t.Parallel()

	registry := prometheus.NewRegistry()
	m := metrics.New()
	require.NoError(t, m.Register(registry))

	queryDriver := &fakeDriver{
		columns:         []string{"id", "name"},
		columnTypeNames: []string{"BIGINT", "VARCHAR"},
		values:          [][]driver.Value{{[]byte("42"), []byte("alice")}},
	}
	result, err := RunReadOnlyQueryWithoutTransaction(context.Background(), openFakeDB(t, queryDriver), "SELECT id, name FROM orders", QueryOptions{
		Purpose: metrics.QueryPurposeRuleAggregate,
		Metrics: m,
	})
	require.NoError(t, err)
	require.Equal(t, []string{"id", "name"}, result.Columns)
	require.Equal(t, [][]any{{int64(42), "alice"}}, result.Rows)
	require.Empty(t, queryDriver.openedReadOnlyTx, "the variant must not open a transaction")
	require.Equal(t, []string{"SELECT id, name FROM orders"}, queryDriver.queries)
	require.Equal(t, 1.0, gatheredQueryCounter(t, registry, map[string]string{
		"purpose": metrics.QueryPurposeRuleAggregate,
		"outcome": "success",
	}))
	require.Equal(t, uint64(1), gatheredQueryHistogramCount(t, registry, map[string]string{
		"purpose": metrics.QueryPurposeRuleAggregate,
	}))

	// The outcome label is the helper's own error, so a failed statement must not be
	// counted as a success.
	failingDriver := &fakeDriver{
		columns:         []string{"n"},
		columnTypeNames: []string{"INT"},
		nextErr:         errors.New("query aborted"),
	}
	_, err = RunReadOnlyQueryWithoutTransaction(context.Background(), openFakeDB(t, failingDriver), "SELECT n FROM orders", QueryOptions{Metrics: m})
	require.EqualError(t, err, "query aborted")
	require.Equal(t, 1.0, gatheredQueryCounter(t, registry, map[string]string{
		"purpose": queryPurposeUnspecified,
		"outcome": "failure",
	}))
}

// The two instruments a read-only query helper emits.
const (
	readOnlyQueryCounter  = "metaxisdata_query_readonly_total"
	readOnlyQueryDuration = "metaxisdata_query_readonly_duration_seconds"
)

// gatheredQueryCounter returns the read-only query counter's value matched on its
// full label set; a series that was never recorded is 0.
func gatheredQueryCounter(t *testing.T, registry *prometheus.Registry, labels map[string]string) float64 {
	t.Helper()

	families, err := registry.Gather()
	require.NoError(t, err)
	for _, family := range families {
		if family.GetName() != readOnlyQueryCounter {
			continue
		}
		for _, metric := range family.GetMetric() {
			if len(metric.GetLabel()) != len(labels) {
				continue
			}
			matches := true
			for _, pair := range metric.GetLabel() {
				value, ok := labels[pair.GetName()]
				if !ok || value != pair.GetValue() {
					matches = false
					break
				}
			}
			if matches && metric.GetCounter() != nil {
				return metric.GetCounter().GetValue()
			}
		}
	}
	return 0
}

// gatheredQueryHistogramCount returns the duration histogram's observation count.
func gatheredQueryHistogramCount(t *testing.T, registry *prometheus.Registry, labels map[string]string) uint64 {
	t.Helper()

	families, err := registry.Gather()
	require.NoError(t, err)
	for _, family := range families {
		if family.GetName() != readOnlyQueryDuration {
			continue
		}
		for _, metric := range family.GetMetric() {
			if len(metric.GetLabel()) != len(labels) {
				continue
			}
			matches := true
			for _, pair := range metric.GetLabel() {
				value, ok := labels[pair.GetName()]
				if !ok || value != pair.GetValue() {
					matches = false
					break
				}
			}
			if matches && metric.GetHistogram() != nil {
				return metric.GetHistogram().GetSampleCount()
			}
		}
	}
	return 0
}
