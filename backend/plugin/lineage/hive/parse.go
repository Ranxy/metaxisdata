// Package hive analyzes HiveQL for table- and column-level lineage.
//
// The pinned grammar validates HiveQL but keeps no syntax tree: its parser answers
// a statement kind and a byte range, not the clause structure a lineage analysis
// reads. This package therefore parses the token stream that grammar produces — the
// tokens are already right for strings, backtick identifiers and comments, so only
// their arrangement has to be read here — into the small tree below, and analyzes
// that. Validation stays with the grammar: a statement it refuses is a hard error
// and never a partial result, and a statement it accepts but this package cannot
// represent is reported as a gap instead of guessed at.
//
// Two Hive facts shape the analysis:
//
//   - The metastore names an output column after the alias the query wrote, after the
//     source column when the item is a bare reference, and `_c<position>` otherwise.
//     A view's stored definition is the expanded query, which carries no aliases, so
//     the third rule is what makes a computed column's edge name the column the
//     registry holds.
//   - An unquoted identifier is folded to lower case by the engine, while a
//     backtick-quoted one keeps its case. The parser applies exactly that fold, so the
//     names it reports are the names the metastore stores and a byte comparison
//     against the registry is correct.
package hive

import (
	"errors"
	"fmt"
	"strings"

	hiveparser "github.com/bytebase/omni/hive/parser"
)

// statement is one parsed HiveQL statement. Exactly one field is set.
type statement struct {
	query  *query
	create *createDef
	insert *insertDef
	multi  *multiInsert
	update *updateDef
	delete *deleteDef
	load   *loadData
}

// createDef is CREATE [OR REPLACE] [MATERIALIZED] VIEW … AS query or
// CREATE TABLE … AS query.
type createDef struct {
	// isView distinguishes a view from a table created from a query.
	isView bool
	// name is the created object.
	name objectName
	// columns is the column list the statement declared, if any.
	columns []string
	query   *query
}

// insertDef is INSERT [INTO|OVERWRITE] [TABLE] target … query.
type insertDef struct {
	name objectName
	// columns is the column list the statement declared, if any.
	columns []string
	query   *query
	// from holds the FROM clause of the multi-insert statement the insert belongs
	// to; a select inside a multi-insert may omit its own FROM.
	from *fromClause
}

// multiInsert is Hive's FROM … INSERT … INSERT … shape: one FROM clause and several
// writes that each read it.
type multiInsert struct {
	from    *fromClause
	inserts []*insertDef
}

// updateDef is UPDATE target SET … [WHERE …].
type updateDef struct {
	name objectName
	// assignments pairs a target column with the expression assigned to it.
	assignments []*assignment
	where       *exprSpan
}

type assignment struct {
	column string
	value  *exprSpan
}

// loadData is LOAD DATA [LOCAL] INPATH 'file' [OVERWRITE] INTO TABLE target [PARTITION (…)].
type loadData struct {
	name objectName
}

// deleteDef is DELETE FROM target [WHERE …].
type deleteDef struct {
	name  objectName
	where *exprSpan
}

// objectName is a possibly qualified object name, one part per dot.
type objectName struct {
	parts []string
}

func (n objectName) empty() bool {
	return len(n.parts) == 0
}

// last returns the object's own name, which is the last part.
func (n objectName) last() string {
	if len(n.parts) == 0 {
		return ""
	}
	return n.parts[len(n.parts)-1]
}

// qualifier returns the database the name was written with, if any. Hive addresses an
// object as [catalog.]database.object, so a two-part name qualifies with its first
// part and a three-part name with its second.
func (n objectName) qualifier() string {
	if len(n.parts) < 2 {
		return ""
	}
	return n.parts[len(n.parts)-2]
}

// query is a query expression: optional common table expressions and a body made of
// SELECT leaves combined by set operations.
type query struct {
	ctes []*cte
	body *setExpr
}

type cte struct {
	name    string
	columns []string
	query   *query
}

// setExpr is a query body: one leaf, or two bodies combined by a set operation.
// INTERSECT binds tighter than UNION and EXCEPT, and operators of equal precedence
// associate to the left, so the tree is the order HiveQL evaluates them in.
type setExpr struct {
	leaf  *queryPrimary
	op    *setOp
	left  *setExpr
	right *setExpr
}

type setOpKind int

const (
	setOpUnion setOpKind = iota + 1
	setOpIntersect
	setOpExcept
)

type setOp struct {
	kind setOpKind
	all  bool
}

// queryPrimary is one leaf of a query body: a SELECT, or a parenthesised query.
type queryPrimary struct {
	selectStmt *selectStmt
	nested     *query
}

// selectStmt is one SELECT clause group.
type selectStmt struct {
	items []*selectItem
	from  *fromClause
	where *exprSpan
	// groupBy holds the grouping expressions, which an aggregate column records as
	// its group keys.
	groupBy []*exprSpan
	having  *exprSpan
	// windows holds the WINDOW clause's named definitions. `OVER w` and the keys they
	// define decide which columns a windowed value depends on, so they are modelled
	// rather than skipped.
	windows []*windowDefinition
}

// windowDefinition is one entry of a WINDOW clause, `name AS (spec)`. The span covers
// the parentheses, so its keys are read exactly as an inline OVER clause's are.
type windowDefinition struct {
	name string
	spec *exprSpan
}

type selectItem struct {
	// star reports `*`; qualifier is set for `t.*`.
	star      bool
	qualifier string
	expr      *exprSpan
	alias     string
}

// fromClause is the FROM clause: comma-separated relation trees.
type fromClause struct {
	items []*fromItem
}

// fromItem is one node of a FROM tree: a leaf relation, or a join of two trees. A
// leaf carries any LATERAL VIEW clauses the statement wrote after it.
type fromItem struct {
	// left and right are set on a join node.
	left  *fromItem
	right *fromItem
	join  *joinSpec
	// relation, derived and lateralViews are set on a leaf.
	relation     *tableRef
	derived      *derivedTable
	tableFunc    *tableFunction
	lateralViews []*lateralView
}

