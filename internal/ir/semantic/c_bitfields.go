package semantic

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"

	"sec/internal/layout"
	"sec/internal/sema"
)

// Producers treat a C bitfield as an ordinary field of its C base type. This
// pass then gives the bitfields that share bytes one stored field, a register
// value of exactly those bytes, and turns every read and write of a bitfield
// into a read or write of its bits there. Field identities do not change: a
// bitfield whose bytes belong to an earlier one is a field of zero bytes.

// BitfieldDefinition retains one C bitfield of a struct or union: its base
// type and width, and the bits of the field Storage that hold it.
// Rules: rules/platform/ffi.md — §§ 20, 50.
type BitfieldDefinition struct {
	Field    StructFieldID
	Base     TypeID
	Width    uint16
	Storage  StructFieldID
	FirstBit uint16
}

// loweredBitfield is a bitfield with the types its operations need.
type loweredBitfield struct {
	BitfieldDefinition
	// storage is the register type of the shared bytes, slot the register
	// field of this bitfield and bits its nested register type; bits is zero
	// for a boolean bitfield.
	storage, bits TypeID
	slot          RegisterFieldID
}

// bitfieldPass rewrites one module.
type bitfieldPass struct {
	b         *builder
	structs   map[TypeID]map[StructFieldID]loweredBitfield
	boolType  TypeID
	byteType  TypeID
	emptyType TypeID
	// types and next belong to the function being rewritten.
	types map[ValueID]TypeID
	next  ValueID
	out   []Operation
}

// lowerBitfields runs the pass. A struct without a resolved layout keeps its
// logical fields; its emission is refused with the missing layout.
// Rules: rules/platform/ffi.md — §§ 20, 50; rules/memory/layout.md — § 17(6)–(8).
func (b *builder) lowerBitfields() error {
	pass := &bitfieldPass{b: b, structs: map[TypeID]map[StructFieldID]loweredBitfield{}}
	for index := range b.module.Structs {
		if err := pass.storeFields(&b.module.Structs[index]); err != nil {
			return err
		}
	}
	if len(pass.structs) == 0 {
		return nil
	}
	for _, fn := range b.module.Functions {
		if fn != nil {
			if err := pass.rewrite(fn); err != nil {
				return err
			}
		}
	}
	return nil
}

// storeFields replaces the bitfields of one definition by their storage.
// Rules: rules/platform/ffi.md — §§ 20, 50.
func (p *bitfieldPass) storeFields(definition *StructDefinition) error {
	if definition.ForeignABI == "" {
		return nil
	}
	source, ok := p.b.sourceTypeOf(definition.TypeID)
	if !ok {
		return nil
	}
	fact, ok := p.b.analyzer.ResolvedLayoutFactOf(source)
	if !ok || !fact.Layout.Bitfields || !fact.Layout.Complete() || len(fact.Layout.Fields) != len(definition.Fields) {
		return nil
	}
	if p.b.maxPackage < registerLoweringPackage {
		return &UnsupportedFeatureError{Feature: "C bitfields of " + definition.Name, Package: p.b.maxPackage}
	}
	types := p.b.module.Types
	var err error
	if p.boolType, err = p.b.internType(sema.Type{Name: "bool", Kind: sema.BoolType}); err != nil {
		return err
	}
	empty := sema.EmptyByteArrayType()
	if p.byteType, err = p.b.internType(*empty.Element); err != nil {
		return err
	}
	if p.emptyType, err = p.b.internType(empty); err != nil {
		return err
	}
	members := map[int][]layout.ResolvedFieldLayout{}
	for _, field := range fact.Layout.Fields {
		if field.Bitfield != nil {
			members[field.Bitfield.Storage] = append(members[field.Bitfield.Storage], field)
		}
	}
	lowered := map[StructFieldID]loweredBitfield{}
	for index, field := range fact.Layout.Fields {
		shared := members[index]
		if len(shared) == 0 {
			continue
		}
		if index >= len(fact.FieldSizes) {
			return fmt.Errorf("the bytes of C bitfield %s.%s have no layout", definition.Name, field.Name)
		}
		storage, slots := p.storageRegister(definition, uint16(fact.FieldSizes[index].Uint64()*8), shared)
		for position, member := range shared {
			entry := loweredBitfield{storage: storage, slot: slots[position], BitfieldDefinition: BitfieldDefinition{Field: StructFieldID(member.Index),
				Base: definition.Fields[member.Index].Type, Width: member.Bitfield.Width, Storage: StructFieldID(index), FirstBit: member.Bitfield.FirstBit}}
			if !typeHasKind(types, entry.Base, TypeBool) {
				entry.bits = p.bitsRegister(entry.Width)
			}
			lowered[entry.Field] = entry
		}
	}
	for index := range definition.Fields {
		entry, ok := lowered[StructFieldID(index)]
		if !ok {
			continue
		}
		definition.Bitfields = append(definition.Bitfields, entry.BitfieldDefinition)
		definition.Fields[index].Type = p.emptyType
		if entry.Storage == entry.Field {
			definition.Fields[index].Type = entry.storage
		}
	}
	if len(lowered) != 0 {
		p.structs[definition.TypeID] = lowered
	}
	return nil
}

