package clickhouse

import (
	"reflect"
	"strings"

	nodes "github.com/bytebase/omni/clickhouse/parser"

	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/model"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/scope"
)

// ---------------------------------------------------------------------------
// Names and text
// ---------------------------------------------------------------------------

// nodeOrNil returns nil for a node that is nil, including a typed nil pointer. An
// interface holding a nil pointer is not equal to nil, and every entry point that
// can be handed an optional AST field normalizes it here first.
func nodeOrNil(node nodes.Node) nodes.Node {
	if node == nil {
		return nil
	}
	value := reflect.ValueOf(node)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		if value.IsNil() {
			return nil
		}
	default:
	}
	return node
}

// unwrapParens removes the parentheses an expression is wrapped in.
func unwrapParens(expr nodes.Node) nodes.Node {
	for {
		paren, ok := nodeOrNil(expr).(*nodes.ParenExpr)
		if !ok || paren == nil || paren.Expr == nil {
			return expr
		}
		expr = paren.Expr
	}
}

// exprTextOf returns the statement text the expression was written with.
//
// Every ClickHouse node carries byte offsets into the statement, so the text is a
// slice rather than a reconstruction. That matters beyond tidiness: the engine
// names an output column after the text the query holds, so a respelt expression
// would put a column in the registry the engine never reports.
func (a *Analyzer) exprTextOf(expr nodes.Node) string {
	if nodeOrNil(expr) == nil {
		return ""
	}
	start, end := expr.StartPos(), expr.EndPos()
	if start < 0 || end > len(a.sql) || start >= end {
		return ""
	}
	return normalizeExpressionText(a.sql[start:end])
}

// normalizeExpressionText collapses a whitespace run to one space. Whitespace
// inside a string literal is content, so only runs are collapsed, never removed.
func normalizeExpressionText(text string) string {
	var builder strings.Builder
	builder.Grow(len(text))
	pendingSpace := false
	var quote rune
	for _, r := range text {
		if quote != 0 {
			_, _ = builder.WriteRune(r)
			if r == quote {
				quote = 0
			}
			continue
		}
		switch r {
		case '\'', '"', '`':
			if pendingSpace {
				_ = builder.WriteByte(' ')
				pendingSpace = false
			}
			quote = r
			_, _ = builder.WriteRune(r)
		case ' ', '\t', '\r', '\n':
			pendingSpace = true
		default:
			if pendingSpace {
				_ = builder.WriteByte(' ')
				pendingSpace = false
			}
			_, _ = builder.WriteRune(r)
		}
	}
	return strings.TrimSpace(builder.String())
}

// identifierOf maps one identifier onto a scope column reference. ClickHouse
// addresses an object as [database.]table.column, so the qualifier is the database
// — the level this engine has in place of a schema.
func identifierOf(ident *nodes.IdentExpr) (scope.ColumnRef, bool) {
	if ident == nil || len(ident.Parts) == 0 {
		return scope.ColumnRef{}, false
	}
	parts := ident.Parts
	switch len(parts) {
	case 1:
		if parts[0] == "" {
			return scope.ColumnRef{}, false
		}
		return scope.ColumnRef{Column: parts[0]}, true
	case 2:
		return scope.ColumnRef{Table: parts[0], Column: parts[1]}, true
	default:
		n := len(parts)
		return scope.ColumnRef{Schema: parts[n-3], Table: parts[n-2], Column: parts[n-1]}, true
	}
}

// inferredColumnAlias names an unaliased select item the way the engine reports it:
// a column reference contributes its own name, however it was qualified, and every
// other expression contributes its source text. The choice is made on the node,
// never on the text, so an expression that merely contains a dot does not acquire a
// qualified-looking name.
func inferredColumnAlias(expr nodes.Node, exprText string) string {
	switch x := unwrapParens(expr).(type) {
	case *nodes.IdentExpr:
		if len(x.Parts) > 0 {
			return x.Parts[len(x.Parts)-1]
		}
	case *nodes.TupleAccessExpr:
		// The engine names a dotted select item after its last segment, whether the dot
		// qualified a column (`o.id` is `id`) or selected a tuple member (`t.a.b` is `b`).
		return x.Member
	default:
	}
	return exprText
}

