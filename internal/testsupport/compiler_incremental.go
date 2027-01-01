package testsupport

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"reflect"
	"slices"
)

// CompilerHistory names an owner-supplied sequence of prior fixture states.
// The suite's ordinary invocation supplies the common final state and plan.
// Rules: rules/compiler/compiler_testing.md §87;
// rules/compiler/incremental_compilation.md §§80–82,87.
type CompilerHistory struct {
	ID       string
	Fixtures []string
}

// CompilerSession holds one independently created compiler/cache lifetime.
// Observe must honor cancellation; Close must release its resources. Factories
// must create fresh state on every call, even for the same matrix cell.
// Rules: rules/compiler/compiler_testing.md §§43,45,87.
type CompilerSession struct {
	Observe func(context.Context, CompilerInvocation) (CompilerObservation, error)
	Close   func() error
}

// CompilerSessionFactory receives concrete configuration, never the oracle.
// A true final argument requests a fresh cold path; false requests a fresh
// session that retains state across the supplied history's observations.
// Rules: rules/compiler/compiler_testing.md §§13,43,87.
type CompilerSessionFactory func(context.Context, CompilerInvocation, bool) (CompilerSession, error)

type compilerHistoryState struct {
	Path   string `json:"fixture"`
	Digest string `json:"sha256"`
	Source []byte `json:"-"`
}

type compilerHistoryTrace struct {
	Seed            uint64                       `json:"seed"`
	Repeat          int                          `json:"repeat"`
	FinalDigest     string                       `json:"final_sha256"`
	History         string                       `json:"history"`
	Prefix          []compilerHistoryState       `json:"prefix"`
	Cold            []CompilerFact               `json:"cold"`
	Incremental     []CompilerFact               `json:"incremental"`
	Repeated        []CompilerFact               `json:"repeated"`
	ArtifactDigests map[string]map[string]string `json:"artifact_sha256"`
}

