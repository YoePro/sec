package semantic

import (
	"fmt"
	"math/big"
	"slices"
	"strings"

	"sec/internal/ast"
	"sec/internal/sema"
)

// returnOrigins converts Sema's returned-reference origin summary of a
// function into positional Semantic IR metadata: parameter positions in the
// Semantic IR signature (the receiver, when present, is parameter 0) and P13
// field identities instead of source names (package15.md §§ 61-62;
// semantic_ir.md § 45(12)). An unknown origin or one the IR cannot represent
// yet is a package-15 boundary.
func (fb *functionBuilder) returnOrigins(resolved sema.Function, decl *ast.FunctionDeclaration) ([]ReturnOrigin, error) {
	summary, ok := fb.owner.analyzer.ReturnReferenceSummaryOf(resolved)
	if !ok || summary.Unknown || len(summary.Origins) == 0 {
		return nil, fb.unsupported("returned reference whose origin is unknown", decl.Token)
	}
	offset := len(fb.fn.Parameters) - len(resolved.Parameters)
	var origins []ReturnOrigin
	// A pack origin may be any expanded position (functions.md § 38A(8)(3)).
	sources := make([]sema.ReturnReferenceOrigin, 0, len(summary.Origins))
	for _, source := range summary.Origins {
		if !source.Pack {
			sources = append(sources, source)
			continue
		}
		spec := fb.specialization
		if spec == nil || spec.facts == nil {
			return nil, fb.unsupported("returned reference from a variadic pack outside a pack specialization", decl.Token)
		}
		// A constant first element is one position; a pack holds no storage of
		// its own to project into.
		only := -1
		if len(source.Projections) != 0 && source.Projections[0].Canonical() == sema.CanonicalProjectionConstant && source.Projections[0].ConstantIndex != nil {
			index := source.Projections[0].ConstantIndex
			if !index.IsInt64() || index.Int64() >= int64(len(spec.facts.Types)) {
				return nil, fmt.Errorf("returned-reference origin names pack position %s of %d", index, len(spec.facts.Types))
			}
			only = int(index.Int64())
			source.Projections = source.Projections[1:]
		}
		for k := range spec.facts.Types {
			if only >= 0 && k != only {
				continue
			}
			position := source
			position.Pack, position.Parameter = false, spec.facts.FixedCount+k
			sources = append(sources, position)
		}
	}
	for _, source := range sources {
		origin := ReturnOrigin{Kind: ReturnOriginParameter}
		switch source.Kind {
		case sema.ReturnOriginParameter:
			origin.Parameter = offset + source.Parameter
		case sema.ReturnOriginReceiver:
			if offset != 1 {
				return nil, fb.unsupported("returned reference into a receiver without a receiver parameter", decl.Token)
			}
			origin.Kind = ReturnOriginReceiver
		case sema.ReturnOriginStatic:
			id, found, err := fb.owner.returnedStatic(source)
			if err != nil {
				return nil, err
			}
			if !found {
				return nil, fb.unsupported("returned reference to static storage of a generic type", decl.Token)
			}
			origin.Kind, origin.Static = ReturnOriginStatic, id
		default:
			// Addressed storage has no Semantic IR root yet (P15-42a).
			return nil, fb.unsupported("returned reference to "+string(source.Kind)+" storage", decl.Token)
		}
		var current TypeID
		byValue := false
		if origin.Kind == ReturnOriginStatic {
			current = fb.owner.module.Statics[origin.Static-1].Type
		} else {
			if origin.Parameter < 0 || origin.Parameter >= len(fb.fn.Parameters) {
				return nil, fmt.Errorf("returned-reference origin names parameter %d of %d", origin.Parameter, len(fb.fn.Parameters))
			}
			current = fb.fn.Parameters[origin.Parameter].Value.Type
			referent, ok := fb.owner.module.Types.Lookup(current)
			if !ok {
				return nil, fmt.Errorf("returned-reference origin names a parameter without a type")
			}
			byValue = referent.Kind != TypeReference && !boundedView(referent.Kind)
			if referent.Kind == TypeReference {
				current = referent.Element
			}
			// A slice parameter is itself the indexed sequence, and a value
			// parameter that holds the reference is the start of the path.
		}
		// through goes from a stored reference, slice or view to what it refers
		// to. Sema leaves that step out for a receiver and for a view; the type
		// reached by a field or element says that it is there. A view of a whole
		// owning array or string adds no step and is not stored in the field.
		viewed := false
		through := func() {
			if viewed {
				return
			}
			holder, found := fb.owner.module.Types.Lookup(current)
			if last := len(origin.Path) - 1; last < 0 || !found || origin.Path[last].Kind != ReturnOriginField && origin.Path[last].Kind != ReturnOriginElement ||
				holder.Kind != TypeReference && !boundedView(holder.Kind) {
				return
			}
			origin.Path = append(origin.Path, ReturnOriginStep{Kind: ReturnOriginDeref})
			if holder.Kind == TypeReference {
				current = holder.Element
			}
		}
		for _, projection := range source.Projections {
			if projection.Canonical() != sema.CanonicalProjectionDereference {
				through()
			}
			viewed = projection.Canonical() == sema.CanonicalProjectionSlice
			switch projection.Canonical() {
			case sema.CanonicalProjectionSlice:
				sequence, found := fb.owner.module.Types.Lookup(current)
				text := found && (sequence.Kind == TypeString || sequence.Kind == TypeStringView)
				if !found || sequence.Kind != TypeArray && sequence.Kind != TypeDynamicArray && sequence.Kind != TypeSharedSlice && sequence.Kind != TypeMutableSlice && !text {
					return nil, fb.unsupported("returned slice range of a non-sequence", decl.Token)
				}
				step := ReturnOriginStep{Kind: ReturnOriginSlice, UnknownRange: true}
				if projection.SliceStart != nil && projection.SliceEnd != nil {
					step.UnknownRange = false
					step.Start, step.EndExclusive = cloneBigInt(projection.SliceStart), cloneBigInt(projection.SliceEnd)
				}
				// A full-open range of a string or an owning array views the whole
				// source: like a full-open reborrow it keeps the existing
				// path and only changes the carried type (MD-126).
				fullOpen := (text || sequence.Kind == TypeDynamicArray) && projection.SliceEndOpen && projection.SliceEnd == nil && (projection.SliceStart == nil || projection.SliceStart.Sign() == 0)
				if !fullOpen {
					origin.Path = appendReturnOriginPath(origin.Path, []ReturnOriginStep{step})
				}
				if text {
					current = fb.owner.module.Types.stringViewType()
				} else {
					current = fb.owner.module.Types.Intern(Type{Kind: TypeSharedSlice, Element: sequence.Element})
				}
			case sema.CanonicalProjectionField:
				definition, found := fb.owner.structDefinition(current)
				if !found {
					return nil, fb.unsupported("returned reference through a field of a non-struct", decl.Token)
				}
				matched := false
				for _, field := range definition.Fields {
					if field.Name == projection.Name {
						origin.Path = append(origin.Path, ReturnOriginStep{Kind: ReturnOriginField, Field: field.ID})
						current, matched = field.Type, true
						break
					}
				}
				if !matched {
					return nil, fmt.Errorf("returned-reference origin field %s is not a stored field", projection.Name)
				}
			case sema.CanonicalProjectionConstant, sema.CanonicalProjectionDynamic:
				array, found := fb.owner.module.Types.Lookup(current)
				slice := found && (array.Kind == TypeSharedSlice || array.Kind == TypeMutableSlice || array.Kind == TypeDynamicArray)
				if !found || array.Kind != TypeArray && !slice {
					return nil, fb.unsupported("returned reference through an element of a non-array", decl.Token)
				}
				step := ReturnOriginStep{Kind: ReturnOriginElement}
				// A slice or dynamic-array element is bounds-checked at run time even for a
				// constant index, so its origin stays the conservative [*]
				// (P16 § 67).
				if !slice && projection.Canonical() == sema.CanonicalProjectionConstant && projection.ConstantIndex != nil {
					step.Index = new(big.Int).Set(projection.ConstantIndex)
				}
				origin.Path = append(origin.Path, step)
				current = array.Element
			case sema.CanonicalProjectionDereference:
				holder, found := fb.owner.module.Types.Lookup(current)
				if !found || holder.Kind != TypeReference && !boundedView(holder.Kind) {
					return nil, fb.unsupported("returned reference through a dereference of a non-reference", decl.Token)
				}
				origin.Path = append(origin.Path, ReturnOriginStep{Kind: ReturnOriginDeref})
				if holder.Kind == TypeReference {
					current = holder.Element
				}
			default:
				return nil, fb.unsupported("returned reference through a "+string(projection.Canonical())+" projection", decl.Token)
			}
		}
		through()
		if byValue && !slices.ContainsFunc(origin.Path, func(step ReturnOriginStep) bool { return step.Kind == ReturnOriginDeref }) {
			return nil, fb.unsupported("returned reference derived from a non-reference parameter", decl.Token)
		}
		origins = append(origins, origin)
	}
	return origins, nil
}

