package semantic

import (
	"fmt"
	"math/big"

	"sec/internal/layout"
)

// LayoutProjectionKind is the family of one modeled representation
// projection (P24-34/35).
type LayoutProjectionKind string

const (
	LayoutProjectField   LayoutProjectionKind = "field"
	LayoutProjectElement LayoutProjectionKind = "element"
	LayoutProjectVariant LayoutProjectionKind = "variant"
)

// LayoutProjection is the physical model of one field, element or variant
// projection, derived only from the base's resolved layout record and the
// projection's existing proof; it is what later address lowering consumes
// (package24 §§ 36-38).
//
//   - field: exact field identity and its recorded byte Offset (never the
//     declaration ordinal); a zero-sized field keeps its identity;
//   - element: a constant proven index gives the exact Offset = index ×
//     ElementStride; a dynamic index gives Index/Stride with the bounds Guard
//     (runtime check) or static Proof; NoElement marks N = 0 or a zero-sized
//     element, where no element address exists;
//   - variant: the active-variant Proof, the Tag value and the payload
//     Offset of the selected tagged layout, plus the P17 payload action of a
//     value-form unwrap.
type LayoutProjection struct {
	Kind      LayoutProjectionKind
	Base      LayoutRefID
	Field     StructFieldID
	Variant   UnionVariantIndex
	Offset    *big.Int
	Index     ValueID
	Stride    *big.Int
	Guard     ValueID
	Proof     string
	Tag       *big.Int
	Action    UnionPayloadAction
	NoElement bool
}

// Projection proofs.
const (
	ProjectionProofFieldIdentity = "field-identity"
	ProjectionProofActiveVariant = "active-variant"
)

// isLayoutProjection reports whether kind is a field, element or variant
// projection the layout model covers.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 36–38.
func isLayoutProjection(kind OpKind) bool {
	switch kind {
	case OpPlaceField, OpPlaceArrayElement, OpPlaceUnionPayload, OpArrayExtract, OpArrayReplace, OpUnionUnwrapPayload, OpUnionUnwrapField:
		return true
	}
	return false
}

// projectionContext indexes one function's values for projection modeling.
type projectionContext struct {
	module       *Module
	values       map[ValueID]Value
	constants    map[ValueID]*big.Int
	placeLayouts map[ValueID]LayoutRefID
	byType       map[TypeID]LayoutRefID
}

// newProjectionContext indexes fn's value types, integer constants and
// Place layouts, and the module's non-reference records by type.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 31, 36–38.
func newProjectionContext(module *Module, fn *Function) projectionContext {
	ctx := projectionContext{module: module, values: map[ValueID]Value{}, constants: map[ValueID]*big.Int{},
		placeLayouts: map[ValueID]LayoutRefID{}, byType: map[TypeID]LayoutRefID{}}
	for _, record := range module.Layouts {
		if record.ReferencePolicy == "" {
			ctx.byType[record.Type] = record.ID
		}
	}
	for _, parameter := range fn.Parameters {
		ctx.values[parameter.Value.ID] = parameter.Value
	}
	for _, b := range fn.Blocks {
		for _, v := range b.Parameters {
			ctx.values[v.ID] = v
		}
		for _, op := range b.Operations {
			for _, v := range op.Results {
				ctx.values[v.ID] = v
			}
			if len(op.Results) == 0 {
				continue
			}
			if op.Kind == OpConstInt && op.Integer != nil {
				ctx.constants[op.Results[0].ID] = op.Integer
			}
			if op.Place != nil && op.Place.Layout != 0 {
				ctx.placeLayouts[op.Results[0].ID] = op.Place.Layout
			}
		}
	}
	return ctx
}

// ProjectionModelOf derives the layout model of one projection in fn. It
// reports false for an operation that is not a projection or whose base has
// no layout ref (a module analyzed without a plan), and an error when the
// base layout is unresolved or the projection's identity or proof does not
// fit it.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 36–38;
// rules/mlir/semantic-ir/sec_semantic_ir_layout_package24.md — §§ 6, 8.
func ProjectionModelOf(module *Module, fn *Function, op Operation) (LayoutProjection, bool, error) {
	if !isLayoutProjection(op.Kind) || len(op.Operands) == 0 {
		return LayoutProjection{}, false, nil
	}
	return newProjectionContext(module, fn).model(op)
}

// model derives one projection from its base record and existing proof.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 36–38.
func (ctx projectionContext) model(op Operation) (LayoutProjection, bool, error) {
	base := ctx.placeLayouts[op.Operands[0]]
	if base == 0 {
		base = ctx.byType[projectionBaseType(ctx.module.Types, ctx.values[op.Operands[0]].Type)]
	}
	if base == 0 {
		return LayoutProjection{}, false, nil
	}
	record, err := ctx.module.resolvedLayoutRecord(base, string(op.Kind)+" base")
	if err != nil {
		return LayoutProjection{}, true, err
	}
	switch op.Kind {
	case OpPlaceField:
		offset, err := ctx.module.LayoutFieldOffset(base, op.StructField)
		if err != nil {
			return LayoutProjection{}, true, err
		}
		return LayoutProjection{Kind: LayoutProjectField, Base: base, Field: op.StructField, Offset: offset, Proof: ProjectionProofFieldIdentity}, true, nil
	case OpPlaceArrayElement, OpArrayExtract, OpArrayReplace:
		return ctx.element(op, record)
	default:
		return ctx.variant(op, record)
	}
}

