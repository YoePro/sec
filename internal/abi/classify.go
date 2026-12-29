package abi

import (
	"encoding/json"
	"fmt"

	"sec/internal/layout"
)

// consecutiveAttribute marks a direct value whose parts must occupy
// consecutive resources or go to the stack as one block.
const consecutiveAttribute = "consecutive"

// ValueRequest names one concrete value crossing a call boundary: its
// semantic identity, the published layout of its type and, for a foreign
// reference parameter, the approved call-bounded address adaptation.
// Rules: package25 §§10,32; rules/platform/abi.md — §§8,21.
type ValueRequest struct {
	TypeIdentity string
	Layout       layout.LayoutID
	// ForeignReference selects the foreign address representation of a
	// call-bounded reference FFI legality has already approved.
	ForeignReference bool
}

// ClassificationRequest is one position-aware classification.
// Rules: package25 §§10,32; rules/platform/abi.md — §8.
type ClassificationRequest struct {
	Convention ConventionFamily
	Position   SourcePosition
	Value      ValueRequest
	// Variadic tells that the callable has foreign variadic arguments, which
	// some models also apply to its named parameters.
	Variadic bool
}

// UnsupportedTransportError reports a value the selected ABI does not
// transport in this exact position. No other representation is substituted.
// Rules: rules/platform/abi.md — §§18–19; package25 §§8,13,42.
type UnsupportedTransportError struct {
	Model, TypeIdentity, Reason string
	Position                    SourcePosition
}

func (failure *UnsupportedTransportError) Error() string {
	position := string(failure.Position.Kind)
	if failure.Position.Kind != ReturnPosition {
		position = fmt.Sprintf("%s %d", position, failure.Position.Index)
	}
	return fmt.Sprintf("%s: %s of type %s has no transport under ABI model %s: %s", failure.Position.CallableIdentity, position, failure.TypeIdentity, failure.Model, failure.Reason)
}

// Classification is the immutable answer of one position-aware request. The
// alternative applies only when whole-call assignment cannot give every
// primary part its register, and only where the model defines one.
// Rules: rules/platform/abi.md — §§8–15,25; package25 §§10–12,23,33.
type Classification struct {
	primary     ABIArgInfo
	alternative *ABIArgInfo
	// Representation is the structural identity of the classified layout.
	Representation string
}

// Info returns the classification record of the unconstrained position.
// Rules: package25 §33.
func (classification Classification) Info() ABIArgInfo { return classification.primary }

// Alternative returns the record used after register exhaustion, if any.
// Rules: rules/platform/abi.md — §25; package25 §23.
func (classification Classification) Alternative() (ABIArgInfo, bool) {
	if classification.alternative == nil {
		return ABIArgInfo{}, false
	}
	return *classification.alternative, true
}

// ClassifyParameter classifies one explicit parameter.
// Rules: rules/platform/abi.md — §8; package25 §10.
func (model *Model) ClassifyParameter(convention ConventionFamily, callable string, index uint32, value ValueRequest) (Classification, error) {
	return model.Classify(ClassificationRequest{Convention: convention, Position: SourcePosition{CallableIdentity: callable, Kind: ParameterPosition, Index: index}, Value: value})
}

// ClassifyReturn classifies the result of a callable.
// Rules: rules/platform/abi.md — §§8,12; package25 §§10,25.
func (model *Model) ClassifyReturn(convention ConventionFamily, callable string, value ValueRequest) (Classification, error) {
	return model.Classify(ClassificationRequest{Convention: convention, Position: SourcePosition{CallableIdentity: callable, Kind: ReturnPosition}, Value: value})
}

// ClassifyVarArg classifies one already promoted foreign variadic argument.
// Rules: rules/platform/abi.md — §§8,24; package25 §§10,22.
func (model *Model) ClassifyVarArg(convention ConventionFamily, callable string, index uint32, value ValueRequest) (Classification, error) {
	return model.Classify(ClassificationRequest{Convention: convention, Position: SourcePosition{CallableIdentity: callable, Kind: VarArgPosition, Index: index}, Value: value, Variadic: true})
}

