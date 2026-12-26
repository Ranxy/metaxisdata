package pg

import (
	"context"
	"fmt"
	"strings"

	"github.com/lib/pq"
	"github.com/pkg/errors"
)

// schemaObservationAttempts bounds how many times a schema read is restarted
// when the target's catalog changes while it is observed.
const schemaObservationAttempts = 3

// errSchemaObservationRaced marks an observation that was discarded because the
// live catalog no longer matched what the read snapshot saw. SyncDBSchema reads
// the catalog again from a new snapshot.
var errSchemaObservationRaced = errors.New("the target catalog changed while the schema was read")

// relationIdentity is a relation as the read snapshot named it. The verification
// resolves the live name of the relation OID: a rename, a move to another schema,
// a drop, or a drop-and-recreate under the same name all change what the live
// catalog maps that name or OID to.
type relationIdentity struct {
	OID    int
	Schema string
	Name   string
}

// observedCatalogDigestPart is one catalog whose rows feed the metadata. The
// filter keeps only rows the sync can have observed: rows of the relations in the
// snapshot and rows in non-temporary schemas.
type observedCatalogDigestPart struct {
	catalog string
	filter  string
}

// observedCatalogDigestParts lists the catalogs whose rows the catalog helpers
// PostgreSQL exposes for definitions and names resolve against the *live*
// catalog rather than against the transaction snapshot: pg_get_indexdef,
// pg_get_triggerdef, pg_get_functiondef, pg_get_ruledef, pg_get_viewdef,
// pg_get_constraintdef, pg_get_expr, format_type, regclass lookups and the like
// all read the catalog through the system cache, which is not isolated by the
// transaction. Matching the snapshot rows against the live rows of these
// catalogs is what turns a mixed observation into a retry instead of a torn
// metadata version.
var observedCatalogDigestParts = []observedCatalogDigestPart{
	{catalog: "pg_am"},
	{catalog: "pg_attribute", filter: "attrelid IN (SELECT oid FROM observed)"},
	{catalog: "pg_collation", filter: "collnamespace NOT IN (SELECT oid FROM temp_namespace)"},
	{catalog: "pg_constraint", filter: "conrelid IN (SELECT oid FROM observed)"},
	{catalog: "pg_conversion", filter: "connamespace NOT IN (SELECT oid FROM temp_namespace)"},
	{catalog: "pg_enum", filter: "enumtypid IN (SELECT oid FROM pg_catalog.pg_type WHERE typnamespace NOT IN (SELECT oid FROM temp_namespace))"},
	{catalog: "pg_index", filter: "indrelid IN (SELECT oid FROM observed)"},
	{catalog: "pg_language"},
	{catalog: "pg_namespace", filter: "oid NOT IN (SELECT oid FROM temp_namespace)"},
	{catalog: "pg_opclass", filter: "opcnamespace NOT IN (SELECT oid FROM temp_namespace)"},
	{catalog: "pg_operator", filter: "oprnamespace NOT IN (SELECT oid FROM temp_namespace)"},
	{catalog: "pg_proc", filter: "pronamespace NOT IN (SELECT oid FROM temp_namespace)"},
	{catalog: "pg_rewrite", filter: "ev_class IN (SELECT oid FROM observed)"},
	{catalog: "pg_trigger", filter: "tgrelid IN (SELECT oid FROM observed)"},
	{catalog: "pg_ts_config", filter: "cfgnamespace NOT IN (SELECT oid FROM temp_namespace)"},
	{catalog: "pg_type", filter: "typnamespace NOT IN (SELECT oid FROM temp_namespace)"},
}

