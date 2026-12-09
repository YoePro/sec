package main

import (
	"context"
	"path/filepath"
	"sec/internal/sema"
	"sort"

	"sec/internal/ast"
	"sec/internal/lexer"
	lspserver "sec/internal/lsp/server"
	"sec/internal/parser"
)

// analyzeDiagnosticBatch runs Sema once for each represented directory/module
// and compiler plan, routing diagnostics back to their source documents. Parser diagnostics and
// recovery suppression remain local to the document that produced them.
// Rules: rules/tooling/lsp.md — "Responsiveness model", "Recovery nodes";
// rules/projects/modules.md — "Source directory and module membership";
// rules/platform/platform_model.md — source selection by target.
func analyzeDiagnosticBatch(snapshots []lspserver.Snapshot, overlay sourceOverlay) map[string][]diagnostic {
	return analyzeDiagnosticBatchWithPolicy(snapshots, overlay, pitfallDiagnosticSettings{})
}

// analyzeDiagnosticBatchWithPolicy applies one immutable optional diagnostic policy
// to a compiler batch. Rules: rules/analysis/pitfall_analysis.md — "LSP configuration reload".
func analyzeDiagnosticBatchWithPolicy(snapshots []lspserver.Snapshot, overlay sourceOverlay, policy pitfallDiagnosticSettings) map[string][]diagnostic {
	return analyzeDiagnosticBatchWithDependencies(snapshots, overlay, policy, nil)
}

// analyzeDiagnosticBatchWithDependencies returns compiler source dependencies alongside current diagnostics.
// Rules: rules/errors/panic.md — §28(6)–(8); rules/memory/allocation.md — §29(5);
// rules/tooling/lsp.md — "Snapshots", "Incremental analysis".
func analyzeDiagnosticBatchWithDependencies(snapshots []lspserver.Snapshot, overlay sourceOverlay, policy pitfallDiagnosticSettings, dependencies map[string]map[string]bool) map[string][]diagnostic {
	results, _ := analyzeDiagnosticBatchContext(context.Background(), snapshots, overlay, policy, dependencies)
	return results
}