// Classify resolves one value at one call position under the model.
// Rules: rules/platform/abi.md — §§6–19,24; package25 §§8–18.
func (model *Model) Classify(request ClassificationRequest) (Classification, error) {
	convention, err := model.conventions.PhysicalConvention(request.Convention)
	if err != nil {
		return Classification{}, err
	}
	foreign := request.Convention != ConventionSec
	reject := func(reason string) (Classification, error) {
		return Classification{}, &UnsupportedTransportError{Model: convention.Model, TypeIdentity: request.Value.TypeIdentity, Position: request.Position, Reason: reason}
	}
	if request.Position.Kind == VarArgPosition && !foreign {
		return reject("the native Sec convention has no foreign variadic position")
	}
	value, err := model.shapeOf(request.Value.Layout)
	if request.Value.ForeignReference {
		if !foreign || request.Position.Kind != ParameterPosition {
			return reject("a reference is adapted to an address only as a call-bounded foreign parameter")
		}
		word := model.physical.word
		value, err = shape{size: word, align: word, memberAlign: word, scalar: true, wide: word * 8, leaves: []leaf{{size: word}}, identity: fmt.Sprintf("s%d/a%d/foreign-address", word, word)}, nil
	}
	if err != nil {
		return Classification{}, err
	}
	if foreign {
		switch {
		case value.native != "":
			return reject("a native " + value.native + " has no foreign representation")
		case value.wide > 128:
			return reject(fmt.Sprintf("the foreign ABI defines no %d-bit integer", value.wide))
		case value.wide > 64 && !model.physical.foreignInt128:
			return reject("the foreign ABI defines no 128-bit integer")
		case model.physical.algorithm == algorithmRISCV && model.physical.floats != 0 && value.bitfields && value.hasFloating() && value.size <= 2*model.physical.word:
			// The psABI flattens each bitfield as a member of its own.
			return reject("a small struct with both a floating member and C bitfields")
		case model.physical.algorithm == algorithmAAPCS32 && request.Position.Kind != ReturnPosition &&
			value.size > expandedShapeBytes && value.memberAlign < value.align:
			// The callee would have to move the copy to an aligned address.
			return reject("a large struct with its own minAlign has no aligned place among the arguments")
		}
	}
	key, err := model.cacheKey(request, value)
	if err != nil {
		return Classification{}, err
	}
	primary, alternative, hit := model.cache.lookup(key)
	if !hit {
		primary, alternative = classifier{model: model.physical, value: value, position: request.Position, variadic: request.Variadic}.classify()
		model.cache.store(key, primary, alternative)
	}
	// A cached record belongs to its transport, never to a source position.
	primary.Position = request.Position
	if alternative != nil {
		alternative.Position = request.Position
	}
	result := Classification{Representation: value.identity}
	if result.primary, err = NewABIArgInfo(primary); err != nil {
		return Classification{}, err
	}
	if alternative != nil {
		info, err := NewABIArgInfo(*alternative)
		if err != nil {
			return Classification{}, err
		}
		result.alternative = &info
	}
	return result, nil
}

// classifier evaluates one value under one physical model.
type classifier struct {
	model    physicalModel
	value    shape
	position SourcePosition
	variadic bool
}

func (c classifier) returned() bool { return c.position.Kind == ReturnPosition }

func (c classifier) spec(kind PassingKind, provenance string) ABIArgSpec {
	spec := ABIArgSpec{Kind: kind, Position: c.position, Provenance: c.model.name + ": " + provenance}
	if kind != Ignore {
		spec.AlignmentBytes = max(c.value.align, 1)
	}
	return spec
}

// part describes the bytes [offset, offset+size) of the value.
func (c classifier) part(class MachineClass, offset, size uint64) ABIValuePartSpec {
	return ABIValuePartSpec{OffsetBits: offset * 8, WidthBits: size * 8, Class: class, AlignmentBytes: 1, Extension: NoExtension, SemanticFieldPath: append([]uint32(nil), c.value.path(offset, size)...)}
}

func (c classifier) direct(provenance string, parts ...ABIValuePartSpec) ABIArgSpec {
	spec := c.spec(Direct, provenance)
	spec.Parts = parts
	return spec
}

func (c classifier) block(provenance string, parts ...ABIValuePartSpec) ABIArgSpec {
	spec := c.direct(provenance, parts...)
	if len(parts) > 1 {
		spec.Attributes = []TransportAttribute{{Name: consecutiveAttribute}}
	}
	return spec
}

// memory passes the whole value by value in the outgoing stack area.
func (c classifier) memory(provenance string) ABIArgSpec {
	return c.direct(provenance, c.part(MemoryClass, 0, c.value.size))
}

// indirect passes the address of compiler-owned storage.
func (c classifier) indirect(provenance string) ABIArgSpec {
	spec := c.spec(Indirect, provenance)
	if c.returned() {
		spec.Indirect = &IndirectTransport{Role: ReturnStorage, CopyOut: true}
	} else {
		spec.Indirect = &IndirectTransport{Role: ArgumentTemporary, CopyIn: true}
	}
	return spec
}

// scalar transports a scalar in one part with the model's extension.
func (c classifier) scalar(class MachineClass, provenance string) ABIArgSpec {
	part := c.part(class, 0, c.value.size)
	if class == IntegerClass && !c.value.floating {
		narrow := c.value.size < 4 && c.model.callerExtends
		switch {
		case narrow && c.value.signed, c.value.size == 4 && c.model.wordExtends:
			part.Extension = SignExtension
		case narrow:
			part.Extension = ZeroExtension
		}
	}
	return c.direct(provenance, part)
}