// ---------------------------------------------------------------------------
// Column extraction
// ---------------------------------------------------------------------------

// isPlainColumnRef reports whether the expression is a bare column reference, which
// is the shape a select item copies rather than computes.
func isPlainColumnRef(expr nodes.Node) bool {
	_, ok := unwrapParens(expr).(*nodes.IdentExpr)
	return ok
}

// isBareIdentifierPath reports whether the expression is nothing but a dotted name: an
// identifier, or a path built from one. ClickHouse delivers `o.id` and `t.a.b` as nested
// tuple accesses, so a qualified column copy arrives in the same shape a computed
// expression would; the caller uses the extracted references to tell them apart.
func isBareIdentifierPath(expr nodes.Node) bool {
	switch unwrapParens(expr).(type) {
	case *nodes.IdentExpr, *nodes.TupleAccessExpr:
		return true
	default:
		return false
	}
}

// isExpressionDerived reports whether the expression computes its value rather than
// copying a column. A derived output column records a transformation; a copied one
// is a direct edge.
func isExpressionDerived(expr nodes.Node) bool {
	node := nodeOrNil(expr)
	if node == nil {
		return false
	}
	if isPlainColumnRef(node) {
		return false
	}
	// A wildcard is a bulk copy of whole rows, not a computed value.
	if _, ok := unwrapParens(node).(*nodes.StarExpr); ok {
		return false
	}
	return true
}

// extractColumns returns every column reference an expression reads, resolving
// query-local relations as it goes so the caller only ever sees references its
// scope can answer.
func (a *Analyzer) extractColumns(expr nodes.Node, sp *scope.Scope) []scope.ColumnRef {
	if nodeOrNil(expr) == nil {
		return nil
	}
	var refs []scope.ColumnRef
	a.walkExpr(expr, sp, &refs)
	return refs
}