// unsignedCarrier interns uintN.
// Rules: rules/declarations/registers.md — § 12.2.
func unsignedCarrier(types *TypeTable, width uint16) TypeID {
	return types.Intern(Type{Kind: TypeUint, Name: "uint" + strconv.Itoa(int(width)), BitWidth: width})
}

// registerFieldCarrier is the value type of a register field without a unit.
// Rules: rules/declarations/registers.md — § 12.2.
func (p *bitfieldPass) registerFieldCarrier(width uint16) TypeID {
	if width == 1 {
		return p.boolType
	}
	return unsignedCarrier(p.b.module.Types, smallestUnsignedCarrier(width))
}

// defineRegister publishes a compiler register once. Its identity is its bit
// layout, so equal layouts of different C types share it.
// Rules: rules/platform/ffi.md — § 20; rules/memory/layout.md — § 17(6)–(8).
func (p *bitfieldPass) defineRegister(name string, width uint16, fields []RegisterFieldDefinition, at Location) TypeID {
	types := p.b.module.Types
	typeID := types.Intern(Type{Kind: TypeRegister, Name: name, Identity: "c-bitfield::" + name, BitWidth: width})
	if _, defined := registerDefinition(p.b.module, typeID); defined {
		return typeID
	}
	for index := range fields {
		fields[index].ID = RegisterFieldID(index)
		fields[index].Access, fields[index].Shadow = string(sema.RegisterReadWrite), string(sema.RegisterNoShadow)
	}
	p.b.module.Registers = append(p.b.module.Registers, RegisterDefinition{TypeID: typeID, SymbolID: SymbolID("c-bitfield::" + name), Name: name, Width: width,
		AllocationOrder: "lsb-first", ByteOrder: "little-endian", Fields: fields, Location: at})
	return typeID
}

// bitsRegister is the value of one bitfield of width bits.
// Rules: rules/platform/ffi.md — § 20.
func (p *bitfieldPass) bitsRegister(width uint16) TypeID {
	return p.defineRegister(fmt.Sprintf("bits%d", width), width, []RegisterFieldDefinition{{Name: "value", Width: width, Type: p.registerFieldCarrier(width)}}, Location{})
}

// storageRegister is the register of the bytes that hold the given bitfields,
// with a reserved field for every gap, and the register field of each.
// Rules: rules/platform/ffi.md — § 20.
func (p *bitfieldPass) storageRegister(definition *StructDefinition, width uint16, members []layout.ResolvedFieldLayout) (TypeID, []RegisterFieldID) {
	var fields []RegisterFieldDefinition
	var slots []RegisterFieldID
	name, cursor := "storage", uint16(0)
	gap := func(end uint16) {
		for cursor < end {
			size := min(end-cursor, 256)
			fields = append(fields, RegisterFieldDefinition{Name: "_", BitOffset: cursor, Width: size, Type: p.registerFieldCarrier(size), Reserved: true})
			name += fmt.Sprintf("_r%d", size)
			cursor += size
		}
	}
	for index, member := range members {
		bits := member.Bitfield
		gap(bits.FirstBit)
		field := RegisterFieldDefinition{Name: fmt.Sprintf("bits%d", index), BitOffset: cursor, Width: bits.Width, Type: definition.Fields[member.Index].Type}
		suffix := "b"
		if !typeHasKind(p.b.module.Types, field.Type, TypeBool) {
			field.Type, suffix = p.bitsRegister(bits.Width), "n"
		}
		name += fmt.Sprintf("_%s%d", suffix, bits.Width)
		slots = append(slots, RegisterFieldID(len(fields)))
		fields = append(fields, field)
		cursor += bits.Width
	}
	gap(width)
	return p.defineRegister(name, width, fields, definition.Location), slots
}

