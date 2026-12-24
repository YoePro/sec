package mlir

import (
	"context"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"encoding/binary"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var llvmBuildVersion = regexp.MustCompile(`(?m)^\s*LLVM version [^\r\n]+`)

// matchingLLVMCodegen binds object generation to the translator's build
// directory and complete reported LLVM version (including any revision).
// Equal version numbers alone never authorize tools from different builds.
// Rules: rules/mlir/packages/sec-mlir-dialect_package27.md §§17–18,40.
func (t Toolchain) matchingLLVMCodegen() (string, error) {
	translator, err := t.toolPath("mlir-translate")
	if err != nil {
		return "", err
	}
	codegen, err := t.toolPath("llc")
	if err != nil {
		return "", err
	}
	translator, err = filepath.EvalSymlinks(translator)
	if err != nil {
		return "", err
	}
	codegen, err = filepath.EvalSymlinks(codegen)
	if err != nil {
		return "", err
	}
	translator, err = filepath.Abs(translator)
	if err != nil {
		return "", err
	}
	codegen, err = filepath.Abs(codegen)
	if err != nil {
		return "", err
	}
	if filepath.Dir(translator) != filepath.Dir(codegen) {
		return "", fmt.Errorf("incompatible LLVM toolchain: mlir-translate (%s) and llc (%s) are from different build directories", translator, codegen)
	}
	translationVersion, err := t.llvmVersion(translator)
	if err != nil {
		return "", err
	}
	codegenVersion, err := t.llvmVersion(codegen)
	if err != nil {
		return "", err
	}
	if translationVersion != codegenVersion {
		return "", fmt.Errorf("incompatible LLVM toolchain: mlir-translate (%s) reports %q, llc (%s) reports %q", translator, translationVersion, codegen, codegenVersion)
	}
	return codegen, nil
}

// llvmVersion reads the tool's complete version/revision banner with the same
// bounded execution policy as other toolchain stages; it never guesses a
// version for an unavailable or unidentifiable tool.
// Rules: rules/mlir/packages/sec-mlir-dialect_package27.md §17.
func (t Toolchain) llvmVersion(path string) (string, error) {
	timeout := t.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	output, err := exec.CommandContext(ctx, path, "--version").CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("cannot identify LLVM tool %s: %w: %s", path, err, strings.TrimSpace(string(output)))
	}
	version := strings.TrimSpace(llvmBuildVersion.FindString(string(output)))
	if version == "" {
		return "", fmt.Errorf("LLVM tool %s did not report its LLVM version", path)
	}
	return version, nil
}

// verifyTargetObject checks the relocatable object container, machine, width
// and byte order against the selected triple, independent of the host. Unknown
// target formats are rejected instead of treating arbitrary tool output as an
// object. This checks object identity, not foreign calling-convention proofs.
// Rules: rules/mlir/packages/sec-mlir-dialect_package27.md §§18,34,36,40.
func verifyTargetObject(path, triple string) error {
	parts := strings.Split(triple, "-")
	if len(parts) < 3 {
		return fmt.Errorf("unsupported object target %q", triple)
	}
	var machine elf.Machine
	var cpu macho.Cpu
	var coff uint16
	class, order := elf.ELFCLASS32, elf.ELFDATA2LSB
	switch arch := parts[0]; {
	case arch == "x86_64":
		machine, cpu, coff, class = elf.EM_X86_64, macho.CpuAmd64, pe.IMAGE_FILE_MACHINE_AMD64, elf.ELFCLASS64
	case arch == "i386" || arch == "i486" || arch == "i586" || arch == "i686":
		machine, cpu, coff = elf.EM_386, macho.Cpu386, pe.IMAGE_FILE_MACHINE_I386
	case arch == "aarch64" || arch == "aarch64_be":
		machine, cpu, coff, class = elf.EM_AARCH64, macho.CpuArm64, pe.IMAGE_FILE_MACHINE_ARM64, elf.ELFCLASS64
		if arch == "aarch64_be" {
			order = elf.ELFDATA2MSB
		}
	case strings.HasPrefix(arch, "arm") || strings.HasPrefix(arch, "thumb"):
		machine, cpu, coff = elf.EM_ARM, macho.CpuArm, pe.IMAGE_FILE_MACHINE_ARMNT
		if strings.HasPrefix(arch, "armeb") || strings.HasPrefix(arch, "thumbeb") {
			order = elf.ELFDATA2MSB
		}
	case arch == "riscv32":
		machine = elf.EM_RISCV
	case arch == "riscv64":
		machine, class = elf.EM_RISCV, elf.ELFCLASS64
	default:
		return fmt.Errorf("unsupported object target %q", triple)
	}
	// Object format follows the triple's OS/environment, never runtime.GOOS.
	switch {
	case parts[2] == "darwin" || strings.HasPrefix(parts[2], "macosx"):
		object, err := macho.Open(path)
		if err != nil {
			return fmt.Errorf("invalid Mach-O object for %s: %w", triple, err)
		}
		defer object.Close()
		if cpu == 0 || object.Type != macho.TypeObj || object.Cpu != cpu || object.ByteOrder != binary.LittleEndian {
			return fmt.Errorf("Mach-O object target mismatch for %s", triple)
		}
	case parts[2] == "windows" || parts[2] == "win32":
		object, err := pe.Open(path)
		if err != nil {
			return fmt.Errorf("invalid COFF object for %s: %w", triple, err)
		}
		defer object.Close()
		if coff == 0 || object.Machine != coff || object.OptionalHeader != nil || object.Characteristics&pe.IMAGE_FILE_EXECUTABLE_IMAGE != 0 {
			return fmt.Errorf("COFF object target mismatch for %s", triple)
		}
	case parts[2] == "linux" || parts[2] == "freebsd" || parts[2] == "openbsd" || parts[2] == "netbsd" || parts[2] == "elf" || parts[2] == "none" || parts[1] == "none":
		object, err := elf.Open(path)
		if err != nil {
			return fmt.Errorf("invalid ELF object for %s: %w", triple, err)
		}
		defer object.Close()
		if object.Type != elf.ET_REL || object.Machine != machine || object.Class != class || object.Data != order {
			return fmt.Errorf("ELF object target mismatch for %s", triple)
		}
	default:
		return fmt.Errorf("unsupported object target %q", triple)
	}
	return nil
}
