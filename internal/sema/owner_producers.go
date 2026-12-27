package sema

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// OwnerProductionKind names one Arena Owner integration operation.
type OwnerProductionKind string

const (
	// OwnerProductionPrepare is Arena.PrepareOwner[T]().
	OwnerProductionPrepare OwnerProductionKind = "prepare-owner"
	// OwnerProductionAbandon is Arena.AbandonPrepared(<-token), recorded
	// with the proven common ArenaDomain.
	OwnerProductionAbandon OwnerProductionKind = "abandon-prepared"
	// OwnerProductionNew is Arena.NewOwner[T](...): direct construction in
	// final storage through the selected initializer.
	OwnerProductionNew OwnerProductionKind = "new-owner"
)

// ResolvedOwnerProduction is the Sema fact of one Arena Owner producer call:
// the operation, the payload type, the issued carrier type and the
// ArenaDomain whose storage the carrier depends on. The carrier holds no
// loan of the Arena controller; its storage dependency is a domain fact.
//
// Rules:
//   - rules/memory/owner.md — §§4(1), 4(5)–(6), 5(4), 9.2
//   - rules/memory/arena.md — §133
type ResolvedOwnerProduction struct {
	Kind    OwnerProductionKind
	Payload Type
	Carrier Type
	Domain  string
	Owner   string
	// Construction is the selected initialization of NewOwner: the init
	// overload (or the implicit default path) and its declared error type;
	// InitializerError is nil for an infallible selection.
	Construction     *ResolvedConstruction
	InitializerError *Type
}

// inferArenaPrepareOwner types `arena.PrepareOwner[T]()`: it needs exclusive
// mutable receiver authority for the operation only, reserves storage for one
// sized T without initializing or consuming a T (so a failed preparation
// leaves every existing value owned and publishes no token), may allocate,
// and yields Result[PreparedOwner[T], AllocationError]. The token keeps a
// storage dependency on the receiver's ArenaDomain but no persistent loan of
// the controller, so later legal Arena borrows remain possible.
//
// Rules:
//   - rules/memory/owner.md — §§4(5)–(6), 5(3)–(4), 9.2
//   - rules/memory/arena.md — §133
func (a *Analyzer) inferArenaPrepareOwner(expr *ast.CallExpression, receiver *ast.Identifier, symbol Symbol, domain, owner string) (Type, expressionValue, bool) {
	invalid := func() (Type, expressionValue, bool) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	if len(expr.GenericArguments) != 1 {
		a.addErrorAtToken(expr.Token, "Arena.PrepareOwner requires exactly 1 type argument, got %d", len(expr.GenericArguments))
		return invalid()
	}
	if len(expr.Arguments) != 0 {
		a.addErrorAtToken(expr.Token, "Arena.PrepareOwner expects 0 arguments, got %d", len(expr.Arguments))
		return invalid()
	}
	if !a.canWriteThroughSymbol(symbol) {
		a.addErrorAtTokenWithMetadata(receiver.Token, diagnostics.BorrowMutableAuthority,
			"Arena mutation requires a mutable owned binding or ref mut Arena. A shared reference does not grant mutable authority.",
			"Arena.PrepareOwner requires mutable arena %s", receiver.Value)
		a.explainAuthority(diagnostics.BorrowMutableAuthority, receiver.Token, receiver)
		return invalid()
	}
	payload, resolved := a.resolveType(expr.GenericArguments[0])
	if !resolved {
		return invalid()
	}
	if !typeMentionsGenericParameter(payload) && !compilerKnownSizedType(payload) {
		a.addErrorAtTokenWithMetadata(expr.GenericArguments[0].Token, diagnostics.ArenaUnsizedAllocationType,
			"Reserve a concrete type with complete sized layout.",
			"Arena.PrepareOwner requires a sized type with complete layout, got %s", typeDisplayName(payload))
		return invalid()
	}
	carrier := a.intrinsicGenericType("PreparedOwner", payload)
	if !a.validateOwnerPayloadTypes(expr.GenericArguments[0].Token, carrier) {
		return invalid()
	}
	a.checkDefaultArenaPositiveStorage(domain, "PrepareOwner", owner, expr)
	a.recordArenaEffect(ArenaEffectAllocate, receiver.Value, domain, expr.Token, true)
	a.resolvedOwnerProductions[expr] = ResolvedOwnerProduction{Kind: OwnerProductionPrepare, Payload: payload, Carrier: carrier, Domain: domain, Owner: owner}
	return arenaResultType(carrier, a.types["AllocationError"]), expressionValue{Display: expr.String()}, true
}

