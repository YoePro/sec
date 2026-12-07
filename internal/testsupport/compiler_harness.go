package testsupport

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
)

// CompilerInvocation gives the observer concrete input and configuration but no
// expected facts. Observers classify canonical output after actual execution;
// they must not construct an observation by copying the oracle.
// Rules: rules/compiler/compiler_testing.md §§13,20–21,43–45,54.
type CompilerInvocation struct {
	Markers       map[string]CompilerSourceSpan
	WorkDirectory string
	Environment   map[string]string
	Seed          uint64
	Repeat        int
	CaseID        string
	Cell          MatrixCell
	Source        []byte
}

type CompilerObservation struct {
	Completed bool
	Facts     []CompilerFact
	Artifacts map[string][]byte
}

type CompilerCaseResult struct {
	CaseID    string            `json:"case_id"`
	Cell      MatrixCell        `json:"cell"`
	State     string            `json:"state"`
	Detail    string            `json:"detail"`
	Source    []byte            `json:"-"`
	Completed bool              `json:"completed"`
	Actual    []CompilerFact    `json:"actual"`
	Artifacts map[string][]byte `json:"-"`
}

// RunCompilerSuite selects semantic cases independently and executes only their
// ready cells. Metadata/selector errors abort before execution. Missing fixtures,
// observer errors/panics, incomplete runs and cancellation never count as passes.
// Each returned failure retains concrete input, observations and bounded artifacts.
// The observer owns subprocess deadlines; callbacks must honor the supplied context.
// Rules: rules/compiler/compiler_testing.md §§13–14,37,43–45,50,53–54,67.
func RunCompilerSuite(ctx context.Context, fixtures fs.FS, suite CompilerSuite, selected []string, observe func(context.Context, CompilerInvocation) (CompilerObservation, error)) ([]CompilerCaseResult, error) {
	if ctx == nil || fixtures == nil || observe == nil {
		return nil, fmt.Errorf("compiler harness needs context, fixture filesystem and observer")
	}
	if _, ok := ctx.Deadline(); !ok {
		return nil, fmt.Errorf("compiler harness requires an execution deadline")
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
	for _, c := range snapshot.Cases {
		cases[c.ID] = c
	}
	chosen := map[string]bool{}
	for _, id := range selected {
		if _, ok := cases[id]; !ok || chosen[id] {
			return nil, fmt.Errorf("unknown/duplicate compiler case selector %q", id)
		}
		chosen[id] = true
	}
	if len(selected) == 0 {
		for id := range cases {
			chosen[id] = true
		}
	}
	ids := make([]string, 0, len(chosen))
	for id := range chosen {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := []CompilerCaseResult{}
	for _, id := range ids {
		c := cases[id]
		cells, err := ExpandCompilerMatrix(id, c.Matrix)
		if err != nil {
			return nil, err
		}
		for _, cell := range cells {
			result := CompilerCaseResult{CaseID: id, Cell: cell, State: cell.State, Detail: cell.Reason}
			if cell.State != "ready" {
				out = append(out, result)
				continue
			}
			if err := ctx.Err(); err != nil {
				result.State = "timed-out"
				result.Detail = err.Error()
				out = append(out, result)
				continue
			}
			source, err := readCompilerFixture(fixtures, c.Fixture)
			if err != nil {
				result.State = "infrastructure-failure"
				result.Detail = err.Error()
				out = append(out, result)
				continue
			}
			result.Source = bytes.Clone(source)
			markers := map[string]CompilerSourceSpan{}
			markerNames := make([]string, 0, len(c.Markers))
			for name := range c.Markers {
				markerNames = append(markerNames, name)
			}
			sort.Strings(markerNames)
			for _, name := range markerNames {
				span, markerErr := ResolveCompilerMarker(source, c.Markers[name])
				if markerErr != nil {
					err = markerErr
					break
				}
				markers[name] = span
			}
			if err != nil {
				result.State = "infrastructure-failure"
				result.Detail = err.Error()
				out = append(out, result)
				continue
			}

			observation, err := observeCompilerSafely(ctx, observe, CompilerInvocation{CaseID: id, Cell: cloneCompilerCell(cell), Source: bytes.Clone(source), Markers: markers})
			if len(observation.Facts) > 4096 {
				err = fmt.Errorf("excessive observed compiler facts")
				observation.Facts = nil
			}
			for _, fact := range observation.Facts {
				if !validCompilerFact(fact) {
					err = fmt.Errorf("invalid observed compiler fact")
					break
				}
			}
			result.Completed = observation.Completed
			result.Actual = slices.Clone(observation.Facts)
			result.Artifacts = map[string][]byte{}
			for name, data := range observation.Artifacts {
				if !compilerArtifactName(name) || len(data) > 64<<10 || len(result.Artifacts) >= 16 {
					err = fmt.Errorf("invalid/excessive compiler failure artifact")
					break
				}
				result.Artifacts[name] = bytes.Clone(data)
			}
			switch {
			case ctx.Err() != nil:
				result.State = "timed-out"
				result.Detail = ctx.Err().Error()
			case err != nil:
				result.State = "infrastructure-failure"
				result.Detail = err.Error()
			case !observation.Completed:
				result.State = "infrastructure-failure"
				result.Detail = "observer did not complete the required execution"
			default:
				err = CheckFacts(result.Actual, FactExpectation[CompilerFact]{Mode: c.Expect.Mode, Required: c.Expect.Required, Forbidden: c.Expect.Forbidden})
				if err != nil {
					result.State = "failed"
					result.Detail = err.Error()
				} else {
					result.State = "passed"
					result.Detail = "independent oracle satisfied"
				}
				if pinErr := checkCompilerArtifactPins(c.ArtifactSHA256, result.Artifacts); pinErr != nil {
					result.State = "failed"
					result.Detail = pinErr.Error()
				}
				for _, name := range c.Artifacts {
					if _, ok := result.Artifacts[name]; !ok {
						result.State = "failed"
						result.Detail = "required artifact missing: " + name
						break
					}
				}
			}
			out = append(out, result)
		}
	}
	return out, nil
}

// RequireCompilerSuitePass distinguishes unexecuted/blocked/failed cells from
// ordinary passing evidence. A caller may schedule non-applicable cells separately,
// but cannot promote them to positive conformance merely by ignoring their state.
// Rules: rules/compiler/compiler_testing.md §§46,50–51,53.
func RequireCompilerSuitePass(suite CompilerSuite, selected []string, results []CompilerCaseResult) error {
	if err := ValidateCompilerSuite(suite); err != nil {
		return err
	}
	chosen := map[string]bool{}
	available := map[string]CompilerTestCase{}
	for _, c := range suite.Cases {
		available[c.ID] = c
	}
	for _, id := range selected {
		if _, ok := available[id]; !ok || chosen[id] {
			return fmt.Errorf("unknown/duplicate compiler case selector")
		}
		chosen[id] = true
	}
	if len(selected) == 0 {
		for id := range available {
			chosen[id] = true
		}
	}
	expected := map[string]MatrixCell{}
	for id := range chosen {
		cells, err := ExpandCompilerMatrix(id, available[id].Matrix)
		if err != nil {
			return err
		}
		for _, cell := range cells {
			expected[cell.ID] = cell
		}
	}
	if len(results) == 0 || len(results) != len(expected) {
		return fmt.Errorf("missing or excess compiler execution evidence")
	}
	seen := map[string]bool{}
	for _, r := range results {
		cell, ok := expected[r.Cell.ID]
		if !ok || seen[r.Cell.ID] || r.CaseID != cell.CaseID || r.State != "passed" || cell.State != "ready" || !reflect.DeepEqual(r.Cell, cell) || !r.Completed {
			return fmt.Errorf("compiler execution is missing, forged, duplicated or not passed")
		}
		seen[r.Cell.ID] = true
		if err := checkCompilerCellPass(available[r.CaseID], cell, r); err != nil {
			return err
		}
	}
	return nil
}

// readCompilerFixture bounds source collection and refuses a directory or missing
// file. Input text is read exactly, without expectation-marker preprocessing.
// Rules: rules/compiler/compiler_testing.md §§13,37,43,53.
func readCompilerFixture(fsys fs.FS, path string) ([]byte, error) {
	f, err := fsys.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > 1<<20 {
		return nil, fmt.Errorf("compiler fixture exceeds 1 MiB")
	}
	return data, nil
}

// observeCompilerSafely makes observer panics explicit infrastructure failure;
// ordinary rejection evidence must instead be returned as completed typed facts.
// Rules: rules/compiler/compiler_testing.md §§8,43,53–54.
func observeCompilerSafely(ctx context.Context, observe func(context.Context, CompilerInvocation) (CompilerObservation, error), input CompilerInvocation) (result CompilerObservation, err error) {
	defer func() {
		if fault := recover(); fault != nil {
			result = CompilerObservation{}
			err = fmt.Errorf("compiler test observer panicked: %v", fault)
		}
	}()
	return observe(ctx, input)
}

// cloneCompilerCell prevents observers from mutating installed execution evidence.
// Rules: rules/compiler/compiler_testing.md §§37,45,53.
func cloneCompilerCell(c MatrixCell) MatrixCell {
	c.Dimensions = maps.Clone(c.Dimensions)
	c.Capabilities = maps.Clone(c.Capabilities)
	c.Obligations = slices.Clone(c.Obligations)
	return c
}

// compilerArtifactName limits observer payloads to single safe names; callers
// cannot escape a failure-artifact directory or overwrite harness-owned metadata.
// Rules: rules/compiler/compiler_testing.md §§37,43,53.
func compilerArtifactName(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-", r)) {
			return false
		}
	}
	return true
}

