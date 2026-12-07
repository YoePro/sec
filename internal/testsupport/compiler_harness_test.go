package testsupport

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"testing/fstest"
	"time"
)

func TestCompilerHarnessIndependentOracleAndSelection(t *testing.T) {
	suite := compilerSuiteForTest()
	second := suite.Cases[0]
	second.ID = "second"
	suite.Cases = append(suite.Cases, second)
	fixtures := fstest.MapFS{"input.txt": {Data: []byte("concrete fixture")}}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	calls := 0
	actual := []CompilerFact{{Kind: "value", Value: "expected"}}
	artifact := []byte("actual producer artifact")
	observer := func(_ context.Context, input CompilerInvocation) (CompilerObservation, error) {
		calls++
		if input.CaseID != "second" || string(input.Source) != "concrete fixture" {
			t.Fatal(input)
		}
		input.Source[0] = 'X'
		input.Cell.Dimensions["analysis-depth"] = "mutated"
		return CompilerObservation{Completed: true, Facts: actual, Artifacts: map[string][]byte{"trace.txt": artifact}}, nil
	}
	results, err := RunCompilerSuite(ctx, fixtures, suite, []string{"second"}, observer)
	if err != nil || calls != 1 || RequireCompilerSuitePass(suite, []string{"second"}, results) != nil {
		t.Fatal(results, err)
	}
	actual[0].Value = "changed"
	artifact[0] = 'X'
	if string(results[0].Source) != "concrete fixture" || results[0].Actual[0].Value != "expected" || string(results[0].Artifacts["trace.txt"]) != "actual producer artifact" || len(results[0].Cell.Dimensions) != 0 {
		t.Fatal("observer aliases evidence", results)
	}
	if _, err := RunCompilerSuite(ctx, fixtures, suite, []string{"typo"}, observer); err == nil || calls != 1 {
		t.Fatal("unknown selector ran a weakened suite", err, calls)
	}
	if RequireCompilerSuitePass(suite, nil, results) == nil {
		t.Fatal("missing required case accepted")
	}
	forged := append([]CompilerCaseResult{}, results...)
	forged[0].Actual = nil
	if RequireCompilerSuitePass(suite, []string{"second"}, forged) == nil {
		t.Fatal("forged pass erased required observation")
	}
	// Deliberately wrong independent oracle must fail even with a completed observer.
	wrong := compilerSuiteForTest()
	wrong.Cases[0].Expect.Required[0].Value = "another"
	bad, err := RunCompilerSuite(ctx, fixtures, wrong, nil, func(context.Context, CompilerInvocation) (CompilerObservation, error) {
		return CompilerObservation{Completed: true, Facts: []CompilerFact{{Kind: "value", Value: "expected"}}}, nil
	})
	if err != nil || bad[0].State != "failed" || RequireCompilerSuitePass(wrong, nil, bad) == nil {
		t.Fatal(bad, err)
	}
	dir, err := WriteCompilerFailureArtifacts(t.TempDir(), bad[0])
	if err != nil {
		t.Fatal(err)
	}
	input, err := os.ReadFile(filepath.Join(dir, "input.fixture"))
	if err != nil || string(input) != "concrete fixture" {
		t.Fatal(string(input), err)
	}
	if _, err := os.Stat(filepath.Join(dir, "result.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteCompilerFailureArtifacts(filepath.Dir(dir), bad[0]); err == nil {
		t.Fatal("earlier failure overwritten")
	}
}

func TestCompilerHarnessRejectsOperationalAndEvidenceFailures(t *testing.T) {
	for name, observe := range map[string]func(context.Context, CompilerInvocation) (CompilerObservation, error){
		"incomplete": func(context.Context, CompilerInvocation) (CompilerObservation, error) {
			return CompilerObservation{}, nil
		},
		"error": func(context.Context, CompilerInvocation) (CompilerObservation, error) {
			return CompilerObservation{}, errors.New("producer failure")
		},
		"panic": func(context.Context, CompilerInvocation) (CompilerObservation, error) { panic("observer fault") },
		"unknown-fact": func(context.Context, CompilerInvocation) (CompilerObservation, error) {
			return CompilerObservation{Completed: true, Facts: []CompilerFact{{Kind: "diagnostic", Value: "S99999"}}}, nil
		},
		"bad-artifact": func(context.Context, CompilerInvocation) (CompilerObservation, error) {
			return CompilerObservation{Completed: true, Artifacts: map[string][]byte{"../outside": {1}}}, nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			suite := compilerSuiteForTest()
			got, err := RunCompilerSuite(ctx, fstest.MapFS{"input.txt": {Data: []byte("input")}}, suite, nil, observe)
			if err != nil || len(got) != 1 || got[0].State != "infrastructure-failure" || RequireCompilerSuitePass(suite, nil, got) == nil {
				t.Fatal(got, err)
			}
		})
	}
	suite := compilerSuiteForTest()
	suite.Cases[0].Expect.Required = nil
	suite.Cases[0].Artifacts = []string{"required.txt"}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	empty := func(context.Context, CompilerInvocation) (CompilerObservation, error) {
		return CompilerObservation{Completed: true}, nil
	}
	got, err := RunCompilerSuite(ctx, fstest.MapFS{"input.txt": {Data: []byte("input")}}, suite, nil, empty)
	if err != nil || got[0].State != "failed" {
		t.Fatal("missing artifact accepted", got, err)
	}
	got, err = RunCompilerSuite(ctx, fstest.MapFS{}, suite, nil, empty)
	if err != nil || got[0].State != "infrastructure-failure" {
		t.Fatal("missing fixture accepted", got, err)
	}
	cancelled, stop := context.WithCancel(ctx)
	stop()
	got, err = RunCompilerSuite(cancelled, fstest.MapFS{}, suite, nil, empty)
	if err != nil || got[0].State != "timed-out" {
		t.Fatal(got, err)
	}
	if _, err := RunCompilerSuite(context.Background(), fstest.MapFS{}, suite, nil, empty); err == nil {
		t.Fatal("unbounded harness execution")
	}
	suite.Cases[0].Matrix.Requirements[0].Capabilities = []string{"unknown"}
	got, err = RunCompilerSuite(ctx, fstest.MapFS{}, suite, nil, empty)
	if err != nil || got[0].State != "blocked" || got[0].Completed {
		t.Fatal("blocked execution counted", got, err)
	}
	got[0].State = "passed"
	got[0].Completed = true
	if RequireCompilerSuitePass(suite, nil, got) == nil {
		t.Fatal("blocked evidence forged into pass")
	}
}

