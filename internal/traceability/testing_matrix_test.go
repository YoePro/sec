package traceability

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"sec/internal/governance"
)

// testingMatrixRow maps one required coverage row of testing.md § 43 to the
// regression tests that cover it. Open names the governance/testing.yaml
// remaining item that still owns a part of the row the tests cannot reach yet
// (an unimplemented facility, never a missing test).
type testingMatrixRow struct {
	section string
	row     string
	tests   []string // "<package dir>.<TestFunction>"
	open    []string
}

// testingMatrix is the required regression matrix of rules/tooling/testing.md
// § 43. TestTestingRegressionMatrix keeps it complete against the rulebook
// and every referenced test real.
var testingMatrix = []testingMatrixRow{
	// § 43.1 Parser tests
	{"43.1", "valid top-level test", []string{"internal/parser.TestParseTopLevelTestDeclarations", "internal/parser.TestTestSpellingRemainsContextual"}, nil},
	{"43.1", "invalid test in ordinary .sec file", []string{"internal/sema.TestTestDeclarationIdentityValidation", "internal/sema.TestTestDeclarationRequiresTestPlan"}, nil},
	{"43.1", "invalid nested test", []string{"internal/parser.TestNestedTestDeclarationIsRejected"}, nil},
	{"43.1", "empty name", []string{"internal/parser.TestMalformedTestHeadersRetainDeclarations", "internal/sema.TestTestDeclarationIdentityValidation"}, nil},
	{"43.1", "test parameters rejected", []string{"internal/parser.TestMalformedTestHeadersRetainDeclarations"}, nil},
	{"43.1", "test return type rejected", []string{"internal/parser.TestMalformedTestHeadersRetainDeclarations"}, nil},
	{"43.1", "parser recovery after malformed test declaration", []string{"internal/parser.TestMalformedTestHeadersRetainDeclarations", "internal/sema.TestMalformedTestHeadersNeverEstablishTestFacts"}, nil},
	{"43.1", "formatter round-trip", []string{"internal/formatter.TestFormatTopLevelTestDeclaration", "internal/formatter.TestTestDeclarationNamesRoundTrip"}, nil},

	// § 43.2 Sema tests
	{"43.2", "same-module module-internal access", []string{"internal/sema.TestTestSourceVisibility", "cmd/lsp.TestTestSourceHelperVisibilityLSP"}, nil},
	{"43.2", "source-file-private access remains rejected", []string{"internal/sema.TestTestSourceVisibility", "cmd/compiler.TestSecTestCoreHelperVisibility"}, nil},
	{"43.2", "production cannot depend on test-only helper", []string{"internal/sema.TestProductionCannotDependOnTestOnlyDeclarations", "cmd/compiler.TestSecTestValidatesProductionGraphWithoutTestSource"}, nil},
	{"43.2", "test may depend on production helper", []string{"internal/sema.TestTestSourceMayDependOnProduction"}, nil},
	{"43.2", "test-only import selection", []string{"cmd/compiler.TestSecTestValidatesProductionGraphWithoutTestSource", "cmd/compiler.TestProjectTestsTreeIsTestOnly"}, nil},
	{"43.2", "testing namespace only in test context", []string{"internal/sema.TestTestingOperationDiagnostics", "internal/sema.TestTestingTerminationOperationDiagnostics", "internal/sema.TestTestingRunRejectsInvalidSubtests"}, nil},
	{"43.2", "bare return", []string{"internal/sema.TestDistinctTestNamesAreAccepted", "internal/sema.TestTestingTerminationIsTerminalControlFlow"}, nil},
	{"43.2", "return value rejection", []string{"internal/sema.TestTestDeclarationIdentityValidation"}, nil},
	{"43.2", "unexpected Err to test failure", []string{"internal/sema.TestBodylessTryPropagatesToTheTestBoundary", "internal/ir/semantic.TestTestBoundaryTryFailsTheInvocation", "internal/ir/semantic.TestTestBoundaryFailureSet", "internal/ir/semantic.TestTestBoundaryEndsOwnedError", "cmd/compiler.TestSecTestReportsUnionErrorIdentity", "internal/testexec.TestEventCollectorAttachesErrorPayloads"}, nil},
	{"43.2", "expected Err handling", []string{"internal/sema.TestStatementTryHandlersAndTestBoundaryResidual", "internal/sema.TestTestBoundaryDoesNotExtendBeyondTheTestBody"}, nil},
	{"43.2", "Pass", []string{"internal/sema.TestTestingTerminationOperations", "internal/sema.TestTestingExpressionArmValueTypes", "internal/ir/semantic.TestTestEntryFailureStateAndTerminations", "internal/ir/semantic.TestTestingOperationsInExpressionArms", "cmd/compiler.TestSecTestExpressionArms"}, nil},
	{"43.2", "Fail", []string{"internal/sema.TestTestingTerminationOperations", "internal/sema.TestTestingExpressionArmValueTypes", "internal/ir/semantic.TestTestEntryFailureStateAndTerminations", "internal/ir/semantic.TestTestingOperationsInExpressionArms", "cmd/compiler.TestSecTestExpressionArms"}, nil},
	{"43.2", "Skip", []string{"internal/sema.TestTestingTerminationOperations", "internal/sema.TestTestingExpressionArmValueTypes", "internal/ir/semantic.TestTestEntryFailureStateAndTerminations", "internal/ir/semantic.TestTestingOperationsInExpressionArms", "cmd/compiler.TestSecTestExpressionArms"}, nil},
	{"43.2", "Expect", []string{"internal/sema.TestTestingOperationsResolveInTestContext", "internal/ir/semantic.TestTestEntryFailureStateAndTerminations"}, nil},
	{"43.2", "Require", []string{"internal/sema.TestTestingOperationsResolveInTestContext", "internal/ir/semantic.TestTestEntryFailureStateAndTerminations"}, nil},
	{"43.2", "ExpectEqual", []string{"internal/sema.TestTestingEqualityOperations", "internal/sema.TestTestingEqualityOperationDiagnostics", "internal/ir/semantic.TestTestEntryEqualityExpectations", "cmd/compiler.TestSecTestRunsEqualityExpectations", "internal/testexec.TestEventCollectorAttachesEqualityValues", "internal/testexec.TestValueFormatRender"}, nil},
	{"43.2", "RequireEqual", []string{"internal/sema.TestTestingEqualityOperations", "internal/sema.TestTestingEqualityOperationDiagnostics", "internal/ir/semantic.TestTestEntryEqualityExpectations", "cmd/compiler.TestSecTestRunsEqualityExpectations", "internal/testexec.TestEventCollectorAttachesEqualityValues", "internal/testexec.TestValueFormatRender"}, nil},
	{"43.2", "failure monotonicity", []string{"internal/ir/semantic.TestTestEntryFailureStateAndTerminations", "internal/testexec.TestProviderRejectsInvalidReports", "internal/testexec.TestEventCollectorReportsDuplicateSiblings"}, nil},
	{"43.2", "cleanup on every controlled terminal path", []string{"internal/sema.TestTestingTerminationIsTerminalControlFlow", "internal/ir/semantic.TestTestEntryTerminationRunsCleanup", "internal/ir/semantic.TestTestBoundaryEndsOwnedError", "internal/ir/semantic.TestTestEntryTerminationLeavesBlockExpressions", "cmd/compiler.TestSecTestTerminatesFromBlockExpressions", "internal/ir/semantic.TestDeferredTestRecordsDecideTheOutcomeAfterCleanup", "cmd/compiler.TestSecTestRecordsDeferredExpectations"}, nil},
	{"43.2", "Pass, Fail, Skip, Require and RequireEqual (every overload) directly inside a test defer are rejected", []string{"internal/sema.TestTerminalTestingOperationsInDeferAreRejected"}, nil},
	{"43.2", "Require(true) and RequireEqual with equal operands inside a defer are rejected", []string{"internal/sema.TestTerminalTestingOperationsInDeferAreRejected"}, nil},
	{"43.2", "a terminal operation nested in a conditional, loop or block expression inside a defer is rejected", []string{"internal/sema.TestTerminalTestingOperationsInDeferAreRejected"}, nil},
	{"43.2", "a terminal operation in a runtime-unreachable active branch of a defer is rejected", []string{"internal/sema.TestTerminalTestingOperationsInDeferAreRejected"}, nil},
	{"43.2", "the defer rejection is reported with native execution unavailable", []string{"internal/sema.TestTerminalTestingOperationsInDeferAreRejected"}, nil},
	{"43.2", "Expect, ExpectEqual and Log inside a test defer are accepted", []string{"internal/sema.TestTestingOperationsResolveInTestContext", "internal/ir/semantic.TestDeferredTestRecordsDecideTheOutcomeAfterCleanup", "cmd/compiler.TestSecTestRecordsDeferredExpectations"}, nil},
	{"43.2", "equality validation still applies to cleanup expectations", []string{"internal/sema.TestTestingEqualityOperationDiagnostics", "internal/ir/semantic.TestDeferredTestRecordsDecideTheOutcomeAfterCleanup", "cmd/compiler.TestSecTestRecordsDeferredExpectations"}, nil},
	{"43.2", "a function or lambda called from a defer keeps its own return semantics", []string{"internal/sema.TestTestingDeferBoundaryKeepsLegalForms"}, nil},
	{"43.2", "terminal operations outside a defer keep their termination, cleanup and outcome semantics", []string{"internal/sema.TestTestingTerminationIsTerminalControlFlow", "internal/ir/semantic.TestTestEntryTerminationRunsCleanup"}, nil},
	{"43.2", "a failed cleanup expectation after normal completion, Pass or Skip gives Failed", []string{"internal/ir/semantic.TestTestEntryFailureStateAndTerminations", "internal/ir/semantic.TestDeferredTestRecordsDecideTheOutcomeAfterCleanup", "cmd/compiler.TestSecTestRecordsDeferredExpectations"}, nil},
	{"43.2", "a failed cleanup expectation is followed by its log and the remaining cleanup, each once in order", []string{"internal/ir/semantic.TestTestEntryFailureStateAndTerminations", "internal/ir/semantic.TestDeferredTestRecordsDecideTheOutcomeAfterCleanup", "cmd/compiler.TestSecTestRecordsDeferredExpectations"}, nil},
	{"43.2", "later successful cleanup expectations and logs keep an earlier failure", []string{"internal/ir/semantic.TestTestEntryFailureStateAndTerminations", "internal/ir/semantic.TestDeferredTestRecordsDecideTheOutcomeAfterCleanup", "cmd/compiler.TestSecTestRecordsDeferredExpectations"}, nil},
	{"43.2", "side-effecting equality operands in a cleanup expectation are evaluated exactly once", []string{"internal/sema.TestTestingEqualityOperations", "internal/ir/semantic.TestDeferredTestRecordsDecideTheOutcomeAfterCleanup", "cmd/compiler.TestSecTestRecordsDeferredExpectations"}, nil},

	// § 43.3 Subtest tests
	{"43.3", "synchronous Run", []string{"internal/sema.TestTestingRunCreatesNestedInvocations", "internal/testexec.TestStaticHarnessReportsSubtests"}, nil},
	{"43.3", "hierarchical identity", []string{"internal/testexec.TestEventCollectorNestsSubtestInvocations", "cmd/compiler.TestSecTestRunsSubtests"}, nil},
	{"43.3", "Passed child", []string{"internal/testexec.TestStaticHarnessReportsSubtests"}, nil},
	{"43.3", "Failed child marks parent failed", []string{"internal/testexec.TestStaticHarnessReportsSubtests", "cmd/compiler.TestSecTestRunsSubtests"}, nil},
	{"43.3", "Skipped child does not skip parent", []string{"internal/testexec.TestStaticHarnessReportsSubtests", "cmd/compiler.TestSecTestRunsSubtests"}, nil},
	{"43.3", "nested child", []string{"internal/ir/semantic.TestSubtestsLowerAsNestedInvocations", "internal/testexec.TestStaticHarnessReportsSubtests"}, nil},
	{"43.3", "duplicate runtime sibling name", []string{"internal/testexec.TestEventCollectorReportsDuplicateSiblings", "cmd/compiler.TestSecTestRunsSubtests"}, nil},
	{"43.3", "empty runtime name", []string{"cmd/compiler.TestSecTestTransportsRuntimeTexts"}, nil},
	{"43.3", "cleanup before Run returns", []string{"internal/ir/semantic.TestSubtestMoveCapturesTransferOwnership"}, nil},
	{"43.3", "Pass/Fail/Skip apply to current child", []string{"internal/sema.TestTestingRunCreatesNestedInvocations", "internal/testexec.TestStaticHarnessReportsSubtests"}, nil},
	{"43.3", "each terminal operation in a subtest's own defer is rejected", []string{"internal/sema.TestTerminalTestingOperationsInDeferAreRejected"}, nil},
	{"43.3", "a legal termination in a separately established child invocation is not rejected as an enclosing-defer termination", []string{"internal/sema.TestTestingDeferBoundaryKeepsLegalForms"}, nil},
	{"43.3", "a child failing only through its own deferred expectation fails and propagates failure to the parent", []string{"internal/testexec.TestStaticHarnessReportsSubtests", "internal/ir/semantic.TestDeferredTestRecordsDecideTheOutcomeAfterCleanup", "cmd/compiler.TestSecTestRecordsDeferredExpectations"}, nil},

	// § 43.4 Discovery tests
	{"43.4", "*_test.sec excluded from production", []string{"internal/sema.TestTestDeclarationRequiresTestPlan", "cmd/compiler.TestSecTestDependencyScope"}, nil},
	{"43.4", "*_test.sec included in test mode", []string{"cmd/compiler.TestSecTestDiscoversCompilesAndReportsUnavailableExecution"}, nil},
	{"43.4", "project-root sec test discovers project tests", []string{"cmd/compiler.TestSecTestProjectDefaultScope"}, nil},
	{"43.4", "dependency tests are not automatically executed", []string{"cmd/compiler.TestSecTestDependencyScope"}, nil},
	{"43.4", "integration tests below tests/", []string{"cmd/compiler.TestProjectTestsTreeIsTestOnly", "internal/sema.TestCompilerOwnedTestCategories", "cmd/lsp.TestLSPIntegrationTestDiscovery", "cmd/compiler.TestSecTestRunsThePlanInOneHarness"}, nil},
	{"43.4", "stable test identity", []string{"internal/sema.TestResolvedTestMetadataRetainsStructuredIdentity", "internal/ir/semantic.TestTestEntrySelectionKeepsTestIds"}, nil},
	{"43.4", "deterministic filtering", []string{"internal/sema.TestCompilerOwnedTestSelection", "cmd/lsp.TestLSPTestSelectionMatchesCLI"}, nil},
	{"43.4", "single-test selection before final linking where supported", []string{"cmd/compiler.TestSecTestArtifactHoldsOnlySelectedCode"}, nil},

	// § 43.5 CLI tests
	{"43.5", "all pass", []string{"cmd/compiler.TestSecTestOutcomeCombinations", "cmd/compiler.TestSecTestRuneEditConformance"}, nil},
	{"43.5", "one fail", []string{"cmd/compiler.TestSecTestOutcomeCombinations", "cmd/compiler.TestSecTestRunsTheStaticHarness"}, nil},
	{"43.5", "all skipped", []string{"cmd/compiler.TestSecTestOutcomeCombinations"}, nil},
	{"43.5", "mixed pass/skip", []string{"cmd/compiler.TestSecTestOutcomeCombinations"}, nil},
	{"43.5", "compilation failure", []string{"cmd/compiler.TestSecTestReportsCompilationFailureSeparately"}, nil},
	{"43.5", "execution unavailable", []string{"cmd/compiler.TestSecTestDiscoversCompilesAndReportsUnavailableExecution"}, nil},
	{"43.5", "fail-fast scheduling", []string{"cmd/compiler.TestSecTestRunsTheStaticHarness", "cmd/compiler.TestSecTestRunsSubtests"}, nil},
	{"43.5", "zero selected tests", []string{"cmd/compiler.TestSecTestOutcomeCombinations", "cmd/compiler.TestSecTestSelectionErrors"}, nil},
	{"43.5", "structured result preservation", []string{"cmd/compiler.TestSecTestOutcomeCombinations", "cmd/compiler.TestSecTestRunsSubtests"}, nil},
	{"43.5", "exit status", []string{"cmd/compiler.TestSecTestOutcomeCombinations", "cmd/compiler.TestSecTestRunsTheStaticHarness"}, nil},

	// § 43.6 LSP tests. The server offers no test CodeLens; runnable test
	// metadata comes from the test-discovery request.
	{"43.6", "test discovery from compiler workspace", []string{"cmd/lsp.TestLSPTestDiscoveryMetadata"}, nil},
	{"43.6", "test CodeLens metadata where supported", []string{"cmd/lsp.TestLSPTestDiscoveryMetadata", "cmd/lsp.TestLSPTestDiscoveryTargetContext"}, nil},
	{"43.6", "Run Test selection", []string{"cmd/lsp.TestLSPTestDiscoveryMetadata", "cmd/lsp.TestLSPTestSelectionMatchesCLI", "cmd/lsp.TestLSPTestRunActionNeedsCanonicalPlan", "cmd/lsp.TestEditorRunNamedContext", "cmd/lsp.TestEditorRunUnavailableProjectSnapshot"}, nil},
	{"43.6", "Debug Test selection", []string{"cmd/lsp.TestLSPTestDiscoveryMetadata"}, []string{"TEST-000055"}},
	{"43.6", "same-module test diagnostics", []string{"cmd/lsp.TestTestPlanBoundaryLSP", "cmd/lsp.TestTestSourceHelperVisibilityLSP"}, nil},
	{"43.6", "integration-test diagnostics", []string{"cmd/lsp.TestLSPProjectTestsTreeImports", "cmd/lsp.TestLSPIntegrationTestDiscovery"}, nil},
	{"43.6", "test-only imports", []string{"cmd/lsp.TestLSPProjectTestsTreeImports"}, nil},
	{"43.6", "stable source ranges", []string{"cmd/lsp.TestLSPTestDiscoveryMetadata"}, nil},
	{"43.6", "no editor-side duplicate parsing requirement", []string{"cmd/lsp.TestLSPTestSelectionMatchesCLI"}, nil},

	// § 43.7 Embedded/provider tests: the hosted provider is the provider
	// that exists; the provider contract tests use injected providers.
	{"43.7", "test artifact deployment", []string{"internal/testexec.TestNativeProvider", "cmd/compiler.TestSecTestRunsTheStaticHarness"}, nil},
	{"43.7", "compact TestId mapping", []string{"internal/ir/semantic.TestTestEntrySelectionKeepsTestIds", "internal/testexec.TestStaticHarnessReportsHostedEvents", "cmd/compiler.TestSecTestRunsThePlanInOneHarness"}, nil},
	{"43.7", "pass/fail/skip transport", []string{"internal/testexec.TestStaticHarnessReportsHostedEvents", "internal/testexec.TestNativeProvider"}, nil},
	{"43.7", "assertion source attribution", []string{"cmd/compiler.TestSecTestRunsTheStaticHarness", "internal/testexec.TestEventCollectorNestsSubtestInvocations"}, nil},
	{"43.7", "target fault attribution", []string{"internal/testexec.TestProviderFaultsPreserveAttribution", "internal/testexec.TestNativeProvider"}, nil},
	{"43.7", "target reset reporting", []string{"internal/testexec.TestProviderFaultsPreserveAttribution"}, nil},
	{"43.7", "timeout reporting", []string{"internal/testexec.TestProviderUnavailableAndCancellation", "internal/testexec.TestNativeProvider"}, nil},
	{"43.7", "provider restart behavior", []string{"internal/testexec.TestProviderFaultsPreserveAttribution"}, nil},
	{"43.7", "selected-test artifact", []string{"cmd/compiler.TestSecTestArtifactHoldsOnlySelectedCode"}, nil},
	{"43.7", "no hidden heap requirement for minimal harness", []string{"internal/testexec.TestStaticHarnessReportsHostedEvents", "internal/testexec.TestStaticHarnessReportsSubtests"}, nil},
}

