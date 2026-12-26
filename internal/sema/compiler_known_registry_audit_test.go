package sema

import (
	"os"
	"sort"
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestCompilerKnownRegistryDeclarationsAreCanonical audits every
// compiler-known member and function: each states its rulebook and a signature
// that either parses as an ordinary Sec declaration or is marked compiler-only.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — § 92
//   - rules/library/core-library.md — § 18.3
func TestCompilerKnownRegistryDeclarationsAreCanonical(t *testing.T) {
	// Contextual functions have no fixed parameter list, and thread members
	// belong to the later concurrency phase.
	withoutSignature := map[string]bool{"CKF-LEN": true, "CKF-FILL": true, "CKM-THREAD-START": true, "CKM-THREAD-OBSERVE": true}
	seen := map[string]bool{}
	check := func(id, signature string) {
		if seen[id+signature] {
			return
		}
		seen[id+signature] = true
		if signature == "" {
			if !withoutSignature[id] {
				t.Errorf("%s has no signature", id)
			}
			return
		}
		if compilerOnlySpelling(signature) {
			return
		}
		body := " {}"
		if strings.Contains(signature, "property ") {
			signature, _, _ = strings.Cut(signature, "{")
			body = " { get { return 0 } }"
		}
		for _, overload := range compilerKnownOverloads(signature) {
			source := "module sample\n\nimpl Sample {\n    " + overload + body + "\n}\n"
			p := parser.New(lexer.NewWithFile(source, "registry.sec"))
			p.ParseProgram()
			if len(p.Errors()) > 0 {
				t.Errorf("%s signature %q is not a Sec declaration: %v", id, overload, p.Errors()[0])
			}
		}
	}
	checkRule := func(id, rule string) {
		path, _, _ := strings.Cut(rule, " ")
		if _, err := os.Stat("../../" + path); path == "" || err != nil {
			t.Errorf("%s names no existing rulebook: %q", id, rule)
		}
	}

	builtins := builtinTypes()
	names := make([]string, 0, len(builtins))
	for name := range builtins {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		typ := builtins[name]
		switch name {
		case "list", "set", "RawPtr", "Option":
			typ.TypeArgs = []Type{builtins["int"]}
		case "map", "Result":
			typ.TypeArgs = []Type{builtins["int"], builtins["string"]}
		}
		for _, typeLevel := range []bool{false, true} {
			for _, member := range CompilerKnownMembersForType(typ, typeLevel) {
				check(member.ID, member.DisplayFacts().Signature)
				checkRule(member.ID, withSyntheticMetadata(member).Rule)
			}
		}
	}
	for id, info := range compilerKnownSyntheticCatalog {
		check(id, info.Signature)
		checkRule(id, info.Rule)
	}
	for _, function := range CompilerKnownFunctions() {
		check(function.ID, function.DisplayFacts().Signature)
	}
	if len(seen) < 100 {
		t.Fatalf("audited only %d registry entries", len(seen))
	}
}

// TestCompilerKnownSyntheticDefinitionSpellsOverloads renders an optional
// trailing parameter as two overloads and marks registry-only notation.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — § 92
func TestCompilerKnownSyntheticDefinitionSpellsOverloads(t *testing.T) {
	decimal := builtinType("decimal")
	members := map[string]CompilerKnownMember{}
	for _, typeLevel := range []bool{false, true} {
		for _, member := range CompilerKnownMembersForType(decimal, typeLevel) {
			members[member.Name] = member
		}
	}
	text := CompilerKnownSyntheticDefinition(members["RoundTo"])
	want := "\nfn RoundTo(scale: int32) Result[decimal, PrecisionError]\nfn RoundTo(scale: int32, mode: RoundingMode) Result[decimal, PrecisionError]\n"
	if !strings.HasSuffix(text, want) {
		t.Errorf("RoundTo overloads:\n%s", text)
	}
	if text := CompilerKnownSyntheticDefinition(members["Unit"]); !strings.Contains(text, "// Spelling: compiler-only") {
		t.Errorf("Unit is not marked compiler-only:\n%s", text)
	}
}
