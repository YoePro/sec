package abi_test

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"sec/internal/abi"
	"sec/internal/layout"
)

func mustPlan(t *testing.T, fixture modelFixture, request abi.CallRequest) abi.CallPlanSpec {
	t.Helper()
	plan, err := fixture.model.BuildCallPlan(request)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := plan.Spec()
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

func info(t *testing.T, value abi.PlannedValue) abi.ABIArgSpec {
	t.Helper()
	spec, err := value.Info.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

// TestCallPlanPlacesWholeCalls checks the exact resources of whole calls:
// hidden storage first, register exhaustion, stack offsets and home areas.
// Rules: rules/platform/abi.md — §§12,25–26,29; package25 §§23–26,47.
func TestCallPlanPlacesWholeCalls(t *testing.T) {
	big := structType("Big", typeI64, typeI64, typeI64)
	words := structType("Words", typeI64, typeI64)
	describe := func(values []abi.PlannedValue) string {
		var out []string
		for _, value := range values {
			text := ""
			for _, use := range value.Assignment.Registers {
				text += string(use.Class[:1]) + string(rune('0'+use.First)) + "x" + string(rune('0'+use.Count))
			}
			if value.Assignment.Stack != nil {
				text += "+stack"
			}
			out = append(out, text)
		}
		return strings.Join(out, " ")
	}
	for _, test := range []struct {
		target, want string
		stack, home  uint64
		resultClass  abi.MachineClass
	}{
		// Three registers go to storage, context and x; words needs two of the
		// remaining three and the second pair goes to memory.
		{"linux-amd64", "i2x1 i3x1i4x1 +stack i5x1", 16, 0, abi.IntegerClass},
		{"linux-arm64", "i1x1 i2x2 i4x2 i6x1", 0, 0, abi.OtherMachineClass},
		{"windows-amd64", "i2x1 i3x1 +stack +stack", 16, 32, abi.IntegerClass},
		{"linux-riscv64", "i2x1 i3x2 i5x2 i7x1", 0, 0, abi.IntegerClass},
	} {
		fixture := fixtureNamed(t, test.target)
		result := fixture.value(big)
		spec := mustPlan(t, fixture, abi.CallRequest{Callable: "main::f", Convention: abi.ConventionSec, Return: &result,
			Hidden:     []abi.HiddenRole{abi.AllocationContextRole},
			Parameters: []abi.ValueRequest{fixture.value(typeI64), fixture.value(words), fixture.value(words), fixture.value(typeI8)}})
		if got := describe(spec.Parameters); got != test.want {
			t.Errorf("%s: parameters %q, want %q", test.target, got, test.want)
		}
		if spec.Stack.ArgumentBytes != test.stack || spec.Stack.HomeBytes != test.home {
			t.Errorf("%s: stack %+v, want %d bytes and %d home bytes", test.target, spec.Stack, test.stack, test.home)
		}
		if len(spec.Hidden) != 2 || spec.Hidden[0].Role != abi.ReturnStorageRole || spec.Hidden[1].Role != abi.AllocationContextRole || spec.Hidden[0].Assignment.Registers[0].Class != test.resultClass {
			t.Errorf("%s: hidden parameters %+v", test.target, spec.Hidden)
		}
		if info(t, *spec.Return).Kind != abi.Indirect {
			t.Errorf("%s: a 24-byte result is %s", test.target, info(t, *spec.Return).Kind)
		}
	}
}

// TestForeignPositions covers the rejected foreign positions, reference
// adaptation, promoted variadic arguments and the zero-sized value.
// Rules: rules/platform/abi.md — §§8,16–19,21,24; package25 §§13,17–18,22,47,60.
func TestForeignPositions(t *testing.T) {
	linux, windows := fixtureNamed(t, "linux-amd64"), fixtureNamed(t, "windows-amd64")
	rejected := func(fixture modelFixture, convention abi.ConventionFamily, value cType, reason string) {
		t.Helper()
		_, err := fixture.plan(convention, nil, typeI32, value)
		var unsupported *abi.UnsupportedTransportError
		if !errors.As(err, &unsupported) || unsupported.Position.Index != 1 || !strings.Contains(err.Error(), reason) {
			t.Errorf("%s %s: error %v, want %q at parameter 1", convention, value.requirement.TypeIdentity, err, reason)
		}
	}
	rejected(linux, abi.ConventionC, typeString, "native string")
	rejected(linux, abi.ConventionSystem, structType("HasText", typeString), "native string")
	rejected(linux, abi.ConventionC, typeI256, "256-bit")
	rejected(windows, abi.ConventionC, typeI128, "128-bit")
	if _, err := linux.plan(abi.ConventionSec, &typeString, typeString, typeI256); err != nil {
		t.Errorf("native descriptors and wide integers must have a Sec transport: %v", err)
	}
	if _, err := linux.plan(abi.ConventionC, &typeI128, typeI128); err != nil {
		t.Errorf("the System V ABI carries 128-bit integers: %v", err)
	}
	reference := abi.ValueRequest{TypeIdentity: "ref Header", ForeignReference: true}
	spec := mustPlan(t, linux, abi.CallRequest{Callable: "c::inspect", Convention: abi.ConventionC, Parameters: []abi.ValueRequest{reference}})
	if parts := info(t, spec.Parameters[0]).Parts; len(parts) != 1 || parts[0].WidthBits != 64 || parts[0].Class != abi.IntegerClass {
		t.Errorf("a call-bounded foreign reference is one address, got %+v", parts)
	}
	if _, err := linux.model.BuildCallPlan(abi.CallRequest{Callable: "c::inspect", Convention: abi.ConventionC, Return: &reference}); err == nil {
		t.Error("a foreign result became a safe reference")
	}
	if _, err := linux.model.BuildCallPlan(abi.CallRequest{Callable: "main::f", Convention: abi.ConventionSec, Parameters: []abi.ValueRequest{reference}}); err == nil {
		t.Error("a native call erased a safe reference to an address")
	}
	if _, err := linux.model.BuildCallPlan(abi.CallRequest{Callable: "c::f", Convention: abi.ConventionC, Hidden: []abi.HiddenRole{abi.AllocationContextRole}}); err == nil {
		t.Error("a foreign call received a hidden allocation context")
	}
	empty := cType{requirement: layout.LayoutRequirement{TypeIdentity: "Empty", Kind: layout.LayoutStruct}}
	planned, err := linux.plan(abi.ConventionSec, &empty, empty, typeI32)
	if err != nil {
		t.Fatal(err)
	}
	emptySpec, _ := planned.Spec()
	if info(t, *emptySpec.Return).Kind != abi.Ignore || info(t, emptySpec.Parameters[0]).Kind != abi.Ignore || emptySpec.Parameters[1].Assignment.Registers[0].First != 0 {
		t.Errorf("a zero-sized value must transport nothing: %+v", emptySpec)
	}
	variadic := func(fixture modelFixture) abi.CallPlanSpec {
		return mustPlan(t, fixture, abi.CallRequest{Callable: "c::printf", Convention: abi.ConventionC, Variadic: true, Parameters: []abi.ValueRequest{fixture.value(typePtr)}, VarArgs: []abi.ValueRequest{fixture.value(typeF64), fixture.value(typeI32)}})
	}
	if spec := variadic(linux); spec.Stack.VariadicFloats == nil || *spec.Stack.VariadicFloats != 1 {
		t.Errorf("a System V variadic call reports its floating registers: %+v", spec.Stack)
	}
	if spec := variadic(fixtureNamed(t, "darwin-arm64")); spec.VarArgs[0].Assignment.Stack == nil || spec.VarArgs[1].Assignment.Stack == nil || spec.VarArgs[1].Assignment.Stack.OffsetBytes != 8 {
		t.Errorf("Darwin arm64 variadic arguments are on the stack: %+v", spec.VarArgs)
	}
	if spec := variadic(fixtureNamed(t, "linux-armv7")); spec.VarArgs[0].Assignment.Registers[0].Class != abi.IntegerClass || spec.VarArgs[0].Assignment.Registers[0].First != 2 {
		t.Errorf("an AAPCS32 variadic binary64 value starts at an even core register: %+v", spec.VarArgs)
	}
	if _, err := linux.model.ClassifyVarArg(abi.ConventionSec, "main::f", 0, linux.value(typeI32)); err == nil {
		t.Error("the native convention accepted a foreign variadic argument")
	}
}

// TestSignatureIdentity checks that the signature ignores names, follows every
// physical fact and survives storage, and that stale records are rejected.
// Rules: rules/platform/abi.md — §§31–37; package25 §§5,24–25,36–37,50.
func TestSignatureIdentity(t *testing.T) {
	linux := fixtureNamed(t, "linux-amd64")
	plan := func(fixture modelFixture, convention abi.ConventionFamily, result cType, parameters ...cType) abi.CallABIPlan {
		t.Helper()
		planned, err := fixture.plan(convention, &result, parameters...)
		if err != nil {
			t.Fatal(err)
		}
		return planned
	}
	base := plan(linux, abi.ConventionC, typeI32, structType("Customer", typeI64, typeF64))
	renamed := plan(linux, abi.ConventionC, typeI32, structType("Order", typeI64, typeF64))
	if base.Fingerprint() != renamed.Fingerprint() || base.Signature().CheckCompatible(renamed.Signature()) != nil {
		t.Error("nominal names changed the physical signature")
	}
	for name, other := range map[string]abi.CallABIPlan{
		"convention": plan(linux, abi.ConventionSystem, typeI32, structType("Customer", typeI64, typeF64)),
		"field kind": plan(linux, abi.ConventionC, typeI32, structType("Changed", typeI64, typeI64)),
		"extension":  plan(linux, abi.ConventionC, typeI16, structType("Customer", typeI64, typeF64)),
		"target":     plan(fixtureNamed(t, "linux-arm64"), abi.ConventionC, typeI32, structType("Customer", typeI64, typeF64)),
	} {
		var incompatible *abi.IncompatibleSignatureError
		if other.Fingerprint() == base.Fingerprint() || !errors.As(base.Signature().CheckCompatible(other.Signature()), &incompatible) {
			t.Errorf("a changed %s kept the signature", name)
		}
	}
	stored, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	var loaded abi.CallABIPlan
	if err := json.Unmarshal(stored, &loaded); err != nil || loaded.Fingerprint() != base.Fingerprint() || loaded.Signature().CheckCompatible(base.Signature()) != nil {
		t.Fatalf("stored plan did not survive: %v", err)
	}
	for name, change := range map[string][2]string{
		"schema":      {`"Schema":"` + abi.ABISchema + `"`, `"Schema":"sec-abi-0"`},
		"fingerprint": {base.Fingerprint(), "abi1:0"},
		"fact":        {`"ArgumentBytes":0`, `"ArgumentBytes":16`},
	} {
		text := strings.Replace(string(stored), change[0], change[1], 1)
		if text == string(stored) {
			t.Fatalf("%s: nothing changed", name)
		}
		var stale *abi.StalePlanError
		if err := json.Unmarshal([]byte(text), new(abi.CallABIPlan)); !errors.As(err, &stale) {
			t.Errorf("changed %s: error %v, want a stale plan", name, err)
		}
	}
}

// TestClassificationCacheIsTransparent compares cold and warm plans built in
// parallel and in different orders.
// Rules: package25 §§32,50,61; rules/platform/abi.md — §38.
func TestClassificationCacheIsTransparent(t *testing.T) {
	cache := abi.NewClassificationCache()
	var group sync.WaitGroup
	for _, name := range []string{"linux-amd64", "linux-arm64", "linux-armv7", "windows-amd64"} {
		cold := fixtureNamed(t, name)
		want := map[string]string{}
		for _, test := range abiCases(false) {
			if planned, err := cold.plan(abi.ConventionSec, test.result, test.parameters...); err != nil {
				t.Fatal(err)
			} else {
				want[test.name] = planned.Fingerprint()
			}
		}
		for worker := range 4 {
			warm := fixtureNamed(t, name)
			warm.model = warm.model.WithCache(cache)
			group.Add(1)
			go func() {
				defer group.Done()
				cases := abiCases(false)
				for index := range cases {
					test := cases[(index*7+worker)%len(cases)]
					planned, err := warm.plan(abi.ConventionSec, test.result, test.parameters...)
					if err != nil || planned.Fingerprint() != want[test.name] {
						t.Errorf("%s %s: warm plan differs from the cold one: %v", name, test.name, err)
					}
				}
			}()
		}
	}
	group.Wait()
}

// TestUnregisteredModelIsRejected keeps the target and host out of model
// selection.
// Rules: rules/platform/abi.md — §3; package25 §§6,60.
func TestUnregisteredModelIsRejected(t *testing.T) {
	definition := fixtureNamed(t, "linux-amd64").definition
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	plan.CABI.Name = "unknown-model"
	resolver, err := layout.NewResolver(plan, nil)
	if err != nil {
		t.Fatal(err)
	}
	var unresolved *abi.UnresolvedModelError
	if _, err := abi.ResolveModel(plan, resolver); !errors.As(err, &unresolved) || unresolved.CModel != "unknown-model" {
		t.Errorf("error %v, want an unresolved ABI model", err)
	}
	if err := (abi.ConventionFamily("stdcall")).Validate(); err == nil {
		t.Error("an unknown convention was accepted")
	}
}

// A stored plan with one changed byte is refused or still means the same
// contract; it never yields a different contract and never panics.
// Rules: rules/platform/abi.md — §§35–37; package25 §§37,46,61.
func TestDamagedPlansAreRejected(t *testing.T) {
	fixture := fixtureNamed(t, "linux-amd64")
	planned, err := fixture.plan(abi.ConventionC, &typeI64, structType("Pair", typeI64, typeF64), typeI32, structType("Large", arrayType(typeI32, 40)))
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(planned)
	if err != nil {
		t.Fatal(err)
	}
	refused := 0
	for index := range data {
		for _, replacement := range []byte{'0', '9', '"', '}', 'x', ' '} {
			damaged := append([]byte(nil), data...)
			damaged[index] = replacement
			var read abi.CallABIPlan
			if err := json.Unmarshal(damaged, &read); err != nil {
				refused++
				continue
			}
			if read.Fingerprint() != planned.Fingerprint() {
				t.Fatalf("byte %d as %q gives another contract", index, replacement)
			}
		}
	}
	if refused < len(data) {
		t.Fatalf("only %d of %d changes were refused", refused, 6*len(data))
	}
}
