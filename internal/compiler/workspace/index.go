package workspace

import (
	"crypto/sha256"
	"fmt"
	"sync"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// Kind describes a source declaration, independently of any editor protocol.
type Kind string

const (
	Union        Kind = "union"
	UnionMember  Kind = "union-member"
	Destructor   Kind = "destructor"
	BindingGroup Kind = "binding-group"
	Module       Kind = "module"
	Impl         Kind = "impl"
	Type         Kind = "type"
	Struct       Kind = "struct"
	Enum         Kind = "enum"
	EnumMember   Kind = "enum-member"
	Interface    Kind = "interface"
	Function     Kind = "function"
	Method       Kind = "method"
	Property     Kind = "property"
	Field        Kind = "field"
	Initializer  Kind = "initializer"
	Variable     Kind = "variable"
	Unit         Kind = "unit"
	Event        Kind = "event"
	Alias        Kind = "alias"
)

// Declaration is a detached outline of parser-owned declaration boundaries.
// Tokens retain scalar source coordinates; clients choose their position encoding.
// ImplTarget describes lexical containment, not semantic name resolution.
type Declaration struct {
	Name, Detail string
	Kind         Kind
	Selection    lexer.Token
	RangeTokens  []lexer.Token
	Children     []Declaration
	ImplTarget   string
	Extension    bool
}

// Entry identifies one searchable declaration within a source fingerprint.
// Visibility is the source visibility prefix; no editor context is applied here.
type Entry struct {
	Name, Container, Visibility string
	Kind                        Kind
	Selection                   lexer.Token
}

// Summary contains syntax inventory only. Target selection, name resolution and
// generated/dependency provenance must come from their canonical compiler owners.
// Source is immutable text needed for source-coordinate projection by clients.
type Summary struct {
	Source, Fingerprint, Module string
	Outline                     []Declaration
	Entries                     []Entry
}

// DeclarationIndex owns content-keyed per-source summaries. Its zero value is
// usable. Callers supply selected source snapshots, including unsaved overlays;
// it performs no filesystem discovery, module resolution or target selection.
// No mutable AST or cached slice escapes the index.
// Rules: rules/tooling/lsp.md — §4.2(5), §5.1(1), §5.3(1–4), "Workspace symbols".
type DeclarationIndex struct {
	mu    sync.Mutex
	files map[string]Summary
}

// Summarize returns detached facts for exactly path and source. Content equality
// is checked as well as SHA-256 identity. Serializing cold builds coalesces
// concurrent requests; identical content never needs to be reparsed.
// Rules: rules/tooling/lsp.md — "Shared compiler workspace", "Document snapshots".
func (index *DeclarationIndex) Summarize(path, source string) Summary {
	fingerprint := fmt.Sprintf("%x", sha256.Sum256([]byte(source)))
	index.mu.Lock()
	defer index.mu.Unlock()
	if index.files == nil {
		index.files = make(map[string]Summary)
	}
	summary, ok := index.files[path]
	if !ok || summary.Fingerprint != fingerprint || summary.Source != source {
		program := parser.New(lexer.NewWithFile(source, path)).Parse().Program
		summary = summarizeProgram(program)
		summary.Source, summary.Fingerprint = source, fingerprint
		index.files[path] = summary
	}
	return cloneSummary(summary)
}

// Lookup returns only an already indexed source, without parsing or I/O.
// Rules: rules/tooling/lsp.md — "Workspace symbols", "Document snapshots".
func (index *DeclarationIndex) Lookup(path string) (Summary, bool) {
	index.mu.Lock()
	defer index.mu.Unlock()
	summary, ok := index.files[path]
	return cloneSummary(summary), ok
}

// Forget removes an obsolete snapshot without invalidating a newer concurrent
// replacement. An empty fingerprint unconditionally removes the source.
// Rules: rules/tooling/lsp.md — §5.3(3), "Document snapshots".
func (index *DeclarationIndex) Forget(path, fingerprint string) {
	index.mu.Lock()
	defer index.mu.Unlock()
	if cached, ok := index.files[path]; ok && (fingerprint == "" || cached.Fingerprint == fingerprint) {
		delete(index.files, path)
	}
}

// summarizeProgram extracts one outline and its flat declaration inventory.
// Recovery remains parser-owned. No second compiler or name resolver is used.
// Rules: rules/tooling/lsp.md — "Document symbols", "Workspace symbols";
// rules/declarations/impl.md — §§4–5; rules/foundations/names_scopes_visibility.md — §12.
func summarizeProgram(program *ast.Program) Summary {
	summary := Summary{Outline: []Declaration{}}
	if program == nil {
		return summary
	}
	for _, statement := range program.Statements {
		if module, ok := statement.(*ast.ModuleStatement); ok && module != nil {
			summary.Module = module.Path
			break
		}
	}
	for _, statement := range program.Statements {
		if declaration, ok := DeclarationOf(statement); ok {
			summary.Outline = append(summary.Outline, declaration)
		}
	}
	add := func(declaration Declaration, container, visibility string) {
		summary.Entries = append(summary.Entries, Entry{Name: declaration.Name, Kind: declaration.Kind,
			Selection: declaration.Selection, Container: container, Visibility: visibility})
	}
	var members func([]Declaration, string)
	members = func(children []Declaration, container string) {
		for _, child := range children {
			if child.Name == "init" || child.Name == "free" {
				continue
			}
			add(child, container, visibilityPrefix(child.Name))
			members(child.Children, child.Name)
		}
	}
	for _, declaration := range summary.Outline {
		switch {
		case declaration.Kind == Module:
			continue
		case declaration.ImplTarget != "":
			if declaration.Extension {
				add(declaration, summary.Module, targetVisibility(declaration.ImplTarget))
			}
			members(declaration.Children, declaration.ImplTarget)
		case declaration.Kind == BindingGroup:
			members(declaration.Children, summary.Module)
		default:
			add(declaration, summary.Module, visibilityPrefix(declaration.Name))
			members(declaration.Children, declaration.Name)
		}
	}
	return summary
}

// cloneSummary isolates every mutable slice, including nested declaration spans.
// Rules: rules/tooling/lsp.md — §5.3 "Snapshots".
func cloneSummary(summary Summary) Summary {
	summary.Entries = append([]Entry(nil), summary.Entries...)
	summary.Outline = cloneDeclarations(summary.Outline)
	return summary
}

// cloneDeclarations detaches recursively nested outline facts from the cache.
// Rules: rules/tooling/lsp.md — §5.3 "Snapshots".
func cloneDeclarations(declarations []Declaration) []Declaration {
	if declarations == nil {
		return nil
	}
	result := make([]Declaration, len(declarations))
	for i, declaration := range declarations {
		declaration.RangeTokens = append([]lexer.Token(nil), declaration.RangeTokens...)
		declaration.Children = cloneDeclarations(declaration.Children)
		result[i] = declaration
	}
	return result
}
