// Arena frontend validity and epoch facts. This represented subset does not
// establish complete NLL, captured/foreign retention or epoch exhaustion.
// Rules: rules/memory/arena.md — §§4.2–4.7, 35–46;
// rules/memory/reference_model.md — §30;
// rules/corrections/applied/correction25-20260823.md — Part II traceability.
package sema

import (
	"fmt"
	"sort"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// recordArenaEffect records source-ordered direct Arena effects for reachable
// final-body paths, without publishing speculative summary-pass events.
// Rules: rules/memory/arena.md — §§76–77; rules/analysis/call_graph.md — "Effect-analysis integration".
func (a *Analyzer) recordArenaEffect(kind ArenaEffectKind, arena string, domain string, source lexer.Token, mayAllocate bool) {
	if a.summaryPass || !a.callGraphPathReachable {
		return
	}
	a.noteArenaInvalidation(kind, domain, source)
	a.callGraph.addArenaEffect(a.currentCallable, ArenaEffectSite{
		Kind:        kind,
		Arena:       arena,
		Domain:      domain,
		Source:      source,
		MayAllocate: mayAllocate,
	})
}

// referencedArenaDomain resolves the stable ArenaDomain an Arena reference
// operates on. A reference to a visible Arena binding uses that binding's
// domain, owner and locality; any other Arena reference (a parameter or an
// unresolved holder) receives one symbolic compiler-owned domain kept on the
// reference binding, never its source name.
// Rules: rules/memory/arena.md — §§4.2(1–5), 44(3–4), 68(3)–(4).
func (a *Analyzer) referencedArenaDomain(receiver *ast.Identifier, symbol Symbol) (string, string, bool) {
	if name, _, _, _, _ := a.referenceOriginForExpression(receiver); name != "" && name != receiver.Value {
		if target, ok := a.symbols.lookup(name); ok && target.Type.Kind != ReferenceType && target.Type.Name == "Arena" {
			if target.Type.ArenaDomainID == "" {
				target.Type.ArenaDomainID = a.newArenaDomainID(target.Token, "owner")
				a.symbols.set(name, target)
			}
			return target.Type.ArenaDomainID, name, target.Local
		}
	}
	if symbol.Type.ArenaDomainID == "" {
		symbol.Type.ArenaDomainID = a.newArenaDomainID(symbol.Token, "referenced")
		a.symbols.set(receiver.Value, symbol)
	}
	return symbol.Type.ArenaDomainID, receiver.Value, false
}

// bindArenaDomainFromExpression preserves an ArenaDomain through owner moves
// and attaches a borrowed backing dependency to the new owner. Fresh owners
// receive a distinct logical domain rather than a source-binding identity.
// Rules: rules/memory/arena.md — §§4.2(1–5), 7(6), 10(3), 45(2).
func (a *Analyzer) bindArenaDomainFromExpression(holder string, expr ast.Expression) {
	if holder == "" {
		return
	}
	symbol, ok := a.symbols.lookup(holder)
	if !ok || symbol.Type.Name != "Arena" {
		return
	}
	domain := ""
	if inferred, ok := a.expressionTypes[expr]; ok && inferred.Name == "Arena" {
		domain = inferred.ArenaDomainID
	}
	// An owner move carries the borrowed backing with it, whether or not the
	// domain was already known from the expression type (rules/memory/arena.md
	// § 4.2(3), § 10(6)).
	if source, ok := expr.(*ast.Identifier); ok && source.Value != holder {
		if sourceSymbol, exists := a.symbols.lookup(source.Value); exists && sourceSymbol.Type.Name == "Arena" {
			if domain == "" {
				domain = sourceSymbol.Type.ArenaDomainID
			}
			a.transferBorrowHolder(source.Value, holder)
		}
	}
	if call, ok := expr.(*ast.CallExpression); ok {
		if member, memberOK := call.Callee.(*ast.MemberExpression); memberOK && member.Property != nil && member.Property.Value == "FromBuffer" && len(call.Arguments) == 1 {
			a.transferBorrowHolder(arenaConstructorBorrowHolder(call), holder)
			if place, placeOK := a.resolvePlace(call.Arguments[0]); placeOK {
				for _, alternative := range placeOriginAlternatives(place) {
					a.borrows[alternative.Root] = append(a.borrows[alternative.Root], borrowRecord{
						Root: alternative.Root, Place: alternative, Holder: holder, Kind: mutableBorrow, Token: call.Token,
					})
				}
			}
		}
	}
	if domain == "" {
		if moved := a.movedArenas(expr); len(moved) == 1 {
			domain = moved[0].domain
		}
	}
	if domain == "" {
		domain = a.newArenaDomainID(expressionToken(expr), "binding")
	}
	symbol.Type.ArenaDomainID = domain
	a.symbols.set(holder, symbol)
	if _, recorded := a.arenaUses[sourceTokenLocation(symbol.Token)]; !recorded {
		a.noteArenaUse(symbol.Token, holder, domain)
	}
}

// newArenaDomainID records the abstract lexical creation/owner site with its
// callable context. Re-analysis of one site retains its identity; distinct sites
// stay distinct. Runtime allocation instances and epoch exhaustion remain separate.
// Rules: rules/memory/arena.md — §§4.2(1–5), 44(3–4); rules/compiler/compiler.md — §71.
func (a *Analyzer) newArenaDomainID(source lexer.Token, role string) string {
	return a.newArenaDomainIDWith(source, role, "")
}

// newArenaDomainIDWith is newArenaDomainID for one of several creations that
// share a source token, separated by a deterministic discriminator.
// Rules: rules/memory/arena.md — §§ 4.2, 131(3).
func (a *Analyzer) newArenaDomainIDWith(source lexer.Token, role, discriminator string) string {
	record, ok := a.generatedIdentities.Resolve("arena-domain", string(a.currentCallable)+"/"+role, source, discriminator)
	if !ok {
		a.addErrorAtToken(source, "Arena domain requires a prepared lexical source origin")
		return ""
	}
	return "$" + record.ID
}

// GeneratedIdentities returns sorted compiler-owned resource provenance.
// These are abstract frontend creation-site identities, not runtime allocation IDs.
// Rules: rules/compiler/compiler.md — §71; compiler_pipeline.md — §76(2);
// rules/memory/arena.md — §§4.2,44.
func (a *Analyzer) GeneratedIdentities() []GeneratedIdentity {
	records := a.generatedIdentities.Records()
	for index := range records {
		if records[index].Kind == "arena-domain" {
			records[index].ID = "$" + records[index].ID
		}
	}
	return records
}

// checkStaleArenaReference rejects a represented reference or slice whose
// expected ArenaDomain epoch differs from the current flow state. This stale-use
// check is separate from proving Reset/Release operation-point legality.
// Rules: rules/memory/reference_model.md — §30(2–6); rules/memory/arena.md — §§38(1–4), 44(1).
func (a *Analyzer) checkStaleArenaReference(symbol Symbol, token lexer.Token) bool {
	origins := referenceOriginAlternatives(symbol.Type)
	if !typeCarriesReferenceOrigin(symbol.Type) {
		if origins = a.heldArenaOrigins(symbol); len(origins) == 0 {
			return false
		}
	}
	for _, origin := range origins {
		if origin.Storage != StorageOriginArena || origin.Name == "" || a.arenaGenerationCurrent(origin.Name, origin.Generation) {
			continue
		}
		display := origin.DisplayName
		if display == "" {
			display = origin.Name
		}
		a.reportArenaUseAfterInvalidation(symbol, origin.Name, display, origin.Token, origin.Generation, token)
		return true
	}
	return false
}

// checkArenaBackingBorrowRead rejects reads of backing still exclusively
// borrowed by a represented Arena owner. Release ends that backing borrow.
// Rules: rules/memory/arena.md — §§10(6–9), 45(2).
// rules/memory/borrowing.md — §6(1–7),§32(7–8).
func (a *Analyzer) checkArenaBackingBorrowRead(name string, token lexer.Token) bool {
	for _, record := range a.borrows[name] {
		if record.Kind != mutableBorrow {
			continue
		}
		holder, ok := a.symbols.lookup(record.Holder)
		if !ok || holder.Type.Name != "Arena" {
			continue
		}
		place, _ := a.rootPlace(name)
		a.addBorrowAuthorityConflict(place, token, record, diagnostics.BorrowOwnerReadConflict, "cannot read %s while its backing is exclusively borrowed by arena %s", name, record.Holder)
		return true
	}
	return false
}

// arenaResultType represents the fallible result of safe typed Arena
// allocation and owned/growable Arena construction.
// Rules: rules/memory/arena.md — §§12, 13, 20–21.
// It is the canonical compiler-known Result, so it compares equal to a
// declared Result[T, AllocationError] return type.
func arenaResultType(value Type, err Type) Type {
	return compilerKnownResult(value, err)
}

// validArenaBackingArgument accepts the `ref mut byte[]` backing of
// Arena.FromBuffer: a mutable reference value to byte storage, or a mutable
// byte-array or byte-slice Place that the call borrows implicitly as a
// borrowed parameter does (no call-site `ref mut` marker is required).
//
// Rules:
//   - rules/memory/arena.md — § 10 "Borrowed fixed Arena" (mutable, contiguous, addressable backing)
//   - rules/analysis/escape_analysis.md — "Call-boundary semantic classification" (call-bounded implicit borrow)
func (a *Analyzer) validArenaBackingArgument(argument ast.Expression, argumentType Type) bool {
	if argumentType.Kind == ReferenceType {
		if argumentType.ReferenceMutable && argumentType.Element != nil && isByteSequenceType(*argumentType.Element) {
			// A received reference is passed on, as to a borrowed parameter.
			if place, known := a.resolvePlace(argument); known && typeCarriesReferenceOrigin(argumentType) {
				a.recordReferenceUse(argument, ReferenceUsePass, place, true, expressionToken(argument))
			}
			return true
		}
	} else if isByteSequenceType(argumentType) {
		place, ok := a.callArgumentBorrowPlace(argument)
		if !ok {
			a.addErrorAtToken(expressionToken(argument), "Arena.FromBuffer backing must be addressable storage that outlives the Arena, not a temporary %s", typeDisplayName(argumentType))
			return false
		}
		return !a.checkBorrowCreationPlace(place, true, expressionToken(argument))
	}
	a.addErrorAtToken(expressionToken(argument), "Arena.FromBuffer requires mutable contiguous byte storage borrowed as ref mut byte[], such as a let mut byte[] or byte[N], got %s", typeDisplayName(argumentType))
	return false
}

func isByteSequenceType(typ Type) bool {
	return (typ.Kind == ArrayType || typ.Kind == SliceType) && typ.Element != nil && typ.Element.Name == "byte"
}

// arenaConstructorBorrowHolder identifies the temporary holder of a
// borrowed backing dependency until constructor-result ownership is bound.
// Rules: rules/memory/arena.md — §§10, 45(2).
func arenaConstructorBorrowHolder(expr *ast.CallExpression) string {
	if expr == nil {
		return "$arena-backing"
	}
	return fmt.Sprintf("$arena-backing:%s:%d:%d", expr.Token.File, expr.Token.Line, expr.Token.Column)
}

// validateArenaAllocationElement checks sized layout, an infallible valid
// default and trivial destruction before safe typed allocation. Unresolved
// generic elements defer these requirements to specialization; this check does
// not supply runtime byte-size, alignment or overflow proof.
// Rules: rules/memory/arena.md — §§19(1–4), 20(2), 21(2), 120(1);
// rules/memory/layout.md — §2(7); rules/types/default_values.md — canonical default resolution.
func (a *Analyzer) validateArenaAllocationElement(method string, reference *ast.TypeReference, element Type) bool {
	token := reference.Token
	if typeMentionsGenericParameter(element) {
		// Checked per specialization (validateArenaGenericRequirements).
		a.recordArenaGenericRequirement(method, element, token)
		return true
	}
	display := typeDisplayName(element)
	if !compilerKnownSizedType(element) {
		a.addErrorAtTokenWithMetadata(token, diagnostics.ArenaUnsizedAllocationType,
			"Allocate a concrete type with complete sized layout.",
			"Arena.%s requires a sized type with complete layout, got %s", method, display)
		return false
	}
	if !IsDefaultable(element) {
		a.addErrorAtTokenWithMetadata(token, diagnostics.ArenaAllocationMissingDefault,
			"Safe Arena allocation fully initializes every value with its compiler-defined default; give the type a valid default.",
			"Arena.%s requires a type with a valid infallible default, but %s has no default", method, display)
		return false
	}
	if !TriviallyDestructible(element) {
		a.addErrorAtTokenWithMetadata(token, diagnostics.ArenaNonTrivialDestructionType,
			"Safe Arena allocation never runs destructors; allocate only trivially destructible types.",
			"Arena.%s cannot allocate %s because it requires destruction", method, display)
		return false
	}
	return true
}

// inferArenaConstructorCall validates compiler-known borrowed and owned/growable
// construction, assigning a fresh domain and recording backing/effect facts.
// Rules: rules/memory/arena.md — §§5(1–5), 10–13, 19–21, 35–38, 43–45;
// rules/corrections/applied/correction28-20260823.md — Reset/Release dependency legality.
func (a *Analyzer) inferArenaConstructorCall(expr *ast.CallExpression, member CompilerKnownMember) (Type, expressionValue, bool) {
	if !a.checkCompilerKnownCallArity(expr, "Arena."+member.Name, 1, 1) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	argumentType, _ := a.inferExpression(expr.Arguments[0])
	if argumentType.Kind == InvalidType {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	if member.Name == "FromBuffer" {
		if !a.validArenaBackingArgument(expr.Arguments[0], argumentType) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if origin, ok := a.directReferenceOrigin(expr.Arguments[0]); ok {
			origin.Mutable = true
			a.expressionReferenceOrigins[expr] = origin
		} else if place, ok := a.callArgumentBorrowPlace(expr.Arguments[0]); ok {
			// The implicit call-bounded borrow of a backing Place becomes the
			// Arena's dependency on that storage for its whole lifetime.
			origin := localOriginWithPlaces(localReferenceOrigin{Name: place.Root, Token: place.RootToken, Mutable: true}, []Place{place})
			a.expressionReferenceOrigins[expr] = origin
		}
		if place, ok := a.resolvePlace(expr.Arguments[0]); ok {
			holder := arenaConstructorBorrowHolder(expr)
			for _, alternative := range placeOriginAlternatives(place) {
				a.borrows[alternative.Root] = append(a.borrows[alternative.Root], borrowRecord{
					Root: alternative.Root, Place: alternative, Holder: holder, Kind: mutableBorrow, Token: expr.Token,
				})
			}
		}
		arena := a.types["Arena"]
		a.retainNestedArenaBacking(expr, argumentType)
		arena.ArenaDomainID = a.newArenaDomainID(expr.Token, "creation")
		a.noteArenaCreation(expr, member.Name, arena.ArenaDomainID)
		a.recordArenaEffect(ArenaEffectCreateBorrowed, "", arena.ArenaDomainID, callCalleeDefinitionToken(expr), false)
		a.recordArenaOperationPlan(expr, ArenaOperationCreate, member.Name, arena.ArenaDomainID, 0, 0, arena)
		return arena, expressionValue{Display: expr.String()}, true
	}
	if !a.canInitialize(a.types["uint"], argumentType, expr.Arguments[0]) {
		a.addErrorAtToken(expressionToken(expr.Arguments[0]), "Arena.%s capacity must be uint, got %s", member.Name, typeDisplayName(argumentType))
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	a.checkOwnedArenaProvider(expr, member.Name)
	effect := ArenaEffectCreateOwned
	if member.Name == "Growable" {
		effect = ArenaEffectCreateGrowable
	}
	arena := a.types["Arena"]
	arena.ArenaDomainID = a.newArenaDomainID(expr.Token, "creation")
	a.noteArenaCreation(expr, member.Name, arena.ArenaDomainID)
	a.recordArenaEffect(effect, "", arena.ArenaDomainID, callCalleeDefinitionToken(expr), true)
	result := arenaResultType(arena, a.types["AllocationError"])
	a.recordArenaOperationPlan(expr, ArenaOperationCreate, member.Name, arena.ArenaDomainID, 0, 0, result)
	return result, expressionValue{Display: expr.String()}, true
}

// inferArenaCall validates typed allocation and explicit Reset/Release
// calls. Reset advances the represented epoch; Release also consumes the owner
// and ends backing borrows. Dependency completeness and epoch exhaustion remain
// separate implementation obligations.
// Rules: rules/memory/arena.md — §§5(1–5), 10–13, 19–21, 35–38, 43–45;
// rules/corrections/applied/correction28-20260823.md — Reset/Release dependency legality.
func (a *Analyzer) inferArenaCall(expr *ast.CallExpression) (Type, expressionValue, bool) {
	member, ok := expr.Callee.(*ast.MemberExpression)
	if !ok || member.Property == nil {
		return Type{}, expressionValue{}, false
	}
	if !isArenaOperation(member.Property.Value) {
		return Type{}, expressionValue{}, false
	}
	projected, isPlace := a.projectedArena(member.Object)
	receiver, ok := member.Object.(*ast.Identifier)
	if !ok && !isPlace {
		return Type{}, expressionValue{}, false
	}
	var symbol Symbol
	if isPlace {
		// A field or element keeps its Arena in its owner, whose access
		// checks apply; the operation itself sees one named receiver.
		if typ, _ := a.inferExpression(member.Object); typ.Kind == InvalidType {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		receiver = &ast.Identifier{Token: arenaReceiverToken(member.Object), Value: projected.owner}
		symbol = Symbol{Name: projected.owner, Type: a.types["Arena"], Mutable: projected.writable, Token: receiver.Token, Local: projected.local}
		symbol.Type.ArenaDomainID = projected.domain
	} else if symbol, ok = a.symbols.lookup(receiver.Value); !ok {
		return Type{}, expressionValue{}, false
	}
	// An Arena reached through `ref`/`ref mut` (for example a helper
	// parameter) supports the same operations; mutating ones require
	// `ref mut`, and only the owning Arena can be released.
	// Rules: rules/memory/arena.md — § 68(3)–(4) "fn Fill(arena: ref mut Arena)", § 43 "Release()".
	throughReference := symbol.Type.Kind == ReferenceType || projected.lent
	if isPlace {
		if a.checkArenaReceiverBorrow(member, projected.place) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
	} else if throughReference {
		if symbol.Type.Element == nil || symbol.Type.Element.Name != "Arena" {
			return Type{}, expressionValue{}, false
		}
	} else if symbol.Type.Name != "Arena" {
		return Type{}, expressionValue{}, false
	}
	domain := symbol.Type.ArenaDomainID
	owner := receiver.Value
	allocationLocal := symbol.Local
	if isPlace {
		// projectedArena resolved the domain and its locality.
	} else if throughReference {
		// A reference to an Arena operates on the referenced Arena's own
		// stable domain, so a Reset through a local alias invalidates storage
		// allocated directly from the owner, and storage allocated through the
		// alias stays local to the owner's invocation. A reference whose Arena
		// is not visible here (a parameter) owns a symbolic domain: storage
		// allocated from it belongs to the caller and may be returned.
		lent, _ := a.boundArena(receiver)
		domain, owner, allocationLocal = lent.domain, lent.owner, lent.local
		projected.root = lent.root
	} else if domain == "" {
		domain = a.newArenaDomainID(symbol.Token, "owner")
		symbol.Type.ArenaDomainID = domain
		a.symbols.set(receiver.Value, symbol)
	}
	a.noteArenaUse(receiver.Token, owner, domain)
	switch member.Property.Value {
	case "PrepareOwner":
		return a.inferArenaPrepareOwner(expr, receiver, symbol, domain, owner)
	case "AbandonPrepared":
		return a.inferArenaAbandonPrepared(expr, receiver, symbol, domain, owner)
	case "NewOwner":
		return a.inferArenaNewOwner(expr, receiver, symbol, domain, owner)
	case "New":
		if len(expr.GenericArguments) != 1 {
			a.addErrorAtToken(expr.Token, "Arena.New requires exactly 1 type argument, got %d", len(expr.GenericArguments))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if len(expr.Arguments) != 0 {
			a.addErrorAtToken(expr.Token, "Arena.New expects 0 arguments, got %d", len(expr.Arguments))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if !a.canWriteThroughSymbol(symbol) {
			a.addErrorAtTokenWithMetadata(receiver.Token, diagnostics.BorrowMutableAuthority, "Arena mutation requires a mutable owned binding or ref mut Arena. A shared reference does not grant mutable authority.", "Arena.New requires mutable arena %s", receiver.Value)
			a.explainAuthority(diagnostics.BorrowMutableAuthority, receiver.Token, receiver)
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		elementType, resolved := a.resolveType(expr.GenericArguments[0])
		if !resolved {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if !a.validateArenaAllocationElement("New", expr.GenericArguments[0], elementType) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		// MD-136: diagnose without poisoning the well-typed call, so its
		// allocation facts and plan stay published.
		a.checkDefaultArenaPositiveStorage(domain, "New", owner, expr)
		a.recordArenaEffect(ArenaEffectAllocate, receiver.Value, domain, member.Property.Token, true)
		refType := Type{Name: "ref mut " + typeDisplayName(elementType), Kind: ReferenceType, Element: &elementType, ReferenceMutable: true, ReferenceOriginName: domain, ReferenceOriginDisplayName: owner, ReferenceOriginToken: receiver.Token, ReferenceOriginLocal: allocationLocal, ReferenceOriginStorage: StorageOriginArena, ReferenceOriginGeneration: a.arenaGenerations[domain]}
		result := arenaResultType(refType, a.types["AllocationError"])
		a.recordArenaOperationPlan(expr, ArenaOperationNew, "", domain, a.arenaGenerations[domain], a.arenaGenerations[domain], result)
		return result, expressionValue{Display: expr.String()}, true
	case "Alloc":
		if len(expr.GenericArguments) != 1 {
			a.addErrorAtToken(expr.Token, "Arena.Alloc requires exactly 1 type argument, got %d", len(expr.GenericArguments))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if len(expr.Arguments) != 1 {
			a.addErrorAtToken(expr.Token, "Arena.Alloc expects 1 argument, got %d", len(expr.Arguments))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if !a.canWriteThroughSymbol(symbol) {
			a.addErrorAtTokenWithMetadata(receiver.Token, diagnostics.BorrowMutableAuthority, "Arena mutation requires a mutable owned binding or ref mut Arena. A shared reference does not grant mutable authority.", "Arena.Alloc requires mutable arena %s", receiver.Value)
			a.explainAuthority(diagnostics.BorrowMutableAuthority, receiver.Token, receiver)
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		countType, _ := a.inferExpressionWithExpected(expr.Arguments[0], a.types["uint"])
		if countType.Kind == InvalidType {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if !a.canInitialize(a.types["uint"], countType, expr.Arguments[0]) {
			a.addErrorAtToken(expressionToken(expr.Arguments[0]), "Arena.Alloc count must be uint, got %s", typeDisplayName(countType))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		elementType, ok := a.resolveType(expr.GenericArguments[0])
		if !ok || !a.validateArenaAllocationElement("Alloc", expr.GenericArguments[0], elementType) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		// MD-136: diagnose without poisoning the well-typed call, so its
		// allocation facts and plan stay published.
		a.checkDefaultArenaPositiveStorage(domain, "Alloc", owner, expr)
		sliceType := Type{
			Name:    typeDisplayName(elementType) + "[]",
			Kind:    SliceType,
			Element: &elementType,
		}
		refSliceType := Type{
			Name:                       "ref mut " + typeDisplayName(sliceType),
			Kind:                       ReferenceType,
			Element:                    &sliceType,
			ReferenceMutable:           true,
			ReferenceOriginName:        domain,
			ReferenceOriginDisplayName: owner,
			ReferenceOriginToken:       receiver.Token,
			ReferenceOriginLocal:       allocationLocal,
			ReferenceOriginStorage:     StorageOriginArena,
			ReferenceOriginGeneration:  a.arenaGenerations[domain],
		}
		errType := a.types["AllocationError"]
		a.recordArenaEffect(ArenaEffectAllocate, receiver.Value, domain, member.Property.Token, true)
		result := arenaResultType(refSliceType, errType)
		a.recordArenaOperationPlan(expr, ArenaOperationAlloc, "", domain, a.arenaGenerations[domain], a.arenaGenerations[domain], result)
		return result, expressionValue{Display: expr.String()}, true
	case "Reset":
		if len(expr.GenericArguments) != 0 {
			a.addErrorAtToken(expr.Token, "Arena.Reset does not take type arguments")
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if len(expr.Arguments) != 0 {
			a.addErrorAtToken(expr.Token, "Arena.Reset expects 0 arguments, got %d", len(expr.Arguments))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if !a.canWriteThroughSymbol(symbol) {
			a.addErrorAtTokenWithMetadata(receiver.Token, diagnostics.BorrowMutableAuthority, "Arena mutation requires a mutable owned binding or ref mut Arena. A shared reference does not grant mutable authority.", "Arena.Reset requires mutable arena %s", receiver.Value)
			a.explainAuthority(diagnostics.BorrowMutableAuthority, receiver.Token, receiver)
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if a.checkArenaInvalidationDependencies(member.Property.Value, domain, owner, member.Property.Token) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		a.noteArenaResetHeadroomProof(expr, domain)
		a.advanceArenaEpoch(domain)
		if throughReference && !isPlace && owner == receiver.Value {
			a.recordArenaParameterReset(receiver.Value)
		}
		a.recordArenaDomainReset(domain)
		a.noteArenaPlaceReset(projected.root)
		a.recordArenaEffect(ArenaEffectReset, receiver.Value, domain, member.Property.Token, false)
		a.recordArenaOperationPlan(expr, ArenaOperationReset, "", domain, a.arenaGenerations[domain]-1, a.arenaGenerations[domain], a.types["void"])
		return Type{Name: "void", Kind: VoidType}, expressionValue{Display: expr.String()}, true
	case "Release":
		if len(expr.GenericArguments) != 0 {
			a.addErrorAtToken(expr.Token, "Arena.Release does not take type arguments")
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if len(expr.Arguments) != 0 {
			a.addErrorAtToken(expr.Token, "Arena.Release expects 0 arguments, got %d", len(expr.Arguments))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if throughReference {
			a.addErrorAtTokenWithMetadata(receiver.Token, diagnostics.BorrowOwnershipEndConflict, "Release ends the Arena and consumes its owner; call it where the Arena is owned, or use Reset through the reference.",
				"Arena.Release cannot consume arena %s through a borrowed reference", receiver.Value)
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if !a.canWriteThroughSymbol(symbol) {
			a.addErrorAtTokenWithMetadata(receiver.Token, diagnostics.BorrowMutableAuthority, "Arena mutation requires a mutable owned binding or ref mut Arena. A shared reference does not grant mutable authority.", "Arena.Release requires mutable arena %s", receiver.Value)
			a.explainAuthority(diagnostics.BorrowMutableAuthority, receiver.Token, receiver)
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		// MD-130: Release consumes the owner and would empty static storage.
		place, placed := projected.place, isPlace
		if !isPlace {
			place, placed = a.rootPlace(receiver.Value)
		}
		if placed && a.rejectStaticStorageConsumption(place, receiver.Token, "consume") {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if isPlace && (a.rejectCustomFreePartialMove(place, receiver.Token) || a.rejectArenaElementRelease(place, receiver)) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if a.checkArenaInvalidationDependencies(member.Property.Value, domain, owner, member.Property.Token) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		a.advanceArenaEpoch(domain)
		if isPlace {
			a.markPlaceUnavailable(place, expr.Token, "released")
			a.leaveMovedArenas(member.Object)
		} else {
			a.availabilityStates[receiver.Value] = unavailableState("released", expr.Token)
			if placed {
				a.recordOwnedCleanupCancellation(place, expr.Token, "released")
				a.noteAvailabilityEnd(place, expr.Token)
			}
			a.endBorrowsHeldBy(receiver.Value)
		}
		a.recordArenaEffect(ArenaEffectRelease, receiver.Value, domain, member.Property.Token, false)
		a.recordArenaOperationPlan(expr, ArenaOperationRelease, "", domain, a.arenaGenerations[domain]-1, a.arenaGenerations[domain], a.types["void"])
		return a.types["void"], expressionValue{Display: expr.String()}, true
	default:
		return Type{}, expressionValue{}, false
	}
}

// arenaBorrowedBacking returns the backing borrow an Arena owner binding
// still controls, choosing the earliest source position deterministically.
// Rules: rules/memory/arena.md — §§10(6–9),51(3–7).
func (a *Analyzer) arenaBorrowedBacking(holder string) (borrowRecord, bool) {
	var records []borrowRecord
	for _, list := range a.borrows {
		for _, record := range list {
			if record.Holder == holder && (record.Kind == mutableBorrow || record.Kind == arenaParentDependency) {
				records = append(records, record)
			}
		}
	}
	if len(records) == 0 {
		return borrowRecord{}, false
	}
	sort.Slice(records, func(i, j int) bool {
		if records[i].Token.File != records[j].Token.File {
			return records[i].Token.File < records[j].Token.File
		}
		if records[i].Token.Line != records[j].Token.Line {
			return records[i].Token.Line < records[j].Token.Line
		}
		if records[i].Token.Column != records[j].Token.Column {
			return records[i].Token.Column < records[j].Token.Column
		}
		if records[i].Kind != records[j].Kind {
			return records[i].Kind == mutableBorrow
		}
		return records[i].Root < records[j].Root
	})
	return records[0], true
}

const borrowedArenaHelp = "An Arena from Arena.FromBuffer controls its buffer for its whole lifetime, and that dependency cannot travel with the Arena value. Keep the Arena in the function that borrows the buffer and pass it on as ref mut Arena, or Release it first."

// rejectBorrowedArenaMove rejects moving an Arena that controls borrowed
// backing out of its binding to anything but another local binding (which
// takes over the borrow before the move is marked). A consuming call, a field
// store or an aggregate would otherwise end the borrow while the Arena lives.
//
// Rules:
//   - rules/memory/arena.md — § 10(6)–(9) "Borrowed fixed Arena", § 4.2(3), § 45(2)
func (a *Analyzer) rejectBorrowedArenaMove(name string, token lexer.Token) bool {
	symbol, ok := a.symbols.lookup(name)
	if !ok || symbol.Type.Name != "Arena" {
		return false
	}
	record, borrowed := a.arenaBorrowedBacking(name)
	if !borrowed {
		return false
	}
	a.addErrorAtTokenWithMetadataAndPrevious(token, record.Token, diagnostics.BorrowOwnershipEndConflict, borrowedArenaHelp,
		"cannot move arena %s out of its binding while it controls borrowed backing %s", name, arenaBackingDisplay(record))
	return true
}

// rejectBorrowedArenaReturn rejects returning an Arena whose backing is
// borrowed in this function: the backing must stay live and exclusively
// controlled for the complete Arena lifetime, which the caller cannot see.
//
// Rules:
//   - rules/memory/arena.md — § 10(8)–(9)
func (a *Analyzer) rejectBorrowedArenaReturn(value ast.Expression) bool {
	if move, ok := explicitMoveArgument(value); ok {
		value = move.Right
	}
	switch value := value.(type) {
	case *ast.Identifier:
		symbol, ok := a.symbols.lookup(value.Value)
		if !ok || symbol.Type.Name != "Arena" {
			return false
		}
		if record, borrowed := a.arenaBorrowedBacking(value.Value); borrowed {
			a.addErrorAtTokenWithMetadataAndPrevious(value.Token, record.Token, diagnostics.BorrowEscape, borrowedArenaHelp,
				"cannot return arena %s: its backing %s is borrowed here and must outlive the Arena", value.Value, arenaBackingDisplay(record))
			return true
		}
	case *ast.CallExpression:
		member, ok := value.Callee.(*ast.MemberExpression)
		if ok && member.Property != nil && member.Property.Value == "FromBuffer" && a.expressionNamesType(member.Object) {
			a.addErrorAtTokenWithMetadata(value.Token, diagnostics.BorrowEscape, borrowedArenaHelp,
				"cannot return Arena.FromBuffer(...): its borrowed backing must outlive the Arena")
			return true
		}
	}
	return false
}
