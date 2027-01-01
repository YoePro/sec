package server

import (
	"os"
	"path/filepath"
	"sort"

	"sec/internal/ast"
)

// SourceOverlay is an immutable compiler-input view for open documents. Keys
// are normalized filesystem paths and values are unsaved source snapshots.
type SourceOverlay map[string]string

func NormalizeSourcePath(path string) string {
	if path == "" {
		return ""
	}
	if absolute, err := filepath.Abs(path); err == nil {
		path = absolute
	}
	return filepath.Clean(path)
}

func ReadSource(path string, overlay SourceOverlay) ([]byte, error) {
	if text, ok := overlay[NormalizeSourcePath(path)]; ok {
		return []byte(text), nil
	}
	return os.ReadFile(path)
}

// ParseSource runs the canonical compiler lexer/parser over an overlay or the
// on-disk source. Recoverable siblings retain their valid declarations; their
// own document analysis remains responsible for recovery diagnostics. Content-keyed
// syntax is shared across requests; every result owns a detached AST before
// module assembly, import qualification or trusted-provenance marking.
// Rules: rules/projects/modules.md — "Source directory and module membership";
// rules/compiler/parser_recovery.md — "Recovery goals".
func ParseSource(path string, overlay SourceOverlay) (*ast.Program, bool) {
	data, err := ReadSource(path, overlay)
	if err != nil {
		return nil, false
	}
	return sharedSourceParses.parse(path, string(data))
}

// AssembleModuleForTarget replaces the active single-file statement list with
// the deterministic set of recoverable sibling files declaring the same module.
// Files that the plan's source selection excludes are left out, so the same
// declaration in platform-specific files of one module does not collide; they
// stay in ExcludedSources to explain a missing declaration. The caller gives
// the selection; the host is never assumed here.
//
// Rules:
//   - rules/projects/modules.md — "Source directory and module membership"
//   - rules/platform/platform_model.md — source selection by target
//   - rules/foundations/attributes.md — §§ 13, 31, 79
func AssembleModuleForTarget(active *ast.Program, sourceFile string, overlay SourceOverlay, fileActive func(*ast.Program) bool) {
	module := ProgramModule(active)
	if active == nil || module == "" || filepath.Ext(sourceFile) != ".sec" {
		return
	}
	matches, err := filepath.Glob(filepath.Join(filepath.Dir(sourceFile), "*.sec"))
	if err != nil {
		return
	}
	seen := make(map[string]bool, len(matches))
	for _, match := range matches {
		seen[NormalizeSourcePath(match)] = true
	}
	sourceDir := NormalizeSourcePath(filepath.Dir(sourceFile))
	for path := range overlay {
		normalized := NormalizeSourcePath(path)
		if filepath.Ext(normalized) != ".sec" || NormalizeSourcePath(filepath.Dir(normalized)) != sourceDir || seen[normalized] {
			continue
		}
		seen[normalized] = true
		matches = append(matches, normalized)
	}
	activePath := NormalizeSourcePath(sourceFile)
	seenActive := false
	sort.Strings(matches)
	statements := make([]ast.Statement, 0, len(active.Statements))
	for _, match := range matches {
		if NormalizeSourcePath(match) == activePath {
			statements = append(statements, active.Statements...)
			seenActive = true
			continue
		}
		sibling, ok := ParseSource(match, overlay)
		if !ok || ProgramModule(sibling) != module {
			continue
		}
		if !fileActive(sibling) {
			active.ExcludedSources = append(active.ExcludedSources, sibling.Statements...)
			continue
		}
		statements = append(statements, sibling.Statements...)
		active.RecoveredSyntax = append(active.RecoveredSyntax, sibling.RecoveredSyntax...)
	}
	if !seenActive {
		statements = append(statements, active.Statements...)
	}
	active.Statements = statements
}

func ProgramModule(program *ast.Program) string {
	if program == nil {
		return ""
	}
	for _, statement := range program.Statements {
		if module, ok := statement.(*ast.ModuleStatement); ok && module != nil {
			return module.Path
		}
	}
	return ""
}
