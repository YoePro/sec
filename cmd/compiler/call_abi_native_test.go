package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// callTransportDriver calls each function of testdata/build/native/
// call_transport.sec from C, with C's own declarations of the same layouts.
const callTransportDriver = `
#include <stdint.h>
struct Pair { int64_t a, b; };
struct Mixed { int32_t a; double b; };
struct Three { uint8_t a, b, c; };
struct Big { int64_t a, b, c; };
struct Floats { float a, b, c; };
struct Pair SWAP(struct Pair);
struct Mixed MIX(struct Mixed, int32_t);
struct Three THREE(struct Three);
struct Big GROW(struct Big, int64_t);
struct Floats FLOATS(struct Floats);
int64_t PRESSURE(int64_t, int64_t, int64_t, int64_t, int64_t, struct Pair, int64_t, struct Pair);
int main(void) {
	struct Pair s = SWAP((struct Pair){1, 2});
	if (s.a != 2 || s.b != 1) return 1;
	struct Mixed m = MIX((struct Mixed){5, 1.5}, -3);
	if (m.a != 2 || m.b != 3.0) return 2;
	struct Three t = THREE((struct Three){1, 2, 3});
	if (t.a != 3 || t.b != 1 || t.c != 2) return 3;
	struct Big big = {1, 2, 3}, g = GROW(big, 10);
	if (g.a != 11 || g.b != 12 || g.c != 13 || big.a != 1) return 4;
	struct Floats f = FLOATS((struct Floats){1, 2, 3});
	if (f.a != 3 || f.b != 1 || f.c != 2) return 5;
	if (PRESSURE(1, 2, 3, 4, 5, (struct Pair){6, 7}, 8, (struct Pair){9, 10}) != 385) return 6;
	return 0;
}
`

// A C object compiled by the platform's C compiler and the Sec object agree
// on every register, stack slot and hidden return pointer. The Sec symbols
// are private names of one module; the test maps them, no C export exists.
// Rules: rules/platform/abi.md — §§ 10-14, 21; package25 § 48.
func TestCallTransportMatchesHostCCompiler(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang unavailable")
	}
	source := "../../testdata/build/native/call_transport.sec"
	text, stderr, code := runCLIForDiagnostics(t, "emit-llvm", source, "-o", "-")
	if code != 0 {
		t.Fatalf("emit-llvm: %d %s", code, stderr)
	}
	dir := t.TempDir()
	ir, driver, program := filepath.Join(dir, "sec.ll"), filepath.Join(dir, "driver.c"), filepath.Join(dir, "program")
	// The driver owns main.
	text = strings.ReplaceAll(text, "@main()", "@sec_entry()")
	if err := os.WriteFile(ir, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(driver, []byte(callTransportDriver), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"-Wno-override-module", "-O1", ir, driver, "-o", program}
	for index, name := range []string{"SWAP", "MIX", "THREE", "GROW", "FLOATS", "PRESSURE"} {
		args = append(args, fmt.Sprintf("-D%s=sec_fn_%d", name, index))
	}
	if output, err := exec.Command(clang, args...).CombinedOutput(); err != nil {
		t.Fatalf("clang: %v\n%s", err, output)
	}
	if output, err := exec.Command(program).CombinedOutput(); err != nil {
		t.Fatalf("a C caller and a Sec callee disagree: %v %s", err, output)
	}
}

// Every target with a native track gets the transport of its own C model.
// Rules: rules/platform/abi.md — §§ 10-14; package25 §§ 46, 51.
func TestCallTransportPerTarget(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	for target, want := range map[string][]string{
		"linux-amd64": {
			`define hidden \{ i64, i64 \} @sec_fn_0\(i64 %0, i64 %1\)`,
			`define hidden \{ i64, double \} @sec_fn_1\(i64 %0, double %1, i32 %2\)`,
			`define hidden void @sec_fn_3\(ptr noalias sret\(\{ i64, i64, i64 \}\) align 8 %0, ptr byval\(\{ i64, i64, i64 \}\) align 8 %1, i64 %2\)`,
			`call void @sec_fn_3\(ptr sret\(\{ i64, i64, i64 \}\) align 8 %\d+, ptr byval\(\{ i64, i64, i64 \}\) align 8 %\d+, i64 10\)`,
			`define hidden \{ double, float \} @sec_fn_4\(double %0, float %1\)`,
		},
		"linux-arm64": {
			`define hidden \[2 x i64\] @sec_fn_0\(\[2 x i64\] %0\)`,
			`define hidden void @sec_fn_3\(ptr noalias sret\(\{ i64, i64, i64 \}\) align 8 %0, ptr align 8 %1, i64 %2\)`,
			`define hidden \[3 x float\] @sec_fn_4\(\[3 x float\] %0\)`,
		},
		"linux-armv7": {
			`define hidden void @sec_fn_0\(ptr noalias sret\(\{ i64, i64 \}\) align 8 %0, i64 %1, i64 %2\)`,
			`define hidden i32 @sec_fn_2\(i32 %0\)`,
			`define hidden \[3 x float\] @sec_fn_4\(\[3 x float\] %0\)`,
		},
	} {
		t.Run(target, func(t *testing.T) {
			text, stderr, code := runCLIForDiagnostics(t, "emit-llvm", "../../testdata/build/native/call_transport.sec", "--target", target, "-o", "-")
			if code != 0 {
				t.Fatalf("emit-llvm: %d %s", code, stderr)
			}
			for _, pattern := range want {
				if !regexp.MustCompile(pattern).MatchString(text) {
					t.Errorf("%s lacks %s", target, pattern)
				}
			}
		})
	}
}

// Structures cross a module boundary through one contract that both objects
// were compiled with.
// Rules: rules/platform/abi.md — §§ 31, 35-37; rules/compiler/linking.md — §§ 15, 18.
func TestStructuresCrossModulesByValue(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	dir := t.TempDir()
	for path, text := range map[string]string{
		".sec/sec.toml": projectMoveManifest,
		"geo/geo.sec": "module geo\n\ntype Point struct {\n    X: int64,\n    Y: float64,\n}\n\ntype Box struct {\n    A: int64,\n    B: int64,\n    C: int64,\n}\n\n" +
			"fn Move(p: Point, by: int64) Point {\n    return Point{ X: p.X + by, Y: p.Y * 2.0 }\n}\n\n" +
			"fn Turn(b: Box) Box {\n    return Box{ A: b.C, B: b.A, C: b.B }\n}\n",
		"main.sec": "module main\n\nimport \"geo\"\n\nfn main() int {\n    let p := geo.Move(geo.Point{ X: 40, Y: 1.5 }, 2)\n    let b := geo.Turn(geo.Box{ A: 1, B: 2, C: 3 })\n" +
			"    if p.X != 42 || p.Y != 3.0 {\n        return 1\n    }\n    if b.A != 3 || b.B != 1 || b.C != 2 {\n        return 2\n    }\n    return 0\n}\n",
	} {
		full := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	program := filepath.Join(dir, "program")
	if _, stderr, code := runCLIForDiagnostics(t, "build", filepath.Join(dir, "main.sec"), "-o", program); code != 0 {
		t.Fatalf("build: %d %s", code, stderr)
	}
	if output, err := exec.Command(program).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, output)
	}
}
