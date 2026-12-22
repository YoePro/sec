package semantic

import (
	"strings"
	"testing"
)

const registerValueSource = `
module main

enum Mode bit[2] {
    Off = 0,
    On = 1,
}

type Inner register[4] {
    Low: bit[2],
    High: bit[2],
}

type Header register[32] msb-first {
    Flag: bit,
    Small: bit[2],
    Wide: bit[12] shadow,
    Mode: Mode,
    Nested: Inner,
    _: bit[11],
}

type Packet struct {
    Header: Header,
    Length: uint16,
}
`

// MD-077 §§ 5, 6, 9–10 and § 16: detached register field reads and writes
// are the pure register.value.extract / register.value.update operations
// over the module's register-definition table, carrying the field ordinal
// and the Sema write proof; no hardware or Place operation appears.
func TestRegisterValueOperations(t *testing.T) {
	source := registerValueSource + `
fn Read(h: Header) uint16 {
    let f: bool := h.Flag
    let s: uint8 := h.Small
    let m: Mode := h.Mode
    let low: uint8 := h.Nested.Low
    discard f
    discard s
    discard m
    discard low
    return h.Wide
}

fn Write(h: Header, other: Header, narrow: uint8) Header {
    let mut b := h
    b.Flag = 1
    b.Small = 3
    b.Wide = other.Wide
    b.Mode = Mode.On
    b.Nested.High = other.Small
    if narrow < 16 {
        b.Wide = narrow
    }
    b.Small = bit[2](narrow)
    return b
}

fn InStruct(p: Packet) Packet {
    let mut q := p
    q.Header.Flag = true
    return q
}

fn main() int {
    return 0
}
`
	module, err := buildPackage15Source(t, source, "")
	if err != nil {
		t.Fatal(err)
	}
	text := Format(module)
	for _, want := range []string{
		`register "main::Header" width=32`,
		`#0 Flag:!`, `bits=[31+1] access=read-write`,
		`#5 _:!`, `reserved`,
		"register.value.extract", "access=read-write shadow",
		"proof=constant[1..1]", "proof=constant[3..3]", "proof=typed",
		"proof=interval[0..15]", "proof=interval[0..3]",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
	for _, forbidden := range []string{"register.hw", "place.read", "place.write"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("detached register code must not contain %q:\n%s", forbidden, text)
		}
	}
	write := text[strings.Index(text, `func "main::Write(`):]
	write = write[:strings.Index(write, "\n  }")]
	// Nested write: extract Nested, update High, update Nested on Header.
	if got := strings.Count(write, "register.value.update"); got != 8 {
		t.Fatalf("expected 8 register.value.update operations in Write, got %d:\n%s", got, write)
	}
	if !strings.Contains(write, "numeric.convert-exact") {
		t.Fatalf("narrow uint8 into bit[12] must convert exactly to the uint16 carrier:\n%s", write)
	}
	inStruct := text[strings.Index(text, `func "main::InStruct(`):]
	inStruct = inStruct[:strings.Index(inStruct, "\n  }")]
	for _, want := range []string{"struct.extract-field", "register.value.update", "struct.replace-field"} {
		if !strings.Contains(inStruct, want) {
			t.Fatalf("missing %q in InStruct:\n%s", want, inStruct)
		}
	}
}

