package layout

import (
	"reflect"
	"slices"
	"testing"
)

// fingerprintTestPlan supplies synthetic scalar facts, not target qualification.
// Rules: rules/platform/platform_model.md §23; rules/memory/layout.md §5.
func fingerprintTestPlan(t *testing.T) ResolvedScalarPlan {
	t.Helper()
	p := ResolvedScalarPlan{
		TargetOS: "test-os", TargetArch: "test64", LLVMTriple: "test64-test-os",
		ABI: "test-abi", Profile: "hosted", PointerWidthBits: 64, Endianness: LittleEndian,
		CABI: CModelSysVX8664, Float: IEEEPreservingFloats(),
		AddressDomains: []AddressDomain{
			{Identity: "cpu-physical", AddressBits: 64, UnitBits: 8, Linear: true},
			{Identity: "device-bus", AddressBits: 32, UnitBits: 16, Linear: true},
		},
	}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestCanonicalPlanFingerprintEquivalence preserves semantic reuse across
// producer order, display-only metadata and defined default spellings. Hashing
// must not normalize the caller's snapshot in place or qualify unknown facts.
// Rules: rules/platform/platform_model.md §§23,28;
// rules/memory/reference_model.md §§33-34; rules/memory/arena.md §39 (MD-140).
func TestCanonicalPlanFingerprintEquivalence(t *testing.T) {
	for name, variants := range map[string]func(ResolvedScalarPlan) (ResolvedScalarPlan, ResolvedScalarPlan){
		"domain order": func(p ResolvedScalarPlan) (ResolvedScalarPlan, ResolvedScalarPlan) {
			q := p
			q.AddressDomains = slices.Clone(p.AddressDomains)
			slices.Reverse(q.AddressDomains)
			return p, q
		},
		"reference defaults": func(p ResolvedScalarPlan) (ResolvedScalarPlan, ResolvedScalarPlan) {
			q := p
			q.References.LogicalEpochBits = 64
			q.References.ArenaExhaustion = ArenaEpochPanic
			return p, q
		},
		"ABI display": func(p ResolvedScalarPlan) (ResolvedScalarPlan, ResolvedScalarPlan) {
			q := p
			q.CABI.DataModelSpelling = "LP64, documentation revised"
			for _, name := range CFundamentalTypeNames() {
				a, aOK := p.CABI.Fundamental(name)
				b, bOK := q.CABI.Fundamental(name)
				if a != b || aOK != bOK {
					t.Fatal("display spelling changed C type semantics", name)
				}
			}
			return p, q
		},
		"absent domains": func(p ResolvedScalarPlan) (ResolvedScalarPlan, ResolvedScalarPlan) {
			p.AddressDomains = nil
			q := p
			q.AddressDomains = []AddressDomain{}
			return p, q
		},
		"undefined ABI": func(p ResolvedScalarPlan) (ResolvedScalarPlan, ResolvedScalarPlan) {
			p.CABI.Name = ""
			q := p
			q.CABI = CABIModel{}
			return p, q
		},
		"unknown floats": func(p ResolvedScalarPlan) (ResolvedScalarPlan, ResolvedScalarPlan) {
			p.Float.Known = false // Other flags cannot establish support.
			q := p
			q.Float = FloatCapabilities{}
			return p, q
		},
	} {
		t.Run(name, func(t *testing.T) {
			p, q := variants(fingerprintTestPlan(t))
			if err := p.Validate(); err != nil {
				t.Fatal(err)
			}
			if err := q.Validate(); err != nil {
				t.Fatal(err)
			}
			before := q
			before.AddressDomains = slices.Clone(q.AddressDomains)
			if p.Fingerprints() != q.Fingerprints() {
				t.Fatal("equivalent facts produced different identities", p.Fingerprints(), q.Fingerprints())
			}
			// slices.Clone preserves nil versus a nonnil empty slice.
			if !reflect.DeepEqual(q, before) {
				t.Fatal("fingerprinting changed the caller's snapshot")
			}
		})
	}
}

// TestFloatGuaranteesInvalidateSemanticFingerprints guards against stale reuse
// when a target loses one required P20 float semantic. A missing guarantee is
// still representable as capability evidence; it never becomes a positive proof.
// Rules: rules/platform/platform_model.md §23;
// rules/mlir/packages/sec-mlir-dialect_package20.md §83.
func TestFloatGuaranteesInvalidateSemanticFingerprints(t *testing.T) {
	p := fingerprintTestPlan(t)
	before := p.Fingerprints()
	for name, mutate := range map[string]func(*FloatCapabilities){
		"unknown":      func(f *FloatCapabilities) { f.Known = false },
		"binary32":     func(f *FloatCapabilities) { f.Binary32 = false },
		"binary64":     func(f *FloatCapabilities) { f.Binary64 = false },
		"nearest-even": func(f *FloatCapabilities) { f.NearestEven = false },
		"subnormals":   func(f *FloatCapabilities) { f.Subnormals = false },
		"comparison":   func(f *FloatCapabilities) { f.IEEEComparison = false },
		"remainder":    func(f *FloatCapabilities) { f.Remainder = false },
		"signed-zero":  func(f *FloatCapabilities) { f.SignedZero = false },
	} {
		t.Run(name, func(t *testing.T) {
			q := p
			mutate(&q.Float)
			if err := q.Validate(); err != nil {
				t.Fatal(err)
			}
			after := q.Fingerprints()
			if after.Architecture == before.Architecture || after.Runtime == before.Runtime || after.Plan == before.Plan {
				t.Fatal("changed float semantics reused a dependent identity", name, before, after)
			}
			after.Architecture, after.Runtime, after.Plan = before.Architecture, before.Runtime, before.Plan
			if after != before {
				t.Fatal("float guarantees changed an unrelated domain", name)
			}
		})
	}
}

// TestPlanFingerprintSemanticDependencies retains actual domain, ABI and
// reference proof/strategy changes while isolating unrelated dependency keys.
// Rules: rules/platform/platform_model.md §23; rules/platform/abi.md §19;
// rules/memory/reference_model.md §§33-34; rules/memory/arena.md §39.
func TestPlanFingerprintSemanticDependencies(t *testing.T) {
	for name, test := range map[string]struct {
		mutate              func(*ResolvedScalarPlan)
		memory, layout, abi bool
	}{
		"domain identity":   {func(p *ResolvedScalarPlan) { p.AddressDomains[1].Identity = "other-bus" }, true, false, false},
		"address width":     {func(p *ResolvedScalarPlan) { p.AddressDomains[1].AddressBits = 48 }, true, false, false},
		"addressable unit":  {func(p *ResolvedScalarPlan) { p.AddressDomains[1].UnitBits = 8 }, true, false, false},
		"domain linearity":  {func(p *ResolvedScalarPlan) { p.AddressDomains[1].Linear = false }, true, false, false},
		"ABI identity":      {func(p *ResolvedScalarPlan) { p.CABI.Name = "test:other-canonical-abi" }, false, true, true},
		"C char signedness": {func(p *ResolvedScalarPlan) { p.CABI.CharSigned = !p.CABI.CharSigned }, false, true, true},
		"short epoch": {func(p *ResolvedScalarPlan) {
			p.References = ResolvedReferencePolicy{LogicalEpochBits: 32, ShortWidthProof: "synthetic:checked-advance", ArenaShortWidthSafety: ArenaEpochCheckedAdvance}
		}, true, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			p := fingerprintTestPlan(t)
			before := p.Fingerprints()
			test.mutate(&p)
			if err := p.Validate(); err != nil {
				t.Fatal(err)
			}
			after := p.Fingerprints()
			if (before.Memory != after.Memory) != test.memory || (before.Layout != after.Layout) != test.layout ||
				(before.ABI != after.ABI) != test.abi || before.Plan == after.Plan {
				t.Fatal("semantic dependency was lost or assigned to the wrong domain", name, before, after)
			}
			after.Memory, after.Layout, after.ABI, after.Plan = before.Memory, before.Layout, before.ABI, before.Plan
			if after != before {
				t.Fatal("changed an unrelated domain", name)
			}
		})
	}
	p := fingerprintTestPlan(t)
	p.References = ResolvedReferencePolicy{LogicalEpochBits: 32, ShortWidthProof: "synthetic:strategy-v1", ArenaShortWidthSafety: ArenaEpochCheckedAdvance}
	q := p
	q.References.ShortWidthProof = "synthetic:strategy-v2"
	if p.Fingerprints().Plan == q.Fingerprints().Plan {
		t.Fatal("semantic proof/strategy identity was discarded as descriptive provenance")
	}
}