type joinSpec struct {
	// kind is the join's own words, such as "INNER" or "LEFT OUTER".
	kind  string
	on    *exprSpan
	using []string
}

type tableRef struct {
	name  objectName
	alias string
}

type derivedTable struct {
	query   *query
	alias   string
	columns []string
}

// tableFunction is a table-generating function in FROM, such as explode(...). Its
// columns are unknown without the function's own contract, so the analyzer records
// the arguments as the sources of wildcard columns.
type tableFunction struct {
	call  *exprSpan
	alias string
}

// lateralView is LATERAL VIEW [OUTER] udtf(…) alias AS col, ….
type lateralView struct {
	outer   bool
	call    *exprSpan
	alias   string
	columns []string
}

// exprSpan is a half-open token range. The expression's text is the source between the
// first and the last token, which is what the engine reports for an unaliased column.
type exprSpan struct {
	from int
	to   int
}

func (e *exprSpan) valid() bool {
	return e != nil && e.to > e.from
}

// parser turns a token slice into a statement tree.
type parser struct {
	sql    string
	tokens []hiveparser.Token
	pos    int
}

// parseStatement parses the statement's tokens.
func (p *parser) parseStatement() (*statement, error) {
	// A leading WITH belongs to the query it introduces.
	if p.atWord("WITH") || p.atWord("SELECT") || p.atType(hiveparser.TokLParen) {
		query, err := p.parseQuery()
		if err != nil {
			return nil, err
		}
		return &statement{query: query}, nil
	}
	switch {
	case p.atWord("CREATE"):
		return p.parseCreate()
	case p.atWord("INSERT"):
		insert, err := p.parseInsert()
		if err != nil {
			return nil, err
		}
		return &statement{insert: insert}, nil
	case p.atWord("FROM"):
		return p.parseMultiInsert()
	case p.atWord("UPDATE"):
		return p.parseUpdate()
	case p.atWord("DELETE"):
		return p.parseDelete()
	case p.atWord("MERGE"):
		return nil, errors.New("MERGE is not modelled")
	case p.atWord("LOAD"):
		return p.parseLoadData()
	default:
		// A statement that writes no table and reads none: DDL, permissions,
		// transactions, SET and the like.
		return &statement{}, nil
	}
}

// parseCreate parses a view or a table created from a query. A CREATE that does not
// name a query is a plain DDL statement with no lineage.
func (p *parser) parseCreate() (*statement, error) {
	p.next() // CREATE
	p.acceptWord("OR")
	p.acceptWord("REPLACE")
	p.acceptWord("TEMPORARY")
	p.acceptWord("EXTERNAL")
	p.acceptWord("TRANSACTIONAL")
	materialized := p.acceptWord("MATERIALIZED")
	switch {
	case p.acceptWord("VIEW"):
		created, err := p.parseCreateBody(true, materialized)
		if err != nil {
			return nil, err
		}
		return &statement{create: created}, nil
	case p.acceptWord("TABLE"):
		created, err := p.parseCreateBody(false, false)
		if err != nil {
			return nil, err
		}
		if created == nil {
			// A plain CREATE TABLE carries no query, so it has no lineage.
			return &statement{}, nil
		}
		return &statement{create: created}, nil
	default:
		// CREATE DATABASE, CREATE FUNCTION, CREATE INDEX and the like.
		return &statement{}, nil
	}
}

// parseCreateBody reads the object name and column list, then finds the AS that
// introduces the query. The AS is the one a query follows: `STORED AS PARQUET` is an
// AS too, and taking it would read the storage format as a query.
func (p *parser) parseCreateBody(isView, _ bool) (*createDef, error) {
	p.acceptWord("IF")
	p.acceptWord("NOT")
	p.acceptWord("EXISTS")
	name, err := p.parseObjectName()
	if err != nil {
		return nil, err
	}
	created := &createDef{isView: isView, name: name}
	if p.atType(hiveparser.TokLParen) {
		if isView {
			// A view's parenthesised block is the list of names its output columns get.
			created.columns, err = p.parseNameList()
			if err != nil {
				return nil, err
			}
		} else {
			// A table's is a column definition list (`id int, name string`), which names
			// no lineage: only a view's list renames the query's output.
			p.skipParenBlock()
		}
	}
	// Scan the remaining clauses for the query. A parenthesised clause is skipped whole
	// so a type definition inside PARTITIONED BY cannot be read as an expression.
	for !p.atEOF() {
		if p.peek().Type == hiveparser.TokSemicolon {
			break
		}
		if p.atType(hiveparser.TokLParen) {
			p.skipParenBlock()
			continue
		}
		if p.acceptWord("AS") && p.atQueryStart() {
			query, err := p.parseQuery()
			if err != nil {
				return nil, err
			}
			created.query = query
			return created, nil
		}
		p.next()
	}
	if isView {
		return nil, errors.New("CREATE VIEW without a query")
	}
	return nil, nil
}

// parseInsert parses INSERT [INTO|OVERWRITE] [TABLE] target [(columns)] query. A
// VALUES list carries no lineage and answers a nil definition: it writes rows without
// reading a relation, so no column of another object produces one.
func (p *parser) parseInsert() (*insertDef, error) {
	p.next() // INSERT
	if !p.acceptWord("INTO") {
		p.acceptWord("OVERWRITE")
	}
	p.acceptWord("TABLE")
	name, err := p.parseObjectName()
	if err != nil {
		return nil, err
	}
	insert := &insertDef{name: name}
	if p.atWord("PARTITION") {
		p.next()
		// The partition values are constants, not sources, so the block is skipped.
		if p.atType(hiveparser.TokLParen) {
			p.skipParenBlock()
		}
	}
	p.acceptWord("IF")
	p.acceptWord("NOT")
	p.acceptWord("EXISTS")
	if p.atType(hiveparser.TokLParen) {
		// A column list may follow the target; a parenthesised query would start with
		// SELECT, which is not a name.
		if list, ok := p.tryParseNameList(); ok {
			insert.columns = list
		}
	}
	if p.atWord("VALUES") {
		return nil, nil
	}
	query, err := p.parseQuery()
	if err != nil {
		return nil, err
	}
	insert.query = query
	return insert, nil
}

