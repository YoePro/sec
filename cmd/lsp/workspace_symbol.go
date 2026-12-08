package main

import (
	"encoding/json"
	"path/filepath"
	"sort"
	"strings"

	"sec/internal/compiler/workspace"
	lspserver "sec/internal/lsp/server"
)

type workspaceSymbolParams struct {
	Query string `json:"query"`
}

type workspaceFolder struct {
	URI  string `json:"uri"`
	Name string `json:"name"`
}

type initializeParams struct {
	RootURI               string            `json:"rootUri"`
	RootPath              string            `json:"rootPath"`
	WorkspaceFolders      []workspaceFolder `json:"workspaceFolders"`
	InitializationOptions json.RawMessage   `json:"initializationOptions"`
	Capabilities          struct {
		Workspace struct {
			Symbol struct {
				ResolveSupport struct {
					Properties []string `json:"properties"`
				} `json:"resolveSupport"`
			} `json:"symbol"`
		} `json:"workspace"`
	} `json:"capabilities"`
}

type didChangeWorkspaceFoldersParams struct {
	Event struct {
		Added   []workspaceFolder `json:"added"`
		Removed []workspaceFolder `json:"removed"`
	} `json:"event"`
}

// symbolInformation is the LSP SymbolInformation answer of workspace/symbol.
type symbolInformation struct {
	Name          string   `json:"name"`
	Kind          int      `json:"kind"`
	Location      location `json:"location"`
	ContainerName string   `json:"containerName,omitempty"`
}

// workspaceSymbolEntry is one declaration of a cached per-file summary.
type workspaceSymbolEntry struct {
	name         string
	accessPrefix string // compiler-owned source visibility, including impl targets
	kind         int
	container    string
	rng          lspRange
}

type workspaceSymbolFile struct {
	fingerprint string
	module      string
	entries     []workspaceSymbolEntry
}

// workspaceSymbolIndex adapts the shared compiler declaration index to LSP.
// Declaration extraction and cache ownership stay in internal/compiler/workspace.
// Rules: rules/tooling/lsp.md — "Shared compiler workspace", §5.1(1).
type workspaceSymbolIndex struct {
	declarations *workspace.DeclarationIndex
}

func newWorkspaceSymbolIndex() *workspaceSymbolIndex {
	return &workspaceSymbolIndex{declarations: &workspace.DeclarationIndex{}}
}

// maxWorkspaceSymbols bounds one answer; clients refine with a longer query.
const maxWorkspaceSymbols = 2000

// coreReadOnlyContainerSuffix marks read-only trusted core declarations.
const coreReadOnlyContainerSuffix = " · core (read-only)"

// workspaceSymbolsForQuery answers workspace/symbol: the declarations of
// every Sec source file selected by the workspace's project scopes and every open document,
// projected from the same declaration facts as textDocument/documentSymbol,
// filtered by a case-insensitive subsequence match and ordered
// deterministically by match quality, then name, container, file, and line.
//
// Visibility follows the editor context, since the request carries no
// document: a module-internal name (`_`) is offered only when an open
// document belongs to its module, and a private name (`__`) only when its
// own source file is open. Read-only trusted core declarations are offered
// after workspace declarations and marked in their container name.
//
// Rules:
//   - rules/tooling/lsp.md — "Workspace symbols"
//   - rules/foundations/names_scopes_visibility.md — §12 visibility prefixes
//   - rules/projects/modules.md — "Source directory and module membership"
func workspaceSymbolsForQuery(index *workspaceSymbolIndex, roots []string, query string, overlay sourceOverlay) []symbolInformation {
	if index == nil {
		index = newWorkspaceSymbolIndex()
	}
	paths := workspaceSourcePaths(roots, overlay)
	openModules := map[string]bool{}
	summaries := make(map[string]workspaceSymbolFile, len(paths))
	for _, path := range paths {
		summary, ok := index.summary(path, overlay)
		if !ok {
			continue
		}
		summaries[path] = summary
		if _, open := overlay.Sources[path]; open && summary.module != "" {
			openModules[summary.module] = true
		}
	}

	type rankedSymbol struct {
		symbolInformation
		score int
		core  bool
		path  string
	}
	ranked := []rankedSymbol{}
	for _, path := range paths {
		summary, ok := summaries[path]
		if !ok {
			continue
		}
		_, open := overlay.Sources[path]
		core := isCoreSourcePath(path)
		for _, entry := range summary.entries {
			switch entry.visibilityScope() {
			case "":
			case "_":
				if !openModules[summary.module] {
					continue
				}
			default:
				if !open {
					continue
				}
			}
			score, matched := workspaceSymbolMatchScore(entry.name, query)
			if !matched {
				continue
			}
			container := entry.container
			if core {
				container += coreReadOnlyContainerSuffix
			}
			ranked = append(ranked, rankedSymbol{
				symbolInformation: symbolInformation{
					Name:          entry.name,
					Kind:          entry.kind,
					Location:      location{URI: uriFromPath(path), Range: entry.rng},
					ContainerName: container,
				},
				score: score,
				core:  core,
				path:  path,
			})
		}
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		a, b := ranked[i], ranked[j]
		if a.score != b.score {
			return a.score < b.score
		}
		if a.core != b.core {
			return !a.core
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		if a.ContainerName != b.ContainerName {
			return a.ContainerName < b.ContainerName
		}
		if a.path != b.path {
			return a.path < b.path
		}
		return a.Location.Range.Start.Line < b.Location.Range.Start.Line
	})
	if len(ranked) > maxWorkspaceSymbols {
		ranked = ranked[:maxWorkspaceSymbols]
	}
	symbols := make([]symbolInformation, 0, len(ranked))
	for _, symbol := range ranked {
		symbols = append(symbols, symbol.symbolInformation)
	}
	return symbols
}

