package sema

import (
	"math/big"
	"slices"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/platform/assembly"
)

// ResolvedAsmSymbol is the declaration behind one symbol alias: a function or
// static storage, never both.
// Rules: rules/platform/inline_assembly.md — § 158.2.
type ResolvedAsmSymbol struct {
	Name     string
	Token    lexer.Token
	Function *Function
	Static   *ResolvedStatic
}

// ResolvedAsmImmediate is the compile-time value of an imm operand.
// Rules: rules/platform/inline_assembly.md — § 158.7.
type ResolvedAsmImmediate struct {
	Name  string
	Value *big.Int
}

// asmClaim is one trusted effect attribute of an asm that calls declared
// functions. Their known effects are compared with it when the call graph is
// complete.
type asmClaim struct {
	attribute *ast.Attribute
	callees   []Function
}

// asmContractError reports a section that is wrong in itself.
// Rules: rules/platform/inline_assembly.md — §§ 157(5), 158.
func (a *Analyzer) asmContractError(token lexer.Token, help, format string, args ...any) {
	a.addErrorAtTokenWithMetadata(token, diagnostics.AsmInvalidContract, help, format, args...)
}

// resolveAsmContract resolves what the template can refer to, before the
// template is checked: symbols, immediates, the stack bound and noreturn.
// Rules: rules/platform/inline_assembly.md — §§ 158.2–158.4, 158.7.
func (a *Analyzer) resolveAsmContract(stmt *ast.AsmStatement, resolved *ResolvedInlineAsm) assembly.Contract {
	contract := assembly.Contract{Aliases: map[string]assembly.Alias{}}
	block := stmt.Block
	if block == nil {
		return contract
	}
	declared := map[string]lexer.Token{}
	define := func(name string, token lexer.Token, alias assembly.Alias) {
		if name == "" {
			return
		}
		if first, exists := declared[name]; exists {
			a.asmContractError(token, "Give each input, output and symbol of an asm its own alias.", "asm alias %s is already declared at %s", name, formatLocation(first.File, first.Line, first.Column))
			return
		}
		declared[name] = token
		contract.Aliases[name] = alias
	}
	for _, input := range block.Inputs {
		alias := assembly.Alias{Class: input.Register}
		if input.Register == assembly.ImmediateOperand {
			alias.Value = a.asmImmediate(input)
			resolved.Immediates = append(resolved.Immediates, ResolvedAsmImmediate{Name: input.Name, Value: alias.Value})
		}
		define(input.Name, input.NameToken, alias)
	}
	for _, output := range block.Outputs {
		define(output.Name, output.Token, assembly.Alias{Class: output.Register})
	}
	for _, symbol := range block.Symbols {
		found, ok := a.resolveAsmSymbol(symbol)
		define(symbol.Name, symbol.Token, assembly.Alias{Callable: !ok || found.Function != nil})
		if ok {
			resolved.Symbols = append(resolved.Symbols, found)
		}
	}
	if block.Stack != nil {
		if contract.Stack = a.asmStackBound(block.Stack); contract.Stack == nil {
			contract.Stack = new(big.Int).Lsh(big.NewInt(1), 62) // reported; the template has no more to say
		} else {
			resolved.Stack = contract.Stack
		}
	}
	if block.NoReturn != nil {
		contract.NoReturn, resolved.NoReturn = true, true
		if len(block.Outputs) != 0 {
			a.asmContractError(block.Outputs[0].RegisterToken, "Nothing runs after this asm, so no value can be read. Remove the outputs or remove noreturn.", "asm with noreturn has an output")
		}
	}
	return contract
}

// asmImmediate is the value of an imm operand, or nil after an error.
// Rules: rules/platform/inline_assembly.md — § 158.7.
func (a *Analyzer) asmImmediate(input ast.AsmOperand) *big.Int {
	typ, _ := a.inferExpression(input.Value)
	if typ.Kind == InvalidType {
		return nil
	}
	token := expressionToken(input.Value)
	if typ.Kind != IntType && typ.Kind != UintType {
		a.addErrorAtTokenWithMetadata(token, diagnostics.AsmInvalidRegisterOperandType, "Use an integer constant.", "asm input imm cannot use %s", typeDisplayName(typ))
		return nil
	}
	value, outcome := a.semanticCompileTimeInteger(input.Value)
	if outcome != compileTimeEvaluated {
		a.asmContractError(token, "An immediate is part of the instruction, so the compiler must know it. Use a constant, or pass the value in a register with reg.", "asm input imm needs a value that is known at compile time")
		return nil
	}
	return value
}

