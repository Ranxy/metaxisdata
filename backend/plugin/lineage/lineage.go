package lineage

import (
	"context"
	"fmt"

	"github.com/pkg/errors"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/algorithm"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/catalog"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/model"
)

var (
	ErrorEngineNotSupported = errors.New("engine not supported")
)

// AnalyzerVersion identifies the analysis rules this build implements. Bump it
// whenever a change can alter analyzer output — an omni/dialect upgrade, a rule
// change, or registering a new engine. The lineage runner compares it with the
// version stored per object and re-analyzes every mismatch, so a deployment that
// carries such a change refreshes lineage by itself; no manual backfill or
// "clear column_lineage_version" step is needed.
//
// Version 1 was the first value to ship. Version 2 comes with the omni pin that
// moved the SQL grammar under every analyzer. What it reads differently, measured
// against the engines each grammar targets: a parenthesised T-SQL view body parses
// where it did not; StarRocks stops reading `* EXCEPT`; and Doris stops reading a
// recursive CTE, `QUALIFY` over a window, a table-valued function in FROM, and the
// `insert()` string function — every one of them a statement the pinned Doris 4.1.4
// runs. Statements the engines themselves refuse became parse failures too (TiDB's
// `SOUNDS LIKE`, MariaDB's `VALUES ROW(…)`), which loses no valid SQL but does change
// what was stored. Version 3 recovers those statements in the analyzers instead of
// leaving them as failures: StarRocks reads the `* EXCEPT` list again, Doris recovers
// its five shapes, and MariaDB recovers a WITH clause standing before UPDATE or DELETE
// — so a definition version 2 stored as a failure stores its edges again, and the
// expression text it reports is the text the statement was written with. The
// per-engine detail is in .agents/docs/omni-grammar-support.md.
//
// Version 4 registers ClickHouse, which had no analyzer before it, so every object of
// that engine is analyzed for the first time and every other engine's answer is
// unchanged.
// Version 5 registers Hive: the pinned Hive grammar validates a statement but keeps no tree, so its
// dialect parses the token stream itself. A statement that previously stored "engine
// HIVE has no lineage analyzer" now stores its edges. Version 6 reads Hive's
// unnamed outputs back from the registry instead of inventing `_c<position>`, which
// named a column the engine never created for a `SELECT *, expr` view, an unaliased
// window and a struct field; those objects store their edges again under the names
// the metastore holds. Version 7 analyses three Hive shapes it used to report as
// gaps: an expression subquery contributes the columns it reads, a query body is read
// as a precedence tree so each set operation binds only the arms it combines, and an
// `INSERT … VALUES` writes rows without reading a relation and is understood rather
// than unmodelled. A definition that stored only a wildcard attribution from an
// enclosing relation — or a whole-chain attribution for arms an operation does not
// bind — stores the exact edges instead. Version 8 fixes four Hive answers that were
// wrong rather than missing: a `JOIN … USING` column of a derived table or a CTE is
// carried once, so a declared column list maps onto the columns the view has instead of
// onto every column after it shifted by one; a bare reference to that merged column reads
// one column of each joined relation instead of whichever the scope happened to pick; the
// name of an unnamed output the registry cannot report is left out instead of written
// down as a column the object does not have; and an `OVER w` reads the keys its `WINDOW`
// clause defines rather than the window's name as a column. A statement that stored one
// of those edges stores the corrected ones. Version 9 fixes three Hive answers that were
// wrong rather than missing: a relation qualified with another database is a relation of
// that database (refusing the qualifier failed the whole analysis with an unresolved
// relation, and the metastore qualifies every relation of a stored definition, so every
// Hive view that read another database stored no lineage at all); every write of a
// `FROM … INSERT … INSERT …` statement is read rather than only the first, because the
// query after it used to be skipped whole; and a grouping specification's own words are no
// longer part of the last key, so `GROUP BY a, b WITH ROLLUP` records a and b instead of
// `b WITH ROLLUP`. Those objects store the edges the statement has. Version 10 reads Hive's
// `LOAD DATA`, the statement that puts a file's rows into a table: the file names no
// relation, so the edge is `__file__` reading the table, the shape PostgreSQL's `COPY` and
// MySQL's `LOAD DATA` record. A definition that loads a table stored a diagnostic instead of
// an edge and now stores the edge. Version 11 changes ClickHouse's answers: a materialized
// view with a `TO` target writes to the table it feeds rather than to the view itself; a
// stored `COMMENT` before the body's `AS` is read; the server's backticked qualified
// parameterized-view call resolves to the view it names rather than to a phantom qualified
// table; grouping-set keys are the grouped columns and expressions rather than the
// parenthesized sets; a recovered `WITH … INSERT` keeps keyword-spelled declared column
// names; `SELECT *` omits MATERIALIZED and ALIAS columns; and a wildcard over a relation
// whose columns the registry does not describe fills every declared view column it spans.
// Those definitions store the corrected edges.
const AnalyzerVersion = "11"

