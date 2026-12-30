package main

import (
	"path/filepath"
	"strings"

	"sec/internal/project"
	"sec/internal/sema"
)

// isProjectManifest distinguishes TOML documents from Sec sources.
// Rules: rules/projects/projects.md — §5(1–2).
func isProjectManifest(path string) bool {
	return filepath.Base(path) == "sec.toml" && filepath.Base(filepath.Dir(path)) == ".sec"
}

// projectVersionDiagnostics renders shared version and test-only Target source
// occurrences on the actual manifest snapshot with protocol position conversion.
// Rules: rules/projects/projects.md — §§22(6)–(12),23(5),26(7)–(10),48(1–3); rules/tooling/testing.md — §8.1;
// rules/tooling/lsp.md — shared diagnostics.
func projectVersionDiagnostics(uri, text string) []diagnostic {
	result := []diagnostic{}
	for _, issue := range sema.ValidateProjectVersion(pathFromURI(uri), text) {
		result = append(result, semaDiagnosticWithSources(issue, 1, uri, text, sourceOverlay{}))
	}
	for _, issue := range sema.ValidateProjectTargetSources(pathFromURI(uri), text) {
		result = append(result, semaDiagnosticWithSources(issue, 1, uri, text, sourceOverlay{}))
	}
	// MD-164: every compiler option and output path, selected or not.
	lines := strings.Split(text, "\n")
	for _, issue := range append(project.ValidateBuildOptions(text), project.ValidateOutputPaths(text, "")...) {
		line := min(max(issue.Line-1, 0), len(lines)-1)
		result = append(result, diagnostic{Range: lspRange{Start: position{Line: line}, End: position{Line: line, Character: utf16TextLength(lines[line])}},
			Severity: 1, Code: issue.ID, Source: "sec", Message: issue.Message})
	}
	// MD-139: the profile/allocation selections the CLI validates before analysis.
	return append(result, planSelectionDiagnostics(filepath.Dir(filepath.Dir(pathFromURI(uri))), text)...)
}

// collectProjectVersionDiagnostics includes governing manifests even when only
// child source files are open. Empty results allow stale errors to be cleared.
// Rules: rules/projects/projects.md — §§36,48; rules/tooling/lsp.md — snapshots.
func collectProjectVersionDiagnostics(source string, overlay sourceOverlay, results map[string][]diagnostic) {
	if path, text, found := lspProjectManifest(source, overlay); found {
		uri := uriFromPath(path)
		results[uri] = projectVersionDiagnostics(uri, text)
	}
}
