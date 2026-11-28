package formatter

import "testing"

// The formatter preserves the canonical unsafe declaration forms and their
// modifier order, normalizes only spacing, and never adds or removes unsafe
// or invents `pub`, `unsafe struct` or `unsafe type`.
//
// Rules:
//   - rules/memory/unsafe.md — § 51(1)-(4)
func TestFormatPreservesUnsafeDeclarationForms(t *testing.T) {
	assertFormat(t,
		"module main\n\nunsafe   fn FromRaw(value: int) int {\n    return value\n}\n\nunsafe  extern  \"system\"  fn rawSysCall(number: int, argument1: uint64) int64\n\ntype Device struct {}\n\nimpl Device {\n    unsafe   fn Peek() int {\n        return 1\n    }\n}\n\nfn Use(device: Device) int {\n    unsafe {\n        let value := device.Peek()\n    }\n    return unsafe   FromRaw(2)\n}\n",
		"module main\n\nunsafe fn FromRaw(value: int) int {\n    return value\n}\n\nunsafe extern \"system\" fn rawSysCall(number: int, argument1: uint64) int64\n\ntype Device struct {}\n\nimpl Device {\n    unsafe fn Peek() int {\n        return 1\n    }\n}\n\nfn Use(device: Device) int {\n    unsafe {\n        let value := device.Peek()\n    }\n    return unsafe FromRaw(2)\n}\n")
	canonical := "module main\n\nunsafe fn FromRaw(value: int) int {\n    return value\n}\n\nunsafe extern \"C\" fn Foreign(value: int32) int32\n"
	assertFormat(t, canonical, canonical)
}
