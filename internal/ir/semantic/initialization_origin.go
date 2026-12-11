package semantic

import (
	"fmt"
	"strings"

	"sec/internal/sema"
)

// DefaultContext names where a compiler-synthesized default value is used:
// the omitted initializer of a declaration, an omitted struct-literal field,
// an omitted union payload field, a field inside an aggregate default, or the
// element of a fixed-array default.
type DefaultContext string

const (
	DefaultContextDeclaration  DefaultContext = "declaration"
	DefaultContextOmittedField DefaultContext = "omitted-field"
	DefaultContextPayloadField DefaultContext = "payload-field"
	DefaultContextAggregate    DefaultContext = "aggregate-field"
	DefaultContextArrayElement DefaultContext = "array-element"
)

// DefaultOrigin records, on the operation that produces a synthesized
// default, the context that requested it and the Sema default kind that
// determined its value (primitive, named, range- or membership-derived,
// explicit type default, enum, struct, array, union, Arena, collection,
// empty set, or the empty owning dynamic array). Explicitly written values carry no DefaultOrigin.
//
// Rules:
//   - rules/types/default_values.md — "Backend lowering", A.5–A.9, § 65A
//   - rules/declarations/struct.md — omitted fields
//   - rules/collections/collections.md — § 6.2
type DefaultOrigin struct {
	Context DefaultContext
	Kind    sema.DefaultKind
}

// InitializationKind marks whether a declaration's storage receives an
// explicitly written initializer or a compiler-synthesized default.
type InitializationKind string

const (
	InitializationExplicit InitializationKind = "explicit"
	InitializationDefault  InitializationKind = "default"
)

// markDefaultOrigin stamps the DefaultOrigin on the operation of the current
// block that produced value. A value without a producer in the current block
// (a parameter or block argument) is left unchanged.
// Rules: rules/types/default_values.md — "Backend lowering".
func (fb *functionBuilder) markDefaultOrigin(value ValueID, context DefaultContext, kind sema.DefaultKind) {
	if kind == "" || kind == sema.NoDefault {
		return
	}
	if op := fb.currentProducer(value); op != nil && op.DefaultOrigin == nil {
		op.DefaultOrigin = &DefaultOrigin{Context: context, Kind: kind}
	}
}

// markDeclarationInitialization stamps the initialization kind on the latest
// storage.init or own.initialize-place of the current block that stores value.
// Rules: rules/types/default_values.md — "Backend lowering", A.5.
func (fb *functionBuilder) markDeclarationInitialization(value ValueID, kind InitializationKind) {
	operations := fb.current.Operations
	for index := len(operations) - 1; index >= 0; index-- {
		op := &operations[index]
		switch {
		case op.Kind == OpStorageInit && len(op.Operands) == 1 && op.Operands[0] == value,
			op.Kind == OpOwnInitializePlace && len(op.Operands) == 2 && op.Operands[1] == value:
			op.Initialization = kind
			return
		}
	}
}

// currentProducer returns the operation of the current block that produced
// value, or nil.
// Rules: rules/types/default_values.md — "Backend lowering".
func (fb *functionBuilder) currentProducer(value ValueID) *Operation {
	if fb.current == nil {
		return nil
	}
	operations := fb.current.Operations
	for index := len(operations) - 1; index >= 0; index-- {
		for _, result := range operations[index].Results {
			if result.ID == value {
				return &operations[index]
			}
		}
	}
	return nil
}

// formatInitializationOrigin prints the default origin and initialization
// kind of one operation.
// Rules: rules/types/default_values.md — "Backend lowering".
func formatInitializationOrigin(out *strings.Builder, op Operation) {
	if op.DefaultOrigin != nil {
		fmt.Fprintf(out, " default-origin=%s/%s", op.DefaultOrigin.Context, op.DefaultOrigin.Kind)
	}
	if op.Initialization != "" {
		fmt.Fprintf(out, " init=%s", op.Initialization)
	}
}

// verifyInitializationOrigins checks the vocabulary and placement of default
// origins and declaration initialization kinds, and that a declaration marked
// default stores a value produced as a declaration default while one marked
// explicit does not.
// Rules: rules/types/default_values.md — "Backend lowering", A.5–A.9.
func verifyInitializationOrigins(fn *Function) error {
	producers := map[ValueID]*Operation{}
	for _, block := range fn.Blocks {
		for index := range block.Operations {
			op := &block.Operations[index]
			for _, result := range op.Results {
				producers[result.ID] = op
			}
		}
	}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			if origin := op.DefaultOrigin; origin != nil {
				if len(op.Results) != 1 {
					return fmt.Errorf("%s with a default origin must produce one value", op.Kind)
				}
				switch origin.Context {
				case DefaultContextDeclaration, DefaultContextOmittedField, DefaultContextPayloadField, DefaultContextAggregate, DefaultContextArrayElement:
				default:
					return fmt.Errorf("unknown default context %q", origin.Context)
				}
				if !knownDefaultKind(origin.Kind) {
					return fmt.Errorf("unknown default kind %q", origin.Kind)
				}
			}
			if op.Initialization == "" {
				continue
			}
			var stored ValueID
			switch {
			case op.Kind == OpStorageInit && len(op.Operands) == 1:
				stored = op.Operands[0]
			case op.Kind == OpOwnInitializePlace && len(op.Operands) == 2:
				stored = op.Operands[1]
			default:
				return fmt.Errorf("%s cannot carry an initialization kind", op.Kind)
			}
			producer := producers[stored]
			declarationDefault := producer != nil && producer.DefaultOrigin != nil && producer.DefaultOrigin.Context == DefaultContextDeclaration
			switch op.Initialization {
			case InitializationDefault:
				if !declarationDefault {
					return fmt.Errorf("%s marked default stores %%%d, which is not a declaration default", op.Kind, stored)
				}
			case InitializationExplicit:
				if declarationDefault {
					return fmt.Errorf("%s marked explicit stores the declaration default %%%d", op.Kind, stored)
				}
			default:
				return fmt.Errorf("unknown initialization kind %q", op.Initialization)
			}
		}
	}
	return nil
}

// knownDefaultKind reports a Sema default kind a synthesized default can carry.
// Rules: rules/types/default_values.md — A.5–A.9.
func knownDefaultKind(kind sema.DefaultKind) bool {
	switch kind {
	case sema.PrimitiveDefault, sema.NamedDefault, sema.RangeDefault, sema.MembershipDefault, sema.ExplicitTypeDefault,
		sema.StructDefault, sema.ArrayDefault, sema.EmptyDynamicArrayDefault, sema.EnumDefault, sema.UnionDefault,
		sema.ArenaDefault, sema.CollectionDefault, sema.EmptySetDefault:
		return true
	}
	return false
}