// IncrementalCompilerObserver adapts existing suite/matrix/isolation execution
// to cold, edit-history and repeated-final observations. Histories and fixtures
// are frozen before execution. Only owner-declared canonical artifacts are
// compared; producers own fact projection and artifact normalization. Matching
// paths still pass through the suite's independent oracle, never replace it.
// The bool passed to factory is true for cold state and false for incremental.
// This helper defines no dependency, invalidation, or cache-validity semantics.
// Rules: rules/compiler/compiler_testing.md §§13–14,43–45,53–54,87;
// rules/compiler/incremental_compilation.md §§80–82,87(3).
func IncrementalCompilerObserver(fixtures fs.FS, suite CompilerSuite, histories map[string][]CompilerHistory, factory CompilerSessionFactory) (func(context.Context, CompilerInvocation) (CompilerObservation, error), error) {
	if fixtures == nil || factory == nil {
		return nil, fmt.Errorf("incremental comparison needs fixtures and session factory")
	}
	encoded, err := EncodeCompilerSuite(suite)
	if err != nil {
		return nil, err
	}
	snapshot, err := DecodeCompilerSuite(bytes.NewReader(encoded))
	if err != nil {
		return nil, err
	}
	cases := map[string]CompilerTestCase{}
	frozen := map[string][][]compilerHistoryState{}
	names := map[string][]string{}
	finals := map[string][]byte{}
	fixtureBytes := 0
	for _, c := range snapshot.Cases {
		cases[c.ID] = c
		final, err := readCompilerFixture(fixtures, c.Fixture)
		if err != nil {
			return nil, err
		}
		finals[c.ID] = final
		fixtureBytes += len(final)
		hs := histories[c.ID]
		if len(hs) == 0 || len(hs) > 16 {
			return nil, fmt.Errorf("%s needs 1..16 histories", c.ID)
		}
		seen := map[string]bool{}
		hasEdits := false
		for _, h := range hs {
			if len(h.ID) > 256 || !compilerArtifactName(h.ID) || seen[h.ID] || len(h.Fixtures) > 32 {
				return nil, fmt.Errorf("invalid/duplicate history for %s", c.ID)
			}
			seen[h.ID] = true
			hasEdits = hasEdits || len(h.Fixtures) > 0
			states := []compilerHistoryState{}
			for _, path := range h.Fixtures {
				if !fs.ValidPath(path) || path == "." || bytes.ContainsRune([]byte(path), '\\') {
					return nil, fmt.Errorf("invalid history fixture")
				}
				source, err := readCompilerFixture(fixtures, path)
				if err != nil {
					return nil, err
				}
				fixtureBytes += len(source)
				if fixtureBytes > 8<<20 {
					return nil, fmt.Errorf("incremental fixture budget exceeded")
				}
				digest := sha256.Sum256(source)
				states = append(states, compilerHistoryState{Path: path, Digest: hex.EncodeToString(digest[:]), Source: source})
			}
			frozen[c.ID] = append(frozen[c.ID], states)
			names[c.ID] = append(names[c.ID], h.ID)
		}
		if !hasEdits {
			return nil, fmt.Errorf("%s needs an edit history, not only immediate repetition", c.ID)
		}
		if slices.Contains(c.Artifacts, "incremental.trace.json") || len(c.Artifacts) >= 16 {
			return nil, fmt.Errorf("incremental trace needs a reserved artifact slot")
		}
		if _, ok := c.ArtifactSHA256["incremental.trace.json"]; ok {
			return nil, fmt.Errorf("incremental trace is harness-owned")
		}
	}
	for id := range histories {
		if _, ok := cases[id]; !ok {
			return nil, fmt.Errorf("unknown history case %s", id)
		}
	}
	return func(ctx context.Context, input CompilerInvocation) (CompilerObservation, error) {
		c, ok := cases[input.CaseID]
		if !ok || input.Cell.CaseID != c.ID || !bytes.Equal(input.Source, finals[c.ID]) {
			return CompilerObservation{}, fmt.Errorf("incremental invocation does not match frozen case")
		}
		if ctx == nil {
			return CompilerObservation{}, fmt.Errorf("incremental invocation needs context")
		}
		if _, ok := ctx.Deadline(); !ok {
			return CompilerObservation{}, fmt.Errorf("incremental invocation needs deadline")
		}
		cells, err := ExpandCompilerMatrix(c.ID, c.Matrix)
		if err != nil {
			return CompilerObservation{}, err
		}
		matched := false
		for _, cell := range cells {
			if cell.ID == input.Cell.ID && cell.State == "ready" {
				// The ordinary harness validates exact cell identity as well. This check
				// prevents direct adapter calls from replacing canonical plan facts.
				matched = reflect.DeepEqual(cell, input.Cell)
			}
		}
		if !matched {
			return CompilerObservation{}, fmt.Errorf("incremental invocation has noncanonical cell")
		}
		cold, err := runCompilerSession(ctx, input, true, nil, factory, nil)
		if err != nil {
			return cold, err
		}
		var warm CompilerObservation
		for index, prefix := range frozen[c.ID] {
			digest := sha256.Sum256(input.Source)
			trace := compilerHistoryTrace{History: names[c.ID][index], Prefix: prefix, Cold: cold.Facts,
				Seed: input.Seed, Repeat: input.Repeat, FinalDigest: hex.EncodeToString(digest[:])}
			var repeated CompilerObservation
			warm, err = runCompilerSession(ctx, input, false, prefix, factory, &repeated)
			trace.Incremental = warm.Facts
			trace.Repeated = repeated.Facts
			trace.ArtifactDigests = map[string]map[string]string{}
			for mode, observation := range map[string]CompilerObservation{"cold": cold, "incremental": warm, "repeated": repeated} {
				digests := map[string]string{}
				for name, data := range observation.Artifacts {
					digest := sha256.Sum256(data)
					digests[name] = hex.EncodeToString(digest[:])
				}
				trace.ArtifactDigests[mode] = digests
			}
			if err == nil {
				err = compareCompilerObservations(warm, repeated, c.Artifacts, c.ArtifactSHA256)
			}
			if err == nil {
				err = compareCompilerObservations(cold, warm, c.Artifacts, c.ArtifactSHA256)
			}
			payload, traceErr := json.Marshal(trace)
			if traceErr != nil || len(payload) > 64<<10 {
				return CompilerObservation{}, fmt.Errorf("incremental trace exceeds artifact bound")
			}
			if warm.Artifacts == nil {
				warm.Artifacts = map[string][]byte{}
			}
			warm.Artifacts["incremental.trace.json"] = payload
			if err != nil {
				return warm, fmt.Errorf("history %s: %w", trace.History, err)
			}
		}
		return warm, nil
	}, nil
}

