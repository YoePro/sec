package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"sec/internal/ir/semantic"
	"sec/internal/layout"
	"sec/internal/linking"
	secmlirlowering "sec/internal/lowering/secmlir"
	"sec/internal/sema"
)

// linkUnit is one object of the image and the Semantic IR it was made from.
// Runner names the function a test module offers the harness, and Runners the
// ones the harness calls.
// Rules: rules/compiler/linking.md — §§ 5, 15; rules/tooling/testing.md — § 32.
type linkUnit struct {
	module  *semantic.Module
	object  string
	export  bool
	entry   semantic.FunctionID
	runner  string
	runners []string
}

// linkJob is what a build or test run asks the linker for. Startup and Shutdown
// are nil for the test harness, whose object has no Sec entry.
// Rules: rules/compiler/linking.md — §§ 3, 17.
type linkJob struct {
	units    []linkUnit
	driver   linking.ToolchainRequest
	target   TargetDefinition
	planID   string
	variant  string
	output   string
	strip    bool
	startup  *sema.ProgramInitializationPlan
	shutdown *sema.ProgramShutdownPlan
	// heap is the allocation provider that the plan froze.
	heap layout.HeapProvider
}

// planLink resolves the job's canonical link plan. The commands never write
// linker arguments themselves.
// Rules: rules/compiler/linking.md — §§ 2–7, 52–56.
func planLink(ctx context.Context, job linkJob) (linking.LinkPlan, error) {
	environment, err := linking.ResolveLinkEnvironment(job.target.LLVMTriple)
	if err != nil {
		return linking.LinkPlan{}, err
	}
	toolchain, err := linking.ResolveLinkToolchain(ctx, environment, job.driver)
	if err != nil {
		return linking.LinkPlan{}, err
	}
	output, err := filepath.Abs(job.output)
	if err != nil {
		return linking.LinkPlan{}, err
	}
	request := linking.LinkPlanRequest{Environment: environment, Toolchain: toolchain, PlanID: job.planID, Variant: job.variant, Output: output, Strip: job.strip,
		Allocator: linking.AllocatorBinding{Identity: job.heap.Identity(), Allocate: job.heap.Allocate, Release: job.heap.Release, Library: job.heap.Library}}
	for _, unit := range job.units {
		object, err := secObject(unit, job.planID, environment.Entry.Generated)
		if err != nil {
			return linking.LinkPlan{}, err
		}
		if object.Path, err = filepath.Abs(object.Path); err != nil {
			return linking.LinkPlan{}, err
		}
		request.Objects = append(request.Objects, object)
	}
	if request.Requirements, err = linkRequirements(job, environment); err != nil {
		return linking.LinkPlan{}, err
	}
	return linking.BuildLinkPlan(request)
}

// generatedSymbol identifies code the compiler adds to a program.
// Rules: rules/compiler/linking.md — §§ 9, 14, 37.
func generatedSymbol(name string) (linking.BinarySymbolIdentity, error) {
	return linking.NewBinarySymbolIdentity(linking.BinarySymbolInput{Module: "sec.generated", Declaration: linking.SemanticDeclarationIdentity(name),
		Specialization: linking.IdentityFact[linking.SpecializationIdentity]{State: linking.IdentityAbsent},
		Linkage:        linking.IdentityFact[linking.RequiredLinkageIdentity]{State: linking.IdentityResolved, Value: linking.RequiredLinkageIdentity(name)},
		ABI:            linking.IdentityFact[linking.ABIFingerprint]{State: linking.IdentityAbsent}})
}

