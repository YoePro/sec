package sema

import (
	"sec/internal/ast"
)

// AllocationStringToByteArray and AllocationStringToCharArray materialize
// string.ToByteArray() and string.ToCharArray(): a fresh owning byte[] or
// char[] with one element per encoded UTF-8 byte, grown through the active
// allocation context.
const (
	AllocationStringToByteArray AllocationOperationKind = "string-to-byte-array"
	AllocationStringToCharArray AllocationOperationKind = "string-to-char-array"
)

// ResolvedStringArrayMaterializationPlan is the read-only plan of one core
// string-to-array materialization that reads the receiver as a string value
// (P23 string value reads): ToByteArray and ToCharArray of any string, and
// ToRuneArray of a string that is not a Place (a string Place keeps the
// StringView plan, ResolvedRuneArrayMaterializationPlan). Element is "byte",
// "char" or "rune"; Owner is the compiler-internal temporary owner the
// elements are appended to and Allocation its growth plan. The temporary
// never escapes: success moves it into Ok, failure destroys the initialized
// prefix before Err(CollectionError.AllocationFailed).
type ResolvedStringArrayMaterializationPlan struct {
	Element    string
	Owner      DynamicArrayOwner
	Allocation ResolvedAllocationOperationPlan
	ResultType Type
}

// recordStringArrayMaterialization publishes the value-read plan once the
// call has passed its checks.
// Rules: rules/library/core-library.md — § 5.3 (ToByteArray, ToCharArray,
// ToRuneArray); rules/compiler/compiler_known_members.md — `ToByteArray()`,
// `ToCharArray()`, `ToRuneArray()`;
// rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 5, 10-11.
func (a *Analyzer) recordStringArrayMaterialization(call *ast.CallExpression, member *ast.MemberExpression, contract CompilerKnownMember) {
	if a.summaryPass {
		return
	}
	var element string
	var kind AllocationOperationKind
	switch contract.ID {
	case "CKM-STRING-TOBYTEARRAY":
		element, kind = "byte", AllocationStringToByteArray
	case "CKM-STRING-TOCHARARRAY":
		element, kind = "char", AllocationStringToCharArray
	case "CKM-STRING-TORUNEARRAY":
		if _, viewPlan := a.runeArrayMaterializations[call]; viewPlan {
			return
		}
		element, kind = "rune", AllocationStringToRuneArray
	default:
		return
	}
	receiver, ok := a.ResolvedTypeOf(member.Object)
	if !ok || !IsStringValueType(receiver) {
		return
	}
	owner, plan, resultType, ok := a.coreArrayMaterializationOwner(call, member, contract, element, kind, "string-array-materialization")
	if !ok {
		return
	}
	if a.stringArrayMaterializations == nil {
		a.stringArrayMaterializations = map[*ast.CallExpression]ResolvedStringArrayMaterializationPlan{}
	}
	a.stringArrayMaterializations[call] = ResolvedStringArrayMaterializationPlan{Element: element, Owner: owner, Allocation: plan, ResultType: resultType}
}

// ResolvedStringArrayMaterializationOf reads the value-read plan of a core
// string-to-array call; it allocates and infers nothing. The result is
// detached.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 5, 10-11.
func (a *Analyzer) ResolvedStringArrayMaterializationOf(call *ast.CallExpression) (ResolvedStringArrayMaterializationPlan, bool) {
	if a == nil || call == nil {
		return ResolvedStringArrayMaterializationPlan{}, false
	}
	plan, ok := a.stringArrayMaterializations[call]
	if !ok {
		return ResolvedStringArrayMaterializationPlan{}, false
	}
	plan.Owner.Place = clonePlace(plan.Owner.Place)
	plan.Owner.Place.Type = semanticSnapshotType(plan.Owner.Place.Type)
	plan.ResultType = semanticSnapshotType(plan.ResultType)
	plan.Allocation.ArrayType = semanticSnapshotType(plan.Allocation.ArrayType)
	plan.Allocation.ElementType = semanticSnapshotType(plan.Allocation.ElementType)
	plan.Allocation.FailureType = semanticSnapshotType(plan.Allocation.FailureType)
	plan.Allocation.AllocationFailureType = semanticSnapshotType(plan.Allocation.AllocationFailureType)
	plan.Allocation.Receiver = &plan.Owner
	return plan, true
}
