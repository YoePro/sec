package main

import (
	"os"
	"sort"

	lspserver "sec/internal/lsp/server"
)

// diagnosticBatchInputs is one captured source/plan universe. Results and
// dependency facts commit together only while that universe remains current.
type diagnosticBatchInputs struct {
	all, selected []lspserver.Snapshot
	overlay       sourceOverlay
	epoch         uint64
	key           string
}

// commitDiagnosticBatch atomically rejects obsolete plan/source results and
// dependency graphs before any diagnostic notification. Invalidated facts are
// discarded and replacement work is coalesced through the existing scheduler.
// Rules: rules/tooling/lsp.md — §§5.3(1–5),7(2),23;
// rules/compiler/incremental_compilation.md — §§7,11–13,44.
func (s *server) commitDiagnosticBatch(dir string, generation uint64, inputs diagnosticBatchInputs, results map[string][]diagnostic, dependencies map[string]map[string]bool) error {
	all, selected, overlay := inputs.all, inputs.selected, inputs.overlay
	epoch, inputKey := inputs.epoch, inputs.key
	latestOverlay := s.sourceOverlay()
	latestKey, err := diagnosticPublicationKey(selected, latestOverlay)
	if err != nil {
		return err
	}
	s.timerMu.Lock()
	defer s.timerMu.Unlock()
	if s.diagnosticsStopped || s.diagnosticGeneration[dir] != generation {
		return nil
	}
	if epoch != diagnosticAnalysisEpoch() || inputKey != latestKey ||
		overlayIdentity(sourceOverlay{Targets: overlay.Targets}) != overlayIdentity(sourceOverlay{Targets: s.targetSelections}) {
		delete(s.diagnosticDependencies, dir)
		s.scheduleDiagnosticJobLocked(dir)
		return nil
	}
	latest := s.documentSnapshots.Snapshots()
	if len(latest) != len(all) {
		s.scheduleDiagnosticJobLocked(dir)
		return nil
	}
	for _, snapshot := range all {
		now, ok := s.documentSnapshots.Snapshot(snapshot.URI)
		if !ok || now != snapshot {
			s.scheduleDiagnosticJobLocked(dir)
			return nil
		}
	}
	if s.diagnosticDependencies == nil {
		s.diagnosticDependencies = map[string]map[string]bool{}
	}
	files := map[string]bool{}
	complete := true
	for _, snapshot := range selected {
		if dependencies[snapshot.URI] == nil {
			complete = false
		}
		for file := range dependencies[snapshot.URI] {
			files[file] = true
		}
	}
	if complete {
		s.diagnosticDependencies[dir] = files
	} else {
		delete(s.diagnosticDependencies, dir)
	}
	for _, snapshot := range selected {
		published := results[snapshot.URI]
		if crossTarget, ok := s.crossTargetResultFor(snapshot.URI, snapshot.Text); ok {
			published = mergeCrossTargetDiagnostics(published, crossTarget)
		}
		published = parameterInsightDiagnostics(published, s.parameterInsight)
		if err := s.notify("textDocument/publishDiagnostics", map[string]any{
			"uri": snapshot.URI, "version": snapshot.Version, "diagnostics": published,
		}); err != nil {
			return err
		}
		if isProjectManifest(pathFromURI(snapshot.URI)) {
			if s.publishedProjectManifests == nil {
				s.publishedProjectManifests = map[string]bool{}
			}
			s.publishedProjectManifests[snapshot.URI] = len(published) > 0
		}
	}
	if s.publishedProjectManifests == nil {
		s.publishedProjectManifests = map[string]bool{}
	}
	// Deleted manifests no longer have a source snapshot to diagnose. Clear
	// their retained errors; an unsaved overlay still wins over disk deletion.
	for uri, published := range s.publishedProjectManifests {
		if _, current := results[uri]; published && !current {
			if _, err := lspserver.ReadSource(pathFromURI(uri), overlay.Sources); os.IsNotExist(err) {
				results[uri] = []diagnostic{}
			}
		}
	}
	selectedURIs := map[string]bool{}
	for _, snapshot := range selected {
		selectedURIs[snapshot.URI] = true
	}
	manifestURIs := []string{}
	for uri, items := range results {
		if !selectedURIs[uri] && isProjectManifest(pathFromURI(uri)) && (len(items) > 0 || s.publishedProjectManifests[uri]) {
			manifestURIs = append(manifestURIs, uri)
		}
	}
	sort.Strings(manifestURIs)
	for _, uri := range manifestURIs {
		if err := s.notify("textDocument/publishDiagnostics", map[string]any{"uri": uri, "diagnostics": results[uri]}); err != nil {
			return err
		}
		s.publishedProjectManifests[uri] = len(results[uri]) > 0
	}
	return nil
}