// buildObservedCatalogDigestQuery fingerprints every catalog in
// observedCatalogDigestParts. A row contributes its insert and delete/update
// transaction IDs: an unchanged catalog produces the same count and sums in the
// snapshot and in the live database, while an insert changes the count and an
// update or delete changes the transaction IDs (the old tuple visible to the
// snapshot carries the deleting transaction as xmax; the live tuple carries it
// as xmin). Temporary-schema rows are excluded so another session's temporary
// tables do not restart the sync.
func buildObservedCatalogDigestQuery() string {
	parts := make([]string, 0, len(observedCatalogDigestParts))
	for i, part := range observedCatalogDigestParts {
		query := fmt.Sprintf("SELECT %d AS ord, '%s' AS catalog, count(*)::text AS row_count, COALESCE(sum(xmin::text::bigint),0)::text AS xmin_sum, COALESCE(sum(xmax::text::bigint),0)::text AS xmax_sum FROM pg_catalog.%s", i+1, part.catalog, part.catalog)
		if part.filter != "" {
			query += " WHERE " + part.filter
		}
		parts = append(parts, query)
	}
	return `WITH observed(oid) AS (SELECT unnest($1::oid[])), temp_namespace AS (
	SELECT oid FROM pg_catalog.pg_namespace
	WHERE nspname LIKE 'pg_temp%' OR nspname LIKE 'pg_toast_temp%'
)
SELECT ord, catalog, row_count, xmin_sum, xmax_sum FROM (` + strings.Join(parts, "\n\tUNION ALL\n\t") + `
) AS catalog ORDER BY ord`
}

// catalogObservationDigest fingerprints the catalogs for one observation.
func catalogObservationDigest(ctx context.Context, q catalogQueryer, observed []int) (string, error) {
	rows, err := q.QueryContext(ctx, buildObservedCatalogDigestQuery(), pq.Array(observed))
	if err != nil {
		return "", err
	}
	defer rows.Close()

	parts := make([]string, 0, len(observedCatalogDigestParts))
	for rows.Next() {
		var (
			ord                  int
			catalog              string
			rowCount, xmin, xmax string
		)
		if err := rows.Scan(&ord, &catalog, &rowCount, &xmin, &xmax); err != nil {
			return "", err
		}
		parts = append(parts, fmt.Sprintf("%d:%s:%s:%s:%s;", ord, catalog, rowCount, xmin, xmax))
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	return strings.Join(parts, ""), nil
}

// relationIdentityQuery counts the observed relations whose name no longer
// resolves to the relation OID the snapshot saw. to_regclass resolves names in
// the live catalog; a dropped OID renders as its numeric OID, so a rename, a
// move, a drop and a drop-and-recreate all differ from the snapshot's OID.
const relationIdentityQuery = `
SELECT count(*)
FROM unnest($1::oid[], $2::text[], $3::text[]) AS observed(oid, schema, name)
WHERE to_regclass(format('%I.%I', observed.schema, observed.name)) IS DISTINCT FROM observed.oid::regclass
`

// verifyObservedCatalog accepts an observation only if the live database still
// holds the catalog rows the snapshot read. The relations must still resolve from
// their snapshot names to their snapshot OIDs, and the definition-bearing
// catalogs must still have the same rows and tuple versions. Anything else means
// DDL committed while the schema was being read, and the observation is discarded
// so SyncDBSchema can read the catalog again from a new snapshot.
func verifyObservedCatalog(ctx context.Context, q catalogQueryer, identities []relationIdentity, snapshotDigest string) error {
	if len(identities) > 0 {
		oids := make([]int, 0, len(identities))
		schemas := make([]string, 0, len(identities))
		names := make([]string, 0, len(identities))
		for _, identity := range identities {
			oids = append(oids, identity.OID)
			schemas = append(schemas, identity.Schema)
			names = append(names, identity.Name)
		}
		var mismatched int
		if err := q.QueryRowContext(ctx, relationIdentityQuery, pq.Array(oids), pq.Array(schemas), pq.Array(names)).Scan(&mismatched); err != nil {
			return errors.Wrap(err, "failed to resolve the observed relations")
		}
		if mismatched > 0 {
			return errors.Wrapf(errSchemaObservationRaced, "%d observed relation(s) no longer resolve to the same object", mismatched)
		}
	}
	liveDigest, err := catalogObservationDigest(ctx, q, observedRelationOIDs(identities))
	if err != nil {
		return errors.Wrap(err, "failed to read the live catalog fingerprint")
	}
	if liveDigest != snapshotDigest {
		return errors.Wrap(errSchemaObservationRaced, "the definition-bearing catalogs changed")
	}
	return nil
}

// observedRelationOIDs returns the set of relation OIDs in identities. The digest
// query uses it to fingerprint only the rows of relations the sync observed.
func observedRelationOIDs(identities []relationIdentity) []int {
	oids := make([]int, 0, len(identities))
	for _, identity := range identities {
		oids = append(oids, identity.OID)
	}
	return oids
}
