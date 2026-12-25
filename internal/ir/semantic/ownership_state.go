package semantic

import (
	"fmt"
	"slices"
	"strings"

	"sec/internal/sema"
)

// Derived destruction and remaining-subobject state (P17-30; package17
// §§ 11–15, 19–27, 59). Destruction plans form a closed, type-checked graph:
// a struct destroys its remaining owned fields in reverse declaration order
// (after its custom free), a fixed array one element plan an exact number of
// times (never one record per element), an active variant only its active
// payload. Partial moves of struct fields and active payloads are tracked by
// root Place identity and field/variant path; a destroy of the root lists the
// subobjects it skips. Arrays are never partially moved (§ 15).

// OwnedStep is one subobject step below a Place root: a stored field or the
// payload of a proven variant.
type OwnedStep struct {
	Payload bool
	Index   uint32
}

// OwnedPath is a subobject path below a Place root; empty is the whole value.
type OwnedPath []OwnedStep

func (path OwnedPath) String() string {
	parts := make([]string, len(path))
	for index, step := range path {
		if step.Payload {
			parts[index] = fmt.Sprintf("payload#%d", step.Index)
		} else {
			parts[index] = fmt.Sprintf("field#%d", step.Index)
		}
	}
	return strings.Join(parts, ".")
}

// overlaps reports whether one path is a prefix of the other.
func (path OwnedPath) overlaps(other OwnedPath) bool {
	shorter, longer := path, other
	if len(longer) < len(shorter) {
		shorter, longer = longer, shorter
	}
	for index := range shorter {
		if shorter[index] != longer[index] {
			return false
		}
	}
	return true
}

// trivialDestruction reports whether ending a value of the type needs no
// destruction action. Arena requires terminal Release even for borrowed backing.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§47–48,84,96.
func trivialDestruction(module *Module, id TypeID) bool {
	if _, required := arenaOwnerProperties(module, id); required {
		return false
	}
	typ, ok := module.Types.Lookup(id)
	if !ok {
		return false
	}
	switch typ.Kind {
	case TypeNamed:
		return trivialDestruction(module, typ.Base)
	case TypeArray:
		return typ.Length == "0" || trivialDestruction(module, typ.Element)
	case TypeArena, TypeDynamicArray:
		// Arena ends its domain; a T[] may own backing reclamation (P18 §54).
		return false
	case TypeStruct:
		definition, found := structDefinition(module, id)
		return found && definition.TriviallyDestructible
	case TypeUnion:
		for _, definition := range module.Unions {
			if definition.TypeID == id {
				return definition.TriviallyDestructible
			}
		}
		return false
	case TypeResult:
		return trivialDestruction(module, typ.Success) && trivialDestruction(module, typ.Error)
	}
	// Scalars and strings (trivially destructible, as Sema classifies them),
	// references and slices: a reference/slice ends its borrow and never
	// destroys the referent (§ 27).
	return true
}

