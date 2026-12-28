package sema

import (
	"path/filepath"
	"strings"

	"sec/internal/lexer"
)

// coreDeclaredMembers names the core source file that owns the declaration of
// a compiler-known member, per receiver. Every member that is absent here is
// compiler-semantic: its signature documents a contract, not a declaration.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — §§ 113C(1)–(3), 113C.2(1)
var coreDeclaredMembers = map[string]string{
	"bool.ToString":        "sec/core/bool.sec",
	"char.ToString":        "sec/core/char.sec",
	"decimal.ToString":     "sec/core/decimal.sec",
	"decimal128.ToString":  "sec/core/decimal128.sec",
	"duration.ToString":    "sec/core/duration.sec",
	"int.ToString":         "sec/core/int.sec",
	"rune.ToString":        "sec/core/rune.sec",
	"string.Concat":        "sec/core/string.sec",
	"string.FromByteArray": "sec/core/string.sec",
	"string.FromRuneArray": "sec/core/string.sec",
	"string.ToByteArray":   "sec/core/string.sec",
	"string.ToCharArray":   "sec/core/string.sec",
	"string.ToRuneArray":   "sec/core/string.sec",
	"string.ToString":      "sec/core/string.sec",
	"uint.ToString":        "sec/core/uint.sec",
}

// compilerKnownDeclarationSource resolves the declaration authority of one
// registry entry for an exact receiver: the owning source file, or "" for a
// compiler-semantic member. A nominal or otherwise derived receiver keeps the
// compiler fallback even when its representation has a core declaration.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — §§ 113C(1)–(3), 113C.2(1), 113C.2(3)
func compilerKnownDeclarationSource(typ Type, member CompilerKnownMember) string {
	if member.Kind == CompilerKnownProperty {
		return ""
	}
	return coreDeclaredMembers[coreDeclaringReceiver(typ, member)+"."+member.Name]
}

// coreDeclaringReceiver names the receiver whose core impl declares a member.
// A named string inherits the conversions of string but not its identity
// ToString: that call is the named type's own fallback.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — §§ 14(2), 52, 113C(3), 113C.2(3)
func coreDeclaringReceiver(typ Type, member CompilerKnownMember) string {
	typ = dereferenceType(typ)
	if !typ.Named && typ.Module == "" {
		return typ.Name
	}
	if typ.Kind == StringType && member.Name != "ToString" {
		return "string"
	}
	return ""
}

// DeclarationAuthorityText states who owns the member's declaration, as
// generated documentation prints it.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — §§ 92, 113C(1), 113C(5)
func (member CompilerKnownMember) DeclarationAuthorityText() string {
	if member.Name == member.ID && strings.HasPrefix(member.ID, "CKM-TOSTRING-") {
		// Only the shared operation identity is known, not its receiver.
		return "decided by the receiver"
	}
	if member.DeclarationSource == "" {
		return "compiler-semantic; there is no Sec source declaration"
	}
	return "Sec source in " + member.DeclarationSource
}

// bindCoreDeclaration makes the core declaration of a source-owned member the
// definition of its use, so navigation reaches the real source.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — §§ 52.1(5), 113C(5)
func (a *Analyzer) bindCoreDeclaration(use lexer.Token, receiver Type, member CompilerKnownMember) {
	if member.DeclarationSource == "" {
		return
	}
	static := member.Kind == CompilerKnownAssociatedFunction
	var declaration *Function
	for _, function := range a.accessibleFunctions(a.functions[coreDeclaringReceiver(receiver, member)+"."+member.Name]) {
		if function.Static != static || len(function.GenericParameters) != 0 || (!static && len(function.Parameters) != 0) ||
			filepath.Base(function.Token.File) != member.DeclarationSource[strings.LastIndex(member.DeclarationSource, "/")+1:] {
			continue
		}
		if declaration != nil {
			return
		}
		found := function
		declaration = &found
	}
	if declaration != nil {
		a.bindDefinition(use, declaration.Token)
	}
}
