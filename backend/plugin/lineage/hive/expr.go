package hive

import (
	"fmt"
	"strings"

	hiveparser "github.com/bytebase/omni/hive/parser"

	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/algorithm"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/model"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/scope"
)

// aggregateFunctions are the functions a GROUP BY groups: a select item carrying one
// is an AGGREGATE transformation, and the query's group keys travel with it. Hive's
// window-only functions are not here; they are recognised by their OVER clause.
var aggregateFunctions = map[string]bool{
	"APPROX_COUNT_DISTINCT": true,
	"AVG":                   true,
	"COLLECT_LIST":          true,
	"COLLECT_SET":           true,
	"COUNT":                 true,
	"COVAR_POP":             true,
	"COVAR_SAMP":            true,
	"HISTOGRAM_NUMERIC":     true,
	"MAX":                   true,
	"MIN":                   true,
	"PERCENTILE":            true,
	"PERCENTILE_APPROX":     true,
	"REGR_AVGX":             true,
	"REGR_AVGY":             true,
	"REGR_COUNT":            true,
	"REGR_INTERCEPT":        true,
	"REGR_R2":               true,
	"REGR_SLOPE":            true,
	"STDDEV":                true,
	"STDDEV_POP":            true,
	"STDDEV_SAMP":           true,
	"SUM":                   true,
	"VARIANCE":              true,
	"VAR_POP":               true,
	"VAR_SAMP":              true,
}

// expressionText returns the text an expression was written with, with its runs of
// whitespace collapsed so a multi-line statement and its one-line form read alike.
func (a *Analyzer) expressionText(span *exprSpan) string {
	if !span.valid() {
		return ""
	}
	start := a.tokens[span.from].Loc.Start
	end := a.tokens[span.to-1].Loc.End
	if start < 0 || end > len(a.sql) || start >= end {
		return ""
	}
	return strings.Join(strings.Fields(a.sql[start:end]), " ")
}

// collectColumns reads the column references an expression names, in the order they
// appear.
//
// The scan is token-level because the expression has no tree: a run of identifiers
// joined by dots is a name, and what the run means depends on the scope. `t.c` is
// relation t's column c when t names a relation in scope; otherwise it is column t,
// a struct, with c a field of it — Hive addresses a struct field exactly the way SQL
// addresses a qualified column. A run that is a function's name is not a column, and
// an identifier right after AS is a type name, not a column (CAST(x AS my_type)).
func (a *Analyzer) collectColumns(span *exprSpan, sp *scope.Scope) []scope.ColumnRef {
	if !span.valid() {
		return nil
	}
	columns := make([]scope.ColumnRef, 0, 4)
	for i := span.from; i < span.to; {
		token := a.tokens[i]
		switch token.Type {
		case hiveparser.TokLParen:
			// A parenthesised query reads its own columns from its own relations: those
			// are what the enclosing value depends on, or what decides which rows a
			// predicate keeps. It is analyzed on its own scope and reports the columns it
			// read, already resolved.
			if i+1 < span.to && a.queryStartsAt(i+1) {
				columns = append(columns, a.analyzeSubquery(i, sp)...)
				i = a.matchingParen(i)
				continue
			}
			i++
		case hiveparser.TokIdentifier:
			run, next := a.identifierRun(i, span.to)
			if next < span.to && a.tokens[next].Type == hiveparser.TokLParen {
				// A function's own name: its arguments are scanned inside the parentheses.
				i = next
				continue
			}
			if i > span.from && isWord(a.tokens[i-1], "AS") {
				// A type name in CAST(x AS type): not a column.
				i = next
				continue
			}
			if i > span.from && isWord(a.tokens[i-1], "OVER") {
				// `OVER w` names a window, not a column. The value depends on the keys
				// the statement's WINDOW clause defines for that window.
				if spec := a.namedWindow(a.tokens[i]); spec != nil {
					columns = append(columns, a.collectColumns(&exprSpan{from: spec.from + 1, to: spec.to - 1}, sp)...)
				} else {
					a.diagnostics.NotModelled("a window this statement does not define", identifierName(a.tokens[i]))
				}
				i = next
				continue
			}
			if ref := columnRefFromRun(run, sp); ref.Column != "" {
				columns = append(columns, a.mergedJoinSources(run, ref)...)
			}
			i = next
		default:
			// A keyword that spells a name: `type`, `status`, `comment`, `key` and most
			// other words the lexer classifies as keywords are non-reserved, so an
			// ordinary column can carry one. Only the relation in scope can say whether
			// this word is a name or part of the expression's structure (`CASE`, `WHEN`,
			// `END`, an interval unit), so the column it offers decides.
			if !nameToken(token) {
				i++
				continue
			}
			run, next := a.identifierRun(i, span.to)
			if next < span.to && a.tokens[next].Type == hiveparser.TokLParen {
				// A function's name, which may be a keyword too (`if(...)`).
				i = next
				continue
			}
			if a.isIntervalUnit(i) {
				// The unit of an INTERVAL literal or the unit position of EXTRACT is part
				// of the expression whatever a relation calls its columns.
				i = next
				continue
			}
			offers, undecided := a.offersAnyColumn(sp, identifierName(token))
			if !offers {
				if undecided && a.singleNameExpression(span, i) {
					// A word that is the whole expression is a column reference, and no
					// relation in scope could say which column: reported rather than
					// dropped, because that answer differs from "no lineage".
					a.diagnostics.NotModelled("a column whose name is also a keyword, in a relation the registry does not describe", identifierName(token))
				}
				i = next
				continue
			}
			if ref := columnRefFromRun(run, sp); ref.Column != "" {
				columns = append(columns, a.mergedJoinSources(run, ref)...)
			}
			i = next
		}
	}
	return columns
}

