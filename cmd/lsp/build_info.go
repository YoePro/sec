package main

import (
	"crypto/sha256"
	"fmt"

	platformtarget "sec/internal/platform/target"
	"sec/internal/sema"
)

// resolveLSPBuildInfo resolves the same observable inputs for analysis and cache
// validation. Missing or ambiguous metadata remains unavailable, never a host
// fallback. Editor analysis has no build invocation, so the stored build number
// is used and never reserved or incremented.
// Rules: rules/compiler/compiler_known_members.md — §113B(1–4);
// rules/projects/projects.md — §§33–34; rules/tooling/lsp.md — "Target-aware analysis".
func resolveLSPBuildInfo(sourcePath string, overlay sourceOverlay, targetOS, targetArch string) *sema.BuildInfoSnapshot {
	return lspPlanRequest(sourcePath, overlay, platformtarget.Target{OS: targetOS, Arch: targetArch}).BuildInfo()
}

// lspBuildInfoIdentity fingerprints complete observable metadata. Unavailable
// metadata also depends on the unresolved manifest input, so repairing a plan
// invalidates a cached analyzer even when its former target was unresolved.
// Rules: rules/compiler/compiler_known_members.md — §113B(3–4);
// rules/compiler/incremental_compilation.md — §7.
func lspBuildInfoIdentity(snapshot *sema.BuildInfoSnapshot, sourcePath string, overlay sourceOverlay) string {
	if snapshot == nil {
		_, text, found := lspProjectManifest(sourcePath, overlay)
		return fmt.Sprintf("unavailable:%t:%x", found, sha256.Sum256([]byte(text)))
	}
	return snapshot.CacheIdentity()
}