// TestTestingRegressionMatrix keeps the required regression matrix of
// testing.md § 43 honest: every row of the rulebook is mapped exactly once and
// in order, every mapped test function exists in its package, and every open
// part names a remaining item of governance/testing.yaml.
// Rules: rules/tooling/testing.md — § 43 "Required implementation tests".
func TestTestingRegressionMatrix(t *testing.T) {
	root := filepath.Join("..", "..")
	required := requiredTestingRows(t, filepath.Join(root, "rules", "tooling", "testing.md"))
	if len(required) != len(testingMatrix) {
		t.Fatalf("§ 43 has %d rows, the matrix %d", len(required), len(testingMatrix))
	}
	for index, row := range testingMatrix {
		if want := required[index]; row.section != want[0] || row.row != want[1] {
			t.Fatalf("matrix row %d = § %s %q, rulebook has § %s %q", index, row.section, row.row, want[0], want[1])
		}
	}

	functions := map[string]map[string]bool{}
	remaining := remainingTestingItems(t, filepath.Join(root, "governance", "testing.yaml"))
	for _, row := range testingMatrix {
		if len(row.tests) == 0 {
			t.Errorf("§ %s %q has no regression test", row.section, row.row)
		}
		for _, reference := range row.tests {
			dot := strings.LastIndex(reference, ".")
			dir, name := reference[:dot], reference[dot+1:]
			if functions[dir] == nil {
				functions[dir] = testFunctions(t, filepath.Join(root, filepath.FromSlash(dir)))
			}
			if !functions[dir][name] {
				t.Errorf("§ %s %q: %s does not exist", row.section, row.row, reference)
			}
		}
		for _, id := range row.open {
			if !remaining[id] {
				t.Errorf("§ %s %q: open item %s is not a remaining item of governance/testing.yaml", row.section, row.row, id)
			}
		}
	}
}

