package main

import (
	"context"
	"debug/elf"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"sec/internal/layout"
	platformtarget "sec/internal/platform/target"
	"sec/internal/testsupport"
)

// heapRecorder sits below the program in place of the C allocator. It checks
// every block against the record: its alignment, that it is given back exactly
// once by its own base address, and that nothing of size zero is asked for. It
// refuses allocation number SEC_HEAP_REFUSE.
const heapRecorder = `#define _GNU_SOURCE
#include <dlfcn.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <gnu/libc-version.h>
enum { LIMIT = 4096 };
static void *live[LIMIT];
static int on, count, held, misaligned, unknown, empty, other, refused, refuse;
void *malloc(size_t n) {
  static void *(*real)(size_t);
  if (!real) real = dlsym(RTLD_NEXT, "malloc");
  if (!on) return real(n);
  count++;
  if (n == 0) empty++;
  void *p = count == refuse ? NULL : real(n);
  if (!p) { refused++; return p; }
  if ((uintptr_t)p % HEAP_ALIGNMENT) misaligned++;
  for (int i = 0; i < LIMIT; i++) if (!live[i]) { live[i] = p; held++; return p; }
  abort();
}
void free(void *p) {
  static void (*real)(void *);
  if (!real) real = dlsym(RTLD_NEXT, "free");
  if (on) {
    int known = 0;
    for (int i = 0; i < LIMIT && p; i++) if (live[i] == p) { live[i] = NULL; held--; known = 1; break; }
    if (!known) { unknown++; return; }
  }
  real(p);
}
#define OTHER(type, name, parameters, arguments) \
  type name parameters { static type (*real) parameters; if (!real) real = dlsym(RTLD_NEXT, #name); if (on) other++; return real arguments; }
OTHER(void *, realloc, (void *p, size_t n), (p, n))
OTHER(void *, aligned_alloc, (size_t a, size_t n), (a, n))
OTHER(int, posix_memalign, (void **p, size_t a, size_t n), (p, a, n))
__attribute__((constructor)) static void start(void) {
  const char *number = getenv("SEC_HEAP_REFUSE");
  refuse = number ? atoi(number) : 0;
  on = 1;
}
__attribute__((destructor)) static void stop(void) {
  on = 0;
  dprintf(2, "%s %d %d %d %d %d %d %d\n", gnu_get_libc_version(), count, held, misaligned, unknown, empty, other, refused);
}
`

// heapRecord is what the recorder saw of one run.
type heapRecord struct {
	runtime                                                           string
	status                                                            int
	count, held, misaligned, unknown, empty, otherFunctions, refusals int
}

// TestSystemHeapQualification is the evidence behind the linux-amd64 record of
// sec.system-heap.v1, on the target itself: the program links with the library
// that the record names, every block has the claimed alignment and goes back
// exactly once through its own base, empty values ask for nothing, sizes around
// the allocator's limits work, an extent without a representation and one that
// the heap cannot give are told apart, and refusing any one allocation gives
// OutOfMemory with everything earlier released. The record names this test and
// its version, so a change of what is checked needs a new record.
// Rules: rules/platform/target_profiles.md — § 41A(2), (4)-(7), (9).
func TestSystemHeapQualification(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang unavailable")
	}
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the record is qualified on linux-amd64 only")
	}
	definition, _ := platformtarget.Find(platformtarget.Target{OS: "linux", Arch: "amd64"})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	heap := plan.Heap
	if heap.Contract != layout.SystemHeapContract || !strings.HasPrefix(heap.Qualification, t.Name()+"/2 ") {
		t.Fatalf("the plan uses %q, qualified by %q", heap.Identity(), heap.Qualification)
	}
	recorder, program := buildHeapRecorder(t, clang, heap.BlockAlignment), filepath.Join(t.TempDir(), "program")
	if _, stderr, code := runCLIForDiagnostics(t, "build", "../../testdata/build/native/system-heap/main.sec", "-o", program); code != 0 {
		t.Fatalf("build: %d\n%s", code, stderr)
	}
	image, err := elf.Open(program)
	if err != nil {
		t.Fatal(err)
	}
	defer image.Close()
	libraries, _ := image.ImportedLibraries()
	symbols, _ := image.ImportedSymbols()
	imported := map[string]string{}
	for _, symbol := range symbols {
		imported[symbol.Name] = symbol.Library
	}
	if !slices.Contains(libraries, heap.Library) || imported[heap.Allocate] != heap.Library || imported[heap.Release] != heap.Library {
		t.Fatalf("the program takes %v from %v, want %s and %s of %s", imported, libraries, heap.Allocate, heap.Release, heap.Library)
	}
	run := func(refuse int) heapRecord { return runWithHeapRecorder(t, program, recorder, refuse) }
	// The one refusal of the undisturbed run is the extent that no heap has.
	all := run(0)
	all.requireClean(t, "all allocations")
	if all.status != 0 || all.refusals != 1 || all.count < 19 {
		t.Fatalf("status %d names the failing case: %+v", all.status, all)
	}
	var major, minor, sinceMajor, sinceMinor int
	fmt.Sscanf(all.runtime, "%d.%d", &major, &minor)
	fmt.Sscanf(heap.RuntimeSince, "%d.%d", &sinceMajor, &sinceMinor)
	if major < sinceMajor || major == sinceMajor && minor < sinceMinor {
		t.Errorf("glibc %s is older than the record's %s", all.runtime, heap.RuntimeSince)
	}
	for refuse := 1; refuse < all.count; refuse++ {
		seen := run(refuse)
		seen.requireClean(t, fmt.Sprintf("refusing %d", refuse))
		if seen.status != 100 || seen.count != refuse {
			t.Errorf("refusing %d of %d: %+v", refuse, all.count, seen)
		}
	}
}

