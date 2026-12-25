package sourceimports

import (
	"reflect"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/modules"
)

// Linker holds the import facts of one assembled program: the module graph of
// its compilation plan, the unique name each module's declarations get in the
// merged program, and the qualifiers that source files wrote without an
// import.
//
// The compiler and the language server load sources differently (one stops at
// the first error, the other keeps an editor snapshot), but both assemble
// modules through this type, so an import means the same thing in both.
// Rules: rules/projects/modules.md — §§9–12, 14, 15, 17.
type Linker struct {
	graph      *modules.ModuleInstanceGraph
	imports    map[moduleEdge]*ast.ImportStatement
	qualifiers map[modules.ModuleIdentity]string
	taken      map[string]bool
	declared   map[string]map[string]bool // unique qualifier -> declared names
	unimported []UnimportedModule
}

type moduleEdge struct{ from, to modules.ModuleIdentity }

// UnimportedModule is a use of a loaded module through a qualifier that the
// using source file never bound.
type UnimportedModule struct {
	Qualifier string
	Member    string
	Token     lexer.Token
}

// NewLinker starts the assembly of one program for the named compilation
// plan. The modules that its entry sources declare keep their names, and so
// do the core declarations a loader placed there.
func NewLinker(plan string, entry []ast.Statement) *Linker {
	graph, err := modules.NewModuleInstanceGraph(plan)
	if err != nil {
		panic("compiler invariant: " + err.Error())
	}
	linker := &Linker{graph: graph, imports: map[moduleEdge]*ast.ImportStatement{}, qualifiers: map[modules.ModuleIdentity]string{},
		taken: map[string]bool{}, declared: map[string]map[string]bool{}}
	for _, statement := range entry {
		if module, ok := statement.(*ast.ModuleStatement); ok && module != nil {
			linker.taken[module.Path] = true
		}
	}
	return linker
}

// Import adds one resolved import to the module graph. sources are the
// selected files of the imported module. Several files of a module may import
// the same module; they give one edge.
// Rules: rules/projects/modules.md — §§10 (dependency union), 14, 15.
func (linker *Linker) Import(from, to modules.ModuleIdentity, sources []string, imported *ast.ImportStatement) {
	if _, selected := linker.graph.Instance(from); !selected {
		_ = linker.graph.AddModule(from, nil)
	}
	if _, selected := linker.graph.Instance(to); !selected {
		_ = linker.graph.AddModule(to, sources)
	}
	edge := moduleEdge{from, to}
	if _, known := linker.imports[edge]; known {
		return
	}
	token := imported.PathToken
	if linker.graph.AddImport(modules.ImportEdge{From: from, To: to, SourceFile: token.File, Line: token.Line, Column: token.Column}) == nil {
		linker.imports[edge] = imported
	}
}

// Cycle is one import cycle: its closed path, and the import statement that
// makes each step.
type Cycle struct {
	Path    []modules.ModuleIdentity
	Imports []*ast.ImportStatement
}

// Cycles returns one representative cycle for each group of modules that
// import each other, in canonical order.
// Rules: rules/projects/modules.md — §§14, 14.1.
func (linker *Linker) Cycles() []Cycle {
	_, found := linker.graph.TopologicalOrder()
	cycles := make([]Cycle, 0, len(found))
	for _, cycle := range found {
		result := Cycle{Path: cycle.Modules}
		for _, edge := range cycle.Edges {
			result.Imports = append(result.Imports, linker.imports[moduleEdge{edge.From, edge.To}])
		}
		cycles = append(cycles, result)
	}
	return cycles
}

// Loaded returns the unique qualifier of a module that Qualifier has named.
func (linker *Linker) Loaded(module modules.ModuleIdentity) (string, bool) {
	qualifier, ok := linker.qualifiers[module]
	return qualifier, ok
}

// Qualifier returns the unique name that the declarations of a module carry
// in the merged program. It is the declared ModuleName, unless another module
// already has that name or it is reserved for the standard library; then it
// is the canonical import path, which no source qualifier can spell.
// Rules: rules/projects/modules.md — §§11 (modules may share a ModuleName),
// 17 (declaration identity is independent of the short name).
func (linker *Linker) Qualifier(module modules.ModuleIdentity, imported *ast.ImportStatement, reserved bool) string {
	if qualifier, ok := linker.qualifiers[module]; ok {
		return qualifier
	}
	qualifier := imported.ModuleName
	if qualifier == "" || reserved || linker.taken[qualifier] {
		qualifier = strings.ReplaceAll(strings.Trim(strings.TrimSuffix(imported.Path, ".sec"), "/"), ".", "_")
	}
	linker.qualifiers[module], linker.taken[qualifier] = qualifier, true
	return qualifier
}

