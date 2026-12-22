package semantic

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/sema"
)

// promoteVarArgs applies the C default argument promotions Sema chose to the
// extra arguments of one C variadic call, after every argument was evaluated.
// Rules: rules/platform/ffi.md — § 27; rules/platform/abi.md — § 24;
// sec-mlir-dialect_package25.md — § 22.
func (fb *functionBuilder) promoteVarArgs(call *ast.CallExpression, function sema.Function, values []ValueID) ([]ValueID, error) {
	if function.CVariadicArguments == 0 {
		return values, nil
	}
	if len(values) != len(function.Parameters) {
		return nil, fmt.Errorf("C variadic call has %d argument values for %d arguments", len(values), len(function.Parameters))
	}
	for index := len(sema.DeclaredParameters(function)); index < len(values); index++ {
		target, promotion := fb.owner.analyzer.CVarArgPromotion(function.Parameters[index].Type)
		if promotion == "" {
			continue
		}
		typ, err := fb.owner.internType(target)
		if err != nil {
			return nil, err
		}
		promoted := fb.result(Operation{Kind: OpVarArgPromote, Operands: []ValueID{values[index]}, Promotion: promotion, VarArg: index, Location: location(expressionToken(call.Arguments[index]))}, typ)
		values[index] = promoted.id
	}
	return values, nil
}

// varArgPromotions maps each C default argument promotion to its result.
// Rules: rules/platform/ffi.md — § 27.
var varArgPromotions = map[string]string{
	"float-to-double":  "c::double",
	"bool-to-int":      "c::int",
	"signed-to-int":    "c::int",
	"unsigned-to-int":  "c::int",
	"unsigned-to-uint": "c::uint",
}

// promotedCType reports whether a C scalar is never an argument of a variadic
// call as itself. Semantic IR has one type for bool and c::bool.
// Rules: rules/platform/ffi.md — § 27.
func promotedCType(name string) bool {
	switch name {
	case "c::float", "bool", "c::char", "c::schar", "c::uchar", "c::short", "c::ushort":
		return true
	}
	return false
}

// verifyVarArgPromotion checks one abi.vararg-promote.
// Rules: sec_semantic_ir_callable_abi_package25.md — §§ 3, 5; ffi.md — § 27.
func verifyVarArgPromotion(module *Module, op Operation, values map[ValueID]Value) error {
	target, known := varArgPromotions[op.Promotion]
	if !known || len(op.Operands) != 1 || len(op.Results) != 1 {
		return fmt.Errorf("invalid %s %q", op.Kind, op.Promotion)
	}
	source, _ := module.Types.Lookup(values[op.Operands[0]].Type)
	result, _ := module.Types.Lookup(op.Results[0].Type)
	if !promotedCType(source.Name) || result.Name != target || (op.Promotion == "float-to-double") != (source.Name == "c::float") || (op.Promotion == "bool-to-int") != (source.Name == "bool") {
		return fmt.Errorf("%s %s cannot take %q to %q", op.Kind, op.Promotion, source.Name, result.Name)
	}
	return nil
}

// verifyVarArgOperands checks the extra operands of a call: only a C variadic
// callee has them, and each is an already promoted C scalar or a raw pointer
// passed by value.
// Rules: rules/platform/ffi.md — §§ 26–27; package25 § 22.
func verifyVarArgOperands(module *Module, op Operation, callee *Function, values map[ValueID]Value) error {
	if callee.CVariadic && (!callee.Extern || callee.ABI != "C" || !callee.Unsafe) {
		return fmt.Errorf("%s is C variadic but not unsafe extern \"C\"", callee.ID)
	}
	for index := len(callee.Parameters); index < len(op.Operands); index++ {
		typ, _ := module.Types.Lookup(values[op.Operands[index]].Type)
		scalar := len(typ.Name) > 3 && typ.Name[:3] == "c::" && !promotedCType(typ.Name)
		if !scalar && typ.Kind != TypeRawPointer {
			return fmt.Errorf("C variadic operand %d of type %s is not a promoted C value", index, formatType(typ))
		}
		if op.ArgumentActions[index] != ArgumentCopyTrivial {
			return fmt.Errorf("C variadic operand %d has action %q", index, op.ArgumentActions[index])
		}
	}
	return nil
}