// words splits the value into parts of unit bytes.
func (c classifier) words(unit uint64) []ABIValuePartSpec {
	var parts []ABIValuePartSpec
	for offset := uint64(0); offset < c.value.size; offset += unit {
		parts = append(parts, c.part(IntegerClass, offset, min(unit, c.value.size-offset)))
	}
	return parts
}

// members lists the parts of a homogeneous floating aggregate.
func (c classifier) members(size uint64, count int) []ABIValuePartSpec {
	parts := make([]ABIValuePartSpec, count)
	for index := range parts {
		parts[index] = c.part(FloatingClass, uint64(index)*size, size)
	}
	return parts
}

// classify returns the record for this position and, where the model has a
// different form after register exhaustion, that alternative.
// Rules: rules/platform/abi.md — §§9–15; package25 §§11–15.
func (c classifier) classify() (ABIArgSpec, *ABIArgSpec) {
	if c.value.size == 0 {
		return c.spec(Ignore, "a zero-sized value transports nothing"), nil
	}
	switch c.model.algorithm {
	case algorithmSysV:
		return c.sysv()
	case algorithmWin64:
		return c.win64(), nil
	case algorithmAAPCS64:
		return c.aapcs64(), nil
	case algorithmAAPCS32:
		return c.aapcs32(), nil
	case algorithmRISCV:
		return c.riscv()
	default:
		return c.wasm(), nil
	}
}

// sysv classifies by eightbytes: at most two, each floating only when every
// scalar in it is floating.
// Rules: rules/platform/abi.md — §15; package25 §15.
func (c classifier) sysv() (ABIArgSpec, *ABIArgSpec) {
	inMemory := func(reason string) ABIArgSpec {
		if c.returned() {
			return c.indirect(reason)
		}
		return c.memory(reason)
	}
	if c.value.size > 16 {
		return inMemory("a value above two eightbytes is in memory"), nil
	}
	for _, member := range c.value.leaves {
		if member.offset%member.size != 0 {
			return inMemory("an unaligned member puts the value in memory"), nil
		}
	}
	if c.value.extended() {
		return c.extendedValue(inMemory)
	}
	if c.value.scalar && c.value.size <= 8 {
		class := IntegerClass
		if c.value.floating {
			class = FloatingClass
		}
		primary := c.scalar(class, "one eightbyte scalar")
		return primary, nil
	}
	var parts []ABIValuePartSpec
	for offset := uint64(0); offset < c.value.size; offset += 8 {
		class, end := MachineClass(""), uint64(0)
		for _, member := range c.value.leaves {
			if member.offset >= offset+8 || member.offset+member.size <= offset {
				continue
			}
			end = max(end, member.offset+member.size-offset)
			if !member.floating {
				class = IntegerClass
			} else if class == "" {
				class = FloatingClass
			}
		}
		switch class {
		case IntegerClass:
			parts = append(parts, c.part(class, offset, min(8, c.value.size-offset)))
		case FloatingClass:
			size := uint64(8)
			if end <= 4 {
				size = 4
			}
			parts = append(parts, c.part(class, offset, size))
		}
	}
	if len(parts) == 0 {
		return c.spec(Ignore, "a value without scalar content transports nothing"), nil
	}
	primary := c.direct("eightbyte classification", parts...)
	if c.returned() {
		return primary, nil
	}
	alternative := c.memory("the eightbytes do not all fit the remaining registers")
	return primary, &alternative
}

// win64 passes 1, 2, 4 and 8 byte values in one slot, everything else by
// address.
// Rules: rules/platform/abi.md — §15; package25 §15.
func (c classifier) win64() ABIArgSpec {
	switch c.value.size {
	case 1, 2, 4, 8:
		if c.value.scalar && c.value.floating {
			return c.scalar(FloatingClass, "one slot scalar")
		}
		return c.direct("one slot value", c.part(IntegerClass, 0, c.value.size))
	}
	return c.indirect("a value that is not 1, 2, 4 or 8 bytes is passed by address")
}

// aapcs64 passes homogeneous floating aggregates by member, values up to two
// words in general registers and larger ones by address.
// Rules: rules/platform/abi.md — §15; package25 §15.
func (c classifier) aapcs64() ABIArgSpec {
	integersOnly := c.variadic && c.model.variadicIntegers
	if c.value.scalar && c.value.size <= 16 {
		if c.value.floating {
			if integersOnly {
				return c.scalar(IntegerClass, "a floating argument of a variadic call is an integer")
			}
			return c.scalar(FloatingClass, "floating scalar")
		}
		return c.scalar(IntegerClass, "integer scalar")
	}
	if size, count, ok := c.value.homogeneous(); ok && !integersOnly {
		c.value.align = c.value.memberAlign
		return c.block("homogeneous floating aggregate", c.members(size, count)...)
	}
	if c.value.size > 16 {
		return c.indirect("a composite above two words is passed by address")
	}
	c.value.align = c.value.memberAlign
	if c.value.align >= 16 {
		return c.direct("a two-word aligned composite is one register pair", c.part(IntegerClass, 0, c.value.size))
	}
	spec := c.block("composite in general registers", c.words(8)...)
	spec.AlignmentBytes = max(spec.AlignmentBytes, 8)
	return spec
}