// Assemble gives one imported module its unique qualifier, both in its
// module declarations and on every declaration and local reference.
// Rules: rules/projects/modules.md — §§5, 17.
func (linker *Linker) Assemble(statements []ast.Statement, qualifier string) {
	QualifyModule(statements, qualifier)
	names := linker.declared[qualifier]
	if names == nil {
		names = map[string]bool{}
		linker.declared[qualifier] = names
	}
	for _, statement := range statements {
		var name *ast.Identifier
		switch statement := statement.(type) {
		case *ast.ModuleStatement:
			if statement != nil {
				statement.Path = qualifier
			}
		case *ast.FunctionDeclaration:
			if statement != nil {
				name = statement.Name
			}
		case *ast.LetStatement:
			if statement != nil {
				name = statement.Name
			}
		default:
			name = declaredTypeName(statement)
		}
		if name != nil {
			names[strings.TrimPrefix(name.Value, qualifier+".")] = true
		}
	}
}

// BindProgram binds the source files of one program. Core declarations merged
// into it form a module of their own, so their names hide none of the
// qualifiers written in the program.
// Rules: rules/projects/modules.md — §§5, 10–12.
func (linker *Linker) BindProgram(program *ast.Program, statements []ast.Statement, bindings map[*ast.ImportStatement]string) {
	var own, core []ast.Statement
	for _, statement := range statements {
		if statement != nil && program.SourceProvenance[statementFile(statement)] == ast.SourceCore {
			core = append(core, statement)
		} else {
			own = append(own, statement)
		}
	}
	linker.Bind(core, bindings)
	linker.Bind(own, bindings)
}

// Bind resolves the import qualifiers written in one module's own source
// files. bindings maps each resolved import to the unique qualifier of its
// module; a binding applies only to the source file that holds the import.
// All bindings of a file are applied at once, so one file's alias can be
// another module's name. Bind must run before Assemble renames the module.
// Rules: rules/projects/modules.md — §§10–12.
func (linker *Linker) Bind(statements []ast.Statement, bindings map[*ast.ImportStatement]string) {
	files := map[string]map[string]string{}
	for imported, qualifier := range bindings {
		imported.ResolvedQualifier = qualifier
		if files[imported.Token.File] == nil {
			files[imported.Token.File] = map[string]string{}
		}
		files[imported.Token.File][LocalQualifier(imported)] = qualifier
	}
	declared := map[string]bool{}
	var unbound []UnimportedModule
	for _, statement := range statements {
		if _, isImport := statement.(*ast.ImportStatement); isImport || statement == nil {
			continue
		}
		file := statementFile(statement)
		// Parameters and locals of a function hide a module only inside it.
		// Other declarations also name members that code elsewhere reaches
		// without a qualifier.
		names := declared
		function, scoped := statement.(*ast.FunctionDeclaration)
		if scoped {
			names = map[string]bool{}
		}
		walk := qualifierWalk{names: files[file], declared: names, visited: map[uintptr]bool{}}
		walk.visit(reflect.ValueOf(statement), false)
		for _, use := range walk.unbound {
			if !scoped || !names[use.Qualifier] {
				unbound = append(unbound, use)
			}
		}
		if scoped && function != nil && function.Name != nil {
			declared[function.Name.Value] = true
		}
	}
	// A name the module itself declares is that declaration, not a module.
	for _, use := range unbound {
		if !declared[use.Qualifier] {
			linker.unimported = append(linker.unimported, use)
		}
	}
}

// Unimported returns the uses that reach a declaration of a loaded module
// without an import in the using file. It is complete once every module is
// loaded.
// Rules: rules/projects/modules.md — §§10 (file-local bindings), 11 (an alias
// replaces the module name), 12 (no re-export).
func (linker *Linker) Unimported() []UnimportedModule {
	var result []UnimportedModule
	for _, use := range linker.unimported {
		if linker.declared[use.Qualifier][use.Member] {
			result = append(result, use)
		}
	}
	return result
}

// LocalQualifier is the file-local binding an import introduces: its alias,
// otherwise the ModuleName that the resolved module declares. An import that
// did not resolve is named by the final segment of its path.
// Rules: rules/projects/modules.md — §§9–11.
func LocalQualifier(imported *ast.ImportStatement) string {
	switch {
	case imported == nil:
		return ""
	case imported.Alias != "":
		return imported.Alias
	case imported.ModuleName != "":
		return imported.ModuleName
	}
	trimmed := strings.Trim(strings.TrimSuffix(imported.Path, ".sec"), "/")
	return trimmed[strings.LastIndex(trimmed, "/")+1:]
}

