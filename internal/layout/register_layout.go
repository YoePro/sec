package layout

import (
	"fmt"
	"math/big"
)

// resolveRegister stores a detached register[N] value in exactly the whole
// bytes that hold N bits, ceil(N/8), with alignment 1: a register in a file
// header or a network packet never takes or causes padding (owner decision
// 2026-12-22). The declared byte order, or the plan's when none is written,
// orders those bytes; when N is no multiple of 8 the unused high bits of the
// value are zero.
// Rules: rules/memory/layout.md — §§ 17(6)–(8); rules/declarations/registers.md
// — §§ 8, 12.3.
func (r *Resolver) resolveRegister(base ResolvedLayout, key string, requirement LayoutRequirement) LayoutID {
	n := requirement.RegisterBitWidth
	if n == 0 {
		base.Completeness, base.Missing = LayoutInvalid, []string{"register without a width of 1..65535 bits"}
		return r.publish(base, key)
	}
	switch requirement.RegisterByteOrder {
	case "":
		base.ByteOrder = r.plan.Endianness
	case "little-endian":
		base.ByteOrder = LittleEndian
	case "big-endian":
		base.ByteOrder = BigEndian
	default:
		base.Completeness, base.Missing = LayoutInvalid, []string{fmt.Sprintf("unknown register byte order %q", requirement.RegisterByteOrder)}
		return r.publish(base, key)
	}
	base.Completeness, base.OpenBitWidth = LayoutComplete, n
	base.SizeBytes, base.AlignBytes = big.NewInt((int64(n)+7)/8), big.NewInt(1)
	base.ValidBitPattern = fmt.Sprintf("all %d-bit patterns", n)
	if n%8 != 0 {
		base.ValidBitPattern = fmt.Sprintf("all %d-bit patterns; the %d unused high bits are zero", n, 8-n%8)
	}
	base.Provenance = fmt.Sprintf("register[%d] in exact bytes, %s (layout.md §17(6)–(8))", n, base.ByteOrder)
	return r.publish(base, key)
}

// checkRegister accepts every N-bit pattern and rejects a set unused high bit.
// Rules: rules/memory/layout.md — § 17(8).
func checkRegister(layout ResolvedLayout, path string, bytes []byte) RepresentationCheck {
	value := unsignedIn(layout.ByteOrder, bytes)
	if value.BitLen() > int(layout.OpenBitWidth) {
		return RepresentationCheck{Verdict: RepresentationInvalid, Path: path, Reason: fmt.Sprintf("value %s sets bits above register[%d] of %s", value, layout.OpenBitWidth, layout.TypeIdentity)}
	}
	return RepresentationCheck{Verdict: RepresentationValid}
}
