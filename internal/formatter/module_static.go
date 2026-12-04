package formatter

import (
	"strings"

	"sec/internal/cst"
	"sec/internal/lexer"
)

// formatModuleStatic removes only the real static modifier of a parser-confirmed
// top-level let declaration. Scope comes from the CST syntax hierarchy (a
// LetStatement or LetGroupStatement node directly under the Program node)
// rather than indentation; comments, literals and required impl/local
// modifiers are never candidates. Any parse error retains the source's
// modifiers for safe recovery formatting.
// Rules: rules/declarations/static.md — §§3,25;
// rules/tooling/formatter.md — §§5,6,25,29 (CST structure, trivia and malformed-source preservation).
func formatModuleStatic(text string) string {
	if !strings.Contains(text, "static") {
		return text
	}
	return runFormatPass(text, func(text string, parsed cst.ParsedDocument) []formatterReplacement {
		return moduleStaticEdits(text, parsed)
	})
}

// moduleStaticEdits computes the edits of formatModuleStatic against one shared snapshot.
func moduleStaticEdits(text string, parsed cst.ParsedDocument) []formatterReplacement {
	document := parsed.Document
	if parsed.Parse.HasErrors || parsed.Program == nil {
		return nil
	}
	removals := []formatterReplacement{}
	for _, node := range document.Syntax {
		if node.Parent < 0 || document.Syntax[node.Parent].Kind != "Program" || (node.Kind != "LetStatement" && node.Kind != "LetGroupStatement") || node.First < 0 {
			continue
		}
		for index := node.First; index <= node.Last; index++ {
			element := document.Elements[index]
			if element.Kind != cst.Token {
				continue
			}
			if element.Token.Type == lexer.LET {
				break
			}
			if element.Token.Type != lexer.STATIC {
				continue
			}
			end := element.Span.End
			for end < len(text) && (text[end] == ' ' || text[end] == '\t') {
				end++
			}
			removals = append(removals, formatterReplacement{start: element.Span.Start, end: end})
			break
		}
	}
	return removals
}
