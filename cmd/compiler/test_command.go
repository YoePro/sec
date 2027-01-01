package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/modules"
	"sec/internal/project"
	"sec/internal/sema"
	"sec/internal/testexec"
)

// testCommand is `sec test [--list] [--run <pattern>] [--json] [--fail-fast]
// [--target <os-arch>] [--module <path|prefix/...>]... [--file <path>]...`.
// Legacy positional filesystem inputs remain a separate compatibility form.
type testCommand struct {
	inputs           []string
	modules          []string
	files            []string
	run              *regexp.Regexp
	list             bool
	json             bool
	failFast         bool
	target           CompilerTarget
	targetSet        bool
	logicalTarget    string
	variant          string
	profile          string
	productionModule string
}

// testStatus keeps completed outcomes (§3.3) apart from selection and
// infrastructure states, which are never reported as Skipped (§3.3, §30.4).
type testStatus string

const (
	testPassed               testStatus = "passed"
	testFailed               testStatus = "failed"
	testSkipped              testStatus = "skipped"
	testCompilationFailed    testStatus = "compilation-failed"
	testExecutionUnavailable testStatus = "execution-unavailable"
	testExecutionFailed      testStatus = "execution-failed"
	// testNotRun is a selected test that fail-fast did not schedule (§29.2).
	testNotRun testStatus = "not-run"
	testListed testStatus = "listed"
)

// testFailure is one failure record of a failed test (§31.3).
type testFailure struct {
	Kind            string `json:"kind"`
	File            string `json:"file,omitempty"`
	Line            int    `json:"line,omitempty"`
	Column          int    `json:"column,omitempty"`
	Message         string `json:"message,omitempty"`
	UnexpectedError string `json:"unexpectedError,omitempty"`
	// NotEqual and Type report a failed equality expectation: the values
	// were not equal, compared as Type (testing.md §§ 19.1, 19.4).
	NotEqual bool   `json:"notEqual,omitempty"`
	Type     string `json:"type,omitempty"`
	// Expected and Actual are the rendered values the single evaluation of
	// the operands established, when the compared type has a rendering.
	Expected string `json:"expected,omitempty"`
	Actual   string `json:"actual,omitempty"`
}

// testResult is the structured record of one selected top-level test
// (testing.md §31.2, §31.5).
type testResult struct {
	Module   string     `json:"module"`
	Name     string     `json:"name"`
	Identity []string   `json:"identity"`
	File     string     `json:"file"`
	Line     int        `json:"line"`
	Column   int        `json:"column"`
	Status   testStatus `json:"status"`
	// Message is the skip message, or why the test was not executed.
	Message  string        `json:"message,omitempty"`
	Failures []testFailure `json:"failures,omitempty"`
	Logs     []string      `json:"logs,omitempty"`
	// Subtests are the completed testing.Run invocations below this one, in
	// start order; Identity extends the parent's path (testing.md §§ 6.4,
	// 22.4, 31.2).
	Subtests []testResult `json:"subtests,omitempty"`
}

// testModuleResult is one test compilation: the selected *_test.sec files of
// one directory and module together with their production sources.
type testModuleResult struct {
	Module         string                  `json:"module"`
	ModuleIdentity *modules.ModuleIdentity `json:"moduleIdentity,omitempty"`
	Plan           *testPlanContext        `json:"plan,omitempty"`
	Directory      string                  `json:"directory"`
	Files          []string                `json:"files"`
	Compiled       bool                    `json:"compiled"`
	Diagnostics    int                     `json:"diagnostics"`
	Tests          []testResult            `json:"tests"`
}

type testRunSummary struct {
	Selected             int `json:"selected"`
	Passed               int `json:"passed"`
	Failed               int `json:"failed"`
	Skipped              int `json:"skipped"`
	CompilationFailed    int `json:"compilationFailedModules"`
	ExecutionUnavailable int `json:"executionUnavailable"`
	ExecutionFailed      int `json:"executionFailed"`
	NotRun               int `json:"notRun"`
}

type testRunReport struct {
	Modules []testModuleResult `json:"modules"`
	Plans   []testPlanContext  `json:"plans,omitempty"`
	Summary testRunSummary     `json:"summary"`
	// Filter is the --run pattern; FilteredOut counts discovered tests it
	// did not select, so an empty selection is reported precisely (§29.4).
	Filter      string `json:"filter,omitempty"`
	FilteredOut int    `json:"filteredOut,omitempty"`
}

