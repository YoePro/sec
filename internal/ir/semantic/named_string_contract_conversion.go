package semantic

import (
	"math/big"
	"strings"

	"sec/internal/lexer"
	"sec/internal/sema"
)

// buildStringLengthContract observes the already evaluated string value using
// canonical scalar or UTF-8 payload byte counts. Exact arbitrary-precision bounds
// beyond the selected uint domain become constant comparisons, never truncated
// constants. Each failure retains the original predicate kind and ordinal.
// Rules: rules/types/contracts.md — §§ 9(4)–(7), 13.1;
// rules/types/types.md — § 9.5(4)–(5);
// rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 14–15, 25.
func (fb *functionBuilder) buildStringLengthContract(predicate sema.ResolvedContractPredicate, value builtValue, boolean TypeID, failIf func(builtValue), token lexer.Token, loc Location) error {
	width := fb.owner.module.PointerWidthBits
	if width == 0 {
		return fb.unsupported("string length contract without selected uint width", token)
	}
	countType := fb.owner.module.Types.Intern(Type{Kind: TypeUint, Name: "uint", TargetSize: true})
	kind := OpStringRuneLength
	if strings.Contains(predicate.Kind, "ByteLen") {
		kind = OpStringByteLength
	}
	count := fb.result(Operation{Kind: kind, Operands: []ValueID{value.id}, Location: loc}, countType)
	bound := predicate.Length
	comparison := IntegerCompareNE
	switch predicate.Kind {
	case "MinLen", "MinByteLen":
		comparison = IntegerCompareLT
	case "MaxLen", "MaxByteLen":
		comparison = IntegerCompareGT
	case "NotEmpty":
		bound, comparison = new(big.Int), IntegerCompareEQ
	}
	if bound == nil || bound.Sign() < 0 {
		return fb.unsupported("string length without resolved nonnegative bound", token)
	}
	if bound.BitLen() > int(width) {
		fails := comparison != IntegerCompareGT
		failIf(fb.result(Operation{Kind: OpConstBool, Bool: &fails, Location: loc}, boolean))
		return nil
	}
	limit := fb.result(Operation{Kind: OpConstInt, Integer: new(big.Int).Set(bound), Location: loc}, countType)
	failIf(fb.result(Operation{Kind: OpIntCompare, IntegerCompare: comparison, Operands: []ValueID{count.id, limit.id}, Location: loc}, boolean))
	return nil
}

// buildStringMembershipPredicate compares the already evaluated string with
// each declared member in source order by ordinal content equality; the first
// match passes. No member is copied and nothing is allocated.
// Rules: rules/types/contracts.md — §§ 5, 13.1; rules/types/types.md — § 9.5;
// rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 14–15, 25.
func (fb *functionBuilder) buildStringMembershipPredicate(predicate sema.ResolvedContractPredicate, value builtValue, carrierType, boolType TypeID, rejected *Block, loc Location) {
	passed := fb.newBlock()
	for _, member := range predicate.Texts {
		constant := fb.result(Operation{Kind: OpConstString, String: member, Location: loc}, carrierType)
		equal := fb.result(Operation{Kind: OpStringEquals, Operands: []ValueID{value.id, constant.id}, Location: loc}, boolType)
		next := fb.newBlock()
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{equal.id}, Successors: []BranchTarget{{Block: passed.ID}, {Block: next.ID}}, Location: loc})
		fb.current = next
	}
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: rejected.ID}}, Location: loc})
	fb.current = passed
}
