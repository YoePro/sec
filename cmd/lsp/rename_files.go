package main

import (
	"encoding/json"
	"path/filepath"
	"sort"
	"strings"

	"context"

	"sec/internal/ast"
	"sec/internal/lexer"
	lspserver "sec/internal/lsp/server"
)

type renameFilesParams struct {
	Files []fileRename `json:"files"`
}

type fileRename struct {
	OldURI string `json:"oldUri"`
	NewURI string `json:"newUri"`
}

// handleWillRenameFiles answers workspace/willRenameFiles for module
// directories; the client applies the edit before it moves them.
// Rules: rules/tooling/lsp.md — § 6.6; rules/projects/modules.md — §§ 3–4, 10–11.
func (s *server) handleWillRenameFiles(ctx context.Context, message rpcMessage) error {
	var params renameFilesParams
	if err := json.Unmarshal(message.Params, &params); err != nil {
		return s.respondError(message.ID, -32602, err.Error())
	}
	return s.respondAnalysis(ctx, message.ID, moduleDirectoryRenameEdit(s.workspaceRoots, params.Files, s.sourceOverlayContext(ctx)))
}

// moduleDirectoryRenameEdit updates what a moved directory changes in source:
// the module declarations directly in it and the import paths to it and to
// the modules below it. An import whose module gets a new name keeps its local
// qualifier through an alias, so no use changes meaning.
// Rules: rules/projects/modules.md — §§ 3–4, 9–11; rules/tooling/lsp.md — §§ 6.6, 15.
func moduleDirectoryRenameEdit(roots []string, renames []fileRename, overlay sourceOverlay) workspaceEdit {
	changes := map[string][]textEdit{}
	paths := workspaceSourcePaths(roots, overlay)
	for _, rename := range renames {
		oldDirectory, newDirectory := normalizedSourcePath(pathFromURI(rename.OldURI)), normalizedSourcePath(pathFromURI(rename.NewURI))
		if oldDirectory == "" || newDirectory == "" || filepath.Ext(oldDirectory) == ".sec" {
			continue
		}
		oldName, newName := filepath.Base(oldDirectory), filepath.Base(newDirectory)
		renamed := oldName != newName && validateRenameName(oldName, newName) == nil
		for _, path := range paths {
			data, err := lspserver.ReadSource(path, overlay.Sources)
			if err != nil {
				continue
			}
			text, uri := string(data), uriFromPath(path)
			program := parseProgramForLSP(uri, text)
			if program == nil {
				continue
			}
			if renamed && filepath.Dir(path) == oldDirectory {
				if name, ok := moduleNameToken(program); ok && name.Lexeme == oldName {
					changes[uri] = append(changes[uri], textEdit{Range: tokenRange(text, name), NewText: newName})
				}
			}
			for _, imported := range sourceImports(program, path, overlay) {
				target, moved := movedImportPath(imported.Path, sourceIncludePaths(imported.Path, path), oldDirectory, newDirectory)
				if !moved {
					continue
				}
				spelling := `"` + target.path + `"`
				if target.root && renamed && imported.Alias == "" && imported.ModuleName == oldName {
					spelling = oldName + " " + spelling
				}
				changes[uri] = append(changes[uri], textEdit{Range: tokenRange(text, imported.PathToken), NewText: spelling})
			}
		}
	}
	for uri := range changes {
		edits := changes[uri]
		sort.Slice(edits, func(left, right int) bool {
			return comparePosition(edits[left].Range.Start, edits[right].Range.Start) < 0
		})
	}
	return workspaceEdit{Changes: changes}
}

// moduleNameToken returns the name in a file's module declaration.
// Rules: rules/projects/modules.md — § 4.
func moduleNameToken(program *ast.Program) (lexer.Token, bool) {
	for _, statement := range program.Statements {
		if module, ok := statement.(*ast.ModuleStatement); ok && module != nil {
			return module.NameToken, module.NameToken.Type == lexer.IDENT
		}
	}
	return lexer.Token{}, false
}

// movedImport is an import path after its module directory moved; root marks
// an import of the moved directory itself.
type movedImport struct {
	path string
	root bool
}

// movedImportPath maps an import that resolves into the moved directory. The
// import path is relative to one source root, which must also hold the new
// directory; otherwise no path of the same kind names it.
// Rules: rules/projects/modules.md — §§ 3, 10.
func movedImportPath(path string, sources []string, oldDirectory string, newDirectory string) (movedImport, bool) {
	if len(sources) == 0 {
		return movedImport{}, false
	}
	directory := filepath.Dir(normalizedSourcePath(sources[0]))
	below, err := filepath.Rel(oldDirectory, directory)
	if err != nil || below == ".." || strings.HasPrefix(below, ".."+string(filepath.Separator)) {
		return movedImport{}, false
	}
	suffix := string(filepath.Separator) + filepath.FromSlash(path)
	if !strings.HasSuffix(directory, suffix) {
		return movedImport{}, false
	}
	target, err := filepath.Rel(strings.TrimSuffix(directory, suffix), filepath.Join(newDirectory, below))
	if err != nil || target == "." || target == ".." || strings.HasPrefix(target, ".."+string(filepath.Separator)) {
		return movedImport{}, false
	}
	result := movedImport{path: filepath.ToSlash(target), root: below == "."}
	return result, result.path != path && canonicalLSPImportPath(result.path)
}
