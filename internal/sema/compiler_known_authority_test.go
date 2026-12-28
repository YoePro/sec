package sema

import (
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// coreImplMembers parses sec/core and returns every callable that an impl of a
// plain type declares, as "receiver.Name" to its declarations.
func coreImplMembers(t *testing.T) map[string][]*ast.FunctionDeclaration {
	t.Helper()
	files, err := filepath.Glob("../../sec/core/*.sec")
	if err != nil || len(files) < 20 {
		t.Fatalf("core sources: %d files, %v", len(files), err)
	}
	members := map[string][]*ast.FunctionDeclaration{}
	for _, file := range files {
		// Generated tables hold no impl.
		if strings.HasSuffix(file, "_generated.sec") {
			continue
		}
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		name := "sec/core/" + filepath.Base(file)
		program := parser.New(lexer.NewWithFile(string(source), name)).ParseProgram()
		for _, statement := range program.Statements {
			impl, ok := statement.(*ast.ImplStatement)
			if !ok || impl.Target == nil {
				continue
			}
			for _, member := range impl.Members {
				if method, ok := member.(*ast.FunctionDeclaration); ok && method.Name != nil {
					key := impl.Target.Name + "." + method.Name.Value
					members[key] = append(members[key], method)
				}
			}
		}
	}
	return members
}

// TestCompilerKnownDeclarationAuthorityMatchesCore audits the declaration
// authority of every registry entry against sec/core: a source-owned member has
// exactly one declaration, in the file the registry names, and a
// compiler-semantic member has no competing declaration of the same call.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — §§ 113C(1)–(5), 113C.2
func TestCompilerKnownDeclarationAuthorityMatchesCore(t *testing.T) {
	core := coreImplMembers(t)
	matching := func(key string, member CompilerKnownMember) []*ast.FunctionDeclaration {
		var found []*ast.FunctionDeclaration
		for _, method := range core[key] {
			if method.Static == (member.Kind == CompilerKnownAssociatedFunction) && (method.Static || len(method.Parameters) == 0) {
				found = append(found, method)
			}
		}
		return found
	}
	builtins := builtinTypes()
	used := map[string]bool{}
	for name, typ := range builtins {
		switch name {
		case "list", "set", "RawPtr", "Option":
			typ.TypeArgs = []Type{builtins["int"]}
		case "map", "Result":
			typ.TypeArgs = []Type{builtins["int"], builtins["string"]}
		}
		for _, typeLevel := range []bool{false, true} {
			for _, member := range CompilerKnownMembersForType(typ, typeLevel) {
				key := name + "." + member.Name
				declared := matching(key, member)
				text := CompilerKnownSyntheticDefinition(member)
				if member.DeclarationSource == "" {
					if len(declared) != 0 && member.Kind != CompilerKnownProperty {
						t.Errorf("%s (%s) is compiler-semantic, but %s declares it", key, member.ID, declared[0].Name.Token.File)
					}
					if !strings.Contains(text, "// Authority:  compiler-semantic") {
						t.Errorf("%s states no compiler authority:\n%s", key, text)
					}
					continue
				}
				used[key] = true
				if !strings.Contains(text, "// Authority:  Sec source in "+member.DeclarationSource) {
					t.Errorf("%s does not name its source:\n%s", key, text)
				}
				if len(declared) != 1 || declared[0].Name.Token.File != member.DeclarationSource {
					t.Errorf("%s: %d declarations, want one in %s", key, len(declared), member.DeclarationSource)
				}
			}
		}
	}
	var unused []string
	for key := range coreDeclaredMembers {
		if !used[key] {
			unused = append(unused, key)
		}
	}
	sort.Strings(unused)
	if len(unused) != 0 {
		t.Errorf("source-owned entries without a registry member: %v", unused)
	}
}

// TestCompilerKnownAuthorityIsPerReceiver keeps equal spellings apart: the
// class follows the exact receiver, never the member name.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — §§ 113C(3), 113C.1–113C.6
func TestCompilerKnownAuthorityIsPerReceiver(t *testing.T) {
	nominal := builtinType("int")
	nominal.Name, nominal.Named, nominal.Module = "Meter", true, "main"
	array := func(element string) Type { return NewDynamicArrayType(builtinType(element)) }
	list := builtinType("list")
	list.TypeArgs = []Type{builtinType("int")}
	raw := builtinType("RawPtr")
	raw.TypeArgs = []Type{builtinType("byte")}
	for _, test := range []struct {
		receiver Type
		static   bool
		name     string
		source   string
	}{
		{builtinType("int"), false, "ToString", "sec/core/int.sec"},
		{builtinType("int32"), false, "ToString", ""},
		{builtinType("float"), false, "ToString", ""},
		{nominal, false, "ToString", ""},
		{builtinType("string"), false, "ToString", "sec/core/string.sec"},
		{array("byte"), false, "ToString", ""},
		{array("char"), false, "ToString", ""},
		{array("rune"), false, "ToString", ""},
		{builtinType("StringView"), false, "ToString", ""},
		{builtinType("string"), false, "Len", ""},
		{builtinType("string"), false, "SizeOf", ""},
		{builtinType("string"), false, "Ptr", ""},
		{list, false, "IsEmpty", ""},
		{list, false, "Capacity", ""},
		{list, false, "Reserve", ""},
		{list, true, "WithCapacity", ""},
		{list, false, "Append", ""},
		{builtinType("int"), true, "Min", ""},
		{builtinType("int"), true, "Bits", ""},
		{builtinType("int"), true, "Unit", ""},
		{builtinType("float64"), true, "NaN", ""},
		{builtinType("float64"), false, "Clamp", ""},
		{builtinType("decimal"), false, "Scale", ""},
		{raw, false, "AddBytes", ""},
		{raw, false, "AsRefMut", ""},
		{raw, false, "VolatileRead", ""},
		{builtinType("Arena"), true, "Growable", ""},
		{builtinType("Arena"), false, "HasResetHeadroom", ""},
		{builtinType("Arena"), false, "NewOwner", ""},
		{builtinType("Arena"), false, "PrepareOwner", ""},
		{builtinType("Arena"), false, "AbandonPrepared", ""},
	} {
		member, ok := compilerKnownMember(test.receiver, test.name, test.static)
		if !ok {
			t.Errorf("%s.%s is not registered", typeDisplayName(test.receiver), test.name)
			continue
		}
		if member.DeclarationSource != test.source {
			t.Errorf("%s.%s source = %q, want %q", typeDisplayName(test.receiver), test.name, member.DeclarationSource, test.source)
		}
	}
	// Equal spelling grants no availability (§ 113C(3)).
	for _, absent := range []struct {
		receiver Type
		static   bool
		name     string
	}{
		{builtinType("string"), false, "IsEmpty"}, {builtinType("string"), true, "FromCharArray"},
		{array("int"), false, "Capacity"}, {array("int"), false, "Reserve"}, {array("int"), true, "WithCapacity"},
		{NewFixedArrayType(builtinType("int"), big.NewInt(3)), false, "Capacity"},
		{builtinType("decimal"), true, "Scale"}, {builtinType("int"), false, "Bits"},
		{builtinType("bool"), true, "Min"}, {builtinType("int"), true, "NaN"},
	} {
		if member, ok := compilerKnownMember(absent.receiver, absent.name, absent.static); ok {
			t.Errorf("%s.%s is registered as %s", typeDisplayName(absent.receiver), absent.name, member.ID)
		}
	}
}
