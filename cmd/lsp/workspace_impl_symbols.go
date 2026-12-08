package main

// visibilityScope shares visibility filtering between workspace lookup and lazy
// resolve, including header symbols whose display name begins with a keyword.
// Rules: rules/tooling/lsp.md — "Workspace symbols";
// rules/foundations/names_scopes_visibility.md — §12.
func (entry workspaceSymbolEntry) visibilityScope() string {
	return entry.accessPrefix
}
