package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// The compiler reports each broken rule at its place in the template and
// writes no output.
// Rules: rules/platform/inline_assembly.md — §§ 18–20, 62–93, 123–124, 127.
func TestAsmContractCLI(t *testing.T) {
	artifact := filepath.Join(t.TempDir(), "program.ir")
	_, stderr, code := runCLIForDiagnostics(t, "emit-ir", "../../testdata/platform/asm_contract_invalid.sec", "--target", "linux-amd64", "-o", artifact, "--diagnostic-format=json")
	document := decodeOccurrenceDocument(t, stderr)
	var got []string
	for _, occurrence := range document.Occurrences {
		got = append(got, *occurrence.ID)
	}
	if want := "S1332 S1333 S1334 S1335 S1336 S1337"; code != 3 || strings.Join(got, " ") != want {
		t.Fatalf("%d %v\n%s", code, got, stderr)
	}
	if start := document.Occurrences[1].Primary.Span.Start; start.Line != 9 || start.Column != 24 {
		t.Fatalf("directive at %+v", start)
	}
	if _, err := os.Stat(artifact); !os.IsNotExist(err) {
		t.Fatalf("invalid asm produced an artifact: %v", err)
	}
}

// The assembler owns the instructions. Its errors come back at their lines in
// the template, in Sec terms.
// Rules: rules/platform/inline_assembly.md — §§ 123, 125, 127–128, 151.
func TestAsmAssemblerErrorsHaveSourcePlaces(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	source := filepath.Join(t.TempDir(), "main.sec")
	text := `module main

fn main() int {
    unsafe {
        asm "nop"
        asm {
            ".Lx: nop\n  movqq %rax, %rbx; addq $1\n.Ly: nop; frob"
            clobbers: rbx
        }
    }
    return 0
}
`
	if err := os.WriteFile(source, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := runCLIForDiagnostics(t, "build", source, "-o", filepath.Join(filepath.Dir(source), "program"), "--target", "linux-amd64", "--diagnostic-format=json")
	document := decodeOccurrenceDocument(t, stderr)
	if code == 0 || len(document.Occurrences) != 3 || strings.Contains(stderr, "{rbx}") {
		t.Fatalf("%d %s", code, stderr)
	}
	line := strings.Split(text, "\n")[6]
	for index, instruction := range []string{"movqq", "addq $1", "frob"} {
		occurrence := document.Occurrences[index]
		start := occurrence.Primary.Span.Start
		want := strings.Index(line, instruction) + 1
		if instruction == "addq $1" {
			want = start.Column // the assembler chooses the place in the instruction
		}
		if *occurrence.ID != "S1338" || start.Line != 7 || start.Column != want {
			t.Errorf("%s: %s at %+v, want column %d", instruction, *occurrence.ID, start, want)
		}
	}
}

// Registers keep their identity through the whole track.
// Rules: rules/platform/inline_assembly.md — §§ 30, 35–39, 66, 82, 137–138.
func TestAsmContractRuns(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("linux/amd64 machine code")
	}
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	if err := runNativeProgram(t, "../../testdata/platform/asm_contract.sec"); err != nil {
		t.Fatal(err)
	}
}

// Asm is for the target of the build. The same host makes it for the ARM
// targets, and refuses registers of another architecture.
// Rules: rules/platform/inline_assembly.md — §§ 9–10, 20, 144, 146.
func TestAsmForOtherTargets(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	for _, test := range []struct{ target, width, register, body, constraint string }{
		{"linux-arm64", "uint64", "x0", "add x0, x0, #1\\ncbz x0, 1f\\n1:", `"={x0},{x0},~{cc},~{memory}"`},
		{"linux-armv7", "uint32", "r0", "adds r0, r0, #1\\nbne 1f\\n1:", `"={r0},{r0},~{cc},~{memory}"`},
	} {
		source := filepath.Join(t.TempDir(), "main.sec")
		text := "module main\nfn Add(value: " + test.width + ") " + test.width + " {\n    unsafe {\n        asm { \"" + test.body + "\" inputs: " + test.register + "(value) outputs: " + test.register + "(result: " + test.width + ") clobbers: flags, memory }\n        return result\n    }\n}\n\nfn main() int {\n    if Add(1) != 2 { return 1 }\n    return 0\n}\n"
		if err := os.WriteFile(source, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		stdout, stderr, code := runCLIForDiagnostics(t, "emit-llvm", source, "--target", test.target, "-o", "-")
		if code != 0 || !strings.Contains(stdout, test.constraint) {
			t.Fatalf("%s: %d %s\n%s", test.target, code, stderr, stdout)
		}
		if _, stderr, code := runCLIForDiagnostics(t, "check", source, "--target", "linux-amd64"); code == 0 || !strings.Contains(stderr, "S1332") {
			t.Fatalf("%s on amd64: %d %s", test.target, code, stderr)
		}
	}
}