// Exit statuses of sec test. A run that cannot be completed is unsuccessful
// (§30.3) and each failure category keeps its own status (§30.4).
const (
	testExitSuccess              = 0
	testExitTestFailure          = 1
	testExitCompilationFailure   = 3
	testExitExecutionUnavailable = 4
	testExitExecutionFailure     = 5
)

// runTestCommand discovers, compiles, selects and reports source tests.
//
// Rules:
//   - rules/projects/projects.md — §§8–11,48(1–3) manifest version prerequisites
//   - rules/tooling/testing.md — §4 "Test source files", §26 "TestCompilationPlan"
//   - rules/tooling/testing.md — §27 "Test discovery", §28 "sec test", §29 "Runner behavior"
//   - rules/tooling/testing.md — §30 "Exit status and aggregate result", §31 "Test result reporting"
func runTestCommand(args []string, out io.Writer) int {
	command, err := parseTestCommandArgs(args, hostCompilerTarget())
	if err != nil {
		reportToolError("usage", "%v", err)
		return 1
	}
	jobs, err := selectTestCommandPlans(command)
	if err != nil {
		reportToolError("test", "%v", err)
		return 1
	}
	report := testRunReport{}
	if command.run != nil {
		report.Filter = command.run.String()
	}
	for _, job := range jobs {
		part, status := runTestCommandPlan(job)
		if status != 0 {
			return status
		}
		if context := testCommandContext(job); context != nil {
			report.Plans = append(report.Plans, *context)
			for index := range part.Modules {
				part.Modules[index].Plan = context
			}
		}
		report.Modules = append(report.Modules, part.Modules...)
		report.FilteredOut += part.FilteredOut
	}
	report.summarize()
	if command.json {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(report); err != nil {
			reportToolError("test", "%v", err)
			return 1
		}
	} else {
		report.writeHuman(out, command.list)
	}
	return report.exitStatus(command.list)
}

func parseTestCommandArgs(args []string, host CompilerTarget) (testCommand, error) {
	command := testCommand{target: host}
	for index := 0; index < len(args); index++ {
		switch arg := args[index]; {
		case arg == "--list":
			command.list = true
		case arg == "--json":
			command.json = true
		case arg == "--fail-fast":
			command.failFast = true
		case arg == "--variant" || arg == "--profile":
			value, err := projectSelectorValue(args, &index)
			if err != nil || !project.ValidProjectKey(value) {
				return testCommand{}, fmt.Errorf("%s requires a project key", arg)
			}
			if arg == "--variant" {
				if command.variant != "" {
					return testCommand{}, fmt.Errorf("--variant may be specified once")
				}
				command.variant = value
			} else {
				if command.profile != "" {
					return testCommand{}, fmt.Errorf("--profile may be specified once")
				}
				command.profile = value
			}
		case arg == "--module" || arg == "--file":
			value, err := projectSelectorValue(args, &index)
			if err != nil {
				return testCommand{}, err
			}
			if arg == "--module" {
				command.modules = append(command.modules, value)
			} else {
				command.files = append(command.files, value)
			}
		case arg == "--run" || arg == "--target":
			if index+1 >= len(args) {
				return testCommand{}, fmt.Errorf("%s requires a value", arg)
			}
			index++
			if arg == "--target" {
				target, ok := parseCompilerTarget(args[index])
				if !ok {
					return testCommand{}, fmt.Errorf("invalid target %q", args[index])
				}
				command.target = target
				command.targetSet = true
				continue
			}
			pattern, err := regexp.Compile(args[index])
			if err != nil {
				return testCommand{}, fmt.Errorf("invalid --run pattern: %v", err)
			}
			command.run = pattern
		case strings.HasPrefix(arg, "-"):
			return testCommand{}, fmt.Errorf("unknown test option %s", arg)
		default:
			command.inputs = append(command.inputs, arg)
		}
	}
	return command, nil
}

// testSourceGroup is the set of selected test files of one directory.
type testSourceGroup struct {
	dir         string
	files       []string
	moduleTests []string // complete applicable module; files remains the run selection
	identity    *modules.ModuleIdentity
}