// UnsupportedStatementError reports a *partial* analysis: SQL that parsed but
// contains something the analyzer could not represent — a statement shape it does
// not model, or a reference that resolved to nothing. The relations returned
// alongside it are the ones it did find, and a caller is expected to keep them,
// while the diagnostics say what is missing so a gap never reads as "this input
// has no lineage".
//
// They are structured rather than a sentence because the causes call for different
// action: "not modelled" is a coverage gap in the analyzer, "unresolved reference"
// is usually the SQL naming something it cannot see, and a caller that only has the
// text can act on neither. Error renders them the way an operator log and a stored
// version message carry them.
//
// A parse error is not this: unparseable input yields no result at all, and an
// analyzer reports that with its own error type rather than this one.
type UnsupportedStatementError struct {
	// Diagnostics lists what the analysis could not represent, in the order it
	// found it, deduplicated and bounded.
	Diagnostics []model.Diagnostic
	// Omitted counts the diagnostics the bound left out, so the message says how
	// many it does not name instead of hiding them.
	Omitted int
}

func (e *UnsupportedStatementError) Error() string {
	return "analysis errors: " + model.FormatDiagnostics(e.Diagnostics, e.Omitted)
}

// AnalyzeRelationFunc analyzes exactly one statement and returns its column
// relations. It must not accept multi-statement input itself: the split lives
// above the dialects, or every engine ends up with its own multi-statement policy
// and they disagree — which is how one engine came to analyze a MANUAL_SQL script
// whole while another rejected it and the runner cleared the object's lineage.
type AnalyzeRelationFunc func(ctx context.Context, sql string, cat catalog.Provide) ([]model.ColumnRelation, error)

// ScriptSplitter splits a script into the statements it contains, dropping the
// ones that carry no SQL (blank lines and comments). It is a lexical scan, so it
// works on text the parser would reject; parsing stays the analyzer's job.
type ScriptSplitter func(sql string) []string

// EngineRegistration binds one engine to its single-statement analyzer and the
// splitter that feeds it one statement at a time. A dialect exports one, and the
// process assembles the whole set where it is built.
type EngineRegistration struct {
	Engine  storepb.Engine
	Analyze AnalyzeRelationFunc
	// Split may be nil for an analyzer defined for a whole script.
	Split ScriptSplitter
	// FoldIdentifierNames declares that the engine binds an identifier by its content
	// rather than by its bytes, so `users` and `Users` name one object. It is a fact
	// about the engine's SQL dialect, and the dialect is the only one that can state it:
	// T-SQL under its default collation sets it, MySQL on a case-sensitive filesystem
	// and PostgreSQL's unquoted names do not.
	//
	// The dialect's own analyzer obeys it too — the scope resolver compares names by the
	// same rule — and this field is how the layers above learn it: see
	// Analyzer.FoldsIdentifiers and Analyzer.CanonicalIdentifier.
	FoldIdentifierNames bool
}

// Analyzer resolves SQL against an explicit set of per-engine analyzers and the
// catalog they read metadata from.
//
// The set is a value the caller owns rather than package state an init function
// fills in: which engines exist is a compile-time fact, and a process that holds
// its own analyzer cannot have the registry change under it — or disagree with a
// test about what is registered.
type Analyzer struct {
	catalog catalog.Provide
	engines map[storepb.Engine]engineAnalyzer
}

// engineAnalyzer is one engine's registered pair.
type engineAnalyzer struct {
	analyze AnalyzeRelationFunc
	split   ScriptSplitter
	// foldIdentifierNames is the registration's own answer to
	// EngineRegistration.FoldIdentifierNames, kept so a caller can ask the engine's rule
	// without an analysis.
	foldIdentifierNames bool
}

// NewAnalyzer assembles an analyzer over cat and an explicit set of engines. A
// duplicate engine is a programming error in the assembly list, not a runtime
// condition: it means two dialects claim the same engine.
func NewAnalyzer(cat catalog.Provide, registrations ...EngineRegistration) *Analyzer {
	engines := make(map[storepb.Engine]engineAnalyzer, len(registrations))
	for _, registration := range registrations {
		if _, dup := engines[registration.Engine]; dup {
			panic(fmt.Sprintf("two lineage analyzers registered for %s", registration.Engine))
		}
		engines[registration.Engine] = engineAnalyzer{
			analyze:             registration.Analyze,
			split:               registration.Split,
			foldIdentifierNames: registration.FoldIdentifierNames,
		}
	}
	return &Analyzer{catalog: cat, engines: engines}
}

// Supports reports whether engine has a registered analyzer.
func (a *Analyzer) Supports(engine storepb.Engine) bool {
	_, ok := a.engines[engine]
	return ok
}