// intervalUnits are the words an INTERVAL literal and EXTRACT may spell its unit with.
var intervalUnits = map[string]bool{
	"YEAR": true, "YEARS": true, "QUARTER": true, "QUARTERS": true,
	"MONTH": true, "MONTHS": true, "WEEK": true, "WEEKS": true,
	"DAY": true, "DAYS": true, "HOUR": true, "HOURS": true,
	"MINUTE": true, "MINUTES": true, "SECOND": true, "SECONDS": true,
	"MILLISECOND": true, "MILLISECONDS": true, "MICROSECOND": true, "MICROSECONDS": true,
}

// isIntervalUnit reports whether the token at i is the unit word of an INTERVAL literal
// (`INTERVAL 1 DAY`) or of EXTRACT's unit position (`EXTRACT(YEAR FROM d)`). Both are part
// of the expression even when a relation happens to have a column of that name.
func (a *Analyzer) isIntervalUnit(i int) bool {
	if !intervalUnits[strings.ToUpper(identifierName(a.tokens[i]))] {
		return false
	}
	previous := i - 1
	if previous < 0 {
		return false
	}
	if isWord(a.tokens[previous], "INTERVAL") {
		return true
	}
	if previous > 0 && a.tokens[previous].Type == hiveparser.TokLParen && isWord(a.tokens[previous-1], "EXTRACT") {
		return true
	}
	return previous > 0 && !nameToken(a.tokens[previous]) && isWord(a.tokens[previous-1], "INTERVAL")
}

// singleNameExpression reports whether the token at i is the whole expression. That is
// what makes an undecidable keyword a column reference rather than part of the
// expression's structure: `SELECT type FROM t` reads a column, while the CASE of
// `CASE WHEN … END` structures the expression around it.
func (a *Analyzer) singleNameExpression(span *exprSpan, i int) bool {
	if i != span.from {
		return false
	}
	run, next := a.identifierRun(i, span.to)
	return len(run) == 1 && next == span.to
}

// mergedJoinSources returns the columns a name reads. A name that a `JOIN … USING`
// merges reads one column from each relation the join combines, and that is decided by
// the USING list rather than by the metadata: without a registry the scope can only pick
// one of them, and the pick would differ from the answer the metadata gives.
func (a *Analyzer) mergedJoinSources(run []string, ref scope.ColumnRef) []scope.ColumnRef {
	if len(run) != 1 {
		return []scope.ColumnRef{ref}
	}
	merged := a.mergedJoinColumns[ref.Column]
	if len(merged) == 0 {
		return []scope.ColumnRef{ref}
	}
	return merged
}

