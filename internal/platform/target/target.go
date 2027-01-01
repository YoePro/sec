// Package target owns the compiler's canonical target registry and resolves
// its representation facts into layout plans shared by compiler clients.
//
// Rules:
//   - rules/projects/projects.md — "Compilation plans and target lowering"
//   - rules/platform/target_profiles.md — target and profile identity
//   - rules/memory/layout.md — resolved scalar representation facts
package target

import (
	"runtime"
	"strings"

	"sec/internal/layout"
)

type Status string

const (
	Implemented  Status = "implemented"
	Experimental Status = "experimental"
	Planned      Status = "planned"
)

type Definition struct {
	// MandatoryBoundedMemoryStrict names the authoritative target or platform
	// constraint, if any (rules/platform/target_profiles.md §41B(2)).
	MandatoryBoundedMemoryStrict string
	// MandatoryOwnershipBookkeepingForbidden names the target or platform
	// constraint that forbids dynamic ownership state, if any (§41C(2)).
	MandatoryOwnershipBookkeepingForbidden string
	OS                                     string
	Arch                                   string
	LLVMTriple                             string
	ABI                                    string
	Profile                                string
	PointerWidthBits                       uint16
	Endianness                             layout.Endianness
	// CABI is the target's C ABI data model (rules/platform/abi.md § 19).
	CABI layout.CABIModel
	// References carries the compile-time reference policy, including Arena's
	// panic-only exhaustion contract. Zero retains the 64-bit logical default.
	// Rules: rules/memory/reference_model.md §§33–34; rules/memory/arena.md §39.
	References layout.ResolvedReferencePolicy
	// Atomics is frozen against this definition's resolved scalar/profile plan.
	// An unspecified table leaves concrete capability unknown.
	// Rules: rules/concurrency/atomics.md — §37(1–5).
	Atomics layout.AtomicCapabilities
	// IPC is explicit target/profile evidence; absence never derives host support.
	// Rules: rules/concurrency/ipc.md §§118–124.
	IPC layout.IPCCapabilities
	// Mutex is explicit ordinary lock evidence, independent of IPC/atomics.
	// Rules: rules/concurrency/mutex.md §§27,60.
	Mutex layout.MutexCapabilities
	// PhysicalThreads is explicit identity support, not host or task inference.
	// Rules: rules/concurrency/cancellation.md §24.
	PhysicalThreads layout.PhysicalThreadCapabilities
	// Channels is verified exact-combination evidence, never host-derived support.
	// Rules: rules/concurrency/channels.md §56.
	Channels layout.ChannelCapabilities
	// Scheduling carries explicit target/profile declarations, never host facts.
	// Rules: rules/concurrency/scheduling.md §§46–48.
	Scheduling layout.SchedulingCapabilities
	// AddressDomains are the hardware address domains this target supplies
	// (MD-111 §§ 1(6)-1(7)); see AddressDomains for the defaults.
	AddressDomains []layout.AddressDomain
	Status         Status
	CanParse       bool
	CanCheck       bool
	CanEmitLLVM    bool
	CanLink        bool
	CanRun         bool
}

