package main

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync/atomic"

	"sec/internal/ast"
	semantic "sec/internal/ir/semantic"
	"sec/internal/layout"
	"sec/internal/linking"
	secmlirlowering "sec/internal/lowering/secmlir"
	mlirtoolchain "sec/internal/mlir"
	"sec/internal/sema"
	"sec/internal/testexec"
)

// testRunCounter makes each provider run identity of one sec test process unique.
var testRunCounter atomic.Uint64

// testIdentityKey is an unambiguous key of a structured test identity.
func testIdentityKey(identity sema.TestIdentity) string {
	return identity.Module + "\x00" + strings.Join(identity.Path, "\x00")
}

// testPlanUnit is one compiled test module of a sec test run: its analyzed
// program, source files, selected tests and the TestIdBase that keeps its
// compact TestIds unique across the plan (testing.md §§ 26.3, 36.2).
type testPlanUnit struct {
	program  *ast.Program
	analyzer *sema.Analyzer
	files    []string
	selected []sema.ResolvedTestMetadata
	base     uint32
}

// executeTestPlan builds one static harness artifact for the selected tests
// of every test module in the plan (testing.md §§ 26.3, 27.4, 28.7, 32,
// 34.3–34.4) on the single native track and runs it once through the hosted
// NativeProvider. Each test module lowers to a runner; a generated main runs
// the runners in plan order, so fail-fast and TestId order span the whole
// plan. A module the track cannot build, or whose required code cannot be
// lowered, is execution-unavailable on its own; a target without an
// execution provider makes every module unavailable. Neither is a test
// failure (§§ 30.4, 35.3). The result has one Execution per unit.
//
// Rules:
//   - rules/tooling/testing.md — §§ 26, 27.4, 28.7, 29–31, 32–37
//   - rules/compiler/compiler_pipeline.md — §§ 32–34 single compilation track
func executeTestPlan(units []testPlanUnit, command testCommand) []testexec.Execution {
	executions := make([]testexec.Execution, len(units))
	all := func(execution testexec.Execution) []testexec.Execution {
		for index := range executions {
			if len(units[index].selected) > 0 {
				executions[index] = execution
			}
		}
		return executions
	}
	unavailable := func(format string, args ...any) testexec.Execution {
		return testexec.Execution{Status: testexec.Unavailable, Err: fmt.Errorf(format, args...)}
	}
	runnable := false
	for index, unit := range units {
		if len(unit.selected) == 0 {
			executions[index] = testexec.Execution{Status: testexec.Completed}
		} else {
			runnable = true
		}
	}
	if !runnable {
		return executions
	}
	definition, err := requireTargetCanLink(command.target)
	if err != nil {
		return all(unavailable("%v", err))
	}
	var files []string
	for _, unit := range units {
		if len(unit.selected) > 0 {
			files = unit.files
			break
		}
	}
	plan, problems := cliScalarPlan(cliPlanRequest(files, command.target), definition)
	if len(problems) != 0 {
		return all(unavailable("%v", problems[0].Message))
	}
	// § 34.2: the artifact runs only where a provider can execute exactly
	// this target; it is never rebuilt for the host.
	if plan.TargetOS != runtime.GOOS || plan.TargetArch != runtime.GOARCH || plan.Profile != "hosted" {
		return all(unavailable("no execution provider for target %s on this %s/%s host", command.target.String(), runtime.GOOS, runtime.GOARCH))
	}
	directory, err := os.MkdirTemp("", "sec-test-*")
	if err != nil {
		return all(unavailable("%v", err))
	}
	defer os.RemoveAll(directory)
	artifact, included, failures, err := buildTestPlanArtifact(units, definition, plan, directory)
	for index, failure := range failures {
		executions[index] = testexec.Execution{Status: testexec.Unavailable, Err: failure}
	}
	if err != nil {
		for _, index := range included {
			executions[index] = testexec.Execution{Status: testexec.Unavailable, Err: err}
		}
		return executions
	}
	if len(included) == 0 {
		return executions
	}
	provider, err := testexec.NewNativeProvider(artifact)
	if err != nil {
		for _, index := range included {
			executions[index] = testexec.Execution{Status: testexec.Unavailable, Err: err}
		}
		return executions
	}
	request := testexec.Request{RunID: fmt.Sprintf("sec-test-%d-%d", os.Getpid(), testRunCounter.Add(1)), Artifact: artifact, FailFast: command.failFast}
	execution := testexec.Run(context.Background(), provider, request)
	for _, index := range included {
		executions[index] = execution
	}
	return executions
}