// ResolvedOwnerProductionOf reads the producer fact of an Arena Owner call.
// Rules: rules/memory/owner.md — §9.2.
func (a *Analyzer) ResolvedOwnerProductionOf(call *ast.CallExpression) (ResolvedOwnerProduction, bool) {
	if a == nil || call == nil {
		return ResolvedOwnerProduction{}, false
	}
	production, ok := a.resolvedOwnerProductions[call]
	return production, ok
}

// bindPreparedOwnerDomain records the ArenaDomain an immutable binding's
// reservation provably comes from: a direct PrepareOwner call (also through
// a try whose handlers all leave the function, so no recovery value can
// substitute another token) or an explicit move from a binding with a proven
// domain. Every other source (a match, a call, a parameter, a mutable or
// reassigned binding) leaves the domain unproved; nothing is guessed from
// equal-looking origins.
// Rules: rules/memory/owner.md — §6(9).
func (a *Analyzer) bindPreparedOwnerDomain(holder string, expr ast.Expression, mutable bool) {
	symbol, ok := a.symbols.lookup(holder)
	if !ok {
		return
	}
	key := sourceTokenLocation(symbol.Token)
	delete(a.preparedOwnerDomains, key)
	if mutable {
		return
	}
	if domain, proven := a.preparedOwnerSourceDomain(expr); proven {
		a.preparedOwnerDomains[key] = domain
	}
}

// preparedOwnerSourceDomain proves the ArenaDomain of a reservation-valued
// expression from its direct producer or a proven binding.
// Rules: rules/memory/owner.md — §6(9).
func (a *Analyzer) preparedOwnerSourceDomain(expr ast.Expression) (string, bool) {
	switch value := expr.(type) {
	case *ast.TryExpression:
		for _, handler := range value.Handlers {
			if handler == nil || handler.Body != nil || !handlerAlwaysReturns(handler) {
				return "", false
			}
		}
		return a.preparedOwnerSourceDomain(value.Expression)
	case *ast.CallExpression:
		if callee, named := value.Callee.(*ast.Identifier); named && callee.Value == "Some" && len(value.Arguments) == 1 {
			return a.preparedOwnerSourceDomain(value.Arguments[0])
		}
		// owner.md §§4(1), 5(4): Commit issues the Owner in the prepared
		// reservation's storage, so it inherits that reservation's domain.
		if member, ok := value.Callee.(*ast.MemberExpression); ok && member.Property != nil && member.Property.Value == "Commit" && len(value.Arguments) == 2 {
			if typ, typed := a.expressionTypes[value]; typed {
				if carrier, owner := ownerCarrierType(typ); owner && carrier.Name == "Owner" {
					return a.preparedOwnerSourceDomain(value.Arguments[0])
				}
			}
		}
		production, ok := a.resolvedOwnerProductions[value]
		if !ok || (production.Kind != OwnerProductionPrepare && production.Kind != OwnerProductionNew) || production.Domain == "" {
			return "", false
		}
		return production.Domain, true
	case *ast.PrefixExpression:
		if value.Operator != "<-" {
			return "", false
		}
		return a.preparedOwnerSourceDomain(value.Right)
	case *ast.OkExpression:
		return a.preparedOwnerSourceDomain(value.Value)
	case *ast.StructLiteral:
		// An aggregate depends on the one domain all of its carrier-owning
		// fields are proven to share; a mixed or unproved field leaves the
		// whole aggregate unproved.
		domain := ""
		for _, field := range value.Fields {
			if field == nil || field.Value == nil {
				continue
			}
			typ, typed := a.expressionTypes[field.Value]
			if !typed || !typeContainsOwnerCarrier(typ, map[string]bool{}) {
				continue
			}
			fieldDomain, proven := a.preparedOwnerSourceDomain(field.Value)
			if !proven || domain != "" && fieldDomain != domain {
				return "", false
			}
			domain = fieldDomain
		}
		return domain, domain != ""
	case *ast.Identifier:
		symbol, ok := a.symbols.lookup(value.Value)
		if !ok {
			return "", false
		}
		domain, proven := a.preparedOwnerDomains[sourceTokenLocation(symbol.Token)]
		return domain, proven && domain != ""
	}
	return "", false
}

