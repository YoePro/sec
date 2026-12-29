package secmlir

import (
	"fmt"
	"slices"
	"strings"

	"sec/internal/ir/semantic"
)

// firstPointerView is the first value number of the views made here, above
// every number a function gives its own values. They are printed as %p0, %p1.
const firstPointerView semantic.ValueID = 1 << 31

// selfPointerTypes finds the raw pointer types whose pointee holds the same
// pointer type, such as RawPtr[Node] in `type Node struct { next: RawPtr[Node] }`.
// A struct type is spelled with its fields, so such a pointee has no finite
// spelling inside itself; the pointer is !sec.raw_ptr<none> instead.
//
// Rules:
//   - rules/mlir/dialect-versions/sec_mlir_dialect_v25.md — § 9
//   - rules/memory/raw_pointers.md — §§ 3-4, 32
func selfPointerTypes(module *semantic.Module) map[semantic.TypeID]bool {
	found := map[semantic.TypeID]bool{}
	if module == nil {
		return found
	}
	members := map[semantic.TypeID][]semantic.TypeID{}
	for _, definition := range module.Structs {
		for _, field := range definition.Fields {
			members[definition.TypeID] = append(members[definition.TypeID], field.Type)
		}
	}
	for _, definition := range module.Unions {
		for _, variant := range definition.Variants {
			members[definition.TypeID] = append(members[definition.TypeID], variant.Payload, variant.SyntheticPayloadStruct)
			for _, field := range variant.PayloadFields {
				members[definition.TypeID] = append(members[definition.TypeID], field.Type)
			}
		}
	}
	for id := semantic.TypeID(1); ; id++ {
		typ, ok := module.Types.Lookup(id)
		if !ok {
			return found
		}
		if typ.Kind != semantic.TypeRawPointer {
			continue
		}
		visited := map[semantic.TypeID]bool{}
		pending := []semantic.TypeID{typ.Element}
		for len(pending) != 0 && !found[id] {
			part := pending[len(pending)-1]
			pending = pending[:len(pending)-1]
			if part == 0 || visited[part] {
				continue
			}
			visited[part] = true
			found[id] = part == id
			if partType, known := module.Types.Lookup(part); known {
				pending = append(pending, partType.Base, partType.Success, partType.Error, partType.Underlying, partType.Element)
				pending = append(append(pending, partType.TypeArgs...), members[part]...)
			}
		}
		if !found[id] {
			delete(found, id)
		}
	}
}

// selfPointers is selfPointerTypes of the emitted module.
// Rules: sec_mlir_dialect_v25.md — § 9.
func (e *emitter) selfPointers() map[semantic.TypeID]bool {
	if e.selfPointer == nil {
		e.selfPointer = selfPointerTypes(e.module)
	}
	return e.selfPointer
}

// viewSelfPointers gives an operation that needs a pointee the typed view of
// each such pointer it takes or makes. It writes the views of the operands and
// returns the operation over them, with the text that turns its typed result
// back into the value the function knows.
//
// Rules:
//   - rules/mlir/dialect-versions/sec_mlir_dialect_v25.md — § 9
//   - rules/memory/raw_pointers.md — §§ 9, 11-12, 17(7)-(9)
func (e *emitter) viewSelfPointers(operation semantic.Operation, values map[semantic.ValueID]semantic.Value) (semantic.Operation, string, error) {
	operands, result := 0, false
	switch operation.Kind {
	case semantic.OpRawPointerRead, semantic.OpRawPointerWrite, semantic.OpReferenceFromRaw:
		operands = 1
	case semantic.OpRawPointerDifference:
		operands = 2
	case semantic.OpRawPointerOffset, semantic.OpRawPointerField, semantic.OpRawPointerElement:
		operands, result = 1, true
	case semantic.OpRawPointerFromPlace, semantic.OpStorageAddress:
		result = true
	default:
		return operation, "", nil
	}
	const plain = "!sec.raw_ptr<none>"
	line := func(result, operand semantic.ValueID, from, to string) string {
		return fmt.Sprintf("    %s = \"sec.raw_ptr.view\"(%s) : (%s) -> %s\n", valueName(result), valueName(operand), from, to)
	}
	copied := false
	for index := 0; index < operands && index < len(operation.Operands); index++ {
		operand := operation.Operands[index]
		value := values[operand]
		if !e.selfPointers()[value.Type] {
			continue
		}
		view, text, err := e.pointerView(value.Type)
		if err != nil {
			return operation, "", err
		}
		if !copied {
			operation.Operands, copied = slices.Clone(operation.Operands), true
		}
		values[view.ID], operation.Operands[index] = view, view.ID
		e.out.WriteString(line(view.ID, operand, plain, text))
	}
	var after strings.Builder
	if result && len(operation.Results) == 1 && e.selfPointers()[operation.Results[0].Type] {
		made := operation.Results[0]
		view, text, err := e.pointerView(made.Type)
		if err != nil {
			return operation, "", err
		}
		view.Location = made.Location
		operation.Results = []semantic.Value{view}
		after.WriteString(line(made.ID, view.ID, text, plain))
	}
	return operation, after.String(), nil
}

// pointerView names a new typed view of a pointer type of selfPointers. The
// view's type exists only in the emitted text, under a number no module type
// has.
// Rules: sec_mlir_dialect_v25.md — § 9.
func (e *emitter) pointerView(pointer semantic.TypeID) (semantic.Value, string, error) {
	typ, _ := e.module.Types.Lookup(pointer)
	pointee, err := e.typeText(typ.Element)
	if err != nil {
		return semantic.Value{}, "", err
	}
	text := "!sec.raw_ptr<" + pointee + ">"
	viewType := ^pointer
	e.types[viewType] = text
	view := semantic.Value{ID: firstPointerView + semantic.ValueID(e.views), Type: viewType}
	e.views++
	return view, text, nil
}
