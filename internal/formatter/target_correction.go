package formatter

import (
	"sec/internal/ast"
	"sec/internal/cst"
	"sec/internal/diagnostics"
)

// fixFormerFileTarget corrects an isolated former file-level @target before
// module. A canonical #target and an attribute on a declaration keep their scope.
// Rules: rules/tooling/formatter.md — §27(38);
// rules/corrections/applied/MD-163-target-selection-scope-correction-20270101-20270101.md — §5.
func fixFormerFileTarget(text string) string {
	return runFormatPass(text, formerFileTargetEdits)
}

// formerFileTargetEdits changes only the marker of a parser-proven old file
// selector, whose rejection is the source's only problem. Both forms have one
// selector grammar, so the list stays as written.
// Rules: rules/tooling/formatter.md — §§26(13–14),27(38);
// rules/corrections/applied/MD-163-target-selection-scope-correction-20270101-20270101.md — §5(1–4).
func formerFileTargetEdits(text string, parsed cst.ParsedDocument) []formatterReplacement {
	program := parsed.Program
	if program == nil || len(parsed.Parse.Diagnostics) != 1 ||
		parsed.Parse.Diagnostics[0].ID != diagnostics.ParserFormerFileTarget || len(program.Statements) < 2 {
		return nil
	}
	directive, ok := program.Statements[0].(*ast.TargetDirective)
	if !ok || !directive.Former || directive.Attribute == nil || len(program.FileTargetDirectives()) != 1 {
		return nil
	}
	module, ok := program.Statements[1].(*ast.ModuleStatement)
	if !ok {
		return nil
	}
	start := directive.Token.ByteStart
	if start < 0 || start >= len(text) || text[start] != '@' {
		return nil
	}
	// An intervening attribute is not an isolated old selector, even if the
	// existing parser attached that attribute to the module without an error.
	end := directive.Attribute.ArgumentsClose.ByteEnd
	for _, element := range parsed.Document.Elements {
		if element.Span.Start < end || element.Span.Start >= module.Token.ByteStart {
			continue
		}
		if element.Kind != cst.Whitespace && element.Kind != cst.Comment {
			return nil
		}
	}
	return []formatterReplacement{{start: start, end: start + 1, text: "#"}}
}