// WriteCompilerFailureArtifacts preserves a detached concrete reproducer and
// observations in a new identity-addressed directory under the caller's isolated
// output root. It never overwrites an earlier failure or writes fixture sources.
// Partial publication is rolled back; the caller owns retention/sharing policy.
// Rules: rules/compiler/compiler_testing.md §§37–38,43,62–63,70(5).
func WriteCompilerFailureArtifacts(root string, result CompilerCaseResult) (string, error) {
	if result.CaseID == "" || result.Cell.ID == "" || (result.State != "failed" && result.State != "infrastructure-failure" && result.State != "timed-out") {
		return "", fmt.Errorf("only an identified observed failure has failure artifacts")
	}
	digest := sha256.Sum256([]byte(result.CaseID + "\x00" + result.Cell.ID))
	dir := filepath.Join(root, hex.EncodeToString(digest[:]))
	if err := os.Mkdir(dir, 0700); err != nil {
		return "", err
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.RemoveAll(dir)
		}
	}()
	summary, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return "", err
	}
	files := map[string][]byte{"result.json": summary, "input.fixture": result.Source}
	for name, data := range result.Artifacts {
		if !compilerArtifactName(name) || len(data) > 64<<10 || len(result.Artifacts) > 16 {
			return "", fmt.Errorf("invalid failure artifact")
		}
		files["producer-"+name] = data
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			return "", err
		}
	}
	committed = true
	return dir, nil
}