// selectTestSourceGroups selects *_test.sec files. Explicit files must be
// test files; directories and globs are searched recursively over source
// module directories. Without inputs the active project (.sec/sec.toml) is
// the default scope: the white-box tests of its production modules and its
// tests/ integration tests (§28.2). The reserved project-root bin output
// directory and hidden directories such as .sec are never source modules
// and are not searched (projects.md §§ 15.3–15.4); tests of imported
// standard-library modules are never added implicitly (§28.4). A nested
// project is rejected by the governing-manifest validation (S1154).
func selectTestSourceGroups(inputs []string) ([]testSourceGroup, error) {
	if len(inputs) == 0 {
		cwd, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		root := project.RootOf(cwd)
		if _, err := os.Stat(filepath.Join(root, ".sec", "sec.toml")); err != nil {
			return nil, fmt.Errorf("no project manifest (.sec/sec.toml) found; pass test files or directories")
		}
		inputs = []string{root}
	}
	byDir := map[string][]string{}
	seen := map[string]bool{}
	add := func(path string) {
		clean := filepath.Clean(path)
		if !seen[clean] {
			seen[clean] = true
			byDir[filepath.Dir(clean)] = append(byDir[filepath.Dir(clean)], clean)
		}
	}
	for _, input := range inputs {
		matches := []string{input}
		if strings.ContainsAny(input, "*?[") {
			globbed, err := filepath.Glob(input)
			if err != nil {
				return nil, err
			}
			matches = globbed
		}
		if len(matches) == 0 {
			return nil, fmt.Errorf("%s: no matches", input)
		}
		for _, match := range matches {
			info, err := os.Stat(match)
			if err != nil {
				return nil, err
			}
			if !info.IsDir() {
				if !strings.HasSuffix(match, "_test.sec") {
					return nil, fmt.Errorf("%s is not a test file; test files are named *_test.sec", match)
				}
				add(match)
				continue
			}
			output := ""
			if root := project.RootOf(match); hasProjectManifest(root) {
				output = sameSourceFileKey(filepath.Join(root, "bin"))
			}
			err = filepath.WalkDir(match, func(path string, entry fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if entry.IsDir() {
					if path != match && strings.HasPrefix(entry.Name(), ".") {
						return filepath.SkipDir
					}
					if output != "" && sameSourceFileKey(path) == output && path != match {
						return filepath.SkipDir
					}
					return nil
				}
				if strings.HasSuffix(path, "_test.sec") {
					add(path)
				}
				return nil
			})
			if err != nil {
				return nil, err
			}
		}
	}
	dirs := make([]string, 0, len(byDir))
	for dir := range byDir {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)
	groups := make([]testSourceGroup, 0, len(dirs))
	for _, dir := range dirs {
		files := byDir[dir]
		sort.Strings(files)
		groups = append(groups, testSourceGroup{dir: dir, files: files})
	}
	return groups, nil
}

// hasProjectManifest reports whether dir is a project root with .sec/sec.toml.
func hasProjectManifest(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, ".sec", "sec.toml"))
	return err == nil && !info.IsDir()
}