// compileTestObject lowers one Semantic IR module to an object on the single
// native track: Sec MLIR, the LLVM dialect (with its harness role for a test
// plan module), LLVM IR and llc object code. Every unit exports its
// functions under module-independent symbols, so the modules of one plan
// link together and resolve each other's imports (linking.md §§ 9, 15, 19).
func compileTestObject(toolchain mlirtoolchain.Toolchain, module *semantic.Module, plan layout.ResolvedScalarPlan, triple, base string, role *mlirtoolchain.TestHarnessRole) (string, error) {
	plan.BoundedMemory, plan.Ownership = module.BoundedMemory, module.Ownership
	options := secmlirlowering.EmitOptions{ExportSymbols: true}
	options.DialectVersion = secmlirlowering.RequiredSchema(module, dialectSchemaVersion)
	text, err := secmlirlowering.EmitWithOptions(module, plan, options)
	if err != nil {
		return "", err
	}
	secPath, dialect, llvmPath, object := base+".sec.mlir", base+".llvm.mlir", base+".ll", base+".o"
	if err := os.WriteFile(secPath, text, 0o644); err != nil {
		return "", err
	}
	if role != nil {
		err = toolchain.LowerSecTestPlanModuleToLLVM(secPath, dialect, *role)
	} else {
		err = toolchain.LowerSecToLLVM(secPath, dialect, "")
	}
	if err != nil {
		return "", err
	}
	if err := toolchain.TranslateToLLVMIR(dialect, llvmPath); err != nil {
		return "", err
	}
	if err := toolchain.CompileObject(llvmPath, object, triple, plan.CPU.Codegen...); err != nil {
		return "", err
	}
	return object, nil
}

// observeTestArtifact, when set by tests, receives the modules compiled into
// each test artifact (testing.md § 28.7 regression evidence).
var observeTestArtifact func(compiled []*semantic.Module)

// testHarnessModule is the Semantic IR identity of the generated module
// holding the harness main of a test plan; it has no Sec functions.
const testHarnessModule = "sec.test.harness"

