package testsupport

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"
)

func incrementalFixture() (CompilerSuite, fstest.MapFS, map[string][]CompilerHistory) {
	return compilerSuiteForTest(), fstest.MapFS{"input.txt": {Data: []byte("expected")}, "edit.txt": {Data: []byte("edited")}}, map[string][]CompilerHistory{"case-1": {{ID: "edit-back", Fixtures: []string{"edit.txt", "input.txt"}}, {ID: "warm"}}}
}

func incrementalFactory(ctx context.Context, input CompilerInvocation, cold bool) (CompilerSession, error) {
	return CompilerSession{Observe: func(ctx context.Context, in CompilerInvocation) (CompilerObservation, error) {
		return CompilerObservation{Completed: true, Facts: []CompilerFact{{Kind: "value", Value: string(in.Source)}}}, nil
	}, Close: func() error { return nil }}, nil
}

func TestIncrementalCompilerObserverHistoriesAndIsolation(t *testing.T) {
	suite, fixtures, histories := incrementalFixture()
	suite.Cases[0].Matrix.Requirements[0].Dimensions = map[string][]string{"analysis-depth": {"interactive", "deep"}}
	suite.Cases[0].Artifacts = []string{"canonical.txt"}
	var opened, closed, calls atomic.Int32
	dirs := map[string]bool{}
	factory := func(ctx context.Context, in CompilerInvocation, cold bool) (CompilerSession, error) {
		opened.Add(1)
		if in.WorkDirectory == "" || dirs[in.WorkDirectory] {
			t.Fatal("session directory missing/reused")
		}
		dirs[in.WorkDirectory] = true
		if in.Environment["TMPDIR"] != in.WorkDirectory {
			t.Fatal("temporary directory was not isolated")
		}
		session, _ := incrementalFactory(ctx, in, cold)
		observe := session.Observe
		depth := in.Cell.Dimensions["analysis-depth"]
		in.Source[0] = '!' // Factory inputs must not alias later observations.
		session.Observe = func(ctx context.Context, in CompilerInvocation) (CompilerObservation, error) {
			calls.Add(1)
			if string(in.Source) != "expected" && string(in.Source) != "edited" {
				return CompilerObservation{}, errors.New("fixture snapshot was mutated")
			}
			if in.Cell.Dimensions["analysis-depth"] != depth {
				return CompilerObservation{}, errors.New("matrix cell leaked")
			}
			out, err := observe(ctx, in)
			out.Artifacts = map[string][]byte{"canonical.txt": []byte("stable"), "incidental.txt": []byte(strconv.Itoa(int(calls.Load())))}
			return out, err
		}
		session.Close = func() error { closed.Add(1); return nil }
		return session, nil
	}
	observer, err := IncrementalCompilerObserver(fixtures, suite, histories, factory)
	if err != nil {
		t.Fatal(err)
	}
	// The installed histories and fixture bytes must be detached from callers.
	histories["case-1"][0].Fixtures[0] = "missing"
	fixtures["edit.txt"].Data[0] = 'X'
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	runs, err := RunIsolatedCompilerSuite(ctx, fixtures, suite, CompilerScheduleOptions{Shards: 1, Repeat: 2, RandomOrder: true, Seed: 117}, t.TempDir(), t.TempDir(), observer)
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range runs {
		if err := RequireCompilerSuitePass(suite, nil, run.Results); err != nil {
			t.Fatal(err)
		}
	}
	if opened.Load() != 12 || closed.Load() != 12 || calls.Load() != 28 {
		t.Fatalf("sessions=%d close=%d observations=%d", opened.Load(), closed.Load(), calls.Load())
	}
	for dir := range dirs {
		if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
			t.Fatal("session resources leaked", err)
		}
	}
}

