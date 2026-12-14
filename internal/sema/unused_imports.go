package sema

import (
	"path/filepath"
	"reflect"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// reportUnusedImports rejects an active import of a user source file whose
// qualifier no other part of that file names (S3104, owner decision
// 2026-12-09). Import bindings are source-file-local and reached only as
// `qualifier.Name` (modules.md §§ 10-12), so the proof is the absence of the
// qualifier from every name, type spelling and token of the file. Declarations
// that target or variant selection excludes still count (§ 21(10)), and both
// the written qualifier and the module path the loader rewrote it to are
// accepted. Unresolvable spellings count as uses, never as proof.
// Rules: rules/tooling/diagnostics.md — §§ 21(10), 22(2), 22(5a); rules/projects/modules.md — §§ 10-12.
func (a *Analyzer) reportUnusedImports(program *ast.Program) {
	statements := append(append([]ast.Statement(nil), program.Statements...), a.excludedStatements...)
	var imports []*ast.ImportStatement
	names := map[string]map[string]bool{}
	for _, statement := range program.Statements {
		if imported, ok := statement.(*ast.ImportStatement); ok && imported != nil {
			imports = append(imports, imported)
		}
	}
	if len(imports) == 0 {
		return
	}
	for _, statement := range statements {
		if _, ok := statement.(*ast.ImportStatement); ok {
			continue
		}
		file := filepath.Clean(selectionStatementToken(statement).File)
		if names[file] == nil {
			names[file] = map[string]bool{}
		}
		collectQualifierCandidates(reflect.ValueOf(statement), names[file], map[uintptr]bool{})
	}
	for _, imported := range imports {
		token := imported.PathToken
		if token.Line == 0 {
			token = imported.Token
		}
		if token.Line == 0 || !a.userSource(token) {
			continue
		}
		file := filepath.Clean(imported.Token.File)
		qualifier := importBindingQualifier(imported)
		if qualifier == "" || names[file][qualifier] || (imported.ResolvedQualifier != "" && names[file][imported.ResolvedQualifier]) {
			continue
		}
		a.addErrorAtTokenWithMetadata(token, diagnostics.UnusedImport,
			"Remove the import, or use the module as `"+qualifier+".Name` where the file needs it.",
			"import %q is never used in this source file", imported.Path)
	}
}

// importBindingQualifier is the local qualifier an import binds: its alias,
// or the final segment of its path (modules.md § 11).
func importBindingQualifier(imported *ast.ImportStatement) string {
	if imported.Alias != "" {
		return imported.Alias
	}
	trimmed := strings.Trim(strings.TrimSuffix(imported.Path, ".sec"), "/")
	if index := strings.LastIndex(trimmed, "/"); index >= 0 {
		return trimmed[index+1:]
	}
	return trimmed
}

// collectQualifierCandidates records every string and token lexeme reachable
// from an AST value, and the part of each before its first `.`, so any
// spelling that could name a qualifier counts as a use.
// Rules: rules/tooling/diagnostics.md §22(5a); rules/projects/modules.md §§10–12.
func collectQualifierCandidates(value reflect.Value, names map[string]bool, seen map[uintptr]bool) {
	switch value.Kind() {
	case reflect.Pointer:
		if value.IsNil() {
			return
		}
		if seen[value.Pointer()] {
			return
		}
		seen[value.Pointer()] = true
		collectQualifierCandidates(value.Elem(), names, seen)
	case reflect.Interface:
		if !value.IsNil() {
			collectQualifierCandidates(value.Elem(), names, seen)
		}
	case reflect.Struct:
		if token, ok := value.Interface().(lexer.Token); ok {
			addQualifierCandidate(token.Lexeme, names)
			return
		}
		for i := 0; i < value.NumField(); i++ {
			if value.Type().Field(i).IsExported() {
				collectQualifierCandidates(value.Field(i), names, seen)
			}
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < value.Len(); i++ {
			collectQualifierCandidates(value.Index(i), names, seen)
		}
	case reflect.Map:
		iterator := value.MapRange()
		for iterator.Next() {
			collectQualifierCandidates(iterator.Key(), names, seen)
			collectQualifierCandidates(iterator.Value(), names, seen)
		}
	case reflect.String:
		addQualifierCandidate(value.String(), names)
	}
}

// addQualifierCandidate retains complete and qualified-prefix spellings as possible import uses.
// Rules: rules/tooling/diagnostics.md §22(5a); rules/projects/modules.md §§10–12.
func addQualifierCandidate(text string, names map[string]bool) {
	if text == "" {
		return
	}
	names[text] = true
	if index := strings.IndexByte(text, '.'); index > 0 {
		names[text[:index]] = true
	}
	if index := strings.Index(text, "::"); index > 0 {
		names[text[:index]] = true
	}
}
