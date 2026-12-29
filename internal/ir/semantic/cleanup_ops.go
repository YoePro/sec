package semantic

import (
	"fmt"
	"strings"
)

// Semantic IR cleanup operations (P17-33; package17 §§ 34–47; dialect v13
// §§ 14–22). Cleanup is a semantic registration stack, not a runtime: an
// owned non-trivial value is tracked after successful initialization and
// canceled when its ownership moves out; an executed defer registers one
// instance whose body is an explicit region over capture Places; leaving a
// scope runs its eligible automatic cleanup, and a normal function exit runs
// every remaining entry in reverse registration order. Panic endpoints run
// no cleanup (§ 46).
const (
	OpCleanupTrackOwned OpKind = "cleanup.track-owned"
	OpCleanupCancel     OpKind = "cleanup.cancel"
	// OpCleanupRestore makes an outer owner's registration responsible again,
	// in its own position, for the value a defer body assigned to that owner.
	OpCleanupRestore       OpKind = "cleanup.restore"
	OpCleanupDeferRegister OpKind = "cleanup.defer-register"
	OpCleanupDeferYield    OpKind = "cleanup.defer-yield"
	OpCleanupRunScope      OpKind = "cleanup.run-scope"
	OpCleanupRunFunction   OpKind = "cleanup.run-function"
)

var (
	// cleanupScopeExits are the exit kinds of cleanup.run-scope and
	// cleanupFunctionExits those of cleanup.run-function (dialect v13 § 22).
	cleanupScopeExits    = []string{"fallthrough", "return", "error-propagation", "break", "continue", "match-branch-exit", "switch-branch-exit"}
	cleanupFunctionExits = []string{"fallthrough", "return", "error-propagation"}
	// cleanupCancelReasons: the owned value moved out, its ownership ended
	// in a replacement, or it was transferred out by a return/argument
	// (package17 §§ 38, 40, 55).
	// "released": an explicit Arena Release ends the owner (P19 § 116).
	cleanupCancelReasons = []string{"moved", "replaced", "transferred", "discarded", "released"}
)

// CleanupFacts are the compile-time identities of a cleanup.* operation.
type CleanupFacts struct {
	// DeferredEffects retain analysis-owned future may/unknown effects. The
	// body region remains the executable authority; this is never an event list.
	DeferredEffects *DeferredEffectFacts
	// Action identifies a registration (track-owned, defer-register) or the
	// registration a cancel ends.
	Action uint32
	// Scope is the registering lexical scope; Ordinal the registration's
	// position in source registration order.
	Scope   uint32
	Ordinal uint32
	// Defer identifies a defer statement.
	Defer uint32
	// IfActive lets a cleanup.cancel end a registration that is live on only
	// some paths, paired with an IfOwned ownership operation.
	IfActive bool
	// UnlessActive makes a track-owned register only on paths where none of
	// these actions is live: an assignment whose destination is owned on some
	// paths inherits that live registration there and registers anew on the
	// others (MD-125; destruction.md § 13.3(5)).
	UnlessActive []uint32
	// PerExecution makes each execution of a track-owned register a new
	// instance instead of re-registering one action: an owner of a loop body
	// that a defer reads lives until its own registration's defer has run
	// (defer.md §§ 8, 13; P17-41).
	PerExecution bool
	// DestructionPlan is the plan a tracked owned value is destroyed with.
	DestructionPlan string
	// Reason explains a cancel.
	Reason string
	// Scopes are the exited scopes of run-scope; Exit the exit kind.
	Scopes []uint32
	Exit   string
}

// Region is the body of a cleanup.defer-register: its entry block's
// parameters correspond exactly to the capture operands, and every path ends
// with cleanup.defer-yield.
type Region struct {
	Entry  BlockID
	Blocks []*Block
	// Loops are the loop records of loops inside the region, numbered in
	// the region as its own invocation (defer.md § 10).
	Loops []LoopRecord
	// Matches are the match records of matches inside the region.
	Matches []MatchRecord
	// BlockExpressions are the records of block expressions inside the region.
	BlockExpressions []BlockExpressionRecord
}

