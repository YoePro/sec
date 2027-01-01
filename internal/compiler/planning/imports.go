// Package planning builds the compilation plan and the module graph of one
// analysis. The commands and the language server use it alike and supply only
// where sources come from and how problems are shown.
// Rules: rules/compiler/compiler_pipeline.md — § 26; rules/tooling/lsp.md —
// "Shared compiler workspace", "Target-aware analysis".
package planning

import (
	"path/filepath"
	"slices"
	"strings"

	"sec/internal/ast"
	"sec/internal/modules"
	platformtarget "sec/internal/platform/target"
	"sec/internal/project"
	"sec/internal/sema"
	"sec/internal/sourceimports"
)

// Imports loads the modules that a program imports, for one target.
type Imports struct {
	Target platformtarget.Target
	// Selection is the plan's source selection. An import that it excludes is
	// not loaded, and a file that it excludes is parsed only for its syntax.
	// Without one, only the platform of Target selects.
	Selection sema.SourceSelection
	// Sources are the entry source files; the first one's directory is the
	// anonymous root of sources outside a Project (modules.md § 2.2).
	Sources []string
	// Document is the source open in an editor. Its text may be newer than its
	// file, or have no file yet. Commands leave it empty.
	Document string
	// Read returns the current text of a file and Parse its syntax tree; the
	// tree belongs to the caller of Parse.
	Read  func(path string) ([]byte, error)
	Parse func(path string) (*ast.Program, bool)
	// Unsaved returns sources of the module that holds files and that exist
	// only in the editor. May be nil.
	Unsaved func(files []string) []string
	// Layout checks the source layout of a program before its imports load.
	Layout func(program *ast.Program, sources []string) []sema.Error
	// Mode is the compilation mode of the plan that importer belongs to.
	Mode func(importer string) sema.CompilationMode
	// Take is told the files of each module that an import loads. An input
	// statement from one of them leaves the entry program and goes in removed,
	// so each file enters once. May be nil.
	Take func(files []string, removed map[ast.Statement]bool)
	// Resolved observes each active, canonically resolved import. It includes
	// transitive imports and excludes inactive source; it does not select tests.
	// Rules: rules/tooling/cli.md §12.3.2; rules/projects/modules.md §§9–14.
	Resolved func(modules.ModuleIdentity)
	// StopAtFirst ends loading at the first import with a problem; a command
	// would otherwise report everything after it against missing declarations.
	StopAtFirst bool

	linker   *sourceimports.Linker
	resolver *project.SourceModuleResolver
	removed  map[ast.Statement]bool
	seen     map[string]bool
}

// Load appends the modules that program imports, directly or not, and binds the
// qualifiers of every source file. It returns the problems with the imports.
// Rules: rules/projects/modules.md — §§ 3, 8–14; rules/projects/projects.md — § 16.
func (imports *Imports) Load(program *ast.Program) []sema.Error {
	entry := "."
	if len(imports.Sources) != 0 {
		entry = filepath.Dir(imports.Sources[0])
	}
	if imports.Selection.Target == nil {
		imports.Selection, _ = Request{Platform: imports.Target}.SourceSelection()
	}
	imports.linker = sourceimports.NewLinker(imports.Target.String(), program.Statements)
	imports.resolver = project.NewSourceModuleResolver(project.CompilerSourceRootFor(imports.Sources...), entry)
	imports.removed, imports.seen = map[ast.Statement]bool{}, map[string]bool{}
	issues := imports.load(program, nil, imports.Sources)
	if len(issues) != 0 && imports.StopAtFirst {
		return issues
	}
	cycles := sema.WithImportFacts(sema.ImportCycleIssues(cyclesFrom(imports.linker.Cycles(), imports.Document)), imports.Target.String(), nil)
	if len(cycles) != 0 {
		return append(issues, cycles...)
	}
	return append(issues, sema.UnimportedModuleIssues(imports.linker.Unimported())...)
}