// verifyDestructionPlanGraph checks that every plan is complete for its type
// and that every step names a plan of the stepped type.
func verifyDestructionPlanGraph(module *Module) error {
	plans := map[string]DestructionPlanRecord{}
	for _, plan := range module.DestructionPlans {
		plans[plan.ID] = plan
	}
	step := func(owner DestructionPlanRecord, id string, typ TypeID) error {
		target, ok := plans[id]
		if !ok {
			return fmt.Errorf("destruction plan %q steps to unknown plan %q", owner.ID, id)
		}
		if target.Type != typ {
			return fmt.Errorf("destruction plan %q steps to %q, which destroys !%d, not !%d", owner.ID, id, target.Type, typ)
		}
		return nil
	}
	for _, plan := range module.DestructionPlans {
		typ, _ := module.Types.Lookup(plan.Type)
		if plan.CustomFree && plan.Kind != "struct" && (plan.Kind != "active-variant" || typ.Kind != TypeUnion) {
			return fmt.Errorf("destruction plan %q: custom free belongs to a struct or union plan", plan.ID)
		}
		if plan.Kind != "struct" && len(plan.Fields) != 0 || plan.Kind != "fixed-array" && plan.Kind != "dynamic-array" && plan.Element != "" || plan.Kind != "fixed-array" && plan.ElementCount != "" ||
			plan.Kind != "active-variant" && len(plan.Variants) != 0 || plan.Kind != "compiler-known-resource" && plan.Resource != "" ||
			plan.Kind != "dynamic-array" && len(plan.BackingTransitions) != 0 {
			return fmt.Errorf("destruction plan %q carries steps of another kind", plan.ID)
		}
		switch plan.Kind {
		case "trivial":
			if !trivialDestruction(module, plan.Type) {
				return fmt.Errorf("destruction plan %q is trivial for a type that needs destruction", plan.ID)
			}
		case "struct":
			definition, found := structDefinition(module, plan.Type)
			if !found {
				return fmt.Errorf("struct destruction plan %q destroys a non-struct", plan.ID)
			}
			listed := map[StructFieldID]bool{}
			for index, field := range plan.Fields {
				if int(field.Field) >= len(definition.Fields) || listed[field.Field] || index > 0 && field.Field >= plan.Fields[index-1].Field {
					return fmt.Errorf("struct destruction plan %q must list fields once in reverse declaration order", plan.ID)
				}
				listed[field.Field] = true
				if err := step(plan, field.Plan, definition.Fields[field.Field].Type); err != nil {
					return err
				}
			}
			for _, field := range definition.Fields {
				if !listed[field.ID] && !trivialDestruction(module, field.Type) {
					return fmt.Errorf("struct destruction plan %q omits non-trivial field #%d", plan.ID, field.ID)
				}
			}
		case "fixed-array":
			// Named fixed arrays retain their nominal owner type while the
			// destruction recipe follows its represented array carrier.
			// Rules: rules/memory/copy_move.md §4.1; P19 §166.
			for typ.Kind == TypeNamed {
				var ok bool
				typ, ok = module.Types.Lookup(typ.Base)
				if !ok {
					return fmt.Errorf("fixed-array destruction plan %q has an invalid nominal carrier", plan.ID)
				}
			}
			if typ.Kind != TypeArray || plan.Element == "" || plan.ElementCount != typ.Length {
				return fmt.Errorf("fixed-array destruction plan %q needs one element plan and the exact count", plan.ID)
			}
			if err := step(plan, plan.Element, typ.Element); err != nil {
				return err
			}
		case "dynamic-array":
			// P18 § 54: elements in reverse index order, then the backing.
			if typ.Kind != TypeDynamicArray || plan.Element == "" {
				return fmt.Errorf("dynamic-array destruction plan %q needs one element plan and a dynamic array", plan.ID)
			}
			want := []string{string(sema.BackingTransitionEndDomain), string(sema.BackingTransitionReclaimPerPlan)}
			if !trivialDestruction(module, typ.Element) {
				want = append([]string{string(sema.BackingTransitionDestroyElements)}, want...)
			}
			if !slices.Equal(plan.BackingTransitions, want) {
				return fmt.Errorf("dynamic-array destruction plan %q must destroy elements in reverse order, end its backing domain, then reclaim per plan: got %v", plan.ID, plan.BackingTransitions)
			}
			if err := step(plan, plan.Element, typ.Element); err != nil {
				return err
			}
		case "active-variant":
			payloads, known := variantPayloads(module, plan.Type)
			if !known {
				return fmt.Errorf("active-variant destruction plan %q destroys neither a union nor a Result", plan.ID)
			}
			listed := map[UnionVariantIndex]bool{}
			for _, variant := range plan.Variants {
				if int(variant.Variant) >= len(payloads) || listed[variant.Variant] || payloads[variant.Variant] == 0 {
					return fmt.Errorf("active-variant destruction plan %q names an invalid or payload-free variant", plan.ID)
				}
				listed[variant.Variant] = true
				if err := step(plan, variant.Plan, payloads[variant.Variant]); err != nil {
					return err
				}
			}
			for index, payload := range payloads {
				if payload != 0 && !listed[UnionVariantIndex(index)] && !trivialDestruction(module, payload) {
					return fmt.Errorf("active-variant destruction plan %q omits non-trivial variant #%d", plan.ID, index)
				}
			}
		case "compiler-known-resource":
			if plan.Resource == "" {
				return fmt.Errorf("resource destruction plan %q names no release contract", plan.ID)
			}
		default:
			return fmt.Errorf("destruction plan %q has unknown kind %q", plan.ID, plan.Kind)
		}
	}
	return nil
}