// parseMultiInsert parses Hive's FROM … INSERT … [INSERT …] shape.
func (p *parser) parseMultiInsert() (*statement, error) {
	p.next() // FROM
	from, err := p.parseFromClause()
	if err != nil {
		return nil, err
	}
	multi := &multiInsert{from: from}
	writes := 0
	for p.atWord("INSERT") {
		writes++
		insert, err := p.parseInsert()
		if err != nil {
			return nil, err
		}
		if insert == nil {
			// A VALUES list writes no column the FROM clause produces.
			continue
		}
		insert.from = from
		multi.inserts = append(multi.inserts, insert)
	}
	if writes == 0 {
		return nil, errors.New("a FROM-first statement with no INSERT")
	}
	if len(multi.inserts) == 0 {
		// Every write was a VALUES list: the FROM clause produces no column of one.
		return &statement{}, nil
	}
	return &statement{multi: multi}, nil
}

// parseUpdate parses UPDATE target SET col = expr, … [WHERE …].
func (p *parser) parseUpdate() (*statement, error) {
	p.next() // UPDATE
	name, err := p.parseObjectName()
	if err != nil {
		return nil, err
	}
	update := &updateDef{name: name}
	if !p.acceptWord("SET") {
		return nil, errors.New("UPDATE without SET")
	}
	stop := expressionStop(fromItemStopKeywords())
	for {
		columnToken, ok := p.takeIdentifier()
		if !ok {
			return nil, errors.New("UPDATE assignment without a column")
		}
		if !p.acceptType(hiveparser.TokEqual) {
			return nil, errors.New("UPDATE assignment without =")
		}
		value := p.scanExpression(stop)
		update.assignments = append(update.assignments, &assignment{column: columnToken, value: value})
		if !p.acceptType(hiveparser.TokComma) {
			break
		}
	}
	if p.acceptWord("WHERE") {
		update.where = p.scanExpression(expressionStop(queryEndKeywords()))
	}
	return &statement{update: update}, nil
}

// parseDelete parses DELETE FROM target [WHERE …].
func (p *parser) parseDelete() (*statement, error) {
	p.next() // DELETE
	p.acceptWord("FROM")
	name, err := p.parseObjectName()
	if err != nil {
		return nil, err
	}
	deleted := &deleteDef{name: name}
	if p.acceptWord("WHERE") {
		deleted.where = p.scanExpression(expressionStop(queryEndKeywords()))
	}
	return &statement{delete: deleted}, nil
}

// parseLoadData parses Hive's LOAD DATA, the statement that puts a file's rows into a
// table: LOAD DATA [LOCAL] INPATH 'path' [OVERWRITE] INTO TABLE name [PARTITION (…)],
// where the partition values are constants. The file names no relation, so what the
// analyzer records is the target and the fact that a file filled it.
func (p *parser) parseLoadData() (*statement, error) {
	p.next() // LOAD
	if !p.acceptWord("DATA") {
		return nil, errors.New("LOAD without DATA")
	}
	load := &loadData{}
	p.acceptWord("LOCAL")
	p.acceptWord("INPATH")
	if p.atType(hiveparser.TokStringLiteral) {
		p.next() // the file path
	}
	p.acceptWord("OVERWRITE")
	p.acceptWord("INTO")
	p.acceptWord("TABLE")
	name, err := p.parseObjectName()
	if err != nil {
		return nil, err
	}
	load.name = name
	if p.acceptWord("PARTITION") {
		p.skipParenBlock()
	}
	return &statement{load: load}, nil
}

// parseQuery parses common table expressions and the query body they introduce.
func (p *parser) parseQuery() (*query, error) {
	result := &query{}
	if p.acceptWord("WITH") {
		ctes, err := p.parseCTEs()
		if err != nil {
			return nil, err
		}
		result.ctes = ctes
	}
	body, err := p.parseSetExpr()
	if err != nil {
		return nil, err
	}
	result.body = body
	return result, nil
}

// parseCTEs parses `name [(columns)] AS (query)` definitions.
func (p *parser) parseCTEs() ([]*cte, error) {
	var ctes []*cte
	for {
		name, ok := p.takeIdentifier()
		if !ok {
			return nil, errors.New("WITH without a name")
		}
		defined := &cte{name: name}
		if p.atType(hiveparser.TokLParen) {
			columns, err := p.parseNameList()
			if err != nil {
				return nil, err
			}
			defined.columns = columns
		}
		if !p.acceptWord("AS") {
			return nil, fmt.Errorf("CTE %q without AS", name)
		}
		if !p.acceptType(hiveparser.TokLParen) {
			return nil, fmt.Errorf("CTE %q without a body", name)
		}
		body, err := p.parseQuery()
		if err != nil {
			return nil, err
		}
		if !p.acceptType(hiveparser.TokRParen) {
			return nil, fmt.Errorf("CTE %q body is not closed", name)
		}
		defined.query = body
		ctes = append(ctes, defined)
		if !p.acceptType(hiveparser.TokComma) {
			return ctes, nil
		}
	}
}

// parseSetExpr parses query leaves combined by UNION, INTERSECT and EXCEPT.
func (p *parser) parseSetExpr() (*setExpr, error) {
	return p.parseSetExprPrecedence(0)
}

// setOperationPrecedence ranks the set operators the way HiveQL binds them: INTERSECT
// binds tighter than UNION and EXCEPT.
func setOperationPrecedence(kind setOpKind) int {
	if kind == setOpIntersect {
		return 2
	}
	return 1
}