// load binds each source file's own imports and appends the imported modules
// to program. module identifies the imported module that program holds; it is
// nil for the entry sources, where each file names its own.
// Rules: rules/projects/projects.md — § 15; rules/projects/modules.md — §§ 9–14;
// rules/tooling/testing.md — §§ 4.3, 25, 28.4 (production dependencies only).
func (imports *Imports) load(program *ast.Program, module *modules.ModuleIdentity, sources []string) []sema.Error {
	issues := imports.Layout(program, sources)
	if len(issues) != 0 {
		return issues
	}
	own := append([]ast.Statement{}, program.Statements...)
	identities := map[[2]string]*ast.ImportStatement{}
	bindings := map[*ast.ImportStatement]string{}
	active := imports.Selection.Active(program)
	for _, statement := range own {
		imported, ok := statement.(*ast.ImportStatement)
		if !ok || imported == nil || imports.removed[statement] || !active(statement) || modules.ValidateImportPath(imported.Path) != nil {
			continue
		}
		files, identity, owned, problems := imports.resolve(program, module, imported, sources, identities)
		if len(problems) != 0 {
			issues = append(issues, problems...)
			if imports.StopAtFirst {
				return issues
			}
			continue
		}
		if imports.Take != nil {
			imports.Take(files, imports.removed)
		}
		if imports.Resolved != nil {
			imports.Resolved(identity)
		}
		imports.linker.Import(imports.importer(module, imported), identity, files, imported)
		if qualifier, loaded := imports.linker.Loaded(identity); loaded {
			bindings[imported] = qualifier
			continue
		}
		reserved := false
		if !owned {
			_, reserved = imports.resolver.CompilerImportSources(imported.ModuleName)
		}
		qualifier := imports.linker.Qualifier(identity, imported, reserved)
		bindings[imported] = qualifier
		loaded := &ast.Program{}
		for _, file := range files {
			if imports.seen[file] {
				continue
			}
			imports.seen[file] = true
			source, ok := imports.Parse(file)
			if !ok {
				issues = append(issues, imports.facts(&identity, sema.UnresolvedSourceImport(imported))...)
				if imports.StopAtFirst {
					return issues
				}
				continue
			}
			loaded.Statements = append(loaded.Statements, source.Statements...)
			loaded.RecoveredSyntax = append(loaded.RecoveredSyntax, source.RecoveredSyntax...)
		}
		declarations := append([]ast.Statement{}, loaded.Statements...)
		// The imported module's own files come first; the importing sources
		// keep the entry directory available to nested imports, independent of
		// the working directory.
		nested := imports.load(loaded, &identity, append(append([]string{}, files...), sources...))
		if issues = append(issues, nested...); len(nested) != 0 && imports.StopAtFirst {
			return issues
		}
		imports.linker.Assemble(declarations, qualifier)
		program.Statements = append(program.Statements, loaded.Statements...)
		program.RecoveredSyntax = append(program.RecoveredSyntax, loaded.RecoveredSyntax...)
	}
	kept := own[:0]
	for _, statement := range own {
		if !imports.removed[statement] {
			kept = append(kept, statement)
		}
	}
	imports.linker.BindProgram(program, kept, bindings)
	return issues
}