// handlerAlwaysReturns reports a try handler that leaves the enclosing
// function on every path instead of producing a recovery value.
// Rules: rules/errors/errorhandling.md — §21.1.
func handlerAlwaysReturns(handler *ast.TryHandler) bool {
	if handler.ReturnBody != nil {
		return true
	}
	if handler.BlockBody == nil || len(handler.BlockBody.Statements) == 0 {
		return false
	}
	_, returns := handler.BlockBody.Statements[len(handler.BlockBody.Statements)-1].(*ast.ReturnStatement)
	return returns
}

// inferArenaAbandonPrepared types `arena.AbandonPrepared(<-token)`: it needs
// explicit mutable receiver authority, consumes exactly one PreparedOwner
// through an explicit transfer, and is valid only when Sema proves that the
// token's reservation comes from the receiver's own ArenaDomain. A proven
// different domain and an unproved relation are both compile errors; there
// is no runtime domain check, attribute or relational parameter contract.
// It terminates the reservation without initializing or freeing a T.
//
// Rules:
//   - rules/memory/owner.md — §§6(7), 6(9), 9.2
//   - rules/memory/arena.md — §133
func (a *Analyzer) inferArenaAbandonPrepared(expr *ast.CallExpression, receiver *ast.Identifier, symbol Symbol, domain, owner string) (Type, expressionValue, bool) {
	invalid := func() (Type, expressionValue, bool) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	if len(expr.GenericArguments) > 1 {
		a.addErrorAtToken(expr.Token, "Arena.AbandonPrepared accepts at most 1 type argument, got %d", len(expr.GenericArguments))
		return invalid()
	}
	if len(expr.Arguments) != 1 {
		a.addErrorAtToken(expr.Token, "Arena.AbandonPrepared expects 1 argument, got %d", len(expr.Arguments))
		return invalid()
	}
	if !a.canWriteThroughSymbol(symbol) {
		a.addErrorAtTokenWithMetadata(receiver.Token, diagnostics.BorrowMutableAuthority,
			"Arena mutation requires a mutable owned binding or ref mut Arena. A shared reference does not grant mutable authority.",
			"Arena.AbandonPrepared requires mutable arena %s", receiver.Value)
		a.explainAuthority(diagnostics.BorrowMutableAuthority, receiver.Token, receiver)
		return invalid()
	}
	argument := expr.Arguments[0]
	source := argument
	move, explicit := argument.(*ast.PrefixExpression)
	if explicit && move.Operator == "<-" {
		source = move.Right
	} else if _, reusable := a.resolvePlace(argument); reusable {
		a.addErrorAtTokenWithMetadata(expressionToken(argument), diagnostics.ImplicitMoveDisallowed, "AbandonPrepared takes ownership: write `<-"+argument.String()+"`; the source becomes unavailable after the call.", "reusable source %s passed to AbandonPrepared must use explicit <- ownership transfer", argument.String())
		return invalid()
	}
	tokenType, _ := a.inferExpression(source)
	if tokenType.Kind == InvalidType {
		return invalid()
	}
	carrier, isCarrier := ownerCarrierType(tokenType)
	if !isCarrier || carrier.Name != "PreparedOwner" || len(carrier.TypeArgs) != 1 {
		a.addErrorAtToken(expressionToken(argument), "Arena.AbandonPrepared requires a PreparedOwner, got %s", typeDisplayName(tokenType))
		return invalid()
	}
	if len(expr.GenericArguments) == 1 {
		payload, ok := a.resolveType(expr.GenericArguments[0])
		if !ok {
			return invalid()
		}
		if !sameConcreteType(payload, carrier.TypeArgs[0]) {
			a.addErrorAtToken(expressionToken(argument), "Arena.AbandonPrepared[%s] requires PreparedOwner[%s], got %s", typeDisplayName(payload), typeDisplayName(payload), typeDisplayName(tokenType))
			return invalid()
		}
	}
	tokenDomain, proven := a.preparedOwnerSourceDomain(source)
	switch {
	case !proven:
		a.addErrorAtTokenWithMetadata(expressionToken(argument), diagnostics.PreparedOwnerDomainUnproved,
			"Prepare the reservation from this same Arena in this function and abandon it through an immutable binding; otherwise let ordinary cleanup terminate the unused token (for example with discard).",
			"cannot prove that %s belongs to the ArenaDomain of %s", source.String(), owner)
		return invalid()
	case tokenDomain != domain:
		a.addErrorAtTokenWithMetadata(expressionToken(argument), diagnostics.PreparedOwnerDomainUnproved,
			"Abandon a reservation only through the Arena that prepared it.",
			"%s was prepared by a different ArenaDomain than %s", source.String(), owner)
		return invalid()
	}
	if explicit {
		a.markExplicitMoveSource(source)
	}
	a.resolvedOwnerProductions[expr] = ResolvedOwnerProduction{Kind: OwnerProductionAbandon, Payload: carrier.TypeArgs[0], Carrier: tokenType, Domain: domain, Owner: owner}
	return a.types["void"], expressionValue{Display: expr.String()}, true
}

