package main

import (
	"fmt"
	"path/filepath"
	"sec/internal/diagnostics"
	"sec/internal/sema"
	"strings"
)

// panicHoverLines presents the compiler-owned panic summary of a callable:
// whether a synchronous path can panic, its direct panic sources with their
// registered reasons, and the cause path to the introducing callable.
//
// Rules:
//   - rules/errors/panic.md — §§6–9,21,28(7): domains, @noPanic, reasons and provenance
//   - rules/tooling/lsp.md — "Hover": effect and panic paths; § 33(4b)
func panicHoverLines(graph *sema.CallGraph, id sema.CallableID, checks lspAnalysisChecks) []string {
	summary := checks.effectSummary(graph, id)
	children := graph.ChildPanicDescriptions(id)
	if !summary.MayPanic {
		return append([]string{checks.noPanicLine("May panic: `no` (no reachable synchronous panic source in the current analysis)")}, children...)
	}
	lines := []string{"May panic: `yes`"}
	if off := checks.offLine(); off != "" {
		lines = append(lines, off)
	}
	for _, effect := range summary.DirectEffects {
		if !sema.IsPanicEffectKind(effect.Kind) {
			continue
		}
		reasons := make([]string, 0, len(effect.PanicReasonIDs))
		for _, reason := range effect.PanicReasonIDs {
			if definition, ok := diagnostics.PanicReasonByID(reason); ok {
				reasons = append(reasons, definition.Name)
			}
		}
		line := fmt.Sprintf("Panic source: `%s` at %d:%d", effect.Kind, effect.Source.Line, effect.Source.Column)
		if len(reasons) > 0 {
			line += " (" + strings.Join(reasons, ", ") + ")"
		}
		lines = append(lines, line)
	}
	// Causes in the same callee reached through the same call path are
	// listed together, followed by that path once.
	type causeGroup struct {
		callee string
		path   []string
		causes []string
	}
	var groups []*causeGroup
	for _, cause := range summary.PanicCauses {
		if len(cause.Path) == 0 {
			if cause.Effect.HasMessage {
				lines = append(lines, fmt.Sprintf("Panic message: %q", cause.Effect.Message))
			}
			continue
		}
		node, _ := graph.Node(cause.Callable)
		text := fmt.Sprintf("`%s` at %s:%d:%d", cause.Effect.Kind, filepath.Base(cause.Source.File), cause.Source.Line, cause.Source.Column)
		for _, reason := range cause.Effect.PanicReasonIDs {
			if definition, ok := diagnostics.PanicReasonByID(reason); ok {
				text += " (`" + definition.Name + "`)"
			}
		}
		if cause.Effect.HasMessage {
			text += fmt.Sprintf("; message %q", cause.Effect.Message)
		}
		path := make([]string, 0, len(cause.Path))
		for _, site := range cause.Path {
			caller, _ := graph.Node(site.Caller)
			path = append(path, fmt.Sprintf("Called from `%s` at %s:%d:%d (%s, %s)", caller.Name, filepath.Base(site.Source.File), site.Source.Line, site.Source.Column, site.Dispatch, site.Execution))
		}
		var group *causeGroup
		for _, candidate := range groups {
			if candidate.callee == node.Name && strings.Join(candidate.path, "\n") == strings.Join(path, "\n") {
				group = candidate
			}
		}
		if group == nil {
			group = &causeGroup{callee: node.Name, path: path}
			groups = append(groups, group)
		}
		group.causes = append(group.causes, text)
	}
	for _, group := range groups {
		label := "Panic cause"
		if len(group.causes) > 1 {
			label = "Panic causes"
		}
		lines = append(lines, fmt.Sprintf("%s in `%s`: %s", label, group.callee, strings.Join(group.causes, "; ")))
		lines = append(lines, group.path...)
	}
	if len(summary.PanicPath) > 1 {
		path := make([]string, 0, len(summary.PanicPath))
		for _, step := range summary.PanicPath {
			if node, ok := graph.Node(step); ok {
				path = append(path, node.Name)
			}
		}
		lines = append(lines, "Panic path: `"+strings.Join(path, "` -> `")+"`")
	}
	return append(lines, children...)
}
