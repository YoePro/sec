package sema

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// emptyReceiverField is a field of self that a method moved out of or
// discarded and has not given a value again.
type emptyReceiverField struct {
	name  string
	typ   Type
	ended lexer.Token
	maybe bool
}

// emptyReceiverFields lists the fields of self without a value here. init and
// free have their own rules, and a lambda or defer body does not end the method.
// Rules: rules/memory/ownership.md — § 9.
func (a *Analyzer) emptyReceiverFields() []emptyReceiverField {
	function := a.currentFunctionMetadata
	if a.summaryPass || a.inLambda || a.inDeferBlock || !functionUsesReceiver(function) || function.Initializer || function.CustomFree {
		return nil
	}
	fields := []emptyReceiverField{}
	for _, key := range slices.Sorted(maps.Keys(a.availabilityStates)) {
		if name, ok := strings.CutPrefix(key, "self."); ok {
			typ := a.receiverFieldTypes[sourceTokenLocation(a.availabilityStates[key].Source)]
			if typ.Kind != "" && !requiresOwnershipTransfer(typ) && TriviallyDestructible(typ) {
				continue // A plain value is copied out, not moved.
			}
			fields = append(fields, emptyReceiverField{name: name, typ: typ, ended: a.availabilityStates[key].Source, maybe: isConditionallyUnavailable(a.availabilityStates[key])})
		}
	}
	return fields
}

// reportEmptyReceiverFields rejects a method or accessor that ends with fields
// that hold no value: the caller still owns the whole instance and has no way
// to know. Each return, the end of the body and each error try passes on is an
// end.
// Rules: rules/memory/ownership.md — § 9.
func (a *Analyzer) reportEmptyReceiverFields(fields []emptyReceiverField) {
	function := a.currentFunctionMetadata
	for _, field := range fields {
		if typeMentionsGenericParameter(field.typ) {
			// `return self.value` copies a plain T and moves an owned one, so
			// each concrete type decides (monomorphization.md § 11.2).
			template := sourceTokenLocation(function.Token)
			if !slices.ContainsFunc(a.genericEmptyFields[template], func(known emptyReceiverField) bool { return known.ended == field.ended }) {
				a.genericEmptyFields[template] = append(a.genericEmptyFields[template], field)
			}
			continue
		}
		ending := "leaves"
		if field.maybe {
			ending = "may leave"
		}
		a.addErrorAtTokenWithMetadata(field.ended, diagnostics.ReceiverFieldLeftEmpty,
			"Give self."+field.name+" a new value on every path out of the method, or declare it Option[T] and set it to None.",
			"method %s %s field %s without a value", function.Name, ending, field.name)
	}
}

// validateGenericEmptyFields decides the deferred fields of every generic
// method for each concrete type it is called with.
// Rules: rules/memory/ownership.md — § 9;
// rules/compiler/monomorphization.md — § 11.2.
func (a *Analyzer) validateGenericEmptyFields() {
	reported := map[string]bool{}
	a.walkConcreteGenericRequirements(func(demand concreteGenericRequirement) {
		for _, field := range a.genericEmptyFields[demand.template] {
			typ := substituteGenericType(field.typ, demand.substitution)
			if typeMentionsGenericParameter(typ) || !requiresOwnershipTransfer(typ) && TriviallyDestructible(typ) {
				continue
			}
			key := fmt.Sprint(sourceTokenLocation(demand.call), sourceTokenLocation(field.ended))
			if reported[key] {
				continue
			}
			reported[key] = true
			before := len(a.errors)
			a.addErrorAtTokenWithMetadataAndPrevious(demand.call, field.ended, diagnostics.ReceiverFieldLeftEmpty,
				"Call the method only with types that can be copied, or change it to give the field a new value.",
				"with type %s this call leaves field %s without a value", typeDisplayName(typ), field.name)
			a.attachInstantiationTrace(before, demand.trace)
		}
	})
}
