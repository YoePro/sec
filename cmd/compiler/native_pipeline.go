package main

import (
	"os"
	"strings"

	semantic "sec/internal/ir/semantic"
	secmlirlowering "sec/internal/lowering/secmlir"
	mlirtoolchain "sec/internal/mlir"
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
// build). Package-15 Places and references have no physical representation
// yet, so those routes reject them as an unsupported lowering.
const nativeTrackMaxPackage = 14

// inspectionMaxPackage is the Semantic IR package level of the high-level
// inspection routes emit-ir and emit-sec-mlir, which stop at verified
// Semantic IR and verified schema-14 Sec MLIR (MD-086; P17, P18 owning
// dynamic arrays).
//
// Rules: rules/compiler/compiler_pipeline.md — § 59(4)–(7) (MD-086);
// rules/mlir/packages/sec-mlir-dialect_package18.md — § 81.
const inspectionMaxPackage = 18

// explicitDialectSchema is zero for the CLI. Native tests set it (through
// SEC_TEST_DIALECT_SCHEMA in their CLI subprocess) to run the same programs
// at an explicit schema that is not the default yet, such as schema 18 with
// the P22 named-contract operations, on the single compilation track.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v18.md — § 1;
// rules/compiler/compiler_pipeline.md — §§ 32–34.
var explicitDialectSchema uint32

// inspectionSchemaVersion is the Sec MLIR schema those routes emit. The native
// track stays at its default schema until slices and ownership cleanup have a
// physical representation.
const inspectionSchemaVersion = 14

// unitDimensionSchemaVersion is the first Sec MLIR schema with UnitDimension
// values. The native track selects it only for a module that carries one,
// because sec-lower-unit-dimensions lowers them while the other schema-13
// constructs stay rejected at its entry.
const unitDimensionSchemaVersion = 13

// usesUnitDimensionValues reports whether a module's type table holds the
// UnitDimension value type.
// Rules: rules/corrections/applied/md062-unit-metadata-value-types-correction-20261027-20261121.md — §§ 7(12), 12(8).
func usesUnitDimensionValues(module *semantic.Module) bool {
	for _, typ := range module.Types.All() {
		if typ.Kind == semantic.TypeUnitDimension {
			return true
		}
	}
	return false
}

// rawPointerSchemaVersion is the first Sec MLIR schema with raw pointers
// (!sec.raw_ptr, string.Ptr and uint(ptr)) and inline asm (sec.asm). The
// native track selects it only for a module that carries one, as it selects
// schema 13 for UnitDimension.
// Rules: rules/memory/raw_pointers.md — §§ 9, 32-33;
// rules/platform/inline_assembly.md — § 15.
const rawPointerSchemaVersion = 20

// nativeSchemaFor is the schema the native track emits a module at: the
// first schema that holds its raw pointers, inline asm, UnitDimension values
// or defer registrations, or 0 for the default schema.
// Rules: rules/memory/raw_pointers.md — § 32;
// rules/mlir/dialect-versions/sec_mlir_dialect_v20.md — § 1.
func nativeSchemaFor(module *semantic.Module) uint32 {
	for _, typ := range module.Types.All() {
		if typ.Kind == semantic.TypeRawPointer {
			return rawPointerSchemaVersion
		}
	}
	for _, function := range module.Functions {
		for _, block := range function.Blocks {
			for _, operation := range block.Operations {
				if operation.Kind == semantic.OpInlineAsm {
					return rawPointerSchemaVersion
				}
			}
		}
	}
	if usesUnitDimensionValues(module) {
		return unitDimensionSchemaVersion
	}
	// The hidden allocation context of runtime string materialization
	// (BuildOptions.NativeStringMaterialization) is a schema-15 type and
	// string.materialize a schema-19 operation; the raw-pointer schema holds both.
	// An Arena value (BuildOptions.NativeOwnedArena) is schema-15 and its
	// MD-168 layout record schema 20; a default Arena has no context.
	for _, typ := range module.Types.All() {
		if typ.Kind == semantic.TypeAllocationContext || typ.Kind == semantic.TypeArena {
			return rawPointerSchemaVersion
		}
	}
	// Defer registration and its cleanup execution points
	// (BuildOptions.NativeDefer) are schema-13 operations.
	for _, function := range module.Functions {
		for _, block := range function.Blocks {
			for _, operation := range block.Operations {
				if operation.Kind == semantic.OpCleanupDeferRegister {
					return deferSchemaVersion
				}
			}
		}
	}
	return 0
}

// deferSchemaVersion is the first Sec MLIR schema with cleanup.defer-register,
// cleanup.run-scope and cleanup.run-function (P17 §§ 41-44).
const deferSchemaVersion = 13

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
	module := buildSemanticUnit(analyzed, inputFile, maxPackage, requested, export, nil)
	return emitSecDialectModule(module, analyzed, target, maxPackage, export), module
}

