package main

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"sec/internal/lexer"
	"sec/internal/sema"
)

var (
	whenOpenCall      = regexp.MustCompile(`@when\(([^\r\n]*)$`)
	whenConfigMember  = regexp.MustCompile(`config\.([A-Za-z_][A-Za-z0-9_]*)?$`)
	whenIdentifierEnd = regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_]*)?$`)
)

// excludedSourceHover explains why the statement under the cursor is not part
// of the current compilation plan: the selection it requires and the plan
// facts it was compared with. Excluded source has no other semantics, so
// this answers before every analysis-backed hover.
//
// Rules:
//   - rules/foundations/attributes.md — §§ 31(1) "is visible to LSP as excluded", 81
//   - rules/tooling/lsp.md — "Hover"
func excludedSourceHover(text string, analyzer *sema.Analyzer, token lexer.Token) (hoverResult, bool) {
	exclusion, ok := analyzer.SourceExclusionAt(token.File, token.ByteStart)
	if !ok {
		return hoverResult{}, false
	}
	lines := []string{"**Excluded from current plan**"}
	if len(exclusion.Requires) > 0 {
		lines = append(lines, "Requires:\n\n"+bulletLines(exclusion.Requires))
	}
	if len(exclusion.Current) > 0 {
		lines = append(lines, "Current:\n\n"+bulletLines(exclusion.Current))
	} else {
		lines = append(lines, "Current: the plan defines no target selector")
	}
	lines = append(lines, "The source is parsed and formatted but takes no part in name resolution, semantic analysis, Semantic IR or lowering for this plan.")
	return hoverResult{Contents: markupContent{Kind: "markdown", Value: strings.Join(lines, "\n\n")}, Range: tokenRange(text, token)}, true
}

func bulletLines(values []string) string {
	lines := make([]string, len(values))
	for index, value := range values {
		lines[index] = "- `" + value + "`"
	}
	return strings.Join(lines, "\n")
}

// whenConfigCompletionItems completes the typed compile-time parameters of
// the governing manifest inside an `@when(...)` condition: `config.<name>`
// for an identifier being typed, and the parameter name after `config.`.
// Boolean parameters sort first because a bare condition must be bool;
// other kinds are offered for == and != comparisons.
//
// Rules:
//   - rules/foundations/attributes.md — §§ 27, 28, 82(3) "compile-time boolean parameters"
//   - rules/tooling/lsp.md — "Completion"
func whenConfigCompletionItems(uri, text string, offset int, overlay sourceOverlay) ([]completionItem, bool) {
	if offset < 0 || offset > len(text) {
		return nil, false
	}
	lineStart := strings.LastIndexAny(text[:offset], "\r\n") + 1
	match := whenOpenCall.FindStringSubmatch(text[lineStart:offset])
	if match == nil || strings.Count(match[1], "(") < strings.Count(match[1], ")") || strings.Count(match[1], "\"")%2 == 1 {
		return nil, false
	}
	parameters := lspManifestParameters(pathFromURI(uri), overlay)
	names := make([]string, 0, len(parameters))
	for name := range parameters {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		left, right := parameters[names[i]].Kind == "bool", parameters[names[j]].Kind == "bool"
		if left != right {
			return left
		}
		return names[i] < names[j]
	})
	condition := match[1]
	items := []completionItem{}
	if member := whenConfigMember.FindStringSubmatch(condition); member != nil {
		for _, name := range names {
			if completionLabelMatches(name, member[1]) {
				items = append(items, whenParameterItem(name, name, parameters[name]))
			}
		}
		return items, true
	}
	prefix := whenIdentifierEnd.FindStringSubmatch(condition)[1]
	for _, name := range names {
		label := "config." + name
		if completionLabelMatches(label, prefix) {
			items = append(items, whenParameterItem(label, name, parameters[name]))
		}
	}
	return items, true
}

func whenParameterItem(label, name string, parameter sema.CompileTimeParameter) completionItem {
	value := parameter.Text
	switch parameter.Kind {
	case "bool":
		value = fmt.Sprint(parameter.Bool)
	case "string":
		value = strconv.Quote(parameter.Text)
	}
	return completionItem{
		Label:         label,
		Kind:          completionKindValue,
		Detail:        "compile-time parameter config." + name + ": " + parameter.Kind,
		Documentation: "Current value for this plan: " + value,
	}
}

// compileTimeParameterHover shows the typed value the current plan gives a
// `config.<name>` read by an `@when` condition, or that the plan's manifest
// does not declare it, from the analysis's own source-selection facts.
//
// Rules:
//   - rules/foundations/attributes.md — §§ 27, 28, 81
//   - rules/projects/projects.md — §§ 24, 25
//   - rules/tooling/lsp.md — "Hover"
func compileTimeParameterHover(text string, analyzer *sema.Analyzer, token lexer.Token) (hoverResult, bool) {
	use, ok := analyzer.CompileTimeParameterAt(token.File, token.ByteStart)
	if !ok {
		return hoverResult{}, false
	}
	lines := []string{"**config." + use.Name + "**"}
	if !use.Declared {
		lines[0] += " — not declared"
		lines = append(lines, "The project manifest declares no compile-time parameter `"+use.Name+"` for this plan; add it under `[parameters]`.")
	} else {
		value := use.Parameter.Text
		switch use.Parameter.Kind {
		case "bool":
			value = fmt.Sprint(use.Parameter.Bool)
		case "string":
			value = strconv.Quote(use.Parameter.Text)
		}
		lines[0] += ": " + use.Parameter.Kind
		lines = append(lines, "Current value for this plan: `"+value+"`")
	}
	lines = append(lines, "Compile-time project parameter: `[parameters]` with Variant and Target overrides selects source through `@when`.")
	return hoverResult{Contents: markupContent{Kind: "markdown", Value: strings.Join(lines, "\n\n")}, Range: tokenRange(text, use.Token)}, true
}