// formatReturnOrigins prints canonical root/path metadata without losing ranges.
// Rules: rules/compiler/semantic_ir.md — §45(12a); rules/mlir/sec_mlir_dialect.md — v12.34.
func formatReturnOrigins(origins []ReturnOrigin) string {
	parts := make([]string, 0, len(origins))
	for _, origin := range origins {
		var text strings.Builder
		if origin.Kind == ReturnOriginReceiver {
			text.WriteString("receiver")
		} else if origin.Kind == ReturnOriginStatic {
			fmt.Fprintf(&text, "static@%d", origin.Static)
		} else {
			fmt.Fprintf(&text, "param#%d", origin.Parameter)
		}
		for _, step := range origin.Path {
			switch {
			case step.Kind == ReturnOriginSlice:
				if step.UnknownRange {
					text.WriteString("[?]")
				} else {
					fmt.Fprintf(&text, "[%s..<%s]", step.Start, step.EndExclusive)
				}
			case step.Kind == ReturnOriginField:
				fmt.Fprintf(&text, ".field#%d", step.Field)
			case step.Kind == ReturnOriginDeref:
				text.WriteString(".deref")
			case step.Index != nil:
				fmt.Fprintf(&text, "[%s]", step.Index.String())
			default:
				text.WriteString("[*]")
			}
		}
		parts = append(parts, text.String())
	}
	return " returns-from=[" + strings.Join(parts, ", ") + "]"
}