// parseSetExprPrecedence parses a body, taking every operator that binds at least as
// tightly as minPrecedence. The right side is parsed at the operator's own precedence
// plus one, which is what makes operators of equal precedence associate to the left.
func (p *parser) parseSetExprPrecedence(minPrecedence int) (*setExpr, error) {
	leaf, err := p.parseQueryPrimary()
	if err != nil {
		return nil, err
	}
	body := &setExpr{leaf: leaf}
	for {
		mark := p.pos
		kind, ok := p.takeSetOperation()
		if !ok {
			return body, nil
		}
		precedence := setOperationPrecedence(kind)
		if precedence < minPrecedence {
			p.pos = mark
			return body, nil
		}
		all := p.acceptWord("ALL")
		if !all {
			// DISTINCT is the default and may still be spelled out.
			p.acceptWord("DISTINCT")
		}
		right, err := p.parseSetExprPrecedence(precedence + 1)
		if err != nil {
			return nil, err
		}
		op := setOp{kind: kind, all: all}
		body = &setExpr{op: &op, left: body, right: right}
	}
}

// takeSetOperation reads a set operation keyword; MINUS is Hive's name for what the
// model records as EXCEPT.
func (p *parser) takeSetOperation() (setOpKind, bool) {
	switch {
	case p.acceptWord("UNION"):
		return setOpUnion, true
	case p.acceptWord("INTERSECT"):
		return setOpIntersect, true
	case p.acceptWord("EXCEPT"):
		return setOpExcept, true
	case p.acceptWord("MINUS"):
		return setOpExcept, true
	default:
		return 0, false
	}
}

// parseQueryPrimary parses a SELECT or a parenthesised query.
func (p *parser) parseQueryPrimary() (*queryPrimary, error) {
	if p.acceptType(hiveparser.TokLParen) {
		nested, err := p.parseQuery()
		if err != nil {
			return nil, err
		}
		if !p.acceptType(hiveparser.TokRParen) {
			return nil, errors.New("a parenthesised query is not closed")
		}
		return &queryPrimary{nested: nested}, nil
	}
	selectStmt, err := p.parseSelect()
	if err != nil {
		return nil, err
	}
	return &queryPrimary{selectStmt: selectStmt}, nil
}

// parseSelect parses one SELECT clause group.
func (p *parser) parseSelect() (*selectStmt, error) {
	if !p.acceptWord("SELECT") {
		return nil, fmt.Errorf("expected SELECT, found %q", p.peek().Str)
	}
	p.acceptWord("DISTINCT")
	p.acceptWord("ALL")
	stmt := &selectStmt{}
	for {
		item, err := p.parseSelectItem()
		if err != nil {
			return nil, err
		}
		stmt.items = append(stmt.items, item)
		if !p.acceptType(hiveparser.TokComma) {
			break
		}
	}
	if p.acceptWord("FROM") {
		from, err := p.parseFromClause()
		if err != nil {
			return nil, err
		}
		stmt.from = from
	}
	if p.acceptWord("WHERE") {
		stmt.where = p.scanExpression(expressionStop(queryEndKeywords()))
	}
	if p.acceptWord("GROUP") {
		if !p.acceptWord("BY") {
			return nil, errors.New("GROUP without BY")
		}
		grouped, err := p.parseGroupBy()
		if err != nil {
			return nil, err
		}
		stmt.groupBy = grouped
	}
	if p.acceptWord("HAVING") {
		stmt.having = p.scanExpression(expressionStop(queryEndKeywords()))
	}
	// A named window is read before the tail is skipped: `OVER w` names it, and the keys
	// the clause defines are columns a windowed value depends on.
	if p.acceptWord("WINDOW") {
		stmt.windows = p.parseWindows()
	}
	// The remaining clauses decide ordering and limits, not lineage: they are skipped
	// rather than modelled, and no gap is reported because nothing is lost.
	p.skipToQueryEnd()
	return stmt, nil
}

// parseWindows parses `name AS (spec), …` after the WINDOW keyword. A clause this reader
// cannot make sense of leaves the cursor where the clause starts and defines nothing:
// the statement still parses, and the analyzer reports the named window it cannot
// resolve where `OVER` names it, which is more useful than failing the statement.
func (p *parser) parseWindows() []*windowDefinition {
	start := p.pos
	windows := make([]*windowDefinition, 0, 2)
	for {
		name, ok := p.takeIdentifier()
		if !ok || !p.acceptWord("AS") {
			p.pos = start
			return nil
		}
		if !p.atType(hiveparser.TokLParen) {
			p.pos = start
			return nil
		}
		open := p.pos
		p.skipParenBlock()
		windows = append(windows, &windowDefinition{name: name, spec: &exprSpan{from: open, to: p.pos}})
		if !p.acceptType(hiveparser.TokComma) {
			return windows
		}
	}
}

// parseSelectItem parses one select-list item: a wildcard, or an expression with an
// optional alias.
func (p *parser) parseSelectItem() (*selectItem, error) {
	if p.atType(hiveparser.TokStar) {
		p.next()
		return &selectItem{star: true}, nil
	}
	// `qualifier.*` is a token run of identifiers separated by dots and ending in a
	// star. It is recognized here so the wildcard is not read as a multiplication.
	if qualifier, ok := p.peekWildcardQualifier(); ok {
		return &selectItem{star: true, qualifier: qualifier}, nil
	}

	stop := expressionStop(selectItemStopKeywords())
	span := p.scanExpression(stop)
	if !span.valid() {
		return nil, errors.New("empty select item")
	}
	item := &selectItem{expr: span}
	// An alias is the last top-level AS and the identifier after it; the AS belongs to
	// the item, not to the expression, so the expression ends before it.
	if aliasIndex, ok := p.lastTopLevelWord(span, "AS"); ok && aliasIndex+1 < span.to {
		if alias, ok := p.identifierAt(aliasIndex + 1); ok {
			item.alias = alias
			item.expr = &exprSpan{from: span.from, to: aliasIndex}
			return item, nil
		}
	}
	// Hive also accepts an alias without AS: two adjacent names, or an expression
	// followed by one, end the expression and name its output.
	if alias, ok := p.trailingAlias(span); ok {
		item.alias = alias
		item.expr = &exprSpan{from: span.from, to: span.to - 1}
	}
	return item, nil
}

