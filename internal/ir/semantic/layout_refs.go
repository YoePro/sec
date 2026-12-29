package semantic

import (
	"fmt"
	"math/big"
	"strings"

	"sec/internal/layout"
	"sec/internal/sema"
)

// LayoutRefID identifies one record of a module's layout table; zero means
// no layout is attached (no plan was selected, or the site is not layout
// sensitive).
type LayoutRefID uint32

// LayoutRecord is the immutable ResolvedLayoutRef of one semantic type
// (P24-31, package24 § 31): the LayoutRequirementRef identity it was resolved
// from, the plan linkage, the resolver's layout identity and completeness,
// and the static facts Semantic IR may read as an analysis table instead of
// executable queries (package24 § 32). Incomplete, invalid and unsupported
// layouts carry their state and missing facts, never a guessed size.
type LayoutRecord struct {
	ID          LayoutRefID
	Type        TypeID
	Requirement string
	Plan        layout.CompilationPlanLayoutKey
	Layout      layout.LayoutID
	Kind        layout.LayoutKind
	// Contract is the requested layout contract; ReferencePolicy and
	// AddressDomain the selected reference representation (layout.md
	// §§ 22(6), 23(5)). A reference type has one record per policy.
	Contract        layout.LayoutContractID `json:",omitempty"`
	ReferencePolicy string                  `json:",omitempty"`
	AddressDomain   string                  `json:",omitempty"`
	// Completeness is the resolver state; Proof is "resolved" when the
	// resolver proved every fact and "unresolved" otherwise.
	Completeness layout.LayoutCompleteness
	Proof        string
	Missing      []string `json:",omitempty"`
	SizeBytes    *big.Int `json:",omitempty"`
	AlignBytes   *big.Int `json:",omitempty"`
	StrideBytes  *big.Int `json:",omitempty"`
	// FieldOffsets are the stored-field byte offsets of a struct layout, in
	// declaration order.
	FieldOffsets []*big.Int `json:",omitempty"`
	// FieldSizes are the matching field byte sizes (non-overlap, § 43).
	FieldSizes []*big.Int `json:",omitempty"`
	// ElementCount and ElementStride describe a fixed array: N and the
	// element stride AlignUp(Size(T), Align(T)) (layout.md § 9).
	ElementCount  *big.Int `json:",omitempty"`
	ElementStride *big.Int `json:",omitempty"`
	// Variants are the tag values and payload offsets of a tagged union.
	Variants []LayoutVariantRecord `json:",omitempty"`
	// Padding lists the bytes without semantic content (P24-29); Admission
	// and Obligations are the representation-validity facts a load must
	// discharge (P24-28). All three exist only for a resolved layout.
	Padding     []layout.ByteRange   `json:",omitempty"`
	Admission   layout.LoadAdmission `json:",omitempty"`
	Obligations []string             `json:",omitempty"`
}

// LayoutVariantRecord is one variant of a tagged-union layout record.
type LayoutVariantRecord struct {
	Index  int
	Name   string
	Tag    *big.Int
	Offset *big.Int
}

// Layout proof states of a LayoutRecord.
const (
	LayoutProofResolved   = "resolved"
	LayoutProofUnresolved = "unresolved"
)

// layoutSensitiveOps are the construction, descriptor-creation, copy and
// move operations whose result carries a layout ref (package24 § 31).
var layoutSensitiveOps = map[OpKind]bool{
	OpStructConstruct: true, OpForeignUnionConstruct: true, OpUnionConstruct: true, OpArrayConstruct: true,
	OpArrayDefault: true, OpArrayDefaultEach: true, OpArrayFill: true,
	OpDynamicArrayEmpty: true, OpDynamicArrayAllocate: true,
	OpReferenceBorrowShared: true, OpReferenceBorrowMutable: true,
	OpReferenceReborrowShared: true, OpReferenceReborrowMutable: true, OpReferenceFromRaw: true,
	OpInterfaceView: true, OpInterfaceUpcast: true,
	OpCallableCapture:   true,
	OpSliceBorrowShared: true, OpSliceBorrowMutable: true,
	OpSliceReborrowShared: true, OpSliceReborrowMutable: true,
	OpStringViewBorrow: true, OpStringMaterialize: true,
	OpOwnCopy: true, OpOwnMove: true, OpOwnCopyFromPlace: true, OpOwnMoveFromPlace: true,
	OpReferenceCopyShared: true, OpReferenceMove: true,
	OpSliceCopyShared: true, OpSliceMoveMutable: true,
	// Validity checks that form a typed value from another representation
	// (RepresentationCheckValidity equivalents, package24 § 32).
	OpEnumFromInteger: true, OpNumericConvertChecked: true, OpNamedConvert: true, OpNamedConstructValidated: true, OpRegisterValueFromBits: true,
	// Value-form element and variant projections carry the layout of the
	// projected result, as Place projections carry their element's.
	OpArrayExtract: true, OpArrayReplace: true, OpUnionUnwrapPayload: true, OpUnionUnwrapField: true,
}