// requiredTestingRows reads the text blocks of the § 43 subsections.
func requiredTestingRows(t *testing.T, path string) [][2]string {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	heading := regexp.MustCompile(`^### (43\.[0-9]+) `)
	var rows [][2]string
	section, inBlock := "", false
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case strings.HasPrefix(line, "## ") && section != "":
			return rows
		case heading.MatchString(line):
			section = heading.FindStringSubmatch(line)[1]
		case section != "" && strings.HasPrefix(line, "```"):
			inBlock = !inBlock
		case inBlock && strings.TrimSpace(line) != "":
			rows = append(rows, [2]string{section, strings.TrimSpace(line)})
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if len(rows) == 0 {
		t.Fatal("no § 43 rows found")
	}
	return rows
}

// testFunctions lists the top-level Test functions of a package's test files.
func testFunctions(t *testing.T, dir string) map[string]bool {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
	if err != nil || len(matches) == 0 {
		t.Fatalf("no test files in %s: %v", dir, err)
	}
	declaration := regexp.MustCompile(`(?m)^func (Test[A-Za-z0-9_]*)\(`)
	found := map[string]bool{}
	for _, match := range matches {
		data, err := os.ReadFile(match)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range declaration.FindAllSubmatch(data, -1) {
			found[string(name[1])] = true
		}
	}
	return found
}

// remainingTestingItems consumes canonical v2 point identities, rather than
// guessing legacy IDs from quoted scalar lines or task-description prefixes.
// Rules: rules/tooling/testing.md §43; governance/governance-schema-v2.md §§2,4,9.
func remainingTestingItems(t *testing.T, path string) map[string]bool {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	items, err := remainingTestingPointIDs(path, data)
	if err != nil {
		t.Fatal(err)
	}
	return items
}

// remainingTestingPointIDs reuses the shared closed local fragment model. Only
// actual remaining-list membership counts; prose and historical aliases cannot
// make a completed/partial obligation appear open. Invalid input fails closed.
// Rules: rules/tooling/testing.md §43; governance/governance-schema-v2.md §§2,4,9.
func remainingTestingPointIDs(path string, data []byte) (map[string]bool, error) {
	fragment, err := governance.ParseV2Fragment(path, data, nil)
	if err != nil {
		return nil, err
	}
	items := map[string]bool{}
	for _, integration := range fragment.Snapshot().Integrations {
		for _, point := range integration.Remaining {
			items[point.ID.String()] = true
		}
	}
	return items, nil
}
