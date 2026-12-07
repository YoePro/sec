package testsupport

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"crypto/sha256"
	"encoding/hex"
	"github.com/gofrs/flock"
)

func TestCompilerIsolatedProcessFixture(t *testing.T) {
	if len(os.Args) < 2 || os.Args[len(os.Args)-1] != "isolated-process-fixture" {
		return
	}
	cwd, err := os.Getwd()
	if err != nil {
		os.Exit(1)
	}
	if os.Getenv("DECLARED") != "visible" || os.Getenv("UNDECLARED_COMPILER_INPUT") != "" || os.Getenv("TMPDIR") != cwd || os.Getenv("LC_ALL") != "C" {
		os.Exit(2)
	}
	input, err := os.ReadFile("input.fixture")
	if err != nil || string(input) != "concrete input" {
		os.Exit(3)
	}
	if err := os.WriteFile("output.txt", []byte("isolated"), 0600); err != nil {
		os.Exit(4)
	}
	os.Exit(0)
}

func TestCompilerIsolationActualProcessReplay(t *testing.T) {
	t.Setenv("UNDECLARED_COMPILER_INPUT", "must-not-leak")
	original, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	suite := compilerSuiteForTest()
	suite.Cases[0].Expect.Required[0].Value = "isolated"
	opts := CompilerScheduleOptions{Shards: 1, Repeat: 2, RandomOrder: true, Seed: 42, Environment: map[string]string{"DECLARED": "visible"}, Resources: map[string][]string{"case-1": {"compiler-fixture"}}}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	dirs := map[string]bool{}
	runs, err := RunIsolatedCompilerSuite(ctx, fstest.MapFS{"input.txt": {Data: []byte("concrete input")}}, suite, opts, t.TempDir(), t.TempDir(), func(ctx context.Context, input CompilerInvocation) (CompilerObservation, error) {
		if dirs[input.WorkDirectory] || input.Seed != 42 || input.Repeat < 1 {
			return CompilerObservation{}, fmt.Errorf("shared work directory or lost replay context")
		}
		dirs[input.WorkDirectory] = true
		cmd, err := CompilerCommand(ctx, input, executable, "-test.run=^TestCompilerIsolatedProcessFixture$", "--", "isolated-process-fixture")
		if err != nil {
			return CompilerObservation{}, err
		}
		if data, err := cmd.CombinedOutput(); err != nil {
			return CompilerObservation{}, fmt.Errorf("isolated process: %w (%s)", err, data)
		}
		actual, err := os.ReadFile(filepath.Join(input.WorkDirectory, "output.txt"))
		if err != nil {
			return CompilerObservation{}, err
		}
		return CompilerObservation{Completed: true, Facts: []CompilerFact{{Kind: "value", Value: string(actual)}}, Artifacts: map[string][]byte{"output.txt": actual}}, nil
	})
	if err != nil || len(runs) != 2 || len(dirs) != 2 {
		t.Fatal(runs, err)
	}
	for _, run := range runs {
		if RequireCompilerSuitePass(suite, nil, run.Results) != nil || run.Schedule.Seed != 42 {
			t.Fatal(run)
		}
	}
	after, err := os.Getwd()
	if err != nil || after != original || os.Getenv("UNDECLARED_COMPILER_INPUT") != "must-not-leak" {
		t.Fatal("global environment/cwd changed", err)
	}
}