// namesResultLayout reports whether op's result names a layout record: a
// layout-sensitive operation, or any other producer of a direct reference with
// its own facts, such as an Arena allocation and the unwrap of its Result. An
// Arena-backed slice has no selected representation yet (MD-167).
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — § 31;
// rules/mlir/packages/sec-mlir-dialect_package26.md — § 7.
func namesResultLayout(types *TypeTable, op Operation) bool {
	if len(op.Results) == 0 || layoutSensitiveOps[op.Kind] {
		return len(op.Results) != 0
	}
	typ, ok := types.Lookup(op.Results[0].Type)
	return ok && typ.Kind == TypeReference && op.Reference != nil
}

// attachLayoutRefs builds the module's layout table from Sema's published
// layout facts and attaches a ref to every materialized storage, every
// Place's element and every layout-sensitive operation result. Without a
// selected plan nothing is attached: layout stays unresolved before
// materialization (package24 § 31).
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 31, 32.
func (b *builder) attachLayoutRefs() {
	type recordKey struct {
		typ    TypeID
		policy string
	}
	type factKey struct {
		typ       TypeID
		reference bool
		facts     layout.ReferenceRepresentationFacts
	}
	records := map[recordKey]LayoutRefID{}
	resolved := map[factKey]LayoutRefID{}
	resolve := func(id TypeID, reference *ReferenceMetadata) LayoutRefID {
		if id == 0 {
			return 0
		}
		key := factKey{typ: id}
		if reference != nil && referenceRepresented(b.module.Types, id) {
			key.reference, key.facts = true, referenceRepresentationFacts(reference)
		}
		if existing, ok := resolved[key]; ok {
			return existing
		}
		resolved[key] = 0
		source, ok := b.sourceTypeOf(id)
		if !ok {
			return 0
		}
		var fact sema.ResolvedLayoutFact
		if key.reference {
			fact, ok = b.analyzer.ResolvedReferenceLayoutFactOf(source, key.facts)
		} else {
			fact, ok = b.analyzer.ResolvedLayoutFactOf(source)
		}
		if !ok {
			return 0
		}
		if fact.Layout.ReferencePolicy == "" && referenceRepresented(b.module.Types, id) {
			// The representation of a reference or slice without a selected
			// policy is open (layout.md § 22(6); MD-167): no record claims one.
			return 0
		}
		if existing, ok := records[recordKey{id, fact.Layout.ReferencePolicy}]; ok {
			resolved[key] = existing
			return existing
		}
		if b.module.LayoutPlan == nil {
			plan := fact.Plan
			b.module.LayoutPlan = &plan
		}
		if named, ok := b.module.Types.Lookup(id); ok && fact.Layout.Kind == layout.LayoutNamed {
			// A named struct or union is that aggregate itself in Semantic IR,
			// with the fields and variants of its carrier (layout.md § 18).
			switch named.Kind {
			case TypeStruct:
				fact.Layout.Kind = layout.LayoutStruct
			case TypeUnion, TypeResult:
				fact.Layout.Kind = layout.LayoutVariant
			}
		}
		record := layoutRecordOf(LayoutRefID(len(b.module.Layouts)+1), id, fact.Requirement, fact.Plan, fact.Layout)
		if record.Proof == LayoutProofResolved {
			if fact.Padding != nil {
				record.Padding = append([]layout.ByteRange(nil), fact.Padding.Ranges...)
			}
			if fact.Validity != nil {
				record.Admission = fact.Validity.Admission
				record.Obligations = append([]string(nil), fact.Validity.Obligations...)
			}
			if len(record.FieldOffsets) != 0 && len(fact.FieldSizes) == len(record.FieldOffsets) {
				for _, size := range fact.FieldSizes {
					record.FieldSizes = append(record.FieldSizes, new(big.Int).Set(size))
				}
			}
			if (record.Kind == layout.LayoutArray || record.Kind == layout.LayoutNamed) && fact.Layout.Count != nil && fact.ElementStride != nil {
				record.ElementCount = new(big.Int).Set(fact.Layout.Count)
				record.ElementStride = new(big.Int).Set(fact.ElementStride)
			}
		}
		b.module.Layouts = append(b.module.Layouts, record)
		records[recordKey{id, record.ReferencePolicy}] = record.ID
		resolved[key] = record.ID
		return record.ID
	}
	// The backing of an owning dynamic array or a slice holds elements at their own
	// resolved stride (layout.md § 21(3)), so every such element type has a
	// record even when no value of it is materialized alone.
	// An owner may be reached only through a reference parameter, as a
	// `ref mut list[T]` is, so its descriptor has a record too (§ 21(7a)).
	for index, typ := range b.module.Types.All() {
		if typ.Kind == TypeDynamicArray {
			resolve(TypeID(index+1), nil)
		}
		if typ.Kind == TypeDynamicArray || typ.Kind == TypeSharedSlice || typ.Kind == TypeMutableSlice {
			resolve(typ.Element, nil)
		}
	}
	for _, fn := range b.module.Functions {
		if fn == nil {
			continue
		}
		// A reference parameter is classified for the call from its own
		// representation, whether or not a call to the function exists here.
		for _, parameter := range fn.Parameters {
			if parameter.Reference != nil {
				resolve(parameter.Value.Type, parameter.Reference)
			}
		}
		for index := range fn.Storages {
			fn.Storages[index].Layout = resolve(fn.Storages[index].Type, nil)
		}
		// The base aggregate of every projection gets a record, also when it
		// reaches the projection only through a parameter or reference.
		valueTypes := map[ValueID]TypeID{}
		for _, block := range fn.Blocks {
			for _, v := range block.Parameters {
				valueTypes[v.ID] = v.Type
			}
			for _, op := range block.Operations {
				for _, v := range op.Results {
					valueTypes[v.ID] = v.Type
				}
			}
		}
		for _, parameter := range fn.Parameters {
			valueTypes[parameter.Value.ID] = parameter.Value.Type
		}
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				if isLayoutProjection(op.Kind) && len(op.Operands) != 0 {
					resolve(projectionBaseType(b.module.Types, valueTypes[op.Operands[0]]), nil)
				}
			}
		}
		for bi := range fn.Blocks {
			for oi := range fn.Blocks[bi].Operations {
				op := &fn.Blocks[bi].Operations[oi]
				if len(op.Results) == 0 {
					continue
				}
				result := op.Results[0].Type
				if op.Place != nil {
					if typ, ok := b.module.Types.Lookup(result); ok && typ.Kind == TypePlace {
						// Producers may share one metadata record between
						// operations; each Place gets its own copy.
						place := *op.Place
						place.Layout = resolve(typ.Element, nil)
						op.Place = &place
					}
				} else if op.Kind == OpReferenceDerefPlace || isLayoutProjection(op.Kind) {
					// An aggregate reached only through a reference or a
					// projection is addressed by its own layout, whoever
					// created it.
					if typ, ok := b.module.Types.Lookup(result); ok && typeHasKind(b.module.Types, typ.Element, TypeArray, TypeStruct, TypeUnion) {
						resolve(typ.Element, nil)
					}
				}
				if namesResultLayout(b.module.Types, *op) {
					op.Layout = resolve(result, op.Reference)
				}
			}
		}
	}
	// Destruction reads the parts of a value where they lie, also a part that
	// no operation here names (package24 § 31).
	for _, plan := range b.module.DestructionPlans {
		resolve(plan.Type, nil)
	}
}