// identifierRun reads the identifiers joined by dots starting at i, returning their
// names and the index after the run.
func (a *Analyzer) identifierRun(start, limit int) ([]string, int) {
	run := make([]string, 0, 3)
	i := start
	for i < limit {
		if !nameToken(a.tokens[i]) {
			break
		}
		run = append(run, identifierName(a.tokens[i]))
		i++
		if i+1 < limit && a.tokens[i].Type == hiveparser.TokDot && nameToken(a.tokens[i+1]) {
			i++
			continue
		}
		break
	}
	return run, i
}

// columnRefFromRun decides what a dotted name means in the current scope.
func columnRefFromRun(run []string, sp *scope.Scope) scope.ColumnRef {
	switch len(run) {
	case 0:
		return scope.ColumnRef{}
	case 1:
		return scope.ColumnRef{Column: run[0]}
	case 2:
		if _, ok := sp.FindTable(run[0]); ok {
			return scope.ColumnRef{Table: run[0], Column: run[1]}
		}
		// Not a relation: the first part is a column and the rest is its struct field.
		return scope.ColumnRef{Column: run[0]}
	default:
		// Three parts are either [database.]table.column or the field path of a column:
		// Hive has no schema level, so a view's expanded text writes a struct field as
		// `table.column.field` and addresses an ordinary column as `table.column`.
		if _, ok := sp.FindTable(run[len(run)-2]); ok {
			return scope.ColumnRef{Schema: run[0], Table: run[len(run)-2], Column: run[len(run)-1]}
		}
		if _, ok := sp.FindTable(run[0]); ok {
			return scope.ColumnRef{Table: run[0], Column: run[1]}
		}
		return scope.ColumnRef{Column: run[0]}
	}
}

// queryStartsAt reports whether a query starts at a token index inside a span.
func (a *Analyzer) queryStartsAt(index int) bool {
	if index >= len(a.tokens) {
		return false
	}
	return isWord(a.tokens[index], "SELECT") || isWord(a.tokens[index], "WITH")
}

// analyzeSubquery analyzes the parenthesised query opened at openParen on its own
// scope and returns the columns it read, resolved against the relations that query
// owns. Its own result edges are suppressed: the statement the expression belongs to
// emits them once, against the value or the row set the expression produces.
func (a *Analyzer) analyzeSubquery(openParen int, outer *scope.Scope) []scope.ColumnRef {
	end := a.matchingParen(openParen)
	sub := &parser{sql: a.sql, tokens: a.tokens, pos: openParen + 1}
	nested, err := sub.parseQuery()
	if err != nil || sub.pos > end-1 {
		// The grammar accepted the statement, so a shape this parser cannot read is a
		// reported gap rather than a guessed answer.
		a.diagnostics.NotModelled("a subquery inside an expression", "")
		return nil
	}
	previous := a.inSetOpArm
	a.inSetOpArm = true
	a.pushScope()
	nestedScope := a.currentScope()
	a.processQuery(nested)
	a.popScope()
	a.inSetOpArm = previous
	// The subquery consumed the rows its own predicate shaped, so those influences
	// belong to the query that reads it.
	a.influences.Inherit(nestedScope, outer)
	refs := make([]scope.ColumnRef, 0, 4)
	for _, column := range algorithm.ResolveOutputColumns(nestedScope, nestedScope.GetOutputColumns()) {
		refs = append(refs, scope.Refs(column.Sources)...)
	}
	return refs
}

// spanHasSubquery reports whether an expression contains a parenthesised query. An
// aggregate inside one is that query's, not the enclosing relation's.
func (a *Analyzer) spanHasSubquery(span *exprSpan) bool {
	if !span.valid() {
		return false
	}
	for i := span.from; i < span.to; i++ {
		if a.tokens[i].Type == hiveparser.TokLParen && i+1 < span.to && a.queryStartsAt(i+1) {
			return true
		}
	}
	return false
}