// typeContainsOwnerCarrier reports a value type that owns an Owner or
// PreparedOwner directly or through owned aggregate storage (fields, union
// payloads, Option/Result, arrays). References borrow and are not followed.
// Rules: rules/memory/owner.md — §4(2).
func typeContainsOwnerCarrier(typ Type, visiting map[string]bool) bool {
	if isOwnerCarrier(typ) {
		return true
	}
	if typ.Kind == ReferenceType || typ.Kind == RawPtrType || typ.Kind == SliceType || typ.Kind == StringViewType || typ.Kind == ForeignFunctionType {
		return false
	}
	key := canonicalTypeIdentity(typ)
	if visiting[key] {
		return false
	}
	visiting[key] = true
	defer delete(visiting, key)
	for _, field := range typ.Fields {
		if typeContainsOwnerCarrier(field.Type, visiting) {
			return true
		}
	}
	for _, variant := range typ.UnionVariants {
		if variant.Payload != nil && typeContainsOwnerCarrier(*variant.Payload, visiting) {
			return true
		}
		for _, field := range variant.PayloadFields {
			if typeContainsOwnerCarrier(field.Type, visiting) {
				return true
			}
		}
	}
	for _, argument := range typ.TypeArgs {
		if typeContainsOwnerCarrier(argument, visiting) {
			return true
		}
	}
	return typ.Element != nil && typeContainsOwnerCarrier(*typ.Element, visiting)
}

// ownerCarrierDependency finds a live local binding whose Owner or
// PreparedOwner may keep storage of the ArenaDomain valid: its proven domain
// is this one, or its domain is unproved (a match, a call result, an
// aggregate holding an owner). A binding proven to come from another domain
// is independent. Parameters are excluded: a caller sees a callee's Reset
// through ArenaParameterResets and checks its own live owners there.
// Rules: rules/memory/owner.md — §§4(1)–(4); rules/memory/arena.md — §133(2).
func (a *Analyzer) ownerCarrierDependency(domain, owner string, names []string) (string, lexer.Token, bool, bool) {
	for _, name := range names {
		if name == owner {
			continue
		}
		symbol := a.symbols.get(name)
		if !symbol.Local || a.isOwnParameterSymbol(symbol) {
			continue
		}
		if _, unavailable := a.availabilityStates[name]; unavailable {
			continue
		}
		if !typeContainsOwnerCarrier(symbol.Type, map[string]bool{}) {
			continue
		}
		proven, known := a.preparedOwnerDomains[sourceTokenLocation(symbol.Token)]
		if known && proven != domain {
			continue
		}
		return name, symbol.Token, known, true
	}
	return "", lexer.Token{}, false, false
}