// verifyCleanupOperation checks one cleanup.* operation's local contract.
// Rules: rules/compiler/semantic_ir.md — §§43–44;
// rules/mlir/packages/sec-mlir-dialect_package17.md — §§34–47.
func verifyCleanupOperation(module *Module, op Operation, values map[ValueID]Value) error {
	facts := op.Cleanup
	if facts == nil {
		return fmt.Errorf("%s has no cleanup facts", op.Kind)
	}
	if len(op.Results) != 0 || op.Kind != OpCleanupDeferYield && len(op.Successors) != 0 {
		return fmt.Errorf("%s has no results or successors", op.Kind)
	}
	if op.Region != nil && op.Kind != OpCleanupDeferRegister {
		return fmt.Errorf("%s has no region", op.Kind)
	}
	if facts.DeferredEffects != nil {
		if op.Kind != OpCleanupDeferRegister {
			return fmt.Errorf("deferred effects require cleanup.defer-register")
		}
		if err := verifyDeferredEffectFacts(facts.DeferredEffects); err != nil {
			return err
		}
	}
	switch op.Kind {
	case OpCleanupTrackOwned:
		if len(op.Operands) != 1 || facts.Action == 0 || facts.Scope == 0 || facts.Ordinal == 0 {
			return fmt.Errorf("cleanup.track-owned requires one value/Place and action, scope and ordinal identities")
		}
		tracked := values[op.Operands[0]].Type
		if place, ok := placeType(module.Types, tracked); ok {
			tracked = place.Element
		}
		if isBorrowValueType(module, tracked) {
			return fmt.Errorf("cleanup.track-owned of a reference/slice: a borrow holder is not owned")
		}
		plan, err := destructionPlan(module, facts.DestructionPlan, tracked)
		if err != nil {
			return fmt.Errorf("cleanup.track-owned: %w", err)
		}
		if plan.Kind == "trivial" {
			return fmt.Errorf("cleanup.track-owned of a trivially destructible value registers nothing")
		}
	case OpCleanupCancel:
		if len(op.Operands) != 0 || facts.Action == 0 || !oneOf(facts.Reason, cleanupCancelReasons) {
			return fmt.Errorf("cleanup.cancel requires an action identity and a reason (moved, replaced, transferred, discarded, released)")
		}
	case OpCleanupRestore:
		if len(op.Operands) != 0 || facts.Action == 0 {
			return fmt.Errorf("cleanup.restore requires an action identity")
		}
	case OpCleanupDeferRegister:
		if facts.Action == 0 || facts.Scope == 0 || facts.Ordinal == 0 || facts.Defer == 0 || facts.DestructionPlan != "" {
			return fmt.Errorf("cleanup.defer-register requires action, scope, ordinal and defer identities and no destruction plan")
		}
		if op.Region == nil {
			return fmt.Errorf("cleanup.defer-register has no body region")
		}
		for index, operand := range op.Operands {
			// The active allocation context is the one non-Place input,
			// first (P19 §§ 56, 58); verifyAllocationContexts checks it.
			if index == 0 && typeHasKind(module.Types, values[operand].Type, TypeAllocationContext) {
				continue
			}
			if _, ok := placeType(module.Types, values[operand].Type); !ok {
				return fmt.Errorf("cleanup.defer-register captures %%%d, which is not a Place", operand)
			}
		}
	case OpCleanupDeferYield:
		if len(op.Operands) != 0 || len(op.Successors) != 0 {
			return fmt.Errorf("cleanup.defer-yield has no operands or successors")
		}
	case OpCleanupRunScope:
		if len(op.Operands) != 0 || len(facts.Scopes) == 0 || !oneOf(facts.Exit, cleanupScopeExits) {
			return fmt.Errorf("cleanup.run-scope requires exited scopes and a scope exit kind")
		}
	case OpCleanupRunFunction:
		if len(op.Operands) != 0 || len(facts.Scopes) != 0 || !oneOf(facts.Exit, cleanupFunctionExits) {
			return fmt.Errorf("cleanup.run-function requires a function exit kind and no scopes")
		}
	}
	return nil
}