// workspaceSymbolMatchScore matches query case-insensitively as a
// subsequence of name; lower scores rank first: exact, prefix, substring,
// then scattered subsequence.
func workspaceSymbolMatchScore(name string, query string) (int, bool) {
	lowerName := strings.ToLower(name)
	lowerQuery := strings.ToLower(strings.TrimSpace(query))
	switch {
	case lowerQuery == "":
		return 3, true
	case lowerName == lowerQuery:
		return 0, true
	case strings.HasPrefix(lowerName, lowerQuery):
		return 1, true
	case strings.Contains(lowerName, lowerQuery):
		return 2, true
	}
	remaining := []rune(lowerQuery)
	for _, r := range lowerName {
		if len(remaining) > 0 && r == remaining[0] {
			remaining = remaining[1:]
		}
	}
	return 3, len(remaining) == 0
}

// summary reads the selected source snapshot and projects shared compiler facts.
// Content identity, rather than stat metadata, also detects equal-size/timestamp
// edits. Workspace membership and target selection remain their owners' concern.
// Rules: rules/tooling/lsp.md — "Workspace symbols", "Document snapshots".
func (index *workspaceSymbolIndex) summary(path string, overlay sourceOverlay) (workspaceSymbolFile, bool) {
	text, err := lspserver.ReadSource(path, overlay.Sources)
	if err != nil {
		index.declarations.Forget(path, "")
		return workspaceSymbolFile{}, false
	}
	return projectWorkspaceSummary(index.declarations.Summarize(path, string(text))), true
}

// projectWorkspaceSummary converts token coordinates and categories only. No
// declaration walk, name lookup or access classification lives in this adapter.
// Rules: rules/tooling/lsp.md — "Workspace symbols", "Protocol transport and types".
func projectWorkspaceSummary(summary workspace.Summary) workspaceSymbolFile {
	result := workspaceSymbolFile{fingerprint: summary.Fingerprint, module: summary.Module}
	for _, entry := range summary.Entries {
		result.entries = append(result.entries, workspaceSymbolEntry{
			name: entry.Name, kind: declarationSymbolKind(entry.Kind), container: entry.Container,
			accessPrefix: entry.Visibility, rng: tokenRange(summary.Source, entry.Selection),
		})
	}
	return result
}

// workspaceRootsFromInitialize reads the workspace folders, falling back to
// the root URI or root path of older clients.
func workspaceRootsFromInitialize(params initializeParams) []string {
	roots := []string{}
	for _, folder := range params.WorkspaceFolders {
		if path := pathFromURI(folder.URI); path != "" {
			roots = append(roots, normalizedSourcePath(path))
		}
	}
	if len(roots) == 0 {
		if path := pathFromURI(params.RootURI); path != "" {
			roots = append(roots, normalizedSourcePath(path))
		} else if params.RootPath != "" {
			roots = append(roots, normalizedSourcePath(params.RootPath))
		}
	}
	return roots
}

// changedWorkspaceRoots applies a workspace-folder change event.
func changedWorkspaceRoots(roots []string, params didChangeWorkspaceFoldersParams) []string {
	removed := map[string]bool{}
	for _, folder := range params.Event.Removed {
		removed[normalizedSourcePath(pathFromURI(folder.URI))] = true
	}
	updated := []string{}
	seen := map[string]bool{}
	for _, root := range roots {
		if !removed[root] && !seen[root] {
			seen[root] = true
			updated = append(updated, root)
		}
	}
	for _, folder := range params.Event.Added {
		root := normalizedSourcePath(pathFromURI(folder.URI))
		if root != "" && !seen[root] {
			seen[root] = true
			updated = append(updated, root)
		}
	}
	return updated
}

func isCoreSourcePath(path string) bool {
	path = filepath.ToSlash(filepath.Clean(path))
	return strings.Contains(path, "/sec/core/") || strings.HasPrefix(path, "sec/core/")
}