// verifyReturnOrigins requires a function returning a direct reference to
// carry its origin summary, and every returned reference to be traceable
// through copies, moves and reborrows to a parameter's reference and a
// projection path that the summary lists: a reference to local storage or of
// unknown derivation is rejected (semantic_ir.md § 96(5)).
func verifyReturnOrigins(module *Module, fn *Function) error {
	returned, ok := module.Types.Lookup(fn.ReturnType)
	if !ok || returned.Kind != TypeReference && !boundedView(returned.Kind) {
		if len(fn.ReturnOrigins) != 0 {
			return fmt.Errorf("returned-reference origins on a function that returns no reference")
		}
		return nil
	}
	if fn.Extern {
		return nil
	}
	if len(fn.ReturnOrigins) == 0 {
		return fmt.Errorf("function returning a reference has no returned-reference origin summary")
	}
	for _, origin := range fn.ReturnOrigins {
		for _, step := range origin.Path {
			if step.Kind == ReturnOriginSlice && (step.UnknownRange && (step.Start != nil || step.EndExclusive != nil) || !step.UnknownRange && (step.Start == nil || step.EndExclusive == nil || step.Start.Sign() < 0 || step.Start.Cmp(step.EndExclusive) > 0)) {
				return fmt.Errorf("invalid returned slice range")
			}
		}
		if err := verifyReturnOriginRangeType(module, fn, origin, returned); err != nil {
			return err
		}
	}
	definitions, parameters := returnDefinitions(fn)
	functions := map[FunctionID]*Function{}
	for _, other := range module.Functions {
		functions[other.ID] = other
	}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			if op.Kind != OpReturn || len(op.Operands) != 1 {
				continue
			}
			traced, status := traceReturnedReference(op.Operands[0], nil, module.Types, definitions, parameters, functions, 0)
			if status != originTraced {
				return fmt.Errorf("returned reference %%%d does not derive from a reference parameter", op.Operands[0])
			}
			for _, origin := range traced {
				if !returnOriginListed(fn.ReturnOrigins, origin.Kind, origin.Static, origin.Parameter, origin.Path) {
					return fmt.Errorf("returned reference %%%d derives from %s, which the origin summary does not list", op.Operands[0], strings.TrimSuffix(strings.TrimPrefix(formatReturnOrigins([]ReturnOrigin{origin}), " returns-from=["), "]"))
				}
			}
		}
	}
	return nil
}

