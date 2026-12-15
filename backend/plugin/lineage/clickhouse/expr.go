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

// inferredColumnAlias names an unaliased select item the way the engine reports it.
//
// A plain column reference contributes its own name, however it was qualified. A dotted
// path keeps the member path and drops the relation it was read through, because that is
// what the engine stores in the view's column list. Measured on 26.3.77.6 through
// system.tables.create_table_query: `tup.a` is stored as `tup.a`, `o.tup.a` as `tup.a`,
// `t.a.b` as `t.a.b`, `o.id` as `id`, and a positional member — `tup.1`, `o.tup.1` — as
// `tupleElement(tup, 1)`. Naming such an item after its last segment put a column in the
// graph the engine never reports.
//
// sp is the scope the item is read in. A nil scope names an ARRAY JOIN entry, which the
// engine names after the path's last segment.
func inferredColumnAlias(expr nodes.Node, sp *scope.Scope, exprText string) string {
	switch x := unwrapParens(expr).(type) {
	case *nodes.IdentExpr:
		if len(x.Parts) > 0 {
			return x.Parts[len(x.Parts)-1]
		}
	case *nodes.TupleAccessExpr:
		return tuplePathName(x, sp, exprText)
	default:
	}
	return exprText
}

// tuplePathName names one dotted select item.
func tuplePathName(access *nodes.TupleAccessExpr, sp *scope.Scope, exprText string) string {
	parts, ok := identifierParts(access)
	if !ok || len(parts) == 0 {
		return exprText
	}
	if sp == nil {
		return parts[len(parts)-1]
	}
	if members, ok := memberPathAfterRelation(parts, sp); ok {
		parts = members
	}
	return tupleMemberName(parts)
}

// memberPathAfterRelation drops the relation a dotted path was read through, using the
// same disambiguation appendTupleAccess makes: the segment before the column names a
// relation, or the path starts at one. A path that names no relation is a member of a
// tuple the first segment names, and keeps every segment.
func memberPathAfterRelation(parts []string, sp *scope.Scope) ([]string, bool) {
	if len(parts) < 2 {
		return nil, false
	}
	if _, found := sp.FindTable(parts[len(parts)-2]); found {
		return parts[len(parts)-1:], true
	}
	if _, found := sp.FindTable(parts[0]); found {
		return parts[1:], true
	}
	if len(parts) >= 3 {
		if _, found := sp.FindRelation(scope.RelationKey{Qualifier: parts[0], Name: parts[1]}); found {
			return parts[2:], true
		}
	}
	return nil, false
}

// tupleMemberName joins a tuple path the way the engine names it: named members keep
// their dots, and a positional member becomes the tupleElement call the engine folds it
// into.
func tupleMemberName(parts []string) string {
	name := parts[0]
	for _, member := range parts[1:] {
		if isPositionalMember(member) {
			name = "tupleElement(" + name + ", " + member + ")"
			continue
		}
		name += "." + member
	}
	return name
}