// TestEveryAllocationMayBeRefused runs a program that allocates in every way the
// language has, on a heap that the test supplies, and refuses each of its
// allocations in turn. The refusal arrives as the operation's own error,
// nothing is asked for after it, every earlier block goes back once, and the
// program itself counts that every value with a custom free was ended.
// Rules: rules/platform/target_profiles.md — § 41A(5)-(7), (10);
// rules/memory/allocation.md — §§ 10(7), 26.
func TestEveryAllocationMayBeRefused(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang unavailable")
	}
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the recorder runs on linux-amd64")
	}
	recorder, program := buildHeapRecorder(t, clang, 16), filepath.Join(t.TempDir(), "program")
	if _, stderr, code := runCLIWithTestHeap(t, "linux-amd64", "build", "../../testdata/build/native/allocation_failures/main.sec", "-o", program); code != 0 {
		t.Fatalf("build: %d\n%s", code, stderr)
	}
	all := runWithHeapRecorder(t, program, recorder, 0)
	all.requireClean(t, "all allocations")
	if all.status != 0 || all.refusals != 0 || all.count < 15 {
		t.Fatalf("status %d names the failing case: %+v", all.status, all)
	}
	for refuse := 1; refuse <= all.count; refuse++ {
		seen := runWithHeapRecorder(t, program, recorder, refuse)
		seen.requireClean(t, fmt.Sprintf("refusing %d", refuse))
		if seen.status != 100 || seen.count != refuse {
			t.Errorf("refusing %d of %d: %+v", refuse, all.count, seen)
		}
	}
}

// buildHeapRecorder builds the library that is loaded below a program. It
// counts a block that is not aligned to alignment bytes.
// Rules: rules/platform/target_profiles.md — § 41A(9)-(10).
func buildHeapRecorder(t *testing.T, clang string, alignment uint64) string {
	t.Helper()
	directory := t.TempDir()
	source, recorder := filepath.Join(directory, "recorder.c"), filepath.Join(directory, "recorder.so")
	if err := os.WriteFile(source, []byte(heapRecorder), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(clang, "-shared", "-fPIC", fmt.Sprintf("-DHEAP_ALIGNMENT=%d", alignment), "-o", recorder, source).CombinedOutput(); err != nil {
		t.Fatalf("recorder: %v\n%s", err, out)
	}
	return recorder
}

// runWithHeapRecorder runs the program and refuses one allocation, counted from
// 1; 0 refuses none.
// Rules: rules/platform/target_profiles.md — § 41A(9)-(10).
func runWithHeapRecorder(t *testing.T, program, recorder string, refuse int) heapRecord {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, program)
	command.Env = append(os.Environ(), "LD_PRELOAD="+recorder, fmt.Sprintf("SEC_HEAP_REFUSE=%d", refuse))
	out, _ := command.CombinedOutput()
	seen := heapRecord{status: command.ProcessState.ExitCode()}
	if _, err := fmt.Sscan(string(out), &seen.runtime, &seen.count, &seen.held, &seen.misaligned, &seen.unknown, &seen.empty, &seen.otherFunctions, &seen.refusals); err != nil {
		t.Fatalf("refusing %d: status %d, %v\n%s", refuse, seen.status, err, out)
	}
	return seen
}

// requireClean checks that every block went back once, and that no other
// function of the heap was used.
// Rules: rules/platform/target_profiles.md — § 41A(5)-(6).
func (seen heapRecord) requireClean(t *testing.T, name string) {
	t.Helper()
	if seen.held != 0 || seen.misaligned != 0 || seen.unknown != 0 || seen.empty != 0 || seen.otherFunctions != 0 {
		t.Errorf("%s: %+v", name, seen)
	}
}
