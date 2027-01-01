package semantic

import (
	"fmt"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/sema"
)

// buildExplicitPanic lowers a panic statement from Sema's immutable
// ResolvedExplicitPanic fact: the registered reason, the optional static
// message, and the source location, without reading the AST spelling.
//
// Rules:
//   - rules/compiler/semantic_ir.md — § 55 "Panic"
//   - rules/errors/panic.md — explicit panic
func (fb *functionBuilder) buildExplicitPanic(stmt *ast.PanicStatement) error {
	fact, ok := fb.owner.analyzer.ResolvedExplicitPanicOf(stmt)
	if !ok {
		return fmt.Errorf("missing resolved explicit panic at %s", formatLocation(location(stmt.Token)))
	}
	return fb.emitPanic(fact.ReasonID, fact.Message, fact.HasMessage, Location{File: fact.File, Line: fact.Line, Column: fact.Column})
}

// buildCheckedUnreachable lowers a reached checked `unreachable` to its
// defined panic with the registered CheckedUnreachableReached reason; it
// never becomes backend undefined behavior.
//
// Rules:
//   - rules/compiler/semantic_ir.md — § 57 "Checked unreachable"
//   - rules/errors/panic.md — § 16 "Checked unreachable"
func (fb *functionBuilder) buildCheckedUnreachable(stmt *ast.UnreachableStatement) error {
	return fb.emitPanic(diagnostics.PanicReasonCheckedUnreachableReached, "", false, location(stmt.Token))
}

// buildAssertion lowers an assertion from Sema's ResolvedAssertion fact. An
// unproven assertion evaluates its bool condition once and branches to a
// failure block that panics with the AssertionFailure reason and the static
// message; a proven assertion still evaluates its condition and emits no assertion check,
// so calls and checked arithmetic keep their independent effects. Its refinement is consumed
// from Sema's condition facts. The literal `assert false` ends the path, as Sema's
// statement flow says, so it is the panic alone. An assertion is never an optimizer assumption.
//
// Rules:
//   - rules/compiler/semantic_ir.md — § 56 "Assertion"
//   - rules/errors/panic.md — § 15 "Assertions"
func (fb *functionBuilder) buildAssertion(stmt *ast.AssertStatement) error {
	fact, ok := fb.owner.analyzer.ResolvedAssertionOf(stmt)
	if !ok {
		return fmt.Errorf("missing resolved assertion at %s", formatLocation(location(stmt.Token)))
	}
	loc := Location{File: fact.File, Line: fact.Line, Column: fact.Column}
	if fact.AlwaysFails {
		return fb.emitPanic(fact.ReasonID, fact.Message, fact.HasMessage, loc)
	}
	condition, err := fb.buildCondition(stmt.Condition)
	if err != nil {
		return err
	}
	if fact.Proven {
		return nil
	}
	failure := fb.newBlock()
	success := fb.newBlock()
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{condition.id}, Successors: []BranchTarget{{Block: success.ID}, {Block: failure.ID}}, AssertCheck: true, Location: loc})
	fb.current = failure
	if err := fb.emitPanic(fact.ReasonID, fact.Message, fact.HasMessage, loc); err != nil {
		return err
	}
	fb.current = success
	return nil
}

func (fb *functionBuilder) emitPanic(reason diagnostics.PanicReasonID, message string, hasMessage bool, loc Location) error {
	definition, ok := diagnostics.PanicReasonByID(reason)
	if !ok {
		return fmt.Errorf("unregistered panic reason %d", reason)
	}
	fb.emit(Operation{Kind: OpPanic, PanicReasonID: uint16(definition.ID), PanicReason: definition.Name, PanicMessage: message, PanicHasMessage: hasMessage, Location: loc})
	fb.current = nil
	return nil
}

// functionNoPanic records the effective @noPanic guarantee Sema verified
// for a declaration, naming whether it was written, implied, or a trusted
// foreign contract. Synthesized initializer and lambda declarations pass their
// own attributes here, so enclosing declarations do not supply a body guarantee.
// Rules: rules/foundations/attributes.md — Callable-body attachment (MD-030);
// rules/errors/panic.md §21; rules/compiler/semantic_ir.md §55(3).
func functionNoPanic(decl *ast.FunctionDeclaration) (bool, string) {
	guarantee, ok := sema.EffectiveGuaranteeOf(decl.Attributes, sema.GuaranteeNoPanic)
	if !ok {
		return false, ""
	}
	switch {
	case decl.Extern:
		return true, "trusted foreign contract"
	case guarantee.Explicit():
		return true, "written"
	default:
		return true, "implied by @" + strings.Join(guarantee.ImpliedBy, " via @")
	}
}