// isOwnParameterSymbol reports the current callable's own parameter binding
// (not a shadowing local of the same name).
// Rules: rules/memory/owner.md — §4(2); rules/memory/arena.md — §68(3)–(4).
func (a *Analyzer) isOwnParameterSymbol(symbol Symbol) bool {
	for _, parameter := range a.currentFunctionMetadata.Parameters {
		if parameter.Name == symbol.Name && sourceTokenLocation(parameter.Token) == sourceTokenLocation(symbol.Token) {
			return true
		}
	}
	return false
}

// inferArenaNewOwner types `arena.NewOwner[T](arguments...)`, the direct
// constructor-selection family: it first resolves T's initialization exactly
// as `new T(arguments...)` would (the init overload with its parameter types
// and passing modes, or T's implicit default when no init applies), so
// argument evaluation, consumption and initializer effects are the ordinary
// call semantics, then fixes the result type from that selection:
// Result[Owner[T], AllocationError] for an infallible initialization and
// Result[Owner[T], OwnerCreationError[E]] for an initializer with error E.
// The receiver needs exclusive mutable authority for the whole invocation
// (B1); construction may allocate; the issued Owner depends on the
// receiver's ArenaDomain. There is no catch-all overload, no return-type
// selection and no relocation of a separately completed T.
//
// Rules:
//   - rules/memory/owner.md — §§5(2), 5(5), 5(7)–(10), 9(3)–(4)
//   - rules/memory/arena.md — §133
//   - rules/declarations/impl.md — §§15–16
func (a *Analyzer) inferArenaNewOwner(expr *ast.CallExpression, receiver *ast.Identifier, symbol Symbol, domain, owner string) (Type, expressionValue, bool) {
	invalid := func() (Type, expressionValue, bool) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	if len(expr.GenericArguments) != 1 {
		a.addErrorAtToken(expr.Token, "Arena.NewOwner requires exactly 1 type argument, got %d", len(expr.GenericArguments))
		return invalid()
	}
	if !a.canWriteThroughSymbol(symbol) {
		a.addErrorAtTokenWithMetadata(receiver.Token, diagnostics.BorrowMutableAuthority,
			"Arena mutation requires a mutable owned binding or ref mut Arena. A shared reference does not grant mutable authority.",
			"Arena.NewOwner requires mutable arena %s", receiver.Value)
		a.explainAuthority(diagnostics.BorrowMutableAuthority, receiver.Token, receiver)
		return invalid()
	}
	payload, resolved := a.resolveType(expr.GenericArguments[0])
	if !resolved {
		return invalid()
	}
	if !typeMentionsGenericParameter(payload) && !compilerKnownSizedType(payload) {
		a.addErrorAtTokenWithMetadata(expr.GenericArguments[0].Token, diagnostics.ArenaUnsizedAllocationType,
			"Construct a concrete type with complete sized layout.",
			"Arena.NewOwner requires a sized type with complete layout, got %s", typeDisplayName(payload))
		return invalid()
	}
	if !a.validateOwnerPayloadTypes(expr.GenericArguments[0].Token, a.intrinsicGenericType("Owner", payload)) {
		return invalid()
	}
	construction := &ast.NewExpression{Token: expr.Token, Type: expr.GenericArguments[0], Arguments: expr.Arguments}
	constructed, _ := a.inferNewExpression(construction, true)
	if constructed.Kind == InvalidType {
		return invalid()
	}
	selected, ok := a.resolvedConstructions[construction]
	if !ok {
		return invalid()
	}
	carrier := a.intrinsicGenericType("Owner", selected.Target)
	failure := a.types["AllocationError"]
	if selected.ErrorType != nil {
		failure = a.intrinsicGenericType("OwnerCreationError", *selected.ErrorType)
	}
	a.checkDefaultArenaPositiveStorage(domain, "NewOwner", owner, expr)
	a.recordArenaEffect(ArenaEffectAllocate, receiver.Value, domain, expr.Token, true)
	resolvedSelection := selected
	a.resolvedOwnerProductions[expr] = ResolvedOwnerProduction{Kind: OwnerProductionNew, Payload: selected.Target, Carrier: carrier,
		Domain: domain, Owner: owner, Construction: &resolvedSelection, InitializerError: selected.ErrorType}
	return arenaResultType(carrier, failure), expressionValue{Display: expr.String()}, true
}