// walkExpr appends the column references of one expression.
func (a *Analyzer) walkExpr(expr nodes.Node, sp *scope.Scope, refs *[]scope.ColumnRef) {
	switch x := unwrapParens(expr).(type) {
	case *nodes.IdentExpr:
		a.appendIdentifier(x, sp, refs)
	case *nodes.LiteralExpr, *nodes.TopClause:
	case *nodes.AliasExpr:
		a.walkExpr(x.Expr, sp, refs)
	case *nodes.UnaryExpr:
		a.walkExpr(x.Expr, sp, refs)
	case *nodes.TernaryExpr:
		a.walkExpr(x.Cond, sp, refs)
		a.walkExpr(x.Then, sp, refs)
		a.walkExpr(x.Else, sp, refs)
	case *nodes.BinaryExpr:
		a.walkExpr(x.Left, sp, refs)
		a.walkExpr(x.Right, sp, refs)
	case *nodes.FuncCallExpr:
		for _, param := range x.Params {
			a.walkExpr(param, sp, refs)
		}
		for _, arg := range x.Args {
			a.walkExpr(arg, sp, refs)
		}
		if x.Over != nil {
			for _, part := range x.Over.PartitionBy {
				a.walkExpr(part, sp, refs)
			}
			for _, item := range x.Over.OrderBy {
				if item != nil {
					a.walkExpr(item.Expr, sp, refs)
				}
			}
		}
	case *nodes.CastExpr:
		a.walkExpr(x.Expr, sp, refs)
	case *nodes.CaseExpr:
		a.walkExpr(x.Operand, sp, refs)
		for _, when := range x.Whens {
			a.walkExpr(when.Cond, sp, refs)
			a.walkExpr(when.Then, sp, refs)
		}
		a.walkExpr(x.Else, sp, refs)
	case *nodes.BetweenExpr:
		a.walkExpr(x.Expr, sp, refs)
		a.walkExpr(x.Low, sp, refs)
		a.walkExpr(x.High, sp, refs)
	case *nodes.InExpr:
		a.walkExpr(x.Left, sp, refs)
		a.walkExpr(x.Right, sp, refs)
	case *nodes.LikeExpr:
		a.walkExpr(x.Left, sp, refs)
		a.walkExpr(x.Right, sp, refs)
	case *nodes.IsNullExpr:
		a.walkExpr(x.Expr, sp, refs)
	case *nodes.ArrayExpr:
		for _, item := range x.Items {
			a.walkExpr(item, sp, refs)
		}
	case *nodes.TupleExpr:
		for _, item := range x.Items {
			a.walkExpr(item, sp, refs)
		}
	case *nodes.IndexExpr:
		a.walkExpr(x.Expr, sp, refs)
		a.walkExpr(x.Index, sp, refs)
	case *nodes.TupleAccessExpr:
		appendTupleAccess(x, sp, refs)
	case *nodes.SubqueryExpr:
		*refs = append(*refs, a.subquerySources(x, sp)...)
	case *nodes.StarExpr:
		// A wildcard names no single column; the select list expands it instead.
	case *nodes.LambdaExpr:
		// The lambda's parameters are its own bindings, not columns of the query; only
		// the body can read one.
		a.walkExpr(x.Body, sp, refs)
	case *nodes.IntervalExpr:
		a.walkExpr(x.Value, sp, refs)
	case *nodes.ExtractExpr:
		a.walkExpr(x.From, sp, refs)
	case *nodes.TrimExpr:
		a.walkExpr(x.Chars, sp, refs)
		a.walkExpr(x.From, sp, refs)
	case *nodes.SubstringExpr:
		a.walkExpr(x.Expr, sp, refs)
		a.walkExpr(x.From, sp, refs)
		a.walkExpr(x.For, sp, refs)
	case *nodes.ParamExpr, *nodes.TypeExpr:
		// A query parameter `{name:Type}` is not a table or a column, and a type is not
		// a value.
	default:
		// A node this build does not know contributes no reference; a statement whose
		// output depends on it is resolved as far as the traversal reaches.
	}
}

// appendIdentifier records one identifier reference, expanding a statement's scalar
// WITH alias into the expression it names.
func (a *Analyzer) appendIdentifier(ident *nodes.IdentExpr, sp *scope.Scope, refs *[]scope.ColumnRef) {
	ref, ok := identifierOf(ident)
	if !ok {
		return
	}
	// `WITH <expr> AS <name>` makes <name> an expression, not a column. A reference to
	// it reads whatever that expression reads.
	if ref.Table == "" && ref.Schema == "" {
		if aliased, found := a.scalarAliases[ref.Column]; found {
			a.walkExpr(aliased, sp, refs)
			return
		}
	}
	*refs = append(*refs, ref)
}

// appendTupleAccess records one dotted reference.
//
// ClickHouse spells a qualified column and a named-tuple member with the same dot, and
// its parser resolves the ambiguity the only way it can: `o.id` arrives as a
// TupleAccessExpr whose base is `o`. Which one it is cannot be decided without the
// query's relations, so it is decided here: a path whose second-to-last part names a
// relation in scope is a qualified column, and any other path is a member of a tuple the
// first part names, whose column is the source.
func appendTupleAccess(access *nodes.TupleAccessExpr, sp *scope.Scope, refs *[]scope.ColumnRef) {
	parts, ok := identifierParts(access)
	if !ok || len(parts) == 0 {
		return
	}
	if sp != nil && len(parts) >= 2 {
		if _, found := sp.FindTable(parts[len(parts)-2]); found {
			*refs = append(*refs, columnRefFromParts(parts))
			return
		}
	}
	// `tuple_col.field` and `tuple_col.a.b`: the base column is what the query reads; the
	// member path only selects part of its value.
	*refs = append(*refs, scope.ColumnRef{Column: parts[0]})
}