// Supported platforms
var definitions = []Definition{
	{
		OS:               "linux",
		Arch:             "amd64",
		LLVMTriple:       "x86_64-pc-linux-gnu",
		ABI:              "gnu",
		Profile:          "hosted",
		PointerWidthBits: 64,
		Endianness:       layout.LittleEndian,
		CABI:             layout.CModelSysVX8664,
		Status:           Implemented,
		CanParse:         true,
		CanCheck:         true,
		CanEmitLLVM:      true,
		CanLink:          true,
		CanRun:           true,
	},
	{
		OS:               "linux",
		Arch:             "arm64",
		LLVMTriple:       "aarch64-unknown-linux-gnu",
		ABI:              "gnu",
		Profile:          "hosted",
		PointerWidthBits: 64,
		Endianness:       layout.LittleEndian,
		CABI:             layout.CModelAAPCS64,
		Status:           Experimental,
		CanParse:         true,
		CanCheck:         true,
		CanEmitLLVM:      true,
		CanLink:          false,
		CanRun:           false,
	},
	{
		OS:               "linux",
		Arch:             "armv6",
		LLVMTriple:       "armv6-unknown-linux-gnueabihf",
		ABI:              "gnueabihf",
		Profile:          "hosted",
		PointerWidthBits: 32,
		Endianness:       layout.LittleEndian,
		CABI:             layout.CModelAAPCSLinuxHF,
		Status:           Experimental,
		CanParse:         true,
		CanCheck:         true,
		CanEmitLLVM:      true,
		CanLink:          false,
		CanRun:           false,
	},
	{
		OS:               "linux",
		Arch:             "armv7",
		LLVMTriple:       "armv7-unknown-linux-gnueabihf",
		ABI:              "gnueabihf",
		Profile:          "hosted",
		PointerWidthBits: 32,
		Endianness:       layout.LittleEndian,
		CABI:             layout.CModelAAPCSLinuxHF,
		Status:           Experimental,
		CanParse:         true,
		CanCheck:         true,
		CanEmitLLVM:      true,
		CanLink:          false,
		CanRun:           false,
	},
	{
		OS:               "linux",
		Arch:             "riscv64",
		LLVMTriple:       "riscv64-unknown-linux-gnu",
		ABI:              "lp64d",
		Profile:          "hosted",
		PointerWidthBits: 64,
		Endianness:       layout.LittleEndian,
		CABI:             layout.CModelRISCVLP64D,
		Status:           Planned,
		CanParse:         true,
		CanCheck:         true,
		CanEmitLLVM:      false,
		CanLink:          false,
		CanRun:           false,
	},
	{
		OS:               "macos",
		Arch:             "amd64",
		LLVMTriple:       "x86_64-apple-darwin",
		ABI:              "darwin",
		Profile:          "hosted",
		PointerWidthBits: 64,
		Endianness:       layout.LittleEndian,
		CABI:             layout.CModelDarwinX8664,
		Status:           Experimental,
		CanParse:         true,
		CanCheck:         true,
		CanEmitLLVM:      true,
		CanLink:          false,
		CanRun:           false,
	},
	{
		OS:               "macos",
		Arch:             "arm64",
		LLVMTriple:       "aarch64-apple-darwin",
		ABI:              "darwin",
		Profile:          "hosted",
		PointerWidthBits: 64,
		Endianness:       layout.LittleEndian,
		CABI:             layout.CModelDarwinARM64,
		Status:           Experimental,
		CanParse:         true,
		CanCheck:         true,
		CanEmitLLVM:      true,
		CanLink:          false,
		CanRun:           false,
	},
	{
		OS:               "windows",
		Arch:             "amd64",
		LLVMTriple:       "x86_64-pc-windows-msvc",
		ABI:              "msvc",
		Profile:          "hosted",
		PointerWidthBits: 64,
		Endianness:       layout.LittleEndian,
		CABI:             layout.CModelWindowsX64,
		Status:           Planned,
		CanParse:         true,
		CanCheck:         true,
		CanEmitLLVM:      false,
		CanLink:          false,
		CanRun:           false,
	},
	{
		OS:               "windows",
		Arch:             "arm64",
		LLVMTriple:       "aarch64-pc-windows-msvc",
		ABI:              "msvc",
		Profile:          "hosted",
		PointerWidthBits: 64,
		Endianness:       layout.LittleEndian,
		CABI:             layout.CModelWindowsARM64,
		Status:           Planned,
		CanParse:         true,
		CanCheck:         true,
		CanEmitLLVM:      false,
		CanLink:          false,
		CanRun:           false,
	},
	{
		OS:               "freebsd",
		Arch:             "amd64",
		LLVMTriple:       "x86_64-unknown-freebsd",
		ABI:              "system-v",
		Profile:          "hosted",
		PointerWidthBits: 64,
		Endianness:       layout.LittleEndian,
		CABI:             layout.CModelSysVX8664,
		Status:           Planned,
		CanParse:         true,
		CanCheck:         true,
		CanEmitLLVM:      false,
		CanLink:          false,
		CanRun:           false,
	},
	{
		OS:               "freebsd",
		Arch:             "arm64",
		LLVMTriple:       "aarch64-unknown-freebsd",
		ABI:              "system-v",
		Profile:          "hosted",
		PointerWidthBits: 64,
		Endianness:       layout.LittleEndian,
		CABI:             layout.CModelAAPCS64,
		Status:           Planned,
		CanParse:         true,
		CanCheck:         true,
		CanEmitLLVM:      false,
		CanLink:          false,
		CanRun:           false,
	},
	{
		OS:               "freebsd",
		Arch:             "armv7",
		LLVMTriple:       "armv7-unknown-freebsd-gnueabihf",
		ABI:              "gnueabihf",
		Profile:          "hosted",
		PointerWidthBits: 32,
		Endianness:       layout.LittleEndian,
		CABI:             layout.CModelAAPCSFreeBSDHF,
		Status:           Planned,
		CanParse:         true,
		CanCheck:         true,
		CanEmitLLVM:      false,
		CanLink:          false,
		CanRun:           false,
	},
	{
		OS:               "openbsd",
		Arch:             "amd64",
		LLVMTriple:       "x86_64-unknown-openbsd",
		ABI:              "system-v",
		Profile:          "hosted",
		PointerWidthBits: 64,
		Endianness:       layout.LittleEndian,
		CABI:             layout.CModelSysVX8664,
		Status:           Planned,
		CanParse:         true,
		CanCheck:         true,
		CanEmitLLVM:      false,
		CanLink:          false,
		CanRun:           false,
	},
	{
		OS:               "openbsd",
		Arch:             "arm64",
		LLVMTriple:       "aarch64-unknown-openbsd",
		ABI:              "system-v",
		Profile:          "hosted",
		PointerWidthBits: 64,
		Endianness:       layout.LittleEndian,
		CABI:             layout.CModelAAPCS64,
		Status:           Planned,
		CanParse:         true,
		CanCheck:         true,
		CanEmitLLVM:      false,
		CanLink:          false,
		CanRun:           false,
	},
	{
		OS:               "netbsd",
		Arch:             "amd64",
		LLVMTriple:       "x86_64-unknown-netbsd",
		ABI:              "system-v",
		Profile:          "hosted",
		PointerWidthBits: 64,
		Endianness:       layout.LittleEndian,
		CABI:             layout.CModelSysVX8664,
		Status:           Planned,
		CanParse:         true,
		CanCheck:         true,
		CanEmitLLVM:      false,
		CanLink:          false,
		CanRun:           false,
	},
	{
		OS:               "netbsd",
		Arch:             "arm64",
		LLVMTriple:       "aarch64-unknown-netbsd",
		ABI:              "system-v",
		Profile:          "hosted",
		PointerWidthBits: 64,
		Endianness:       layout.LittleEndian,
		CABI:             layout.CModelAAPCS64,
		Status:           Planned,
		CanParse:         true,
		CanCheck:         true,
		CanEmitLLVM:      false,
		CanLink:          false,
		CanRun:           false,
	},
	// WebAssembly modules without an operating system interface (the LLVM
	// wasm32/wasm64-unknown-unknown environments); the embedder provides
	// imports. Registered as planned: parse and check only (MD-075).
	{
		OS:               "unknown",
		Arch:             "wasm32",
		LLVMTriple:       "wasm32-unknown-unknown",
		ABI:              "wasm-basic-c",
		Profile:          "freestanding",
		PointerWidthBits: 32,
		Endianness:       layout.LittleEndian,
		CABI:             layout.CModelWasm32,
		Status:           Planned,
		CanParse:         true,
		CanCheck:         true,
		CanEmitLLVM:      false,
		CanLink:          false,
		CanRun:           false,
	},
	{
		OS:               "unknown",
		Arch:             "wasm64",
		LLVMTriple:       "wasm64-unknown-unknown",
		ABI:              "wasm-basic-c",
		Profile:          "freestanding",
		PointerWidthBits: 64,
		Endianness:       layout.LittleEndian,
		CABI:             layout.CModelWasm64,
		Status:           Planned,
		CanParse:         true,
		CanCheck:         true,
		CanEmitLLVM:      false,
		CanLink:          false,
		CanRun:           false,
	},
	{
		OS:               "baremetal",
		Arch:             "cortex-m0",
		LLVMTriple:       "thumbv6m-none-eabi",
		ABI:              "aapcs",
		Profile:          "freestanding",
		PointerWidthBits: 32,
		Endianness:       layout.LittleEndian,
		CABI:             layout.CModelAAPCSBareMetal,
		Status:           Planned,
		CanParse:         true,
		CanCheck:         true,
		CanEmitLLVM:      false,
		CanLink:          false,
		CanRun:           false,
	},
	{
		OS:               "baremetal",
		Arch:             "cortex-m3",
		LLVMTriple:       "thumbv7m-none-eabi",
		ABI:              "aapcs",
		Profile:          "freestanding",
		PointerWidthBits: 32,
		Endianness:       layout.LittleEndian,
		CABI:             layout.CModelAAPCSBareMetal,
		Status:           Planned,
		CanParse:         true,
		CanCheck:         true,
		CanEmitLLVM:      false,
		CanLink:          false,
		CanRun:           false,
	},
	{
		OS:               "baremetal",
		Arch:             "cortex-m4",
		LLVMTriple:       "thumbv7em-none-eabi",
		ABI:              "aapcs",
		Profile:          "freestanding",
		PointerWidthBits: 32,
		Endianness:       layout.LittleEndian,
		CABI:             layout.CModelAAPCSBareMetal,
		Status:           Planned,
		CanParse:         true,
		CanCheck:         true,
		CanEmitLLVM:      false,
		CanLink:          false,
		CanRun:           false,
	},
	{
		OS:               "baremetal",
		Arch:             "cortex-m7",
		LLVMTriple:       "thumbv7em-none-eabi",
		ABI:              "aapcs",
		Profile:          "freestanding",
		PointerWidthBits: 32,
		Endianness:       layout.LittleEndian,
		CABI:             layout.CModelAAPCSBareMetal,
		Status:           Planned,
		CanParse:         true,
		CanCheck:         true,
		CanEmitLLVM:      false,
		CanLink:          false,
		CanRun:           false,
	},
	{
		OS:               "baremetal",
		Arch:             "riscv32",
		LLVMTriple:       "riscv32-unknown-elf",
		ABI:              "ilp32",
		Profile:          "freestanding",
		PointerWidthBits: 32,
		Endianness:       layout.LittleEndian,
		CABI:             layout.CModelRISCVILP32,
		Status:           Planned,
		CanParse:         true,
		CanCheck:         true,
		CanEmitLLVM:      false,
		CanLink:          false,
		CanRun:           false,
	},
	{
		OS:               "freertos",
		Arch:             "cortex-m4",
		LLVMTriple:       "thumbv7em-none-eabi",
		ABI:              "aapcs",
		Profile:          "rtos",
		PointerWidthBits: 32,
		Endianness:       layout.LittleEndian,
		CABI:             layout.CModelAAPCSBareMetal,
		Status:           Planned,
		CanParse:         true,
		CanCheck:         true,
		CanEmitLLVM:      false,
		CanLink:          false,
		CanRun:           false,
	},
	{
		OS:               "freertos",
		Arch:             "cortex-m7",
		LLVMTriple:       "thumbv7em-none-eabi",
		ABI:              "aapcs",
		Profile:          "rtos",
		PointerWidthBits: 32,
		Endianness:       layout.LittleEndian,
		CABI:             layout.CModelAAPCSBareMetal,
		Status:           Planned,
		CanParse:         true,
		CanCheck:         true,
		CanEmitLLVM:      false,
		CanLink:          false,
		CanRun:           false,
	},
	{
		OS:          "rtems",
		Arch:        "any",
		Status:      Planned,
		CanParse:    true,
		CanCheck:    true,
		CanEmitLLVM: false,
		CanLink:     false,
		CanRun:      false,
	},
	{
		OS:          "zephyr",
		Arch:        "any",
		Status:      Planned,
		CanParse:    true,
		CanCheck:    true,
		CanEmitLLVM: false,
		CanLink:     false,
		CanRun:      false,
	},
}

