package scope

import (
	"slices"
	"strings"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/model"
)

// Scope represents a lexical scope in SQL, tracking available tables and columns.
// Scopes are nested (e.g., subquery inside a main query).
type Scope struct {
	parent *Scope
	// definitions, when set, is the scope whose CTE definitions this one resolves
	// while resolving none of its relations. A clause can read a statement's CTEs
	// without being able to name the relations its query selects from, and the
	// two namespaces have to be reachable separately: a subquery written inside
	// ON CONFLICT resolves `FROM c` against the statement's CTEs, while `c.x`
	// beside it stays unresolved. See NewScopeWithDefinitions.
	definitions *Scope
	// Relations available in this scope, in registration order. They are a slice
	// rather than a map keyed by name because two relations can carry the same
	// name when they come from different qualifiers (db1.t and db2.t), and both
	// have to stay addressable: a map keyed by name silently keeps only one.
	relations []*TableRef
	// foldNames makes a relation's and a CTE's name compare case-insensitively, which is how
	// an engine whose identifiers are case-insensitive binds a reference: `SELECT T.a FROM t`
	// reads the table `t`. It is off by default, because a case-sensitive engine really does
	// treat `T` and `t` as different objects — MySQL's table names on a case-sensitive
	// filesystem, a PostgreSQL quoted alias — and a dialect turns it on for itself
	// (Scope.SetFoldNames). A child scope inherits it from its parent.
	foldNames bool
	// wholeRowReferences makes a bare name that matches a relation in scope and no
	// column resolve to that relation's whole row. It is off by default, because an
	// engine without a row type treats such a name as a column and nothing else, and
	// a dialect turns it on for itself (Scope.SetWholeRowReferences). A child scope
	// inherits it from its parent.
	wholeRowReferences bool
	// verifyQualifiedColumns makes a qualified reference to a described relation
	// fail when that relation does not own the column, the rule resolveInScope
	// already applies to an unqualified name. It is off by default, because most
	// dialects resolve a qualifier against the relations the statement introduced
	// and never against the catalog, and a dialect turns it on for itself
	// (Scope.SetVerifyQualifiedColumns). A child scope inherits it from its parent.
	verifyQualifiedColumns bool
	// CTEs available in this scope
	ctes map[string]*CTEDefinition
	// Output columns for this scope (for SELECT statements)
	outputColumns []OutputColumn
}

// NewScope creates a new scope with an optional parent.
func NewScope(parent *Scope) *Scope {
	var fold, verify, wholeRow bool
	if parent != nil {
		fold = parent.foldNames
		verify = parent.verifyQualifiedColumns
		wholeRow = parent.wholeRowReferences
	}
	return &Scope{
		parent:                 parent,
		foldNames:              fold,
		verifyQualifiedColumns: verify,
		wholeRowReferences:     wholeRow,
		relations:              make([]*TableRef, 0),
		ctes:                   make(map[string]*CTEDefinition),
		outputColumns:          make([]OutputColumn, 0),
	}
}

// SetFoldNames declares that this scope's engine binds identifiers case-insensitively, so a
// reference that differs only in case from the name a relation or a CTE was written with
// resolves to it. It is set on a root scope, and every child scope created afterwards inherits
// it; the default is the byte-for-byte comparison every other dialect keeps.
//
// The dialect that sets it is the one whose engine is case-insensitive: a T-SQL identifier is
// bound by the database's collation, which is case-insensitive by default, so
// `SELECT T.a FROM t` is valid and has lineage. A case-sensitive engine must not set it —
// MySQL on a case-sensitive filesystem and a PostgreSQL quoted alias both name different
// objects with `T` and `t` — and a missing reference is reported as a gap by the caller rather
// than silently bound to the wrong relation.
func (s *Scope) SetFoldNames(fold bool) {
	s.foldNames = fold
}