// buildSemanticUnit builds one module's verified Semantic IR; demanded, when
// non-nil, limits an exported unit to the functions its importers call
// (semantic.BuildOptions.Demanded).
func buildSemanticUnit(analyzed analyzedProgram, inputFile string, maxPackage uint8, requested string, export bool, demanded func(semantic.FunctionID) bool) *semantic.Module {
	module, err := semantic.Build(analyzed.Program, analyzed.Analyzer, semantic.BuildOptions{RequestedModule: requested, SourceFiles: []string{inputFile}, MaxPackage: maxPackage, Exported: export, Demanded: demanded, NativeStringMaterialization: true, NativeDefer: true, NativeOwnedArena: true})
	if err != nil {
		reportPipelineError("semantic IR", physicalReferenceBoundary(analyzed, inputFile, maxPackage, err))
		exitCLI(4)
	}
	if err := canonicalizeIRSources(module, inputFile); err != nil {
		reportPipelineError("semantic IR", err)
		exitCLI(4)
	}
	return module
}

// emitSecDialectModule emits verified Sec dialect MLIR for a built module.
func emitSecDialectModule(module *semantic.Module, analyzed analyzedProgram, target CompilerTarget, maxPackage uint8, export bool) []byte {
	targetDefinition, ok := findTargetDefinition(target)
	if !ok {
		reportToolError("target", "unsupported target %s", target.String())
		exitCLI(1)
	}
	scalarPlan, err := targetDefinition.scalarPlan()
	if err != nil {
		reportToolError("target", "%v", err)
		exitCLI(1)
	}
	scalarPlan.BoundedMemory = analyzed.Analyzer.BoundedMemoryFacts()
	options := secmlirlowering.EmitOptions{ExportSymbols: export}
	options.DialectVersion = nativeSchemaFor(module)
	if maxPackage >= inspectionMaxPackage && options.DialectVersion < inspectionSchemaVersion {
		options.DialectVersion = inspectionSchemaVersion
	}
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

// translateToLLVMIR translates LLVM dialect MLIR to textual LLVM IR.
func translateToLLVMIR(llvmDialectPath string, llvmPath string, mlirBin string) {
	if err := mlirtoolchain.NewToolchain(mlirBin).TranslateToLLVMIR(llvmDialectPath, llvmPath); err != nil {
		reportPipelineError("LLVM IR translation", err)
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

// physicalReferenceBoundary names the real limitation when a lowering route
// rejects a program that the inspection routes accept: Places, safe references
// and ownership cleanup have no physical representation or ABI yet (MD-086 § 2(4)).
// It keeps the original location, and the error stays an unsupported-lowering
// capability failure, never a source error.
func physicalReferenceBoundary(analyzed analyzedProgram, inputFile string, maxPackage uint8, err error) error {
	unsupported, ok := err.(*semantic.UnsupportedFeatureError)
	if !ok || maxPackage >= inspectionMaxPackage {
		return err
	}
	if _, inspectable := semantic.Build(analyzed.Program, analyzed.Analyzer, semantic.BuildOptions{SourceFiles: []string{inputFile}, MaxPackage: inspectionMaxPackage}); inspectable != nil {
		return err
	}
	return &semantic.UnsupportedFeatureError{
		Feature:  "physical representation of Places, safe references and ownership cleanup (" + unsupported.Feature + "); inspect this program with emit-ir or emit-sec-mlir",
		Package:  unsupported.Package,
		Location: unsupported.Location,
	}
}