// asmStackBound is the declared largest extra stack, or nil after an error.
// Rules: rules/platform/inline_assembly.md — § 158.3.
func (a *Analyzer) asmStackBound(stack *ast.AsmStack) *big.Int {
	typ, _ := a.inferExpression(stack.Bytes)
	if typ.Kind == InvalidType {
		return nil
	}
	token := expressionToken(stack.Bytes)
	value, outcome := a.semanticCompileTimeInteger(stack.Bytes)
	switch {
	case typ.Kind != IntType && typ.Kind != UintType || outcome != compileTimeEvaluated:
		a.asmContractError(token, "Write the largest extra stack of the asm as an integer constant.", "asm stack needs a number of bytes that is known at compile time")
		return nil
	case value.Sign() < 0:
		a.asmContractError(token, "Write the largest extra stack of the asm in bytes.", "asm stack cannot be %s bytes", value)
		return nil
	}
	return value
}

// resolveAsmSymbol finds the one function or static that an alias stands for,
// by ordinary lookup and visibility. Naming it is no call and no access.
// Rules: rules/platform/inline_assembly.md — § 158.2;
// rules/foundations/names_scopes_visibility.md — §§ 3, 12.3, 19.
func (a *Analyzer) resolveAsmSymbol(symbol ast.AsmSymbol) (ResolvedAsmSymbol, bool) {
	found := ResolvedAsmSymbol{Name: symbol.Name, Token: symbol.Token}
	token := expressionToken(symbol.Reference)
	name, functions := a.namedFunctionValues(symbol.Reference)
	switch {
	case len(functions) > 1:
		a.addErrorAtTokenWithMetadata(token, diagnostics.AsmUndeclaredSymbol, "An asm symbol stands for one function. Give the function its own name.", "asm symbol %s is ambiguous: %s has %d overloads", symbol.Name, name.Value, len(functions))
		return found, false
	case len(functions) == 1:
		function := functions[0]
		a.bindDefinition(name.Token, function.Token)
		if (len(function.GenericParameters) != 0 || function.GenericTypePack != "") && len(function.GenericSubstitution) == 0 {
			a.addErrorAtTokenWithMetadata(token, diagnostics.AsmUndeclaredSymbol, "Write its type arguments in brackets.", "generic function %s is not one asm symbol", name.Value)
			return found, false
		}
		a.selectFunctionValue(symbol.Reference, name, function)
		found.Function = &function
		return found, true
	}
	identifier, plain := symbol.Reference.(*ast.Identifier)
	member, qualified := symbol.Reference.(*ast.MemberExpression)
	if plain || qualified && member.Property != nil {
		if qualified {
			identifier = member.Property
		}
		before := len(a.errors)
		typ, _ := a.inferExpression(symbol.Reference)
		if len(a.errors) != before || typ.Kind == InvalidType {
			if len(a.errors) == before {
				a.asmSymbolError(token, symbol)
			}
			return found, false
		}
		if static, ok := a.ResolvedStaticOf(identifier); ok && !static.Generic {
			found.Static = &static
			if place, ok := a.resolvePlace(symbol.Reference); ok && static.Mutable {
				a.recordStaticWrite(place, symbol.Token)
				a.advanceBindingProofVersion(place.Root)
			}
			return found, true
		}
	}
	a.asmSymbolError(token, symbol)
	return found, false
}

// asmSymbolError reports an alias without a function or static behind it.
// Rules: rules/platform/inline_assembly.md — § 158.2.
func (a *Analyzer) asmSymbolError(token lexer.Token, symbol ast.AsmSymbol) {
	a.addErrorAtTokenWithMetadata(token, diagnostics.AsmUndeclaredSymbol, "Name a function or a static variable that this file can see. Pass any other value as an input.", "asm symbol %s does not name a function or static storage: %s", symbol.Name, symbol.Reference.String())
}

// recordAsmClaims keeps the trusted effect attributes with the unsafe site
// that introduces them, and returns their names.
// Rules: rules/platform/inline_assembly.md — § 158.5; rules/memory/unsafe.md — § 14.
func (a *Analyzer) recordAsmClaims(stmt *ast.AsmStatement) []string {
	var claims []string
	for _, attribute := range stmt.Attributes {
		if attribute != nil && attribute.Name != nil {
			claims = append(claims, attribute.Name.Value)
		}
	}
	if index, recorded := a.unsafeSiteIndex[sourceTokenLocation(stmt.Token)]; recorded {
		a.unsafeSites[index].TrustedClaims = slices.Clone(claims)
	}
	return claims
}