// verifyPanicOperation checks an OpPanic against the panic reason registry.
func verifyPanicOperation(op Operation) error {
	if len(op.Operands) != 0 || len(op.Results) != 0 || len(op.Successors) != 0 {
		return fmt.Errorf("invalid panic shape")
	}
	definition, ok := diagnostics.PanicReasonByID(diagnostics.PanicReasonID(op.PanicReasonID))
	if !ok || definition.Name != op.PanicReason {
		return fmt.Errorf("panic has unregistered reason %d %q", op.PanicReasonID, op.PanicReason)
	}
	if !op.PanicHasMessage && op.PanicMessage != "" {
		return fmt.Errorf("panic carries a message without a source message")
	}
	return nil
}

// verifyNoPanicContradiction rejects a function marked @noPanic that still
// reaches an explicit panic, a failing assertion, a checked unreachable, or
// an ordinary checked-arithmetic or bounds failure endpoint, itself, in a
// deferred body or through a function it calls: such a function contradicts
// the guarantee Sema verified. A foreign callee has no body to inspect, so
// its own trusted declaration must carry the guarantee.
//
// Rules:
//   - rules/compiler/semantic_ir.md — § 55(3) noPanic effect facts
//   - rules/errors/panic.md — § 21 "@noPanic"
//   - rules/memory/unsafe.md — §§ 18, 48(4)
func verifyNoPanicContradiction(fn *Function, functions map[FunctionID]*Function) error {
	if !fn.NoPanic {
		return nil
	}
	if fn.NoPanicSource == "" {
		return fmt.Errorf("@noPanic function has no guarantee source")
	}
	return verifyNoPanicBlocks(fn, fn.Blocks, fn.Entry, functions, map[FunctionID]bool{fn.ID: true})
}

// verifyNoPanicBlocks follows the reachable blocks of one body and the bodies
// it calls; seen holds the functions already entered.
// Rules: rules/errors/panic.md — § 21; rules/compiler/semantic_ir.md — § 55(3).
func verifyNoPanicBlocks(fn *Function, body []*Block, entry BlockID, functions map[FunctionID]*Function, seen map[FunctionID]bool) error {
	blocks := map[BlockID]*Block{}
	for _, block := range body {
		blocks[block.ID] = block
	}
	infallible := infallibleSuccessors(fn)
	visited := map[BlockID]bool{}
	work := []BlockID{entry}
	for len(work) > 0 {
		id := work[len(work)-1]
		work = work[:len(work)-1]
		block := blocks[id]
		if block == nil || visited[id] {
			continue
		}
		visited[id] = true
		for _, op := range block.Operations {
			if op.Kind == OpStringMaterialize && op.StringMaterialization != nil && op.StringMaterialization.Failure == sema.StringMaterializationPanic {
				return fmt.Errorf("@noPanic function reaches StringMaterializationFailure at %s", formatLocation(op.Location))
			}
			if op.Kind == OpPanic || op.Kind == OpReferenceGenerationFailure {
				return fmt.Errorf("@noPanic function reaches panic %s at %s", op.PanicReason, formatLocation(op.Location))
			}
			// Sema accepts @noPanic only when every checked arithmetic and
			// index operation is proven or handled, so a reachable ordinary
			// arithmetic or bounds failure endpoint contradicts it.
			if op.Kind == OpArithmeticFailure || op.Kind == OpBoundsFailure {
				return fmt.Errorf("@noPanic function reaches %s at %s", op.Kind, formatLocation(op.Location))
			}
			if op.Kind == OpDirectCall || op.Kind == OpForeignCall {
				callee := functions[op.Callee]
				if callee != nil && callee.Extern && !callee.NoPanic {
					return fmt.Errorf("@noPanic function calls foreign %s without a trusted @noPanic contract at %s", callee.Name, formatLocation(op.Location))
				}
				if callee != nil && callee.InterfaceSlot != nil && !callee.NoPanic {
					return fmt.Errorf("@noPanic function calls the interface requirement %s without a @noPanic contract at %s", callee.Name, formatLocation(op.Location))
				}
				if callee != nil && len(callee.Blocks) != 0 && !seen[callee.ID] {
					seen[callee.ID] = true
					if err := verifyNoPanicBlocks(callee, callee.Blocks, callee.Entry, functions, seen); err != nil {
						return fmt.Errorf("call of %s: %w", callee.Name, err)
					}
				}
			}
			if op.Region != nil {
				if err := verifyNoPanicBlocks(fn, op.Region.Blocks, op.Region.Entry, functions, seen); err != nil {
					return err
				}
			}
			if op.Kind == OpCondBranch && len(op.Operands) == 1 && len(op.Successors) == 2 {
				if taken, ok := infallible[op.Operands[0]]; ok {
					work = append(work, op.Successors[taken].Block)
					continue
				}
			}
			for _, successor := range op.Successors {
				work = append(work, successor.Block)
			}
		}
	}
	return nil
}