// variantPayloads lists the whole payload type of each variant of a union or a
// Result (Ok, then Err); a payload-free or named-field variant lists 0.
func variantPayloads(module *Module, id TypeID) ([]TypeID, bool) {
	if typ, ok := module.Types.Lookup(id); ok && typ.Kind == TypeResult {
		return []TypeID{typ.Success, typ.Error}, true
	}
	for _, definition := range module.Unions {
		if definition.TypeID == id {
			payloads := make([]TypeID, len(definition.Variants))
			for index, variant := range definition.Variants {
				payloads[index] = variant.Payload
				if variant.Kind == UnionVariantFields {
					payloads[index] = variant.SyntheticPayloadStruct
				}
			}
			return payloads, true
		}
	}
	return nil, false
}

// ownedPlace resolves a Place SSA value to its root identity and subobject
// path. ok is false for a Place reached through an element step, which is
// never partially moved.
func ownedPlace(id ValueID, definitions map[ValueID]Operation) (string, OwnedPath, bool) {
	var reversed OwnedPath
	for {
		op, found := definitions[id]
		if !found {
			return fmt.Sprintf("value:%%%d", id), reverseOwnedPath(reversed), true
		}
		switch op.Kind {
		case OpPlaceField:
			reversed = append(reversed, OwnedStep{Index: uint32(op.StructField)})
			id = op.Operands[0]
		case OpPlaceUnionPayload:
			reversed = append(reversed, OwnedStep{Payload: true, Index: uint32(op.UnionVariant)})
			id = op.Operands[0]
		case OpPlaceStorageRoot:
			return fmt.Sprintf("storage:$%d", op.Storage), reverseOwnedPath(reversed), true
		case OpPlaceStaticRoot:
			return fmt.Sprintf("static:@%d", op.Static), reverseOwnedPath(reversed), true
		case OpPlaceArrayElement, OpSliceElementPlace, OpDynamicArrayElementPlace:
			return "", nil, false
		default:
			return fmt.Sprintf("place:%%%d", id), reverseOwnedPath(reversed), true
		}
	}
}

func reverseOwnedPath(reversed OwnedPath) OwnedPath {
	path := make(OwnedPath, len(reversed))
	for index := range reversed {
		path[index] = reversed[len(reversed)-1-index]
	}
	return path
}

// verifySubobjectState tracks, per block, which subobjects of each Place root
// were moved out: a moved subobject cannot be moved, copied or replaced again
// until it is reinitialized; the whole value cannot be moved or copied while
// any part is moved; a partial move from a struct with custom free is
// rejected (§ 12); and destroying the root must skip at least every moved
// subobject, through a plan that permits skipping. Moves on other paths are
// the path-sensitive verifier's concern (P17-52).
func verifySubobjectState(module *Module, fn *Function) error {
	definitions := map[ValueID]Operation{}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			for _, result := range op.Results {
				definitions[result.ID] = op
			}
		}
	}
	if err := verifyStaticOwnership(fn, definitions); err != nil {
		return err
	}
	staged := map[StorageID]bool{}
	for _, storage := range fn.Storages {
		staged[storage.ID] = storage.Staged
	}
	for _, block := range fn.Blocks {
		moved := map[string][]OwnedPath{}
		for _, op := range block.Operations {
			if !isOwnershipOperation(op.Kind) || len(op.Operands) == 0 {
				continue
			}
			placeTyp, ok := module.Types.Lookup(definitionsType(op.Operands[0], definitions, fn))
			if !ok || placeTyp.Kind != TypePlace {
				continue
			}
			root, path, tracked := ownedPlace(op.Operands[0], definitions)
			if !tracked {
				if op.Kind == OpOwnMoveFromPlace {
					return fmt.Errorf("own.move-from-place of an array element: fixed-array partial move is deferred (package17 § 15)")
				}
				continue
			}
			overlapping := func() (OwnedPath, bool) {
				for _, previous := range moved[root] {
					if previous.overlaps(path) {
						return previous, true
					}
				}
				return nil, false
			}
			switch op.Kind {
			case OpOwnMoveFromPlace, OpOwnCopyFromPlace, OpOwnReplacePlace:
				if op.Kind == OpOwnReplacePlace && len(path) == 0 && definitions[op.Operands[0]].Kind != OpPlaceStaticRoot && op.Ownership.OldCleanup == 0 && op.Ownership.NewCleanup == 0 && !trivialDestruction(module, definitionsType(op.Operands[1], definitions, fn)) && !referentPlace(op.Operands[0], definitions) {
					return fmt.Errorf("own.replace-place of a whole owner needs its old and new cleanup actions; only a stored field keeps its owner's")
				}
				if previous, conflict := overlapping(); conflict {
					return fmt.Errorf("%s of %s %s overlaps moved-out subobject %q", op.Kind, root, path, previous.String())
				}
				if op.Kind == OpOwnMoveFromPlace {
					// The instance an init builds has no custom free until it
					// is complete (destruction.md § 14.3).
					if step := definitions[definitions[op.Operands[0]].firstOperand()]; len(path) > 0 && !(step.Kind == OpPlaceStorageRoot && staged[step.Storage]) {
						if err := partialMoveAllowed(module, op.Operands[0], definitions); err != nil {
							return err
						}
					}
					moved[root] = append(moved[root], path)
				}
			case OpOwnInitializePlace:
				remaining := moved[root][:0]
				for _, previous := range moved[root] {
					if len(previous) < len(path) || !previous.overlaps(path) {
						remaining = append(remaining, previous)
					}
				}
				moved[root] = remaining
			case OpOwnDestroyPlace:
				var kept []OwnedPath
				for _, previous := range moved[root] {
					if !previous.overlaps(path) {
						kept = append(kept, previous)
						continue
					}
					if len(previous) <= len(path) {
						if op.Ownership.IfOwned && len(path) != 0 {
							continue
						}
						return fmt.Errorf("own.destroy-place of moved value %s", root)
					}
					// A skipped path is relative to the destroyed Place.
					if !op.Ownership.IfOwned && !containsOwnedPath(op.Ownership.Skipped, previous[len(path):]) {
						return fmt.Errorf("own.destroy-place of %s does not skip moved-out subobject %q", root, previous.String())
					}
				}
				if len(op.Ownership.Skipped) != 0 {
					plan, err := destructionPlan(module, op.Ownership.DestructionPlan, placeTyp.Element)
					if err != nil {
						return err
					}
					if plan.CustomFree || plan.Kind != "struct" && plan.Kind != "active-variant" {
						return fmt.Errorf("own.destroy-place skips subobjects through plan %q, which cannot skip", plan.ID)
					}
				}
				if len(path) != 0 {
					kept = append(kept, path)
				}
				moved[root] = kept
			}
		}
	}
	return nil
}