// recordAsmCalls gives the callable an ordinary call of each declared function
// that the template calls. An alias never hides an effect of its function; the
// claims of the asm count only for a foreign function, whose effects nothing
// else describes.
// Rules: rules/platform/inline_assembly.md — §§ 81, 158.2, 158.5;
// rules/analysis/call_graph.md — "Call-site record".
func (a *Analyzer) recordAsmCalls(stmt *ast.AsmStatement, resolved ResolvedInlineAsm) {
	var callees []Function
	for _, symbol := range resolved.Symbols {
		if symbol.Function == nil || !slices.Contains(resolved.Text.CalledSymbols, symbol.Name) {
			continue
		}
		function := *symbol.Function
		callees = append(callees, function)
		a.noteStaticWriteCall(function.Name, symbol.Token)
		a.callGraph.addCall(a.currentCallable, function, symbol.Token, CallDispatchDirect, CallExecutionSynchronous)
		if resolved.Stack != nil {
			a.callGraph.addAsmStack(a.currentCallable, AsmStackSite{Source: symbol.Token, Bytes: resolved.Stack, Call: true})
		}
		if !slices.Contains(resolved.Claims, "noPanic") {
			a.recordForeignAbortEffect(function, symbol.Token)
		}
		if !slices.Contains(resolved.Claims, "noAlloc") {
			a.recordForeignAllocationEffect(function, symbol.Token)
		}
		if !slices.Contains(resolved.Claims, "noBlock") {
			a.recordForeignBlockingEffect(function, symbol.Token)
		}
	}
	if len(callees) == 0 {
		return
	}
	for _, attribute := range stmt.Attributes {
		if attribute != nil && attribute.Name != nil {
			a.asmClaims = append(a.asmClaims, asmClaim{attribute: attribute, callees: callees})
		}
	}
}

// validateAsmClaims rejects a claim that a called function is known to break.
// What is merely unknown stays the programmer's claim.
// Rules: rules/platform/inline_assembly.md — § 158.5; rules/analysis/effect_analysis.md — §§ 26–30, 67(5).
func (a *Analyzer) validateAsmClaims() {
	graph := a.callGraph
	if graph == nil {
		return
	}
	for _, claim := range a.asmClaims {
		known, effect := func(CallableID) bool { return false }, ""
		switch claim.attribute.Name.Value {
		case "noPanic":
			effect = "panic"
			known = func(id CallableID) bool {
				return slices.ContainsFunc(graph.effects[id], func(site EffectSite) bool {
					return isPanicEffectKind(site.Kind) && site.Kind != EffectMayPanicUnknownCallee && site.Kind != EffectMayPanicForeign
				})
			}
		case "noAlloc":
			effect = "allocate"
			known = func(id CallableID) bool {
				return slices.ContainsFunc(graph.arenaEffects[id], func(site ArenaEffectSite) bool { return site.MayAllocate && !site.UnknownAllocation })
			}
		case "noBlock":
			effect = "block"
			known = func(id CallableID) bool {
				return slices.ContainsFunc(graph.blockEffects[id], func(site BlockEffectSite) bool { return site.Kind == BlockEffectOperation })
			}
		}
		for _, callee := range claim.callees {
			path := graph.synchronousPathTo(callableID(callee), known)
			if len(path) == 0 {
				continue
			}
			var names []string
			for _, id := range path {
				if node, ok := graph.Node(id); ok {
					names = append(names, node.Name)
				}
			}
			a.asmContractError(claim.attribute.Token, "An attribute of an asm cannot remove an effect that its function is known to have. Remove the attribute or call another function.",
				"@%s is not true: this asm calls %s, which may %s (%s)", claim.attribute.Name.Value, callee.Name, effect, strings.Join(names, " -> "))
		}
	}
}