// originStatus tells whether a returned reference was followed to its origins.
type originStatus int

const (
	originUnknown originStatus = iota
	originTraced
	// originHeld is a reference read back from local storage whose contents the
	// trace does not follow.
	originHeld
)

// checkReturnedHolders names the boundary of a reference that a function
// returns after reading it back from storage the trace does not follow, such as
// a mutable local struct. Every other underivable reference stays an error of
// the verifier.
// Rules: rules/compiler/semantic_ir.md — § 45(12b).
func (b *builder) checkReturnedHolders() error {
	functions := map[FunctionID]*Function{}
	for _, fn := range b.module.Functions {
		functions[fn.ID] = fn
	}
	for _, fn := range b.module.Functions {
		if len(fn.ReturnOrigins) == 0 {
			continue
		}
		definitions, parameters := returnDefinitions(fn)
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				if op.Kind != OpReturn || len(op.Operands) != 1 {
					continue
				}
				if _, status := traceReturnedReference(op.Operands[0], nil, b.module.Types, definitions, parameters, functions, 0); status == originHeld {
					return &UnsupportedFeatureError{Feature: "returned reference read back from local storage", Package: b.maxPackage, Location: op.Location}
				}
			}
		}
	}
	return nil
}

// returnDefinitions indexes a function's results and parameters for the trace.
// Rules: rules/compiler/semantic_ir.md — § 45(12a).
func returnDefinitions(fn *Function) (map[ValueID]Operation, map[ValueID]int) {
	definitions := map[ValueID]Operation{}
	parameters := map[ValueID]int{}
	for index, parameter := range fn.Parameters {
		parameters[parameter.Value.ID] = index
	}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			for _, result := range op.Results {
				definitions[result.ID] = op
			}
		}
	}
	return definitions, parameters
}