// peekWildcardQualifier recognizes `t.*` and `db.t.*` without consuming them.
func (p *parser) peekWildcardQualifier() (string, bool) {
	i := p.pos
	parts := 0
	for i < len(p.tokens) {
		token := p.tokens[i]
		if token.Type == hiveparser.TokIdentifier && !token.Quoted {
			parts++
			i++
			if i < len(p.tokens) && p.tokens[i].Type == hiveparser.TokDot {
				i++
				continue
			}
			return "", false
		}
		if token.Type == hiveparser.TokIdentifier && token.Quoted {
			parts++
			i++
			if i < len(p.tokens) && p.tokens[i].Type == hiveparser.TokDot {
				i++
				continue
			}
			return "", false
		}
		break
	}
	if parts == 0 || i >= len(p.tokens) || p.tokens[i].Type != hiveparser.TokStar {
		return "", false
	}
	// The star has to end the item: `a.b*` is not a wildcard.
	if i+1 < len(p.tokens) && p.tokens[i+1].Type == hiveparser.TokDot {
		return "", false
	}
	qualifier := identifierName(p.tokens[i-2])
	p.pos = i + 1
	return qualifier, true
}

// trailingAlias recognizes an item written without AS: its last token is an
// identifier that the token before it does not turn into part of a larger name or an
// operand.
func (p *parser) trailingAlias(span *exprSpan) (string, bool) {
	if span == nil || span.to-span.from < 2 {
		return "", false
	}
	last := p.tokens[span.to-1]
	if last.Type != hiveparser.TokIdentifier || last.Quoted {
		// A quoted trailing name is an alias too, but only when the item before it is
		// clearly a complete expression; the unquoted case is the one the grammar's
		// own examples use, so a qualified name stays whole.
		if last.Type != hiveparser.TokIdentifier {
			return "", false
		}
	}
	previous := p.tokens[span.to-2]
	switch previous.Type {
	case hiveparser.TokIdentifier, hiveparser.TokStringLiteral, hiveparser.TokIntegralLiteral,
		hiveparser.TokNumberLiteral, hiveparser.TokNumber,
		hiveparser.TokRParen, hiveparser.TokRSquare, hiveparser.KW_END:
		return identifierName(last), true
	default:
		return "", false
	}
}

// parseFromClause parses the relations a FROM clause introduces.
func (p *parser) parseFromClause() (*fromClause, error) {
	from := &fromClause{}
	for {
		item, err := p.parseFromItem()
		if err != nil {
			return nil, err
		}
		from.items = append(from.items, item)
		if !p.acceptType(hiveparser.TokComma) {
			return from, nil
		}
	}
}

// parseFromItem parses a relation tree: one relation, its lateral views, and the joins
// that follow it.
func (p *parser) parseFromItem() (*fromItem, error) {
	left, err := p.parseRelation()
	if err != nil {
		return nil, err
	}
	for {
		kind, ok := p.takeJoinKind()
		if !ok {
			return left, nil
		}
		right, err := p.parseRelation()
		if err != nil {
			return nil, err
		}
		join := &joinSpec{kind: kind}
		if p.acceptWord("ON") {
			join.on = p.scanExpression(expressionStop(joinStopKeywords()))
		} else if p.acceptWord("USING") {
			if p.atType(hiveparser.TokLParen) {
				columns, err := p.parseNameList()
				if err != nil {
					return nil, err
				}
				join.using = columns
			}
		}
		left = &fromItem{left: left, right: right, join: join}
	}
}

// parseRelation parses one leaf: a table, a derived table or a table function,
// together with its alias and lateral views.
func (p *parser) parseRelation() (*fromItem, error) {
	item := &fromItem{}
	switch {
	case p.atType(hiveparser.TokLParen) && p.parenthesisStartsQuery():
		p.next()
		body, err := p.parseQuery()
		if err != nil {
			return nil, err
		}
		if !p.acceptType(hiveparser.TokRParen) {
			return nil, errors.New("a derived table is not closed")
		}
		derived := &derivedTable{query: body}
		derived.alias, derived.columns = p.parseOptionalAlias()
		item.derived = derived
	case p.atType(hiveparser.TokLParen):
		// A parenthesised join tree.
		p.next()
		inner, err := p.parseFromItem()
		if err != nil {
			return nil, err
		}
		if !p.acceptType(hiveparser.TokRParen) {
			return nil, errors.New("a parenthesised relation is not closed")
		}
		item = inner
	default:
		name, err := p.parseObjectName()
		if err != nil {
			return nil, err
		}
		// A table-generating function call is a relation whose columns the function
		// declares rather than the catalog.
		if p.atType(hiveparser.TokLParen) {
			call := p.scanParenthesisedCall(name)
			function := &tableFunction{call: call}
			function.alias, _ = p.parseOptionalAlias()
			item.tableFunc = function
			break
		}
		ref := &tableRef{name: name}
		ref.alias, _ = p.parseOptionalAlias()
		p.skipTableSuffix()
		item.relation = ref
	}
	// LATERAL VIEW clauses follow the relation they extend.
	for p.atWord("LATERAL") {
		lateral, err := p.parseLateralView()
		if err != nil {
			return nil, err
		}
		item.lateralViews = append(item.lateralViews, lateral)
	}
	return item, nil
}

// parseLateralView parses LATERAL VIEW [OUTER] udtf(…) [alias] AS col, ….
func (p *parser) parseLateralView() (*lateralView, error) {
	p.next() // LATERAL
	if !p.acceptWord("VIEW") {
		return nil, errors.New("LATERAL without VIEW")
	}
	lateral := &lateralView{}
	if p.acceptWord("OUTER") {
		lateral.outer = true
	}
	name, err := p.parseObjectName()
	if err != nil {
		return nil, err
	}
	lateral.call = p.scanParenthesisedCall(name)
	lateral.alias, _ = p.parseOptionalAlias()
	if p.acceptWord("AS") {
		for {
			column, ok := p.takeIdentifier()
			if !ok {
				return nil, errors.New("LATERAL VIEW AS without a column")
			}
			lateral.columns = append(lateral.columns, column)
			if !p.acceptType(hiveparser.TokComma) {
				break
			}
		}
	}
	if lateral.call == nil {
		return nil, errors.New("LATERAL VIEW without a function")
	}
	return lateral, nil
}