func definitionsType(id ValueID, definitions map[ValueID]Operation, fn *Function) TypeID {
	if op, found := definitions[id]; found {
		for _, result := range op.Results {
			if result.ID == id {
				return result.Type
			}
		}
	}
	for _, parameter := range fn.Parameters {
		if parameter.Value.ID == id {
			return parameter.Value.Type
		}
	}
	return 0
}

// partialMoveAllowed rejects moving a field out of a struct whose plan runs
// custom free (§ 12; destruction.md § 15.4).
func partialMoveAllowed(module *Module, place ValueID, definitions map[ValueID]Operation) error {
	op := definitions[place]
	if op.Kind != OpPlaceField || len(op.Operands) != 1 {
		return nil
	}
	parent := definitions[op.Operands[0]]
	for _, result := range parent.Results {
		if result.ID != op.Operands[0] {
			continue
		}
		typ, _ := module.Types.Lookup(result.Type)
		for _, plan := range module.DestructionPlans {
			if plan.Type == typ.Element && plan.CustomFree {
				return fmt.Errorf("own.move-from-place of a field of %q: a struct with custom free cannot be partially moved", plan.ID)
			}
		}
	}
	return nil
}

func containsOwnedPath(paths []OwnedPath, path OwnedPath) bool {
	for _, candidate := range paths {
		if len(candidate) == len(path) && candidate.overlaps(path) {
			return true
		}
	}
	return false
}

// referentPlace reports a Place reached through a reference (`*r`, a
// `ref mut self` receiver): the referent is owned by the reference's
// origin, so replacing it as a whole destroys the old value by plan and has
// no local cleanup registration to hand over (destruction.md § 13;
// package17 § 64).
// Rules: rules/memory/destruction.md — § 13; rules/memory/references.md — MD-063.
func referentPlace(id ValueID, definitions map[ValueID]Operation) bool {
	for {
		op, ok := definitions[id]
		if !ok || len(op.Operands) == 0 {
			return false
		}
		switch op.Kind {
		case OpReferenceDerefPlace:
			return true
		case OpPlaceField, OpPlaceUnionPayload:
			id = op.Operands[0]
		default:
			return false
		}
	}
}

// firstOperand is the Place an operation projects, or zero.
// Rules: rules/compiler/semantic_ir.md — § 40.
func (op Operation) firstOperand() ValueID {
	if len(op.Operands) == 0 {
		return 0
	}
	return op.Operands[0]
}