// aapcs32 passes homogeneous floating aggregates in VFP registers where the
// variant has them and every other composite as words, which may be split
// between registers and stack.
// Rules: rules/platform/abi.md — §§15,25; package25 §§15,23.
func (c classifier) aapcs32() ABIArgSpec {
	hard := c.model.floats != 0 && !(c.variadic && c.model.variadicIntegers)
	if c.value.scalar && c.value.size <= 8 {
		if c.value.floating && hard {
			return c.scalar(FloatingClass, "VFP scalar")
		}
		return c.scalar(IntegerClass, "core register scalar")
	}
	if size, count, ok := c.value.homogeneous(); ok && hard {
		c.value.align = c.value.memberAlign
		return c.block("homogeneous VFP aggregate", c.members(size, count)...)
	}
	if c.returned() {
		if c.value.size <= 4 {
			return c.direct("composite of at most one word", c.part(IntegerClass, 0, c.value.size))
		}
		return c.indirect("a composite above one word is returned in storage")
	}
	if c.value.size > expandedShapeBytes {
		return c.memory("a large composite is copied to registers and stack")
	}
	unit := uint64(4)
	c.value.align = c.value.memberAlign
	if c.value.align >= 8 {
		unit = 8
	}
	return c.direct("composite in core register words", c.words(unit)...)
}

// riscv passes one or two floating members in floating registers when they
// are available, values up to two words in integer registers and larger ones
// by address.
// Rules: rules/platform/abi.md — §§15,25; package25 §§15,23.
func (c classifier) riscv() (ABIArgSpec, *ABIArgSpec) {
	word := c.model.word
	integer := func() ABIArgSpec {
		switch {
		case c.value.size > 2*word:
			return c.indirect("a value above two words is passed by address")
		case c.value.scalar:
			return c.scalar(IntegerClass, "integer register scalar")
		case c.value.align >= 2*word:
			return c.direct("a two-word aligned composite", c.part(IntegerClass, 0, c.value.size))
		}
		return c.direct("composite in integer registers", c.words(word)...)
	}
	if c.model.floats == 0 || c.position.Kind == VarArgPosition || c.value.variant || c.value.overlapping || c.value.size > 2*word || len(c.value.leaves) > 2 {
		return integer(), nil
	}
	floating := false
	parts := make([]ABIValuePartSpec, len(c.value.leaves))
	for index, member := range c.value.leaves {
		// The psABI pairs a floating member only with a floating or integer
		// one; an address is neither.
		if member.address || member.size > word || member.offset%member.size != 0 {
			return integer(), nil
		}
		class := IntegerClass
		if member.floating {
			class, floating = FloatingClass, true
		}
		parts[index] = c.part(class, member.offset, member.size)
	}
	if !floating {
		return integer(), nil
	}
	alternative := integer()
	return c.direct("floating members in floating registers", parts...), &alternative
}

// wasm passes scalars and single-scalar aggregates directly, everything else
// by address.
// Rules: rules/platform/abi.md — §15; package25 §15.
func (c classifier) wasm() ABIArgSpec {
	class := func(floating bool) MachineClass {
		if floating {
			return FloatingClass
		}
		return IntegerClass
	}
	if c.value.scalar && c.value.size <= 8 {
		return c.scalar(class(c.value.floating), "one value-type scalar")
	}
	single := !c.value.variant && len(c.value.leaves) == 1 && c.value.leaves[0].size == c.value.size
	if single && c.value.size == 16 && !c.returned() {
		return c.direct("a 128-bit integer is two values", c.words(8)...)
	}
	if single && !c.value.scalar && c.value.size <= 8 {
		return c.direct("a single-scalar aggregate is its scalar", c.part(class(c.value.leaves[0].floating), 0, c.value.size))
	}
	if c.value.singleBitfield() && c.value.size <= 8 {
		return c.direct("an aggregate of one bitfield is its base type", c.part(IntegerClass, 0, c.value.size))
	}
	return c.indirect("an aggregate is passed by address")
}

// canonicalJSON is the one deterministic encoding of identities and
// signatures: ordered structs and slices only, never maps.
// Rules: rules/platform/abi.md — §§32,34; package25 §36.
func canonicalJSON(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}