// identifierParts flattens a dotted access into its segments, innermost first.
func identifierParts(access *nodes.TupleAccessExpr) ([]string, bool) {
	if access == nil {
		return nil, false
	}
	members := make([]string, 0, 3)
	var node nodes.Node = access
	for {
		next, ok := nodeOrNil(node).(*nodes.TupleAccessExpr)
		if !ok {
			break
		}
		members = append(members, next.Member)
		node = next.Expr
	}
	base, ok := nodeOrNil(node).(*nodes.IdentExpr)
	if !ok || len(base.Parts) == 0 {
		return nil, false
	}
	parts := make([]string, 0, len(base.Parts)+len(members))
	parts = append(parts, base.Parts...)
	for i := len(members) - 1; i >= 0; i-- {
		parts = append(parts, members[i])
	}
	return parts, true
}

// columnRefFromParts maps a flattened dotted path onto a scope column reference. The
// qualifier is the database, the level ClickHouse has in place of a schema.
func columnRefFromParts(parts []string) scope.ColumnRef {
	switch len(parts) {
	case 1:
		return scope.ColumnRef{Column: parts[0]}
	case 2:
		return scope.ColumnRef{Table: parts[0], Column: parts[1]}
	default:
		n := len(parts)
		return scope.ColumnRef{Schema: parts[n-3], Table: parts[n-2], Column: parts[n-1]}
	}
}

// subquerySources analyzes a scalar subquery and returns references to the columns
// it exposes, registered as a query-local relation in sp so the outer query can
// trace them.
func (a *Analyzer) subquerySources(sub *nodes.SubqueryExpr, sp *scope.Scope) []scope.ColumnRef {
	if sub == nil || sub.Query == nil || sp == nil {
		return nil
	}
	a.pushScope()
	a.processQuery(sub.Query)
	subScope := a.popScope()
	if subScope == nil {
		return nil
	}
	// The subquery's rows are read by the enclosing query, so the predicates that
	// shaped them reach it.
	a.influences.Inherit(subScope, sp)

	names := scope.OutputColumnNames(nil, subScope.GetOutputColumns())
	alias := a.nextSubqueryAlias()
	tableRef := &scope.TableRef{
		Table:      alias,
		Alias:      alias,
		IsSubquery: true,
		Lineage:    a.tempTableLineage(subScope, names, alias),
	}
	scope.AttachTempColumnLookup(tableRef, names)
	sp.AddTable(tableRef)

	refs := make([]scope.ColumnRef, 0, len(names))
	for _, name := range names {
		refs = append(refs, scope.QueryLocalColumnRef(tableRef, name))
	}
	return refs
}

// nextSubqueryAlias names a scalar subquery's query-local relation. The name never
// reaches an edge; it exists so the relation has somewhere to be addressed.
func (a *Analyzer) nextSubqueryAlias() string {
	a.subquerySeq++
	return "__subquery" + itoa(a.subquerySeq)
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	var digits [20]byte
	i := len(digits)
	for value > 0 {
		i--
		digits[i] = byte('0' + value%10)
		value /= 10
	}
	return string(digits[i:])
}

// ---------------------------------------------------------------------------
// Transformations
// ---------------------------------------------------------------------------

// aggregateFunctions are the ClickHouse aggregate combinators this build
// recognizes. A function outside the set is a plain FUNCTION transformation, which
// only changes how the edge is labelled, never whether it exists.
var aggregateFunctions = map[string]bool{
	"COUNT": true, "SUM": true, "AVG": true, "MIN": true, "MAX": true,
	"ANY": true, "ANYLAST": true, "ANYHEAVY": true,
	"UNIQ": true, "UNIQEXACT": true, "UNIQCOMBINED": true, "UNIQHLL12": true,
	"UNIQTHETA": true, "UNIQTHETA64": true,
	"ARGMIN": true, "ARGMAX": true, "ARGMINMAX": true,
	"GROUPARRAY": true, "GROUPUNIQARRAY": true, "GROUPARRAYINSERTAT": true,
	"GROUPBITAND": true, "GROUPBITOR": true, "GROUPBITXOR": true,
	"STDDEVPOP": true, "STDDEVSAMP": true, "VARPOP": true, "VARSAMP": true,
	"QUANTILE": true, "QUANTILES": true, "MEDIAN": true, "TOPK": true,
	"SUMMAP": true, "MINMAP": true, "MAXMAP": true, "SUMIF": true, "COUNTIF": true,
	"AVGIF": true, "AVGWEIGHTED": true, "SUMWEIGHTED": true,
	"FIRSTVALUE": true, "LASTVALUE": true, "GROUPING": true,
}