type Target struct {
	OS   string
	Arch string
}

func (t Target) String() string {
	if t.OS == "" || t.Arch == "" {
		return ""
	}
	return t.OS + "-" + t.Arch
}

func Host() Target {
	return Target{
		OS:   NormalizeOS(runtime.GOOS),
		Arch: NormalizeArch(runtime.GOARCH),
	}
}

// NormalizeSelector gives an os or arch selector of source selection its
// registry spelling; the other selectors compare exactly.
// Rules: rules/foundations/attributes.md — § 20(3); rules/platform/platform_model.md §16.
func NormalizeSelector(selector, value string) string {
	switch selector {
	case "os":
		return NormalizeOS(value)
	case "arch":
		return NormalizeArch(value)
	}
	return value
}

// NormalizeOS rewrites defined OS aliases only; it does not validate registry
// membership. ResolveIdentity is the canonical resolution boundary.
// Rules: rules/platform/platform_model.md §16.
func NormalizeOS(osName string) string {
	switch osName {
	case "darwin":
		return "macos"
	default:
		return osName
	}
}

// NormalizeArch rewrites defined architecture aliases only; unknown spellings
// remain unknown and are rejected by ResolveIdentity, never mapped to the host.
// Rules: rules/platform/platform_model.md §16.
func NormalizeArch(arch string) string {
	switch arch {
	case "arm":
		return "arm32"
	default:
		return arch
	}
}

