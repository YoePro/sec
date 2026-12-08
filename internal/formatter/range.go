package formatter

import (
	"reflect"
	"strings"

	"sec/internal/ast"
	"sec/internal/cst"
	"sec/internal/lexer"
)

// RangeEdit formats selected complete syntax units in full document context,
// then returns a minimal edit confined to those units. The normal formatter
// alone decides layout. Complete top-level units retain nested indentation,
// declaration alignment, comments and import-group ordering. Unselected bytes
// are untouched, including their line endings and blank lines. Malformed or
// incomplete syntax receives no speculative edit. Byte offsets must be scalar
// and CRLF boundaries. An empty range selects the unit containing the cursor.
//
// Self-contained top-level units are formatted standalone, together with the
// neighbouring units they share an alignment group with, so the cost follows
// the selection rather than the document; every other selection uses the
// whole-document path, which is also the oracle the standalone path must
// match.
// Rules: rules/tooling/formatter.md §§5,9,12,13,25,28,29;
// rules/tooling/lsp.md Appendix A.8.
func RangeEdit(source Source, options Options, start, end int) (Edit, bool) {
	if edit, changed, ok := rangeEditIncremental(source, options, start, end); ok {
		return edit, changed
	}
	return rangeEditWholeDocument(source, options, start, end)
}

// rangeEditWholeDocument formats the whole document and returns the minimal
// edit confined to the selected units.
// Rules: rules/tooling/formatter.md §§5,9,12,13,25,28,29;
// rules/tooling/lsp.md Appendix A.8.
func rangeEditWholeDocument(source Source, options Options, start, end int) (Edit, bool) {
	text := source.Text
	if start < 0 || end < start || end > len(text) || !editBoundary(text, start) || !editBoundary(text, end) {
		return Edit{}, false
	}
	before, regions := formattingRegions(text)
	if before == nil {
		return Edit{}, false
	}
	formatted := Format(source, options)
	if formatted.Malformed {
		return Edit{}, false
	}
	if start == 0 && end == len(text) {
		return MinimalEdit(text, formatted.Text)
	}
	after, newRegions := formattingRegions(formatted.Text)
	if after == nil || len(regions) != len(newRegions) {
		return Edit{}, false
	}
	for i, stmt := range before.Statements {
		if reflect.TypeOf(stmt) != reflect.TypeOf(after.Statements[i]) {
			return Edit{}, false
		}
	}
	first, last := selectedUnits(before, regions, start, end)
	if first < 0 {
		return Edit{}, false
	}
	oldStart, oldEnd := regions[first].Start, regions[last].End
	newStart, newEnd := newRegions[first].Start, newRegions[last].End
	edit, changed := MinimalEdit(text[oldStart:oldEnd], formatted.Text[newStart:newEnd])
	edit.Start += oldStart
	edit.End += oldStart
	return edit, changed
}