// analyzeDiagnosticBatchContext abandons the entire diagnostic/dependency batch
// on cancellation, including parser diagnostics collected before Sema stopped.
// Rules: rules/tooling/lsp.md — Snapshots, Responsiveness model, §6.7(2–3).
func analyzeDiagnosticBatchContext(ctx context.Context, snapshots []lspserver.Snapshot, overlay sourceOverlay, policy pitfallDiagnosticSettings, dependencies map[string]map[string]bool) (map[string][]diagnostic, error) {
	// Commit dependency facts only after the entire batch completes. Callers
	// cannot accidentally retain a partial dependency universe on cancellation.
	destination := dependencies
	if dependencies != nil {
		dependencies = map[string]map[string]bool{}
	}
	results := make(map[string][]diagnostic, len(snapshots))
	type document struct {
		snapshot lspserver.Snapshot
		program  *ast.Program
		recovery []parser.RecoveryEvent
		// syntaxInvalid marks a document with parser diagnostics.
		syntaxInvalid bool
	}
	groups := map[string][]document{}
	for _, snapshot := range snapshots {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		path := pathFromURI(snapshot.URI)
		if isProjectManifest(path) {
			results[snapshot.URI] = projectVersionDiagnostics(snapshot.URI, snapshot.Text)
			if dependencies != nil {
				dependencies[snapshot.URI] = map[string]bool{normalizedSourcePath(path): true}
			}
			continue
		}
		collectProjectVersionDiagnostics(path, overlay, results)
		parsed := parser.New(lexer.NewWithFile(snapshot.Text, path)).Parse()
		results[snapshot.URI] = []diagnostic{}
		for _, value := range parsed.Diagnostics {
			results[snapshot.URI] = append(results[snapshot.URI], structuredParserDiagnostic(value, snapshot.Text))
		}
		if parsed.Fatal {
			continue
		}
		module := programModulePath(parsed.Program)
		// A batch shares compiler facts only for one complete represented
		// plan, including production/test view and project Target identity.
		key, err := diagnosticPlanKey(snapshot.URI, parsed.Program, overlay)
		if err != nil {
			return nil, err
		}
		if module == "" {
			key = snapshot.URI
		}
		groups[key] = append(groups[key], document{snapshot, parsed.Program, parsed.Recovery, len(parsed.Diagnostics) != 0})
	}
	// Collect after version snapshots, which initialize manifest result entries.
	boundaryChecked := map[string]bool{}
	for _, snapshot := range snapshots {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		collectProjectBoundaryDiagnostics(pathFromURI(snapshot.URI), overlay, results, boundaryChecked)
	}
	keys := make([]string, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		docs := groups[key]
		sort.Slice(docs, func(i, j int) bool { return docs[i].snapshot.URI < docs[j].snapshot.URI })
		first := docs[0]
		// A group of one open document shares the request cache's analysis
		// of exactly this document state; a multi-document group keeps one
		// joint analysis so cross-file diagnostics see one consistent set of
		// versions (rules/tooling/lsp.md — "Snapshots").
		var importErrors, semanticErrors []sema.Error
		var analyzer *sema.Analyzer
		release := func() {}
		if len(docs) == 1 {
			var shared analysisResult
			var err error
			shared, release, err = cachedLSPAnalysisResultContext(ctx, first.snapshot.URI, first.snapshot.Text, first.program, overlay)
			if err != nil {
				return nil, err
			}
			first.program, analyzer = shared.program, shared.analyzer
			importErrors, semanticErrors = shared.importErrors, shared.semanticErrors
		} else {
			importErrors = prepareProgramForLSP(first.program, pathFromURI(first.snapshot.URI), overlay)
		}
		if dependencies != nil {
			for _, doc := range docs {
				if len(importErrors) == 0 {
					dependencies[doc.snapshot.URI] = diagnosticSourceDependencies(first.program, pathFromURI(doc.snapshot.URI))
					if manifest, _, found := lspProjectManifest(pathFromURI(doc.snapshot.URI), overlay); found {
						dependencies[doc.snapshot.URI][normalizedSourcePath(manifest)] = true
					}
				} else {
					dependencies[doc.snapshot.URI] = nil // unresolved source closure requires conservative refresh
				}
			}
		}
		if analyzer == nil {
			analyzer = newLSPAnalyzerWithOverlay(first.snapshot.URI, first.program, overlay)
			paths := make([]string, 0, len(docs))
			for _, doc := range docs {
				paths = append(paths, pathFromURI(doc.snapshot.URI))
			}
			analyzer.SetPitfallSourcePriority(paths)
			var err error
			semanticErrors, err = analyzer.AnalyzeContext(ctx, first.program)
			if err != nil {
				release()
				return nil, err
			}
		}
		errors := append([]sema.Error(nil), importErrors...)
		if len(importErrors) == 0 {
			errors = append(errors, semanticErrors...)
			errors = append(errors, lspProgramEntryErrors(analyzer, first.program, pathFromURI(first.snapshot.URI), first.snapshot.Text, overlay)...)
		}
		for _, doc := range docs {
			path := pathFromURI(doc.snapshot.URI)
			for _, err := range errors {
				if diagnosticBelongsToSource(err, path) && !semanticDiagnosticComesFromRecovery(err, doc.recovery, doc.snapshot.Text) && !nonUseProofNeedsValidSyntax(err, doc.syntaxInvalid) {
					results[doc.snapshot.URI] = append(results[doc.snapshot.URI], semaDiagnosticWithSources(err, 1, doc.snapshot.URI, doc.snapshot.Text, overlay))
				}
			}
			results[doc.snapshot.URI] = append(results[doc.snapshot.URI], pitfallDiagnostics(analyzer, doc.snapshot.URI, doc.snapshot.Text, overlay, policy)...)
			for _, warning := range analyzer.Warnings() {
				if diagnosticBelongsToSource(warning, path) {
					results[doc.snapshot.URI] = append(results[doc.snapshot.URI], semaDiagnosticWithSources(warning, 2, doc.snapshot.URI, doc.snapshot.Text, overlay))
				}
			}
			// Unnecessary/redundant unsafe contexts are informational
			// advisories (unsafe.md § 50(5)).
			for _, advisory := range analyzer.UnsafeAdvisories() {
				if diagnosticBelongsToSource(advisory, path) {
					results[doc.snapshot.URI] = append(results[doc.snapshot.URI], semaDiagnosticWithSources(advisory, 3, doc.snapshot.URI, doc.snapshot.Text, overlay))
				}
			}
		}
		release()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for uri, files := range dependencies {
		destination[uri] = files
	}
	return results, nil
}

// publishDiagnosticBatch serializes diagnostic work and discards an obsolete
// module job before analysis or publication. A snapshot change in any open file
// also invalidates the result, since that file may be an imported dependency.
// Rules: rules/tooling/lsp.md — "Responsiveness model", "Document synchronization".
func (s *server) publishDiagnosticBatch(dir string, generation uint64) error {
	s.diagnosticWorkMu.Lock()
	defer s.diagnosticWorkMu.Unlock()
	current := func() bool {
		return !s.diagnosticsStopped && s.diagnosticGeneration[dir] == generation
	}
	s.timerMu.Lock()
	valid := current()
	var ctx context.Context
	var cancel context.CancelFunc
	if valid {
		ctx, cancel = context.WithCancel(context.Background())
		if s.diagnosticCancels == nil {
			s.diagnosticCancels = map[string]context.CancelFunc{}
		}
		s.diagnosticCancels[dir] = cancel
	}
	s.timerMu.Unlock()
	if !valid {
		return nil
	}
	defer func() {
		cancel()
		s.timerMu.Lock()
		if s.diagnosticGeneration[dir] == generation {
			delete(s.diagnosticCancels, dir)
		}
		s.timerMu.Unlock()
	}()
	epoch := diagnosticAnalysisEpoch()
	all := s.documentSnapshots.Snapshots()
	selected := []lspserver.Snapshot{}
	overlay := s.sourceOverlay()
	for _, snapshot := range all {
		path := pathFromURI(snapshot.URI)
		overlay.Sources[normalizedSourcePath(path)] = snapshot.Text
		if normalizedSourcePath(filepath.Dir(path)) == dir {
			selected = append(selected, snapshot)
		}
	}
	if len(selected) == 0 {
		return nil
	}
	inputKey, err := diagnosticPublicationKey(selected, overlay)
	if err != nil {
		return err
	}
	dependencies := map[string]map[string]bool{}
	results, err := analyzeDiagnosticBatchContext(ctx, selected, overlay, s.pitfallSettingsSnapshot(), dependencies)
	if err != nil {
		return nil
	} // Cancelled work publishes neither facts nor diagnostics.
	return s.commitDiagnosticBatch(dir, generation, diagnosticBatchInputs{all, selected, overlay, epoch, inputKey}, results, dependencies)
}