// SetVerifyQualifiedColumns declares that this scope's engine resolves a qualified
// reference against the catalog as well as against the relation it names: a
// reference whose qualifier addresses a relation the catalog describes and which
// does not own the column resolves to nothing, the way `column not found` already
// answers an unqualified name no relation in scope owns (resolveInScope). It is
// set on a root scope, and every child scope created afterwards inherits it.
//
// The dialect that sets it is the one whose engine answers that question from the
// catalog: Doris reports `Unknown column 'nope' in 'ev2'` for `SELECT ev2.nope FROM
// ev2`. A dialect that leaves it off keeps the reading it always had — the qualifier
// is bound to a relation and the column is taken on faith — which is what a dialect
// has to do when the relations it registers are not described by the catalog.
//
// Only what the catalog describes is asked, and a relation it cannot describe keeps
// the lenient reading even when this is on: ColumnNames reports nil for one whose
// lookup is absent, and a relation whose lookup answers with no names at all is
// unknown rather than empty. A *query-local* relation — a CTE, a derived table, a
// table function — is not asked either, even when it carries a lookup, because that
// list is the analyzer's own account of what the query exposes (the names its
// lineage happens to carry, the placeholder a generator is named after) rather than
// what the engine accepts. A reference already resolved against the scope it came
// from is the other scope's to answer. A column name is compared the way
// resolveInScope compares it, case-insensitively, because that is the rule a column
// name is bound by wherever this scope matches one.
func (s *Scope) SetVerifyQualifiedColumns(verify bool) {
	s.verifyQualifiedColumns = verify
}

// SetWholeRowReferences declares that this scope's engine resolves a bare name that
// matches no column against the relations in scope: the name addresses the FROM item
// it matches, and reading it means reading that row. It is set on a root scope, and
// every child scope created afterwards inherits it.
//
// The dialect that sets it is the one whose engine has a row type: PostgreSQL reads
// `SELECT u FROM docs d, unnest(d.arr) AS u` as the whole row the function produced,
// not as a column named `u`. A dialect that leaves it off keeps the reading it always
// had, where such a name is a column and an unmatched one is attributed to the one
// relation in scope or reported. Columns are answered first, at each level, because
// that is the order the engine resolves a bare name in; a relation whose columns the
// catalog does not describe loses to the alias that certainly names it.
//
// An engine without a row type must not set it: there the name is a column, and
// answering a relation's whole row instead fabricates an edge for a statement the
// engine rejects rather than reporting the missing column.
func (s *Scope) SetWholeRowReferences(wholeRow bool) {
	s.wholeRowReferences = wholeRow
}

// sameAddress reports whether two relation keys address one relation, under this scope's
// name rule. Two relations that differ only in case are one relation to a case-insensitive
// engine, so registering the second replaces the first rather than coexisting with it.
func (s *Scope) sameAddress(a, b RelationKey) bool {
	return namesMatch(a.Name, b.Name, s.foldNames) && namesMatch(a.Qualifier, b.Qualifier, s.foldNames)
}

// NewScopeWithDefinitions creates a scope that resolves the CTE definitions of
// definitions while resolving the relations of parent. The two namespaces are
// usually reached through the same link, which is why NewScope is the ordinary
// constructor; a clause that may read a query's CTEs but not the relations that
// query reads from needs them separated.
func NewScopeWithDefinitions(parent, definitions *Scope) *Scope {
	s := NewScope(parent)
	s.definitions = definitions
	// The engine's name rules are facts about the dialect, not about the relations a
	// scope holds, so a scope that borrows another's definitions answers names the same
	// way even when it has no parent to inherit from.
	if parent != nil {
		s.foldNames = parent.foldNames
		s.verifyQualifiedColumns = parent.verifyQualifiedColumns
		s.wholeRowReferences = parent.wholeRowReferences
	} else if definitions != nil {
		s.foldNames = definitions.foldNames
		s.verifyQualifiedColumns = definitions.verifyQualifiedColumns
		s.wholeRowReferences = definitions.wholeRowReferences
	}
	return s
}