// matchingParen returns the index just past the parenthesis opened at index.
func (a *Analyzer) matchingParen(index int) int {
	depth := 0
	for i := index; i < len(a.tokens); i++ {
		switch a.tokens[i].Type {
		case hiveparser.TokLParen:
			depth++
		case hiveparser.TokRParen:
			depth--
			if depth == 0 {
				return i + 1
			}
		default:
			// A token inside the parentheses that does not nest.
		}
	}
	return len(a.tokens)
}

// isDerived reports whether an expression computes its value rather than naming a
// column outright. A bare (possibly qualified) name is not derived; everything else is.
func (a *Analyzer) isDerived(span *exprSpan) bool {
	if !span.valid() {
		return false
	}
	if _, ok := a.bareColumnName(span); ok {
		return false
	}
	return true
}

// bareColumnName returns the name a bare column reference would give its output, which
// is the last part of the dotted name.
func (a *Analyzer) bareColumnName(span *exprSpan) (string, bool) {
	if !span.valid() {
		return "", false
	}
	run, next := a.identifierRun(span.from, span.to)
	if next != span.to || len(run) == 0 {
		return "", false
	}
	return run[len(run)-1], true
}

// inferredAlias names an unaliased select item the way Hive names it: a bare column
// reference contributes its own name, and anything else is `_c<position>`. The
// second rule is measured, not guessed: Hive 4.0.1 answers `_c0`, `_c1` for
// `SELECT id + 1, upper(label)`, and its expanded view text carries no alias either,
// so a computed column's edge has to name the column the metastore holds.
func (a *Analyzer) inferredAlias(span *exprSpan, position int) string {
	if name, ok := a.bareColumnName(span); ok {
		return name
	}
	// The name is this analyzer's own invention: it is the right name for a statement's
	// result column but says nothing about the columns of a stored object, so it is
	// recorded and a caller that needs a registry name reports the gap instead.
	alias := fmt.Sprintf("_c%d", position)
	a.generatedAliases[alias] = struct{}{}
	return alias
}

// classifyExpression describes what an expression does, for the edge's transformation.
func (a *Analyzer) classifyExpression(span *exprSpan, groupKeys []string) model.Transformation {
	text := a.expressionText(span)
	inner := a.trimParens(span)
	if !inner.valid() {
		return model.NewProjectTransformation(text)
	}
	// CASE is a value-shaping expression whatever else it contains.
	if isWord(a.tokens[inner.from], "CASE") {
		return model.NewCaseTransformation(text)
	}
	if overIndex, ok := a.topLevelWord(inner, "OVER"); ok {
		// `f(...) OVER (...)` is a window function even though the call alone does not
		// span the expression.
		call := &exprSpan{from: inner.from, to: overIndex}
		if name, ok := a.functionCallSpan(call); ok {
			partitionBy, orderBy := a.windowKeys(inner, overIndex)
			return model.NewWindowTransformation(strings.ToUpper(name), text, partitionBy, orderBy)
		}
	}
	if name, ok := a.functionCallSpan(inner); ok {
		function := strings.ToUpper(name)
		if aggregateFunctions[function] {
			return model.NewAggregateTransformation(function, text, groupKeys)
		}
		return model.NewFunctionTransformation(function, text, a.argumentTexts(inner))
	}
	if opName, ok := a.topLevelOperator(inner); ok {
		return model.NewOperatorTransformation(opName, text)
	}
	return model.NewProjectTransformation(text)
}

// trimParens removes parentheses that wrap the whole expression.
func (a *Analyzer) trimParens(span *exprSpan) *exprSpan {
	current := span
	for current.valid() && a.tokens[current.from].Type == hiveparser.TokLParen {
		closing := a.matchingParen(current.from) - 1
		if closing <= current.from || closing != current.to-1 {
			return current
		}
		current = &exprSpan{from: current.from + 1, to: closing}
	}
	return current
}

// functionCallSpan reports the name of the function the expression is a call to.
func (a *Analyzer) functionCallSpan(span *exprSpan) (string, bool) {
	if !span.valid() {
		return "", false
	}
	run, next := a.identifierRun(span.from, span.to)
	if len(run) == 0 || next >= span.to || a.tokens[next].Type != hiveparser.TokLParen {
		return "", false
	}
	if a.matchingParen(next) != span.to {
		// The call is only part of the expression: `f(x) + 1` is an operator expression.
		return "", false
	}
	return run[len(run)-1], true
}