// compileTestGroup builds one test compilation: the selected test files plus
// the production files of their directory module (white-box tests, §7), then
// discovers the top-level tests declared in the selected files (§27.2). The
// returned unit carries the selected tests into the run's plan.
func compileTestGroup(group testSourceGroup, command testCommand, report *testRunReport) (testModuleResult, testPlanUnit) {
	result := testModuleResult{Directory: group.dir, Files: group.files, Tests: []testResult{}, ModuleIdentity: group.identity}
	program := &ast.Program{}
	compileFiles := group.files
	if group.moduleTests != nil {
		compileFiles = group.moduleTests
	}
	for _, file := range compileFiles {
		parsed, counts := parseSourceFileWithDiagnostics(file)
		printParserWarningsForFile(file, parsed.Warnings)
		if result.Module == "" && parsed.Program != nil {
			result.Module = programModulePath(parsed.Program)
		}
		if counts.Errors > 0 {
			cliDiagnostics.parserDiagnostics(file, parsed.Diagnostics, parsed.Errors)
			result.Diagnostics += counts.Errors
			continue
		}
		program.Statements = append(program.Statements, parsed.Program.Statements...)
	}
	if result.Diagnostics > 0 {
		return result, testPlanUnit{}
	}
	if diagnostics := validateProductionGraph(program, command.target); diagnostics > 0 {
		result.Diagnostics += diagnostics
		return result, testPlanUnit{}
	}
	analyzer, diagnostics := analyzeTestProgram(program, command.target, compileFiles)
	result.Diagnostics += diagnostics
	if analyzer == nil || diagnostics > 0 {
		return result, testPlanUnit{}
	}
	result.Compiled = true
	selected := map[string]bool{}
	for _, file := range group.files {
		selected[sameSourceFileKey(file)] = true
	}
	pattern := ""
	if command.run != nil {
		pattern = command.run.String()
	}
	resolved, err := analyzer.SelectTests(pattern)
	if err != nil {
		reportToolError("test selection", "%v", err)
		result.Compiled = false
		return result, testPlanUnit{}
	}
	for _, metadata := range analyzer.ResolvedTests() {
		if selected[sameSourceFileKey(metadata.Source.File)] {
			report.FilteredOut++
		}
	}
	chosen := []sema.ResolvedTestMetadata{}
	for _, metadata := range resolved {
		if !selected[sameSourceFileKey(metadata.Source.File)] {
			continue
		}
		report.FilteredOut--
		chosen = append(chosen, metadata)
	}
	// Lowering takes the program Sema analyzed, without the declarations that
	// source selection left out.
	if active := analyzer.ActiveProgram(); active != nil {
		program = active
	}
	return result, testPlanUnit{program: program, analyzer: analyzer, files: compileFiles, selected: chosen}
}

// completeTestGroup records the outcome of each selected test of one test
// module from the plan's execution (or lists it).
func completeTestGroup(result *testModuleResult, unit testPlanUnit, execution testexec.Execution, command testCommand) {
	chosen := unit.selected
	invocations := map[string]testexec.Invocation{}
	for _, invocation := range execution.Report.Invocations {
		invocations[testIdentityKey(invocation.Identity)] = invocation
	}
	for _, metadata := range chosen {
		test := testResult{
			Module: metadata.Identity.Module, Name: metadata.Name,
			Identity: append([]string(nil), metadata.Identity.Path...),
			File:     metadata.Source.File, Line: metadata.Source.Line, Column: metadata.Source.Column,
		}
		switch invocation, ok := invocations[testIdentityKey(metadata.Identity)]; {
		case command.list:
			test.Status = testListed
		case execution.Status == testexec.Unavailable:
			test.Status, test.Message = testExecutionUnavailable, fmt.Sprint(execution.Err)
		case ok:
			applyInvocation(&test, invocation)
			test.Subtests = subtestResults(execution.Report.Invocations, metadata.Identity)
		case slices.ContainsFunc(execution.Report.NotRun, func(identity sema.TestIdentity) bool {
			return testIdentityKey(identity) == testIdentityKey(metadata.Identity)
		}):
			test.Status, test.Message = testNotRun, "not run: --fail-fast stopped after an earlier failure"
			if execution.Status != testexec.Completed {
				test.Message = "not run: the test run ended early: " + executionFailureMessage(execution, metadata.Identity)
			}
		default:
			test.Status, test.Message = testExecutionFailed, executionFailureMessage(execution, metadata.Identity)
		}
		result.Tests = append(result.Tests, test)
	}
	sort.SliceStable(result.Tests, func(i, j int) bool {
		left, right := result.Tests[i], result.Tests[j]
		if left.File != right.File {
			return left.File < right.File
		}
		return left.Line < right.Line
	})
}