// classifyExpression describes what produced one output column.
func (a *Analyzer) classifyExpression(expr nodes.Node) model.Transformation {
	exprText := a.exprTextOf(expr)
	switch x := unwrapParens(expr).(type) {
	case *nodes.CaseExpr:
		return model.NewCaseTransformation(exprText)
	case *nodes.CastExpr:
		return model.NewFunctionTransformation("CAST", exprText, a.argumentTexts(x.Expr))
	case *nodes.FuncCallExpr:
		return a.classifyFuncCall(x, exprText)
	case *nodes.BinaryExpr:
		return model.NewOperatorTransformation(strings.ToUpper(x.Op), exprText)
	case *nodes.UnaryExpr:
		return model.NewOperatorTransformation(strings.ToUpper(x.Op), exprText)
	case *nodes.BetweenExpr:
		return model.NewOperatorTransformation("BETWEEN", exprText)
	case *nodes.InExpr:
		return model.NewOperatorTransformation("IN", exprText)
	case *nodes.LikeExpr:
		return model.NewOperatorTransformation("LIKE", exprText)
	case *nodes.IsNullExpr:
		return model.NewOperatorTransformation("IS NULL", exprText)
	case *nodes.SubqueryExpr:
		return model.NewProjectTransformation(exprText)
	default:
	}
	return model.NewProjectTransformation(exprText)
}

// classifyFuncCall labels a function call: a windowed call is a WINDOW, an aggregate
// is an AGGREGATE, anything else is a FUNCTION.
func (a *Analyzer) classifyFuncCall(call *nodes.FuncCallExpr, exprText string) model.Transformation {
	name := strings.ToUpper(call.Name)
	if call.Over != nil || call.OverName != "" {
		return model.NewWindowTransformation(name, exprText, a.partitionKeys(call.Over), a.orderKeys(call.Over))
	}
	if call.Distinct || aggregateFunctions[name] {
		return model.NewAggregateTransformation(name, exprText, nil)
	}
	return model.NewFunctionTransformation(call.Name, exprText, a.argumentTexts(call.Args...))
}

// isAggregate reports whether the expression contains an aggregate call, which is
// what makes `COUNT(*)` over no column depend on the relations' rows.
func isAggregate(expr nodes.Node) bool {
	found := false
	walkNodes(expr, func(node nodes.Node) {
		if call, ok := node.(*nodes.FuncCallExpr); ok {
			if aggregateFunctions[strings.ToUpper(call.Name)] {
				found = true
			}
		}
	})
	return found
}