// buildTestPlanArtifact builds, retains, lowers and links the static harness
// artifact of the selected tests of every unit in directory: unselected test
// bodies are never built and only the code the selected tests reach is
// compiled and linked (testing.md §§ 28.7, 32). A module imported by several
// units, or itself a test module of the plan, is built and linked once.
// It returns the artifact, the units it runs, the per-unit reasons a unit
// is not run, and an error that affects every included unit.
func buildTestPlanArtifact(units []testPlanUnit, definition TargetDefinition, plan layout.ResolvedScalarPlan, directory string) (testexec.Artifact, []int, map[int]error, error) {
	failures := map[int]error{}
	toolchain := mlirtoolchain.NewToolchain("")
	if err := verifyBackendDataLayout(toolchain, definition.Definition); err != nil {
		for index, unit := range units {
			if len(unit.selected) > 0 {
				failures[index] = err
			}
		}
		return testexec.Artifact{}, nil, failures, nil
	}
	program := testPlanModules{units: units, owners: map[string]int{}, modules: map[string]*semantic.Module{}, demands: map[string]map[semantic.FunctionID]bool{}}
	tests := map[int]*semantic.Module{}
	for index, unit := range units {
		if len(unit.selected) == 0 {
			continue
		}
		name := unit.selected[0].Identity.Module
		if _, taken := program.owners[name]; taken {
			failures[index] = fmt.Errorf("test module %s is selected by more than one test compilation", name)
			continue
		}
		program.owners[name] = index
		built, err := program.build(index, name, nil)
		if err != nil {
			delete(program.owners, name)
			failures[index] = fmt.Errorf("the native track cannot build this test module yet: %v", err)
			continue
		}
		program.modules[name] = built
		tests[index] = built
	}
	// Imported modules are built after every test module, so a module that
	// is itself tested in this plan is linked once, as its test module.
	for index := range units {
		if tests[index] == nil {
			continue
		}
		if err := program.buildImports(index, tests[index].Identity); err != nil {
			failures[index] = fmt.Errorf("the native track cannot build an imported module yet: %v", err)
			delete(tests, index)
		}
	}
	modules := program.modules
	for index, built := range tests {
		tests[index] = modules[built.Identity]
	}
	ordered := make([]*semantic.Module, 0, len(modules))
	for _, module := range modules {
		ordered = append(ordered, module)
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Identity < ordered[j].Identity })
	// § 28.7: only the selected tests and the code they reach go into the
	// artifact; unselected test bodies were never built.
	semantic.RetainReachable(ordered, func(function *semantic.Function) bool {
		return function.Test != nil || function.Subtest != nil
	})
	testModules := map[string]bool{}
	for _, built := range tests {
		testModules[built.Identity] = true
	}
	objects := map[string]string{}
	lowering := map[string]error{}
	runners := map[string]string{}
	var compiled []*semantic.Module
	lower := func(module *semantic.Module) error {
		if err, done := lowering[module.Identity]; done {
			return err
		}
		var role *mlirtoolchain.TestHarnessRole
		if testModules[module.Identity] {
			runners[module.Identity] = fmt.Sprintf("sec_test_run_%d", len(runners)+1)
			role = &mlirtoolchain.TestHarnessRole{Runner: runners[module.Identity], TestCount: -1}
		}
		object, err := compileTestObject(toolchain, module, plan, definition.LLVMTriple, filepath.Join(directory, fmt.Sprintf("module%d", len(lowering))), role)
		if err != nil {
			kind := "an imported module"
			if role != nil {
				kind = "this test module"
			}
			err = fmt.Errorf("the native track cannot lower %s yet: %v", kind, err)
		} else {
			objects[module.Identity] = object
			compiled = append(compiled, module)
		}
		lowering[module.Identity] = err
		return err
	}
	var included []int
	var runnerOrder []string
	var artifactTests []testexec.Test
	for index := range units {
		built := tests[index]
		if built == nil {
			continue
		}
		var failure error
		for _, module := range testModulesInUse(built, modules) {
			if err := lower(module); err != nil && failure == nil {
				failure = err
			}
		}
		if failure != nil {
			failures[index] = failure
			continue
		}
		included = append(included, index)
		runnerOrder = append(runnerOrder, runners[built.Identity])
		artifactTests = append(artifactTests, testArtifactMetadata(built, units[index].selected, plan.PointerWidthBits)...)
	}
	if len(included) == 0 {
		return testexec.Artifact{}, nil, failures, nil
	}
	if observeTestArtifact != nil {
		observeTestArtifact(compiled)
	}
	harness := &semantic.Module{Version: tests[included[0]].Version, Identity: testHarnessModule, Types: semantic.NewTypeTable(), PointerWidthBits: tests[included[0]].PointerWidthBits}
	mainObject, err := compileTestObject(toolchain, harness, plan, definition.LLVMTriple, filepath.Join(directory, "harness"),
		&mlirtoolchain.TestHarnessRole{Runners: runnerOrder, TestCount: len(artifactTests)})
	if err != nil {
		return testexec.Artifact{}, included, failures, fmt.Errorf("the native track cannot lower the test harness yet: %v", err)
	}
	// Only the objects the included units require are linked.
	linked := map[string]bool{}
	linkUnits := []linkUnit{{module: harness, object: mainObject, export: true, runners: runnerOrder}}
	for _, index := range included {
		for _, module := range testModulesInUse(tests[index], modules) {
			if !linked[module.Identity] {
				linked[module.Identity] = true
				linkUnits = append(linkUnits, linkUnit{module: module, object: objects[module.Identity], export: true, runner: runners[module.Identity]})
			}
		}
	}
	buildOptions, problems := resolveCLIBuildOptions(units[0].files, CompilerTarget{OS: definition.OS, Arch: definition.Arch})
	if len(problems) != 0 {
		return testexec.Artifact{}, included, failures, problems[0]
	}
	executable := filepath.Join(directory, "tests")
	var linkOutput bytes.Buffer
	link, err := planLink(context.Background(), linkJob{units: linkUnits, driver: linking.ToolchainRequest{Driver: "clang", Origin: "sec test"}, target: definition,
		planID: plan.Fingerprints().Plan, output: executable, strip: buildOptions.Strip})
	if err == nil {
		err = link.Link(context.Background(), &linkOutput, &linkOutput)
	}
	if err != nil {
		return testexec.Artifact{}, included, failures, fmt.Errorf("linking the test artifact failed: %w %s", err, linkOutput.String())
	}
	return testexec.Artifact{Path: executable, PlanID: plan.Fingerprints().Plan, Plan: plan, Tests: artifactTests}, included, failures, nil
}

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
	pending := []string{root}
	for len(pending) > 0 {
		name := pending[0]
		pending = pending[1:]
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
			built, err := p.build(index, target, demands[target])
			if err != nil {
				return err
			}
			modules[target] = built
			pending = append(pending, target)
		}
	}
	p.modules, p.demands = modules, demands
	return nil
}

