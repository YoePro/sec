package sema

import "testing"

// A `.Ptr` raw address lets a raw-pointer Write change the binding, so a
// mutable local whose address is taken is never a stable constant: the
// comparison after the write stays a runtime condition, not S3001.
// Rules: rules/memory/raw_pointers.md — §§ 12, 17(7);
// rules/control-flow/flowcontrol_if.md — § 20.
func TestPtrAddressMakesBindingUnstable(t *testing.T) {
	source := `module main

fn main() int {
    let mut number := 40
    unsafe {
        let p := number.Ptr
        p.Write(42)
    }
    if number != 42 {
        return 1
    }
    return 0
}
`
	for _, err := range analyzeSource(t, source) {
		t.Errorf("unexpected diagnostic: %v", err)
	}
}
