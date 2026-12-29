package sema

import "testing"

// An unsafe Sec function is no C callback, whatever encloses the adapter: the
// foreign caller cannot establish its obligations. A safe function that does so
// itself is adapted.
// Rules: rules/platform/ffi.md — §§ 25, 58.5.
func TestUnsafeFunctionIsNoForeignCallback(t *testing.T) {
	prelude := `module main
extern "C" fn each(f: c::fn(int32) int32) void
unsafe fn Raw(value: int32) int32 { return value }
fn Checked(value: int32) int32 {
 if value == 0 { return 0 }
 unsafe { return Raw(value) }
}
`
	for _, test := range []struct{ name, body, message string }{
		{"direct", "fn X() void { each(c::callback(Raw)) }", "unsafe function Raw cannot be used as a function value"},
		{"inside unsafe", "fn X() void {\n unsafe { each(c::callback(Raw)) }\n}", "unsafe function Raw cannot be used as a function value"},
		{"safe adapter", "fn X() void { each(c::callback(Checked)) }", ""},
	} {
		t.Run(test.name, func(t *testing.T) { checkForeignBoundary(t, prelude+test.body+"\n", test.message) })
	}
}

// A foreign release has no release effect the compiler knows: not from its name,
// its trusted effect claims or its raw-pointer argument. The address stays an
// ordinary value, and a reference made from it stays the unsafe author's claim.
// Rules: rules/platform/ffi.md — §§ 58.2–58.5; rules/memory/destruction.md — § 15.4(7).
func TestForeignReleaseIsNoKnownRelease(t *testing.T) {
	for _, claims := range []string{"", "@noAlloc\n@noBlock\n@noPanic\n"} {
		analyzer, errors := analyzeSourceWithAnalyzerRaw(t, "module main\n"+claims+`unsafe extern "C" fn release(p: RawPtr[int32]) void
type Held struct { raw: RawPtr[int32], }
impl Held { free { unsafe { release(self.raw) } } }
fn Twice(p: RawPtr[int32]) void {
 unsafe {
  release(p)
  release(p)
  discard p.Read()
 }
}
fn Early(->owner: Held) void { unsafe { release(owner.raw) } }
`)
		if len(errors) != 0 {
			t.Fatalf("claims %q: %v", claims, errors)
		}
		retained := map[CallableID]bool{}
		for _, fact := range analyzer.escapeAnalysis.Facts() {
			if fact.Mode == EscapeModeForeignRetention {
				retained[fact.Callable] = true
				if !fact.Unknown {
					t.Errorf("claims %q: retention is a guess: %+v", claims, fact)
				}
			}
		}
		if len(retained) == 0 {
			t.Errorf("claims %q: an address given to foreign code has unknown retention", claims)
		}
	}
}