// testModulesInUse is the test module followed, in identity order, by the
// modules whose functions it still reaches, directly or through another
// retained module (testing.md § 28.7).
func testModulesInUse(entry *semantic.Module, modules map[string]*semantic.Module) []*semantic.Module {
	used := map[string]bool{entry.Identity: true}
	pending := []*semantic.Module{entry}
	for len(pending) > 0 {
		module := pending[0]
		pending = pending[1:]
		for _, function := range module.Functions {
			if function.Imported && !used[function.DefiningModule] {
				used[function.DefiningModule] = true
				if next := modules[function.DefiningModule]; next != nil {
					pending = append(pending, next)
				}
			}
		}
	}
	names := make([]string, 0, len(used))
	for name := range used {
		if name != entry.Identity && modules[name] != nil {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	result := []*semantic.Module{entry}
	for _, name := range names {
		result = append(result, modules[name])
	}
	return result
}

// testArtifactMetadata pairs each selected test's Sema identity with the
// compact TestId and assertion table of its test entry, the host-side
// metadata the event transport refers to (testing.md §§ 31.3, 36.2).
func testArtifactMetadata(module *semantic.Module, selected []sema.ResolvedTestMetadata, pointerBits uint16) []testexec.Test {
	entries := map[string]*semantic.TestEntry{}
	for _, function := range module.Functions {
		if function.Test != nil {
			entries[testIdentityKey(sema.TestIdentity{Module: function.Test.Module, Path: function.Test.Path})] = function.Test
		}
	}
	tests := []testexec.Test{}
	for _, metadata := range selected {
		entry := entries[testIdentityKey(metadata.Identity)]
		if entry == nil {
			continue
		}
		test := testexec.Test{Identity: metadata.Identity, Source: metadata.Source, ID: entry.ID}
		for _, assertion := range entry.Assertions {
			test.Assertions = append(test.Assertions, testexec.Assertion{
				ID: assertion.ID, Kind: string(assertion.Kind), Message: assertion.Message, RuntimeMessage: assertion.RuntimeMessage,
				Source:    sema.TestSourceLocation{File: assertion.Location.File, Line: assertion.Location.Line, Column: assertion.Location.Column},
				ErrorType: assertion.ErrorType, ErrorValues: errorIdentityNames(module, assertion),
				ErrorPayloads: errorPayloadFormats(module, assertion, pointerBits),
				Equality:      assertion.Equality, ComparedType: assertion.ComparedType,
				Values: equalityValueFormat(module, assertion, pointerBits),
			})
		}
		for _, subtest := range entry.Subtests {
			test.Subtests = append(test.Subtests, testexec.Subtest{
				Site: subtest.ID, Parent: subtest.Parent, Name: subtest.Name, RuntimeName: subtest.RuntimeName,
				Source: sema.TestSourceLocation{File: subtest.Location.File, Line: subtest.Location.Line, Column: subtest.Location.Column},
			})
		}
		tests = append(tests, test)
	}
	return tests
}

// equalityValueFormat gives the host the rendering of the values an equality
// failure carries: the width of a target-sized integer is the artifact's
// pointer width, and an enum value renders as Type.Case (testing.md
// §§ 19.1-19.3).
func equalityValueFormat(module *semantic.Module, assertion semantic.TestAssertion, pointerBits uint16) *testexec.ValueFormat {
	if assertion.Values == nil {
		return nil
	}
	return hostValueFormat(module, *assertion.Values, assertion.ComparedType, pointerBits)
}

// errorPayloadFormats gives the host the rendering of the scalar payload an
// unexpected union error of each payloaded variant carries (testing.md
// § 10.3), keyed by the variant's error identity.
func errorPayloadFormats(module *semantic.Module, assertion semantic.TestAssertion, pointerBits uint16) map[uint32]*testexec.ValueFormat {
	if len(assertion.ErrorPayloads) == 0 {
		return nil
	}
	formats := map[uint32]*testexec.ValueFormat{}
	for identity, values := range assertion.ErrorPayloads {
		typeName := ""
		if values.Kind == semantic.TestValueEnum {
			for _, enum := range module.Enums {
				if enum.TypeID == values.Enum {
					typeName = enum.Name
				}
			}
		}
		formats[identity] = hostValueFormat(module, values, typeName, pointerBits)
	}
	return formats
}

// hostValueFormat is the host rendering of one transported value format: a
// target-sized integer has the artifact's pointer width and an enum value
// renders as Type.Case (testing.md §§ 19.1-19.3).
func hostValueFormat(module *semantic.Module, values semantic.TestValueFormat, typeName string, pointerBits uint16) *testexec.ValueFormat {
	format := &testexec.ValueFormat{Kind: string(values.Kind), Bits: values.Bits, TypeName: typeName}
	if values.TargetSize {
		format.Bits = pointerBits
	}
	if values.Kind == semantic.TestValueEnum {
		for _, enum := range module.Enums {
			if enum.TypeID != values.Enum {
				continue
			}
			format.EnumNames = map[uint64]string{}
			for _, enumCase := range enum.Cases {
				if enumCase.Value == nil {
					continue
				}
				// The transport carries the value's bits zero-extended from its width.
				bits := new(big.Int).Set(enumCase.Value)
				if bits.Sign() < 0 && format.Bits > 0 && format.Bits <= 64 {
					bits.Add(bits, new(big.Int).Lsh(big.NewInt(1), uint(format.Bits)))
				}
				if bits.IsUint64() {
					format.EnumNames[bits.Uint64()] = typeName + "." + enumCase.Name
				}
			}
		}
	}
	return format
}

// errorIdentityNames renders the identity an unexpected-error event carries:
// the value of an integer-represented error enum as Type.Case (testing.md
// § 19.3) and the variant index of a union error as Type.Variant (§ 10.3).
func errorIdentityNames(module *semantic.Module, assertion semantic.TestAssertion) map[uint32]string {
	if assertion.Kind != semantic.TestEventUnexpectedError {
		return nil
	}
	if len(assertion.ErrorVariants) > 0 {
		names := map[uint32]string{}
		for index, variant := range assertion.ErrorVariants {
			names[uint32(index)] = assertion.ErrorType + "." + variant
		}
		return names
	}
	for _, enum := range module.Enums {
		if enum.TypeID != assertion.ErrorTypeID || enum.RepresentationKind != semantic.EnumRepresentationInteger {
			continue
		}
		names := map[uint32]string{}
		for _, enumCase := range enum.Cases {
			if enumCase.Value != nil && enumCase.Value.IsUint64() && enumCase.Value.Uint64() <= 0xffffffff {
				names[uint32(enumCase.Value.Uint64())] = assertion.ErrorType + "." + enumCase.Name
			}
		}
		return names
	}
	return nil
}