// argumentTexts returns the source text of each argument of the call the span is.
func (a *Analyzer) argumentTexts(span *exprSpan) []string {
	_, open := a.identifierRun(span.from, span.to)
	if open >= span.to || a.tokens[open].Type != hiveparser.TokLParen {
		return nil
	}
	closing := a.matchingParen(open) - 1
	var arguments []string
	start := open + 1
	depth := 0
	for i := open + 1; i < closing; i++ {
		switch a.tokens[i].Type {
		case hiveparser.TokLParen:
			depth++
		case hiveparser.TokRParen:
			depth--
		case hiveparser.TokComma:
			if depth == 0 {
				arguments = append(arguments, a.expressionText(&exprSpan{from: start, to: i}))
				start = i + 1
			}
		default:
			// A token that neither nests nor separates arguments.
		}
	}
	if start < closing {
		arguments = append(arguments, a.expressionText(&exprSpan{from: start, to: closing}))
	}
	return arguments
}

// windowKeys reads the PARTITION BY and ORDER BY column names of an OVER clause, which
// is either an inline window spec or the name of one the WINDOW clause defines.
func (a *Analyzer) windowKeys(span *exprSpan, over int) (partitionBy, orderBy []string) {
	if over+1 >= span.to {
		return nil, nil
	}
	if a.tokens[over+1].Type == hiveparser.TokLParen {
		return a.windowSpecKeys(over + 1)
	}
	if spec := a.namedWindow(a.tokens[over+1]); spec != nil {
		return a.windowSpecKeys(spec.from)
	}
	return nil, nil
}

// windowSpecKeys reads the PARTITION BY and ORDER BY keys inside a window spec, whose
// opening parenthesis is at open.
func (a *Analyzer) windowSpecKeys(open int) (partitionBy, orderBy []string) {
	closing := a.matchingParen(open) - 1
	depth := 0
	clause := ""
	start := open + 1
	flush := func(end int) {
		if start >= end {
			return
		}
		keys := a.keyNames(&exprSpan{from: start, to: end})
		switch clause {
		case "partition":
			partitionBy = append(partitionBy, keys...)
		case "order":
			orderBy = append(orderBy, keys...)
		default:
			// A clause of the window that names no key.
		}
	}
	for i := open + 1; i < closing; i++ {
		token := a.tokens[i]
		switch token.Type {
		case hiveparser.TokLParen:
			depth++
		case hiveparser.TokRParen:
			depth--
		default:
			// A token that does not nest.
		}
		if depth != 0 {
			continue
		}
		if isWord(token, "PARTITION") {
			flush(i)
			if i+1 < closing && isWord(a.tokens[i+1], "BY") {
				clause = "partition"
				start = i + 2
				i++
				continue
			}
		}
		if isWord(token, "ORDER") {
			flush(i)
			if i+1 < closing && isWord(a.tokens[i+1], "BY") {
				clause = "order"
				start = i + 2
				i++
			}
		}
	}
	flush(closing)
	return partitionBy, orderBy
}

// namedWindow returns the spec of the window the statement's WINDOW clause defines under
// this name, or nil when it defines none.
func (a *Analyzer) namedWindow(token hiveparser.Token) *exprSpan {
	if len(a.namedWindows) == 0 || !nameToken(token) {
		return nil
	}
	spec := a.namedWindows[strings.ToLower(identifierName(token))]
	if spec == nil || spec.from >= len(a.tokens) || a.tokens[spec.from].Type != hiveparser.TokLParen {
		return nil
	}
	return spec
}

// keyNames reads the names a clause's comma-separated items name.
func (a *Analyzer) keyNames(span *exprSpan) []string {
	var names []string
	start := span.from
	depth := 0
	flush := func(end int) {
		if start >= end {
			return
		}
		text := a.expressionText(&exprSpan{from: start, to: end})
		if text != "" {
			names = append(names, text)
		}
	}
	for i := span.from; i < span.to; i++ {
		switch a.tokens[i].Type {
		case hiveparser.TokLParen:
			depth++
		case hiveparser.TokRParen:
			depth--
		case hiveparser.TokComma:
			if depth == 0 {
				flush(i)
				start = i + 1
			}
		default:
			// A token that neither nests nor separates keys.
		}
	}
	flush(span.to)
	return names
}

