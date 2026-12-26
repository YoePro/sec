package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"sec/internal/testsupport"
)

// TestWallClockReadsRunNatively replaces the process's system clock with a
// fixed sequence of times and compares each datetime.Now, date.Today and
// time.Now with Go's calendar: instants around the epoch, midnight, leap days
// and far dates. Every evaluation takes the next time of the sequence, also
// one whose value is discarded, so no read is merged, moved or removed.
//
// Rules:
//   - rules/types/temporal.md — §§ 2, 3
//   - rules/compiler/compiler_known_members.md — § 17
func TestWallClockReadsRunNatively(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the hosted provider runs linux/amd64 artifacts here")
	}
	instants := []time.Time{
		time.Unix(0, 0), time.Unix(0, 999_999_999), time.Unix(86399, 999_999_999), time.Unix(86400, 0),
		time.Unix(-1, 0), time.Unix(-1, 999_999_999), time.Unix(-86400, 0), time.Unix(-86401, 5),
		time.Date(2024, 2, 29, 23, 59, 59, 123_456_789, time.UTC),
		time.Date(2026, 12, 26, 12, 0, 0, 1, time.UTC),
		time.Date(1900, 3, 1, 0, 0, 1, 0, time.UTC),
		time.Date(9999, 12, 31, 23, 59, 59, 999_999_999, time.UTC),
	}
	var sequence, body strings.Builder
	status := 1
	expect := func(at time.Time) (int64, int64) {
		at = at.UTC()
		midnight := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, time.UTC)
		fmt.Fprintf(&sequence, "{%dLL, %dL},", at.Unix(), at.Nanosecond())
		return midnight.Unix() / 86400, int64(at.Hour())*3_600_000_000_000 + int64(at.Minute())*60_000_000_000 + int64(at.Second())*1_000_000_000 + int64(at.Nanosecond())
	}
	check := func(format string, values ...any) {
		fmt.Fprintf(&body, "    if "+format+" {\n        return %d\n    }\n", append(values, status)...)
		status++
	}
	for _, instant := range instants {
		days, nanoseconds := expect(instant)
		check("!atMoment(datetime.Now, int32(%d), %du)", days, nanoseconds)
		days, _ = expect(instant)
		check("dayOf(date.Today) != int32(%d)", days)
		expect(instant.Add(time.Hour))
		body.WriteString("    discard datetime.Now\n")
		_, nanoseconds = expect(instant)
		check("nanosecondOf(time.Now) != uint64(%du)", nanoseconds)
	}
	program := `module main

fn atMoment(now: datetime, day: int32, nanosecond: uint64) bool {
    let mut value := now
    unsafe {
        let base := uint(value.Ptr)
        return RawPtr[int32](base).Read() == day && RawPtr[uint64](base + 8u).Read() == nanosecond
    }
}

fn dayOf(today: date) int32 {
    let mut value := today
    unsafe {
        return RawPtr[int32](uint(value.Ptr)).Read()
    }
}

fn nanosecondOf(now: time) uint64 {
    let mut value := now
    unsafe {
        return RawPtr[uint64](uint(value.Ptr)).Read()
    }
}

fn main() int {
` + body.String() + "    return 0\n}\n"

	dir := t.TempDir()
	shim := filepath.Join(dir, "clock.c")
	shimSource := "#include <time.h>\nstatic const struct timespec at[] = {" + sequence.String() + "};\nstatic unsigned next;\n" +
		"int clock_gettime(clockid_t clock, struct timespec *out) {\n" +
		"  if (clock != CLOCK_REALTIME || next == sizeof at / sizeof *at) return -1;\n  *out = at[next++];\n  return 0;\n}\n"
	source, binary, library := filepath.Join(dir, "app.sec"), filepath.Join(dir, "app"), filepath.Join(dir, "clock.so")
	for path, text := range map[string]string{shim: shimSource, source: program} {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("clang", "-shared", "-fPIC", "-o", library, shim).CombinedOutput(); err != nil {
		t.Skipf("clock shim unavailable: %v %s", err, out)
	}
	if _, stderr, code := runCLIForDiagnostics(t, "build", source, "-o", binary); code != 0 {
		t.Fatalf("build: %d %s", code, stderr)
	}
	run := func(library string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		command := exec.CommandContext(ctx, binary)
		command.Env = append(os.Environ(), "LD_PRELOAD="+library)
		return command.Run()
	}
	if err := run(library); err != nil {
		t.Fatalf("clock reads: %v (the status is the failed check)", err)
	}
	// Without the shim the real clock does not show the epoch.
	var exit *exec.ExitError
	if err := run(""); !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("real clock: %v, want status 1", err)
	}
}

// TestWallClockNeedsTargetCapability rejects a reachable current-time read on
// a target without a wall clock and accepts temporal values and unreachable
// reads there.
//
// Rules:
//   - rules/platform/platform_model.md — § 14.1
//   - rules/types/temporal.md — § 3
func TestWallClockNeedsTargetCapability(t *testing.T) {
	const read = "fn today() date {\n    return date.Today\n}\n\n"
	const noread = "fn same(day: date) date {\n    return day\n}\n\n"
	for _, test := range []struct {
		name, source, target string
		rejected             bool
	}{
		{"hosted read", "module main\n\n" + read + "fn main() int {\n    discard today()\n    return 0\n}\n", "linux-amd64", false},
		{"freestanding read", "module main\n\n" + read + "fn main() int {\n    discard today()\n    return 0\n}\n", "baremetal-cortex-m3", true},
		{"freestanding unreachable read", "module main\n\n" + read + "fn main() int {\n    return 0\n}\n", "baremetal-cortex-m3", false},
		{"freestanding values", "module main\n\n" + noread + "fn main() int {\n    return 0\n}\n", "baremetal-cortex-m3", false},
	} {
		source := filepath.Join(t.TempDir(), "app.sec")
		if err := os.WriteFile(source, []byte(test.source), 0o644); err != nil {
			t.Fatal(err)
		}
		_, stderr, code := runCLIForDiagnostics(t, "check", source, "--target", test.target)
		if rejected := strings.Contains(stderr, "S1318") && strings.Contains(stderr, "app.sec:4:"); rejected != test.rejected || (code != 0) != test.rejected {
			t.Errorf("%s: code %d stderr %s", test.name, code, stderr)
		}
	}
}
