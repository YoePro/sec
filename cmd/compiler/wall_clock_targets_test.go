package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"sec/internal/mlir"
	"sec/internal/testsupport"
)

// TestWallClockOfOtherSystems lowers a clock read for each hosted system whose
// record differs from 64-bit Linux and runs the result here against a C function
// of that system's name and record: days before the epoch round toward negative
// infinity, and Windows counts 100 ns units since 1601.
//
// Rules:
//   - rules/types/temporal.md — §§ 2, 3
//   - rules/platform/platform_model.md — §§ 14.1, 15
func TestWallClockOfOtherSystems(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the lowered helpers run on linux/amd64 here")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	const narrow = "struct record { long long seconds; int nanoseconds, padding; };\nint NAME(int clock, struct record *out) {\n    if (clock) return -1;\n    out->seconds = seconds;\n    out->nanoseconds = (int)nanoseconds;\n    out->padding = -1;\n    return 0;\n}\n"
	const wide = "struct record { long long seconds, nanoseconds; };\nint NAME(int clock, struct record *out) {\n    if (clock) return -1;\n    out->seconds = seconds;\n    out->nanoseconds = nanoseconds;\n    return 0;\n}\n"
	const ticks = "struct record { unsigned low, high; };\nvoid NAME(struct record *out) {\n    unsigned long long at = (unsigned long long)(seconds + 11644473600LL) * 10000000ULL + nanoseconds / 100;\n    out->low = (unsigned)at;\n    out->high = (unsigned)(at >> 32);\n}\n"
	toolchain := mlir.NewToolchain(filepath.Dir(tool))
	for _, system := range []struct {
		os, arch, symbol, record string
	}{
		{"windows", "amd64", "GetSystemTimePreciseAsFileTime", ticks},
		{"netbsd", "amd64", "__clock_gettime50", wide},
		{"linux", "armv7", "__clock_gettime64", narrow},
		{"freebsd", "armv7", "clock_gettime", narrow},
	} {
		t.Run(system.os+"-"+system.arch, func(t *testing.T) {
			dir := t.TempDir()
			file := func(name, text string) string {
				path := filepath.Join(dir, name)
				if text != "" {
					if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				return path
			}
			// The triple is this host's, which runs the helper; the system and
			// the architecture select the record.
			source := file("read.mlir", fmt.Sprintf(`module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "clock", sec.source_files = [], sec.target_os = %q, sec.target_arch = %q, sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @day() -> si32 {
    %%d, %%n = "sec.clock.read_utc"() : () -> (si32, ui64)
    return %%d : si32
  }
  func.func @nanosecond() -> ui64 {
    %%d, %%n = "sec.clock.read_utc"() : () -> (si32, ui64)
    return %%n : ui64
  }
}
`, system.os, system.arch))
			lowered, translated := file("lowered.mlir", ""), file("read.ll", "")
			if err := toolchain.LowerSecToLLVM(source, lowered, ""); err != nil {
				t.Fatal(err)
			}
			if err := toolchain.TranslateToLLVMIR(lowered, translated); err != nil {
				t.Fatal(err)
			}
			var checks strings.Builder
			for index, at := range []time.Time{
				time.Unix(0, 0), time.Unix(-1, 999_999_900), time.Unix(-86400, 0), time.Unix(-86401, 500),
				time.Date(1601, 1, 1, 0, 0, 0, 100, time.UTC), time.Date(2024, 2, 29, 23, 59, 59, 123_456_700, time.UTC),
				time.Date(2100, 1, 1, 12, 0, 0, 0, time.UTC),
			} {
				at = at.UTC()
				midnight := at.Truncate(24 * time.Hour)
				fmt.Fprintf(&checks, "    seconds = %dLL; nanoseconds = %dLL;\n    if (day() != %d || nanosecond() != %dULL) return %d;\n",
					at.Unix(), at.Nanosecond(), midnight.Unix()/86400, at.Sub(midnight).Nanoseconds(), index+1)
			}
			main := file("main.c", "static long long seconds, nanoseconds;\n"+strings.ReplaceAll(system.record, "NAME", system.symbol)+
				"int day(void);\nunsigned long long nanosecond(void);\nint main(void) {\n"+checks.String()+"    return 0;\n}\n")
			binary := file("check", "")
			if out, err := exec.Command("clang", "-Wno-override-module", "-o", binary, translated, main).CombinedOutput(); err != nil {
				t.Fatalf("clang: %v %s", err, out)
			}
			if out, err := exec.Command(binary).CombinedOutput(); err != nil {
				t.Fatalf("%v (the status is the failed instant) %s", err, out)
			}
		})
	}
}
