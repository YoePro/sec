package main

import (
	"fmt"
	"sec/internal/sema"
	"strings"
)

// callGraphHoverSuffix consumes canonical callable relations and effects for
// the one compiler-resolved declaration at the hover position.
// Rules: rules/analysis/call_graph.md — "One canonical graph, multiple analysis views";
// rules/tooling/lsp.md — "Hover"; rules/memory/allocation.md — §29.
func callGraphHoverSuffix(analyzer *sema.Analyzer, uri string, text string, pos position, depth sema.AnalysisDepth, checks lspAnalysisChecks) string {
	// Interactive hover presents no call-graph or effect section at all;
	// standard presents a short summary and deep every fact (owner decision
	// 2026-12-03, rules/tooling/lsp.md § 33(4a)).
	if analyzer == nil || depth == sema.AnalysisInteractive {
		return ""
	}
	token, ok := sourceTokenAtPosition(uri, text, pos)
	if !ok {
		return ""
	}
	definitions := uniqueDefinitionTokens(analyzer.DefinitionsAt(token.File, token.Line, token.Column))
	if len(definitions) != 1 {
		return ""
	}
	graph := analyzer.CallGraph()
	nodes := graph.NodesForDeclaration(definitions[0])
	if len(nodes) != 1 {
		return ""
	}
	node := nodes[0]
	if depth == sema.AnalysisStandard {
		return callGraphHoverSummary(analyzer, graph, node.ID, checks)
	}
	contractLines := executionContractLines(analyzer, node.ID)
	incoming := graph.Incoming(node.ID)
	outgoing := graph.Outgoing(node.ID)
	callerCount := distinctCallers(incoming)
	calleeCount := distinctCallees(outgoing)

	lines := []string{
		"**Call graph**",
		fmt.Sprintf("Incoming: `%d` call sites from `%d` callables", len(incoming), callerCount),
		fmt.Sprintf("Outgoing: `%d` call sites to `%d` callables", len(outgoing), calleeCount),
	}
	roots := graph.RootsReaching(node.ID)
	if len(roots) == 0 {
		lines = append(lines, "Reachability: no active root in the current analysis")
	} else {
		rootNames := make([]string, 0, len(roots))
		for _, root := range roots {
			rootNames = append(rootNames, string(root.Kind))
		}
		lines = append(lines, "Reachable from: `"+strings.Join(rootNames, "`, `")+"`")
	}
	if graph.IsSameStackRecursive(node.ID) {
		members := graph.SameStackSCC(node.ID)
		lines = append(lines, callGraphComponentHoverLine("Same-stack recursion", members))
	}
	if graph.IsInTaskSpawnCycle(node.ID) {
		lines = append(lines, callGraphComponentHoverLine("Task-spawn cycle", graph.TaskSpawnSCC(node.ID)))
	}
	if graph.IsInThreadStartCycle(node.ID) {
		lines = append(lines, callGraphComponentHoverLine("Thread-start cycle", graph.ThreadStartSCC(node.ID)))
	}
	if graph.IsInProcessLaunchCycle(node.ID) {
		lines = append(lines, callGraphComponentHoverLine("Process-launch cycle", graph.ProcessLaunchSCC(node.ID)))
	}
	spawnCounts := map[sema.CallExecutionRelation]int{}
	for _, site := range outgoing {
		switch site.Execution {
		case sema.CallExecutionSpawnTask, sema.CallExecutionSpawnThread, sema.CallExecutionSpawnProcess:
			spawnCounts[site.Execution]++
		}
	}
	if len(spawnCounts) > 0 {
		parts := make([]string, 0, len(spawnCounts))
		for _, execution := range []sema.CallExecutionRelation{
			sema.CallExecutionSpawnTask,
			sema.CallExecutionSpawnThread,
			sema.CallExecutionSpawnProcess,
		} {
			if count := spawnCounts[execution]; count > 0 {
				parts = append(parts, fmt.Sprintf("%s: `%d`", strings.ReplaceAll(string(execution), "-", " "), count))
			}
		}
		lines = append(lines, "Execution edges: "+strings.Join(parts, ", "))
	}
	arenaSummary := graph.ArenaSummary(node.ID)
	if len(arenaSummary.DirectEffects) > 0 {
		effects := make([]string, 0, len(arenaSummary.DirectEffects))
		for _, effect := range arenaSummary.DirectEffects {
			name := string(effect.Kind)
			if effect.Arena != "" {
				name += "(" + effect.Arena + ")"
			}
			effects = append(effects, name)
		}
		lines = append(lines, "Direct Arena effects: `"+strings.Join(effects, "`, `")+"`")
	}
	lines = append(lines, allocationHoverLines(analyzer, graph, node.ID)...)
	lines = append(lines, returnedReferenceHoverLines(analyzer, node.ID)...)
	lines = append(lines, trustProvenanceHoverLines(analyzer, graph, node.ID)...)
	lines = append(lines, panicHoverLines(graph, node.ID, checks)...)
	lines = append(lines, effectCauseHoverLines(graph, node.ID)...)
	lines = append(lines, tryAssignmentFlowHoverLines(analyzer, node.ID)...)
	lines = append(lines, blockingHoverLine(graph, node.ID))
	lines = append(lines, contractLines...)
	return "\n\n" + strings.Join(lines, "\n\n")
}

// returnedReferenceHoverLines presents the callable's returned-reference
// origin summary (the Places a returned reference or view may refer to),
// naming parameters by source name; an unknown summary says so.
// Rules: rules/memory/references.md — returned-reference summaries;
// rules/tooling/lsp.md — "Hover".
func returnedReferenceHoverLines(analyzer *sema.Analyzer, id sema.CallableID) []string {
	origins, unknown, ok := analyzer.ReturnReferenceOriginsOfCallable(id)
	if !ok {
		return nil
	}
	if len(origins) == 0 {
		return []string{"Returned reference: origin not established; callers treat it conservatively"}
	}
	line := "Returned reference: into `" + strings.Join(origins, "` or `") + "`; the result is valid only while that origin is"
	if unknown {
		line += " (other origins not established)"
	}
	return []string{line}
}

// effectCauseHoverLines presents each non-panic effect a callable can reach
// (memory, volatile, atomic fence, nondeterministic input) with its canonical
// cause chain: introduced here at a source position, or via the shortest call
// path to the callable that introduces it.
// Rules: rules/compiler/semantic_ir.md — § 109(1)–(3); rules/tooling/lsp.md — § 24.4(2).
func effectCauseHoverLines(graph *sema.CallGraph, id sema.CallableID) []string {
	lines := []string{}
	for _, cause := range graph.EffectCauses(id) {
		at := fmt.Sprintf("%d:%d", cause.Source.Line, cause.Source.Column)
		if len(cause.Path) <= 1 {
			lines = append(lines, fmt.Sprintf("Effect `%s`: here at %s", cause.Kind, at))
			continue
		}
		names := make([]string, 0, len(cause.Path))
		for _, step := range cause.Path {
			if node, ok := graph.Node(step); ok {
				names = append(names, node.Name)
			}
		}
		lines = append(lines, fmt.Sprintf("Effect `%s` via `%s` (introduced at %s:%s)", cause.Kind, strings.Join(names, "` -> `"), cause.Source.File, at))
	}
	return lines
}