// AddTable adds a table reference to the current scope. Registering the same
// address twice replaces the earlier reference, which keeps a repeated
// registration idempotent; two same-named relations from different databases or
// schemas have different keys and coexist.
func (s *Scope) AddTable(ref *TableRef) {
	key := ref.Key()
	for i, existing := range s.relations {
		if s.sameAddress(existing.Key(), key) {
			s.relations[i] = ref
			return
		}
	}
	s.relations = append(s.relations, ref)
}

// AddCTE adds a CTE definition to the current scope.
func (s *Scope) AddCTE(cte *CTEDefinition) {
	s.ctes[cte.Name] = cte
}

// AddOutputColumn adds an output column to the current scope.
func (s *Scope) AddOutputColumn(col OutputColumn) {
	s.outputColumns = append(s.outputColumns, col)
}

// FindRelation returns the relation a reference with this key addresses,
// searching parent scopes when the current one has none. An exactly matching key
// wins; otherwise a relation that accepts the reference (see TableRef.addresses)
// is returned.
func (s *Scope) FindRelation(key RelationKey) (*TableRef, bool) {
	for _, ref := range s.relations {
		if s.sameAddress(ref.Key(), key) {
			return ref, true
		}
	}
	for _, ref := range s.relations {
		if ref.addresses(key, s.foldNames) {
			return ref, true
		}
	}
	if s.parent != nil {
		return s.parent.FindRelation(key)
	}
	return nil, false
}

// FindTable returns the relation addressed by name alone, which is how a
// reference that names no qualifier addresses it.
func (s *Scope) FindTable(name string) (*TableRef, bool) {
	return s.FindRelation(RelationKey{Name: name})
}

// FindCTE looks up a CTE definition a FROM clause names: this scope's own
// definitions, the definitions this scope reads, and then their parent chain.
// A CTE is named from a FROM clause and nowhere else, which is why the query
// resolution path uses findCTEQualifier instead.
func (s *Scope) FindCTE(name string) (*CTEDefinition, bool) {
	// Check current scope
	if cte, ok := s.lookupCTE(name); ok {
		return cte, true
	}
	// A scope that reads another scope's definitions does not also read its
	// parent's: the definitions source already reaches everything that scope sees.
	if s.definitions != nil {
		return s.definitions.FindCTE(name)
	}
	// Check parent scope
	if s.parent != nil {
		return s.parent.FindCTE(name)
	}
	return nil, false
}

// findCTEQualifier resolves a CTE named by a column qualifier rather than by a
// FROM entry. Unlike FindCTE it does not cross into the definitions a scope only
// reads: a clause that reads a query's definitions can name the CTE in a nested
// FROM list but not as a qualifier, which is what PostgreSQL enforces there
// ("missing FROM-clause entry for table c", verified on 16.15). A qualifier
// reaches exactly the parent chain.
func (s *Scope) findCTEQualifier(name string) (*CTEDefinition, bool) {
	if cte, ok := s.lookupCTE(name); ok {
		return cte, true
	}
	if s.parent != nil {
		return s.parent.findCTEQualifier(name)
	}
	return nil, false
}

// lookupCTE finds this scope's own definition of name. The map is keyed by the name the query
// wrote, so a case-insensitive dialect scans it instead of looking up: a WITH clause holds a
// handful of definitions, and two of them differing only in case cannot be told apart by an
// engine that cannot tell them apart either.
func (s *Scope) lookupCTE(name string) (*CTEDefinition, bool) {
	if cte, ok := s.ctes[name]; ok {
		return cte, true
	}
	if !s.foldNames {
		return nil, false
	}
	// The scan is ordered rather than a map range: two definitions that differ only in case
	// cannot both exist under a collation that binds them the same way, but if one is written in
	// a scope whose engine is case-sensitive after all, the answer must not come out of Go's map
	// order.
	keys := make([]string, 0, len(s.ctes))
	for key := range s.ctes {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		if strings.EqualFold(key, name) {
			return s.ctes[key], true
		}
	}
	return nil, false
}