// parseOptionalAlias reads an alias, with or without AS, and a declared column list.
func (p *parser) parseOptionalAlias() (string, []string) {
	alias := ""
	p.acceptWord("AS")
	if name, ok := p.takeIdentifier(); ok {
		alias = name
	}
	var columns []string
	if p.atType(hiveparser.TokLParen) {
		if list, err := p.parseNameList(); err == nil {
			columns = list
		}
	}
	return alias, columns
}

// skipTableSuffix consumes the clauses Hive allows after a relation and before its
// alias: TABLESAMPLE and a version specifier. They decide which rows are read, not
// which columns flow, so they are skipped.
func (p *parser) skipTableSuffix() {
	for p.atWord("TABLESAMPLE") {
		p.next()
		if p.atType(hiveparser.TokLParen) {
			p.skipParenBlock()
		}
	}
}

// parseObjectName parses a dotted object name.
func (p *parser) parseObjectName() (objectName, error) {
	var name objectName
	for {
		part, ok := p.takeIdentifier()
		if !ok {
			return objectName{}, fmt.Errorf("expected a name, found %q", p.peek().Str)
		}
		name.parts = append(name.parts, part)
		if !p.acceptType(hiveparser.TokDot) {
			return name, nil
		}
	}
}

// parseNameList parses a parenthesised comma-separated name list.
func (p *parser) parseNameList() ([]string, error) {
	names, ok := p.tryParseNameList()
	if !ok {
		return nil, errors.New("expected a name list")
	}
	return names, nil
}

// tryParseNameList parses a parenthesised name list when the parentheses hold names.
// A parenthesised query answers ok = false, so a caller can tell the two apart.
func (p *parser) tryParseNameList() ([]string, bool) {
	if !p.atType(hiveparser.TokLParen) {
		return nil, false
	}
	mark := p.pos
	p.next()
	var names []string
	for {
		name, ok := p.takeName()
		if !ok {
			p.pos = mark
			return nil, false
		}
		names = append(names, name)
		if p.acceptType(hiveparser.TokComma) {
			continue
		}
		if p.acceptType(hiveparser.TokRParen) {
			return names, true
		}
		p.pos = mark
		return nil, false
	}
}

// scanExpression records the token span of an expression and advances past it. The
// span ends before the first token the caller's stop function accepts at depth zero.
func (p *parser) scanExpression(stop func(hiveparser.Token) bool) *exprSpan {
	start := p.pos
	depth := 0
	for !p.atEOF() {
		token := p.peek()
		// The stop is checked at depth zero, before a closing token updates the depth:
		// the ')' that closes a call belongs to the expression, while a ')' at depth
		// zero closes an enclosing context and ends it.
		if depth == 0 && stop(token) {
			return p.finishExpression(start)
		}
		switch token.Type {
		case hiveparser.TokLParen, hiveparser.TokLSquare, hiveparser.TokLCurly:
			depth++
		case hiveparser.TokRParen, hiveparser.TokRSquare, hiveparser.TokRCurly:
			if depth == 0 {
				return p.finishExpression(start)
			}
			depth--
		default:
		}
		p.next()
	}
	return p.finishExpression(start)
}

func (p *parser) finishExpression(start int) *exprSpan {
	if p.pos == start {
		return nil
	}
	return &exprSpan{from: start, to: p.pos}
}

// scanParenthesisedCall records the span of `name(args)` after the name was read, so
// the analyzer can see the function's name and its arguments together.
func (p *parser) scanParenthesisedCall(name objectName) *exprSpan {
	if !p.atType(hiveparser.TokLParen) {
		return nil
	}
	start := p.pos - len(name.parts)*2 + 1
	p.skipParenBlock()
	return &exprSpan{from: start, to: p.pos}
}

// skipParenBlock advances past a balanced parenthesised block.
func (p *parser) skipParenBlock() {
	if !p.atType(hiveparser.TokLParen) {
		return
	}
	depth := 0
	for !p.atEOF() {
		switch p.next().Type {
		case hiveparser.TokLParen:
			depth++
		case hiveparser.TokRParen:
			depth--
			if depth == 0 {
				return
			}
		default:
			// A token inside the block that does not nest.
		}
	}
}

// parenthesisStartsQuery reports whether the parenthesis at the cursor introduces a
// query rather than a parenthesised relation or an expression.
func (p *parser) parenthesisStartsQuery() bool {
	next := p.peekAt(1)
	return isWord(next, "SELECT") || isWord(next, "WITH")
}

// skipToQueryEnd advances past the clauses a query may carry that decide ordering and
// limits rather than lineage.
func (p *parser) skipToQueryEnd() {
	for !p.atEOF() {
		token := p.peek()
		if token.Type == hiveparser.TokRParen || token.Type == hiveparser.TokSemicolon {
			return
		}
		if isSetOperation(token) {
			return
		}
		// The next write of a `FROM … INSERT … INSERT …` statement starts its own query,
		// so a query that ends before it must hand the cursor back rather than skip it.
		if isWord(token, "INSERT") {
			return
		}
		p.next()
	}
}

// lastTopLevelWord returns the token index of the last word at depth zero in the span.
func (p *parser) lastTopLevelWord(span *exprSpan, word string) (int, bool) {
	depth := 0
	found := -1
	for i := span.from; i < span.to; i++ {
		token := p.tokens[i]
		switch token.Type {
		case hiveparser.TokLParen, hiveparser.TokLSquare, hiveparser.TokLCurly:
			depth++
		case hiveparser.TokRParen, hiveparser.TokRSquare, hiveparser.TokRCurly:
			depth--
		default:
			if depth == 0 && isWord(token, word) {
				found = i
			}
		}
	}
	return found, found >= 0
}