// emit appends an operation with one new result.
// Rules: rules/compiler/semantic_ir.md — § 21(4).
func (p *bitfieldPass) emit(op Operation, typ TypeID) ValueID {
	id := p.next
	p.next++
	p.types[id] = typ
	op.Results = []Value{{ID: id, Type: typ, Ownership: OwnershipImmediate, Location: op.Location}}
	p.out = append(p.out, op)
	return id
}

// finish appends an operation that defines the value of a replaced one.
// Rules: rules/compiler/semantic_ir.md — § 21(4).
func (p *bitfieldPass) finish(op Operation, result Value) {
	p.types[result.ID] = result.Type
	op.Results = []Value{result}
	p.out = append(p.out, op)
}

// read defines result as the value of a bitfield in its storage, extended by
// the sign of its base type.
// Rules: rules/platform/ffi.md — § 20; rules/declarations/registers.md — § 12.3.
func (p *bitfieldPass) read(storage ValueID, field loweredBitfield, result Value, at Location) {
	extract := Operation{Kind: OpRegisterValueExtract, Operands: []ValueID{storage}, RegisterField: field.slot, Location: at}
	if field.bits == 0 {
		p.finish(extract, result)
		return
	}
	carrier := integerCarrierOf(p.b.module.Types, field.Base)
	signed, _, _ := integerShape(p.b.module, carrier)
	convert := Operation{Kind: OpRegisterValueToBits, Operands: []ValueID{p.emit(extract, field.bits)}, Location: at,
		RegisterConversion: &RegisterConversionFacts{Register: field.bits, Signed: signed}}
	if carrier == field.Base {
		p.finish(convert, result)
		return
	}
	p.finish(Operation{Kind: OpNamedConvert, Operands: []ValueID{p.emit(convert, carrier)}, Location: at}, result)
}

// updated returns the storage with one bitfield replaced. Sema has proven that
// the value fits, so taking its low bits drops nothing.
// Rules: rules/platform/ffi.md — § 20.
func (p *bitfieldPass) updated(storage ValueID, field loweredBitfield, value ValueID, at Location) Operation {
	if field.bits != 0 {
		if carrier := integerCarrierOf(p.b.module.Types, field.Base); carrier != field.Base {
			value = p.emit(Operation{Kind: OpNamedConvert, Operands: []ValueID{value}, Location: at}, carrier)
		}
		value = p.emit(Operation{Kind: OpIntBitExtract, Operands: []ValueID{value}, Integer: big.NewInt(int64(field.Width)), Location: at},
			unsignedCarrier(p.b.module.Types, smallestUnsignedCarrier(field.Width)))
		value = p.emit(Operation{Kind: OpRegisterValueFromBits, Operands: []ValueID{value}, Location: at,
			RegisterConversion: &RegisterConversionFacts{Register: field.bits, Basis: string(sema.RegisterFitBitExtraction)}}, field.bits)
	}
	return Operation{Kind: OpRegisterValueUpdate, Operands: []ValueID{storage, value}, RegisterField: field.slot,
		RegisterWrite: RegisterWriteProof{Basis: string(sema.RegisterWriteTyped)}, Location: at}
}

// fresh is a storage value with every bit zero.
// Rules: rules/platform/ffi.md — §§ 16, 20.
func (p *bitfieldPass) fresh(field loweredBitfield, at Location) ValueID {
	zero := p.emit(Operation{Kind: OpConstInt, Integer: new(big.Int), Location: at}, p.byteType)
	return p.emit(Operation{Kind: OpRegisterValueFromBits, Operands: []ValueID{zero}, Location: at,
		RegisterConversion: &RegisterConversionFacts{Register: field.storage, Basis: string(sema.RegisterFitConstant)}}, field.storage)
}