// traceReturnedReference follows a value back to the parameters and statics
// its references may derive from. tail is the projection path between the value
// and the returned reference. Copies, moves, reborrows and dereferences keep
// the path; field and element Places extend it; a reference read from a Place
// or a field adds the dereference step, since the storage that holds it is not
// its origin. A struct value consumes the field step it was built with, and a
// call maps its result to arguments through the callee's summary.
// Rules: rules/mlir/sec_mlir_dialect.md — v11.37,v12.34 (MD-085/115);
// rules/compiler/semantic_ir.md — § 45(12a)–(12b).
func traceReturnedReference(value ValueID, tail []ReturnOriginStep, types *TypeTable, definitions map[ValueID]Operation, parameters map[ValueID]int, functions map[FunctionID]*Function, depth int) ([]ReturnOrigin, originStatus) {
	path := tail
	prepend := func(step ReturnOriginStep) { path = append([]ReturnOriginStep{step}, path...) }
	// held reports that a dereference below the value still separates its
	// storage from the returned reference.
	held := func() bool {
		return slices.ContainsFunc(path, func(step ReturnOriginStep) bool { return step.Kind == ReturnOriginDeref })
	}
	missing := func() originStatus {
		if held() {
			return originHeld
		}
		return originUnknown
	}
	readsReference := func(op Operation) bool {
		if len(op.Results) != 1 {
			return false
		}
		typ, _ := types.Lookup(op.Results[0].Type)
		return typ.Kind == TypeReference || boundedView(typ.Kind)
	}
	for {
		if index, ok := parameters[value]; ok {
			return []ReturnOrigin{{Kind: ReturnOriginParameter, Parameter: index, Path: appendReturnOriginPath(nil, path)}}, originTraced
		}
		op, ok := definitions[value]
		if !ok || len(op.Operands) == 0 && op.Kind != OpPlaceStaticRoot && op.Kind != OpDirectCall {
			return nil, missing()
		}
		switch op.Kind {
		case OpReferenceCopyShared, OpReferenceMove, OpReferenceReborrowShared, OpReferenceReborrowMutable, OpReferenceDerefPlace, OpInterfaceView, OpInterfaceUpcast,
			// A fresh borrow is a valid returned origin only of static storage
			// or of what a holder refers to; local value and storage roots end
			// the trace unaccepted.
			OpReferenceBorrowShared, OpReferenceBorrowMutable:
			value = op.Operands[0]
		case OpSliceCopyShared, OpSliceMoveMutable:
			value = op.Operands[0]
		case OpSliceElementPlace:
			prepend(ReturnOriginStep{Kind: ReturnOriginElement})
			value = op.Operands[0]
		case OpSliceBorrowShared, OpSliceBorrowMutable, OpSliceReborrowShared, OpSliceReborrowMutable, OpStringViewBorrow:
			step, unchanged, ok := returnedSliceRange(op, definitions, functions)
			if !ok {
				return nil, originUnknown
			}
			if !unchanged {
				prepend(step)
			}
			value = op.Operands[0]
		case OpPlaceField:
			prepend(ReturnOriginStep{Kind: ReturnOriginField, Field: op.StructField})
			value = op.Operands[0]
		case OpPlaceArrayElement, OpDynamicArrayElementPlace:
			step := ReturnOriginStep{Kind: ReturnOriginElement}
			if op.ArrayCheckKind == "proven-safe" && op.Integer != nil {
				step.Index = op.Integer
			}
			prepend(step)
			value = op.Operands[0]
		case OpPlaceRead:
			if readsReference(op) {
				prepend(ReturnOriginStep{Kind: ReturnOriginDeref})
			}
			value = op.Operands[0]
		case OpStructExtractField:
			if readsReference(op) {
				prepend(ReturnOriginStep{Kind: ReturnOriginDeref})
			}
			prepend(ReturnOriginStep{Kind: ReturnOriginField, Field: op.StructField})
			value = op.Operands[0]
		case OpPlaceValueRoot:
			if !held() {
				return nil, originUnknown
			}
			value = op.Operands[0]
		case OpStructConstruct:
			if !held() || path[0].Kind != ReturnOriginField || int(path[0].Field) >= len(op.Operands) {
				return nil, missing()
			}
			value, path = op.Operands[path[0].Field], path[1:]
			if path[0].Kind == ReturnOriginDeref {
				path = path[1:]
			}
		case OpPlaceStaticRoot:
			return []ReturnOrigin{{Kind: ReturnOriginStatic, Static: op.Static, Path: appendReturnOriginPath(nil, path)}}, originTraced
		case OpDirectCall:
			callee := functions[op.Callee]
			if callee == nil || len(callee.ReturnOrigins) == 0 || depth > 64 {
				return nil, missing()
			}
			var origins []ReturnOrigin
			for _, calleeOrigin := range callee.ReturnOrigins {
				composed := appendReturnOriginPath(calleeOrigin.Path, path)
				// A static origin names the same module's static at every
				// call site (MD-116 § 6(4)); it maps to no argument.
				if calleeOrigin.Kind == ReturnOriginStatic {
					origins = append(origins, ReturnOrigin{Kind: ReturnOriginStatic, Static: calleeOrigin.Static, Path: composed})
					continue
				}
				if calleeOrigin.Parameter >= len(op.Operands) {
					return nil, originUnknown
				}
				argument, status := traceReturnedReference(op.Operands[calleeOrigin.Parameter], composed, types, definitions, parameters, functions, depth+1)
				if status != originTraced {
					return nil, status
				}
				origins = append(origins, argument...)
			}
			return origins, originTraced
		default:
			return nil, missing()
		}
	}
}

// returnOriginListed compares detached canonical paths by exact numeric value.
// Rules: rules/mlir/sec_mlir_dialect.md — v11.37,v12.34 (MD-085/115).
func returnOriginListed(origins []ReturnOrigin, kind ReturnOriginKind, static StaticID, parameter int, path []ReturnOriginStep) bool {
	for _, origin := range origins {
		if origin.Parameter != parameter || len(origin.Path) != len(path) {
			continue
		}
		if (origin.Kind == ReturnOriginStatic) != (kind == ReturnOriginStatic) || origin.Static != static {
			continue
		}
		same := true
		for index, step := range origin.Path {
			other := path[index]
			if step.Kind != other.Kind || step.Field != other.Field || step.UnknownRange != other.UnknownRange || !equalOriginInteger(step.Start, other.Start) || !equalOriginInteger(step.EndExclusive, other.EndExclusive) || (step.Index == nil) != (other.Index == nil) || step.Index != nil && step.Index.Cmp(other.Index) != 0 {
				same = false
				break
			}
		}
		if same {
			return true
		}
	}
	return false
}
