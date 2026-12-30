package main

import (
	"os"
	"sort"

	"sec/internal/ir/semantic"
	mlirtoolchain "sec/internal/mlir"
)

// importedModuleObjects compiles each module that the entry module's Semantic
// IR declares imported functions from, transitively, into its own object:
// its own Semantic IR, Sec MLIR with module-independent symbols, LLVM IR and
// object code. Modules are visited in canonical identity order, so the
// object list does not depend on import or file order. The returned cleanup
// removes the temporary files.
// Rules: rules/compiler/semantic_ir.md — § 5(1); rules/compiler/linking.md — §§ 9, 15, 18–19.
func importedModuleObjects(analyzed analyzedProgram, inputFile string, target CompilerTarget, entry *semantic.Module, mlirBin string, triple string) ([]linkUnit, func()) {
	temporary := []string{}
	cleanup := func() {
		for _, path := range temporary {
			_ = os.Remove(path)
		}
	}
	units := demandedModuleUnits(analyzed, inputFile, entry, nil)
	names := make([]string, 0, len(units))
	for name := range units {
		names = append(names, name)
	}
	sort.Strings(names)
	if err := verifyModuleCallABIs(entry, units, names); err != nil {
		reportPipelineError(moduleABIStage, err)
		exitCLI(4)
	}
	objects := []linkUnit{}
	for _, name := range names {
		secMLIR := emitSecDialectModule(units[name], analyzed, target, true)
		llvmDialectPath, removeDialect := lowerToLLVMDialect(secMLIR, "", mlirBin, "")
		llvmPath, removeLLVM, err := createTempOutputPath(".ll")
		if err != nil {
			removeDialect()
			cleanup()
			reportToolError("temp file", "%v", err)
			exitCLI(1)
		}
		if removeLLVM {
			temporary = append(temporary, llvmPath)
		}
		translateToLLVMIR(analyzed.Analyzer, llvmDialectPath, llvmPath, mlirBin)
		removeDialect()
		objectPath, removeObject, err := createTempOutputPath(".o")
		if err != nil {
			cleanup()
			reportToolError("temp file", "%v", err)
			exitCLI(1)
		}
		if removeObject {
			temporary = append(temporary, objectPath)
		}
		if err := mlirtoolchain.NewToolchain(mlirBin).CompileObject(llvmPath, objectPath, triple, analyzed.Analyzer.PlanCPU().Codegen...); err != nil {
			cleanup()
			reportPipelineError("object code generation", withAsmSource(analyzed.Analyzer, err))
			exitCLI(4)
		}
		objects = append(objects, linkUnit{module: units[name], object: objectPath, export: true})
	}
	return objects, cleanup
}

// verifyModuleCallABIs compares the physical contract of every imported
// declaration with the module that defines it before any object is written.
// Rules: rules/platform/abi.md — §§ 31, 35-37; rules/compiler/linking.md — § 18.
func verifyModuleCallABIs(entry *semantic.Module, units map[string]*semantic.Module, names []string) error {
	importers := []*semantic.Module{entry}
	for _, name := range names {
		importers = append(importers, units[name])
	}
	for _, importer := range importers {
		for _, name := range names {
			if err := semantic.VerifyCallABICompatibility(importer, units[name]); err != nil {
				return err
			}
		}
	}
	return nil
}

// importedModulesOf lists the defining modules of a module's imported
// declarations that are not built yet.
func importedModulesOf(module *semantic.Module, built map[string]bool) []string {
	seen := map[string]bool{}
	modules := []string{}
	for _, function := range module.Functions {
		if function.Imported && !built[function.DefiningModule] && !seen[function.DefiningModule] {
			seen[function.DefiningModule] = true
			modules = append(modules, function.DefiningModule)
		}
	}
	sort.Strings(modules)
	return modules
}

// demandedModuleUnits builds the Semantic IR of every module the entry
// reaches through imported calls, each limited to the functions its
// importers demand. A module is rebuilt whenever a later importer demands
// more, until no demand grows; the result is independent of visiting order.
// Rules: rules/compiler/linking.md — §§ 13, 35, 40; rules/compiler/semantic_ir.md — § 5(1).
func demandedModuleUnits(analyzed analyzedProgram, inputFile string, entry *semantic.Module, instances *semantic.StaticInstances) map[string]*semantic.Module {
	demands := map[string]map[semantic.FunctionID]bool{}
	record := func(module *semantic.Module) {
		for _, function := range module.Functions {
			if !function.Imported || function.DefiningModule == "" || function.DefiningModule == entry.Identity {
				continue
			}
			if demands[function.DefiningModule] == nil {
				demands[function.DefiningModule] = map[semantic.FunctionID]bool{}
			}
			demands[function.DefiningModule][function.ID] = true
		}
	}
	record(entry)
	units := map[string]*semantic.Module{}
	builtWith := map[string]int{}
	for {
		var stale []string
		for name, wanted := range demands {
			if units[name] == nil || builtWith[name] != len(wanted) {
				stale = append(stale, name)
			}
		}
		if len(stale) == 0 {
			return units
		}
		sort.Strings(stale)
		name := stale[0]
		wanted := map[semantic.FunctionID]bool{}
		for id := range demands[name] {
			wanted[id] = true
		}
		builtWith[name] = len(wanted)
		units[name] = buildSemanticUnit(analyzed, inputFile, nativeTrackMaxPackage, name, true, func(id semantic.FunctionID) bool { return wanted[id] }, instances)
		record(units[name])
	}
}
