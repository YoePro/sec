package testsupport

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"reflect"
	"testing"
	"testing/fstest"
	"time"
)

// TestCompilerHarnessSourceMarkerSelfTests uses independently written scalar
// coordinates across Unicode and all newline forms. Invalid sidecar anchors must
// fail before the observer can return a misleading successful empty result.
// Rules: rules/compiler/compiler_testing.md §§13,53–54.
func TestCompilerHarnessSourceMarkerSelfTests(t *testing.T) {
	source, err := os.ReadFile("../../testdata/compiler_testing/locations.txt")
	if err != nil {
		t.Fatal(err)
	}
	original := bytes.Clone(source)
	for _, tc := range []struct {
		marker                           CompilerSourceMarker
		line, column, endLine, endColumn int
	}{{CompilerSourceMarker{"marker", 1}, 2, 6, 2, 12}, {CompilerSourceMarker{"marker", 2}, 3, 1, 3, 7}, {CompilerSourceMarker{"𝄞", 1}, 2, 13, 2, 14}, {CompilerSourceMarker{"𝄞\r\nmarker", 1}, 2, 13, 3, 7}} {
		span, err := ResolveCompilerMarker(source, tc.marker)
		if err != nil || span.Line != tc.line || span.Column != tc.column || span.EndLine != tc.endLine || span.EndColumn != tc.endColumn || string(source[span.ByteStart:span.ByteEnd]) != tc.marker.Text {
			t.Fatal(tc, span, err)
		}
	}
	for _, marker := range []CompilerSourceMarker{{"", 1}, {"marker", 0}, {"absent", 1}, {"marker", 3}, {"\n", 2}} {
		if _, err := ResolveCompilerMarker(source, marker); err == nil {
			t.Fatal("invalid marker resolved", marker)
		}
	}
	if !bytes.Equal(source, original) {
		t.Fatal("marker processing changed compiler input")
	}
	suite := compilerSuiteForTest()
	suite.Cases[0].Expect.Required = nil
	suite.Cases[0].Markers = map[string]CompilerSourceMarker{"at-error": {"marker", 1}}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	calls := 0
	observe := func(_ context.Context, input CompilerInvocation) (CompilerObservation, error) {
		calls++
		if input.Markers["at-error"].Column != 6 || !bytes.Equal(input.Source, original) {
			t.Fatal("wrong observer anchor/source", input)
		}
		return CompilerObservation{Completed: true}, nil
	}
	results, err := RunCompilerSuite(ctx, fstest.MapFS{"input.txt": {Data: source}}, suite, nil, observe)
	if err != nil || RequireCompilerSuitePass(suite, nil, results) != nil || calls != 1 {
		t.Fatal(results, err)
	}
	results[0].Source = []byte("different source")
	if RequireCompilerSuitePass(suite, nil, results) == nil {
		t.Fatal("forged source retained a passing anchor")
	}
	suite.Cases[0].Markers["at-error"] = CompilerSourceMarker{"missing", 1}
	results, err = RunCompilerSuite(ctx, fstest.MapFS{"input.txt": {Data: source}}, suite, nil, observe)
	if err != nil || calls != 1 || results[0].State != "infrastructure-failure" {
		t.Fatal("bad anchor became pass/skip", results, err, calls)
	}
}

// TestCompilerHarnessGoldenSelfTests demonstrates that a completed observer with
// the right artifact name still fails if the actual bytes changed. The golden is
// independently authored input, never computed from the observed compiler output.
// Rules: rules/compiler/compiler_testing.md §§24,53–54,59.
func TestCompilerHarnessGoldenSelfTests(t *testing.T) {
	golden := []byte("independent golden artifact")
	digest := sha256.Sum256(golden)
	suite := compilerSuiteForTest()
	suite.Cases[0].Expect.Required = nil
	suite.Cases[0].ArtifactSHA256 = map[string]string{"module.txt": hex.EncodeToString(digest[:])}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for _, tc := range []struct {
		name   string
		actual map[string][]byte
		pass   bool
	}{{"match", map[string][]byte{"module.txt": golden}, true}, {"replaced", map[string][]byte{"module.txt": []byte("changed artifact")}, false}, {"missing", map[string][]byte{}, false}} {
		t.Run(tc.name, func(t *testing.T) {
			results, err := RunCompilerSuite(ctx, fstest.MapFS{"input.txt": {Data: []byte("concrete input")}}, suite, nil, func(context.Context, CompilerInvocation) (CompilerObservation, error) {
				return CompilerObservation{Completed: true, Artifacts: tc.actual}, nil
			})
			if err != nil || (RequireCompilerSuitePass(suite, nil, results) == nil) != tc.pass {
				t.Fatal(results, err)
			}
			if !tc.pass {
				dir, err := WriteCompilerFailureArtifacts(t.TempDir(), results[0])
				if err != nil {
					t.Fatal(err)
				}
				stored, err := os.ReadFile(dir + "/result.json")
				if err != nil || !bytes.Contains(stored, []byte(`"state": "failed"`)) {
					t.Fatal("wrong failed observation retained", string(stored), err)
				}
				forged := results[0]
				forged.State = "passed"
				if RequireCompilerSuitePass(suite, nil, []CompilerCaseResult{forged}) == nil {
					t.Fatal("forged pass bypassed golden")
				}
			}
		})
	}
	encoded, err := EncodeCompilerSuite(suite)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeCompilerSuite(bytes.NewReader(encoded))
	if err != nil || !reflect.DeepEqual(decoded.Cases[0].ArtifactSHA256, suite.Cases[0].ArtifactSHA256) {
		t.Fatal(decoded, err)
	}
}

// TestCompilerHarnessClassificationSelfTests proves that outcome/control policy
// cannot turn failed, skipped, quarantined or not-executed work into passing
// conformance. Other direct self-tests cover metadata/matrix faults, invocation
// deadlines, observer faults, path bypass and failed artifact publication.
// Rules: rules/compiler/compiler_testing.md §§41–43,50–54.
func TestCompilerHarnessClassificationSelfTests(t *testing.T) {
	for _, outcome := range []CompilerAttemptOutcome{AttemptPassed, AttemptFailed, AttemptSkipped, AttemptTimedOut, AttemptInfrastructureFailure} {
		history := CompilerCaseHistory{CaseID: "self-test", Invocation: "same-inputs", Attempts: []CompilerAttempt{{Number: 1, Invocation: "same-inputs", Outcome: outcome, ResultIdentity: "actual-observation", Evidence: "replay-reference"}}}
		if (RequireCompilerCasePass(history) == nil) != (outcome == AttemptPassed) {
			t.Fatal("wrong outcome classified as pass", outcome)
		}
		history.Quarantine = &CompilerQuarantine{Reason: "tracked issue", Owner: "compiler tests", Tracking: "issue-1"}
		if RequireCompilerCasePass(history) == nil {
			t.Fatal("quarantine became pass")
		}
	}
	if RequireCompilerCasePass(CompilerCaseHistory{CaseID: "never-run", Invocation: "same-inputs"}) == nil {
		t.Fatal("missing execution became pass")
	}
}
