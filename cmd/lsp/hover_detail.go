package main

import (
	"fmt"
	"sort"
	"strings"

	"sec/internal/diagnostics"
	"sec/internal/sema"
)

// declaredOverloads narrows the overload set shown for a function name to the
// one overload the compiler resolved at the hover position (its declaration
// or the overload a call selected); an unresolved or ambiguous position keeps
// the whole set.
// Rules: rules/tooling/lsp.md — § 12(1), (7).
func declaredOverloads(analyzer *sema.Analyzer, uri, text string, pos position, functions []sema.Function) []sema.Function {
	token, ok := sourceTokenAtPosition(uri, text, pos)
	if !ok || len(functions) < 2 {
		return functions
	}
	definitions := uniqueDefinitionTokens(analyzer.DefinitionsAt(token.File, token.Line, token.Column))
	if len(definitions) != 1 {
		return functions
	}
	definition := definitions[0]
	var selected []sema.Function
	for _, function := range functions {
		if function.Token.File == definition.File && function.Token.Line == definition.Line && function.Token.Column == definition.Column {
			selected = append(selected, function)
		}
	}
	if len(selected) == 1 {
		return selected
	}
	return functions
}

// callGraphHoverSummary is the standard-depth call-graph section: call
// counts, reachability and recursion, and one line per effect family with
// counts and categories instead of every site (owner decision 2026-12-03,
// rules/tooling/lsp.md § 33(4a)). Unknown facts stay marked unknown.
// Rules: rules/tooling/lsp.md — § 12(4)–(6), § 33(4a); rules/memory/allocation.md — § 29.
func callGraphHoverSummary(analyzer *sema.Analyzer, graph *sema.CallGraph, id sema.CallableID, checks lspAnalysisChecks) string {
	incoming, outgoing := graph.Incoming(id), graph.Outgoing(id)
	lines := []string{
		"**Call graph**",
		fmt.Sprintf("Calls: `%d` incoming from `%d` callables, `%d` outgoing to `%d` callables", len(incoming), distinctCallers(incoming), len(outgoing), distinctCallees(outgoing)),
	}
	if roots := graph.RootsReaching(id); len(roots) == 0 {
		lines = append(lines, "Reachability: no active root in the current analysis")
	} else {
		names := make([]string, 0, len(roots))
		for _, root := range roots {
			names = append(names, string(root.Kind))
		}
		lines = append(lines, "Reachable from: `"+strings.Join(names, "`, `")+"`")
	}
	if graph.IsSameStackRecursive(id) {
		lines = append(lines, callGraphComponentHoverLine("Same-stack recursion", graph.SameStackSCC(id)))
	}
	fact := analyzer.AllocationFact(id)
	allocation := "Allocation: `" + string(fact.Knowledge) + "`"
	if fact.HasUnknown && len(fact.UnknownEvidence) > 0 {
		reasons := make([]string, 0, len(fact.UnknownEvidence))
		for _, evidence := range fact.UnknownEvidence {
			reasons = append(reasons, evidence.Reason)
		}
		allocation += "; unresolved: " + strings.Join(countedLines(reasons), "; ")
	}
	lines = append(lines, allocation)
	summary := checks.effectSummary(graph, id)
	if !summary.MayPanic {
		lines = append(lines, checks.noPanicLine("May panic: `no`"))
	} else {
		sites, reasons := 0, map[string]bool{}
		for _, effect := range summary.DirectEffects {
			if !sema.IsPanicEffectKind(effect.Kind) {
				continue
			}
			sites++
			for _, reason := range effect.PanicReasonIDs {
				if definition, ok := diagnostics.PanicReasonByID(reason); ok {
					reasons[definition.Name] = true
				}
			}
		}
		callees := []string{}
		seen := map[string]bool{}
		for _, cause := range summary.PanicCauses {
			if len(cause.Path) == 0 {
				continue
			}
			if node, ok := graph.Node(cause.Callable); ok && !seen[node.Name] {
				seen[node.Name] = true
				callees = append(callees, node.Name)
			}
			for _, reason := range cause.Effect.PanicReasonIDs {
				if definition, ok := diagnostics.PanicReasonByID(reason); ok {
					reasons[definition.Name] = true
				}
			}
		}
		line := "May panic: `yes`"
		if sites > 0 {
			line += fmt.Sprintf(" — `%d` sites here", sites)
		}
		if len(callees) > 0 {
			line += " — via `" + strings.Join(callees, "`, `") + "`"
		}
		if len(reasons) > 0 {
			names := make([]string, 0, len(reasons))
			for name := range reasons {
				names = append(names, name)
			}
			sort.Strings(names)
			line += " (" + strings.Join(names, ", ") + ")"
		}
		lines = append(lines, line)
		if off := checks.offLine(); off != "" {
			lines = append(lines, off)
		}
	}
	if causes := graph.EffectCauses(id); len(causes) > 0 {
		kinds := []string{}
		seen := map[string]bool{}
		for _, cause := range causes {
			if kind := string(cause.Kind); !seen[kind] {
				seen[kind] = true
				kinds = append(kinds, kind)
			}
		}
		lines = append(lines, "Effects: `"+strings.Join(kinds, "`, `")+"`")
	}
	lines = append(lines, blockingHoverLine(graph, id))
	return "\n\n" + strings.Join(lines, "\n\n")
}

// countedLines keeps the first occurrence order of repeated lines and states
// how often each occurs instead of repeating it.
// Rules: rules/tooling/lsp.md — § 12(1).
func countedLines(lines []string) []string {
	counts := map[string]int{}
	order := []string{}
	for _, line := range lines {
		if counts[line] == 0 {
			order = append(order, line)
		}
		counts[line]++
	}
	out := make([]string, 0, len(order))
	for _, line := range order {
		if counts[line] > 1 {
			line = fmt.Sprintf("%s (×%d)", line, counts[line])
		}
		out = append(out, line)
	}
	return out
}
