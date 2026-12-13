package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	lspserver "sec/internal/lsp/server"
	platformtarget "sec/internal/platform/target"
	"sec/internal/sema"
)

// targetAnalysisSnapshot retains detached compiler facts, never a shared
// mutable Analyzer. Both target diagnostics and conformance lenses consume it.
type targetAnalysisSnapshot struct {
	Errors       []sema.Error
	Warnings     []sema.Error
	Conformances []sema.InterfaceConformanceFact
	key          string
}

type targetAnalysisFlight struct {
	done chan struct{}
	data []byte
	err  error
}

// targetSnapshotCache bounds completed snapshots to 32 entries / 8 MiB. The
// serialized private values are immutable; decoding gives each reader its own
// nested diagnostics and conformance slices. In-flight requests share one Sema
// computation without introducing another worker pool.
// Rules: rules/tooling/lsp.md — "Multi-target diagnostics", "Document snapshots",
// "Interface conformance code lens"; rules/compiler/compiler_analysis.md — §55.
type targetSnapshotCache struct {
	mu           sync.Mutex
	entries      map[string][]byte
	order        []string
	bytes        int
	flights      map[string]*targetAnalysisFlight
	computations uint64
}

var sharedTargetAnalyses targetSnapshotCache

// load coalesces one immutable key and never caches failed computations.
// Waiters are released even on panic; a subsequent request may retry.
// Rules: rules/tooling/lsp.md — "Responsiveness model", "Document snapshots".
func (c *targetSnapshotCache) load(key string, compute func() ([]byte, error)) ([]byte, error) {
	return c.loadContext(context.Background(), key, compute)
}

// loadContext cancels both a producer and independent waiters without retaining
// incomplete target facts. Live waiters may retry a cancelled producer's flight.
// Rules: rules/tooling/lsp.md — Snapshots, Responsiveness model, §6.7(2–3).
func (c *targetSnapshotCache) loadContext(ctx context.Context, key string, compute func() ([]byte, error)) (data []byte, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	if data, ok := c.entries[key]; ok {
		c.mu.Unlock()
		return data, nil
	}
	if flight := c.flights[key]; flight != nil {
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-flight.done:
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if errors.Is(flight.err, context.Canceled) || errors.Is(flight.err, context.DeadlineExceeded) {
			return c.loadContext(ctx, key, compute)
		}
		return flight.data, flight.err
	}
	if c.flights == nil {
		c.flights = map[string]*targetAnalysisFlight{}
	}
	flight := &targetAnalysisFlight{done: make(chan struct{})}
	c.flights[key] = flight
	c.computations++
	c.mu.Unlock()
	defer func() {
		if failed := recover(); failed != nil {
			data, err = nil, fmt.Errorf("target analysis failed: %v", failed)
		}
		if err == nil && ctx.Err() != nil {
			data, err = nil, ctx.Err()
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		if err == nil && len(data) <= 8<<20 {
			for len(c.order) >= 32 || c.bytes+len(data) > 8<<20 {
				oldest := c.order[0]
				c.bytes -= len(c.entries[oldest])
				delete(c.entries, oldest)
				c.order = c.order[1:]
			}
			if c.entries == nil {
				c.entries = map[string][]byte{}
			}
			c.entries[key] = data
			c.order = append(c.order, key)
			c.bytes += len(data)
		}
		flight.data, flight.err = data, err
		delete(c.flights, key)
		close(flight.done)
	}()
	return compute()
}

// analysisForTarget assembles the same target-selected source/import closure
// for both consumers. The fingerprint includes the complete prepared AST with
// token locations, import failures, manifest snapshot, explicit selection,
// effective target/depth, observable BuildInfo snapshot and server epoch.
// Source or configuration changes therefore cannot reuse earlier facts, even
// for direct calls outside the loop.
// Parsing remains outside the cache; only the expensive Sema run is shared.
// Rules: rules/tooling/lsp.md — "Target-aware analysis", "Multi-target diagnostics",
// "Interface conformance code lens"; rules/compiler/compiler_analysis.md — §55;
// rules/compiler/compiler_known_members.md — §113B(4).
func analysisForTarget(uri, text string, overlay sourceOverlay, target platformtarget.Target) (targetAnalysisSnapshot, error) {
	return analysisForTargetContext(overlay.analysisContext(), uri, text, overlay, target)
}

// analysisForTargetContext carries work cancellation into the canonical Sema
// analysis and target snapshot cache; abandoned facts are never serialized.
// Rules: rules/tooling/lsp.md — Multi-target diagnostics, §6.7(2–3), Snapshots.
func analysisForTargetContext(ctx context.Context, uri, text string, overlay sourceOverlay, target platformtarget.Target) (targetAnalysisSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return targetAnalysisSnapshot{}, err
	}
	path := pathFromURI(uri)
	program := parseProgramForLSP(uri, text)
	if program == nil {
		return targetAnalysisSnapshot{}, fmt.Errorf("cannot parse target source")
	}
	// The active plan shares the exact document analysis used by hover and
	// completion. Other plans still require the detached target service below.
	analysisCache.Lock()
	shared := analysisCache.enabled
	analysisCache.Unlock()
	if shared && target == lspActiveTarget(program, path, overlay) {
		return sharedDocumentTargetAnalysis(ctx, uri, text, program, overlay, target)
	}
	lspserver.AssembleModuleForTarget(program, path, overlay.Sources, target)
	resolveCoreSources(program, path, overlay)
	imports := resolveSourceImportsForTarget(program, map[string]bool{}, path, target, overlay)
	analyzer := newLSPAnalyzerWithOverlay(uri, program, overlay)
	var planKey any
	if definition, found := platformtarget.Find(target); found {
		plan, err := definition.ScalarPlan()
		if selected, ok := selectedLSPPlan(path, overlay); ok && selected.TargetOS == target.OS && selected.TargetArch == target.Arch {
			plan, err = selected, nil
		}
		if err == nil {
			planKey = plan
			analyzer = sema.NewAnalyzerWithScalarPlanAndDepth(plan, sema.AnalysisInteractive)
			analyzer.SetSourceSelection(lspSourceSelection(analyzer, path, overlay))
			applyLSPCBindingPlan(analyzer, program, path)
			applyLSPBuildInfo(analyzer, path, overlay)
		}
	}
	analysisCache.Lock()
	epoch := analysisCache.epoch
	analysisCache.Unlock()
	_, manifest, _ := lspProjectManifest(path, overlay)
	key, err := targetAnalysisIdentity(analyzer, []any{uri, text, target, planKey, analyzer.AnalysisDepth(),
		manifest, overlay.Targets, epoch, program, imports})
	if err != nil {
		return targetAnalysisSnapshot{}, err
	}
	data, err := sharedTargetAnalyses.loadContext(ctx, key, func() ([]byte, error) {
		semanticErrors, err := analyzer.AnalyzeContext(ctx, program)
		if err != nil {
			return nil, err
		}
		errors := append(imports, semanticErrors...)
		return json.Marshal(targetAnalysisSnapshot{Errors: errors, Warnings: analyzer.Warnings(), Conformances: analyzer.InterfaceConformances()})
	})
	if err != nil {
		return targetAnalysisSnapshot{}, err
	}
	var snapshot targetAnalysisSnapshot
	err = json.Unmarshal(data, &snapshot)
	snapshot.key = key
	return snapshot, err
}
