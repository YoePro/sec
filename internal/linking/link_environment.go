package linking

import (
	"debug/elf"
	"fmt"
)

type FacilityKind string

const (
	FacilityStartupObject FacilityKind = "GeneratedStartupObject"
	FacilityClosingObject FacilityKind = "GeneratedClosingObject"
	FacilityStaticLibrary FacilityKind = "StaticLibrary"
	FacilitySharedLibrary FacilityKind = "SharedLibrary"
)

// EnvironmentFacility is a startup object or default library the target's
// linkage requires. File is the name the selected toolchain must supply in one
// of its own library directories, and Loader the name a shared library has for
// the dynamic loader. Reason says why every plan contains it.
// Rules: rules/compiler/linking.md — §§ 5, 7, 56.
type EnvironmentFacility struct {
	Name, File, Loader string
	Kind               FacilityKind
	Reason             string
}

// EntryConvention names the physical entry of an executable, the startup
// facility that defines it and the generated symbol that facility calls.
// Rules: rules/compiler/linking.md — §§ 4, 37.
type EntryConvention struct {
	Physical, DefinedBy, Generated string
}

// LinkEnvironment is the authority for the linkage facts of one target. No
// field is ever derived from the compiler host, a tool's defaults or a triple.
// Rules: rules/compiler/linking.md — §§ 4, 52, 56.
type LinkEnvironment struct {
	Identity, Triple string
	Output           OutputArtifactKind
	Machine          elf.Machine
	Class            elf.Class
	Order            elf.Data
	SymbolModel      string
	RelocationModel  string
	Entry            EntryConvention
	// DynamicLoader is the program interpreter of the image.
	DynamicLoader string
	// Emulation is the name GNU ld gives the object format.
	Emulation string
	// Facilities are in link order around the program's own objects.
	Facilities []EnvironmentFacility
	// CLibrary names the facility that provides foreign C symbols.
	CLibrary string
	// LinkerSymbols are defined by every linker of this object format.
	LinkerSymbols []string
}

// gnuFacilities are the startup objects and default libraries of a position
// independent executable for a GNU C library.
// Rules: rules/compiler/linking.md — §§ 17, 56.
func gnuFacilities(loader string) []EnvironmentFacility {
	return []EnvironmentFacility{
		{Name: "crt1", File: "Scrt1.o", Kind: FacilityStartupObject, Reason: "defines the physical entry and calls the C library's program start"},
		{Name: "crti", File: "crti.o", Kind: FacilityStartupObject, Reason: "opens the initialization and termination sections"},
		{Name: "crtbegin", File: "crtbeginS.o", Kind: FacilityStartupObject, Reason: "registers the image with the C runtime"},
		{Name: "compiler-support", File: "libgcc.a", Kind: FacilityStaticLibrary, Reason: "arithmetic the machine has no instruction for"},
		{Name: "c-library", File: "libc.so.6", Loader: "libc.so.6", Kind: FacilitySharedLibrary, Reason: "program start, the hosted allocator and foreign C functions"},
		{Name: "c-library-static", File: "libc_nonshared.a", Kind: FacilityStaticLibrary, Reason: "the part of the C library that is linked into every image"},
		{Name: "dynamic-loader", File: loader, Loader: loader, Kind: FacilitySharedLibrary, Reason: "thread-local storage"},
		{Name: "crtend", File: "crtendS.o", Kind: FacilityClosingObject, Reason: "closes the C runtime's registration tables"},
		{Name: "crtn", File: "crtn.o", Kind: FacilityClosingObject, Reason: "closes the initialization and termination sections"},
	}
}

// gnuLinkerSymbols are synthesized by an ELF linker, never by an input.
var gnuLinkerSymbols = []string{
	"_DYNAMIC", "_GLOBAL_OFFSET_TABLE_", "_PROCEDURE_LINKAGE_TABLE_", "__bss_start", "__ehdr_start", "_edata", "_end", "end",
	"__fini_array_end", "__fini_array_start", "__init_array_end", "__init_array_start", "__preinit_array_end", "__preinit_array_start",
}

// ResolveLinkEnvironment returns the linkage facts of a target triple. A target
// without an entry has no environment, whatever the compiler host is.
// Rules: rules/compiler/linking.md — §§ 4, 66.
func ResolveLinkEnvironment(triple string) (LinkEnvironment, error) {
	environment := LinkEnvironment{Triple: triple, Output: OutputExecutable, Class: elf.ELFCLASS64, Order: elf.ELFDATA2LSB,
		SymbolModel: "elf-default", RelocationModel: "pic", CLibrary: "c-library", LinkerSymbols: append([]string(nil), gnuLinkerSymbols...),
		Entry: EntryConvention{Physical: "_start", DefinedBy: "crt1", Generated: "main"}}
	loader := ""
	switch triple {
	case "x86_64-pc-linux-gnu":
		environment.Identity, environment.Machine, environment.Emulation = "linux-amd64-gnu-pie", elf.EM_X86_64, "elf_x86_64"
		environment.DynamicLoader, loader = "/lib64/ld-linux-x86-64.so.2", "ld-linux-x86-64.so.2"
	case "aarch64-unknown-linux-gnu":
		environment.Identity, environment.Machine, environment.Emulation = "linux-arm64-gnu-pie", elf.EM_AARCH64, "aarch64linux"
		environment.DynamicLoader, loader = "/lib/ld-linux-aarch64.so.1", "ld-linux-aarch64.so.1"
	default:
		return LinkEnvironment{}, fmt.Errorf("no link environment is defined for target %q", triple)
	}
	environment.Facilities = gnuFacilities(loader)
	return environment, nil
}

// facility returns a facility by name.
// Rules: rules/compiler/linking.md — § 56.
func (environment LinkEnvironment) facility(name string) (EnvironmentFacility, bool) {
	for _, facility := range environment.Facilities {
		if facility.Name == name {
			return facility, true
		}
	}
	return EnvironmentFacility{}, false
}