// functionSymbol identifies a Sec function. An importer and the defining module
// get the same identity exactly when they agree on its ABI.
// Rules: rules/compiler/linking.md — § 9; rules/platform/abi.md — §§ 31, 35–37.
func functionSymbol(module *semantic.Module, function *semantic.Function) (linking.BinarySymbolIdentity, error) {
	owner := module.Identity
	if function.Imported {
		owner = function.DefiningModule
	}
	contract := linking.IdentityFact[linking.ABIFingerprint]{State: linking.IdentityAbsent}
	if record, known := module.CallABIOf(function.CallABI); known && record.Resolved {
		contract = linking.IdentityFact[linking.ABIFingerprint]{State: linking.IdentityResolved, Value: linking.ABIFingerprint(record.Fingerprint)}
	}
	// Every module that needs a specialization or an adapter makes its own.
	linkage := linking.IdentityFact[linking.RequiredLinkageIdentity]{State: linking.IdentityAbsent}
	if function.Specialization != nil || function.TypePack != nil || function.InterfaceAdapterOf != "" || function.InterfaceTextOf != 0 || function.CallableAdapterOf != "" || function.CallbackOf != "" {
		linkage = linking.IdentityFact[linking.RequiredLinkageIdentity]{State: linking.IdentityResolved, Value: linking.RequiredLinkageIdentity("private to " + module.Identity)}
	}
	return linking.NewBinarySymbolIdentity(linking.BinarySymbolInput{Module: linking.ModuleIdentity(owner), Declaration: linking.SemanticDeclarationIdentity(function.ID),
		Specialization: linking.IdentityFact[linking.SpecializationIdentity]{State: linking.IdentityAbsent}, Linkage: linkage, ABI: contract})
}

// sourcePosition is a location as file:line:column, or empty when unknown.
// Rules: rules/compiler/linking.md — § 63.
func sourcePosition(location semantic.Location) string {
	if location.Line == 0 {
		return ""
	}
	return fmt.Sprintf("%s:%d:%d", location.File, location.Line, location.Column)
}

// staticSymbol identifies static storage. A shared location has one identity in
// every module that may define it.
// Rules: rules/compiler/linking.md — §§ 9, 24, 39.
func staticSymbol(module *semantic.Module, static semantic.Static) (linking.BinarySymbolIdentity, error) {
	owner, declaration := module.Identity, fmt.Sprintf("static %s#%d", static.Name, static.ID)
	if static.Shared {
		owner, declaration = "sec.shared-static", static.Name
	}
	return linking.NewBinarySymbolIdentity(linking.BinarySymbolInput{Module: linking.ModuleIdentity(owner), Declaration: linking.SemanticDeclarationIdentity(declaration),
		Specialization: linking.IdentityFact[linking.SpecializationIdentity]{State: linking.IdentityAbsent},
		Linkage:        linking.IdentityFact[linking.RequiredLinkageIdentity]{State: linking.IdentityAbsent},
		ABI:            linking.IdentityFact[linking.ABIFingerprint]{State: linking.IdentityAbsent}})
}