// FoldsIdentifiers reports whether engine binds an identifier case-insensitively. A
// caller that records an object a statement named asks here before comparing that name
// with the registry's own spelling; an engine that is not registered answers false,
// because nothing is known about how it names things.
func (a *Analyzer) FoldsIdentifiers(engine storepb.Engine) bool {
	return a.engines[engine].foldIdentifierNames
}

// CanonicalIdentifier returns the registry's identity for an object a statement names,
// which is the spelling the registry registered it under. A producer outside the
// analyzers — the reported-statement classifier, for one — records edges from SQL it
// parses itself, and an engine that binds identifiers case-insensitively may have it
// name `users` for the object the registry holds as `Users`; without this the edge would
// point at a GUID the registry does not have, and the graph would draw a node beside the
// object it belongs to instead of the object itself.
//
// It answers id unchanged when the engine does not fold, when the registry does not know
// the object, or when the registry could not be read: a name no one can resolve is better
// recorded as written than dropped, and the analyzer reports the catalog failure as its
// own gap.
func (a *Analyzer) CanonicalIdentifier(ctx context.Context, engine storepb.Engine, id model.ObjectIdentifier) model.ObjectIdentifier {
	if a.catalog == nil || !a.FoldsIdentifiers(engine) {
		return id
	}
	meta, err := a.catalog.GetTable(catalog.WithIdentifierFolding(ctx), id)
	if err != nil || meta == nil || meta.ID.Name == "" {
		return id
	}
	return meta.ID
}

// SplitScript splits a script into the statements it holds, using engine's splitter.
//
// Analyze splits internally, so a caller that has to see each statement on its own —
// the application-SQL ingest path fingerprints them separately — must cut the script
// exactly the same way. It asks here rather than reaching for a splitter of its own,
// because two splitters would eventually disagree about what one statement is.
//
// An unregistered engine yields nothing; an engine registered without a splitter
// yields its input whole, which is what Analyze does with it.
func (a *Analyzer) SplitScript(engine storepb.Engine, sql string) []string {
	registered, ok := a.engines[engine]
	if !ok {
		return nil
	}
	if registered.split == nil {
		return []string{sql}
	}
	return registered.split(sql)
}

// Analyze analyzes every statement in sql and returns their merged column
// relations.
//
// The script is split here, at the boundary above the dialects, because a dialect
// analyzer is defined for exactly one statement: it resolves names against a
// scope built from that one statement, and sharing the scope across statements
// made an unqualified column in a later statement resolve against an earlier
// one's relations.
//
// A statement that cannot be parsed fails the whole script, and the caller is
// expected to discard what it stored for the object: nothing about a script whose
// text does not parse can be trusted. A statement an analyzer merely cannot
// represent is different — its diagnostics are reported beside the edges the other
// statements produced, so a coverage gap never discards real lineage.
func (a *Analyzer) Analyze(ctx context.Context, engine storepb.Engine, sql string) ([]model.ColumnRelation, error) {
	registered, ok := a.engines[engine]
	if !ok {
		return nil, ErrorEngineNotSupported
	}
	if registered.split == nil {
		return registered.analyze(ctx, sql, a.catalog)
	}

	var (
		edges       = algorithm.NewEdgeSet()
		diagnostics []model.Diagnostic
		omitted     int
	)
	for _, statement := range registered.split(sql) {
		relations, err := registered.analyze(ctx, statement, a.catalog)
		if err != nil {
			var unsupported *UnsupportedStatementError
			if !errors.As(err, &unsupported) {
				return nil, err
			}
			diagnostics = append(diagnostics, unsupported.Diagnostics...)
			omitted += unsupported.Omitted
		}
		for _, relation := range relations {
			edges.Add(relation)
		}
	}
	if len(diagnostics) > 0 {
		merged, dropped := boundDiagnostics(diagnostics, omitted)
		return edges.Edges(), &UnsupportedStatementError{Diagnostics: merged, Omitted: dropped}
	}
	return edges.Edges(), nil
}

// gapLimit bounds how many statements' diagnostics one merged list names. A
// statement bounds its own notes the same way, but a long script would add them
// up, and the message is stored on the lineage version: a dump with hundreds of
// unsynced references must not be able to grow it without bound.
const gapLimit = 10

// boundDiagnostics keeps the first occurrence of each note and counts how many the
// limit left out.
func boundDiagnostics(notes []model.Diagnostic, omitted int) ([]model.Diagnostic, int) {
	seen := make(map[model.Diagnostic]struct{}, len(notes))
	merged := make([]model.Diagnostic, 0, min(len(notes), gapLimit))
	for _, note := range notes {
		if _, ok := seen[note]; ok {
			continue
		}
		seen[note] = struct{}{}
		if len(merged) >= gapLimit {
			omitted++
			continue
		}
		merged = append(merged, note)
	}
	return merged, omitted
}