// analyzeTestProgram runs the shared CLI compilation steps without exiting,
// so one failing test module does not hide the results of the others
// (§29.1). It returns nil and a nonzero count when compilation fails.
func analyzeTestProgram(program *ast.Program, target CompilerTarget, sourceFiles []string) (*sema.Analyzer, int) {
	siblings := assembleCLIModuleSources(program, target)
	if siblings.Errors > 0 {
		return nil, siblings.Errors
	}
	if err := validateProgramTarget(program, target); err != nil {
		reportToolError("target", "%s", err)
		return nil, 1
	}
	resolveCoreLibraryWithSources(program, sourceFiles)
	resolveStdlibImportsWithSources(program, target, sourceFiles)
	definition, ok := findTargetDefinition(target)
	if !ok {
		reportToolError("target", "%s", unsupportedTarget(target))
		return nil, 1
	}
	if _, problems := resolveCLIBuildOptions(sourceFiles, target); len(problems) != 0 {
		for _, problem := range problems {
			reportToolError("manifest", "%v", problem)
		}
		return nil, len(problems)
	}
	analyzer, problems := newPlanAnalyzer(program, target, definition, sourceFiles, sema.AnalysisStandard)
	for _, problem := range problems {
		reportPlanProblem(problem)
	}
	if len(problems) != 0 {
		return nil, len(problems)
	}
	analyzer.SetCompilationMode(sema.CompilationTest)
	analyzer.SetProgramTargetKind(sema.ProgramTargetTest)
	errors := analyzer.Analyze(program)
	// The generated harness entry uses the same initialization and shutdown
	// model as every executable Target (initialization.md § 27).
	if len(errors) == 0 {
		_, _, planErrors := analyzer.ProgramPlans(sema.ProgramTargetTest, "", lexer.Token{})
		errors = append(errors, planErrors...)
	}
	printSemaWarnings(analyzer)
	for _, err := range errors {
		printSemaError(os.Stderr, err)
	}
	return analyzer, len(errors)
}

// validateProductionGraph analyzes the production sources of the tested
// directory module on their own, before the TestCompilationPlan adds test
// source: test-only declarations and test-only imports therefore cannot make
// production source valid. A module without production source has nothing
// to validate. It returns the number of reported diagnostics.
//
// Rules:
//   - rules/tooling/testing.md — § 25.1 "Production must remain independently valid", § 25.3 "Test-only imports", § 26.2 "Production graph"
//   - rules/tooling/testing.md — § 4.3 "Production builds exclude test files"
func validateProductionGraph(testProgram *ast.Program, target CompilerTarget) int {
	var module *ast.ModuleStatement
	for _, statement := range testProgram.Statements {
		if declaration, ok := statement.(*ast.ModuleStatement); ok && declaration.Token.File != "" {
			module = declaration
			break
		}
	}
	if module == nil {
		return 0
	}
	// § 26.2: the production graph resolves as a production plan, so a
	// production import of a tests/ module fails here as in sec build.
	mode := cliCompilationMode
	cliCompilationMode = sema.CompilationProduction
	defer func() { cliCompilationMode = mode }()
	production := &ast.Program{Statements: []ast.Statement{module}}
	anchorOnly := strings.HasSuffix(module.Token.File, "_test.sec")
	if !anchorOnly {
		// A named Target may supply its actual production entry, rather than a
		// test-file anchor. Keep that file's declarations: sibling assembly
		// correctly considers its module declaration already loaded.
		production.Statements = append([]ast.Statement(nil), testProgram.Statements...)
		production.RecoveredSyntax = append(production.RecoveredSyntax, testProgram.RecoveredSyntax...)
	}
	siblings := assembleCLIModuleSources(production, target)
	if siblings.Errors > 0 {
		return siblings.Errors
	}
	if anchorOnly && len(production.Statements) == 1 {
		return 0
	}
	if anchorOnly {
		production.Statements = production.Statements[1:]
	}
	files := []string{}
	seen := map[string]bool{}
	for _, statement := range production.Statements {
		if declaration, ok := statement.(*ast.ModuleStatement); ok && !seen[declaration.Token.File] {
			seen[declaration.Token.File] = true
			files = append(files, declaration.Token.File)
		}
	}
	resolveCoreLibraryWithSources(production, files)
	resolveStdlibImportsWithSources(production, target, files)
	definition, ok := findTargetDefinition(target)
	if !ok {
		return 0
	}
	// The test plan reports a rejected plan selection; it is the same one.
	analyzer, problems := newPlanAnalyzer(production, target, definition, files, sema.AnalysisStandard)
	if len(problems) != 0 {
		return 0
	}
	errors := analyzer.Analyze(production)
	for _, err := range errors {
		printSemaError(os.Stderr, err)
	}
	return len(errors)
}

func sameSourceFileKey(path string) string {
	if absolute, err := filepath.Abs(path); err == nil {
		return absolute
	}
	return filepath.Clean(path)
}