// referenceRepresented reports whether typ is a safe reference or slice,
// whose representation follows the operation's reference facts.
// Rules: rules/memory/layout.md — §§ 21(6), 22(6).
func referenceRepresented(types *TypeTable, id TypeID) bool {
	typ, ok := types.Lookup(id)
	return ok && (typ.Kind == TypeReference || typ.Kind == TypeSharedSlice || typ.Kind == TypeMutableSlice)
}

// referenceRepresentationFacts copies the P15 facts of one operation that
// layout.SelectReferencePolicy reads.
// Rules: rules/mlir/packages/sec-mlir-dialect_package15.md — § 31;
// rules/mlir/packages/sec-mlir-dialect_package24.md — § 19.
func referenceRepresentationFacts(reference *ReferenceMetadata) layout.ReferenceRepresentationFacts {
	return layout.ReferenceRepresentationFacts{
		Validity:             string(reference.Validity),
		ProofProvenance:      reference.ProofProvenance,
		InvalidationDomain:   reference.InvalidationDomain,
		EpochDependency:      reference.EpochDependency,
		OrdinaryAddressSpace: reference.AddressSpace == AddressSpaceOrdinary,
		AddressStability:     reference.AddressStability,
		ProvenanceKnown:      reference.Provenance != "" && reference.Provenance != "unknown",
	}
}

// layoutRecordOf copies a resolver record into a detached LayoutRecord.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — § 31;
// rules/memory/layout.md — §§ 5(5), 9.
func layoutRecordOf(id LayoutRefID, typ TypeID, requirement string, plan layout.CompilationPlanLayoutKey, resolved layout.ResolvedLayout) LayoutRecord {
	record := LayoutRecord{ID: id, Type: typ, Requirement: requirement, Plan: plan, Layout: resolved.ID, Kind: resolved.Kind,
		Contract: resolved.Contract, ReferencePolicy: resolved.ReferencePolicy, AddressDomain: resolved.AddressDomain,
		Completeness: resolved.Completeness, Proof: LayoutProofUnresolved, Missing: append([]string(nil), resolved.Missing...)}
	if !resolved.Complete() || resolved.SizeBytes == nil || resolved.AlignBytes == nil || resolved.AlignBytes.Sign() <= 0 {
		return record
	}
	record.Proof = LayoutProofResolved
	record.SizeBytes = new(big.Int).Set(resolved.SizeBytes)
	record.AlignBytes = new(big.Int).Set(resolved.AlignBytes)
	if resolved.SizeBytes.Sign() == 0 {
		record.StrideBytes = new(big.Int)
	} else {
		stride := new(big.Int).Add(resolved.SizeBytes, new(big.Int).Sub(resolved.AlignBytes, big.NewInt(1)))
		stride.Div(stride, resolved.AlignBytes)
		record.StrideBytes = stride.Mul(stride, resolved.AlignBytes)
	}
	for _, variant := range resolved.Variants {
		if variant.Tag == nil || variant.Offset == nil {
			continue
		}
		record.Variants = append(record.Variants, LayoutVariantRecord{Index: variant.Index, Name: variant.Name,
			Tag: new(big.Int).Set(variant.Tag), Offset: new(big.Int).Set(variant.Offset)})
	}
	if resolved.Kind == layout.LayoutStruct {
		for _, field := range resolved.Fields {
			if field.Offset == nil {
				record.FieldOffsets = nil
				break
			}
			record.FieldOffsets = append(record.FieldOffsets, new(big.Int).Set(field.Offset))
		}
	}
	return record
}