// rewrite replaces the operations of one function that name a bitfield.
// Rules: rules/platform/ffi.md — §§ 20, 50; rules/compiler/semantic_ir.md — §§ 21(4), 23.
func (p *bitfieldPass) rewrite(fn *Function) error {
	types := p.b.module.Types
	p.types, p.next = map[ValueID]TypeID{}, 0
	note := func(value Value) {
		p.types[value.ID] = value.Type
		p.next = max(p.next, value.ID+1)
	}
	for _, parameter := range fn.Parameters {
		note(parameter.Value)
	}
	for _, block := range fn.Blocks {
		for _, parameter := range block.Parameters {
			note(parameter)
		}
		for _, op := range block.Operations {
			for _, result := range op.Results {
				note(result)
			}
		}
	}
	// A place of a bitfield becomes the place of its storage, wherever the
	// blocks that use it stand.
	places := map[ValueID]loweredBitfield{}
	for _, block := range fn.Blocks {
		for index := range block.Operations {
			op := &block.Operations[index]
			if op.Kind != OpPlaceField || len(op.Operands) != 1 || len(op.Results) != 1 {
				continue
			}
			base, _ := types.Lookup(p.types[op.Operands[0]])
			field, ok := p.structs[base.Element][op.StructField]
			if !ok {
				continue
			}
			result := op.Results[0]
			place, _ := types.Lookup(result.Type)
			place.Element = field.storage
			result.Type = types.Intern(place)
			op.StructField, op.Results = field.Storage, []Value{result}
			p.types[result.ID] = result.Type
			places[result.ID] = field
		}
	}
	for _, block := range fn.Blocks {
		p.out = make([]Operation, 0, len(block.Operations))
		for _, op := range block.Operations {
			if err := p.replace(op, places); err != nil {
				return fmt.Errorf("%s: %w", fn.ID, err)
			}
		}
		block.Operations = p.out
	}
	return nil
}

// replace appends op, or what stands for it when it names a bitfield.
// Rules: rules/platform/ffi.md — §§ 18, 20; rules/compiler/semantic_ir.md — § 23.
func (p *bitfieldPass) replace(op Operation, places map[ValueID]loweredBitfield) error {
	at := op.Location
	owner := TypeID(0)
	switch op.Kind {
	case OpPlaceRead, OpPlaceWrite:
		field, ok := places[op.Operands[0]]
		if !ok {
			break
		}
		read := op
		read.Kind, read.Operands, read.PlaceReadMode = OpPlaceRead, op.Operands[:1:1], ""
		if op.Kind == OpPlaceRead {
			read.PlaceReadMode = op.PlaceReadMode
			p.read(p.emit(read, field.storage), field, op.Results[0], at)
			return nil
		}
		value := p.emit(p.updated(p.emit(read, field.storage), field, op.Operands[1], at), field.storage)
		op.Operands = []ValueID{op.Operands[0], value}
		p.out = append(p.out, op)
		return nil
	case OpStructExtractField, OpStructReplaceField, OpStructSpreadFields:
		owner = p.types[op.Operands[0]]
	case OpStructConstruct, OpForeignUnionConstruct:
		owner = op.Results[0].Type
	}
	fields := p.structs[owner]
	if owner == 0 || len(fields) == 0 {
		for _, operand := range operationOperands(op) {
			if field, ok := places[operand]; ok {
				return fmt.Errorf("C bitfield #%d has no address for %s at %s", field.Field, op.Kind, formatLocation(at))
			}
		}
		p.out = append(p.out, op)
		return nil
	}
	field, named := fields[op.StructField]
	storageOf := func(source ValueID) ValueID {
		return p.emit(Operation{Kind: OpStructExtractField, Operands: []ValueID{source}, StructField: field.Storage,
			StructActions: []StructFieldAction{StructActionCopyTrivial}, Location: at}, field.storage)
	}
	switch op.Kind {
	case OpStructExtractField:
		if named {
			p.read(storageOf(op.Operands[0]), field, op.Results[0], at)
			return nil
		}
	case OpStructReplaceField:
		if named {
			value := p.emit(p.updated(storageOf(op.Operands[0]), field, op.Operands[1], at), field.storage)
			op.StructField, op.Operands = field.Storage, []ValueID{op.Operands[0], value}
		}
	case OpForeignUnionConstruct:
		if named {
			value := p.emit(p.updated(p.fresh(field, at), field, op.Operands[0], at), field.storage)
			op.Operands = []ValueID{value}
		}
	case OpStructConstruct:
		op.Operands = p.constructed(op, fields)
	case OpStructSpreadFields:
		return p.spread(op, fields)
	}
	p.out = append(p.out, op)
	return nil
}

