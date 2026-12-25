package semantic

import "fmt"

// Valid recognizes the three terminal discard origins, independently of the
// specialized value, Place or borrow-holder operation that implements them.
// Rules: rules/control-flow/discard.md §36(3–6); rules/compiler/semantic_ir.md §39.
func (p DiscardProvenance) Valid() bool {
	return p == DiscardExplicit || p == DiscardImplicitCallResult || p == DiscardCompilerTemporary
}

// TerminalDiscardProvenance exposes the canonical DiscardValue origin across
// trivial discard.value, planned own.discard, conditional Place destruction and
// borrow-holder endings. Temporary destruction's explicit cause already records
// its compiler origin; ordinary scope/function cleanup is not source discard.
// It never infers ownership actions from unused SSA values.
// Rules: rules/control-flow/discard.md §36; rules/compiler/semantic_ir.md §39;
// rules/mlir/dialect-versions/sec_mlir_dialect_v13.md §§11–13.
func (op Operation) TerminalDiscardProvenance() (DiscardProvenance, bool) {
	if op.DiscardProvenance != "" {
		return op.DiscardProvenance, true
	}
	switch op.Kind {
	case OpDiscardValue:
		return op.DiscardProvenance, true
	case OpOwnDiscard:
		if op.Ownership != nil {
			return DiscardProvenance(op.Ownership.DiscardOrigin), true
		}
	case OpOwnDestroyValue, OpOwnDestroyPlace:
		if op.Ownership != nil && (op.Ownership.Cause == "temporary-end" || op.Ownership.Cause == "compiler-generated") {
			return DiscardCompilerTemporary, true
		}
	}
	return "", false
}

// verifyDiscardProvenance rejects unknown or contradictory origins, and prevents
// unrelated operations from masquerading as terminal ownership actions.
// Rules: rules/control-flow/discard.md §36; rules/compiler/semantic_ir.md §39.
func verifyDiscardProvenance(op Operation) error {
	origin, discard := op.TerminalDiscardProvenance()
	if !discard {
		return nil
	}
	if !origin.Valid() {
		return fmt.Errorf("invalid discard provenance %q", origin)
	}
	switch op.Kind {
	case OpDiscardValue, OpReferenceEndBorrow:
	case OpOwnDiscard:
		if op.Ownership == nil || string(origin) != op.Ownership.DiscardOrigin {
			return fmt.Errorf("discard provenance contradicts own.discard origin")
		}
	case OpOwnDestroyValue, OpOwnDestroyPlace:
		if op.Ownership == nil {
			return fmt.Errorf("discard destruction requires ownership facts")
		}
		cause := op.Ownership.Cause
		if cause == "temporary-end" || cause == "compiler-generated" {
			if origin != DiscardCompilerTemporary {
				return fmt.Errorf("temporary destruction requires compiler-temporary discard provenance")
			}
		} else if op.Kind != OpOwnDestroyPlace || cause != "cleanup" || origin != DiscardExplicit || !op.Ownership.IfOwned && len(op.Ownership.Skipped) == 0 {
			return fmt.Errorf("discard provenance requires conditional or partial explicit Place destruction or temporary cleanup")
		}
	default:
		return fmt.Errorf("%s is not a terminal discard operation", op.Kind)
	}
	return nil
}