// walkNodes visits every node under expr.
func walkNodes(expr nodes.Node, visit func(nodes.Node)) {
	if nodeOrNil(expr) == nil {
		return
	}
	visit(expr)
	switch x := expr.(type) {
	case *nodes.ParenExpr:
		walkNodes(x.Expr, visit)
	case *nodes.AliasExpr:
		walkNodes(x.Expr, visit)
	case *nodes.UnaryExpr:
		walkNodes(x.Expr, visit)
	case *nodes.TernaryExpr:
		walkNodes(x.Cond, visit)
		walkNodes(x.Then, visit)
		walkNodes(x.Else, visit)
	case *nodes.BinaryExpr:
		walkNodes(x.Left, visit)
		walkNodes(x.Right, visit)
	case *nodes.FuncCallExpr:
		for _, param := range x.Params {
			walkNodes(param, visit)
		}
		for _, arg := range x.Args {
			walkNodes(arg, visit)
		}
		if x.Over != nil {
			for _, part := range x.Over.PartitionBy {
				walkNodes(part, visit)
			}
			for _, item := range x.Over.OrderBy {
				if item != nil {
					walkNodes(item.Expr, visit)
				}
			}
		}
	case *nodes.CastExpr:
		walkNodes(x.Expr, visit)
	case *nodes.CaseExpr:
		walkNodes(x.Operand, visit)
		for _, when := range x.Whens {
			walkNodes(when.Cond, visit)
			walkNodes(when.Then, visit)
		}
		walkNodes(x.Else, visit)
	case *nodes.BetweenExpr:
		walkNodes(x.Expr, visit)
		walkNodes(x.Low, visit)
		walkNodes(x.High, visit)
	case *nodes.InExpr:
		walkNodes(x.Left, visit)
		walkNodes(x.Right, visit)
	case *nodes.LikeExpr:
		walkNodes(x.Left, visit)
		walkNodes(x.Right, visit)
	case *nodes.IsNullExpr:
		walkNodes(x.Expr, visit)
	case *nodes.ArrayExpr:
		for _, item := range x.Items {
			walkNodes(item, visit)
		}
	case *nodes.TupleExpr:
		for _, item := range x.Items {
			walkNodes(item, visit)
		}
	case *nodes.IndexExpr:
		walkNodes(x.Expr, visit)
		walkNodes(x.Index, visit)
	case *nodes.TupleAccessExpr:
		walkNodes(x.Expr, visit)
	case *nodes.SubqueryExpr:
		// The subquery is a scope of its own and is not walked from here.
	case *nodes.LambdaExpr:
		walkNodes(x.Body, visit)
	case *nodes.IntervalExpr:
		walkNodes(x.Value, visit)
	case *nodes.ExtractExpr:
		walkNodes(x.From, visit)
	case *nodes.TrimExpr:
		walkNodes(x.Chars, visit)
		walkNodes(x.From, visit)
	case *nodes.SubstringExpr:
		walkNodes(x.Expr, visit)
		walkNodes(x.From, visit)
		walkNodes(x.For, visit)
	case *nodes.LiteralExpr, *nodes.IdentExpr, *nodes.StarExpr, *nodes.ParamExpr, *nodes.TypeExpr:
	default:
	}
}

// argumentTexts renders each non-nil expression.
func (a *Analyzer) argumentTexts(exprs ...nodes.Expr) []string {
	out := make([]string, 0, len(exprs))
	for _, expr := range exprs {
		if nodeOrNil(expr) == nil {
			continue
		}
		out = append(out, a.exprTextOf(expr))
	}
	return out
}

// exprTexts renders every expression of a slice.
func (a *Analyzer) exprTexts(exprs []nodes.Expr) []string {
	if len(exprs) == 0 {
		return nil
	}
	out := make([]string, 0, len(exprs))
	for _, expr := range exprs {
		if nodeOrNil(expr) == nil {
			continue
		}
		out = append(out, a.exprTextOf(expr))
	}
	return out
}

// groupKeysOf returns the GROUP BY keys of a query, which an aggregate output
// column carries so a consumer can tell what the value was grouped by.
func (a *Analyzer) groupKeysOf(clause *nodes.GroupByClause) []string {
	if clause == nil {
		return nil
	}
	return a.exprTexts(clause.Exprs)
}

// partitionKeys returns a window's PARTITION BY expressions.
func (a *Analyzer) partitionKeys(spec *nodes.WindowSpec) []string {
	if spec == nil {
		return nil
	}
	return a.exprTexts(spec.PartitionBy)
}

// orderKeys returns a window's ORDER BY expressions.
func (a *Analyzer) orderKeys(spec *nodes.WindowSpec) []string {
	if spec == nil || len(spec.OrderBy) == 0 {
		return nil
	}
	out := make([]string, 0, len(spec.OrderBy))
	for _, item := range spec.OrderBy {
		if item == nil || nodeOrNil(item.Expr) == nil {
			continue
		}
		out = append(out, a.exprTextOf(item.Expr))
	}
	return out
}