// analyzeAsmMemory checks the declared memory ranges. They describe accesses
// and make none; the address and the size are evaluated once.
// Rules: rules/platform/inline_assembly.md — § 158.6; rules/memory/raw_pointers.md — §§ 17, 18, 24.
func (a *Analyzer) analyzeAsmMemory(block *ast.AsmBlock) {
	for _, footprint := range block.Memory {
		writes := footprint.Access != "read"
		address, _ := a.inferExpression(footprint.Address)
		token := expressionToken(footprint.Address)
		if address.Kind != InvalidType && (address.Kind != RawPtrType || address.Named || address.Declared) {
			a.addErrorAtTokenWithMetadata(token, diagnostics.AsmInvalidRegisterOperandType, "Pass the address as a RawPtr, such as value.Ptr.", "asm memory %s needs an address, not %s", footprint.Access, typeDisplayName(address))
			continue
		}
		size, _ := a.inferExpression(footprint.Size)
		sizeToken := expressionToken(footprint.Size)
		if size.Kind != InvalidType && size.Kind != IntType && size.Kind != UintType {
			a.addErrorAtTokenWithMetadata(sizeToken, diagnostics.AsmInvalidRegisterOperandType, "Write the size in bytes as an integer.", "asm memory %s needs a size in bytes, not %s", footprint.Access, typeDisplayName(size))
			continue
		}
		if address.Kind == InvalidType || size.Kind == InvalidType {
			continue
		}
		extent, constant := a.integerConstantValue(footprint.Size)
		if constant && extent.Sign() < 0 {
			a.asmContractError(sizeToken, "Write the number of bytes that the asm may access.", "asm memory %s cannot have %s bytes", footprint.Access, extent)
			continue
		}
		if constant && extent.Sign() > 0 {
			a.checkAsmExtent(footprint, address, extent)
		}
		origin, known := a.knownRawPointerOrigin(footprint.Address)
		if !known || constant && extent.Sign() == 0 {
			continue
		}
		if !writes {
			a.checkBorrowedReadPlaceForAction(origin, token, "let asm read")
			continue
		}
		if !origin.Mutable {
			a.asmContractError(token, "Declare the value with let mut, or declare the range as read.", "asm memory %s names %s, which cannot change", footprint.Access, origin.String())
			continue
		}
		a.checkBorrowedMutationPlaceForAction(origin, token, "let asm write")
	}
}

// checkAsmExtent reports a range that is known to be too large for its
// storage, or to start at null.
// Rules: rules/platform/inline_assembly.md — § 158.6; rules/memory/raw_pointers.md — §§ 7, 18(4)-(5).
func (a *Analyzer) checkAsmExtent(footprint ast.AsmFootprint, address Type, extent *big.Int) {
	token := expressionToken(footprint.Address)
	known, ok := a.rawPointerKnowledgeOf(footprint.Address)
	if !ok {
		return
	}
	if known.Address != nil && known.Address.Sign() == 0 {
		a.asmContractError(token, "Use an address of live storage, or a size of 0.", "asm memory %s has %s bytes at a null address", footprint.Access, extent)
		return
	}
	if known.Count == nil || known.Index == nil || known.Reinterpreted || len(address.TypeArgs) != 1 {
		return
	}
	element, sized := a.ResolvedElementStrideOf(address.TypeArgs[0])
	if !sized {
		return
	}
	available := new(big.Int).Mul(new(big.Int).Sub(known.Count, known.Index), element)
	if known.Index.Sign() < 0 || extent.Cmp(available) > 0 {
		a.asmContractError(expressionToken(footprint.Size), "Declare only bytes that belong to the storage.", "asm memory %s has %s bytes, but %s has %s", footprint.Access, extent, footprint.Address.String(), available)
	}
}

// AsmStackSite is the declared extra stack of one asm. Call says that the asm
// calls a function at Source while it may hold that stack. Opaque says that the
// asm may run code that nothing describes, so its stack is unknown.
// Rules: rules/platform/inline_assembly.md — § 158.3; rules/analysis/stack_analysis.md — "Call-path composition".
type AsmStackSite struct {
	Source lexer.Token
	Bytes  *big.Int
	Call   bool
	Opaque bool
}

// addAsmStack records declared extra stack of an asm in the callable.
// Rules: rules/platform/inline_assembly.md — § 158.3; rules/analysis/stack_analysis.md — "Call-path composition".
func (g *CallGraph) addAsmStack(caller CallableID, site AsmStackSite) {
	if g == nil || caller == "" || site.Bytes == nil && !site.Opaque {
		return
	}
	for _, present := range g.asmStack[caller] {
		if present.Source == site.Source && present.Call == site.Call {
			return
		}
	}
	if g.asmStack == nil {
		g.asmStack = map[CallableID][]AsmStackSite{}
	}
	g.asmStack[caller] = append(g.asmStack[caller], site)
}