// verifyCleanupFunction checks the cleanup structure of a function body:
// unique registration actions and ordinals, cancels of registered actions,
// cleanup.run-function only on a block that returns, defer-yield only in a
// defer region, and every defer region as an isolated body whose entry
// parameters match the captures and whose paths all yield.
func verifyCleanupFunction(module *Module, fn *Function, functions map[FunctionID]*Function) error {
	registered, ordinals := map[uint32]bool{}, map[uint32]bool{}
	var cancels []uint32
	var walk func(blocks []*Block, inRegion bool) error
	walk = func(blocks []*Block, inRegion bool) error {
		for _, block := range blocks {
			for index, op := range block.Operations {
				switch op.Kind {
				case OpCleanupTrackOwned, OpCleanupDeferRegister:
					if registered[op.Cleanup.Action] || ordinals[op.Cleanup.Ordinal] {
						return fmt.Errorf("%s reuses cleanup action #%d or ordinal %d", op.Kind, op.Cleanup.Action, op.Cleanup.Ordinal)
					}
					registered[op.Cleanup.Action], ordinals[op.Cleanup.Ordinal] = true, true
					if op.Kind == OpCleanupDeferRegister {
						if err := verifyDeferRegion(module, fn, op, functions); err != nil {
							return err
						}
						if err := walk(op.Region.Blocks, true); err != nil {
							return err
						}
					}
				case OpCleanupRestore:
					if !inRegion || !registered[op.Cleanup.Action] {
						return fmt.Errorf("cleanup.restore of action #%d, which the enclosing invocation has not registered", op.Cleanup.Action)
					}
				case OpCleanupCancel:
					cancels = append(cancels, op.Cleanup.Action)
				case OpCleanupRunFunction:
					last := block.Operations[len(block.Operations)-1]
					if inRegion || last.Kind != OpReturn || index == len(block.Operations)-1 {
						return fmt.Errorf("cleanup.run-function must precede the return of its block")
					}
				case OpCleanupDeferYield:
					if !inRegion {
						return fmt.Errorf("cleanup.defer-yield outside a defer region")
					}
				case OpReturn:
					if inRegion {
						return fmt.Errorf("a defer region cannot return from its function")
					}
				}
			}
		}
		return nil
	}
	if err := walk(fn.Blocks, false); err != nil {
		return err
	}
	for _, action := range cancels {
		if !registered[action] {
			return fmt.Errorf("cleanup.cancel of unregistered action #%d", action)
		}
	}
	return nil
}

// verifyDeferRegion verifies the body as an isolated function: its entry
// parameters are the capture Places, so it cannot use outer SSA values, and
// it ends every path with cleanup.defer-yield.
func verifyDeferRegion(module *Module, fn *Function, op Operation, functions map[FunctionID]*Function) error {
	region := op.Region
	var entry *Block
	for _, block := range region.Blocks {
		if block != nil && block.ID == region.Entry {
			entry = block
		}
	}
	if entry == nil || len(entry.Parameters) != len(op.Operands) {
		return fmt.Errorf("defer region entry must take exactly the %d capture Place(s)", len(op.Operands))
	}
	outer := map[ValueID]TypeID{}
	for _, block := range fn.Blocks {
		for _, parameter := range block.Parameters {
			outer[parameter.ID] = parameter.Type
		}
		for _, operation := range block.Operations {
			for _, result := range operation.Results {
				outer[result.ID] = result.Type
			}
		}
	}
	for _, parameter := range fn.Parameters {
		outer[parameter.Value.ID] = parameter.Value.Type
	}
	for index, parameter := range entry.Parameters {
		if parameter.Type != outer[op.Operands[index]] {
			return fmt.Errorf("defer region parameter %%%d does not match capture %%%d", parameter.ID, op.Operands[index])
		}
	}
	// A dynamic-epoch holder is validated when the body runs, never when the
	// defer registers: its referent Place is not a capture (P17-41).
	for _, block := range fn.Blocks {
		for _, operation := range block.Operations {
			if operation.Kind != OpReferenceDerefPlace || len(operation.Results) != 1 || operation.Reference == nil || operation.Reference.Validity != ReferenceDynamicEpoch {
				continue
			}
			for _, capture := range op.Operands {
				if capture == operation.Results[0].ID {
					return fmt.Errorf("defer captures the referent of dynamic-epoch reference %%%d, validated at registration instead of when the body runs", operation.Operands[0])
				}
			}
		}
	}
	for _, block := range region.Blocks {
		if len(block.Operations) == 0 {
			return fmt.Errorf("defer region block ^%d has no terminator", block.ID)
		}
		last := block.Operations[len(block.Operations)-1]
		// A runtime check in the body may end in its non-returning failure; only a
		// return would leave the region for the surrounding function.
		if !last.IsTerminator() || last.Kind == OpReturn {
			return fmt.Errorf("defer region block ^%d must end with cleanup.defer-yield or a branch within the region, not %s", block.ID, last.Kind)
		}
	}
	// The isolated body: entry parameters become the body's inputs.
	body := &Function{ID: fn.ID + "#defer", Name: fn.Name, ReturnType: fn.ReturnType, Entry: region.Entry, Location: fn.Location, Storages: fn.Storages, Loops: region.Loops, Matches: region.Matches, BlockExpressions: region.BlockExpressions,
		recordsTest: fn.Subtest != nil && fn.Subtest.Received}
	// A capture of a dereferenced holder keeps the holder's borrow, so the
	// body may reborrow from it (P17-41).
	derefs := map[ValueID]uint32{}
	for _, block := range fn.Blocks {
		for _, operation := range block.Operations {
			if operation.Kind == OpReferenceDerefPlace && len(operation.Results) == 1 && operation.Reference != nil {
				derefs[operation.Results[0].ID] = operation.Reference.Borrow
			}
		}
	}
	for index, parameter := range entry.Parameters {
		if borrow, ok := derefs[op.Operands[index]]; ok {
			if body.deferCaptureBorrows == nil {
				body.deferCaptureBorrows = map[ValueID]uint32{}
			}
			body.deferCaptureBorrows[parameter.ID] = borrow
		}
	}
	for _, block := range region.Blocks {
		copied := *block
		if block.ID == region.Entry {
			for index, parameter := range block.Parameters {
				// A first context input is the body's hidden allocation
				// context, received like a synchronous callee's (P19 § 58).
				if index == 0 && typeHasKind(module.Types, parameter.Type, TypeAllocationContext) {
					body.Parameters = append(body.Parameters, Parameter{Name: "$context", Value: parameter, HiddenAllocationContext: true})
					body.RequiresAllocationContext = true
					continue
				}
				body.Parameters = append(body.Parameters, Parameter{Name: fmt.Sprintf("capture%d", parameter.ID), Value: parameter})
			}
			copied.Parameters = nil
		}
		body.Blocks = append(body.Blocks, &copied)
	}
	if err := verifyFunction(module, body, functions); err != nil {
		return fmt.Errorf("defer region of %s: %w", fn.ID, err)
	}
	return nil
}