// takeJoinKind reads the words of a join, reporting the kind it named. A comma has
// already been consumed by the caller and is a cross join.
func (p *parser) takeJoinKind() (string, bool) {
	kind := ""
	for {
		switch {
		case p.acceptWord("CROSS"):
			kind = "CROSS"
		case p.acceptWord("INNER"):
			kind = "INNER"
		case p.acceptWord("LEFT"):
			kind = "LEFT"
		case p.acceptWord("RIGHT"):
			kind = "RIGHT"
		case p.acceptWord("FULL"):
			kind = "FULL"
		case p.acceptWord("SEMI"):
			kind = "SEMI"
		case p.acceptWord("ANTI"):
			kind = "ANTI"
		case p.acceptWord("OUTER"):
			if kind == "" {
				return "", false
			}
			kind += " OUTER"
		case p.acceptType(hiveparser.TokComma):
			return "CROSS", true
		default:
			if p.acceptWord("JOIN") {
				if kind == "" {
					kind = "INNER"
				}
				return kind, true
			}
			return "", false
		}
	}
}

// peek returns the token at the cursor, or EOF at the end.
func (p *parser) peek() hiveparser.Token {
	return p.peekAt(0)
}

func (p *parser) peekAt(offset int) hiveparser.Token {
	if p.pos+offset >= len(p.tokens) {
		return hiveparser.Token{Type: hiveparser.TokEOF}
	}
	return p.tokens[p.pos+offset]
}

func (p *parser) next() hiveparser.Token {
	token := p.peek()
	if p.pos < len(p.tokens) {
		p.pos++
	}
	return token
}

func (p *parser) atEOF() bool {
	return p.peek().Type == hiveparser.TokEOF
}

func (p *parser) atType(tokenType hiveparser.TokenType) bool {
	return p.peek().Type == tokenType
}

func (p *parser) acceptType(tokenType hiveparser.TokenType) bool {
	if p.atType(tokenType) {
		p.next()
		return true
	}
	return false
}

func (p *parser) atWord(word string) bool {
	return isWord(p.peek(), word)
}

func (p *parser) acceptWord(word string) bool {
	if p.atWord(word) {
		p.next()
		return true
	}
	return false
}

// atQueryStart reports whether the cursor is at something a query can start with.
func (p *parser) atQueryStart() bool {
	return p.atWord("SELECT") || p.atWord("WITH") || (p.atType(hiveparser.TokLParen) && p.parenthesisStartsQuery())
}

// takeIdentifier reads an identifier and returns the name the engine binds it by.
func (p *parser) takeIdentifier() (string, bool) {
	token := p.peek()
	if token.Type != hiveparser.TokIdentifier {
		return "", false
	}
	p.next()
	return identifierName(token), true
}

// takeName consumes one name where the grammar is unambiguous that a name stands —
// inside a parenthesised name list — so a keyword the grammar does not reserve can
// name a column, as in `CREATE VIEW v (type) AS …` and `JOIN b USING (key)`.
func (p *parser) takeName() (string, bool) {
	token := p.peek()
	if !nameToken(token) {
		return "", false
	}
	p.next()
	return identifierName(token), true
}

// identifierAt returns the name of the identifier at a token index.
func (p *parser) identifierAt(index int) (string, bool) {
	if index < 0 || index >= len(p.tokens) {
		return "", false
	}
	token := p.tokens[index]
	if token.Type != hiveparser.TokIdentifier {
		return "", false
	}
	return identifierName(token), true
}

// identifierName is the name an identifier token binds: a backtick-quoted identifier
// keeps its case, and an unquoted one is folded to lower case the way Hive folds it.
func identifierName(token hiveparser.Token) string {
	if token.Quoted {
		return token.Str
	}
	return strings.ToLower(token.Str)
}

// nameToken reports whether a token can be a name where the grammar expects one.
//
// Hive reserves only a small set of its words. `type`, `status`, `comment`, `key` and
// most of the others the lexer classifies as keywords are ordinary identifiers, so a
// keyword token is a spelling of a name rather than a different kind of token. A
// literal is never a name, and neither is punctuation.
func nameToken(token hiveparser.Token) bool {
	if token.Type == hiveparser.TokIdentifier {
		return true
	}
	switch token.Type {
	case hiveparser.TokEOF, hiveparser.TokInvalid,
		hiveparser.TokStringLiteral, hiveparser.TokCharSetLiteral, hiveparser.TokCharSetName,
		hiveparser.TokIntegralLiteral, hiveparser.TokNumberLiteral,
		hiveparser.TokByteLengthLiteral, hiveparser.TokNumber, hiveparser.TokQueryHint:
		return false
	default:
		return wordShape(token.Str)
	}
}

// wordShape reports whether text is spelled like an identifier: a letter or an
// underscore, then letters, digits and underscores.
func wordShape(text string) bool {
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
		case c >= '0' && c <= '9':
			if i == 0 {
				return false
			}
		default:
			return false
		}
	}
	return text != ""
}

// isWord reports whether a token is the given keyword. A quoted identifier that spells
// a keyword is a name, not the keyword.
func isWord(token hiveparser.Token, word string) bool {
	if token.Quoted || token.Type == hiveparser.TokStringLiteral {
		return false
	}
	return strings.EqualFold(token.Str, word)
}

// isSetOperation reports whether a token names a set operation.
func isSetOperation(token hiveparser.Token) bool {
	return isWord(token, "UNION") || isWord(token, "INTERSECT") ||
		isWord(token, "EXCEPT") || isWord(token, "MINUS")
}

// exprStop decides where an expression ends.
type exprStop func(hiveparser.Token) bool