// isPositionalMember reports whether a tuple path segment is written as a number, which
// is what makes the engine read it as a position rather than as a member's name.
func isPositionalMember(segment string) bool {
	if segment == "" {
		return false
	}
	for _, digit := range segment {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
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
	a.walkExprBinding(expr, sp, nil, refs)
}

// walkExprBinding appends the column references of one expression, carrying the names an
// enclosing lambda binds: a reference to one of them is the binding, not a column of the
// query.
//
// ClickHouse binds a lambda's parameters for that lambda's body only. Measured on
// 26.3.77.6: `SELECT arrayMap(x -> x + 1, tags) FROM t` reads the column `tags` and no
// column `x` — the statement is accepted against a table that has no `x`. Reading `x` as a
// column recorded a phantom edge for a table that happens to own one and an unresolved gap
// for every other table, which turned the whole analysis into a partial one.
func (a *Analyzer) walkExprBinding(expr nodes.Node, sp *scope.Scope, bound []string, refs *[]scope.ColumnRef) {
	switch x := unwrapParens(expr).(type) {
	case *nodes.IdentExpr:
		// A bound name is the lambda's own value, even when a column or a WITH alias in
		// scope carries the same name: the engine's binding shadows the outer one.
		if isBoundName(x, bound) {
			return
		}
		a.appendIdentifier(x, sp, refs)
	case *nodes.LiteralExpr, *nodes.TopClause:
	case *nodes.AliasExpr:
		a.walkExprBinding(x.Expr, sp, bound, refs)
	case *nodes.UnaryExpr:
		a.walkExprBinding(x.Expr, sp, bound, refs)
	case *nodes.TernaryExpr:
		a.walkExprBinding(x.Cond, sp, bound, refs)
		a.walkExprBinding(x.Then, sp, bound, refs)
		a.walkExprBinding(x.Else, sp, bound, refs)
	case *nodes.BinaryExpr:
		a.walkExprBinding(x.Left, sp, bound, refs)
		a.walkExprBinding(x.Right, sp, bound, refs)
	case *nodes.FuncCallExpr:
		for _, param := range x.Params {
			a.walkExprBinding(param, sp, bound, refs)
		}
		for _, arg := range x.Args {
			a.walkExprBinding(arg, sp, bound, refs)
		}
		if x.Over != nil {
			for _, part := range x.Over.PartitionBy {
				a.walkExprBinding(part, sp, bound, refs)
			}
			for _, item := range x.Over.OrderBy {
				if item != nil {
					a.walkExprBinding(item.Expr, sp, bound, refs)
				}
			}
		}
	case *nodes.CastExpr:
		a.walkExprBinding(x.Expr, sp, bound, refs)
	case *nodes.CaseExpr:
		a.walkExprBinding(x.Operand, sp, bound, refs)
		for _, when := range x.Whens {
			a.walkExprBinding(when.Cond, sp, bound, refs)
			a.walkExprBinding(when.Then, sp, bound, refs)
		}
		a.walkExprBinding(x.Else, sp, bound, refs)
	case *nodes.BetweenExpr:
		a.walkExprBinding(x.Expr, sp, bound, refs)
		a.walkExprBinding(x.Low, sp, bound, refs)
		a.walkExprBinding(x.High, sp, bound, refs)
	case *nodes.InExpr:
		a.walkExprBinding(x.Left, sp, bound, refs)
		a.walkExprBinding(x.Right, sp, bound, refs)
	case *nodes.LikeExpr:
		a.walkExprBinding(x.Left, sp, bound, refs)
		a.walkExprBinding(x.Right, sp, bound, refs)
	case *nodes.IsNullExpr:
		a.walkExprBinding(x.Expr, sp, bound, refs)
	case *nodes.ArrayExpr:
		for _, item := range x.Items {
			a.walkExprBinding(item, sp, bound, refs)
		}
	case *nodes.TupleExpr:
		for _, item := range x.Items {
			a.walkExprBinding(item, sp, bound, refs)
		}
	case *nodes.IndexExpr:
		a.walkExprBinding(x.Expr, sp, bound, refs)
		a.walkExprBinding(x.Index, sp, bound, refs)
	case *nodes.TupleAccessExpr:
		a.appendTupleAccess(x, sp, bound, refs)
	case *nodes.SubqueryExpr:
		*refs = append(*refs, a.subquerySources(x, sp)...)
	case *nodes.StarExpr:
		// A wildcard names no single column; the select list expands it instead.
	case *nodes.LambdaExpr:
		// The parameters bind for the body, and a nested lambda adds to them rather than
		// replacing them: `x -> arrayMap(y -> x + y, tags)` reads `tags` and both
		// parameters.
		a.walkExprBinding(x.Body, sp, extendBindings(bound, x.Params), refs)
	case *nodes.IntervalExpr:
		a.walkExprBinding(x.Value, sp, bound, refs)
	case *nodes.ExtractExpr:
		a.walkExprBinding(x.From, sp, bound, refs)
	case *nodes.TrimExpr:
		a.walkExprBinding(x.Chars, sp, bound, refs)
		a.walkExprBinding(x.From, sp, bound, refs)
	case *nodes.SubstringExpr:
		a.walkExprBinding(x.Expr, sp, bound, refs)
		a.walkExprBinding(x.From, sp, bound, refs)
		a.walkExprBinding(x.For, sp, bound, refs)
	case *nodes.ParamExpr, *nodes.TypeExpr:
		// A query parameter `{name:Type}` is not a table or a column, and a type is not
		// a value.
	default:
		// A node this build does not know contributes no reference; a statement whose
		// output depends on it is resolved as far as the traversal reaches.
	}
}

// extendBindings appends a lambda's parameters to the names already bound. The copy is
// what keeps two sibling lambdas from writing into one backing array.
func extendBindings(bound, params []string) []string {
	if len(params) == 0 {
		return bound
	}
	extended := make([]string, len(bound), len(bound)+len(params))
	copy(extended, bound)
	return append(extended, params...)
}

// isBoundName reports whether an unqualified identifier names one of the lambda parameters
// in scope.
func isBoundName(ident *nodes.IdentExpr, bound []string) bool {
	if ident == nil || len(ident.Parts) != 1 {
		return false
	}
	return isBound(ident.Parts[0], bound)
}

// isBound reports whether a name is one of the lambda parameters in scope. A parameter is
// compared byte for byte, like every other ClickHouse identifier.
func isBound(candidate string, bound []string) bool {
	for _, name := range bound {
		if name == candidate {
			return true
		}
	}
	return false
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
// relation in scope is a qualified column; a path that starts at a relation but whose
// next part does not name one selects a member of that relation's column (`o.tup.1`
// reads the column `tup` of `o`); and any other path is a member of a tuple the first
// part names, whose column is the source.
func (a *Analyzer) appendTupleAccess(access *nodes.TupleAccessExpr, sp *scope.Scope, bound []string, refs *[]scope.ColumnRef) {
	parts, ok := identifierParts(access)
	if !ok {
		// The path's base is an expression rather than a name: `tuple(x, y).1`,
		// `(x, y).1`, `CAST(… AS Tuple(…)).1`, `if(c, (x, y), (y, x)).1`. Selecting a
		// member reads part of the value that expression computed and no column of its
		// own, so the value is walked as it stands. Dropping it here left the output
		// column with no source and no gap, which reads as a column computed from
		// nothing.
		a.walkExprBinding(access.Expr, sp, bound, refs)
		return
	}
	if len(parts) == 0 {
		return
	}
	// A member of a lambda parameter is part of that value, not a column.
	if isBoundPath(parts, bound) {
		return
	}
	if sp != nil && len(parts) >= 2 {
		// `o.id` and `db.orders.id`: the segment before the column names the relation.
		if _, found := sp.FindTable(parts[len(parts)-2]); found {
			*refs = append(*refs, columnRefFromParts(parts))
			return
		}
		// `o.tup.1` and `o.tup.a`: the path starts at a relation and selects a member of
		// one of its tuple columns. Reading the first segment as the column named the
		// relation itself, which the engine has no column for.
		if _, found := sp.FindTable(parts[0]); found {
			*refs = append(*refs, scope.ColumnRef{Table: parts[0], Column: parts[1]})
			return
		}
		// `db.orders.tup.1`: the same, for a relation the statement qualified with its
		// database.
		if len(parts) >= 3 {
			if _, found := sp.FindRelation(scope.RelationKey{Qualifier: parts[0], Name: parts[1]}); found {
				*refs = append(*refs, scope.ColumnRef{Schema: parts[0], Table: parts[1], Column: parts[2]})
				return
			}
		}
	}
	// `tuple_col.field` and `tuple_col.a.b`: the base column is what the query reads; the
	// member path only selects part of its value.
	*refs = append(*refs, scope.ColumnRef{Column: parts[0]})
}

// isBoundPath reports whether a dotted path starts at a lambda parameter.
func isBoundPath(parts []string, bound []string) bool {
	if len(parts) == 0 {
		return false
	}
	return isBound(parts[0], bound)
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
	alias := a.nextQueryLocalName()
	tableRef := &scope.TableRef{
		Table:      alias,
		Alias:      alias,
		IsSubquery: true,
		Lineage:    a.tempTableLineage(subScope, names, alias),
	}
	// The relation stays out of the scope. It is an address for references this analysis
	// generates, not a name the engine knows: ClickHouse has no relation `__local1`, and a
	// scope holding one let `SELECT *` expand it into an output column no query produces
	// (`SELECT * FROM orders WHERE id IN (SELECT id FROM paid)` gained
	// `paid.id -> __result__.id`, measured against MySQL on the same statement) and let a
	// table-wide aggregate depend on it. resolveColumnRefs answers the references instead.
	a.queryLocalFor(sp).subqueries[alias] = tableRef

	refs := make([]scope.ColumnRef, 0, len(names))
	for _, name := range names {
		refs = append(refs, scope.QueryLocalColumnRef(tableRef, name))
	}
	return refs
}

// queryLocalRelations holds the relations this analysis invents to carry an expression's
// lineage. None of them is a name the statement can write: the alias is made up, and the
// ARRAY JOIN names are the columns the clause introduces rather than relations.
type queryLocalRelations struct {
	// subqueries maps the alias given to an expression subquery to the relation it
	// describes.
	subqueries map[string]*scope.TableRef
	// joined maps a column name an ARRAY JOIN introduces to the relation the clause
	// expands it from.
	joined map[string]*scope.TableRef
}

// queryLocalFor returns the query-local relations of one scope, creating the record on
// first use.
func (a *Analyzer) queryLocalFor(sp *scope.Scope) *queryLocalRelations {
	relations, ok := a.queryLocal[sp]
	if !ok {
		relations = &queryLocalRelations{
			subqueries: make(map[string]*scope.TableRef),
			joined:     make(map[string]*scope.TableRef),
		}
		a.queryLocal[sp] = relations
	}
	return relations
}

// lookupQueryLocal returns the query-local relation a reference addresses, searching the
// enclosing scopes the way the resolver searches them for an unqualified name.
func (a *Analyzer) lookupQueryLocal(sp *scope.Scope, ref scope.ColumnRef) (*scope.TableRef, bool) {
	for current := sp; current != nil; current = current.Parent() {
		relations, ok := a.queryLocal[current]
		if !ok {
			continue
		}
		if ref.Table != "" {
			if relation, ok := relations.subqueries[ref.Table]; ok {
				return relation, true
			}
			continue
		}
		if relation, ok := relations.joined[ref.Column]; ok {
			return relation, true
		}
	}
	return nil, false
}

// resolveColumnRefs resolves a column reference against a scope, answering the references
// that address a relation the query cannot name. A scalar subquery's relation is reachable
// no other way; an ARRAY JOIN's column shadows a stored column of the same name, so it has
// to be answered before the scope's own relations are asked.
func (a *Analyzer) resolveColumnRefs(sp *scope.Scope, ref scope.ColumnRef) ([]scope.ResolvedColumn, error) {
	if relation, ok := a.lookupQueryLocal(sp, ref); ok {
		return []scope.ResolvedColumn{{Ref: ref, Relation: relation}}, nil
	}
	return sp.ResolveColumnRefs(ref)
}

// nextQueryLocalName names a query-local relation. The name never reaches an edge; it
// exists so the relation has somewhere to be addressed.
func (a *Analyzer) nextQueryLocalName() string {
	a.queryLocalSeq++
	return "__local" + itoa(a.queryLocalSeq)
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
//
// CUBE(a, b), ROLLUP(a, b) and WITH CUBE / WITH ROLLUP name their keys directly, so
// the clause's expressions already are the keys. A GROUPING SETS list instead wraps
// every set: omni reads `(a)` as a parenthesized expression and `(a, b)` as a tuple,
// and the keys are what the sets name, not the wrappers. Each set is flattened and a
// key that repeats across sets is recorded once, as Hive records its group keys; the
// empty set `()` groups by nothing and contributes no key.
func (a *Analyzer) groupKeysOf(clause *nodes.GroupByClause) []string {
	if clause == nil {
		return nil
	}
	keys := make([]string, 0, len(clause.Exprs))
	seen := make(map[string]struct{}, len(clause.Exprs))
	add := func(expr nodes.Expr) {
		text := a.exprTextOf(expr)
		if text == "" {
			return
		}
		if _, ok := seen[text]; ok {
			return
		}
		seen[text] = struct{}{}
		keys = append(keys, text)
	}
	if clause.Modifier == "GROUPING SETS" {
		for _, set := range clause.Exprs {
			for _, key := range groupingSetKeys(set) {
				add(key)
			}
		}
		return keys
	}
	for _, expr := range clause.Exprs {
		add(expr)
	}
	return keys
}

// groupingSetKeys returns the keys one grouping set names: a parenthesized key is that
// key, a tuple is each of its items, and the empty set names none.
func groupingSetKeys(set nodes.Expr) []nodes.Expr {
	switch s := nodeOrNil(set).(type) {
	case nil:
		return nil
	case *nodes.TupleExpr:
		return s.Items
	case *nodes.ParenExpr:
		return groupingSetKeys(s.Expr)
	default:
		return []nodes.Expr{set}
	}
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