// formatCleanupOperation prints canonical cleanup identities and future may/unknown
// summaries without presenting them as an execution order for body events.
// Rules: rules/compiler/semantic_ir.md — §§43–44; rules/control-flow/defer.md — §30.
func formatCleanupOperation(out *strings.Builder, op Operation, indent string) {
	for index, operand := range op.Operands {
		if index > 0 {
			out.WriteByte(',')
		}
		fmt.Fprintf(out, " %%%d", operand)
	}
	facts := op.Cleanup
	if facts == nil {
		return
	}
	if facts.Action != 0 {
		fmt.Fprintf(out, " action=#%d", facts.Action)
	}
	if facts.Scope != 0 {
		fmt.Fprintf(out, " scope=#%d", facts.Scope)
	}
	if facts.Ordinal != 0 {
		fmt.Fprintf(out, " ordinal=%d", facts.Ordinal)
	}
	if facts.Defer != 0 {
		fmt.Fprintf(out, " defer=#%d", facts.Defer)
	}
	if facts.DeferredEffects != nil {
		fmt.Fprintf(out, " future-effects=%q unknown-effects=%q", strings.Join(facts.DeferredEffects.May, ","), strings.Join(facts.DeferredEffects.Unknown, ","))
	}
	if facts.DestructionPlan != "" {
		fmt.Fprintf(out, " plan=%q", facts.DestructionPlan)
	}
	if facts.Reason != "" {
		fmt.Fprintf(out, " reason=%s", facts.Reason)
	}
	if facts.PerExecution {
		out.WriteString(" per-execution")
	}
	if facts.IfActive {
		out.WriteString(" if-active")
	}
	if len(facts.UnlessActive) != 0 {
		actions := make([]string, len(facts.UnlessActive))
		for index, action := range facts.UnlessActive {
			actions[index] = fmt.Sprintf("#%d", action)
		}
		fmt.Fprintf(out, " unless-active=[%s]", strings.Join(actions, ", "))
	}
	if len(facts.Scopes) != 0 {
		scopes := make([]string, len(facts.Scopes))
		for index, scope := range facts.Scopes {
			scopes[index] = fmt.Sprintf("#%d", scope)
		}
		fmt.Fprintf(out, " scopes=[%s]", strings.Join(scopes, ", "))
	}
	if facts.Exit != "" {
		fmt.Fprintf(out, " exit=%s", facts.Exit)
	}
	if op.Region == nil {
		return
	}
	out.WriteString(" {\n")
	for _, block := range op.Region.Blocks {
		fmt.Fprintf(out, "%s  ^%d", indent, block.ID)
		if len(block.Parameters) > 0 {
			out.WriteByte('(')
			for index, parameter := range block.Parameters {
				if index > 0 {
					out.WriteString(", ")
				}
				fmt.Fprintf(out, "%%%d: !%d [%s]", parameter.ID, parameter.Type, parameter.Ownership)
			}
			out.WriteByte(')')
		}
		out.WriteString(":\n")
		for _, inner := range block.Operations {
			out.WriteString(indent + "    ")
			formatOperation(out, inner)
			out.WriteByte('\n')
		}
	}
	out.WriteString(indent + "}")
}
