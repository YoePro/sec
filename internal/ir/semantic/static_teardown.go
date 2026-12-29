package semantic

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"sec/internal/sema"
)

// StaticInstances collects the static storage that concrete generic instances
// use across the separately built units of one program.
// Rules: rules/declarations/static.md — §§ 14, 20; rules/compiler/linking.md — § 15.
type StaticInstances struct {
	list []sema.StaticInstance
}

// Len is the number of distinct instances collected so far.
// Rules: rules/declarations/static.md — § 14.
func (instances *StaticInstances) Len() int { return len(instances.list) }

// add records the instances that no earlier unit used.
// Rules: rules/declarations/static.md — § 14.
func (instances *StaticInstances) add(used []sema.StaticInstance) {
	for _, instance := range used {
		if !slices.ContainsFunc(instances.list, func(known sema.StaticInstance) bool {
			return known.Static.ID == instance.Static.ID && known.Name == instance.Name
		}) {
			instances.list = append(instances.list, instance)
		}
	}
}

// buildStaticTeardown adds the function that ends the program's static values
// when it terminates normally: one place of each static that needs
// destruction, in the order of the shutdown plan, and of each generic instance
// of one in instances. The startup adapter calls
// it after the entry returned. A module without a command entry gets none.
// Rules: rules/declarations/static.md — §§ 5A, 14, 20;
// rules/compiler/initialization.md — §§ 29, 31-34; rules/memory/destruction.md — § 23.
func (b *builder) buildStaticTeardown(instances []sema.StaticInstance) error {
	var entry *Function
	for _, function := range b.module.Functions {
		if function.ID == FunctionID(b.module.Identity+"::main()") {
			entry = function
		}
	}
	if entry == nil || !b.lowersOwnership() {
		return nil
	}
	var fb *functionBuilder
	statics, cycle := b.analyzer.StaticsToDestroy(instances)
	if len(cycle) != 0 {
		return fmt.Errorf("static destruction has the dependency cycle %s; no order keeps every static alive for the destructors that use it", strings.Join(cycle, " -> "))
	}
	for _, owned := range statics {
		static := owned.Static
		id, err := b.registerStatic(static, owned.Instance)
		if err != nil {
			// A static that no build can represent is used nowhere in this
			// program. It holds only empty storage unless a free observes it.
			var unsupported *UnsupportedFeatureError
			if errors.As(err, &unsupported) && !owned.RunsCode {
				continue
			}
			return err
		}
		if fb == nil {
			fn := &Function{ID: FunctionID(b.module.Identity + "::$static-teardown"), Name: "$static-teardown", StaticTeardown: true,
				ReturnType: b.module.Types.Intern(Type{Kind: TypeVoid}), MayAllocate: string(sema.AllocationUnknown), Location: entry.Location}
			block := &Block{ID: 0}
			fn.Blocks = []*Block{block}
			fb = &functionBuilder{owner: b, fn: fn, current: block, nextStorage: 1, nextMatch: 1, nextLoop: 1}
		}
		// A free receives its value mutably even when the binding is immutable,
		// so the storage of an owned static is never read-only data.
		b.module.Statics[id-1].Mutable = true
		loc := location(static.Declaration.Name.Token)
		planID, err := b.importDestructionPlans(sema.ResolveDestructionPlans(static.Type), static.Type)
		if err != nil {
			return err
		}
		place := fb.staticRootPlace(b.module.Statics[id-1], owned.Place, loc)
		fb.emit(Operation{Kind: OpOwnDestroyPlace, Operands: []ValueID{place.id}, Ownership: &OwnershipFacts{Cause: "static-teardown", DestructionPlan: planID}, Location: loc})
	}
	if fb == nil {
		return nil
	}
	fb.emit(Operation{Kind: OpReturn, Location: entry.Location})
	b.module.Functions = append(b.module.Functions, fb.fn)
	b.staticTeardown = fb
	return nil
}

// provideTeardownContext gives the teardown function its own target-provided
// allocation context when a static ends through a `free` that allocates: it runs
// after the command entry, whose context is gone by then.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 56, 60;
// rules/compiler/initialization.md — §§ 29, 31-34.
func (b *builder) provideTeardownContext() error {
	fb := b.staticTeardown
	if fb == nil {
		return nil
	}
	taking := destructionPlansTakingContext(b.module)
	block := fb.fn.Blocks[0]
	for _, op := range block.Operations {
		if op.Kind != OpOwnDestroyPlace || !taking[op.Ownership.DestructionPlan] {
			continue
		}
		capabilities := b.analyzer.AllocationCapabilities()
		if !capabilities.HasActiveArenaContext() {
			return &UnsupportedFeatureError{Feature: "static whose free requires an allocation context without a target-provided context (profile " + capabilities.Profile + ")", Package: b.maxPackage, Location: op.Location}
		}
		body := block.Operations
		block.Operations = nil
		fb.produceTargetAllocationContext(capabilities.Profile, fb.fn.Location)
		block.Operations = append(block.Operations, body...)
		return nil
	}
	return nil
}

// verifyStaticTeardown admits only the generated shape: each static is
// addressed and destroyed once, and nothing else happens.
// Rules: rules/declarations/static.md — §§ 5A, 20.
func verifyStaticTeardown(fn *Function, definitions map[ValueID]Operation) error {
	if len(fn.Parameters) != 0 || len(fn.Blocks) != 1 || fn.Extern || fn.Imported || fn.Unsafe {
		return fmt.Errorf("static teardown must be one internal block without parameters")
	}
	ended := map[StaticID]bool{}
	for _, op := range fn.Blocks[0].Operations {
		switch op.Kind {
		case OpPlaceStaticRoot, OpAllocationContextTarget, OpReturn:
		case OpOwnDestroyPlace:
			root := definitions[op.Operands[0]]
			if root.Kind != OpPlaceStaticRoot || op.Ownership == nil || op.Ownership.Cause != "static-teardown" || op.Ownership.IfOwned || len(op.Ownership.Skipped) != 0 {
				return fmt.Errorf("static teardown may only destroy whole statics")
			}
			if ended[root.Static] {
				return fmt.Errorf("static teardown destroys static @%d twice", root.Static)
			}
			ended[root.Static] = true
		default:
			return fmt.Errorf("static teardown contains %s", op.Kind)
		}
	}
	return nil
}
