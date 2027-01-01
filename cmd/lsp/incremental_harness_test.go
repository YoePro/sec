package main

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"sec/internal/sema"
	"sec/internal/testsupport"
)

// TestIncrementalCompilerHarnessLSP binds the generic differential hook to the
// real request cache and an independent fresh analyzer. Edit/revert histories
// must converge, and exact final repetition must actually reuse the analyzer.
// This is representative evidence, not closure of the incremental feature map.
// Rules: rules/compiler/compiler_testing.md §87;
// rules/compiler/incremental_compilation.md §§80–82;
// rules/tooling/lsp.md — Snapshots, Responsiveness model.
func TestIncrementalCompilerHarnessLSP(t *testing.T) {
	enableAnalysisCache()
	t.Cleanup(disableAnalysisCache)
	fixtures := fstest.MapFS{
		"final.sec":   {Data: []byte("module main\nfn Value() int { return 7 }\n")},
		"other.sec":   {Data: []byte("module main\nfn Value() int { return 9 }\n")},
		"invalid.sec": {Data: []byte("module main\nfn Value() int { return true }\n")},
	}
	suite := testsupport.CompilerSuite{Schema: testsupport.CompilerSuiteSchema, Cases: []testsupport.CompilerTestCase{{
		ID: "lsp-edit-convergence", Fixture: "final.sec", Contract: "incremental_compilation.md §§80–82; identical final source has no diagnostics", Expect: testsupport.CompilerExpectation{Mode: testsupport.FactsExactly},
		Matrix: testsupport.MatrixSpec{Requirements: []testsupport.MatrixRequirement{{ID: "lsp-history-equivalence", Intent: "execute"}}},
	}}}
	histories := map[string][]testsupport.CompilerHistory{"lsp-edit-convergence": {
		{ID: "value-edit-revert", Fixtures: []string{"other.sec", "final.sec"}},
		{ID: "error-recovery", Fixtures: []string{"invalid.sec"}},
	}}
	root := t.TempDir()
	serial, hits, invalidSeen := 0, 0, false
	factory := func(ctx context.Context, in testsupport.CompilerInvocation, cold bool) (testsupport.CompilerSession, error) {
		serial++
		uri := uriFromPath(filepath.Join(root, fmt.Sprintf("session-%d.sec", serial)))
		var previous *sema.Analyzer
		previousSource := ""
		return testsupport.CompilerSession{
			Close: func() error { forgetCachedAnalysis(uri); return nil },
			Observe: func(ctx context.Context, in testsupport.CompilerInvocation) (testsupport.CompilerObservation, error) {
				text := string(in.Source)
				parsed := parseProgramForLSP(uri, text)
				var result analysisResult
				if cold {
					var err error
					result, err = analyzeLSPDocumentResultContext(ctx, uri, parsed, sourceOverlay{}, lspAnalysisDepthWithOverlay(pathFromURI(uri), sourceOverlay{}))
					if err != nil {
						return testsupport.CompilerObservation{}, err
					}
				} else {
					r, release, err := cachedLSPAnalysisResultContext(ctx, uri, text, parsed, sourceOverlay{})
					if err != nil {
						return testsupport.CompilerObservation{}, err
					}
					result = r
					defer release()
					if text == previousSource && result.analyzer == previous {
						hits++
					}
					if text != previousSource && result.analyzer == previous {
						return testsupport.CompilerObservation{}, fmt.Errorf("changed source reused stale analyzer")
					}
					previous, previousSource = result.analyzer, text
				}
				facts := []testsupport.CompilerFact{}
				for _, diagnostic := range append(append([]sema.Error{}, result.importErrors...), result.semanticErrors...) {
					// Relative semantic fields only: session-specific private source paths
					// and incidental analyzer/cache identities are not canonical output.
					facts = append(facts, testsupport.CompilerFact{Kind: "value", Value: fmt.Sprintf("%s:%d:%d", diagnostic.ID, diagnostic.Line, diagnostic.Column)})
				}
				if text == string(fixtures["invalid.sec"].Data) && len(facts) > 0 {
					invalidSeen = true
				}
				return testsupport.CompilerObservation{Completed: true, Facts: facts}, nil
			},
		}, nil
	}
	observer, err := testsupport.IncrementalCompilerObserver(fixtures, suite, histories, factory)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	results, err := testsupport.RunCompilerSuite(ctx, fixtures, suite, nil, observer)
	if err != nil {
		t.Fatal(err)
	}
	if err := testsupport.RequireCompilerSuitePass(suite, nil, results); err != nil {
		t.Fatalf("%v: %+v", err, results)
	}
	if hits < 2 || !invalidSeen {
		t.Fatalf("cache hits=%d invalid state observed=%v", hits, invalidSeen)
	}
}