// verifyLayoutTable checks the layout table: dense IDs, one record per type,
// a single plan matching LayoutPlan, and a proof state consistent with
// completeness and the static facts.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — § 31.
func verifyLayoutTable(module *Module) (map[LayoutRefID]LayoutRecord, error) {
	records := map[LayoutRefID]LayoutRecord{}
	if len(module.Layouts) != 0 && module.LayoutPlan == nil {
		return nil, fmt.Errorf("layout table has no plan")
	}
	type recordKey struct {
		typ    TypeID
		policy string
	}
	keys := map[recordKey]bool{}
	byLayout := map[layout.LayoutID]LayoutRecord{}
	for index, record := range module.Layouts {
		if record.ID != LayoutRefID(index+1) {
			return nil, fmt.Errorf("layout #%d out of order", record.ID)
		}
		if _, ok := module.Types.Lookup(record.Type); !ok {
			return nil, fmt.Errorf("layout #%d has invalid type", record.ID)
		}
		key := recordKey{record.Type, record.ReferencePolicy}
		if keys[key] {
			return nil, fmt.Errorf("layout #%d duplicates the record of type !%d", record.ID, record.Type)
		}
		keys[key] = true
		if record.Plan != *module.LayoutPlan {
			return nil, fmt.Errorf("layout #%d belongs to another plan", record.ID)
		}
		if record.Layout == 0 {
			return nil, fmt.Errorf("layout #%d has no resolver layout identity", record.ID)
		}
		// One resolver snapshot publishes one record per layout identity;
		// a reused identity with other facts is a stale or foreign cache.
		if previous, ok := byLayout[record.Layout]; ok && !sameResolverRecord(previous, record) {
			return nil, fmt.Errorf("layout #%d reuses resolver layout %d of layout #%d with different facts (stale cache)", record.ID, record.Layout, previous.ID)
		}
		byLayout[record.Layout] = record
		if err := verifyLayoutIdentities(module, record); err != nil {
			return nil, err
		}
		complete := record.Completeness == layout.LayoutComplete
		switch record.Proof {
		case LayoutProofResolved:
			if !complete || record.SizeBytes == nil || record.AlignBytes == nil || record.StrideBytes == nil || record.Admission == "" ||
				record.Kind == layout.LayoutArray && (record.ElementCount == nil || record.ElementStride == nil ||
					new(big.Int).Mul(record.ElementCount, record.ElementStride).Cmp(record.SizeBytes) != 0) {
				return nil, fmt.Errorf("layout #%d claims a resolved proof without complete facts", record.ID)
			}
		case LayoutProofUnresolved:
			if complete || record.SizeBytes != nil || record.AlignBytes != nil || record.StrideBytes != nil || len(record.FieldOffsets) != 0 ||
				len(record.Variants) != 0 || len(record.Padding) != 0 || record.Admission != "" || len(record.Obligations) != 0 ||
				record.ElementCount != nil || record.ElementStride != nil {
				return nil, fmt.Errorf("layout #%d is unresolved but carries layout facts", record.ID)
			}
		default:
			return nil, fmt.Errorf("layout #%d has unknown proof state %q", record.ID, record.Proof)
		}
		records[record.ID] = record
	}
	return records, nil
}

// verifyLayoutRef checks that an attached ref names a record of exactly the
// attached type.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — § 31.
func verifyLayoutRef(records map[LayoutRefID]LayoutRecord, ref LayoutRefID, typ TypeID, site string) error {
	if ref == 0 {
		return nil
	}
	record, ok := records[ref]
	if !ok {
		return fmt.Errorf("%s names missing layout #%d", site, ref)
	}
	if record.Type != typ {
		return fmt.Errorf("%s names layout #%d of type !%d, not !%d", site, ref, record.Type, typ)
	}
	return nil
}