// Tables returns the scope's relations in registration order, without the parent
// scope's. Every relation is returned, so a wildcard expands against both db1.t
// and db2.t.
func (s *Scope) Tables() []*TableRef {
	return slices.Clone(s.relations)
}

// ResolveColumn resolves a column reference to its source table.
// It handles both qualified (table.column) and unqualified (column) references.
func (s *Scope) ResolveColumn(colRef ColumnRef) (*ColumnRef, error) {
	resolved, _, err := s.ResolveColumnRef(colRef)
	return resolved, err
}

// ResolveColumnRef is ResolveColumn plus the relation the reference resolved to,
// so a caller can tell a base table from a query-local one without looking the
// name up again and guessing. It reports the first of ResolveColumnRefs'
// resolutions, which is the only one for every reference except an unqualified
// name that several relations in scope own. A CTE that is in scope only as a
// definition is presented as the relation it describes. The relation is nil when
// this scope cannot identify it, which happens for a reference that was already
// resolved against a scope this one does not share.
func (s *Scope) ResolveColumnRef(colRef ColumnRef) (*ColumnRef, *TableRef, error) {
	resolved, err := s.ResolveColumnRefs(colRef)
	if err != nil {
		return nil, nil, err
	}
	return &resolved[0].Ref, resolved[0].Relation, nil
}

// ResolveColumnRefs resolves a column reference to every relation in scope that
// owns it, in the scope's name order. A qualified reference and one that was
// already resolved elsewhere have exactly one resolution; an unqualified name
// has one per owning relation, which is how a coalesced USING or NATURAL JOIN
// column reports both sides.
func (s *Scope) ResolveColumnRefs(colRef ColumnRef) ([]ResolvedColumn, error) {
	// A reference already resolved against the scope it came from is returned
	// unchanged: a later lookup happens in a sibling scope that deliberately
	// does not contain the table it resolved to. The relation is reported when
	// this scope still knows it, because a query-local relation's lineage has to
	// be traced even then.
	if colRef.Resolved {
		if ref, ok := s.FindRelation(RelationKey{Qualifier: colRef.Schema, Name: colRef.Table}); ok {
			return []ResolvedColumn{{Ref: colRef, Relation: ref}}, nil
		}
		return []ResolvedColumn{{Ref: colRef}}, nil
	}

	// If qualified, the qualifier has to agree with the relation it addresses;
	// the resolved name stays the real table name so the emitted edge names the
	// table, not the alias the query happened to use.
	if colRef.Table != "" {
		if ref, ok := s.FindRelation(RelationKey{Qualifier: colRef.Schema, Name: colRef.Table}); ok {
			// A described relation that does not own the column answers the same
			// way an unqualified name no relation owns does. Only a relation the
			// catalog describes is asked: see SetVerifyQualifiedColumns for why a
			// query-local relation is not, and ownsColumn for the relations that keep
			// the lenient reading.
			if s.verifyQualifiedColumns && !ref.IsCTE && !ref.IsSubquery &&
				colRef.Column != "" && colRef.Column != model.WildcardColumn &&
				!ownsColumn(ref, colRef.Column) {
				return nil, errors.Errorf("column not found: %s.%s", colRef.Table, colRef.Column)
			}
			tableName := ref.Table
			if ref.IsCTE || ref.IsSubquery {
				tableName = ref.addressName()
			}
			return []ResolvedColumn{{
				Ref: ColumnRef{
					Schema: ref.Schema,
					Table:  tableName,
					Column: colRef.Column,
				},
				Relation: ref,
			}}, nil
		}
		// A CTE that is not registered as a relation still describes its columns.
		if cte, ok := s.findCTEQualifier(colRef.Table); ok {
			return []ResolvedColumn{{
				Ref:      ColumnRef{Table: cte.Name, Column: colRef.Column},
				Relation: cteTableRef(cte),
			}}, nil
		}
		return nil, errors.Errorf("table not found: %s", colRef.Table)
	}

	return s.resolveUnqualified(colRef)
}