// expressionStop builds a stop function from keyword and punctuation sets.
func expressionStop(keywords map[string]bool) exprStop {
	return func(token hiveparser.Token) bool {
		switch token.Type {
		case hiveparser.TokComma, hiveparser.TokSemicolon, hiveparser.TokRParen,
			hiveparser.TokRSquare, hiveparser.TokRCurly:
			return true
		}
		if token.Quoted {
			return false
		}
		if isSetOperation(token) {
			return true
		}
		return keywords[strings.ToUpper(token.Str)]
	}
}

// wordSet builds a keyword set from words.
func wordSet(words ...string) map[string]bool {
	set := make(map[string]bool, len(words))
	for _, word := range words {
		set[word] = true
	}
	return set
}

// selectItemStopKeywords end a select item: the clauses that may follow the list.
func selectItemStopKeywords() map[string]bool {
	return wordSet(
		"FROM", "WHERE", "GROUP", "HAVING", "WINDOW", "ORDER", "CLUSTER", "DISTRIBUTE",
		"SORT", "LIMIT", "LATERAL", "INSERT",
	)
}

// queryEndKeywords end a query at the clauses that follow it.
func queryEndKeywords() map[string]bool {
	return wordSet(
		"GROUP", "HAVING", "WINDOW", "ORDER", "CLUSTER", "DISTRIBUTE", "SORT", "LIMIT",
		"LATERAL", "INSERT",
	)
}

// parseGroupBy reads the grouping expressions after GROUP BY. Hive writes a grouping
// specification five ways — `a, b WITH ROLLUP`, `a, b WITH CUBE`, `ROLLUP(a, b)`,
// `CUBE(a, b)` and `GROUPING SETS ((a, b), (a), ())` — and in every one the keys the
// aggregate records are the expressions the groupings name. The clause's own words are
// not columns, so reading `WITH ROLLUP` as part of the last key would put a name in the
// registry's transformation that the engine never groups by.
func (p *parser) parseGroupBy() ([]*exprSpan, error) {
	var keys []*exprSpan
	for {
		switch {
		case p.atWord("GROUPING") && isWord(p.peekAt(1), "SETS"):
			p.next() // GROUPING
			p.next() // SETS
			grouped, err := p.parseGroupingSpec()
			if err != nil {
				return nil, err
			}
			keys = append(keys, grouped...)
		case p.atGroupingFunction():
			p.next() // ROLLUP or CUBE
			grouped, err := p.parseGroupingSpec()
			if err != nil {
				return nil, err
			}
			keys = append(keys, grouped...)
		default:
			group := p.scanExpression(p.groupByStop())
			if group.valid() {
				keys = append(keys, group)
			}
		}
		if !p.acceptType(hiveparser.TokComma) {
			break
		}
	}
	// `WITH ROLLUP` and `WITH CUBE` name no column of their own: the keys above are the
	// groupings they expand, and the clause is read only so the next one starts where it
	// really does.
	if p.acceptWord("WITH") {
		p.acceptWord("ROLLUP")
		p.acceptWord("CUBE")
	}
	return keys, nil
}

// groupByStop ends one grouping expression: at the next clause or comma, and before the
// `GROUPING SETS` specification that `GROUP BY a, b GROUPING SETS (…)` writes after the
// key list. A `GROUPING` that is not followed by SETS is an expression, so it is read as
// one rather than cut off.
func (p *parser) groupByStop() exprStop {
	stop := expressionStop(groupByEndKeywords())
	return func(token hiveparser.Token) bool {
		if stop(token) {
			return true
		}
		return isWord(token, "GROUPING") && isWord(p.peekAt(1), "SETS")
	}
}

// atGroupingFunction reports whether the cursor is at `ROLLUP(…)` or `CUBE(…)`, which is a
// grouping specification rather than a call in the grouping list.
func (p *parser) atGroupingFunction() bool {
	if !p.atWord("ROLLUP") && !p.atWord("CUBE") {
		return false
	}
	return p.peekAt(1).Type == hiveparser.TokLParen
}

// parseGroupingSpec reads one grouping specification's parenthesised list and returns the
// expressions it groups by: `((a, b), (a), ())` names a, b and nothing for the empty
// grouping, and `(a, b)` names a and b. The same expression may appear in several
// groupings, and the caller records it once.
func (p *parser) parseGroupingSpec() ([]*exprSpan, error) {
	if !p.atType(hiveparser.TokLParen) {
		return nil, errors.New("a grouping specification without a grouping list")
	}
	p.next()
	var keys []*exprSpan
	for {
		if p.atEOF() {
			return nil, errors.New("an unterminated grouping specification")
		}
		if p.acceptType(hiveparser.TokRParen) {
			return keys, nil
		}
		if p.acceptType(hiveparser.TokComma) {
			continue
		}
		if p.atType(hiveparser.TokLParen) {
			inner, err := p.parseGroupingSpec()
			if err != nil {
				return nil, err
			}
			keys = append(keys, inner...)
			continue
		}
		group := p.scanExpression(expressionStop(nil))
		if group.valid() {
			keys = append(keys, group)
		}
	}
}

// groupByEndKeywords end one grouping expression.
func groupByEndKeywords() map[string]bool {
	return wordSet(
		"HAVING", "WINDOW", "ORDER", "CLUSTER", "DISTRIBUTE", "SORT", "LIMIT", "LATERAL",
		"INSERT", "WITH",
	)
}

// fromItemStopKeywords end a FROM item.
func fromItemStopKeywords() map[string]bool {
	return wordSet(
		"WHERE", "GROUP", "HAVING", "WINDOW", "ORDER", "CLUSTER", "DISTRIBUTE", "SORT",
		"LIMIT", "LATERAL", "INSERT",
	)
}

// joinStopKeywords end an ON predicate: the next join, or the end of the FROM clause.
func joinStopKeywords() map[string]bool {
	set := fromItemStopKeywords()
	for _, word := range []string{"JOIN", "INNER", "LEFT", "RIGHT", "FULL", "CROSS", "SEMI", "ANTI", "OUTER"} {
		set[word] = true
	}
	return set
}