// runCompilerSession isolates lifetime resources and freezes observations before
// a subsequent edit can mutate a producer's buffers. Failures and incomplete
// prefix executions never become differential evidence.
// Rules: rules/compiler/compiler_testing.md §§43–45,50,53,87.
func runCompilerSession(ctx context.Context, input CompilerInvocation, cold bool, prefix []compilerHistoryState, factory CompilerSessionFactory, repeat *CompilerObservation) (out CompilerObservation, err error) {
	defer func() {
		if fault := recover(); fault != nil {
			out = CompilerObservation{}
			err = fmt.Errorf("incremental session panicked: %v", fault)
		}
	}()
	if err = ctx.Err(); err != nil {
		return
	}
	if input.WorkDirectory != "" {
		var dir string
		dir, err = os.MkdirTemp(input.WorkDirectory, "incremental-")
		if err != nil {
			return
		}
		defer func() {
			if cleanupErr := os.RemoveAll(dir); cleanupErr != nil {
				err = fmt.Errorf("incremental session cleanup: %w", cleanupErr)
			}
		}()
		input.WorkDirectory = dir
		input.Environment = maps.Clone(input.Environment)
		if input.Environment == nil {
			input.Environment = map[string]string{}
		}
		for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
			input.Environment[key] = dir
		}
	}
	input.Source = bytes.Clone(input.Source)
	input.Cell = cloneCompilerCell(input.Cell)
	input.Environment = maps.Clone(input.Environment)
	input.Markers = maps.Clone(input.Markers)
	factoryInput := input
	factoryInput.Source = bytes.Clone(input.Source)
	factoryInput.Cell = cloneCompilerCell(input.Cell)
	factoryInput.Markers = maps.Clone(input.Markers)
	factoryInput.Environment = maps.Clone(input.Environment)
	session, openErr := factory(ctx, factoryInput, cold)
	if session.Close != nil {
		defer func() {
			if closeErr := session.Close(); closeErr != nil {
				err = fmt.Errorf("incremental session close: %w", closeErr)
			}
		}()
	}
	if openErr != nil {
		return CompilerObservation{}, openErr
	}
	if session.Observe == nil || session.Close == nil {
		return CompilerObservation{}, fmt.Errorf("incomplete incremental session")
	}
	for _, state := range prefix {
		step := input
		step.Source = state.Source
		step.Markers = nil // Final-state anchors do not describe prior edits.
		if _, err = incrementalObservation(ctx, session.Observe, step); err != nil {
			return
		}
	}
	out, err = incrementalObservation(ctx, session.Observe, input)
	if err != nil || cold {
		return
	}
	*repeat, err = incrementalObservation(ctx, session.Observe, input)
	return
}

// incrementalObservation admits only bounded completed canonical observations.
// Rules: rules/compiler/compiler_testing.md §§14,45,50,53–54.
func incrementalObservation(ctx context.Context, observe func(context.Context, CompilerInvocation) (CompilerObservation, error), input CompilerInvocation) (CompilerObservation, error) {
	input.Source = bytes.Clone(input.Source)
	input.Cell = cloneCompilerCell(input.Cell)
	input.Environment = maps.Clone(input.Environment)
	input.Markers = maps.Clone(input.Markers)
	out, err := observeCompilerSafely(ctx, observe, input)
	if err != nil {
		return CompilerObservation{}, err
	}
	if err = ctx.Err(); err != nil {
		return CompilerObservation{}, err
	}
	if !out.Completed || len(out.Facts) > 4096 || len(out.Artifacts) > 15 {
		return CompilerObservation{}, fmt.Errorf("incomplete/excessive incremental observation")
	}
	out.Facts = slices.Clone(out.Facts)
	for _, fact := range out.Facts {
		if !validCompilerFact(fact) {
			return CompilerObservation{}, fmt.Errorf("invalid incremental fact")
		}
	}
	artifacts := map[string][]byte{}
	for name, data := range out.Artifacts {
		if name == "incremental.trace.json" || !compilerArtifactName(name) || len(data) > 64<<10 {
			return CompilerObservation{}, fmt.Errorf("invalid incremental artifact")
		}
		artifacts[name] = bytes.Clone(data)
	}
	out.Artifacts = artifacts
	return out, nil
}

// compareCompilerObservations compares canonical fact multisets and only the
// artifact contract selected by the owning test, without guessing normalization.
// Rules: rules/compiler/compiler_testing.md §§53–54,87;
// rules/compiler/incremental_compilation.md §§80–82.
func compareCompilerObservations(cold, warm CompilerObservation, artifacts []string, pins map[string]string) error {
	if err := CheckFacts(warm.Facts, FactExpectation[CompilerFact]{Mode: FactsExactly, Required: cold.Facts}); err != nil {
		return fmt.Errorf("cold/incremental facts differ: %w", err)
	}
	names := slices.Clone(artifacts)
	for name := range pins {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		a, aok := cold.Artifacts[name]
		b, bok := warm.Artifacts[name]
		if !aok || !bok || !bytes.Equal(a, b) {
			return fmt.Errorf("cold/incremental artifact %s differs or is missing", name)
		}
	}
	return nil
}
