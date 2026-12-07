package testsupport

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gofrs/flock"
)

// CompilerScheduleOptions explicitly declares scheduling and process inputs.
// Resource names coordinate across processes sharing the same lock directory.
// Random order uses a stable hash permutation; seed zero is an explicit seed.
// Rules: rules/compiler/compiler_testing.md §§37–40,43.
type CompilerScheduleOptions struct {
	Shards, Shard, Repeat int
	RandomOrder           bool
	Seed                  uint64
	Environment           map[string]string
	Resources             map[string][]string
}

type ScheduledCompilerCase struct {
	CaseID      string            `json:"case_id"`
	Repeat      int               `json:"repeat"`
	Shard       int               `json:"shard"`
	Shards      int               `json:"shards"`
	Seed        uint64            `json:"seed"`
	RandomOrder bool              `json:"random_order"`
	Environment map[string]string `json:"environment"`
	Resources   []string          `json:"resources"`
}

type IsolatedCompilerRun struct {
	Schedule      ScheduledCompilerCase `json:"schedule"`
	Results       []CompilerCaseResult  `json:"results"`
	WorkDirectory string                `json:"-"`
}

// PlanCompilerSchedule preserves case identity across sharding, workers and
// repeats. It produces an inspectable seed/configuration record, not ambient
// randomness. Changing order never changes shard membership or declared inputs.
// Rules: rules/compiler/compiler_testing.md §§37–40,43,52.
func PlanCompilerSchedule(suite CompilerSuite, opts CompilerScheduleOptions) ([]ScheduledCompilerCase, error) {
	if err := ValidateCompilerSuite(suite); err != nil {
		return nil, err
	}
	if opts.Shards < 1 || opts.Shards > 1024 || opts.Shard < 0 || opts.Shard >= opts.Shards || opts.Repeat < 1 || opts.Repeat > 128 || len(suite.Cases)*opts.Repeat > 4096 {
		return nil, fmt.Errorf("invalid/excessive shard or repeat configuration")
	}
	for key, value := range opts.Environment {
		if !compilerEnvironmentName(key) || strings.ContainsRune(value, 0) || key == "TMPDIR" || key == "TMP" || key == "TEMP" {
			return nil, fmt.Errorf("invalid or reserved declared environment name %q", key)
		}
	}
	known := map[string]bool{}
	for _, c := range suite.Cases {
		known[c.ID] = true
	}
	for id, resources := range opts.Resources {
		if !known[id] || len(resources) > 16 {
			return nil, fmt.Errorf("unknown case/excessive resource declarations")
		}
		seen := map[string]bool{}
		for _, resource := range resources {
			if strings.TrimSpace(resource) == "" || seen[resource] {
				return nil, fmt.Errorf("resource identities must be unique and nonempty")
			}
			seen[resource] = true
		}
	}
	out := []ScheduledCompilerCase{}
	for _, c := range suite.Cases {
		identity := sha256.Sum256([]byte(c.ID))
		shard := int(binary.BigEndian.Uint64(identity[:8]) % uint64(opts.Shards))
		if shard != opts.Shard {
			continue
		}
		for repeat := 1; repeat <= opts.Repeat; repeat++ {
			env := maps.Clone(opts.Environment)
			if env == nil {
				env = map[string]string{}
			}
			if _, ok := env["LC_ALL"]; !ok {
				env["LC_ALL"] = "C"
			}
			if _, ok := env["LANG"]; !ok {
				env["LANG"] = "C"
			}
			resources := slices.Clone(opts.Resources[c.ID])
			sort.Strings(resources)
			out = append(out, ScheduledCompilerCase{CaseID: c.ID, Repeat: repeat, Shard: shard, Shards: opts.Shards, Seed: opts.Seed, RandomOrder: opts.RandomOrder, Environment: env, Resources: resources})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if opts.RandomOrder {
			a := sha256.Sum256([]byte(strconv.FormatUint(opts.Seed, 10) + "\x00" + out[i].CaseID + "\x00" + strconv.Itoa(out[i].Repeat)))
			b := sha256.Sum256([]byte(strconv.FormatUint(opts.Seed, 10) + "\x00" + out[j].CaseID + "\x00" + strconv.Itoa(out[j].Repeat)))
			if a != b {
				return string(a[:]) < string(b[:])
			}
		}
		if out[i].CaseID == out[j].CaseID {
			return out[i].Repeat < out[j].Repeat
		}
		return out[i].CaseID < out[j].CaseID
	})
	return out, nil
}