// element models a fixed-array element projection: index × stride under a
// bounds proof, and no element address for N = 0 or a zero-sized element.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 34, 37;
// rules/memory/layout.md — §§ 9, 47.4(1).
func (ctx projectionContext) element(op Operation, record LayoutRecord) (LayoutProjection, bool, error) {
	if record.Kind != layout.LayoutArray && record.Kind != layout.LayoutNamed || record.ElementCount == nil || record.ElementStride == nil || len(op.Operands) < 2 {
		return LayoutProjection{}, true, fmt.Errorf("%s needs a fixed-array base layout (layout #%d is %s)", op.Kind, record.ID, record.Kind)
	}
	projection := LayoutProjection{Kind: LayoutProjectElement, Base: record.ID, Index: op.Operands[1], Stride: new(big.Int).Set(record.ElementStride),
		Guard: op.ArrayGuard, Proof: string(op.ArrayProofKind)}
	if record.ElementCount.Sign() == 0 || record.ElementStride.Sign() == 0 {
		// N = 0 has no element; a zero-sized element has identity but no
		// distinct address. Neither yields an element address.
		projection.NoElement = true
		if record.ElementCount.Sign() == 0 && op.ArrayCheckKind != ArrayIndexRuntimeCheck {
			return LayoutProjection{}, true, fmt.Errorf("%s claims a static bounds proof for an element of a zero-length array (layout #%d)", op.Kind, record.ID)
		}
		return projection, true, nil
	}
	index := op.Integer
	if index == nil {
		index = ctx.constants[op.Operands[1]]
	}
	if index == nil || op.ArrayCheckKind == ArrayIndexRuntimeCheck {
		if op.ArrayCheckKind == ArrayIndexRuntimeCheck && op.ArrayGuard == 0 {
			return LayoutProjection{}, true, fmt.Errorf("%s with a dynamic index needs its bounds guard", op.Kind)
		}
		return projection, true, nil
	}
	if index.Sign() < 0 || index.Cmp(record.ElementCount) >= 0 {
		return LayoutProjection{}, true, fmt.Errorf("%s constant index %s is outside layout #%d (count %s)", op.Kind, index, record.ID, record.ElementCount)
	}
	projection.Offset = new(big.Int).Mul(index, record.ElementStride)
	return projection, true, nil
}

// variant models a variant projection: the payload offset and tag of the
// selected variant under the active-variant proof the existing verifier
// enforces, plus the P17 payload action of a value-form unwrap.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 35, 38;
// rules/memory/layout.md — § 15(9).
func (ctx projectionContext) variant(op Operation, record LayoutRecord) (LayoutProjection, bool, error) {
	if record.Kind != layout.LayoutVariant {
		return LayoutProjection{}, true, fmt.Errorf("%s needs a tagged-union base layout (layout #%d is %s)", op.Kind, record.ID, record.Kind)
	}
	if op.Kind == OpPlaceUnionPayload && (op.Place == nil || !op.Place.VariantProven) {
		return LayoutProjection{}, true, fmt.Errorf("%s has no active-variant proof", op.Kind)
	}
	for _, variant := range record.Variants {
		if variant.Index != int(op.UnionVariant) {
			continue
		}
		projection := LayoutProjection{Kind: LayoutProjectVariant, Base: record.ID, Variant: op.UnionVariant, Offset: new(big.Int).Set(variant.Offset),
			Tag: new(big.Int).Set(variant.Tag), Guard: op.VariantGuard, Proof: ProjectionProofActiveVariant}
		if len(op.PayloadActions) == 1 {
			projection.Action = op.PayloadActions[0]
		}
		return projection, true, nil
	}
	return LayoutProjection{}, true, fmt.Errorf("%s projects variant #%d outside layout #%d", op.Kind, op.UnionVariant, record.ID)
}

// verifyProjectionModels requires every projection of fn whose base carries
// a layout ref to have a model consistent with its base layout.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 34–38.
func verifyProjectionModels(module *Module, fn *Function) error {
	ctx := newProjectionContext(module, fn)
	for _, b := range fn.Blocks {
		for _, op := range b.Operations {
			if !isLayoutProjection(op.Kind) || len(op.Operands) == 0 {
				continue
			}
			if _, _, err := ctx.model(op); err != nil {
				return fmt.Errorf("%s: %w", fn.ID, err)
			}
		}
	}
	return nil
}

// projectionBaseType is the aggregate a projection operand denotes: the
// element of a Place operand, otherwise the operand's own type.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 36–38.
func projectionBaseType(types *TypeTable, operand TypeID) TypeID {
	if typ, ok := types.Lookup(operand); ok && typ.Kind == TypePlace {
		return typ.Element
	}
	return operand
}