func TestCompilerHarnessExactRequireForbid(t *testing.T) {
	a, b := CompilerFact{Kind: "value", Value: "a"}, CompilerFact{Kind: "value", Value: "b"}
	for _, tc := range []struct {
		name   string
		expect CompilerExpectation
		actual []CompilerFact
		pass   bool
	}{
		{"exact", CompilerExpectation{Mode: FactsExactly, Required: []CompilerFact{a}}, []CompilerFact{a}, true},
		{"extra", CompilerExpectation{Mode: FactsExactly, Required: []CompilerFact{a}}, []CompilerFact{a, b}, false},
		{"required", CompilerExpectation{Mode: FactsContain, Required: []CompilerFact{a}}, []CompilerFact{b, a}, true},
		{"forbidden-only", CompilerExpectation{Mode: FactsContain, Forbidden: []CompilerFact{b}}, []CompilerFact{a}, true},
		{"forbidden", CompilerExpectation{Mode: FactsContain, Forbidden: []CompilerFact{b}}, []CompilerFact{b}, false},
		{"multiplicity", CompilerExpectation{Mode: FactsExactly, Required: []CompilerFact{a, a}}, []CompilerFact{a}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			suite := compilerSuiteForTest()
			suite.Cases[0].Expect = tc.expect
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			results, err := RunCompilerSuite(ctx, fstest.MapFS{"input.txt": {Data: []byte("input")}}, suite, nil, func(context.Context, CompilerInvocation) (CompilerObservation, error) {
				return CompilerObservation{Completed: true, Facts: tc.actual}, nil
			})
			if err != nil || (RequireCompilerSuitePass(suite, nil, results) == nil) != tc.pass {
				t.Fatal(results, err)
			}
		})
	}
}

func TestCompilerFailureArtifactsRollback(t *testing.T) {
	root := t.TempDir()
	result := CompilerCaseResult{CaseID: "case", Cell: MatrixCell{ID: "cell"}, State: "failed", Artifacts: map[string][]byte{"../outside": {1}}}
	if _, err := WriteCompilerFailureArtifacts(root, result); err == nil {
		t.Fatal("invalid artifact published")
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatal("partial artifact retained", entries, err)
	}
	// Repeated expansion does not turn a previous observation into mutable config.
	s := compilerSuiteForTest()
	before, _ := ExpandCompilerMatrix("case", s.Cases[0].Matrix)
	after, _ := ExpandCompilerMatrix("case", s.Cases[0].Matrix)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("nondeterministic cell identity")
	}
}

func TestCompilerHarnessCancellationCannotPassAfterObservation(t *testing.T) {
	suite := compilerSuiteForTest()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	results, err := RunCompilerSuite(ctx, fstest.MapFS{"input.txt": {Data: []byte("input")}}, suite, nil, func(context.Context, CompilerInvocation) (CompilerObservation, error) {
		cancel()
		return CompilerObservation{Completed: true, Facts: []CompilerFact{{Kind: "value", Value: "expected"}}}, nil
	})
	if err != nil || len(results) != 1 || results[0].State != "timed-out" || RequireCompilerSuitePass(suite, nil, results) == nil {
		t.Fatal("expired observation certified", results, err)
	}
}
