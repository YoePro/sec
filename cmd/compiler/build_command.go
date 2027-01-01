package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"sec/internal/ir/semantic"
	"sec/internal/linking"
	mlirtoolchain "sec/internal/mlir"
	"sec/internal/project"
)

// runBuildCommand validates entry and lowering prerequisites before selecting
// a backend and producing target artifacts.
// Rules: rules/compiler/compiler_pipeline.md — §§32–34;
// rules/compiler/initialization.md — §20 Target entry contracts;
// rules/projects/projects.md — §§28–31,48(1–2) counter validation and commit.
func runBuildCommand(args []string) {
	options, ok := parseBuildCommandOptions(args, hostCompilerTarget())
	if !ok {
		printUsage()
		exitCLI(1)
	}
	if versions := validateDiscoveredProjectManifests([]string{options.InputFile}); versions.Errors > 0 {
		printDiagnosticSummary(versions)
		exitCLI(3)
	}
	selection, err := selectBuildJobs(options)
	if err != nil {
		reportToolError("project", "%v", err)
		exitCLI(1)
	}
	var invocation *project.BuildInvocation
	if selection.manifest != "" {
		invocation, err = project.BeginBuildInvocation(context.Background(), selection.manifest, selection.target, options.BuildNumber)
		if err != nil {
			reportToolError("project", "%v", err)
			exitCLI(1)
		}
		defer invocation.Close()
		// A waiting parallel build can observe new manifest facts when it gets
		// the lock. Replan Variants from that snapshot before compiling them.
		refreshed, err := selectBuildJobs(options)
		if err != nil {
			reportToolError("project", "%v", err)
			exitCLI(1)
		}
		if refreshed.snapshot != invocation.Manifest().Text() || refreshed.target != selection.target {
			reportToolError("project", "manifest changed during build selection")
			exitCLI(1)
		}
		selection = refreshed
	}
	// A source-file build names its job after the platform, not a Variant;
	// only a named Target build has declared Variant jobs.
	info, statErr := os.Stat(options.InputFile)
	namedTarget := statErr != nil || info.IsDir()
	cliBuildInvocation = invocation
	defer func() { cliBuildInvocation = nil }()
	if err := checkBuildDestinations(selection.jobs); err != nil {
		reportToolError("output", "%v", err)
		exitCLI(3)
	}
	cliBuildProfile = options.Profile
	defer func() { cliBuildProfile = "" }()
	for _, job := range selection.jobs {
		// MD-021 § 8.7(3): each Variant resolves its own binding environment.
		cliCBindingVariant, cliPlanTarget = "", ""
		if selection.manifest != "" {
			cliPlanTarget = selection.target
			if namedTarget {
				cliCBindingVariant = job.name
				cliDiagnostics.plan = &occurrencePlan{Target: selection.target, Variant: job.name, Platform: job.options.Target.String()}
			}
		}
		runBuildVariant(job.options, invocation, job.name)
	}
	cliCBindingVariant, cliPlanTarget, cliDiagnostics.plan = "", "", nil
	if invocation != nil {
		if err := invocation.Commit(); err != nil {
			reportToolError("build commit", "%v", err)
			exitCLI(5)
		}
		fmt.Printf("built %s version %s\n", selection.target, invocation.Rendered())
	}
}