// ownsColumn reports whether a described relation owns a column, for the dialects
// that verify a qualified reference. A relation whose column list is unknown — no
// lookup at all, or a lookup that answers with no names because the catalog has not
// described it — cannot rule the column out, so it owns it as far as this question
// goes: an undescribed relation has to keep the lenient reading, or a partial
// catalog would turn an edge into a gap. Only a relation the catalog describes is
// asked at all (see SetVerifyQualifiedColumns), so a list computed by an analyzer is
// never the ground for a gap. The comparison is the one resolveInScope uses for the
// same question, case-insensitive.
func ownsColumn(ref *TableRef, column string) bool {
	names := ref.ColumnNames()
	if len(names) == 0 {
		return true
	}
	for _, name := range names {
		if strings.EqualFold(name, column) {
			return true
		}
	}
	return false
}

// resolution is what one scope can say about an unqualified column.
type resolution struct {
	// columns holds one entry per relation in scope that owns the name, in the
	// scope's name order. Several entries mean more than one relation exposes it.
	columns []ResolvedColumn
	// unknown holds the relations whose columns are not described, in the scope's
	// name order. A name no described relation owns can only come from one of
	// them, so one of them answers instead of the search reaching outward.
	unknown []*TableRef
}

// resolveUnqualified resolves a column that names no qualifier. The search walks
// outward from this scope, because an unqualified name belongs to the innermost
// scope that provides it: a correlated reference inside a subquery has to reach
// the enclosing query when the subquery's own relations do not own the name.
//
// Catalog metadata decides whether a scope provides the name. It is consulted
// only for base tables and trusted in both directions: a relation that owns the
// column becomes an answer, and a scope whose relations are all described and
// none of which owns the column is skipped in favour of the enclosing one.
//
// A relation whose columns are unknown cannot be ruled out, so it answers a name
// no described relation owns — and it is preferred over a relation the catalog
// confirms does *not* own the name, because only the undescribed one can still
// provide it. A scope with no undescribed relation and no owner is the one case
// that lets the search continue.
func (s *Scope) resolveUnqualified(colRef ColumnRef) ([]ResolvedColumn, error) {
	// fallback is the innermost scope holding exactly one relation. A name that
	// no relation owns still has to be attributed somewhere, and a single
	// candidate is not a guess. It is dropped once a scope offers several
	// candidates, so the rule keeps its "only when there is no choice" meaning.
	var (
		fallback       *TableRef
		hasAlternative bool
	)
	for cur := s; cur != nil; cur = cur.parent {
		candidates := cur.sortedRelations()
		if fallback == nil && !hasAlternative && len(candidates) == 1 {
			fallback = candidates[0]
		}
		if len(candidates) > 1 {
			hasAlternative = true
		}

		res := cur.resolveInScope(colRef)
		if len(res.columns) > 0 {
			return res.columns, nil
		}
		if s.wholeRowReferences {
			if ref := cur.wholeRowRelation(colRef.Column, s.foldNames); ref != nil {
				return []ResolvedColumn{{Ref: wholeRowColumnRef(ref), Relation: ref}}, nil
			}
		}
		if len(res.unknown) > 0 {
			return columnsOf(res.unknown[:1], colRef.Column), nil
		}
		// An empty scope still describes the CTEs declared in it, which are the
		// only relations an unqualified name can address there.
		if len(candidates) == 0 {
			if ctes := cur.sortedCTEs(); len(ctes) > 0 {
				cte := ctes[0]
				return []ResolvedColumn{{
					Ref:      ColumnRef{Table: cte.Name, Column: colRef.Column},
					Relation: cteTableRef(cte),
				}}, nil
			}
		}
	}
	if fallback != nil {
		return columnsOf([]*TableRef{fallback}, colRef.Column), nil
	}
	return nil, errors.Errorf("column not found: %s", colRef.Column)
}

