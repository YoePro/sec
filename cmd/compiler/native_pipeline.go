package main

import (
	"os"
	"strings"

	semantic "sec/internal/ir/semantic"
	secmlirlowering "sec/internal/lowering/secmlir"
	mlirtoolchain "sec/internal/mlir"
	"sec/internal/sema"
)

// The single compilation track (MD-101, user decision 2026-10-17):
//
//	Sema -> Semantic IR -> Sec dialect MLIR -> standard MLIR -> LLVM dialect
//	     -> LLVM IR -> llc object (same LLVM build) -> clang link
//
// Sec dialect operations are used where Sec semantics need them and standard
// MLIR where it suffices; sec-mlir-opt --sec-lower-to-llvm lowers both to the
// LLVM dialect. emit-sec-mlir, emit-mlir, emit-llvm and build all run this
// one track and stop at different boundaries. A construct the track does not
// lower yet is rejected with its name; there is no second backend.
//
// Rules:
//   - rules/compiler/compiler_pipeline.md — §§ 2(8–9), 32–34, 59–60
//   - rules/compiler/initialization.md — §§ 21, 28 command entry adapter

// nativeTrackMaxPackage is the Semantic IR package level whose Sec MLIR the
// track lowers on to standard MLIR, LLVM and an object (emit-mlir, emit-llvm,
// build). It is the inspection level: one Semantic IR serves every route, and
// an operation without a physical form yet is refused by name at the
// lowering-support gate (package26 §§ 13, 41).
const nativeTrackMaxPackage = inspectionMaxPackage

// inspectionMaxPackage is the Semantic IR package level of the high-level
// inspection routes emit-ir and emit-sec-mlir, which stop at verified
// Semantic IR and verified Sec MLIR (MD-086; P17, P18 owning dynamic arrays).
//
// Rules: rules/compiler/compiler_pipeline.md — § 59(4)–(7) (MD-086);
// rules/mlir/packages/sec-mlir-dialect_package18.md — § 81.
const inspectionMaxPackage = 19

// explicitDialectSchema is zero for the CLI. Native tests set it (through
// SEC_TEST_DIALECT_SCHEMA in their CLI subprocess) to run the same programs
// at an explicit older schema, such as schema 18 with the P22 named-contract
// operations, on the single compilation track.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v18.md — § 1;
// rules/compiler/compiler_pipeline.md — §§ 32–34.
var explicitDialectSchema uint32

// dialectSchemaVersion is the Sec MLIR schema every CLI route emits: the one
// that carries the resolved layout table (sec.layouts), whose sizes, offsets
// and strides the lowering realizes instead of deriving its own.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v20.md — § 1;
// rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 31, 35.
//
// A module with interface views needs schema 24 (sec_mlir_dialect_v24.md § 1).
const dialectSchemaVersion = 21

// emitSecDialect builds verified-ready Sec dialect MLIR text for one analyzed
// source file and reports the Sec function identity of its command entry, or
// "" when the module defines none. maxPackage is the route's Semantic IR
// package ceiling.
func emitSecDialect(analyzed analyzedProgram, inputFile string, target CompilerTarget, maxPackage uint8) ([]byte, string) {
	text, module := emitSecDialectUnit(analyzed, inputFile, target, maxPackage, "", false)
	return text, commandEntryIdentity(module, analyzed, inputFile)
}

// emitSecDialectUnit builds and emits one module of the assembled program:
// the input file's module when requested is empty, otherwise the named
// module. export gives its definitions their module-independent symbols, as
// an imported module's object needs (linking.md §§ 9, 15).
func emitSecDialectUnit(analyzed analyzedProgram, inputFile string, target CompilerTarget, maxPackage uint8, requested string, export bool) ([]byte, *semantic.Module) {
	var module *semantic.Module
	if requested == "" && !export && analyzed.Analyzer.MayDestroyGenericStatics() {
		module = buildEntryUnit(analyzed, inputFile, maxPackage)
	} else {
		module = buildSemanticUnit(analyzed, inputFile, maxPackage, requested, export, nil, nil)
	}
	return emitSecDialectModule(module, analyzed, target, export), module
}

// buildEntryUnit builds the entry module of a program with generic statics
// that need destruction. It ends the instances of every module, but another
// module's instances are known only once that module is built, and ending one
// can demand more functions; it is rebuilt until no unit adds an instance.
// Rules: rules/declarations/static.md — §§ 14, 20; rules/compiler/initialization.md — § 33;
// rules/compiler/linking.md — §§ 13, 15.
func buildEntryUnit(analyzed analyzedProgram, inputFile string, maxPackage uint8) *semantic.Module {
	instances := &semantic.StaticInstances{}
	for {
		module := buildSemanticUnit(analyzed, inputFile, maxPackage, "", false, nil, instances)
		known := instances.Len()
		demandedModuleUnits(analyzed, inputFile, module, instances)
		if instances.Len() == known {
			return module
		}
	}
}

// buildSemanticUnit builds one module's verified Semantic IR; demanded, when
// non-nil, limits an exported unit to the functions its importers call
// (semantic.BuildOptions.Demanded). instances, when non-nil, collects its
// generic static instances (semantic.BuildOptions.StaticInstances).
func buildSemanticUnit(analyzed analyzedProgram, inputFile string, maxPackage uint8, requested string, export bool, demanded func(semantic.FunctionID) bool, instances *semantic.StaticInstances) *semantic.Module {
	module, err := semantic.Build(analyzed.Program, analyzed.Analyzer, semantic.BuildOptions{RequestedModule: requested, SourceFiles: []string{inputFile}, MaxPackage: maxPackage, Exported: export, Demanded: demanded, NativeStringMaterialization: true, NativeDefer: true, NativeOwnedArena: true, NativeDynamicArrays: true, StaticTeardown: requested == "" && !export, StaticInstances: instances})
	if err != nil {
		reportPipelineError("semantic IR", err)
		exitCLI(4)
	}
	if err := canonicalizeIRSources(module, inputFile); err != nil {
		reportPipelineError("semantic IR", err)
		exitCLI(4)
	}
	return module
}