// secObject describes one object to the link plan from its Semantic IR.
// Rules: rules/compiler/linking.md — §§ 9–14, 18, 24, 34–42.
func secObject(unit linkUnit, planID, entryName string) (linking.SecObject, error) {
	module := unit.module
	object := linking.SecObject{Path: unit.object, Unit: linking.LinkUnitIdentity("module:" + module.Identity), PlanID: planID, Origin: "Sec module " + module.Identity}
	names, statics, err := secmlirlowering.ObjectSymbols(module, unit.export)
	if err != nil {
		return object, err
	}
	functions := map[semantic.FunctionID]linking.BinarySymbolIdentity{}
	for _, function := range module.Functions {
		if function.Extern {
			if function.LinkName != "" && !function.CPointerCallee {
				object.Foreign = append(object.Foreign, linking.ForeignDeclaration{Name: function.LinkName, Description: string(function.ID), Source: sourcePosition(function.Location)})
			}
			continue
		}
		if functions[function.ID], err = functionSymbol(module, function); err != nil {
			return object, err
		}
		// Only a module-independent name is visible to other objects.
		shared := names[function.ID] == secmlirlowering.BinarySymbol(function.ID)
		linkage := linking.LinkagePrivate
		switch {
		case shared:
			linkage = linking.LinkageNativeLinkable
		case function.CallbackOf != "":
			linkage = linking.LinkageGeneratedCallback
		}
		object.Symbols = append(object.Symbols, linking.ObjectSymbol{Name: names[function.ID], Symbol: functions[function.ID], Linkage: linkage, Local: !shared,
			Description: string(function.ID), Source: sourcePosition(function.Location)})
	}
	storage := map[semantic.StaticID]linking.BinarySymbolIdentity{}
	for _, static := range module.Statics {
		if storage[static.ID], err = staticSymbol(module, static); err != nil {
			return object, err
		}
		symbol := linking.ObjectSymbol{Name: statics[static.ID], Symbol: storage[static.ID], Linkage: linking.LinkagePrivate, Local: true, Description: "static " + static.Name, Source: sourcePosition(static.Location)}
		if static.Shared {
			symbol.Local, symbol.Linkage = false, linking.LinkageNativeLinkable
			typ, _ := module.Types.Lookup(static.Type)
			symbol.Coalescing = linking.NativeCoalescing{Kind: linking.CoalescingGenerated, Definition: linking.NativeDefinitionIdentity(static.Name), ABI: linking.ABIFingerprint("storage:" + typ.Identity)}
		}
		object.Symbols = append(object.Symbols, symbol)
	}
	depend := func(from, to linking.BinarySymbolIdentity, reason string) {
		if from.Valid() && to.Valid() {
			object.Dependencies = append(object.Dependencies, linking.ObjectDependency{From: from, To: to, Reason: reason})
		}
	}
	for _, reference := range module.LinkReferences() {
		depend(functions[reference.From], functions[reference.Function], reference.Reason)
		depend(functions[reference.From], storage[reference.Static], reference.Reason)
	}
	generated := func(name string, linkage linking.BinaryLinkageCategory) (linking.BinarySymbolIdentity, error) {
		symbol, err := generatedSymbol(name)
		object.Symbols = append(object.Symbols, linking.ObjectSymbol{Name: name, Symbol: symbol, Linkage: linkage, Description: "the generated " + name + " of the program"})
		return symbol, err
	}
	if unit.runner != "" {
		runner, err := generated(unit.runner, linking.LinkageGeneratedRuntime)
		if err != nil {
			return object, err
		}
		for _, function := range module.Functions {
			if function.Test != nil || function.Subtest != nil {
				depend(runner, functions[function.ID], "selected test")
			}
		}
	}
	if unit.entry == "" && unit.runners == nil {
		return object, nil
	}
	entry, err := generated(entryName, linking.LinkageGeneratedEntry)
	if err != nil {
		return object, err
	}
	depend(entry, functions[unit.entry], "program entry")
	for _, function := range module.Functions {
		if function.StaticTeardown {
			depend(entry, functions[function.ID], "normal shutdown")
		}
	}
	for _, name := range unit.runners {
		runner, err := generated(name, linking.LinkageGeneratedRuntime)
		if err != nil {
			return object, err
		}
		depend(entry, runner, "test harness")
	}
	return object, nil
}

// linkRequirements turns the program's initialization and shutdown plans into
// link roots and required target facilities.
// Rules: rules/compiler/linking.md — §§ 17, 35, 38–39; rules/compiler/initialization.md — §§ 8–16, 31–39.
func linkRequirements(job linkJob, environment linking.LinkEnvironment) ([]linking.LinkRequirement, error) {
	var requirements []linking.LinkRequirement
	if job.startup != nil {
		for _, runtime := range job.startup.Runtime {
			if runtime.Facility != sema.RuntimeAllocator {
				return nil, fmt.Errorf("no linkable component provides %s, required by %s", runtime.Facility, runtime.Reason)
			}
			requirements = append(requirements, linking.LinkRequirement{ID: linking.LinkRootIdentity("runtime:" + string(runtime.Facility)), Kind: linking.LinkRootRuntime, Facility: environment.CLibrary, Reason: runtime.Reason})
		}
	}
	for _, unit := range job.units {
		for _, function := range unit.module.Functions {
			root := linking.LinkRequirement{}
			switch {
			case unit.entry != "" && function.ID == unit.entry:
				root = linking.LinkRequirement{ID: "entry:source", Kind: linking.LinkRootExecutable, Reason: "the program's main"}
			case unit.entry != "" && function.StaticTeardown:
				root = linking.LinkRequirement{ID: "shutdown:static-destruction", Kind: linking.LinkRootShutdown, Reason: "destruction of static storage at normal shutdown"}
				if job.shutdown != nil && job.shutdown.StaticDestructionCapability.Requirement() == layout.RequirementInvalid {
					return nil, fmt.Errorf("the target ends no program normally, but static storage needs destruction")
				}
			default:
				continue
			}
			var err error
			if root.Symbol, err = functionSymbol(unit.module, function); err != nil {
				return nil, err
			}
			requirements = append(requirements, root)
		}
	}
	return requirements, nil
}

// writeLinkPlan keeps the resolved plan beside the program.
// Rules: rules/compiler/linking.md — § 65.
func writeLinkPlan(path string, plan linking.LinkPlan) error {
	data, err := json.MarshalIndent(plan.Report(), "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}