// localOwnedArenaDomains maps the ArenaDomain of every owned (not borrowed)
// local Arena binding of the current callable to its declaration token. Such
// an Arena ends at its scope exit, so storage it backs cannot outlive it.
// Rules: rules/memory/arena.md — §§43–46; rules/memory/owner.md — §4(2).
func (a *Analyzer) localOwnedArenaDomains() map[string]lexer.Token {
	domains := map[string]lexer.Token{}
	for binding, held := range a.heldArenas {
		if symbol, known := a.symbols.lookup(binding); known && symbol.Local && symbol.Type.Kind != ReferenceType {
			for _, arena := range held {
				domains[arena.domain] = symbol.Token
			}
		}
	}
	for _, symbol := range a.symbols.all() {
		if !symbol.Local || symbol.Type.Kind == ReferenceType || symbol.Type.Name != "Arena" || symbol.Type.ArenaDomainID == "" || a.isOwnParameterSymbol(symbol) {
			continue
		}
		domains[symbol.Type.ArenaDomainID] = symbol.Token
	}
	return domains
}

// ownParameterSource reports a value that is (a move of) the callable's own
// parameter: caller-owned storage that a local Arena cannot back.
// Rules: rules/memory/owner.md — §4(2); rules/memory/arena.md — §68(3)–(4).
func (a *Analyzer) ownParameterSource(expr ast.Expression) bool {
	if move, ok := expr.(*ast.PrefixExpression); ok && move.Operator == "<-" {
		expr = move.Right
	}
	identifier, ok := expr.(*ast.Identifier)
	if !ok {
		return false
	}
	symbol, exists := a.symbols.lookup(identifier.Value)
	return exists && a.isOwnParameterSymbol(symbol)
}

// rejectOwnerCarrierEscape rejects moving an Owner or PreparedOwner whose
// storage belongs to a local owned Arena to a holder that outlives that
// Arena: the callable's result, or a binding declared before the Arena. A
// carrier whose domain cannot be proven is rejected as unproven when any
// local owned Arena could back it. Returns whether a diagnostic was issued.
//
// Rules:
//   - rules/memory/owner.md — §§2(3), 4(2), 6(3)
//   - rules/memory/arena.md — §§43–46, 133(2)
func (a *Analyzer) rejectOwnerCarrierEscape(value ast.Expression, valueType Type, holder string, holderToken *lexer.Token, site lexer.Token) bool {
	if token := expressionToken(value); token.Line > 0 {
		site = token
	}
	if !typeContainsOwnerCarrier(valueType, map[string]bool{}) || a.ownParameterSource(value) {
		return false
	}
	arenas := a.localOwnedArenaDomains()
	if len(arenas) == 0 {
		return false
	}
	outlives := func(arena lexer.Token) bool {
		if holderToken == nil {
			return true
		}
		return holderToken.File == arena.File && (holderToken.Line < arena.Line || holderToken.Line == arena.Line && holderToken.Column < arena.Column)
	}
	domain, proven := a.preparedOwnerSourceDomain(value)
	if proven {
		arena, local := arenas[domain]
		if !local || !outlives(arena) {
			return false
		}
		a.addErrorAtTokenWithMetadataAndPrevious(site, arena, diagnostics.EscapeLocalStorage,
			"An Owner or PreparedOwner keeps its Arena storage valid; the local Arena ends at its scope exit. Take the payload out with Owner[T].Take, or allocate from an Arena the holder can outlive.",
			"%s cannot outlive the local Arena that backs its storage", holder)
		return true
	}
	for _, arena := range arenas {
		if outlives(arena) {
			before := len(a.errors)
			a.addErrorAtTokenWithMetadataAndPrevious(site, arena, diagnostics.EscapeProvenanceUnknown,
				"The compiler cannot prove that this Owner or PreparedOwner does not use storage of a local Arena that ends at its scope exit.",
				"%s may outlive the local Arena that backs its storage", holder)
			if len(a.errors) > before {
				a.errors[len(a.errors)-1].ProofState = diagnostics.ProofUnproven
			}
			return true
		}
	}
	return false
}
