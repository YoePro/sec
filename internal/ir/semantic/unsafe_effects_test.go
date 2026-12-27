package semantic

import (
	"strings"
	"testing"
)

const unsafeEffectsSource = `module main
 fn Pure(value: int) int { return value }
 unsafe fn Authorized(value: int) int { return value }
 @noPanic
 unsafe fn Promised(value: int) int { return value }
 unsafe fn Panicking() void { panic "still panics" }
 unsafe extern "C" fn Foreign() int32
 @noPanic
 unsafe extern "C" fn Trusted() int32
 fn Wrapper(value: int) int { return unsafe Authorized(value) }
`

// Authorization, observed effects and verified guarantees are independent.
// A pure unsafe function has no implicit guarantee; an unsafe panic remains a
// panic; a foreign guarantee is trusted only when explicitly declared.
// Rules: rules/compiler/semantic_ir.md — §52(1)-(6), §55(3);
// rules/memory/unsafe.md — §§15-18.
func TestUnsafeEffectsStayIndependent(t *testing.T) {
	module, err := analyzedModule(t, unsafeEffectsSource, 19)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name            string
		unsafe, noPanic bool
		allocation      string
	}{
		{"Pure", false, false, "allocation-free"},
		{"Authorized", true, false, "allocation-free"},
		{"Promised", true, true, "allocation-free"},
		{"Panicking", true, false, "allocation-free"},
		{"Foreign", true, false, "unknown"},
		{"Trusted", true, true, "unknown"},
		{"Wrapper", false, false, "allocation-free"},
	} {
		fn := loopFunction(t, module, tc.name)
		if fn.Unsafe != tc.unsafe || fn.NoPanic != tc.noPanic || fn.MayAllocate != tc.allocation {
			t.Fatalf("%s: unsafe=%v noPanic=%v allocation=%q", tc.name, fn.Unsafe, fn.NoPanic, fn.MayAllocate)
		}
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	if len(panicOperations(loopFunction(t, module, "Panicking"))) != 1 {
		t.Fatal("unsafe erased panic")
	}
	wrapper := loopFunction(t, module, "Wrapper")
	found := false
	for _, block := range wrapper.Blocks {
		for _, op := range block.Operations {
			if op.Kind == OpDirectCall {
				found = op.UnsafeAuthorization != nil
			}
		}
	}
	if !found || wrapper.Unsafe {
		t.Fatal("direct authorization lost or propagated to safe wrapper")
	}
	text := Format(module)
	for _, name := range []string{"Authorized", "Promised", "Panicking", "Foreign", "Trusted"} {
		line := ""
		for _, candidate := range strings.Split(text, "\n") {
			if strings.Contains(candidate, " "+name+"(") {
				line = candidate
				break
			}
		}
		if !strings.Contains(line, " unsafe") {
			t.Fatalf("unsafe status missing for %s: %s", name, text)
		}
		if name == "Trusted" && !strings.Contains(line, "noPanic(trusted foreign contract)") {
			t.Fatal("foreign guarantee hidden", line)
		}
	}
	// Contradictory @noPanic still fails under either unsafe setting.
	panicFn := loopFunction(t, module, "Panicking")
	panicFn.NoPanic, panicFn.NoPanicSource = true, "written"
	for _, authorization := range []bool{false, true} {
		panicFn.Unsafe = authorization
		if err := Verify(module); err == nil || !strings.Contains(err.Error(), "@noPanic") {
			t.Fatalf("unsafe=%v: %v", authorization, err)
		}
	}
}

// A guarantee is verified through the calls it covers: a callee that panics
// and a foreign callee without its trusted contract contradict it, whatever
// unsafe authorization the call has.
// Rules: rules/memory/unsafe.md — §§ 18, 48(4); rules/errors/panic.md — § 21.
func TestTrustedGuaranteesAreVerifiedThroughCalls(t *testing.T) {
	const source = `module main

unsafe fn Fails(value: int) int {
    discard value
    panic "no"
}

unsafe extern "C" fn Foreign(value: int32) int32

@noPanic
unsafe extern "C" fn Trusted(value: int32) int32

fn CallsFails(value: int) int {
    return unsafe Fails(value)
}

fn CallsForeign(value: int32) int32 {
    return unsafe Foreign(value)
}

fn CallsTrusted(value: int32) int32 {
    return unsafe Trusted(value)
}
`
	for name, want := range map[string]string{
		"CallsFails": "call of Fails", "CallsForeign": "foreign Foreign without a trusted @noPanic contract", "CallsTrusted": "",
	} {
		module, err := analyzedModule(t, source, 19)
		if err != nil {
			t.Fatal(err)
		}
		fn := loopFunction(t, module, name)
		fn.NoPanic, fn.NoPanicSource = true, "written"
		err = Verify(module)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v, want %q", name, err, want)
		}
	}
}