// selectedUnits returns the first and last top-level unit the selection
// touches, or -1. An empty selection selects the unit containing it. Imports
// are one canonical sortable region, never individual destinations.
// Rules: rules/tooling/formatter.md §§12,13,25.
func selectedUnits(program *ast.Program, regions []cst.Span, start, end int) (int, int) {
	first, last := -1, -1
	for i, region := range regions {
		intersects := region.Start < end && region.End > start
		if start == end {
			intersects = region.Start <= start && start < region.End
		}
		if intersects {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return -1, -1
	}
	if _, ok := program.Statements[first].(*ast.ImportStatement); ok {
		for first > 0 {
			if _, ok := program.Statements[first-1].(*ast.ImportStatement); !ok {
				break
			}
			first--
		}
	}
	if _, ok := program.Statements[last].(*ast.ImportStatement); ok {
		for last+1 < len(regions) {
			if _, ok := program.Statements[last+1].(*ast.ImportStatement); !ok {
				break
			}
			last++
		}
	}
	return first, last
}

// rangeEditIncremental formats only the selected top-level units. The
// standalone document is the selected units widened to their cluster: the
// neighbouring units with no blank line between them, because alignment
// groups never cross a blank line (formatter.md § 9(8)). It declines (ok is
// false) for Language Corrections, which may depend on declarations elsewhere,
// for whole-document selections, module headers and imports, and whenever
// the standalone result does not reparse into the same units.
// Rules: rules/tooling/formatter.md §§5,9,12,13,25,28,29;
// rules/tooling/lsp.md Appendix A.8.
func rangeEditIncremental(source Source, options Options, start, end int) (Edit, bool, bool) {
	text := source.Text
	if options.Fix || start < 0 || end < start || end > len(text) || (start == 0 && end == len(text)) ||
		!editBoundary(text, start) || !editBoundary(text, end) {
		return Edit{}, false, false
	}
	program, regions := formattingRegions(text)
	if program == nil {
		return Edit{}, false, false
	}
	first, last := selectedUnits(program, regions, start, end)
	if first < 0 {
		return Edit{}, false, false
	}
	adjacent := func(upper, lower int) bool {
		if regions[upper].End >= regions[lower].Start {
			return true // units sharing a line
		}
		// Regions end after their newline: any newline between them is a blank line.
		return !strings.Contains(text[regions[upper].End:regions[lower].Start], "\n")
	}
	clusterFirst, clusterLast := first, last
	for clusterFirst > 0 && adjacent(clusterFirst-1, clusterFirst) {
		clusterFirst--
	}
	for clusterLast+1 < len(regions) && adjacent(clusterLast, clusterLast+1) {
		clusterLast++
	}
	for _, statement := range program.Statements[clusterFirst : clusterLast+1] {
		switch statement.(type) {
		case *ast.ModuleStatement, *ast.ImportStatement:
			return Edit{}, false, false
		}
	}
	clusterStart, clusterEnd := regions[clusterFirst].Start, regions[clusterLast].End
	standalone := text[clusterStart:clusterEnd]
	formatted := Format(Source{Text: standalone}, options)
	if formatted.Malformed {
		return Edit{}, false, false
	}
	after, newRegions := formattingRegions(formatted.Text)
	if after == nil || len(newRegions) != clusterLast-clusterFirst+1 {
		return Edit{}, false, false
	}
	for i, statement := range after.Statements {
		if reflect.TypeOf(statement) != reflect.TypeOf(program.Statements[clusterFirst+i]) {
			return Edit{}, false, false
		}
	}
	oldStart, oldEnd := regions[first].Start, regions[last].End
	newStart, newEnd := newRegions[first-clusterFirst].Start, newRegions[last-clusterFirst].End
	edit, changed := MinimalEdit(text[oldStart:oldEnd], formatted.Text[newStart:newEnd])
	edit.Start += oldStart
	edit.End += oldStart
	return edit, changed, true
}

// OnTypeEdit accepts a real closing block delimiter or a whitespace newline
// immediately before the post-typing cursor. Comment/literal contents never
// act as triggers. The selected unit uses the same canonical range formatter.
// Rules: rules/tooling/formatter.md §§5,12,25,28,29;
// rules/tooling/lsp.md Appendix A.8.
func OnTypeEdit(source Source, options Options, cursor int, trigger string) (Edit, bool) {
	text := source.Text
	if cursor <= 0 || cursor > len(text) || (trigger != "}" && trigger != "\n") || text[cursor-1:cursor] != trigger {
		return Edit{}, false
	}
	for _, element := range cst.Build(text, "").Elements {
		valid := trigger == "}" && element.Kind == cst.Token && element.Token.Type == lexer.RBRACE && element.Span.End == cursor
		valid = valid || (trigger == "\n" && element.Kind == cst.Whitespace && element.Span.Start < cursor && element.Span.End >= cursor)
		if !valid {
			continue
		}
		at := cursor - 1
		if text[at] == '\n' && at > 0 && text[at-1] == '\r' {
			at--
		}
		return RangeEdit(source, options, at, at)
	}
	return Edit{}, false
}

// formattingRegions admits only complete parser/CST snapshots for local edits.
// Rules: rules/tooling/formatter.md §§5,25; rules/tooling/lsp.md Appendix A.8.
func formattingRegions(text string) (*ast.Program, []cst.Span) {
	// cst.Parse projects the parser's syntax ranges; any failed projection
	// or parse error marks the snapshot Malformed.
	parsed := documentSnapshot(text)
	document, program := parsed.Document, parsed.Program
	if parsed.Malformed {
		return nil, nil
	}
	regions := document.FormattingRegions(program)
	if len(regions) != len(program.Statements) {
		return nil, nil
	}
	return program, regions
}