// verifyLayoutRefs verifies the layout table and every attached ref:
// storage type, Place element type and layout-sensitive result type. A ref
// on any other operation is rejected.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — § 31.
func verifyLayoutRefs(module *Module) error {
	records, err := verifyLayoutTable(module)
	if err != nil {
		return err
	}
	for _, fn := range module.Functions {
		if fn == nil {
			continue // reported by the function verifier
		}
		for _, s := range fn.Storages {
			if err := verifyLayoutRef(records, s.Layout, s.Type, fmt.Sprintf("%s storage $%d", fn.ID, s.ID)); err != nil {
				return err
			}
		}
		// Place values with an element layout, for projection identity.
		placeLayouts := map[ValueID]LayoutRefID{}
		for _, b := range fn.Blocks {
			for _, op := range b.Operations {
				if op.Place != nil && op.Place.Layout != 0 && len(op.Results) != 0 {
					placeLayouts[op.Results[0].ID] = op.Place.Layout
				}
			}
		}
		for _, b := range fn.Blocks {
			for _, op := range b.Operations {
				site := fmt.Sprintf("%s %s", fn.ID, op.Kind)
				if err := verifyProjectionIdentity(records, placeLayouts, op, site); err != nil {
					return err
				}
				if op.Layout != 0 {
					if !namesResultLayout(module.Types, op) {
						return fmt.Errorf("%s is not layout sensitive but names layout #%d", site, op.Layout)
					}
					if err := verifyLayoutRef(records, op.Layout, op.Results[0].Type, site); err != nil {
						return err
					}
					if err := verifyReferencePhysicalPlan(module, op); err != nil {
						return fmt.Errorf("%s: %w", site, err)
					}
				}
				if op.Place == nil || op.Place.Layout == 0 {
					continue
				}
				if len(op.Results) == 0 {
					return fmt.Errorf("%s place names layout #%d without a Place result", site, op.Place.Layout)
				}
				typ, ok := module.Types.Lookup(op.Results[0].Type)
				if !ok || typ.Kind != TypePlace {
					return fmt.Errorf("%s place names layout #%d without a Place result", site, op.Place.Layout)
				}
				if err := verifyLayoutRef(records, op.Place.Layout, typ.Element, site+" place"); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// formatLayoutTable prints the plan and the layout records deterministically.
// Rules: rules/compiler/semantic_ir.md — § 108(5);
// rules/mlir/packages/sec-mlir-dialect_package24.md — § 31.
func formatLayoutTable(out *strings.Builder, module *Module) {
	if module.LayoutPlan == nil && len(module.Layouts) == 0 {
		return
	}
	out.WriteString("\n  layouts {\n")
	if plan := module.LayoutPlan; plan != nil {
		fmt.Fprintf(out, "    plan triple=%q os=%q arch=%q abi=%q profile=%q pointer=%d\n", plan.Triple, plan.TargetOS, plan.TargetArch, plan.ABI, plan.Profile, plan.PointerWidthBits)
	}
	for _, record := range module.Layouts {
		fmt.Fprintf(out, "    #%d !%d %q layout=%d kind=%s %s proof=%s", record.ID, record.Type, record.Requirement, record.Layout, record.Kind, record.Completeness, record.Proof)
		if record.Proof == LayoutProofResolved {
			fmt.Fprintf(out, " size=%s align=%s stride=%s", record.SizeBytes, record.AlignBytes, record.StrideBytes)
			if record.ElementCount != nil {
				fmt.Fprintf(out, " elements=%s element-stride=%s", record.ElementCount, record.ElementStride)
			}
			if len(record.FieldOffsets) != 0 {
				offsets := make([]string, len(record.FieldOffsets))
				for index, offset := range record.FieldOffsets {
					offsets[index] = offset.String()
				}
				fmt.Fprintf(out, " offsets=[%s]", strings.Join(offsets, ", "))
			}
		}
		for _, variant := range record.Variants {
			fmt.Fprintf(out, " variant(%s tag=%s payload=%s)", variant.Name, variant.Tag, variant.Offset)
		}
		for _, padding := range record.Padding {
			fmt.Fprintf(out, " padding(%d+%d", padding.Offset, padding.Length)
			if padding.Count != nil {
				fmt.Fprintf(out, " stride=%d count=%s", padding.Stride, padding.Count)
			}
			out.WriteByte(')')
		}
		if record.Admission != "" {
			fmt.Fprintf(out, " load=%s", record.Admission)
		}
		if len(record.Obligations) != 0 {
			fmt.Fprintf(out, " obligations=%q", record.Obligations)
		}
		if len(record.Missing) != 0 {
			fmt.Fprintf(out, " missing=%q", record.Missing)
		}
		out.WriteByte('\n')
	}
	out.WriteString("  }\n")
}

// sameResolverRecord reports whether two records copy the same resolver
// layout: the same requirement, policy, state and numbers.
// Rules: rules/mlir/semantic-ir/sec_semantic_ir_layout_package24.md — § 4.
func sameResolverRecord(a, b LayoutRecord) bool {
	return a.Requirement == b.Requirement && a.ReferencePolicy == b.ReferencePolicy && a.Kind == b.Kind &&
		a.Completeness == b.Completeness && sameBig(a.SizeBytes, b.SizeBytes) && sameBig(a.AlignBytes, b.AlignBytes)
}

// sameBig compares two optional exact layout numbers.
// Rules: rules/mlir/semantic-ir/sec_semantic_ir_layout_package24.md — § 4.
func sameBig(a, b *big.Int) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Cmp(b) == 0
}

// verifyLayoutIdentities checks that a resolved struct or union record has
// exactly the field and variant identities of its Semantic IR definition.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — § 31;
// rules/mlir/semantic-ir/sec_semantic_ir_layout_package24.md — § 3.
func verifyLayoutIdentities(module *Module, record LayoutRecord) error {
	if record.Proof != LayoutProofResolved {
		return nil
	}
	for _, definition := range module.Structs {
		if definition.TypeID == record.Type && record.Kind == layout.LayoutStruct && len(record.FieldOffsets) != len(definition.Fields) {
			return fmt.Errorf("layout #%d has %d field offsets for %d fields of !%d", record.ID, len(record.FieldOffsets), len(definition.Fields), record.Type)
		}
	}
	overlapping := false
	for _, definition := range module.Structs {
		overlapping = overlapping || definition.TypeID == record.Type && definition.Overlapping
	}
	if overlapping {
		// The members of a C union all start at byte 0 (ffi.md § 18).
		for index, offset := range record.FieldOffsets {
			if offset.Sign() != 0 || index < len(record.FieldSizes) && record.FieldSizes[index].Cmp(record.SizeBytes) > 0 {
				return fmt.Errorf("layout #%d places member %d of a C union outside its storage", record.ID, index)
			}
		}
		return nil
	}
	// Fields never overlap: each ends at or before the next declared field
	// and inside the extent (layout.md §§ 13, 47.3; struct.md § 15A(5)).
	if len(record.FieldSizes) != 0 {
		if len(record.FieldSizes) != len(record.FieldOffsets) {
			return fmt.Errorf("layout #%d has %d field sizes for %d field offsets", record.ID, len(record.FieldSizes), len(record.FieldOffsets))
		}
		for index, offset := range record.FieldOffsets {
			end := new(big.Int).Add(offset, record.FieldSizes[index])
			limit := record.SizeBytes
			if index+1 < len(record.FieldOffsets) {
				limit = record.FieldOffsets[index+1]
			}
			if limit != nil && end.Cmp(limit) > 0 {
				return fmt.Errorf("layout #%d field %d ends at %s, beyond %s", record.ID, index, end, limit)
			}
		}
	}
	for _, definition := range module.Unions {
		if definition.TypeID == record.Type && record.Kind == layout.LayoutVariant && len(record.Variants) != len(definition.Variants) {
			return fmt.Errorf("layout #%d has %d variants for %d variants of !%d", record.ID, len(record.Variants), len(definition.Variants), record.Type)
		}
	}
	return nil
}

// verifyProjectionIdentity rejects a field or variant projection whose
// identity does not exist in the resolved layout of its base Place.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 31, 32;
// rules/mlir/semantic-ir/sec_semantic_ir_layout_package24.md — § 6.
func verifyProjectionIdentity(records map[LayoutRefID]LayoutRecord, placeLayouts map[ValueID]LayoutRefID, op Operation, site string) error {
	if (op.Kind != OpPlaceField && op.Kind != OpPlaceUnionPayload) || len(op.Operands) == 0 {
		return nil
	}
	base, ok := records[placeLayouts[op.Operands[0]]]
	if !ok || base.Proof != LayoutProofResolved {
		return nil
	}
	switch {
	case op.Kind == OpPlaceField && base.Kind == layout.LayoutStruct:
		if int(op.StructField) >= len(base.FieldOffsets) {
			return fmt.Errorf("%s projects field #%d outside layout #%d", site, op.StructField, base.ID)
		}
	case op.Kind == OpPlaceUnionPayload && base.Kind == layout.LayoutVariant:
		for _, variant := range base.Variants {
			if variant.Index == int(op.UnionVariant) {
				return nil
			}
		}
		return fmt.Errorf("%s projects variant #%d outside layout #%d", site, op.UnionVariant, base.ID)
	}
	return nil
}

// UnresolvedLayoutError names the first layout-sensitive executable site
// without a complete layout under the emission plan (package24 § 31): an
// unavailable, unsupported or invalid layout is never replaced by a guess.
type UnresolvedLayoutError struct {
	Site    string
	Type    TypeID
	State   layout.LayoutCompleteness
	Missing []string
}

// Error names the site, type and layout state without a guessed size.
// Rules: rules/mlir/semantic-ir/sec_semantic_ir_layout_package24.md — § 2.
func (e *UnresolvedLayoutError) Error() string {
	text := fmt.Sprintf("%s needs a complete layout of !%d", e.Site, e.Type)
	if e.State != "" {
		text += fmt.Sprintf(" (%s", e.State)
		if len(e.Missing) != 0 {
			text += ": " + strings.Join(e.Missing, "; ")
		}
		text += ")"
	}
	return text
}

// VerifyExecutableLayout gates executable emission on layout (P24-33). A
// module analyzed under a plan carries a layout table, which must belong to
// the emission plan. Every storage, Place and construction/copy/move site of
// a by-value aggregate (struct, fixed array, union, Result), whose bytes the
// maintained track places physically, must then name a resolved record. With
// descriptors, which emission of a representation-bearing module asks for,
// the owned descriptors (string, dynamic array, Arena) must too; before that
// they are logical values that a profile without a descriptor may still carry. The source type and
// Place authority are untouched; the record only adds the representation of
// the same TypeID. References and slices join the gate with their physical
// lowering in package 26; a module without a layout table was not analyzed
// under a plan.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 31, 33;
// rules/mlir/semantic-ir/sec_semantic_ir_layout_package24.md — §§ 2, 4.
func VerifyExecutableLayout(module *Module, plan layout.CompilationPlanLayoutKey, descriptors bool) error {
	if module.LayoutPlan == nil {
		return nil
	}
	if *module.LayoutPlan != plan {
		return fmt.Errorf("Semantic IR layout table belongs to plan %s, not the emission plan %s", module.LayoutPlan, plan)
	}
	records := map[LayoutRefID]LayoutRecord{}
	for _, record := range module.Layouts {
		records[record.ID] = record
	}
	check := func(ref LayoutRefID, typ TypeID, site string) error {
		if !physicallyPlaced(module.Types, typ, descriptors) {
			return nil
		}
		record, ok := records[ref]
		if !ok {
			return &UnresolvedLayoutError{Site: site, Type: typ}
		}
		if record.Proof != LayoutProofResolved {
			return &UnresolvedLayoutError{Site: site, Type: typ, State: record.Completeness, Missing: record.Missing}
		}
		return nil
	}
	for _, fn := range module.Functions {
		for _, s := range fn.Storages {
			if err := check(s.Layout, s.Type, fmt.Sprintf("%s storage $%d", fn.ID, s.ID)); err != nil {
				return err
			}
		}
		for _, b := range fn.Blocks {
			for _, op := range b.Operations {
				if len(op.Results) == 0 {
					continue
				}
				site := fmt.Sprintf("%s %s", fn.ID, op.Kind)
				if op.Place != nil {
					if typ, ok := module.Types.Lookup(op.Results[0].Type); ok && typ.Kind == TypePlace {
						if err := check(op.Place.Layout, typ.Element, site+" place"); err != nil {
							return err
						}
					}
				}
				if namesResultLayout(module.Types, op) {
					if err := check(op.Layout, op.Results[0].Type, site); err != nil {
						return err
					}
				}
			}
		}
		// Field, element and variant projections must derive their
		// physical position from the resolved base layout (P24-34/35).
		if err := verifyProjectionModels(module, fn); err != nil {
			return err
		}
	}
	// Every obligation must be discharged with evidence (P24-36).
	return VerifyObligationLedger(module)
}

// physicallyPlaced reports whether values of typ are by-value
// aggregates, or with descriptors also owned descriptors, whose bytes the
// maintained track places.
// Rules: rules/memory/layout.md — §§ 11–16, 20(6), 21(7)–(8).
func physicallyPlaced(types *TypeTable, id TypeID, descriptors bool) bool {
	typ, ok := types.Lookup(id)
	if !ok {
		return false
	}
	switch typ.Kind {
	case TypeStruct, TypeArray, TypeUnion, TypeResult:
		return true
	case TypeString, TypeDynamicArray, TypeArena:
		return descriptors
	}
	return false
}

// LayoutRecordOf returns the record a layout ref names.
// Rules: rules/mlir/semantic-ir/sec_semantic_ir_layout_package24.md — § 5.
func (m *Module) LayoutRecordOf(ref LayoutRefID) (LayoutRecord, bool) {
	if m == nil || ref == 0 || int(ref) > len(m.Layouts) || m.Layouts[ref-1].ID != ref {
		return LayoutRecord{}, false
	}
	return m.Layouts[ref-1], true
}

// resolvedLayoutRecord returns a resolved record or the unresolved-layout
// error naming its state.
// Rules: rules/mlir/semantic-ir/sec_semantic_ir_layout_package24.md — §§ 2, 5.
func (m *Module) resolvedLayoutRecord(ref LayoutRefID, query string) (LayoutRecord, error) {
	record, ok := m.LayoutRecordOf(ref)
	if !ok {
		return LayoutRecord{}, &UnresolvedLayoutError{Site: fmt.Sprintf("%s of layout #%d", query, ref)}
	}
	if record.Proof != LayoutProofResolved {
		return LayoutRecord{}, &UnresolvedLayoutError{Site: fmt.Sprintf("%s of layout #%d", query, ref), Type: record.Type, State: record.Completeness, Missing: record.Missing}
	}
	return record, nil
}

// LayoutSizeOf, LayoutAlignOf, LayoutStrideOf and LayoutFieldOffset are the
// static layout queries of package24 § 32 (LayoutSizeOfOp, LayoutAlignOfOp,
// LayoutStrideOfOp, LayoutFieldOffsetOp), answered from the plan-bound
// analysis table at compile time; they are never runtime work, and an
// unresolved layout answers with its state instead of a guess. AlignOf is
// the internal query of compiler_known_members.md § 51.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — § 32;
// rules/mlir/semantic-ir/sec_semantic_ir_layout_package24.md — § 5;
// rules/compiler/compiler_known_members.md — § 51.
func (m *Module) LayoutSizeOf(ref LayoutRefID) (*big.Int, error) {
	record, err := m.resolvedLayoutRecord(ref, "SizeOf")
	if err != nil {
		return nil, err
	}
	return new(big.Int).Set(record.SizeBytes), nil
}

// LayoutAlignOf is the static alignment query (package24 § 32).
// Rules: rules/compiler/compiler_known_members.md — § 51.
func (m *Module) LayoutAlignOf(ref LayoutRefID) (*big.Int, error) {
	record, err := m.resolvedLayoutRecord(ref, "AlignOf")
	if err != nil {
		return nil, err
	}
	return new(big.Int).Set(record.AlignBytes), nil
}

// LayoutStrideOf is the static stride query (package24 § 32).
// Rules: rules/memory/layout.md — § 9.
func (m *Module) LayoutStrideOf(ref LayoutRefID) (*big.Int, error) {
	record, err := m.resolvedLayoutRecord(ref, "StrideOf")
	if err != nil {
		return nil, err
	}
	return new(big.Int).Set(record.StrideBytes), nil
}

// LayoutFieldOffset is the static field-offset query by exact field
// identity (package24 § 32); a field outside the layout is rejected.
// Rules: rules/memory/layout.md — §§ 11–12.
func (m *Module) LayoutFieldOffset(ref LayoutRefID, field StructFieldID) (*big.Int, error) {
	record, err := m.resolvedLayoutRecord(ref, "FieldOffset")
	if err != nil {
		return nil, err
	}
	if record.Kind != layout.LayoutStruct || int(field) >= len(record.FieldOffsets) {
		return nil, fmt.Errorf("field #%d is not a field of layout #%d", field, ref)
	}
	return new(big.Int).Set(record.FieldOffsets[field]), nil
}

// Representation operations of package24 § 32 / Semantic IR layout § 6. Sec
// keeps a minimal set by reusing existing operations whose meaning is the
// same; RepresentationEquivalents lists them. Layout require/resolve are the
// compile-time layout table (attachLayoutRefs), never operations.
const (
	RepresentationMaterialize    = "RepresentationMaterialize"
	RepresentationProjectField   = "RepresentationProjectField"
	RepresentationProjectElement = "RepresentationProjectElement"
	RepresentationProjectVariant = "RepresentationProjectVariant"
	RepresentationLoadValidated  = "RepresentationLoadValidated"
	RepresentationStoreValidated = "RepresentationStoreValidated"
	RepresentationCheckValidity  = "RepresentationCheckValidity"
	RepresentationDischarge      = "RepresentationDischarge"
)

// RepresentationEquivalents maps each canonical representation operation to
// the existing Semantic IR operations that carry its meaning:
//   - materialize: storage declaration/initialization and by-value
//     construction (storage and op layout refs);
//   - project: field, element and variant Places (Place layout refs) and
//     their value forms (array extract/replace, union unwrap);
//   - load/store: reads and writes of typed Places and storage; validity is
//     preserved because only typed values are ever stored, so a typed load
//     never forms T from foreign bytes;
//   - check validity: the checked formations of a typed value from another
//     representation (enum from integer, checked numeric/rune conversion,
//     named contract conversion, register bits);
//   - discharge: the guards whose proof the projection consumes (bounds,
//     reference epoch validity, active variant). Their outcome
//     classification is P24-36.
//
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — § 32;
// rules/mlir/semantic-ir/sec_semantic_ir_layout_package24.md — §§ 6, 8.
func RepresentationEquivalents() map[string][]OpKind {
	return map[string][]OpKind{
		RepresentationMaterialize: {OpStorageDeclare, OpStorageInit, OpStructConstruct, OpForeignUnionConstruct, OpUnionConstruct, OpArrayConstruct,
			OpArrayDefault, OpArrayDefaultEach, OpArrayFill},
		RepresentationProjectField:   {OpPlaceField},
		RepresentationProjectElement: {OpPlaceArrayElement, OpSliceElementPlace, OpDynamicArrayElementPlace, OpArrayExtract, OpArrayReplace},
		RepresentationProjectVariant: {OpPlaceUnionPayload, OpUnionUnwrapPayload, OpUnionUnwrapField},
		RepresentationLoadValidated:  {OpPlaceRead, OpStorageLoad, OpOwnCopyFromPlace, OpOwnMoveFromPlace},
		RepresentationStoreValidated: {OpPlaceWrite, OpStorageStore, OpStorageInit},
		RepresentationCheckValidity:  {OpEnumFromInteger, OpNumericConvertChecked, OpNamedConvert, OpNamedConstructValidated, OpRegisterValueFromBits},
		RepresentationDischarge: {OpPlaceArrayIndexInBounds, OpSliceIndexInBounds, OpDynamicArrayIndexInBounds,
			OpReferenceIsValid, OpUnionIsVariant},
	}
}

// RepresentationLayoutOf returns the layout ref governing one representation
// equivalent in fn: the op's own ref, its Place's ref, the ref of the storage
// it names, or the Place ref of its Place operand. Discharge guards have no
// layout of their own and return zero.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 31, 32.
func RepresentationLayoutOf(fn *Function, op Operation) LayoutRefID {
	switch op.Kind {
	case OpStorageDeclare, OpStorageInit, OpStorageLoad, OpStorageStore:
		for _, s := range fn.Storages {
			if s.ID == op.Storage {
				return s.Layout
			}
		}
		return 0
	case OpPlaceRead, OpPlaceWrite, OpOwnCopyFromPlace, OpOwnMoveFromPlace:
		if len(op.Operands) == 0 {
			return 0
		}
		for _, b := range fn.Blocks {
			for _, producer := range b.Operations {
				if producer.Place != nil && len(producer.Results) != 0 && producer.Results[0].ID == op.Operands[0] {
					return producer.Place.Layout
				}
			}
		}
		return 0
	}
	if op.Place != nil && op.Place.Layout != 0 {
		return op.Place.Layout
	}
	return op.Layout
}