// MD-110 §§ 3–5, 7: exact integer-to-register conversions lower to
// register.value.from-bits with their constant, source-domain or
// bit-extraction proof, and register-to-integer conversions to
// register.value.to-bits with the target's signedness.
func TestRegisterBitPatternConversions(t *testing.T) {
	module, err := buildPackage15Source(t, registerValueSource+`
fn Build(raw: uint32, small: int16, wide: uint64) Header { discard raw
    let a := Header(-1)
    let b := Header(small)
    let c := Header(bit[32](wide))
    discard a
    discard b
    return c
}

fn Read(h: Header) int64 {
    let u := uint32(h)
    discard u
    return int64(h)
}

fn main() int {
    return 0
}
`, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	text := Format(module)
	for _, want := range []string{"proof=constant", "proof=source-domain", "proof=bit-extraction", "register.value.to-bits", "signed=false", "signed=true"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "register.value.fits-bits") {
		t.Fatalf("exact conversions need no runtime fit predicate:\n%s", text)
	}
}

// A hardware-only member (one that calls Read()) has no software body; it is
// built only as the hardware variant a bound instance demands.
func TestHardwareOnlyRegisterMemberHasNoSoftwareBody(t *testing.T) {
	module, err := buildPackage15Source(t, registerValueSource+`
impl Header {
    fn Snap() Header {
        return self.Read()
    }
}
fn main() int {
    return 0
}
`, "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(Format(module), "Header.Snap") {
		t.Fatal(Format(module))
	}
}

// The checked form tests the bit pattern once and builds the register only on
// the fitting edge; the other edge is ConversionError.OutOfRange.
// Rules: rules/declarations/registers.md — § 12.3; rules/types/types.md — § 25(11).
func TestCheckedRegisterConversionIsGuarded(t *testing.T) {
	module, err := analyzedModule(t, registerValueSource+`
// The test harness loads no core library; this mirrors sec/core/error.sec.
type ConversionError union error {
    OutOfRange,
}

fn Make(raw: uint64) Result[bool, ConversionError] {
    let h := try Header(raw)
    return Ok(h.Flag)
}
fn main() int {
    return 0
}
`, 19)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	text := Format(module)
	for _, want := range []string{"register.value.fits-bits", "register.value.from-bits", "guarded"} {
		if strings.Count(text, want) != 1 {
			t.Errorf("%s occurs %d times, want once:\n%s", want, strings.Count(text, want), text)
		}
	}
}

// MD-077 § 9(4) and § 11(4): operations without an admitted
// Semantic IR representation fail closed with a specific diagnostic.
func TestRegisterValueBoundariesFailClosed(t *testing.T) {
	for name, body := range map[string]string{
		"hardware": `
impl Header {
    property IsSet: bool {
        get {
            return self.Flag
        }
    }
}

@address(StatusEndpoint)
let status: Header

fn Check() bool {
    return status.IsSet
}

hardware region RegisterSpace {
    domain: "cpu-physical",
    kind: HardwareRegionKind.MMIO,
    base: 0x40000000,
    size: 0x10000,
    readable: true,
    writable: true,
}
hardware resource StatusState { width: 32, }
hardware endpoint StatusEndpoint {
    kind: HardwareEndpointKind.MemoryMapped,
    region: RegisterSpace,
    resource: StatusState,
    offset: 0x0,
    size: 4,
    alignment: 4,
    read_widths: [32],
    write_widths: [32],
    read_footprint: HardwareFootprintKind.Whole,
    write_footprint: HardwareFootprintKind.Whole,
    read_effect: HardwareReadEffect.NonDestructive,
    write_operation: HardwareWriteOperation.Replace,
    ordering: HardwareOrdering.Volatile,
    completion: HardwareCompletion.Issued,
    atomicity: HardwareAtomicity.Unspecified,
    context: HardwareAccessContext.Current,
    fault: HardwareFaultContract.Platform,
}
`,
	} {
		want := map[string]string{"hardware": "MD-077"}
		t.Run(name, func(t *testing.T) {
			triple := ""
			if name == "hardware" {
				triple = "x86_64-pc-linux-gnu" // hardware metadata needs a selected target
			}
			_, err := buildPackage15Source(t, registerValueSource+body+"\nfn main() int {\n    return 0\n}\n", triple)
			if err == nil {
				t.Fatalf("%s must fail closed", name)
			}
			if !strings.Contains(err.Error(), want[name]) {
				t.Fatalf("%s: got %v, want %q", name, err, want[name])
			}
		})
	}
}

// MD-077 §§ 1, 5: on a software register `self.Field` in impl T is an
// ordinary field, so the member lowers to register.value.* operations.
func TestRegisterImplOnSoftwareReceiver(t *testing.T) {
	module, err := buildPackage15Source(t, registerValueSource+`
impl Header {
    fn IsWide() bool {
        return self.Flag && self.Wide > 100
    }

    fn Reset() void {
        self.Small = 0
        Nested.Low = 1
    }

    fn Implicit() bool {
        return Flag
    }
}

fn Check(h: Header) bool {
    let mut copy := h
    copy.Reset()
    return copy.IsWide()
}

fn main() int {
    return 0
}
`, "")
	if err != nil {
		t.Fatal(err)
	}
	text := Format(module)
	for name, want := range map[string][]string{
		"Header.IsWide()":   {"place.read", "register.value.extract %2 field=#0", "field=#2"},
		"Header.Reset()":    {"proof=constant[0..0]", "field=#4", "proof=constant[1..1]", "proof=typed", "place.write"},
		"Header.Implicit()": {"register.value.extract %2 field=#0"},
	} {
		body := text[strings.Index(text, `func "main::`+name+`"`):]
		body = body[:strings.Index(body, "\n  }")]
		for _, operation := range want {
			if !strings.Contains(body, operation) {
				t.Fatalf("%s misses %q:\n%s", name, operation, body)
			}
		}
		if strings.Contains(body, "register.hw") {
			t.Fatalf("%s on a software receiver must not contain hardware operations:\n%s", name, body)
		}
	}
}

// MD-110 § 7(3): a from-bits proof must match its evidence; a forged basis,
// an unguarded checked conversion or a too-narrow to-bits is rejected.
func TestRegisterBitPatternConversionProofsVerify(t *testing.T) {
	source := registerValueSource + `
fn Build(small: int16, wide: uint64) Header {
    let b := Header(small)
    discard b
    return Header(bit[32](wide))
}

fn Read(h: Header) uint32 {
    return uint32(h)
}

fn main() int {
    return 0
}
`
	for name, tc := range map[string]struct {
		mutate func(*Operation)
		want   string
	}{
		"constant": {func(op *Operation) {
			if op.RegisterConversion.Basis == "source-domain" {
				op.RegisterConversion.Basis = "constant"
			}
		}, "constant proof without a fitting constant"},
		"guarded": {func(op *Operation) {
			if op.RegisterConversion.Basis == "source-domain" {
				op.RegisterConversion.Basis = "guarded"
			}
		}, "guarded proof without a dominating successful fits-bits"},
		"extraction": {func(op *Operation) {
			if op.RegisterConversion.Basis == "source-domain" {
				op.RegisterConversion.Basis = "bit-extraction"
			}
		}, "bit-extraction proof without an extraction"},
		"signedness": {func(op *Operation) {
			if op.Kind == OpRegisterValueToBits {
				op.RegisterConversion.Signed = true
			}
		}, "result must be an integer of its recorded signedness"},
	} {
		t.Run(name, func(t *testing.T) {
			module, err := buildPackage15Source(t, source, "")
			if err != nil {
				t.Fatal(err)
			}
			for _, fn := range module.Functions {
				for _, block := range fn.Blocks {
					for index := range block.Operations {
						if block.Operations[index].RegisterConversion != nil {
							tc.mutate(&block.Operations[index])
						}
					}
				}
			}
			if err := Verify(module); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}