func (r *testRunReport) summarize() {
	for _, module := range r.Modules {
		if !module.Compiled {
			r.Summary.CompilationFailed++
		}
		for _, test := range module.Tests {
			r.Summary.Selected++
			switch test.Status {
			case testPassed:
				r.Summary.Passed++
			case testFailed:
				r.Summary.Failed++
			case testSkipped:
				r.Summary.Skipped++
			case testExecutionUnavailable:
				r.Summary.ExecutionUnavailable++
			case testExecutionFailed:
				r.Summary.ExecutionFailed++
			case testNotRun:
				r.Summary.NotRun++
			}
		}
	}
}

func (r testRunReport) exitStatus(list bool) int {
	switch {
	case r.Summary.CompilationFailed > 0:
		return testExitCompilationFailure
	case r.Summary.ExecutionFailed > 0:
		return testExitExecutionFailure
	case r.Summary.Failed > 0:
		return testExitTestFailure
	case !list && r.Summary.ExecutionUnavailable > 0:
		return testExitExecutionUnavailable
	}
	return testExitSuccess
}

// writeHuman prints one line per test in deterministic order (§29.3) and a
// summary that keeps every category visible (§30.2, §30.4).
func (r testRunReport) writeHuman(out io.Writer, list bool) {
	for _, module := range r.Modules {
		if module.Plan != nil {
			fmt.Fprintf(out, "Target %s Variant %s profile %s (%s)\n", module.Plan.Target, module.Plan.Variant, module.Plan.Profile, module.Plan.Platform)
		}
		name := module.Module
		if name == "" {
			name = module.Directory
		}
		if !module.Compiled {
			fmt.Fprintf(out, "COMPILE FAIL  %s (%s): %d diagnostics\n", name, module.Directory, module.Diagnostics)
			continue
		}
		for _, test := range module.Tests {
			label := map[testStatus]string{
				testPassed: "PASS", testFailed: "FAIL", testSkipped: "SKIP",
				testExecutionUnavailable: "UNAVAILABLE", testExecutionFailed: "EXEC FAIL",
				testNotRun: "NOT RUN", testListed: "TEST",
			}[test.Status]
			fmt.Fprintf(out, "%-12s  %s %q  %s:%d:%d\n", label, test.Module, test.Name, test.File, test.Line, test.Column)
			writeTestDetails(out, test)
			writeSubtests(out, test.Subtests, 1)
		}
	}
	switch {
	case r.Summary.Selected == 0 && r.Filter != "" && r.FilteredOut > 0:
		fmt.Fprintf(out, "no tests match --run %q (%d discovered)\n", r.Filter, r.FilteredOut)
	case r.Summary.Selected == 0 && r.Summary.CompilationFailed == 0:
		fmt.Fprintln(out, "no tests found")
	}
	if list {
		fmt.Fprintf(out, "%d tests in %d modules", r.Summary.Selected, len(r.Modules))
		if r.Summary.CompilationFailed > 0 {
			fmt.Fprintf(out, "; %d modules failed to compile", r.Summary.CompilationFailed)
		}
		fmt.Fprintln(out)
		return
	}
	fmt.Fprintf(out, "%d selected: %d passed, %d failed, %d skipped, %d not run, %d execution unavailable, %d execution failed; %d modules failed to compile\n",
		r.Summary.Selected, r.Summary.Passed, r.Summary.Failed, r.Summary.Skipped, r.Summary.NotRun, r.Summary.ExecutionUnavailable, r.Summary.ExecutionFailed, r.Summary.CompilationFailed)
	if r.Summary.Selected > 0 && r.Summary.Selected == r.Summary.Skipped {
		fmt.Fprintln(out, "note: every selected test was skipped; no test passed")
	}
}

// applyInvocation records a completed invocation's outcome, message, logs and
// failure records (testing.md §§ 31.1–31.4).
func applyInvocation(test *testResult, invocation testexec.Invocation) {
	test.Status = map[testexec.Outcome]testStatus{testexec.Passed: testPassed, testexec.Failed: testFailed, testexec.Skipped: testSkipped}[invocation.Outcome]
	test.Message, test.Logs = invocation.Message, invocation.Logs
	for _, failure := range invocation.Failures {
		test.Failures = append(test.Failures, testFailure{Kind: failure.Kind, File: failure.Source.File, Line: failure.Source.Line, Column: failure.Source.Column, Message: failure.Message, UnexpectedError: failure.UnexpectedError, NotEqual: failure.NotEqual, Type: failure.Type, Expected: failure.Expected, Actual: failure.Actual})
	}
}