// Parse normalizes target spelling and rejects ambiguous registered
// interpretations. A syntactically valid unknown spelling is retained for
// diagnostics; ResolveIdentity/Find must succeed before semantic resolution.
// Rules: rules/platform/platform_model.md §§16,21.
func Parse(value string) (Target, bool) {
	return parseTargetSpelling(definitions, value)
}

// Find resolves a unique canonical registry identity, including defined input
// aliases. Unknown or ambiguous identities fail closed; registry order cannot
// select a target and compiler support is checked independently.
// Rules: rules/platform/platform_model.md §§15-16,21.
func Find(target Target) (Definition, bool) {
	definition, err := ResolveIdentity(target)
	return definition, err == nil
}

// ScalarPlan projects canonical representation and frozen atomic/IPC capability
// facts without reconstructing support from host or architecture spellings.
// Rules: rules/platform/platform_model.md — §9 "Architecture capability";
// rules/concurrency/atomics.md — §37(1–5); rules/concurrency/ipc.md — §§118–124.
// rules/concurrency/mutex.md — §§27,60 (explicit lock producer evidence).
// rules/concurrency/cancellation.md — §24 (explicit physical-thread identity evidence).
// rules/memory/arena.md — §39(9) (resolved reference policy, MD-140).
func (definition Definition) ScalarPlan() (layout.ResolvedScalarPlan, error) {
	boundedMemory, err := resolveBoundedMemory(definition, layout.BoundedMemoryFacts{})
	if err != nil {
		return layout.ResolvedScalarPlan{}, err
	}
	ownership, err := resolveOwnershipBookkeeping(definition, layout.OwnershipBookkeepingFacts{})
	if err != nil {
		return layout.ResolvedScalarPlan{}, err
	}
	profile, err := resolveTargetProfile(definition, "", "", "")
	if err != nil {
		return layout.ResolvedScalarPlan{}, err
	}
	plan := layout.ResolvedScalarPlan{
		BoundedMemory:    boundedMemory,
		Ownership:        ownership,
		TargetOS:         definition.OS,
		TargetArch:       definition.Arch,
		LLVMTriple:       definition.LLVMTriple,
		ABI:              definition.ABI,
		Profile:          definition.Profile,
		PointerWidthBits: definition.PointerWidthBits,
		Endianness:       definition.Endianness,
		CABI:             definition.CABI,
		References:       definition.References,
		Atomics:          definition.Atomics,
		IPC:              definition.IPC,
		Mutex:            definition.Mutex,
		PhysicalThreads:  definition.PhysicalThreads,
		Channels:         definition.Channels,
		Scheduling:       definition.Scheduling,
		AddressDomains:   definition.addressDomains(),
	}
	// P20 § 83: an LLVM-lowered target preserves IEEE-754 semantics in
	// hardware or through LLVM's soft-float runtime; a target without a
	// triple keeps its float contract unknown.
	if definition.LLVMTriple != "" {
		plan.Float = layout.IEEEPreservingFloats()
	}
	// MD-141: the plan carries its verified scalar alignments so Sema and
	// Semantic IR resolve layouts through the one canonical resolver.
	alignments, err := definition.ScalarAlignments()
	if err != nil {
		return layout.ResolvedScalarPlan{}, err
	}
	plan.Alignments = alignments
	if plan.CPU, err = definition.ResolveCPU(CPUSelection{}); err != nil {
		return layout.ResolvedScalarPlan{}, err
	}
	if dataLayout, ok := definition.DataLayout(); ok {
		plan.DataLayout = dataLayout
	}
	plan = definition.WithProfile(plan, profile)
	plan.AtomicAlignments = definition.AtomicAlignments()
	if plan, err = definition.WithAtomicFacts(plan); err != nil {
		return layout.ResolvedScalarPlan{}, err
	}
	if err := definition.VerifyPlan(plan); err != nil {
		return layout.ResolvedScalarPlan{}, err
	}
	return plan, nil
}

// addressDomains returns the target's hardware address domains. A CPU target
// supplies the linear, byte-addressed CPU physical domain `cpu-physical` with
// the CPU's address width; WebAssembly has no physical address domain. Whether
// a binding in a domain is usable on a profile is decided by the region and
// plan checks, never by the domain alone.
// Rules: rules/platform/platform_model.md — § 10 (Amendment MD-111).
func (definition Definition) addressDomains() []layout.AddressDomain {
	if definition.AddressDomains != nil {
		return append([]layout.AddressDomain(nil), definition.AddressDomains...)
	}
	if strings.HasPrefix(definition.Arch, "wasm") || definition.PointerWidthBits == 0 {
		return nil
	}
	return []layout.AddressDomain{{Identity: "cpu-physical", AddressBits: definition.PointerWidthBits, UnitBits: 8, Linear: true}}
}

// Definitions returns a copy of the compiler-owned target registry.
func Definitions() []Definition {
	return append([]Definition(nil), definitions...)
}
