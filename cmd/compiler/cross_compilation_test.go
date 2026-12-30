package main

import (
	"debug/elf"
	"debug/macho"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/layout"
	mlirtoolchain "sec/internal/mlir"
	platformtarget "sec/internal/platform/target"
)

// Every target has its own marker, and `int` has the target's width.
const crossSource = `module main

@target(os: "linux", arch: "amd64")
fn Marker() int { return 1101 }

@target(os: "linux", arch: "arm64")
fn Marker() int { return 1102 }

@target(os: "linux", arch: "armv6")
fn Marker() int { return 1103 }

@target(os: "linux", arch: "armv7")
fn Marker() int { return 1104 }

@target(os: "macos", arch: "amd64")
fn Marker() int { return 1105 }

@target(os: "macos", arch: "arm64")
fn Marker() int { return 1106 }

fn main() int { return Marker() }
`

// One host builds a program for every target the compiler emits code for. The
// pointer width, byte order, ABI, object format, CPU, address width and source
// are those of the target's plan; at most one of the targets is the host.
// Rules: rules/platform/platform_model.md — §§ 9, 13, 22, 26, 29.5.
func TestCrossCompilationFollowsThePlan(t *testing.T) {
	if os.Getenv("SEC_MLIR_BIN") == "" {
		t.Skip("SEC_MLIR_BIN is not set")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "main.sec")
	if err := os.WriteFile(source, []byte(crossSource), 0o644); err != nil {
		t.Fatal(err)
	}
	type object struct {
		format, machine string
		bits            uint16
		order           binary.ByteOrder
	}
	read := func(path string) object {
		t.Helper()
		if file, err := elf.Open(path); err == nil {
			defer file.Close()
			return object{"elf", file.Machine.String(), map[elf.Class]uint16{elf.ELFCLASS32: 32, elf.ELFCLASS64: 64}[file.Class], file.ByteOrder}
		}
		file, err := macho.Open(path)
		if err != nil {
			t.Fatalf("%s is neither ELF nor Mach-O: %v", path, err)
		}
		defer file.Close()
		return object{"mach-o", file.Cpu.String(), map[uint32]uint16{macho.Magic32: 32, macho.Magic64: 64}[file.Magic], file.ByteOrder}
	}
	for _, test := range []struct {
		target, format, machine, abi string
		marker                       int
		cpu                          string
	}{
		{"linux-amd64", "elf", "EM_X86_64", "gnu", 1101, "x86-64-v3"},
		{"linux-arm64", "elf", "EM_AARCH64", "gnu", 1102, "cortex-a76"},
		{"linux-armv6", "elf", "EM_ARM", "gnueabihf", 1103, "generic-armv6"},
		{"linux-armv7", "elf", "EM_ARM", "gnueabihf", 1104, "generic-armv7"},
		{"macos-amd64", "mach-o", "CpuAmd64", "darwin", 1105, "x86-64-v3"},
		{"macos-arm64", "mach-o", "CpuArm64", "darwin", 1106, "cortex-a76"},
	} {
		t.Run(test.target, func(t *testing.T) {
			t.Parallel()
			platform, _ := platformtarget.Parse(test.target)
			definition, _ := platformtarget.Find(platform)
			plan, problems := cliScalarPlan(cliPlanRequest([]string{source}, platform), TargetDefinition{Definition: definition})
			if len(problems) != 0 {
				t.Fatal(problems)
			}
			text := filepath.Join(t.TempDir(), "program.ll")
			if _, stderr, code := runCLIForDiagnostics(t, "emit-llvm", source, "-o", text, "--target", test.target, "--cpu", test.cpu); code != 0 {
				t.Fatalf("exit %d: %s", code, stderr)
			}
			ir, err := os.ReadFile(text)
			if err != nil {
				t.Fatal(err)
			}
			if want := fmt.Sprintf("ret i%d %d\n", plan.PointerWidthBits, test.marker); !strings.Contains(string(ir), want) || strings.Count(string(ir), " 110") != 1 {
				t.Errorf("the source of another target is active; want only %q:\n%s", want, ir)
			}
			if want := `target datalayout = "` + plan.DataLayout + `"`; !strings.Contains(string(ir), want) {
				t.Errorf("no %s", want)
			}
			cpu, err := definition.ResolveCPU(platformtarget.CPUSelection{CPU: test.cpu})
			if err != nil {
				t.Fatal(err)
			}
			path := strings.TrimSuffix(text, ".ll") + ".o"
			if err := mlirtoolchain.NewToolchain("").CompileObject(text, path, plan.LLVMTriple, cpu.Codegen...); err != nil {
				// The project's llc may be built for the host only. That is a gap of
				// the tool, not of the plan, so another llc makes the object.
				if diagnostics.PlatformCauseOf(err) != diagnostics.MissingToolchainSupport {
					t.Fatal(err)
				}
				llc := ""
				for _, name := range []string{"llc-22", "llc-21", "llc"} {
					if found, err := exec.LookPath(name); err == nil && llc == "" {
						llc = found
					}
				}
				if llc == "" {
					t.Skip("no llc for ", plan.LLVMTriple)
				}
				args := append([]string{"-filetype=obj", "-relocation-model=pic", "-mtriple=" + plan.LLVMTriple, text, "-o", path}, cpu.Codegen...)
				if output, err := exec.Command(llc, args...).CombinedOutput(); err != nil {
					t.Fatalf("%v\n%s", err, output)
				}
			}
			order := map[layout.Endianness]binary.ByteOrder{layout.LittleEndian: binary.LittleEndian, layout.BigEndian: binary.BigEndian}[plan.Endianness]
			if got, want := read(path), (object{test.format, test.machine, plan.PointerWidthBits, order}); got != want {
				t.Errorf("object %+v, want %+v", got, want)
			}
			if plan.ABI != test.abi || plan.CABI.PointerWidthBits != plan.PointerWidthBits {
				t.Errorf("ABI %s with %d-bit C pointers", plan.ABI, plan.CABI.PointerWidthBits)
			}
			if domains := plan.AddressDomains; len(domains) != 1 || domains[0].AddressBits != plan.PointerWidthBits {
				t.Errorf("address domains %+v", domains)
			}
		})
	}
}