func TestCompilerScheduleShardsAndOrder(t *testing.T) {
	suite := compilerSuiteForTest()
	for _, id := range []string{"case-2", "case-3", "case-4", "case-5", "case-6"} {
		c := suite.Cases[0]
		c.ID = id
		suite.Cases = append(suite.Cases, c)
	}
	opts := CompilerScheduleOptions{Shards: 3, Repeat: 2, RandomOrder: true, Seed: 123, Environment: map[string]string{"DECLARED": "value"}}
	memberships := map[string]int{}
	for shard := 0; shard < 3; shard++ {
		opts.Shard = shard
		jobs, err := PlanCompilerSchedule(suite, opts)
		if err != nil {
			t.Fatal(err)
		}
		again, err := PlanCompilerSchedule(suite, opts)
		if err != nil || !reflect.DeepEqual(jobs, again) {
			t.Fatal("seed not reproducible", err)
		}
		for _, job := range jobs {
			memberships[job.CaseID]++
			if job.Shard != shard || job.Seed != 123 {
				t.Fatal(job)
			}
		}
		slices.Reverse(suite.Cases)
		permuted, err := PlanCompilerSchedule(suite, opts)
		if err != nil || !reflect.DeepEqual(jobs, permuted) {
			t.Fatal("input ordering changed schedule", err)
		}
	}
	if len(memberships) != 6 {
		t.Fatal("shards lost cases", memberships)
	}
	for _, count := range memberships {
		if count != 2 {
			t.Fatal("shards duplicated repeats", memberships)
		}
	}
	opts.Shards = 1
	opts.Shard = 0
	first, _ := PlanCompilerSchedule(suite, opts)
	opts.Seed = 456
	second, _ := PlanCompilerSchedule(suite, opts)
	same := true
	for i := range first {
		same = same && first[i].CaseID == second[i].CaseID && first[i].Repeat == second[i].Repeat
	}
	if same {
		t.Fatal("different effective seeds did not exercise order variation")
	}
	first[0].Environment["DECLARED"] = "mutated"
	if opts.Environment["DECLARED"] != "value" {
		t.Fatal("schedule aliases declared inputs")
	}
}

func TestCompilerResourceLockProcessFixture(t *testing.T) {
	if len(os.Args) < 3 || os.Args[len(os.Args)-2] != "resource-lock-fixture" {
		return
	}
	root := os.Args[len(os.Args)-1]
	digest := sha256.Sum256([]byte("shared-device"))
	probe := flock.New(filepath.Join(root, hex.EncodeToString(digest[:])+".lock"))
	acquired, err := probe.TryLock()
	if err != nil || acquired {
		os.Exit(2)
	}
	fmt.Println("blocked")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	release, err := lockCompilerResources(ctx, root, []string{"shared-device"})
	if err != nil {
		os.Exit(3)
	}
	defer release()
	fmt.Println("acquired")
}

func TestCompilerResourceLocksAcrossProcesses(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	root := t.TempDir()
	release, err := lockCompilerResources(ctx, root, []string{"shared-device"})
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	unrelated, err := lockCompilerResources(ctx, root, []string{"independent-device"})
	if err != nil {
		t.Fatal("unrelated resources globally serialized", err)
	}
	unrelated()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, executable, "-test.run=^TestCompilerResourceLockProcessFixture$", "--", "resource-lock-fixture", root)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(stdout)
	line, err := reader.ReadString('\n')
	if err != nil || strings.TrimSpace(line) != "blocked" {
		t.Fatal("child did not observe actual shared lock", line, err)
	}
	release()
	line, err = reader.ReadString('\n')
	if err != nil || strings.TrimSpace(line) != "acquired" {
		t.Fatal("resource did not become available", line, err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
}

func TestCompilerIsolationInvalidConfiguration(t *testing.T) {
	for _, opts := range []CompilerScheduleOptions{{Shards: 0, Repeat: 1}, {Shards: 1, Shard: 1, Repeat: 1}, {Shards: 1, Repeat: 0}, {Shards: 1, Repeat: 1, Resources: map[string][]string{"unknown": {"device"}}}, {Shards: 1, Repeat: 1, Resources: map[string][]string{"case-1": {"device", "device"}}}, {Shards: 1, Repeat: 1, Environment: map[string]string{"TMPDIR": "override"}}, {Shards: 1, Repeat: 1, Environment: map[string]string{"BAD=NAME": "x"}}} {
		if _, err := PlanCompilerSchedule(compilerSuiteForTest(), opts); err == nil {
			t.Fatal("invalid schedule admitted", opts)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	release, err := lockCompilerResources(ctx, t.TempDir(), []string{"device"})
	if err == nil {
		release()
		t.Fatal("cancelled lock acquisition succeeded")
	}
	if _, err := CompilerCommand(context.Background(), CompilerInvocation{}, "relative-tool"); err == nil {
		t.Fatal("implicit tool/environment accepted")
	}
}