// emitSecDialectModule emits verified Sec dialect MLIR for a built module,
// retaining the analyzed processor instead of replacing it by target defaults.
// Rules: rules/platform/platform_model.md — §§ 6, 8–9;
// rules/platform/inline_assembly.md — §§ 110–111, 115.
func emitSecDialectModule(module *semantic.Module, analyzed analyzedProgram, target CompilerTarget, export bool) []byte {
	targetDefinition, ok := findTargetDefinition(target)
	if !ok {
		reportToolError("target", "%s", unsupportedTarget(target))
		exitCLI(1)
	}
	scalarPlan, err := targetDefinition.scalarPlan()
	if err != nil {
		reportToolError("target", "%v", err)
		exitCLI(1)
	}
	scalarPlan.CPU = analyzed.Analyzer.PlanCPU()
	// Atomic capability identities include the selected CPU. Rebind the
	// registry facts after restoring it, as in planning.Request.ScalarPlan.
	scalarPlan, err = targetDefinition.WithAtomicFacts(scalarPlan)
	if err != nil {
		reportToolError("target", "%v", err)
		exitCLI(1)
	}
	scalarPlan.BoundedMemory = analyzed.Analyzer.BoundedMemoryFacts()
	scalarPlan.Ownership = analyzed.Analyzer.OwnershipBookkeepingFacts()
	options := secmlirlowering.EmitOptions{ExportSymbols: export}
	options.DialectVersion = secmlirlowering.RequiredSchema(module, dialectSchemaVersion)
	if explicitDialectSchema != 0 {
		options.DialectVersion = explicitDialectSchema
	}
	mlirText, err := secmlirlowering.EmitWithOptions(module, scalarPlan, options)
	if err != nil {
		reportPipelineError("Sec MLIR lowering", err)
		exitCLI(4)
	}
	return append([]byte(mlirEmissionHeader("Sec dialect MLIR", target)), mlirText...)
}

// commandEntryIdentity is the Sec function identity of `main` in the input
// file's module (initialization.md § 22), or "" when it is absent.
func commandEntryIdentity(module *semantic.Module, analyzed analyzedProgram, inputFile string) string {
	entryModule, _ := entryModuleOf(analyzed.Program, inputFile)
	want := entryModule + "::main()"
	for _, function := range module.Functions {
		if string(function.ID) == want {
			return want
		}
	}
	return ""
}

// lowerToLLVMDialect verifies the Sec dialect module and lowers it to the
// LLVM dialect, returning the path of the LLVM dialect file. The caller
// removes temporary files through cleanup. Retained Sec MLIR is published only
// after successful verification/lowering.
// Rules: rules/compiler/compiler_pipeline.md — §§32–34,59–60,88(1–3).
func lowerToLLVMDialect(secMLIR []byte, entry string, mlirBin string, keepSecPath string) (string, func()) {
	paths := []string{}
	cleanup := func() {
		for _, path := range paths {
			_ = os.Remove(path)
		}
	}
	// A retained file is a published artifact. Verify/lower a temporary
	// module first, so rejected input cannot overwrite a previous artifact.
	secPath, removeSecPath, err := createTempOutputPath(".sec.mlir")
	if err != nil {
		reportToolError("temp file", "%v", err)
		exitCLI(1)
	}
	if removeSecPath {
		paths = append(paths, secPath)
	}
	if err := os.WriteFile(secPath, secMLIR, 0644); err != nil {
		cleanup()
		reportToolError("write", "%v", err)
		exitCLI(1)
	}
	llvmDialectPath, remove, err := createTempOutputPath(".llvm.mlir")
	if err != nil {
		cleanup()
		reportToolError("temp file", "%v", err)
		exitCLI(1)
	}
	if remove {
		paths = append(paths, llvmDialectPath)
	}
	if err := mlirtoolchain.NewToolchain(mlirBin).LowerSecToLLVM(secPath, llvmDialectPath, entry); err != nil {
		cleanup()
		reportPipelineError("Sec MLIR to LLVM lowering", err)
		exitCLI(4)
	}
	if keepSecPath != "" {
		if err := os.WriteFile(keepSecPath, secMLIR, 0644); err != nil {
			cleanup()
			reportToolError("write", "%v", err)
			exitCLI(1)
		}
	}
	return llvmDialectPath, cleanup
}

// translateToLLVMIR translates LLVM dialect MLIR to textual LLVM IR. The
// analyzer places errors of the target's assembler in the source.
// Rules: rules/platform/inline_assembly.md — §§ 123, 127.
func translateToLLVMIR(analyzer *sema.Analyzer, llvmDialectPath string, llvmPath string, mlirBin string) {
	if err := mlirtoolchain.NewToolchain(mlirBin).TranslateToLLVMIR(llvmDialectPath, llvmPath); err != nil {
		reportPipelineError("LLVM IR translation", withAsmSource(analyzer, err))
		exitCLI(4)
	}
}

// stripMLIRHeaderComments removes the leading `//` boundary comments so a
// follow-on boundary can add its own header.
func stripMLIRHeaderComments(text string) string {
	for strings.HasPrefix(text, "//") {
		newline := strings.IndexByte(text, '\n')
		if newline < 0 {
			return ""
		}
		text = text[newline+1:]
	}
	return text
}