// constructed returns the stored operands of a construction: each storage with
// all its bitfields, and an empty value for the bitfields without bytes.
// Rules: rules/platform/ffi.md — §§ 16, 20.
func (p *bitfieldPass) constructed(op Operation, fields map[StructFieldID]loweredBitfield) []ValueID {
	operands := append([]ValueID(nil), op.Operands...)
	stored := map[StructFieldID]ValueID{}
	for index, operand := range op.Operands {
		field, ok := fields[StructFieldID(index)]
		if !ok {
			continue
		}
		if field.Storage == field.Field {
			stored[field.Storage] = p.fresh(field, op.Location)
		}
		stored[field.Storage] = p.emit(p.updated(stored[field.Storage], field, operand, op.Location), field.storage)
		operands[field.Storage] = stored[field.Storage]
		if field.Storage != field.Field {
			operands[index] = p.emit(Operation{Kind: OpArrayConstruct, ArrayElementType: p.byteType, ArrayLength: "0", Location: op.Location}, p.emptyType)
		}
	}
	return operands
}

// spread takes the stored fields apart first and then reads each bitfield.
// Rules: rules/declarations/spread.md; rules/platform/ffi.md — § 20.
func (p *bitfieldPass) spread(op Operation, fields map[StructFieldID]loweredBitfield) error {
	results := append([]Value(nil), op.Results...)
	stored := map[StructFieldID]ValueID{}
	for index := range results {
		field, ok := fields[StructFieldID(index)]
		if !ok {
			continue
		}
		results[index].ID, results[index].Type = p.next, p.emptyType
		p.next++
		if field.Storage == field.Field {
			results[index].Type = field.storage
			stored[field.Field] = results[index].ID
		}
		p.types[results[index].ID] = results[index].Type
	}
	source := op.Results
	op.Results = results
	p.out = append(p.out, op)
	for index, result := range source {
		if field, ok := fields[StructFieldID(index)]; ok {
			p.read(stored[field.Storage], field, result, op.Location)
		}
	}
	return nil
}

// verifyBitfieldDefinitions checks that every retained C bitfield names bits
// inside its storage and that no two share a bit.
// Rules: rules/platform/ffi.md — §§ 20, 50.
func verifyBitfieldDefinitions(module *Module) error {
	for _, definition := range module.Structs {
		if len(definition.Bitfields) == 0 {
			continue
		}
		if definition.ForeignABI != "C" {
			return fmt.Errorf("struct !%d has C bitfields without a C ABI", definition.TypeID)
		}
		ends := map[StructFieldID]uint32{}
		for _, field := range definition.Bitfields {
			if int(field.Field) >= len(definition.Fields) || int(field.Storage) >= len(definition.Fields) || field.Storage > field.Field || field.Width == 0 {
				return fmt.Errorf("C bitfield #%d of !%d has no valid field", field.Field, definition.TypeID)
			}
			if !typeHasKind(module.Types, integerCarrierOf(module.Types, field.Base), TypeInt, TypeUint, TypeByte, TypeBool) {
				return fmt.Errorf("C bitfield #%d of !%d has no integer base type", field.Field, definition.TypeID)
			}
			storage, ok := registerDefinition(module, definition.Fields[field.Storage].Type)
			if !ok || uint32(field.FirstBit) < ends[field.Storage] || uint32(field.FirstBit)+uint32(field.Width) > uint32(storage.Width) {
				return fmt.Errorf("C bitfield #%d of !%d lies outside its storage or overlaps another", field.Field, definition.TypeID)
			}
			ends[field.Storage] = uint32(field.FirstBit) + uint32(field.Width)
		}
	}
	return nil
}

// formatBitfields prints the C bitfields of a definition for its dump.
// Rules: rules/compiler/semantic_ir.md — § 108.
func formatBitfields(out *strings.Builder, definition StructDefinition) {
	for _, field := range definition.Bitfields {
		fmt.Fprintf(out, "      bitfield #%d !%d bit[%d] in #%d from bit %d\n", field.Field, field.Base, field.Width, field.Storage, field.FirstBit)
	}
}
