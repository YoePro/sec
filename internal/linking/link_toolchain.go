package linking

import (
	"bytes"
	"context"
	"debug/elf"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ToolchainRequest names the link driver the build selected. Origin says who
// selected it; the driver decides nothing about the target.
// Rules: rules/compiler/linking.md — §§ 52–53.
type ToolchainRequest struct {
	Driver, Origin string
}

// SearchPath is a directory the toolchain supplies target files from.
// Rules: rules/compiler/linking.md — § 54.
type SearchPath struct {
	Kind, Path, Origin string
}

// ResolvedFacility is an environment facility and the file that realizes it.
// Rules: rules/compiler/linking.md — §§ 6–7, 56.
type ResolvedFacility struct {
	EnvironmentFacility
	Path, Digest, Origin string
}

// LinkToolchain is a driver and linker proven able to build images for one
// environment, with every file it contributes.
// Rules: rules/compiler/linking.md — §§ 52–56, 60.
type LinkToolchain struct {
	Environment           string
	Driver, DriverVersion string
	DriverOrigin          string
	Linker, LinkerVersion string
	Capabilities          []string
	SearchPaths           []SearchPath
	Facilities            []ResolvedFacility
	WorkingDirectory      string
	ProcessEnvironment    []string
}

// controlledEnvironment keeps the variables that locate tools and temporary
// files. Everything else, such as LIBRARY_PATH, LD_RUN_PATH and
// COMPILER_PATH, could change the image and is not passed on.
// Rules: rules/compiler/linking.md — §§ 53, 60.
func controlledEnvironment() []string {
	environment := []string{"LC_ALL=C"}
	for _, name := range []string{"PATH", "TMPDIR", "TEMP", "TMP", "SYSTEMROOT"} {
		if value, ok := os.LookupEnv(name); ok {
			environment = append(environment, name+"="+value)
		}
	}
	return environment
}

// ResolveLinkToolchain finds the driver, its linker and the environment's files
// and proves that they fit the target. A tool or file that does not is an
// error; the host never supplies a replacement.
// Rules: rules/compiler/linking.md — §§ 52–56, 60, 66.
func ResolveLinkToolchain(ctx context.Context, environment LinkEnvironment, request ToolchainRequest) (LinkToolchain, error) {
	fail := func(tool, detail string, cause error) (LinkToolchain, error) {
		return LinkToolchain{}, &Failure{Class: ToolchainInvocationFailure, Tool: tool, Target: environment.Triple, Detail: detail, Cause: cause}
	}
	driver, err := exec.LookPath(request.Driver)
	if err != nil {
		return fail(request.Driver, "link driver not found", err)
	}
	if driver, err = filepath.Abs(driver); err != nil {
		return fail(request.Driver, "link driver has no absolute path", err)
	}
	toolchain := LinkToolchain{Environment: environment.Identity, Driver: driver, DriverOrigin: request.Origin,
		WorkingDirectory: filepath.VolumeName(driver) + string(filepath.Separator), ProcessEnvironment: controlledEnvironment()}
	query := func(tool string, arguments ...string) (string, error) {
		command := exec.CommandContext(ctx, tool, arguments...)
		command.Dir, command.Env = toolchain.WorkingDirectory, toolchain.ProcessEnvironment
		output, err := command.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(string(output)))
		}
		return string(output), nil
	}
	selected := []string{"--no-default-config", "-target", environment.Triple}
	version, err := query(driver, "--version")
	if err != nil {
		return fail(driver, "cannot identify the link driver", err)
	}
	toolchain.DriverVersion = firstLine(version)
	if !strings.Contains(toolchain.DriverVersion, "clang version") {
		return fail(driver, fmt.Sprintf("%q is not a supported link driver; clang is required", toolchain.DriverVersion), nil)
	}
	linker, err := query(driver, append(selected, "-print-prog-name=ld")...)
	if err != nil {
		return fail(driver, "the driver does not support the target", err)
	}
	if toolchain.Linker = strings.TrimSpace(linker); !filepath.IsAbs(toolchain.Linker) {
		return fail(driver, "the driver has no linker for the target", nil)
	}
	identity, err := query(toolchain.Linker, "-V")
	if err != nil {
		return fail(toolchain.Linker, "cannot identify the linker", err)
	}
	toolchain.LinkerVersion = firstLine(identity)
	if toolchain.Capabilities, err = linkerCapabilities(identity, environment); err != nil {
		return fail(toolchain.Linker, "the linker does not fit the target", err)
	}
	directories, err := query(driver, append(selected, "-print-search-dirs")...)
	if err != nil {
		return fail(driver, "the driver names no library directories", err)
	}
	for _, line := range strings.Split(directories, "\n") {
		list, found := strings.CutPrefix(line, "libraries: =")
		if !found {
			continue
		}
		for _, directory := range filepath.SplitList(strings.TrimSpace(list)) {
			if filepath.IsAbs(directory) {
				toolchain.SearchPaths = append(toolchain.SearchPaths, SearchPath{Kind: "library", Path: filepath.Clean(directory), Origin: "platform toolchain " + driver})
			}
		}
	}
	for _, facility := range environment.Facilities {
		resolved, err := resolveFacility(environment, facility, toolchain.SearchPaths)
		if err != nil {
			return fail(driver, "the toolchain lacks a facility the target requires", err)
		}
		toolchain.Facilities = append(toolchain.Facilities, resolved)
	}
	return toolchain, nil
}

