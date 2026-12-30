// Package assembly holds what each target knows about inline assembly: its
// registers, its assembler dialect, and the forms an ordinary asm operation
// may not use. It never asks the compiler's host and it does not decide
// whether an instruction is well formed; the target's assembler does.
//
// Rules: rules/platform/inline_assembly.md
package assembly

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Target is the part of a compilation plan that inline assembly depends on.
type Target struct {
	OS, Arch string
	// Features are the CPU features of the plan.
	Features []string
	// Hosted says that programs run without machine privilege.
	Hosted bool
}

type family uint8

const (
	noFamily family = iota
	x86
	a64
	arm
	riscv
)

func (t Target) family() family {
	switch {
	case t.Arch == "amd64":
		return x86
	case t.Arch == "arm64":
		return a64
	case strings.HasPrefix(t.Arch, "armv"), strings.HasPrefix(t.Arch, "cortex-m"):
		return arm
	case strings.HasPrefix(t.Arch, "riscv"):
		return riscv
	}
	return noFamily
}

// Dialect names the only assembler dialect of the target, or "" when the
// target has no inline assembly.
// Rules: rules/platform/inline_assembly.md — § 10.
func (t Target) Dialect() string {
	return [...]string{"", "AT&T x86-64", "GNU AArch64", "unified ARM", "GNU RISC-V"}[t.family()]
}

func (t Target) String() string { return t.OS + "/" + t.Arch }

// Class says what an operand or clobber name stands for.
type Class uint8

const (
	// General registers carry integers and raw pointers.
	General Class = iota + 1
	// ScalarFloat registers carry one float32 or float64.
	ScalarFloat
	// MachineState can be destroyed but carries no operand: status flags and
	// vector registers.
	MachineState
	// Memory is the special clobber for unknown memory.
	Memory
	// Reserved registers belong to the compiler or the platform.
	Reserved
)

// Register is one target name in an asm contract.
// Rules: rules/platform/inline_assembly.md — §§ 18–20, 24, 41, 73.
type Register struct {
	Name string
	// Unit is the same for names of one physical register, such as rax and eax.
	Unit  string
	Class Class
	// Bits is the operand width; 0 for a class without operands.
	Bits int64
	// Feature is the CPU feature the register needs, or "".
	Feature string
	// Reason says who owns a Reserved register.
	Reason string
}

const stackPointerReason = "the stack pointer, which the compiler owns"

// Register looks a name up among the target's registers.
// Rules: rules/platform/inline_assembly.md — §§ 9, 18–20, 40, 41.
func (t Target) Register(name string) (Register, bool) {
	if t.family() == noFamily {
		return Register{}, false
	}
	if name == "memory" {
		return Register{Name: name, Unit: name, Class: Memory}, true
	}
	if name == "flags" && t.family() != riscv {
		return Register{Name: name, Unit: name, Class: MachineState}, true
	}
	var register Register
	switch t.family() {
	case x86:
		register = x86Register(name)
	case a64:
		register = t.a64Register(name)
	case arm:
		register = t.armRegister(name)
	case riscv:
		register = t.riscvRegister(name)
	}
	register.Name = name
	return register, register.Class != 0
}

// numbered splits a name such as xmm12 into its number.
func numbered(name, prefix string, count int) (string, bool) {
	digits, found := strings.CutPrefix(name, prefix)
	number, err := strconv.Atoi(digits)
	return digits, found && err == nil && number >= 0 && number < count && strconv.Itoa(number) == digits
}

func general(unit string, bits int64) Register {
	return Register{Unit: unit, Class: General, Bits: bits}
}

func reserved(unit, reason string) Register {
	return Register{Unit: unit, Class: Reserved, Reason: reason}
}

func x86Register(name string) Register {
	switch name {
	case "rsp", "esp", "sp", "spl":
		return reserved("rsp", stackPointerReason)
	case "rip", "eip":
		return reserved("rip", "the instruction pointer")
	case "mxcsr", "fpsr", "dirflag":
		return Register{Unit: name, Class: MachineState}
	}
	for _, unit := range []string{"ax", "bx", "cx", "dx", "si", "di", "bp"} {
		low := unit + "l"
		if strings.HasSuffix(unit, "x") {
			low = unit[:1] + "l"
		}
		switch name {
		case "r" + unit:
			return general("r"+unit, 64)
		case "e" + unit:
			return general("r"+unit, 32)
		case unit:
			return general("r"+unit, 16)
		case low:
			return general("r"+unit, 8)
		}
	}
	for suffix, bits := range map[string]int64{"": 64, "d": 32, "w": 16, "b": 8} {
		stem, found := strings.CutSuffix(name, suffix)
		if number, ok := numbered(stem, "r", 16); found && ok && (len(number) == 2 || number >= "8") {
			return general("r"+number, bits)
		}
	}
	if number, ok := numbered(name, "xmm", 16); ok {
		return Register{Unit: "xmm" + number, Class: ScalarFloat, Bits: 128}
	}
	if number, ok := numbered(name, "ymm", 16); ok {
		return Register{Unit: "xmm" + number, Class: MachineState, Feature: "avx"}
	}
	for prefix, count := range map[string]int{"zmm": 32, "ymm": 32, "xmm": 32, "k": 8} {
		if number, ok := numbered(name, prefix, count); ok {
			unit := "xmm"
			if prefix == "k" {
				unit = prefix
			}
			return Register{Unit: unit + number, Class: MachineState, Feature: "avx512f"}
		}
	}
	return Register{}
}