// checkCompilerCellPass validates actual completion, exact canonical cell facts
// and required artifacts independently of a producer's claimed pass label.
// Rules: rules/compiler/compiler_testing.md §§14,45,50–54.
func checkCompilerCellPass(want CompilerTestCase, cell MatrixCell, r CompilerCaseResult) error {
	if r.CaseID != want.ID || cell.CaseID != want.ID || r.State != "passed" || cell.State != "ready" || !reflect.DeepEqual(r.Cell, cell) || !r.Completed {
		return fmt.Errorf("execution did not complete the exact required cell")
	}
	for _, marker := range want.Markers {
		if _, err := ResolveCompilerMarker(r.Source, marker); err != nil {
			return err
		}
	}
	if len(r.Actual) > 4096 {
		return fmt.Errorf("excessive observed facts")
	}
	for _, fact := range r.Actual {
		if !validCompilerFact(fact) {
			return fmt.Errorf("invalid observed fact")
		}
	}
	if err := CheckFacts(r.Actual, FactExpectation[CompilerFact]{Mode: want.Expect.Mode, Required: want.Expect.Required, Forbidden: want.Expect.Forbidden}); err != nil {
		return err
	}
	if err := checkCompilerArtifactPins(want.ArtifactSHA256, r.Artifacts); err != nil {
		return err
	}
	for _, name := range want.Artifacts {
		if _, ok := r.Artifacts[name]; !ok {
			return fmt.Errorf("required compiler artifact missing")
		}
	}
	if len(r.Artifacts) > 16 {
		return fmt.Errorf("excessive compiler artifacts")
	}
	for name, data := range r.Artifacts {
		if !compilerArtifactName(name) || len(data) > 64<<10 {
			return fmt.Errorf("invalid compiler artifact")
		}
	}
	return nil
}