// wholeRowRelation returns the relation this scope knows by name, which is what a
// bare reference to it addresses.
func (s *Scope) wholeRowRelation(name string, fold bool) *TableRef {
	for _, ref := range s.sortedRelations() {
		if namesMatch(ref.addressName(), name, fold) {
			return ref
		}
	}
	return nil
}

// wholeRowColumnRef is the reference a whole-row read contributes: a wildcard against
// the relation, which is how a row's every column is written. A query-local relation's
// address is the alias the statement invented rather than the object it reads from, the
// same rule a qualified reference follows.
func wholeRowColumnRef(ref *TableRef) ColumnRef {
	table := ref.Table
	if ref.IsCTE || ref.IsSubquery {
		table = ref.addressName()
	}
	return ColumnRef{Schema: ref.Schema, Table: table, Column: model.WildcardColumn}
}

// resolveInScope classifies an unqualified column against this scope's own
// relations. Every relation is inspected even when one of them cannot be
// described, so a relation the catalog confirms owns the name is preferred over
// a temporary relation that might also own it.
func (s *Scope) resolveInScope(colRef ColumnRef) resolution {
	var (
		owners  []*TableRef
		unknown []*TableRef
	)
	for _, ref := range s.sortedRelations() {
		names := ref.ColumnNames()
		if names == nil {
			unknown = append(unknown, ref)
			continue
		}
		for _, name := range names {
			if strings.EqualFold(name, colRef.Column) {
				owners = append(owners, ref)
				break
			}
		}
	}
	return resolution{columns: columnsOf(owners, colRef.Column), unknown: unknown}
}

// columnsOf describes the relations that own a column, the shape every
// resolution of a base table takes.
func columnsOf(refs []*TableRef, column string) []ResolvedColumn {
	if len(refs) == 0 {
		return nil
	}
	out := make([]ResolvedColumn, 0, len(refs))
	for _, ref := range refs {
		out = append(out, ResolvedColumn{
			Ref:      ColumnRef{Schema: ref.Schema, Table: ref.Table, Column: column},
			Relation: ref,
		})
	}
	return out
}

// sortedRelations orders the scope's relations by the name a reference uses and
// then by qualifier. The name order keeps the alphabetical rule this scope had
// when it was keyed by name; the qualifier is the tie-break that makes the
// choice deterministic now that two relations can share a name.
func (s *Scope) sortedRelations() []*TableRef {
	sorted := slices.Clone(s.relations)
	slices.SortStableFunc(sorted, func(a, b *TableRef) int {
		if cmp := strings.Compare(a.addressName(), b.addressName()); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.Schema, b.Schema)
	})
	return sorted
}

func (s *Scope) sortedCTEs() []*CTEDefinition {
	keys := make([]string, 0, len(s.ctes))
	for key := range s.ctes {
		keys = append(keys, key)
	}
	slices.Sort(keys)

	out := make([]*CTEDefinition, 0, len(keys))
	for _, key := range keys {
		out = append(out, s.ctes[key])
	}
	return out
}

// cteTableRef presents a CTE definition as the relation a reference resolved to,
// so a caller handles a CTE and a base table the same way.
func cteTableRef(cte *CTEDefinition) *TableRef {
	return &TableRef{
		Table:   cte.Name,
		Alias:   cte.Name,
		IsCTE:   true,
		Lineage: cte.Lineage,
	}
}

// GetOutputColumns returns the output columns of this scope.
func (s *Scope) GetOutputColumns() []OutputColumn {
	return s.outputColumns
}

// Parent returns the parent scope.
func (s *Scope) Parent() *Scope {
	return s.parent
}

// SetOutputColumns replaces every output column of this scope. A merge that
// produces the whole list uses it so a shorter list cannot silently leave a
// column behind.
func (s *Scope) SetOutputColumns(cols []OutputColumn) {
	s.outputColumns = cols
}
