package main

import (
	"context"
	"encoding/json"
	"fmt"

	"sec/internal/ast"
	platformtarget "sec/internal/platform/target"
	"sec/internal/sema"
)

// sharedDocumentTargetAnalysis projects the active plan's conformance and
// diagnostics while holding the ordinary document-analysis lease. Serialization
// detaches nested compiler facts before releasing the mutable analyzer; a lens
// therefore cannot corrupt hover, rename or another target-report consumer.
// Other plans continue through the existing per-target snapshot service.
// Rules: rules/tooling/lsp.md — §§5.3,7,18,23.1(1–2).
func sharedDocumentTargetAnalysis(ctx context.Context, uri, text string, program *ast.Program, overlay sourceOverlay, target platformtarget.Target) (targetAnalysisSnapshot, error) {
	// Capture the generation before acquiring the snapshot: invalidation while
	// waiting may cause an extra presentation miss, never label old facts with
	// a newer generation.
	analysisCache.Lock()
	epoch := analysisCache.epoch
	analysisCache.Unlock()
	result, release, err := cachedLSPAnalysisResultContext(ctx, uri, text, program, overlay)
	if err != nil {
		return targetAnalysisSnapshot{}, err
	}
	defer release()
	targetOS, targetArch := result.analyzer.PlanTarget()
	if targetOS != target.OS || targetArch != target.Arch {
		return targetAnalysisSnapshot{}, fmt.Errorf("active document has no resolved plan for %s", target.String())
	}
	key, err := targetAnalysisIdentity(result.analyzer, []any{"document-analysis", uri, text, target,
		overlayIdentity(overlay), result.analyzer.AnalysisDepth(), epoch})
	if err != nil {
		return targetAnalysisSnapshot{}, err
	}
	data, err := json.Marshal(targetAnalysisSnapshot{
		Errors:   append(append([]sema.Error(nil), result.importErrors...), result.semanticErrors...),
		Warnings: result.analyzer.Warnings(), Conformances: result.analyzer.InterfaceConformances(),
	})
	if err != nil {
		return targetAnalysisSnapshot{}, err
	}
	if err := ctx.Err(); err != nil {
		return targetAnalysisSnapshot{}, err
	}
	var snapshot targetAnalysisSnapshot
	err = json.Unmarshal(data, &snapshot)
	snapshot.key = key
	return snapshot, err
}