// subtestResults builds the tree of completed child invocations of one
// identity from the provider report, which lists invocations in start order.
// Rules: rules/tooling/testing.md — §§ 6.4, 22.4, 31.2.
func subtestResults(invocations []testexec.Invocation, parent sema.TestIdentity) []testResult {
	var children []testResult
	for _, invocation := range invocations {
		path := invocation.Identity.Path
		if invocation.Identity.Module != parent.Module || len(path) != len(parent.Path)+1 || !slices.Equal(path[:len(parent.Path)], parent.Path) {
			continue
		}
		child := testResult{
			Module: invocation.Identity.Module, Name: path[len(path)-1], Identity: slices.Clone(path),
			File: invocation.Source.File, Line: invocation.Source.Line, Column: invocation.Source.Column,
		}
		applyInvocation(&child, invocation)
		child.Subtests = subtestResults(invocations, invocation.Identity)
		children = append(children, child)
	}
	return children
}

// writeSubtests prints the subtest tree below a test, indented by depth.
// Rules: rules/tooling/testing.md — §§ 6.4, 31.1–31.3.
func writeSubtests(out io.Writer, tests []testResult, depth int) {
	indent := strings.Repeat("  ", depth)
	for _, test := range tests {
		label := map[testStatus]string{testPassed: "PASS", testFailed: "FAIL", testSkipped: "SKIP"}[test.Status]
		fmt.Fprintf(out, "%s%-12s  %s %s  %s:%d:%d\n", indent, label, test.Module, quotedPath(test.Identity), test.File, test.Line, test.Column)
		var details bytes.Buffer
		writeTestDetails(&details, test)
		for _, line := range strings.SplitAfter(details.String(), "\n") {
			if line != "" {
				fmt.Fprint(out, indent+line)
			}
		}
		writeSubtests(out, test.Subtests, depth+1)
	}
}

// quotedPath renders a hierarchical identity as quoted path components.
// Rules: rules/tooling/testing.md — § 6.4 "Hierarchical identity".
func quotedPath(path []string) string {
	parts := make([]string, len(path))
	for index, part := range path {
		parts[index] = strconv.Quote(part)
	}
	return strings.Join(parts, " / ")
}

// writeTestDetails prints a test's failure records, its logs when it failed,
// and why it was skipped or not executed (§§30.2, 31.3–31.4).
func writeTestDetails(out io.Writer, test testResult) {
	for _, failure := range test.Failures {
		detail := failure.Message
		if failure.UnexpectedError != "" {
			detail = failure.UnexpectedError
		}
		if failure.NotEqual {
			// testing.md § 19.4: the fallback when values are not rendered.
			detail = "values are not equal (type " + failure.Type + ")"
			if failure.Expected != "" || failure.Actual != "" {
				detail = "expected " + failure.Expected + ", actual " + failure.Actual + " (type " + failure.Type + ")"
			}
			if failure.Message != "" {
				detail += ": " + failure.Message
			}
		}
		if detail == "" {
			detail = "(no message)"
		}
		fmt.Fprintf(out, "    %s:%d:%d: %s: %s\n", failure.File, failure.Line, failure.Column, failure.Kind, detail)
	}
	if test.Status == testFailed {
		for _, log := range test.Logs {
			fmt.Fprintf(out, "    log: %s\n", log)
		}
	}
	if test.Message != "" {
		fmt.Fprintf(out, "    %s\n", test.Message)
	}
}

// executionFailureMessage describes the fault that kept a selected test from
// completing, attributed to it when the provider knows it was running (§37).
func executionFailureMessage(execution testexec.Execution, identity sema.TestIdentity) string {
	for _, fault := range execution.Report.Faults {
		if fault.Active != nil && testIdentityKey(*fault.Active) == testIdentityKey(identity) {
			return fmt.Sprintf("%s while this test ran: %s", fault.Kind, fault.Message)
		}
	}
	for _, fault := range execution.Report.Faults {
		return fmt.Sprintf("%s: %s", fault.Kind, fault.Message)
	}
	if execution.Err != nil {
		return execution.Err.Error()
	}
	return "the test produced no result"
}