// statementFile returns the source file of a top-level statement; it is empty
// for a source that was parsed without a file name.
func statementFile(statement ast.Statement) string {
	file := ""
	ast.Visit(statement, func(node any) bool {
		if file != "" {
			return false
		}
		value := reflect.ValueOf(node).Elem()
		if field := value.FieldByName("Token"); field.IsValid() {
			if token, ok := field.Interface().(lexer.Token); ok {
				file = token.File
			}
		}
		return file == ""
	})
	return file
}

var tokenType = reflect.TypeOf(lexer.Token{})

// qualifierWalk rewrites the import qualifiers of one top-level statement and
// collects the names it declares and the qualifiers no import binds.
type qualifierWalk struct {
	names    map[string]string
	declared map[string]bool
	unbound  []UnimportedModule
	visited  map[uintptr]bool
}

// visit distinguishes an identifier used as an expression, which is held
// through an interface, from an identifier that names something, which is held
// through its own pointer type.
func (walk *qualifierWalk) visit(value reflect.Value, expression bool) {
	switch value.Kind() {
	case reflect.Interface:
		if !value.IsNil() {
			walk.visit(value.Elem(), true)
		}
	case reflect.Pointer:
		if value.IsNil() || walk.visited[value.Pointer()] {
			return
		}
		walk.visited[value.Pointer()] = true
		if value.CanInterface() {
			walk.node(value.Interface(), expression)
		}
		walk.visit(value.Elem(), false)
	case reflect.Struct:
		if value.Type() == tokenType {
			return
		}
		for index := 0; index < value.NumField(); index++ {
			if value.Type().Field(index).IsExported() {
				walk.visit(value.Field(index), false)
			}
		}
	case reflect.Slice, reflect.Array:
		for index := 0; index < value.Len(); index++ {
			walk.visit(value.Index(index), false)
		}
	}
}

func (walk *qualifierWalk) node(node any, expression bool) {
	switch node := node.(type) {
	case *ast.Identifier:
		switch {
		case strings.Contains(node.Value, "::"):
		case strings.Contains(node.Value, "."):
			if name := walk.qualified(node.Value, node.Token); name != node.Value {
				setIdentifier(node, name)
			}
		case expression:
			if to, ok := walk.names[node.Value]; ok && to != node.Value {
				setIdentifier(node, to)
			}
		default:
			walk.declared[node.Value] = true
		}
	case *ast.CallExpression:
		walk.name(node.Function)
	case *ast.MemberExpression:
		walk.name(node.Property)
		if object, ok := node.Object.(*ast.Identifier); ok && node.Property != nil && !strings.Contains(object.Value, ".") {
			if _, bound := walk.names[object.Value]; !bound {
				walk.unbound = append(walk.unbound, UnimportedModule{Qualifier: object.Value, Member: node.Property.Value, Token: object.Token})
			}
		}
	case *ast.StructLiteralField:
		walk.name(node.Name)
	case *ast.MatchFieldPattern:
		walk.name(node.Field)
	case *ast.TypeReference:
		token := node.Token
		if node.ReferentToken.Line != 0 {
			token = node.ReferentToken
		}
		node.Name = walk.qualified(node.Name, token)
	case *ast.MatchPattern:
		node.Name = walk.qualified(node.Name, node.Token)
	case *ast.UnitExpression:
		if node.Kind == ast.UnitExpressionName {
			node.Name = walk.qualified(node.Name, node.Token)
		}
	}
}

// name handles an identifier that selects a member or a callee. It declares
// nothing, and only a qualified spelling can hold an import qualifier.
func (walk *qualifierWalk) name(identifier *ast.Identifier) {
	if identifier == nil {
		return
	}
	walk.visited[reflect.ValueOf(identifier).Pointer()] = true
	if strings.Contains(identifier.Value, ".") {
		walk.node(identifier, false)
	}
}

// qualified replaces the first segment of a dotted name through the file's
// bindings, or records it as unbound.
func (walk *qualifierWalk) qualified(name string, token lexer.Token) string {
	qualifier, member, dotted := strings.Cut(name, ".")
	if !dotted || strings.Contains(name, "::") {
		return name
	}
	if to, ok := walk.names[qualifier]; ok {
		return to + "." + member
	}
	member, _, _ = strings.Cut(member, ".")
	walk.unbound = append(walk.unbound, UnimportedModule{Qualifier: qualifier, Member: member, Token: token})
	return name
}