// topLevelOperator returns the name of the outermost operator an expression applies.
func (a *Analyzer) topLevelOperator(span *exprSpan) (string, bool) {
	depth := 0
	for i := span.from; i < span.to; i++ {
		token := a.tokens[i]
		switch token.Type {
		case hiveparser.TokLParen, hiveparser.TokLSquare, hiveparser.TokLCurly:
			depth++
		case hiveparser.TokRParen, hiveparser.TokRSquare, hiveparser.TokRCurly:
			depth--
		default:
			// A token that does not nest.
		}
		if depth != 0 {
			continue
		}
		if name, ok := operatorName(token); ok {
			return name, true
		}
	}
	return "", false
}

// topLevelWord returns the index of the first occurrence of a word at depth zero.
func (a *Analyzer) topLevelWord(span *exprSpan, word string) (int, bool) {
	depth := 0
	for i := span.from; i < span.to; i++ {
		token := a.tokens[i]
		switch token.Type {
		case hiveparser.TokLParen, hiveparser.TokLSquare, hiveparser.TokLCurly:
			depth++
		case hiveparser.TokRParen, hiveparser.TokRSquare, hiveparser.TokRCurly:
			depth--
		default:
			if depth == 0 && isWord(token, word) {
				return i, true
			}
		}
	}
	return -1, false
}

// containsAggregate reports whether an expression calls an aggregate function. A
// table-wide aggregate such as COUNT(*) depends on the rows of every relation in scope
// even though it names no column.
func (a *Analyzer) containsAggregate(span *exprSpan) bool {
	if !span.valid() {
		return false
	}
	for i := span.from; i < span.to; {
		if a.tokens[i].Type != hiveparser.TokIdentifier {
			i++
			continue
		}
		run, next := a.identifierRun(i, span.to)
		if next < span.to && a.tokens[next].Type == hiveparser.TokLParen && aggregateFunctions[strings.ToUpper(run[len(run)-1])] {
			return true
		}
		i = next
	}
	return false
}

// operatorName names an operator token the way the model's OpType spells one.
func operatorName(token hiveparser.Token) (string, bool) {
	switch token.Type {
	case hiveparser.TokPlus:
		return "ADDITION", true
	case hiveparser.TokMinus:
		return "SUBTRACTION", true
	case hiveparser.TokStar:
		return "MULTIPLICATION", true
	case hiveparser.TokDivide:
		return "DIVISION", true
	case hiveparser.TokMod, hiveparser.TokDiv:
		return "MODULO", true
	case hiveparser.TokConcatenate:
		return "CONCATENATION", true
	case hiveparser.TokEqual, hiveparser.TokEqualNS:
		return "EQUALS", true
	case hiveparser.TokNotEqual:
		return "NOT_EQUALS", true
	case hiveparser.TokLessThan:
		return "LESS_THAN", true
	case hiveparser.TokGreaterThan:
		return "GREATER_THAN", true
	case hiveparser.TokLessThanOrEqualTo:
		return "LESS_OR_EQUAL", true
	case hiveparser.TokGreaterThanOrEqualTo:
		return "GREATER_OR_EQUAL", true
	case hiveparser.TokAmpersand:
		return "BIT_AND", true
	case hiveparser.TokBitwiseOr:
		return "BIT_OR", true
	case hiveparser.TokBitwiseXor:
		return "BIT_XOR", true
	case hiveparser.TokTilde:
		return "BIT_NOT", true
	}
	if token.Quoted {
		return "", false
	}
	switch strings.ToUpper(token.Str) {
	case "AND":
		return "LOGICAL_AND", true
	case "OR":
		return "LOGICAL_OR", true
	case "NOT":
		return "LOGICAL_NOT", true
	case "LIKE", "RLIKE", "REGEXP", "ILIKE":
		return strings.ToUpper(token.Str), true
	case "IN":
		return "IN", true
	case "BETWEEN":
		return "BETWEEN", true
	case "IS":
		return "IS", true
	default:
		return "", false
	}
}