func TestIncrementalCompilerObserverRejectsBadEvidence(t *testing.T) {
	for _, fault := range []string{"stale", "same-wrong", "incomplete-prefix", "panic", "error", "close", "factory", "invalid-fact", "artifact", "repeat", "alias", "cancel"} {
		t.Run(fault, func(t *testing.T) {
			suite, fixtures, histories := incrementalFixture()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			closes := 0
			factory := func(ctx context.Context, in CompilerInvocation, cold bool) (CompilerSession, error) {
				n := 0
				facts := []CompilerFact{{Kind: "value", Value: "expected"}}
				s := CompilerSession{Close: func() error {
					closes++
					if fault == "close" {
						return errors.New("close failed")
					}
					return nil
				}}
				s.Observe = func(ctx context.Context, in CompilerInvocation) (CompilerObservation, error) {
					n++
					value := string(in.Source)
					if fault == "same-wrong" {
						value = "wrong"
					}
					if !cold && fault == "stale" {
						value = "edited"
					}
					if !cold && fault == "repeat" && n == 4 {
						value = "different"
					}
					if !cold && fault == "panic" {
						panic("fault")
					}
					if !cold && fault == "error" {
						return CompilerObservation{}, errors.New("producer failure")
					}
					if !cold && fault == "cancel" {
						cancel()
					}
					kind := "value"
					if !cold && fault == "invalid-fact" {
						kind = "unknown"
					}
					observation := CompilerObservation{Completed: !(!cold && fault == "incomplete-prefix"), Facts: []CompilerFact{{Kind: kind, Value: value}}, Artifacts: map[string][]byte{"out.txt": []byte("canonical")}}
					if fault == "artifact" && !cold {
						observation.Artifacts["out.txt"] = []byte("stale")
					}
					if fault == "alias" && !cold {
						facts[0].Value = value
						observation.Facts = facts
						if n == 4 {
							facts[0].Value = "wrong"
						}
					}
					return observation, nil
				}
				if fault == "factory" && !cold {
					return s, errors.New("factory failed")
				}
				return s, nil
			}
			suite.Cases[0].Artifacts = []string{"out.txt"}
			observer, err := IncrementalCompilerObserver(fixtures, suite, histories, factory)
			if err != nil {
				t.Fatal(err)
			}
			results, err := RunCompilerSuite(ctx, fixtures, suite, nil, observer)
			if err != nil {
				t.Fatal(err)
			}
			if RequireCompilerSuitePass(suite, nil, results) == nil {
				t.Fatalf("%s passed: %+v", fault, results)
			}
			if closes == 0 {
				t.Fatal("session not closed")
			}
			if fault == "same-wrong" && results[0].State != "failed" {
				t.Fatal("independent ordinary oracle not applied", results)
			}
			if fault == "stale" {
				artifact := string(results[0].Artifacts["incremental.trace.json"])
				if !strings.Contains(artifact, "edit-back") || !strings.Contains(artifact, "sha256") || !strings.Contains(artifact, "edited") {
					t.Fatal("missing concrete failure evidence", artifact)
				}
				if _, err := WriteCompilerFailureArtifacts(t.TempDir(), results[0]); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestIncrementalCompilerObserverRejectsMalformedHistories(t *testing.T) {
	for _, fault := range []string{"unknown", "empty", "no-edit", "duplicate", "path", "missing", "too-many", "reserved"} {
		t.Run(fault, func(t *testing.T) {
			suite, fixtures, hs := incrementalFixture()
			switch fault {
			case "unknown":
				hs["unknown"] = hs["case-1"]
			case "empty":
				delete(hs, "case-1")
			case "no-edit":
				hs["case-1"] = []CompilerHistory{{ID: "only-warm"}}
			case "duplicate":
				hs["case-1"][1].ID = "edit-back"
			case "path":
				hs["case-1"][0].Fixtures = []string{"../outside"}
			case "missing":
				hs["case-1"][0].Fixtures = []string{"missing"}
			case "too-many":
				hs["case-1"][0].Fixtures = make([]string, 33)
			case "reserved":
				suite.Cases[0].Artifacts = []string{"incremental.trace.json"}
			}
			if _, err := IncrementalCompilerObserver(fixtures, suite, hs, incrementalFactory); err == nil {
				t.Fatal("malformed history installed")
			}
		})
	}
}

// FuzzIncrementalCompilerHistory replays concrete edit sequences and proves the
// differential infrastructure rejects a deliberately stale session. It makes no
// claim about unrepresented production dependency/invalidation semantics.
// Rules: rules/compiler/compiler_testing.md §87;
// rules/compiler/incremental_compilation.md §87.
func FuzzIncrementalCompilerHistory(f *testing.F) {
	f.Add([]byte{0, 1, 0})
	f.Add([]byte{1, 1, 0, 1})
	f.Fuzz(func(t *testing.T, history []byte) {
		if len(history) == 0 || len(history) > 32 {
			t.Skip()
		}
		suite, fixtures, hs := incrementalFixture()
		prefix := make([]string, len(history))
		for i, b := range history {
			prefix[i] = "input.txt"
			if b%2 != 0 {
				prefix[i] = "edit.txt"
			}
		}
		hs["case-1"] = []CompilerHistory{{ID: "generated", Fixtures: prefix}}
		for _, stale := range []bool{false, true} {
			factory := func(ctx context.Context, in CompilerInvocation, cold bool) (CompilerSession, error) {
				s, _ := incrementalFactory(ctx, in, cold)
				if stale && !cold {
					s.Observe = func(context.Context, CompilerInvocation) (CompilerObservation, error) {
						return CompilerObservation{Completed: true, Facts: []CompilerFact{{Kind: "value", Value: "stale"}}}, nil
					}
				}
				return s, nil
			}
			observer, err := IncrementalCompilerObserver(fixtures, suite, hs, factory)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			results, err := RunCompilerSuite(ctx, fixtures, suite, nil, observer)
			cancel()
			if err != nil {
				t.Fatal(err)
			}
			if passed := RequireCompilerSuitePass(suite, nil, results) == nil; passed == stale {
				t.Fatalf("stale=%v passed=%v history=%v", stale, passed, history)
			}
		}
	})
}

// The observer is immutable between executions; cache/session state belongs to
// the factory, so simultaneous matrix/repeat workers cannot share it by accident.
// Rules: rules/compiler/compiler_testing.md §§43,45,87.
func TestIncrementalCompilerObserverConcurrent(t *testing.T) {
	suite, fixtures, hs := incrementalFixture()
	observer, err := IncrementalCompilerObserver(fixtures, suite, hs, incrementalFactory)
	if err != nil {
		t.Fatal(err)
	}
	for range 4 {
		t.Run("worker", func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			results, err := RunCompilerSuite(ctx, fixtures, suite, nil, observer)
			if err != nil {
				t.Fatal(err)
			}
			if err := RequireCompilerSuitePass(suite, nil, results); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// The shared fault controller can target a session's repeated query without
// changing differential, matrix or independent-oracle machinery.
// Rules: rules/compiler/compiler_testing.md §§26,53–54,87.
func TestIncrementalCompilerObserverFaultInjection(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	point := FaultPoint{Domain: "io", Site: "incremental-query"}
	_, err := RunFaultInjection(ctx, FaultPlan{Point: point, Occurrence: 5}, faultWant("passed"), faultWant("infrastructure-failure"), func(ctx context.Context, injector *FaultInjector) (CompilerObservation, error) {
		suite, fixtures, hs := incrementalFixture()
		factory := func(ctx context.Context, in CompilerInvocation, cold bool) (CompilerSession, error) {
			session, _ := incrementalFactory(ctx, in, cold)
			ordinary := session.Observe
			session.Observe = func(ctx context.Context, in CompilerInvocation) (CompilerObservation, error) {
				if err := injector.Check(point); err != nil {
					return CompilerObservation{}, err
				}
				return ordinary(ctx, in)
			}
			return session, nil
		}
		observer, err := IncrementalCompilerObserver(fixtures, suite, hs, factory)
		if err != nil {
			return CompilerObservation{}, err
		}
		results, err := RunCompilerSuite(ctx, fixtures, suite, nil, observer)
		if err != nil {
			return CompilerObservation{}, err
		}
		if len(results) != 1 {
			return CompilerObservation{}, errors.New("missing result")
		}
		return CompilerObservation{Completed: true, Facts: []CompilerFact{{Kind: "value", Value: results[0].State}}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestIncrementalCompilerObserverInvocationAdmission(t *testing.T) {
	suite, fixtures, hs := incrementalFixture()
	opened := 0
	factory := func(ctx context.Context, in CompilerInvocation, cold bool) (CompilerSession, error) {
		opened++
		return incrementalFactory(ctx, in, cold)
	}
	observer, err := IncrementalCompilerObserver(fixtures, suite, hs, factory)
	if err != nil {
		t.Fatal(err)
	}
	cells, err := ExpandCompilerMatrix(suite.Cases[0].ID, suite.Cases[0].Matrix)
	if err != nil {
		t.Fatal(err)
	}
	input := CompilerInvocation{CaseID: "case-1", Cell: cells[0], Source: []byte("expected")}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for _, fault := range []string{"nil-context", "no-deadline", "unknown-case", "wrong-source", "wrong-plan"} {
		in := input
		current := ctx
		switch fault {
		case "nil-context":
			current = nil
		case "no-deadline":
			current = context.Background()
		case "unknown-case":
			in.CaseID = "unknown"
		case "wrong-source":
			in.Source = []byte("changed")
		case "wrong-plan":
			in.Cell.Target = "invented"
		}
		if _, err := observer(current, in); err == nil {
			t.Fatal("invalid invocation admitted", fault)
		}
	}
	if opened != 0 {
		t.Fatal("invalid invocation created compiler sessions")
	}
}