// firstLine is the identifying line of a tool's version text.
// Rules: rules/compiler/linking.md — § 62.
func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(line)
}

// linkerCapabilities checks the linker's own report. GNU ld lists the object
// formats it was built for; LLD links every ELF format.
// Rules: rules/compiler/linking.md — § 52.
func linkerCapabilities(report string, environment LinkEnvironment) ([]string, error) {
	capabilities := []string{"archive-groups", "content-build-id", "dynamic-linking", "object-format:" + environment.Emulation, "relocation:" + environment.RelocationModel}
	if strings.Contains(report, "LLD ") {
		return capabilities, nil
	}
	if !strings.HasPrefix(strings.TrimSpace(report), "GNU ld ") {
		return nil, fmt.Errorf("%q is neither GNU ld nor LLD", firstLine(report))
	}
	for _, word := range strings.Fields(report) {
		if word == environment.Emulation {
			return capabilities, nil
		}
	}
	return nil, fmt.Errorf("%q does not link %s", firstLine(report), environment.Emulation)
}

// resolveFacility takes the first file of the right name that is built for the
// environment. A file for another machine is skipped, and named if none fits.
// Rules: rules/compiler/linking.md — §§ 54–56, 66.
func resolveFacility(environment LinkEnvironment, facility EnvironmentFacility, paths []SearchPath) (ResolvedFacility, error) {
	var unsuitable []string
	for _, directory := range paths {
		path := filepath.Join(directory.Path, facility.File)
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
			continue
		}
		if err := verifyFacilityFile(path, facility, environment); err != nil {
			unsuitable = append(unsuitable, fmt.Sprintf("%s: %v", path, err))
			continue
		}
		digest, err := fileDigest(path)
		if err != nil {
			return ResolvedFacility{}, err
		}
		return ResolvedFacility{EnvironmentFacility: facility, Path: path, Digest: digest, Origin: directory.Origin}, nil
	}
	if len(unsuitable) != 0 {
		return ResolvedFacility{}, fmt.Errorf("%s (%s) has no file for the target; %s", facility.Name, facility.File, strings.Join(unsuitable, "; "))
	}
	return ResolvedFacility{}, fmt.Errorf("%s (%s) is in none of the toolchain's library directories", facility.Name, facility.File)
}

// verifyFacilityFile checks what a facility file is, not only its name.
// Rules: rules/compiler/linking.md — §§ 51, 66.
func verifyFacilityFile(path string, facility EnvironmentFacility, environment LinkEnvironment) error {
	if facility.Kind == FacilityStaticLibrary {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return verifyArchiveTarget(data, environment)
	}
	file, err := elf.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	if facility.Kind != FacilitySharedLibrary {
		return verifyELFTarget(file, environment, elf.ET_REL)
	}
	if err := verifyELFTarget(file, environment, elf.ET_DYN); err != nil {
		return err
	}
	_, loader, err := readSharedExports(file)
	if err != nil {
		return err
	}
	if loader != facility.Loader {
		return fmt.Errorf("its loader name is %q, expected %q", loader, facility.Loader)
	}
	return nil
}

// verifyArchiveTarget checks the first object of an archive; the members that
// are linked are all checked when the plan selects them.
// Rules: rules/compiler/linking.md — §§ 26, 51.
func verifyArchiveTarget(data []byte, environment LinkEnvironment) error {
	at := bytes.Index(data, []byte(elf.ELFMAG))
	if !bytes.HasPrefix(data, []byte("!<arch>\n")) {
		return fmt.Errorf("it is not a static archive")
	}
	if at < 0 {
		return nil // an archive without objects provides nothing
	}
	file, err := elf.NewFile(bytes.NewReader(data[at:]))
	if err != nil {
		return err
	}
	return verifyELFTarget(file, environment, elf.ET_REL)
}
