package doris

import (
	"strings"

	"github.com/pkg/errors"

	nodes "github.com/bytebase/omni/doris/ast"
	"github.com/bytebase/omni/doris/parser"
)

// == DORIS-FAMILY SHARED BODY ==

// source is one nesting level's SQL text together with the tokens needed to
// rebuild expression text with inter-token whitespace removed.
//
// omni exposes a few query bodies (derived tables, CTAS, expression subqueries)
// only as raw text, so analyzing one will push a new source onto the analyzer's
// stack instead of remapping offsets into the outer statement.
type source struct {
	text   string
	tokens []parser.Token
	// original, originalTokens and edits are set when a rewrite produced the text.
	// An expression is then named the way the statement wrote it, which is what the
	// engine does: it names a column after the text the query holds, so a rewritten
	// spelling would put a name in the registry that the engine never reports.
	original       string
	originalTokens []parser.Token
	edits          []textEdit
}

// gap is one thing a rewrite had to drop to make a statement parse. It is reported
// as a diagnostic beside the edges, so an approximated reading never passes for a
// complete one.
type gap struct {
	subject string
	detail  string
}

// textEdit is one replaced region of a rewritten source: the rewritten text
// [rewrittenStart, rewrittenEnd) stands for the original text [originalStart,
// originalEnd). Everything outside the regions is identical, so an offset outside
// them maps by the length difference accumulated before it.
type textEdit struct {
	rewrittenStart int
	rewrittenEnd   int
	originalStart  int
	originalEnd    int
}

// originalOffset maps an offset in a rewritten source back to the text it stands
// for. It reports false when the offset falls strictly inside a replaced region,
// where no boundary of the original answers to it; the caller then keeps the
// rewritten text.
func originalOffset(edits []textEdit, offset int) (int, bool) {
	shift := 0
	for _, e := range edits {
		if offset <= e.rewrittenStart {
			return offset - shift, true
		}
		if offset < e.rewrittenEnd {
			return 0, false
		}
		shift += (e.rewrittenEnd - e.rewrittenStart) - (e.originalEnd - e.originalStart)
	}
	return offset - shift, true
}

// newSource tokenizes text for expression reconstruction. Lex errors are
// ignored here because the parser has already validated the statement before
// any analysis runs.
func newSource(text string) source {
	tokens, _ := parser.Tokenize(text)
	return source{text: text, tokens: tokens}
}

// newRewrittenSource is newSource for text a rewrite produced, keeping the text it
// was written from so an expression is named as the statement wrote it.
func newRewrittenSource(text, original string, edits []textEdit) source {
	src := newSource(text)
	src.original = original
	if len(edits) > 0 {
		src.originalTokens, _ = parser.Tokenize(original)
		src.edits = edits
	}
	return src
}

// currentSource returns the source being analyzed, or nil when the stack is
// empty.
func (a *Analyzer) currentSource() *source {
	if len(a.sources) == 0 {
		return nil
	}
	return &a.sources[len(a.sources)-1]
}

// pushSource makes src the current source.
func (a *Analyzer) pushSource(src source) {
	a.sources = append(a.sources, src)
}

// popSource restores the previous source. The top-level source is never
// removed.
func (a *Analyzer) popSource() {
	if len(a.sources) <= 1 {
		return
	}
	a.sources = a.sources[:len(a.sources)-1]
}

// parseRawQuery parses a query body omni only exposes as text (derived tables,
// CTAS, expression subqueries). The returned node's Loc values are relative to
// raw, so the caller must have pushed a matching source.
func parseRawQuery(raw string) (nodes.Node, error) {
	file, err := parser.Parse(raw)
	if err != nil {
		return nil, errors.Wrap(err, "failed to parse raw query")
	}
	if file == nil || len(file.Stmts) != 1 {
		return nil, errors.New("expected exactly 1 statement in raw query")
	}
	return file.Stmts[0], nil
}

// recordGaps reports what a rewrite had to drop, so an approximated reading carries
// the reason it is not a complete one.
func (a *Analyzer) recordGaps(gaps []gap) {
	for _, g := range gaps {
		a.diagnostics.NotModelled(g.subject, g.detail)
	}
}

// recoverRewritten parses text a rewrite produced, reattaches whatever the rewrite
// could only express by cutting it out of the statement, and takes over the source
// the analysis reads. ok is false when the rewrite does not stand — the text does not
// parse, or a detail cannot be reattached — which leaves the statement's own failure
// as the answer.
func (a *Analyzer) recoverRewritten(text, original string, edits []textEdit) (*nodes.File, bool) {
	file, err := parser.Parse(text)
	if err != nil {
		return nil, false
	}
	if !adoptRewriteDetail(file, text) {
		return nil, false
	}
	a.sql = text
	a.sources = []source{newRewrittenSource(text, original, edits)}
	return file, true
}

// parseQueryBody parses a query body, recovering a shape the grammar refuses the way
// a statement is recovered. A view body reaches the analyzer here, so a rewrite that
// only ran for whole statements would leave every view over one of those shapes
// unanalysed.
func (a *Analyzer) parseQueryBody(raw string) (nodes.Node, source, error) {
	if text, original, edits, gaps, ok := rewriteQuery(raw); ok {
		if query, err := parseRawQuery(text); err == nil && adoptRewriteDetail(query, text) {
			a.recordGaps(gaps)
			return query, newRewrittenSource(text, original, edits), nil
		}
	}
	query, err := parseRawQuery(raw)
	if err != nil {
		return query, newSource(raw), err
	}
	// A body that is a region of a statement a rewrite has already run on parses as it
	// stands, because each detail the rewrite could not express is a comment there. That
	// detail is put back here, where the node it belongs to finally is in a tree.
	if src := a.currentSource(); src != nil && len(src.edits) > 0 {
		if !adoptRewriteDetail(query, raw) {
			return query, newSource(raw), errors.New("a rewritten query body did not take its detail back")
		}
	}
	return query, newSource(raw), nil
}

// exprText reconstructs an expression's source text with inter-token whitespace
// removed, matching the MySQL analyzer's normalization. Slicing by token keeps
// whitespace inside string literals intact. loc is interpreted against the current
// source, and against the text the statement wrote when that source is a rewritten
// one: the engine names a column after the text the query holds, so a rewritten
// spelling must not become a name of its own.
func (a *Analyzer) exprText(loc nodes.Loc) string {
	src := a.currentSource()
	if src == nil {
		return ""
	}
	text, tokens := src.text, src.tokens
	if len(src.edits) > 0 && loc.IsValid() {
		start, startOK := originalOffset(src.edits, loc.Start)
		end, endOK := originalOffset(src.edits, loc.End)
		if startOK && endOK && start <= end && end <= len(src.original) {
			text, tokens, loc = src.original, src.originalTokens, nodes.Loc{Start: start, End: end}
		}
	}
	if !loc.IsValid() || loc.Start >= loc.End || loc.End > len(text) {
		return ""
	}
	var b strings.Builder
	for i := range tokens {
		t := tokens[i]
		if t.Loc.Start >= loc.End {
			break
		}
		if t.Loc.Start >= loc.Start && t.Loc.End <= loc.End {
			_, _ = b.WriteString(text[t.Loc.Start:t.Loc.End])
		}
	}
	if b.Len() == 0 {
		return text[loc.Start:loc.End]
	}
	return b.String()
}

// exprTextOf returns the reconstructed source text for a node.
func (a *Analyzer) exprTextOf(n nodes.Node) string {
	return a.exprText(nodes.NodeLoc(n))
}