// resolve finds the module of one import and its files for the target. owned
// reports a module of the compiler's own source tree.
// Rules: rules/projects/modules.md — §§ 3, 8–9, 14, 21;
// rules/platform/platform_model.md — § 22; rules/tooling/testing.md — §§ 8.1, 25.2.
func (imports *Imports) resolve(program *ast.Program, module *modules.ModuleIdentity, imported *ast.ImportStatement, sources []string, identities map[[2]string]*ast.ImportStatement) (files []string, identity modules.ModuleIdentity, owned bool, problems []sema.Error) {
	files, owned = project.ImportSources(imported.Path, sources...)
	if imports.Unsaved != nil && !owned && len(files) != 0 {
		files = append(files, imports.Unsaved(files)...)
		slices.Sort(files)
	}
	files = slices.DeleteFunc(files, func(file string) bool { return strings.HasSuffix(file, "_test.sec") })
	if len(files) == 0 {
		return nil, identity, owned, imports.facts(nil, sema.UnresolvedSourceImport(imported))
	}
	identity, known := imports.resolver.ImportedModuleIdentity(imported.Path, files)
	var resolved *modules.ModuleIdentity
	if known {
		resolved = &identity
	}
	files, excluded := sourceimports.TargetSources(files, imports.Target, imports.Read, imports.Selection.FileActive)
	for _, file := range excluded {
		if !imports.seen[file] {
			imports.seen[file] = true
			imports.Parse(file) // an excluded file still reports its syntax errors
		}
	}
	if len(files) == 0 {
		return nil, identity, owned, imports.facts(resolved, sema.ImportWithoutTargetSource(imported, imports.Target.String()))
	}
	if problems = sema.ImportedModuleConflicts(imported, files, owned, imports.Read); len(problems) != 0 {
		return nil, identity, owned, imports.facts(resolved, problems...)
	}
	document, declared := "", ""
	if module == nil && imports.Document != "" {
		document, declared = imports.Document, declaredModule(program)
	}
	if problems = sema.ImportIdentityIssues(imported, document, declared, files, identities); len(problems) != 0 {
		return nil, identity, owned, imports.facts(resolved, problems...)
	}
	importer := imported.Token.File
	if importer == "" {
		importer = document
	}
	if problems = sema.TestOnlyImportIssues(imported, document, files, imports.Mode(importer)); len(problems) != 0 {
		return nil, identity, owned, imports.facts(resolved, problems...)
	}
	if !known {
		return nil, identity, owned, imports.facts(nil, sema.UnresolvedSourceImport(imported))
	}
	return files, identity, owned, nil
}

// importer identifies the module whose source holds the import.
// Rules: rules/projects/modules.md — §§ 2.2, 14.
func (imports *Imports) importer(module *modules.ModuleIdentity, imported *ast.ImportStatement) modules.ModuleIdentity {
	if module != nil {
		return *module
	}
	file := imported.Token.File
	if file == "" {
		file = imports.Document
	}
	identity, _ := imports.resolver.ModuleIdentity(file)
	return identity
}

// facts adds the plan and the resolved module to diagnostics about an import.
// Rules: rules/projects/modules.md — § 21.
func (imports *Imports) facts(identity *modules.ModuleIdentity, issues ...sema.Error) []sema.Error {
	return sema.WithImportFacts(issues, imports.Target.String(), identity)
}

// declaredModule is the module that a program's first source file declares.
// Rules: rules/projects/modules.md — § 4.
func declaredModule(program *ast.Program) string {
	for _, statement := range program.Statements {
		if module, ok := statement.(*ast.ModuleStatement); ok && module != nil {
			return module.Path
		}
	}
	return ""
}

// cyclesFrom starts each import cycle that passes through document at the
// import written there, so an open document shows its own part of it.
// Rules: rules/projects/modules.md — §§ 14, 14.1; rules/tooling/lsp.md — Diagnostics.
func cyclesFrom(cycles []sourceimports.Cycle, document string) []sourceimports.Cycle {
	if document == "" {
		return cycles
	}
	document = absolutePath(document)
	for index, cycle := range cycles {
		first := slices.IndexFunc(cycle.Imports, func(imported *ast.ImportStatement) bool {
			return imported != nil && absolutePath(imported.PathToken.File) == document
		})
		if first <= 0 || len(cycle.Path) != len(cycle.Imports)+1 {
			continue
		}
		steps := cycle.Path[:len(cycle.Imports)]
		path := append(slices.Clone(steps[first:]), steps[:first]...)
		cycles[index] = sourceimports.Cycle{
			Path:    append(path, path[0]),
			Imports: append(slices.Clone(cycle.Imports[first:]), cycle.Imports[:first]...),
		}
	}
	return cycles
}

// absolutePath makes spellings of one path equal.
// Rules: rules/projects/modules.md — § 9.
func absolutePath(path string) string {
	if absolute, err := filepath.Abs(path); err == nil {
		path = absolute
	}
	return filepath.Clean(path)
}
