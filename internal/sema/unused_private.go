package sema

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// reportUnusedPrivateSymbols rejects a module-internal (`_name`) or
// source-file-private (`__name`) module-scope function, type, constant or
// static that nothing references (S3107, owner decision 2026-12-09). Public
// declarations are never reported (§ 22(9)). A reference anywhere else in the
// analyzed program counts, including declarations that target or variant
// selection excluded (§ 21(10)), and so does any token in a source file of
// the same module directory that this plan did not load: test sources and
// files selected for other targets. Overloads, extern declarations and
// toolchain-placed functions (@isr, @interrupt, @link, @section, @export) are
// exempt; any same-spelled name is conservatively a use.
// Rules: rules/tooling/diagnostics.md — §§ 21(10), 22(2), 22(5a), 22(9); rules/projects/modules.md — § 6.
func (a *Analyzer) reportUnusedPrivateSymbols(program *ast.Program) {
	statements := append(append([]ast.Statement(nil), program.Statements...), a.excludedStatements...)
	type declaration struct {
		statement ast.Statement
		name      *ast.Identifier
		kind      string
	}
	var declarations []declaration
	declared := map[string]int{}
	for _, statement := range statements {
		for _, item := range privateDeclarationNames(statement) {
			declared[item.name.Value]++
			if strings.HasPrefix(item.name.Value, "_") && item.name.Value != "_" {
				declarations = append(declarations, declaration{statement, item.name, item.kind})
			}
		}
	}
	if len(declarations) == 0 {
		return
	}
	// mentions counts, per name, the top-level statements that spell it.
	mentions := map[string]int{}
	loaded := map[string]bool{}
	for _, statement := range statements {
		loaded[filepath.Clean(selectionStatementToken(statement).File)] = true
		names := map[string]bool{}
		collectQualifierCandidates(reflect.ValueOf(statement), names, map[uintptr]bool{})
		for name := range names {
			mentions[lastQualifiedSegment(name)]++
			if last := lastQualifiedSegment(name); last != name {
				mentions[name]++
			}
		}
	}
	unloaded := map[string]map[string]bool{}
	sort.SliceStable(declarations, func(i, j int) bool {
		left, right := declarations[i].name.Token, declarations[j].name.Token
		if left.File != right.File {
			return left.File < right.File
		}
		return left.Line < right.Line || left.Line == right.Line && left.Column < right.Column
	})
	for _, item := range declarations {
		name := item.name.Value
		token := item.name.Token
		if token.Line == 0 || !a.userSource(token) || declared[name] != 1 || mentions[name] > 1 {
			continue
		}
		if function, ok := item.statement.(*ast.FunctionDeclaration); ok && (function.Extern || function.LinkName != "" || hasFixedSignatureAttribute(function.Attributes)) {
			continue
		}
		directory := ""
		if token.File != "" {
			directory = filepath.Dir(filepath.Clean(token.File))
		}
		if directory != "" {
			if unloaded[directory] == nil {
				unloaded[directory] = unloadedModuleIdentifiers(directory, loaded)
			}
			if unloaded[directory][name] {
				continue
			}
		}
		a.addErrorAtTokenWithMetadata(token, diagnostics.UnusedPrivateSymbol,
			"Remove the declaration, or use it; a declaration other modules need must be public (no leading underscore).",
			"private %s %s is never used", item.kind, name)
	}
}

type privateDeclarationName struct {
	name *ast.Identifier
	kind string
}

// privateDeclarationNames lists the module-scope names a top-level statement
// declares, with their kind.
// Rules: rules/tooling/diagnostics.md §22(5a); rules/foundations/names_scopes_visibility.md — file-private declarations.
func privateDeclarationNames(statement ast.Statement) []privateDeclarationName {
	var names []privateDeclarationName
	add := func(name *ast.Identifier, kind string) {
		if name != nil && name.Value != "" {
			names = append(names, privateDeclarationName{name, kind})
		}
	}
	switch statement := statement.(type) {
	case *ast.FunctionDeclaration:
		if statement != nil {
			add(statement.Name, "function")
		}
	case *ast.TypeDeclStatement:
		if statement != nil {
			add(statement.Name, "type")
		}
	case *ast.StructStatement:
		if statement != nil {
			add(statement.Name, "type")
		}
	case *ast.EnumDeclaration:
		if statement != nil {
			add(statement.Name, "type")
		}
	case *ast.InterfaceDeclaration:
		if statement != nil {
			add(statement.Name, "type")
		}
	case *ast.LetStatement:
		if statement != nil {
			kind := "constant"
			if statement.Static || statement.Mutable {
				kind = "static"
			}
			add(statement.Name, kind)
		}
	case *ast.LetGroupStatement:
		if statement != nil {
			for _, let := range statement.Lets {
				if let != nil {
					kind := "constant"
					if let.Static || let.Mutable {
						kind = "static"
					}
					add(let.Name, kind)
				}
			}
		}
	}
	return names
}

// unloadedModuleIdentifiers returns every identifier spelled in a `.sec`
// source of directory that the analyzed program did not load (test sources,
// other-target files, siblings outside the plan). Spellings are compared
// without module or file checks, so the set over-approximates uses.
// Rules: rules/tooling/diagnostics.md §22(5a); rules/foundations/names_scopes_visibility.md — file-private declarations.
func unloadedModuleIdentifiers(directory string, loaded map[string]bool) map[string]bool {
	identifiers := map[string]bool{}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return identifiers
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sec") {
			continue
		}
		path := filepath.Join(directory, entry.Name())
		if loaded[filepath.Clean(path)] {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		scanner := lexer.NewWithFile(string(data), path)
		for count := 0; count < 1<<20; count++ {
			token := scanner.NextToken()
			if token.Type == lexer.EOF {
				break
			}
			addQualifierCandidate(token.Lexeme, identifiers)
			identifiers[lastQualifiedSegment(token.Lexeme)] = true
		}
	}
	return identifiers
}
