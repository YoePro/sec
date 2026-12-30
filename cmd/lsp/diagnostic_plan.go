package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"

	"sec/internal/ast"
	lspserver "sec/internal/lsp/server"
	platformtarget "sec/internal/platform/target"
	"sec/internal/project"
)

// diagnosticPlanKey binds batching to compiler-resolved plan fingerprints,
// allocation capabilities, compilation view, depth, metadata, project Target
// and typed source-selection parameters. Equal OS/architecture alone does not
// identify a CompilationPlan. Raw manifest input also preserves invalid and
// unresolved selections; these must never merge with a valid host plan.
// Rules: rules/tooling/lsp.md — §§5.3(1–5),7(2),23;
// rules/platform/platform_model.md — §23;
// rules/tooling/testing.md — §§3.1,25–26;
// rules/projects/projects.md — §§17,19,25.
func diagnosticPlanKey(uri string, program *ast.Program, overlay sourceOverlay) (string, error) {
	path := pathFromURI(uri)
	analyzer := newLSPAnalyzerWithOverlay(uri, program, overlay)
	manifestPath, manifest, _ := lspProjectManifest(path, overlay)
	var owner project.Target
	if manifestPath != "" {
		owner, _ = project.TargetForSource(project.ParseManifestTargets(manifest), filepath.Dir(filepath.Dir(manifestPath)), path)
	}
	targetOS, targetArch := analyzer.PlanTarget()
	selection, _ := lspPlanRequest(path, overlay, platformtarget.Target{OS: targetOS, Arch: targetArch}).SourceSelection()
	return targetAnalysisIdentity(analyzer, []any{
		normalizedSourcePath(filepath.Dir(path)), programModulePath(program), lspActiveTarget(program, path, overlay),
		analyzer.PlanFingerprints(), analyzer.AllocationCapabilities(), analyzer.CompilationMode(), analyzer.AnalysisDepth(),
		manifestPath, manifest, owner, overlay.Targets, selection.Target, selection.Parameters,
	})
}

// diagnosticPublicationKey captures represented plan inputs for each source,
// alongside all open overlays. The scheduler separately guards the analysis
// epoch for watched files and external configuration. Rechecking this key also
// catches changed on-disk manifest/BuildInfo facts before a watcher arrives.
// Rules: rules/tooling/lsp.md — §§5.3(1–5),7(2);
// rules/compiler/incremental_compilation.md — §§7,11–13.
func diagnosticPublicationKey(snapshots []lspserver.Snapshot, overlay sourceOverlay) (string, error) {
	plans := map[string]string{}
	for _, snapshot := range snapshots {
		path := pathFromURI(snapshot.URI)
		if isProjectManifest(path) {
			continue
		}
		program := parseProgramForLSP(snapshot.URI, snapshot.Text)
		key, err := diagnosticPlanKey(snapshot.URI, program, overlay)
		if err != nil {
			return "", err
		}
		plans[snapshot.URI] = key
	}
	data, err := json.Marshal([]any{plans, overlayIdentity(overlay)})
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]), nil
}

// diagnosticAnalysisEpoch identifies watched dependencies and configuration
// outside source text. It is captured before work and checked before commit.
// Rules: rules/tooling/lsp.md — §§5.3(2–5),7(2).
func diagnosticAnalysisEpoch() uint64 {
	analysisCache.Lock()
	defer analysisCache.Unlock()
	return analysisCache.epoch
}
