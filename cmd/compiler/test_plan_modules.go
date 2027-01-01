package main

import (
	"maps"
	semantic "sec/internal/ir/semantic"
	"sec/internal/sema"
	"slices"
)

// testPlanModules holds the Semantic IR modules of one test plan. Each module
// is limited to what the selected tests reach: a test module to its selected
// tests and the functions other modules call in it, an imported module to its
// demanded functions, like the build route's demandedModuleUnits.
// Rules: rules/tooling/testing.md — § 28.7; rules/compiler/linking.md — §§ 13, 15, 35.
type testPlanModules struct {
	units   []testPlanUnit
	owners  map[string]int // test module -> the unit that tests it
	modules map[string]*semantic.Module
	demands map[string]map[semantic.FunctionID]bool
}

// build builds module name with the demanded functions; the module a unit
// tests also gets that unit's selected test entries.
// Rules: rules/tooling/testing.md — §§ 28.7, 33.1; rules/compiler/linking.md — §§ 13, 35.
func (p *testPlanModules) build(index int, name string, demanded map[semantic.FunctionID]bool) (*semantic.Module, error) {
	owner, tested := p.owners[name]
	if tested {
		index = owner
	}
	unit := p.units[index]
	options := semantic.BuildOptions{
		RequestedModule: name, SourceFiles: unit.files, MaxPackage: nativeTrackMaxPackage, Exported: true,
		Demanded:                    func(id semantic.FunctionID) bool { return demanded[id] },
		NativeStringMaterialization: true, NativeDefer: true, NativeOwnedArena: true, NativeDynamicArrays: true,
	}
	if tested {
		chosen := map[string]bool{}
		for _, metadata := range unit.selected {
			chosen[testIdentityKey(metadata.Identity)] = true
		}
		options.Tests, options.TestIDBase = true, unit.base
		options.TestSelection = func(identity sema.TestIdentity) bool { return chosen[testIdentityKey(identity)] }
	}
	return semantic.Build(unit.program, unit.analyzer, options)
}

// buildImports builds every module that root reaches through imported calls,
// until no module demands more of another. A failure leaves the plan as it
// was, so the units that already built keep their modules.
// Rules: rules/tooling/testing.md — § 28.7; rules/compiler/linking.md — §§ 13, 15, 35, 40.
func (p *testPlanModules) buildImports(index int, root string) error {
	modules, demands := maps.Clone(p.modules), map[string]map[semantic.FunctionID]bool{}
	for name, wanted := range p.demands {
		demands[name] = maps.Clone(wanted)
	}
	// Each demanded module must be built from the analyzed unit that supplied
	// its imports. A tested module may add test-only helpers which the root's
	// production-only import graph never loaded.
	type demandSource struct {
		name  string
		index int
	}
	pending := []demandSource{{root, index}}
	for len(pending) > 0 {
		current := pending[0]
		pending = pending[1:]
		name, source := current.name, current.index
		if owner, tested := p.owners[name]; tested {
			source = owner
		}
		grown := map[string]bool{}
		for _, function := range modules[name].Functions {
			target := function.DefiningModule
			if !function.Imported || target == "" || target == name || demands[target][function.ID] {
				continue
			}
			if demands[target] == nil {
				demands[target] = map[semantic.FunctionID]bool{}
			}
			demands[target][function.ID] = true
			grown[target] = true
		}
		for _, target := range slices.Sorted(maps.Keys(grown)) {
			built, err := p.build(source, target, demands[target])
			if err != nil {
				return err
			}
			modules[target] = built
			pending = append(pending, demandSource{target, source})
		}
	}
	p.modules, p.demands = modules, demands
	return nil
}
