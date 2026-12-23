package semantic

import (
	"errors"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// openErrorIdentity is the nominal identity of the open root `error`.
const openErrorIdentity = "core::error"

// internOpenError interns the open root `error` as the compiler-owned closed
// union of the program's concrete error types. The value keeps the concrete
// type as its active variant and that type's value as the payload, so widening
// loses nothing and needs no allocation.
// Rules: rules/errors/errorhandling.md — §§ 2.1, 4.1.
func (b *builder) internOpenError() (TypeID, error) {
	if b.maxPackage < stringValuePackage {
		return 0, &UnsupportedFeatureError{Feature: "type error", Package: b.maxPackage}
	}
	id, err := b.internUnionType(b.analyzer.OpenErrorType())
	if err != nil {
		// The program's own spelling is `error`; name the member that has no
		// representation yet beside it.
		var member *UnsupportedFeatureError
		if errors.As(err, &member) {
			return 0, &UnsupportedFeatureError{Feature: "type error (its member " + member.Feature + ")", Package: b.maxPackage}
		}
		return 0, err
	}
	// Sema treats an open error as a value that may own its payload, so every
	// holder of one is moved and cleaned up; the representation says the same
	// even when no declared error owns anything.
	for index := range b.module.Unions {
		if b.module.Unions[index].TypeID == id {
			b.module.Unions[index].TriviallyDestructible = false
			b.module.Unions[index].CopyClassification = string(sema.CopyClassificationOf(sema.Type{Name: "error", Kind: sema.ErrorRootType}))
		}
	}
	return id, nil
}

// openErrorDestruction is the destruction of an open error: the active
// concrete error's own destruction, and nothing for an error without one.
// Rules: rules/errors/errorhandling.md — § 29; rules/memory/destruction.md — § 7.3.
func (b *builder) openErrorDestruction() (sema.Type, sema.ResolvedDestructionPlan, sema.DestructionPlanSet) {
	typ := b.analyzer.OpenErrorType()
	plans := sema.ResolveDestructionPlans(typ)
	plan, _ := plans.Plan(plans.Root)
	plan.Kind, plan.VariantFamily = sema.DestructionVariant, "union"
	return typ, plan, plans
}

// openError reports whether a type is the representation of the open root.
// Rules: rules/errors/errorhandling.md — § 2.1.
func (fb *functionBuilder) openError(id TypeID) bool {
	typ, ok := fb.owner.module.Types.Lookup(id)
	return ok && typ.Kind == TypeUnion && typ.Identity == openErrorIdentity
}

// widenError gives a concrete error value the type of the channel it enters.
// A value that already has that type passes unchanged; the open root wraps it
// in the variant of its concrete type, moving an owned payload.
// Rules: rules/errors/errorhandling.md — §§ 2.1, 12.1.
func (fb *functionBuilder) widenError(value builtValue, channel TypeID, token lexer.Token) (builtValue, error) {
	if value.typ == channel {
		return value, nil
	}
	if !fb.openError(channel) {
		return builtValue{}, fb.unsupported("error value outside its declared channel", token)
	}
	variant, ok := fb.openErrorVariant(channel, value.typ)
	if !ok {
		return builtValue{}, fb.unsupported("widening an error type that itself stores an open error", token)
	}
	action := UnionPayloadConstructDirect
	if trivialDestruction(fb.owner.module, value.typ) {
		action = UnionPayloadCopyTrivial
	}
	return fb.result(Operation{Kind: OpUnionConstruct, UnionVariant: variant, Operands: []ValueID{value.id},
		PayloadActions: []UnionPayloadAction{action}, Location: location(token)}, channel), nil
}

// propagatedErr is the Err state of the enclosing Result a failure leaves
// through, widened when that channel is the open root.
// Rules: rules/errors/errorhandling.md — §§ 11, 12.1.
func (fb *functionBuilder) propagatedErr(value builtValue, enclosing TypeID, token lexer.Token) (builtValue, error) {
	typ, ok := fb.owner.module.Types.Lookup(enclosing)
	if !ok || typ.Kind != TypeResult {
		return builtValue{}, fb.unsupported("error propagation without an enclosing Result", token)
	}
	failure, err := fb.widenError(value, typ.Error, token)
	if err != nil {
		return builtValue{}, err
	}
	return fb.result(Operation{Kind: OpResultErr, Operands: []ValueID{failure.id}, Location: location(token)}, enclosing), nil
}

// openErrorVariant is the variant of the open root that holds one concrete
// error type.
// Rules: rules/errors/errorhandling.md — § 2.1.
func (fb *functionBuilder) openErrorVariant(open, concrete TypeID) (UnionVariantIndex, bool) {
	definition, ok := fb.owner.unionDefinition(open)
	if !ok {
		return 0, false
	}
	for _, variant := range definition.Variants {
		if variant.Payload == concrete {
			return variant.Index, true
		}
	}
	return 0, false
}

// concreteErrorSource is the concrete error type of an expression that an
// `error` context widens; an expression that already is an open error has none.
// Rules: rules/errors/errorhandling.md — § 2.1.
func (fb *functionBuilder) concreteErrorSource(expr ast.Expression, expected TypeID) (TypeID, bool, error) {
	if expected == 0 || !fb.openError(expected) {
		return 0, false, nil
	}
	typ, ok := fb.owner.analyzer.ResolvedTypeOf(expr)
	if !ok {
		return 0, false, nil
	}
	typ = fb.owner.concreteType(typ)
	if typ.Kind == sema.ErrorRootType || !typ.ErrorAssignable {
		return 0, false, nil
	}
	id, err := fb.owner.internType(typ)
	return id, err == nil && id != expected, err
}

// narrowOpenError tests an open error for the concrete type a pattern names
// and continues on that edge with the concrete error; every other error leaves
// for other. A concrete channel passes unchanged. An error observed in its
// Place is narrowed through that Place, so it stays whole for later arms; an
// error value is copied out for the test, which an owned one does not allow.
// Rules: rules/errors/errorhandling.md — §§ 15.3, 20, 27.2b;
// rules/control-flow/flowcontrol_match.md — § 28.
func (fb *functionBuilder) narrowOpenError(value, place builtValue, name string, meta Operation, other *Block, boolType TypeID, token lexer.Token) (builtValue, builtValue, string, error) {
	dot := strings.LastIndex(name, ".")
	if !fb.openError(value.typ) {
		return value, place, name[dot+1:], nil
	}
	definition, _ := fb.owner.unionDefinition(value.typ)
	for _, variant := range definition.Variants {
		payload, ok := fb.owner.sourceTypeOf(variant.Payload)
		if !ok || dot < 0 || sema.TypeDisplayName(payload) != name[:dot] {
			continue
		}
		if place.id == 0 && !trivialDestruction(fb.owner.module, variant.Payload) {
			return builtValue{}, builtValue{}, "", fb.unsupported("a try handler that narrows an open error to a concrete error that owns a resource", token)
		}
		test := meta
		test.Kind, test.Operands, test.UnionVariant = OpUnionIsVariant, []ValueID{value.id}, variant.Index
		condition := fb.result(test, boolType)
		selected := fb.newBlock()
		branch := meta
		branch.Kind, branch.Operands = OpCondBranch, []ValueID{condition.id}
		branch.Successors = []BranchTarget{{Block: selected.ID}, {Block: other.ID}}
		fb.emit(branch)
		fb.current = selected
		if place.id == 0 {
			read := meta
			read.Kind, read.Operands, read.UnionVariant = OpUnionUnwrapPayload, []ValueID{value.id}, variant.Index
			read.PayloadActions = []UnionPayloadAction{UnionPayloadCopyTrivial}
			return fb.result(read, variant.Payload), place, name[dot+1:], nil
		}
		facts := &PlaceMetadata{}
		if source := definitionPlace(fb, place.id); source != nil {
			copied := *source
			facts = &copied
		}
		facts.VariantProven = true
		container, _ := fb.owner.module.Types.Lookup(place.typ)
		place = fb.placeResult(Operation{
			Kind: OpPlaceUnionPayload, Operands: []ValueID{place.id}, UnionVariant: variant.Index,
			VariantGuard: condition.id, Place: facts, Location: meta.Location,
		}, fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: variant.Payload, Mutable: container.Mutable}))
		read := Operation{Kind: OpPlaceRead, Operands: []ValueID{place.id}, Location: meta.Location}
		if !trivialDestruction(fb.owner.module, variant.Payload) {
			read.PlaceReadMode = PlaceReadObserve
		}
		value = fb.result(read, variant.Payload)
		return value, place, name[dot+1:], nil
	}
	return builtValue{}, builtValue{}, "", fb.unsupported("open error pattern without a represented concrete type", token)
}