// runBuildVariant compiles one Variant using its logical build's resolved version.
// Rules: rules/compiler/compiler_pipeline.md — §§32–34;
// rules/projects/projects.md — §§29(3–7),30(2),31(1–2),34(2).
func runBuildVariant(options buildCommandOptions, invocation *project.BuildInvocation, variant string) {
	input, err := os.ReadFile(options.InputFile)
	if err != nil {
		reportToolError("read", "%v", err)
		exitCLI(1)
	}

	targetDefinition, err := requireTargetCanLink(options.Target)
	if err != nil {
		reportToolError("target", "%s", err)
		exitCLI(1)
	}

	buildOptions, optionProblems := resolveCLIBuildOptions([]string{options.InputFile}, options.Target)
	for _, problem := range optionProblems {
		reportToolError("manifest", "%v", problem)
	}
	if len(optionProblems) != 0 {
		printDiagnosticSummary(diagnosticSummary{Errors: len(optionProblems)})
		exitCLI(3)
	}

	analyzed := parseAndAnalyzeSourceForTargetWithAnalyzerMode(string(input), options.InputFile, options.Target, false)
	startup, shutdown, entryErrors := validateBuildEntry(analyzed, options.InputFile)
	for _, err := range entryErrors {
		printSemaError(os.Stderr, err)
	}
	if len(entryErrors) > 0 {
		printDiagnosticSummary(diagnosticSummary{Errors: len(entryErrors), Warnings: len(analyzed.Analyzer.Warnings())})
		exitCLI(3)
	}
	requireOutputLoweringReadiness(analyzed, options.InputFile)
	if options.OutputSet == false && invocation != nil {
		if err := os.MkdirAll(filepath.Dir(options.OutputFile), 0755); err != nil {
			reportToolError("write", "%v", err)
			exitCLI(1)
		}
	}
	secMLIR, entryModule := emitSecDialectUnit(analyzed, options.InputFile, options.Target, nativeTrackMaxPackage, "", false)
	entry := commandEntryIdentity(entryModule, analyzed, options.InputFile)
	if entry == "" {
		reportToolError("build", "the entry module of %s defines no `fn main() int`", options.InputFile)
		exitCLI(3)
	}
	llvmDialectPath, cleanup := lowerToLLVMDialect(secMLIR, entry, options.MLIRBin, options.MLIROutputFile)
	defer cleanup()
	llvmPath := options.LLVMOutputFile
	if llvmPath == "" {
		path, remove, err := createTempOutputPath(".ll")
		if err != nil {
			reportToolError("temp file", "%v", err)
			exitCLI(1)
		}
		if remove {
			defer os.Remove(path)
		}
		llvmPath = path
	}
	translateToLLVMIR(analyzed.Analyzer, llvmDialectPath, llvmPath, options.MLIRBin)
	if invocation != nil {
		data, err := os.ReadFile(llvmPath)
		if err != nil {
			reportToolError("read", "%v", err)
			exitCLI(1)
		}
		if err := os.WriteFile(llvmPath, append([]byte(buildVersionLLVMComment(invocation, variant, options, buildOptions)), data...), 0644); err != nil {
			reportToolError("write", "%v", err)
			exitCLI(1)
		}
	}

	// The LLVM IR is compiled by the llc of the same LLVM build that produced
	// it; textual IR never reaches a differently versioned clang (2026-10-18).
	objectPath, removeObject, err := createTempOutputPath(".o")
	if err != nil {
		reportToolError("temp file", "%v", err)
		exitCLI(1)
	}
	if removeObject {
		defer os.Remove(objectPath)
	}
	// MD-141 § 4(3)-(4): the code generator must apply exactly the data
	// layout whose alignments the layout facts were resolved from; a
	// different backend layout fails closed instead of emitting objects
	// whose physical layout disagrees with Sema/LSP (layout.md § 47.5).
	if err := verifyBackendDataLayout(mlirtoolchain.NewToolchain(options.MLIRBin), targetDefinition.Definition); err != nil {
		reportPipelineError("object code generation", err)
		exitCLI(4)
	}
	if err := mlirtoolchain.NewToolchain(options.MLIRBin).CompileObject(llvmPath, objectPath, targetDefinition.LLVMTriple, analyzed.Analyzer.PlanCPU().Codegen...); err != nil {
		reportPipelineError("object code generation", withAsmSource(analyzed.Analyzer, err))
		exitCLI(4)
	}

	// Every imported module the program calls is compiled into its own object
	// (one Semantic IR per module; linking.md § 15).
	moduleObjects, removeModuleObjects := importedModuleObjects(analyzed, options.InputFile, options.Target, entryModule, options.MLIRBin, targetDefinition.LLVMTriple)
	defer removeModuleObjects()

	artifactPath, publishArtifact, removeStaged, err := stagedArtifact(options)
	if err != nil {
		reportToolError("temp file", "%v", err)
		exitCLI(1)
	}
	defer removeStaged()

	units := append([]linkUnit{{module: entryModule, object: objectPath, entry: semantic.FunctionID(entry)}}, moduleObjects...)
	origin := "the clang command of the build"
	if options.Clang != "clang" {
		origin = "--clang"
	}
	plan, err := planLink(context.Background(), linkJob{units: units, driver: linking.ToolchainRequest{Driver: options.Clang, Origin: origin}, target: targetDefinition,
		planID: analyzed.Analyzer.PlanFingerprints().Plan, variant: variant, output: artifactPath, strip: buildOptions.Strip, startup: startup, shutdown: shutdown, heap: analyzed.Analyzer.PlanHeap()})
	if err == nil {
		err = plan.Link(context.Background(), os.Stdout, os.Stderr)
	}
	if err != nil {
		reportPipelineError("link", err)
		removeStaged()
		if failure, ok := err.(*linking.Failure); ok && failure.Class == linking.ToolchainInvocationFailure {
			exitCLI(1)
		}
		exitCLI(5)
	}
	if err := publishArtifact(); err != nil {
		reportToolError("output", "%v", err)
		removeStaged()
		exitCLI(1)
	}

	if options.LinkPlanFile != "" {
		if err := writeLinkPlan(options.LinkPlanFile, plan); err != nil {
			reportToolError("output", "%v", err)
			exitCLI(1)
		}
	}

	printDiagnosticSummary(diagnosticSummary{Warnings: len(analyzed.Analyzer.Warnings())})
}

// buildVersionLLVMComment records the invocation's version and artifact identity
// in retained LLVM IR without introducing Sec build-metadata declarations.
// Rules: rules/projects/projects.md — §§30(2),31,34(2); §32(4) API ownership.
func buildVersionLLVMComment(invocation *project.BuildInvocation, variant string, options buildCommandOptions, buildOptions project.BuildOptions) string {
	return fmt.Sprintf("; Sec build version %q artifact %s\n", invocation.Rendered(), invocation.ArtifactIdentity(variant, options.Profile, options.Target.String(), buildOptions))
}
