package secmlir

import (
	"fmt"
	"sec/internal/ir/semantic"
	"strings"
)

// operationAttributes retains common proof, match and try provenance as entries
// so operation-specific metadata can join the same MLIR attribute dictionary.
// Rules: rules/compiler/semantic_ir.md — §124(2–3);
// rules/mlir/dialect-versions/sec_mlir_dialect_v6.md — §12;
// rules/mlir/dialect-versions/sec_mlir_dialect_v8.md — match provenance.
func operationAttributes(operation semantic.Operation, synthesized bool) []string {
	var attributes []string
	attribute := func(name, value string) { attributes = append(attributes, name+" = "+value) }
	// P19 §35 / P15 §101: the Ok unwrap carries the same authoritative
	// reference facts as the Result success. Keep them at the dialect boundary
	// so an immediately discarded holder can end its actual borrow.
	if operation.Kind == semantic.OpResultUnwrapOk && operation.Reference != nil {
		attributes = append(attributes, referenceDictionary(operation.Reference))
	}
	// discard.md §36 and semantic_ir.md §39 preserve terminal ownership
	// provenance even on specialized Place/borrow/temporary cleanup operations.
	if origin, ok := operation.TerminalDiscardProvenance(); ok {
		attribute("sec.discard_provenance", mlirString(string(origin)))
	}
	// Preserve Sema's exactness contract through the dialect boundary; lower
	// passes consume it rather than rediscovering enum or integer domains.
	// Rules: rules/compiler/semantic_ir.md — § 124(2–3).
	if proof := operation.ConversionProof; proof != nil {
		attribute("sec.conversion_proof", fmt.Sprintf("{basis = %s, plan_pointer_width = %d : i32}", mlirString(proof.Basis), proof.PlanPointerWidthBits))
	}
	// P20 §§18,64–69: emit the verified strict policy explicitly; the Sec
	// operation verifier remains authoritative before lowering erases it.
	if facts := operation.FloatSemantics; facts.SourceType != 0 {
		attribute("sec.float_format", fmt.Sprintf("%d : i32", facts.FormatBits))
		attribute("sec.rounding", mlirString(facts.Rounding))
		attribute("sec.fast_math", mlirString(facts.FastMath))
		attribute("sec.contraction", mlirString(facts.Contraction))
		attribute("sec.denormal", mlirString(facts.Subnormals))
		if facts.ComparisonPredicate != "" {
			attribute("sec.comparison_predicate", mlirString(facts.ComparisonPredicate))
		}
		if facts.RemainderKind != "" {
			attribute("sec.remainder_kind", mlirString(facts.RemainderKind))
		}
	}
	if synthesized {
		attribute("sec.synthesized", "true")
	}
	if operation.TryHandlerKind != "" {
		attribute("sec.try_handler_kind", mlirString(string(operation.TryHandlerKind)))
		attribute("sec.try_handler_index", fmt.Sprintf("%d : i32", operation.TryHandlerIndex))
		if operation.TryHandlerExhaustive {
			attribute("sec.try_handler_exhaustive", "true")
		}
		if operation.TryHandlerGuarded {
			attribute("sec.try_handler_guarded", "true")
		}
		if operation.TryResidualPropagates {
			attribute("sec.try_handler_residual", "true")
		}
		if operation.Variant != "" {
			attribute("sec.try_handler_variant", mlirString(operation.Variant))
		}
	}
	if operation.MatchID != 0 {
		attribute("sec.match_id", fmt.Sprintf("%d : i32", operation.MatchID))
		attribute("sec.match_arm_index", fmt.Sprintf("%d : i32", operation.MatchArmIndex))
		attribute("sec.match_stage", mlirString(operation.MatchStage))
		attribute("sec.match_pattern_kind", mlirString(operation.MatchPatternKind))
	} else if operation.MatchStage == semantic.MatchStageStateTest {
		attribute("sec.state_test", "unit")
	}
	return attributes
}

// emitOperationAttributes writes the shared dictionary in its canonical order.
// Rules: rules/compiler/semantic_ir.md — §§107,124;
// rules/mlir/dialect-versions/sec_mlir_dialect_v6.md — §12.
func (e *emitter) emitOperationAttributes(operation semantic.Operation, synthesized bool) {
	attributes := append(operationAttributes(operation, synthesized), e.extraAttributes...)
	e.extraAttributes = nil
	if len(attributes) != 0 {
		fmt.Fprintf(&e.out, "{%s} ", strings.Join(attributes, ", "))
	}
}
