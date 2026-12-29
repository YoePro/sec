package main

import (
	"fmt"

	"sec/internal/sema"
)

// foreignStructHoverSuffix tells that a struct has the stored form of its C
// declaration, or that its size is unknown.
// Rules: rules/platform/ffi.md — §§ 15–17; rules/tooling/lsp.md — "Hover".
func foreignStructHoverSuffix(typ sema.Type) string {
	switch {
	case typ.ForeignIncomplete:
		return "\n\nIncomplete C struct: its size and fields are not known here. Use it behind `RawPtr`, or as a `ref` or `ref mut` parameter."
	case typ.ForeignUnion:
		return "\n\nC union: the members share one storage. Nothing records which member was stored."
	case typ.ForeignABI == "C":
		return "\n\nC struct: fields are placed as the C compiler of the target places them."
	}
	return ""
}

// foreignUnionMemberSuffix marks a member whose access is foreign union access.
// Rules: rules/platform/ffi.md — § 18; rules/tooling/lsp.md — "Hover".
func foreignUnionMemberSuffix(union bool) string {
	if !union {
		return ""
	}
	return "\n\nForeign union access: the compiler does not know whether this member was the one stored."
}

// bitfieldWidthDisplay writes the width of a C bitfield after its type.
// Rules: rules/platform/ffi.md — § 20; rules/tooling/lsp.md — "Hover".
func bitfieldWidthDisplay(field sema.StructField) string {
	if !field.IsBitfield() {
		return ""
	}
	return fmt.Sprintf(" bit[%d]", field.BitWidth)
}

// bitfieldHoverSuffix tells which values a C bitfield holds and what it lacks,
// and what a C flexible-array member stands for.
// Rules: rules/platform/ffi.md — §§ 20, 22; rules/tooling/lsp.md — "Hover".
func bitfieldHoverSuffix(field sema.StructField) string {
	if field.ForeignFlexible {
		return "\n\nC flexible-array member: the elements follow the struct in the C allocation, and nothing here records how many. Use its address, `Ptr`."
	}
	if !field.IsBitfield() {
		return ""
	}
	values := ""
	if minimum, maximum, ok := field.BitfieldInterval(); ok {
		values = fmt.Sprintf(" Holds %s to %s.", minimum, maximum)
	}
	return "\n\nC bitfield: placed as the C compiler of the target places it, and not independently addressable." + values
}

// structFieldTypeName is the declared type of a struct field.
// Rules: rules/platform/ffi.md — § 22; rules/tooling/lsp.md — "Hover".
func structFieldTypeName(field sema.StructField) string {
	if field.ForeignFlexible {
		return field.TypeText()
	}
	return lspTypeName(field.Type)
}
