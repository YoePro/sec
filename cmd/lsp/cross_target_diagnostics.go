package main

import (
	"context"
	"fmt"
	"hash/fnv"
	"maps"
	"sort"
	"strconv"
	"strings"
	"sync"

	lspserver "sec/internal/lsp/server"
	platformtarget "sec/internal/platform/target"
	"sec/internal/project"
)

// crossTargetResult holds, for one document text, the diagnostics of every
// target the document's module is built for.
type crossTargetResult struct {
	textHash  string
	active    string
	targets   []string
	perTarget map[string][]diagnostic
}

type crossTargetStore struct {
	mu         sync.Mutex
	results    map[string]crossTargetResult
	generation map[string]uint64
	work       map[string]*crossTargetWork
	stopped    bool
}

func newCrossTargetStore() *crossTargetStore {
	return &crossTargetStore{results: map[string]crossTargetResult{}, generation: map[string]uint64{}}
}

func documentTextHash(text string) string {
	hash := fnv.New64a()
	_, _ = hash.Write([]byte(text))
	return strconv.FormatUint(hash.Sum64(), 16)
}

// crossTargetResultFor returns the stored result when it still belongs to
// text.
func (s *server) crossTargetResultFor(uri string, text string) (crossTargetResult, bool) {
	if s == nil || s.crossTarget == nil {
		return crossTargetResult{}, false
	}
	s.crossTarget.mu.Lock()
	defer s.crossTarget.mu.Unlock()
	result, ok := s.crossTarget.results[uri]
	if !ok || result.textHash != documentTextHash(text) {
		return crossTargetResult{}, false
	}
	return result, true
}

// computeCrossTargetDiagnostics analyzes a document without its own `#target`
// for every declared project variant, or targets selected by platform files
// when no project variants apply. It reports false
// when the document is target-specific or its module has fewer than two
// targets, where the ordinary active-target diagnostics are complete.
func computeCrossTargetDiagnostics(uri string, text string, overlay sourceOverlay) (crossTargetResult, bool) {
	return computeCrossTargetDiagnosticsContext(context.Background(), uri, text, overlay)
}

// computeCrossTargetDiagnosticsContext stops obsolete comparisons between and
// within target analyses; partial per-target maps are never successful results.
// Rules: rules/tooling/lsp.md — Multi-target diagnostics, §6.7(2–3), Snapshots.
func computeCrossTargetDiagnosticsContext(ctx context.Context, uri string, text string, overlay sourceOverlay) (result crossTargetResult, ok bool) {
	if ctx.Err() != nil {
		return crossTargetResult{}, false
	}
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	path := pathFromURI(uri)
	active := parseProgramForLSP(uri, text)
	if active == nil || path == "" {
		return crossTargetResult{}, false
	}
	if _, directed := lspserver.ProgramTarget(active, lspPlanTarget(path, overlay)); directed {
		return crossTargetResult{}, false
	}
	if options := lspDiagnosticTargetOptions(path, overlay); len(options) >= 2 {
		result = crossTargetResult{textHash: documentTextHash(text), active: lspActiveTarget(active, path, overlay).String(), perTarget: map[string][]diagnostic{}}
		for _, option := range options {
			if ctx.Err() != nil {
				return crossTargetResult{}, false
			}
			name := option.diagnosticName()
			result.targets = append(result.targets, name)
			target := platformtarget.Target{OS: option.OS, Arch: option.Arch}
			variantOverlay := overlay
			variantOverlay.Targets = maps.Clone(overlay.Targets)
			if variantOverlay.Targets == nil {
				variantOverlay.Targets = map[string]lspTargetSelection{}
			}
			variantOverlay.Targets[normalizedSourcePath(project.RootOf(path))] = option.lspTargetSelection
			result.perTarget[name] = semanticDiagnosticsForTargetContext(ctx, uri, text, variantOverlay, target)
			if option.Active {
				result.active = name
			}
		}
		return result, true
	}
	targets, _ := moduleTargets(path, lspserver.ProgramModule(active), text, overlay, active)
	if len(targets) < 2 {
		return crossTargetResult{}, false
	}
	result = crossTargetResult{
		textHash:  documentTextHash(text),
		active:    lspActiveTarget(active, path, overlay).String(),
		perTarget: map[string][]diagnostic{},
	}
	for _, target := range targets {
		if ctx.Err() != nil {
			return crossTargetResult{}, false
		}
		result.targets = append(result.targets, target.String())
		result.perTarget[target.String()] = semanticDiagnosticsForTargetContext(ctx, uri, text, overlay, target)
	}
	return result, true
}

