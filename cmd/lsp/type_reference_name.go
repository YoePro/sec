package main

import (
	"sec/internal/ast"
	"sec/internal/compiler/workspace"
)

// typeReferenceName uses the shared compiler declaration type display.
// Rules: rules/tooling/lsp.md — "Shared compiler workspace", "Document symbols".
func typeReferenceName(ref *ast.TypeReference) string {
	return workspace.TypeName(ref)
}