// RunIsolatedCompilerSuite allocates new per-repeat and per-matrix-cell output
// directories and acquires only each case's declared OS resource locks. Separate
// workers/processes coordinate by sharing lockRoot; unrelated resources remain
// independently runnable. It never calls Chdir/Setenv or inherits process inputs.
// Work roots and retention are caller-owned; concrete sources are captured for
// replay, while seeds/configuration remain in detached run records.
// Rules: rules/compiler/compiler_testing.md §§37–43,53.
func RunIsolatedCompilerSuite(ctx context.Context, fixtures fs.FS, suite CompilerSuite, opts CompilerScheduleOptions, workRoot, lockRoot string, observe func(context.Context, CompilerInvocation) (CompilerObservation, error)) ([]IsolatedCompilerRun, error) {
	if ctx == nil || observe == nil || fixtures == nil || !filepath.IsAbs(workRoot) || !filepath.IsAbs(lockRoot) {
		return nil, fmt.Errorf("isolated run needs explicit roots, context, fixtures and observer")
	}
	if _, ok := ctx.Deadline(); !ok {
		return nil, fmt.Errorf("isolated run requires an execution deadline")
	}
	schedule, err := PlanCompilerSchedule(suite, opts)
	if err != nil {
		return nil, err
	}
	encoded, err := EncodeCompilerSuite(suite)
	if err != nil {
		return nil, err
	}
	snapshot, err := DecodeCompilerSuite(strings.NewReader(string(encoded)))
	if err != nil {
		return nil, err
	}
	out := []IsolatedCompilerRun{}
	for _, job := range schedule {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		release, err := lockCompilerResources(ctx, lockRoot, job.Resources)
		if err != nil {
			return out, err
		}
		run, err := runIsolatedCompilerCase(ctx, fixtures, snapshot, job, workRoot, observe)
		release()
		if err != nil {
			return out, err
		}
		out = append(out, run)
	}
	return out, nil
}

// runIsolatedCompilerCase scopes all temporary files to one scheduled case and
// gives each concrete cell a separate current directory, temp root and input copy.
// Rules: rules/compiler/compiler_testing.md §§37–40,43.
func runIsolatedCompilerCase(ctx context.Context, fixtures fs.FS, suite CompilerSuite, job ScheduledCompilerCase, root string, observe func(context.Context, CompilerInvocation) (CompilerObservation, error)) (IsolatedCompilerRun, error) {
	digest := sha256.Sum256([]byte(job.CaseID))
	dir, err := os.MkdirTemp(root, hex.EncodeToString(digest[:8])+"-")
	if err != nil {
		return IsolatedCompilerRun{}, err
	}
	result := IsolatedCompilerRun{Schedule: job, WorkDirectory: dir}
	results, err := RunCompilerSuite(ctx, fixtures, suite, []string{job.CaseID}, func(ctx context.Context, input CompilerInvocation) (CompilerObservation, error) {
		cellDir, err := os.MkdirTemp(dir, input.Cell.ID[:16]+"-")
		if err != nil {
			return CompilerObservation{}, err
		}
		if err := os.WriteFile(filepath.Join(cellDir, "input.fixture"), input.Source, 0600); err != nil {
			return CompilerObservation{}, err
		}
		input.WorkDirectory = cellDir
		input.Environment = maps.Clone(job.Environment)
		input.Seed = job.Seed
		input.Repeat = job.Repeat
		for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
			input.Environment[key] = cellDir
		}
		return observe(ctx, input)
	})
	result.Results = results
	return result, err
}

// lockCompilerResources sorts resource identities to avoid lock-order inversion.
// Kernel-backed file locks release on process death; existing lock files are not
// stale ownership. Failed/cancelled acquisition releases every acquired resource.
// Rules: rules/compiler/compiler_testing.md §§38,43(5)–(6).
func lockCompilerResources(ctx context.Context, root string, resources []string) (func(), error) {
	locks := []*flock.Flock{}
	release := func() {
		for index := len(locks) - 1; index >= 0; index-- {
			_ = locks[index].Unlock()
		}
	}
	ordered := slices.Clone(resources)
	sort.Strings(ordered)
	for _, resource := range ordered {
		digest := sha256.Sum256([]byte(resource))
		lock := flock.New(filepath.Join(root, hex.EncodeToString(digest[:])+".lock"), flock.SetPermissions(0600))
		acquired, err := lock.TryLockContext(ctx, 10*time.Millisecond)
		if err != nil || !acquired {
			release()
			if err == nil {
				err = fmt.Errorf("resource acquisition did not complete")
			}
			return nil, err
		}
		locks = append(locks, lock)
	}
	return release, nil
}

// CompilerCommand creates an explicit subprocess without process-global cwd/env
// mutation or undeclared environment inheritance. Tool paths must already be
// resolved by the caller's toolchain; this helper does not guess host tools.
// Rules: rules/compiler/compiler_testing.md §§37–38,43,61.
func CompilerCommand(ctx context.Context, input CompilerInvocation, tool string, args ...string) (*exec.Cmd, error) {
	if ctx == nil || !filepath.IsAbs(tool) || !filepath.IsAbs(input.WorkDirectory) {
		return nil, fmt.Errorf("compiler subprocess needs explicit tool and isolated directory")
	}
	if _, ok := ctx.Deadline(); !ok {
		return nil, fmt.Errorf("compiler subprocess needs deadline")
	}
	command := exec.CommandContext(ctx, tool, args...)
	command.Dir = input.WorkDirectory
	command.Env = []string{}
	keys := make([]string, 0, len(input.Environment))
	for key, value := range input.Environment {
		if !compilerEnvironmentName(key) || strings.ContainsRune(value, 0) {
			return nil, fmt.Errorf("invalid subprocess environment")
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		command.Env = append(command.Env, key+"="+input.Environment[key])
	}
	command.WaitDelay = time.Second
	return command, nil
}

// compilerEnvironmentName excludes ambiguous environment serialization syntax.
// Rules: rules/compiler/compiler_testing.md §§37,43.
func compilerEnvironmentName(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		if !(r == '_' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || i > 0 && r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}