func (t Target) a64Register(name string) Register {
	switch name {
	case "sp", "wsp":
		return reserved("sp", stackPointerReason)
	case "xzr", "wzr":
		return reserved("xzr", "the zero register, which holds no value")
	case "x29", "w29", "fp":
		return reserved("x29", "the frame pointer, which the compiler owns")
	case "lr":
		return general("x30", 64)
	case "fpsr":
		return Register{Unit: name, Class: MachineState}
	}
	for prefix, bits := range map[string]int64{"x": 64, "w": 32} {
		if number, ok := numbered(name, prefix, 31); ok {
			if number == "18" && (t.OS == "macos" || t.OS == "windows") {
				return reserved("x18", "the platform register of "+t.OS)
			}
			return general("x"+number, bits)
		}
	}
	for prefix, bits := range map[string]int64{"d": 64, "s": 32} {
		if number, ok := numbered(name, prefix, 32); ok {
			return Register{Unit: "v" + number, Class: ScalarFloat, Bits: bits}
		}
	}
	for _, prefix := range []string{"v", "q"} {
		if number, ok := numbered(name, prefix, 32); ok {
			return Register{Unit: "v" + number, Class: MachineState}
		}
	}
	return Register{}
}

func (t Target) armRegister(name string) Register {
	thumb := strings.HasPrefix(t.Arch, "cortex-m")
	number, ok := numbered(name, "r", 16)
	switch name {
	case "ip":
		number, ok = "12", true
	case "sp":
		number, ok = "13", true
	case "lr":
		number, ok = "14", true
	case "pc":
		number, ok = "15", true
	case "fp":
		number, ok = "11", true
	case "fpscr":
		return Register{Unit: name, Class: MachineState}
	}
	if ok {
		switch {
		case number == "13":
			return reserved("r13", stackPointerReason)
		case number == "15":
			return reserved("r15", "the program counter")
		case number == "7" && thumb, number == "11" && !thumb:
			return reserved("r"+number, "the frame pointer, which the compiler owns")
		}
		return general("r"+number, 32)
	}
	if t.Arch == "cortex-m0" || t.Arch == "cortex-m3" {
		return Register{}
	}
	if number, ok := numbered(name, "s", 32); ok {
		return Register{Unit: "s" + number, Class: ScalarFloat, Bits: 32}
	}
	if number, ok := numbered(name, "d", 16); ok && t.Arch != "cortex-m4" {
		// Two single registers share each double register.
		return Register{Unit: "d" + number, Class: ScalarFloat, Bits: 64}
	}
	return Register{}
}

func (t Target) riscvRegister(name string) Register {
	bits := int64(64)
	if t.Arch == "riscv32" {
		bits = 32
	}
	number, ok := numbered(name, "x", 32)
	names := []string{"zero", "ra", "sp", "gp", "tp", "t0", "t1", "t2", "s0", "s1"}
	if index := slices.Index(names, name); index >= 0 {
		number, ok = strconv.Itoa(index), true
	}
	if name == "fp" {
		number, ok = "8", true
	}
	for _, group := range []struct {
		prefix      string
		first, last int
		base        int
	}{{"a", 0, 7, 10}, {"s", 2, 11, 16}, {"t", 3, 6, 25}} {
		if digits, found := numbered(name, group.prefix, group.last+1); found {
			if value, _ := strconv.Atoi(digits); value >= group.first {
				number, ok = strconv.Itoa(group.base+value), true
			}
		}
	}
	if !ok {
		return Register{}
	}
	switch number {
	case "0":
		return reserved("x0", "the zero register, which holds no value")
	case "2":
		return reserved("x2", stackPointerReason)
	case "3":
		return reserved("x3", "the global pointer of the platform")
	case "4":
		return reserved("x4", "the thread pointer of the platform")
	case "8":
		return reserved("x8", "the frame pointer, which the compiler owns")
	}
	return general("x"+number, bits)
}

// Overlap says whether two registers share physical storage.
// Rules: rules/platform/inline_assembly.md — §§ 35, 37–39.
func Overlap(left, right Register) bool {
	if left.Unit == right.Unit {
		return true
	}
	// On ARM d1 is the pair s2 and s3.
	double, single := left, right
	if double.Bits != 64 {
		double, single = right, left
	}
	if double.Class != ScalarFloat || single.Class != ScalarFloat || !strings.HasPrefix(double.Unit, "d") || !strings.HasPrefix(single.Unit, "s") {
		return false
	}
	pair, _ := strconv.Atoi(double.Unit[1:])
	return single.Unit == fmt.Sprintf("s%d", 2*pair) || single.Unit == fmt.Sprintf("s%d", 2*pair+1)
}

// Has says whether the plan's CPU has a feature.
// Rules: rules/platform/inline_assembly.md — §§ 91–92.
func (t Target) Has(feature string) bool {
	return feature == "" || slices.Contains(t.Features, feature)
}