// semanticDiagnosticsForTarget projects the shared per-target Sema snapshot
// into diagnostics belonging to the active document.
// Rules: rules/tooling/lsp.md — "Multi-target diagnostics", "Document snapshots".
func semanticDiagnosticsForTarget(uri string, text string, overlay sourceOverlay, target platformtarget.Target) []diagnostic {
	return semanticDiagnosticsForTargetContext(context.Background(), uri, text, overlay, target)
}

// semanticDiagnosticsForTargetContext shares the cancellation-aware target query.
// Rules: rules/tooling/lsp.md — Multi-target diagnostics, §6.7(2–3).
func semanticDiagnosticsForTargetContext(ctx context.Context, uri string, text string, overlay sourceOverlay, target platformtarget.Target) []diagnostic {
	path := pathFromURI(uri)
	snapshot, err := analysisForTargetContext(ctx, uri, text, overlay, target)
	if err != nil {
		// The enclosing cross-target computation rejects failed work and
		// never publishes an empty successful target from missing facts.
		panic(err)
	}
	out := []diagnostic{}
	for _, err := range snapshot.Errors {
		if diagnosticBelongsToSource(err, path) {
			out = append(out, semaDiagnosticWithSources(err, 1, uri, text, overlay))
		}
	}
	for _, warning := range snapshot.Warnings {
		if diagnosticBelongsToSource(warning, path) {
			out = append(out, semaDiagnosticWithSources(warning, 2, uri, text, overlay))
		}
	}
	return out
}

// crossTargetKey keeps distinct owner proof outcomes separate when grouping
// target applicability, even if their primary text and source range agree.
// Rules: rules/tooling/lsp.md — Multi-target diagnostics;
// rules/compiler/compiler_analysis.md — §7(4–8), §58(3).
func crossTargetKey(item diagnostic) string {
	message := item.Message
	if index := strings.Index(message, "\n"); index >= 0 {
		message = message[:index]
	}
	proof := ""
	if item.Data != nil {
		proof = string(item.Data.ProofState)
	}
	return fmt.Sprintf("%s|%d:%d|%s|%s", item.Code, item.Range.Start.Line, item.Range.Start.Character, message, proof)
}

// mergeCrossTargetDiagnostics records applicability: a diagnostic on every
// target is kept unchanged; one on only some targets states them; and one
// absent on the active target is added with its targets named first.
//
// Rules:
//   - rules/tooling/lsp.md — "Multi-target diagnostics" (all targets / one target / ...)
func mergeCrossTargetDiagnostics(active []diagnostic, result crossTargetResult) []diagnostic {
	applies := map[string][]string{}
	examples := map[string]diagnostic{}
	order := []string{}
	for _, target := range result.targets {
		for _, item := range result.perTarget[target] {
			key := crossTargetKey(item)
			if _, seen := examples[key]; !seen {
				examples[key] = item
				order = append(order, key)
			}
			if len(applies[key]) == 0 || applies[key][len(applies[key])-1] != target {
				applies[key] = append(applies[key], target)
			}
		}
	}
	total := len(result.targets)
	scope := func(targets []string) string {
		return fmt.Sprintf("applies to %d of %d targets: %s", len(targets), total, strings.Join(targets, ", "))
	}
	merged := make([]diagnostic, 0, len(active))
	present := map[string]bool{}
	for _, item := range active {
		key := crossTargetKey(item)
		present[key] = true
		if targets, known := applies[key]; known && len(targets) < total {
			item.Message += "\n\n" + scope(targets)
		}
		merged = append(merged, item)
	}
	for _, key := range order {
		if present[key] {
			continue
		}
		targets := applies[key]
		if len(targets) == total {
			// On every target but not reported by the active analysis, for
			// example with another scalar plan; the active result stands.
			continue
		}
		item := examples[key]
		item.Message = "[" + strings.Join(targets, ", ") + "] " + item.Message + "\n\n" + scope(targets)
		merged = append(merged, item)
	}
	sort.SliceStable(merged, func(i, j int) bool {
		return comparePosition(merged[i].Range.Start, merged[j].Range.Start) < 0
	})
	return merged
}
