package secmlir

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"sort"
	"strings"

	"sec/internal/ir/semantic"
)

// layoutSchema is the first Sec MLIR schema with the plan-scoped layout
// table and the #sec.layout result reference (SEC-MLIR-P24, dialect v20).
const layoutSchema = 20

// layoutSite is one emitted operation whose result carries a layout ref:
// the byte range of its text in the output and the ref it names.
type layoutSite struct {
	start, end int
	ref        semantic.LayoutRefID
}

// emitLayoutTable writes, from schema 20, the module's plan key and every
// layout record whose semantic type has an MLIR spelling as
// sec.layout_plan = "<key>", its fingerprint sec.layout_plan_id = "P<16 hex
// digits of SHA-256(key)>" that every #sec.layout names, and
// sec.layouts = {"L<id>" = {...}}: the immutable
// canonical ResolvedLayout facts Semantic IR copied from the resolver, never
// a second field list. Unresolved records keep their state and missing
// facts without guessed sizes.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v20.md — §§ 1-2, 11;
// rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 31-32, 37, 39;
// rules/declarations/struct.md — § 15A.
func (e *emitter) emitLayoutTable() error {
	if e.schemaVersion < layoutSchema || e.module.LayoutPlan == nil {
		// Explicit MD-019 placement exists only in the resolved layout
		// records; without the table the native lowering would use natural
		// placement, which is a silent second layout (struct.md § 15A).
		for _, definition := range e.module.Structs {
			if definition.Overlapping {
				return &UnsupportedLoweringError{Feature: "C union " + definition.Name + " without the schema-20 layout table", SchemaVersion: e.schemaVersion}
			}
			if definition.ExplicitLayout {
				return &UnsupportedLoweringError{Feature: "explicit layout modifiers (pack/minAlign/byteOffset, MD-019) on struct " + definition.Name + " without the schema-20 layout table", SchemaVersion: e.schemaVersion}
			}
		}
		return nil
	}
	key := e.module.LayoutPlan.String()
	digest := sha256.Sum256([]byte(key))
	e.layoutPlan = "P" + hex.EncodeToString(digest[:8])
	e.layoutRecords = map[semantic.LayoutRefID]bool{}
	placements, foreignData := map[semantic.TypeID]string{}, map[semantic.TypeID]string{}
	for _, definition := range e.module.Structs {
		foreignData[definition.TypeID] = foreignDataText(definition)
		switch {
		case definition.Overlapping:
			placements[definition.TypeID] = "overlap"
		case definition.ExplicitLayout:
			placements[definition.TypeID] = "explicit"
		}
	}
	records := append([]semantic.LayoutRecord(nil), e.module.Layouts...)
	sort.Slice(records, func(i, j int) bool { return records[i].ID < records[j].ID })
	entries := make([]string, 0, len(records))
	for _, record := range records {
		typeText, err := e.typeText(record.Type)
		if err != nil {
			// A type without an MLIR spelling has no emitted value either.
			continue
		}
		entry, err := layoutRecordText(record, typeText, placements[record.Type])
		if err != nil {
			return err
		}
		if facts := foreignData[record.Type]; facts != "" {
			entry = "c_data = " + facts + ", " + entry
		}
		e.layoutRecords[record.ID] = true
		entries = append(entries, fmt.Sprintf("L%d = {%s}", record.ID, entry))
	}
	fmt.Fprintf(&e.out, "sec.layout_plan = %s, sec.layout_plan_id = %s, sec.layouts = {%s}, ", mlirString(key), mlirString(e.layoutPlan), strings.Join(entries, ", "))
	return nil
}

// layoutRecordText spells one record's fields in sorted attribute order.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v20.md — § 2;
// rules/mlir/packages/sec-mlir-dialect_package24.md — § 39.
func layoutRecordText(record semantic.LayoutRecord, typeText, placement string) (string, error) {
	fields := map[string]string{
		"type":         typeText,
		"kind":         mlirString(string(record.Kind)),
		"completeness": mlirString(string(record.Completeness)),
		"proof":        mlirString(record.Proof),
	}
	integer := func(name string, value *big.Int) error {
		if value == nil {
			return nil
		}
		if !value.IsInt64() {
			return &UnsupportedLoweringError{Feature: fmt.Sprintf("layout L%d %s %s beyond i64", record.ID, name, value)}
		}
		fields[name] = fmt.Sprintf("%d : i64", value.Int64())
		return nil
	}
	for name, value := range map[string]*big.Int{
		"size": record.SizeBytes, "align": record.AlignBytes, "stride": record.StrideBytes,
		"element_count": record.ElementCount, "element_stride": record.ElementStride,
	} {
		if err := integer(name, value); err != nil {
			return "", err
		}
	}
	if len(record.FieldOffsets) > 0 {
		offsets := make([]string, len(record.FieldOffsets))
		for index, offset := range record.FieldOffsets {
			if offset == nil || !offset.IsInt64() {
				return "", &UnsupportedLoweringError{Feature: fmt.Sprintf("layout L%d field offset beyond i64", record.ID)}
			}
			offsets[index] = fmt.Sprintf("%d : i64", offset.Int64())
		}
		fields["field_offsets"] = "[" + strings.Join(offsets, ", ") + "]"
		if len(record.FieldSizes) == len(record.FieldOffsets) {
			sizes := make([]string, len(record.FieldSizes))
			for index, size := range record.FieldSizes {
				if size == nil || !size.IsInt64() {
					return "", &UnsupportedLoweringError{Feature: fmt.Sprintf("layout L%d field size beyond i64", record.ID)}
				}
				sizes[index] = fmt.Sprintf("%d : i64", size.Int64())
			}
			fields["field_sizes"] = "[" + strings.Join(sizes, ", ") + "]"
		}
		if placement != "" {
			// "explicit" offsets are the resolver's MD-019 placement, which the
			// native lowering realizes with explicit padding (struct.md § 15A);
			// "overlap" members share the storage of a C union (ffi.md § 18).
			fields["placement"] = mlirString(placement)
		}
	}
	if len(record.Variants) > 0 {
		variants := make([]string, len(record.Variants))
		for index, variant := range record.Variants {
			if variant.Tag == nil || variant.Offset == nil || !variant.Tag.IsInt64() || !variant.Offset.IsInt64() {
				return "", &UnsupportedLoweringError{Feature: fmt.Sprintf("layout L%d variant %s without an i64 tag and offset", record.ID, variant.Name)}
			}
			variants[index] = fmt.Sprintf("{index = %d : i64, offset = %d : i64, tag = %d : i64}", variant.Index, variant.Offset.Int64(), variant.Tag.Int64())
		}
		fields["variants"] = "[" + strings.Join(variants, ", ") + "]"
	}
	if record.ReferencePolicy != "" {
		fields["reference_policy"] = mlirString(record.ReferencePolicy)
	}
	if record.AddressDomain != "" {
		fields["address_domain"] = mlirString(record.AddressDomain)
	}
	if record.Admission != "" {
		fields["admission"] = mlirString(string(record.Admission))
	}
	strs := func(values []string) string {
		quoted := make([]string, len(values))
		for index, value := range values {
			quoted[index] = mlirString(value)
		}
		return "[" + strings.Join(quoted, ", ") + "]"
	}
	if len(record.Obligations) > 0 {
		fields["obligations"] = strs(record.Obligations)
	}
	if record.Completeness != "complete" {
		fields["missing"] = strs(record.Missing)
	}
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)
	parts := make([]string, len(names))
	for index, name := range names {
		parts[index] = name + " = " + fields[name]
	}
	return strings.Join(parts, ", "), nil
}

// noteLayoutSite records the text of one emitted operation whose result has
// a layout ref in the emitted table (schema 20).
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 31, 39;
// rules/memory/layout.md — §§ 17, 37.
func (e *emitter) noteLayoutSite(operation semantic.Operation, start int) {
	if e.layoutRecords == nil || operation.Layout == 0 || !e.layoutRecords[operation.Layout] || len(operation.Results) == 0 {
		return
	}
	// A register value is a logical bit pattern: its storage unit is a target
	// fact that no operation materializes yet (layout.md §§ 17(3), 37).
	if operation.Kind == semantic.OpRegisterValueFromBits {
		if record, ok := e.module.LayoutRecordOf(operation.Layout); ok && record.Proof != semantic.LayoutProofResolved {
			return
		}
	}
	e.layoutSites = append(e.layoutSites, layoutSite{start: start, end: e.out.Len(), ref: operation.Layout})
}

// applyLayoutSites adds sec.layout = #sec.layout<id, plan> to the attribute
// dictionary of every recorded single-line operation in one pass over the
// output; region operations get theirs from --sec-resolve-layouts.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v20.md — § 2;
// rules/mlir/packages/sec-mlir-dialect_package24.md — § 35(2).
func (e *emitter) applyLayoutSites() error {
	if len(e.layoutSites) == 0 {
		return nil
	}
	text := e.out.String()
	var out strings.Builder
	out.Grow(len(text) + len(e.layoutSites)*(len(e.layoutPlan)+48))
	previous := 0
	for _, site := range e.layoutSites {
		chunk := text[site.start:site.end]
		attribute := fmt.Sprintf("sec.layout = #sec.layout<id = %d, plan = %s>", site.ref, mlirString(e.layoutPlan))
		annotated, ok := withOperationAttribute(chunk, attribute)
		if !ok {
			// A multi-line (region) operation has no single attribute site;
			// --sec-resolve-layouts attaches the same canonical reference
			// from sec.layouts (package24 § 35(2)).
			continue
		}
		out.WriteString(text[previous:site.start])
		out.WriteString(annotated)
		previous = site.end
	}
	out.WriteString(text[previous:])
	e.out.Reset()
	e.out.WriteString(out.String())
	e.layoutSites = nil
	return nil
}

// withOperationAttribute adds one attribute to the single-line operation
// text: into its attribute dictionary when it has one, otherwise as a new
// dictionary before the type signature. Quoted strings and nested brackets
// are skipped, so property values never split the operation.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v20.md — § 2.
func withOperationAttribute(chunk, attribute string) (string, bool) {
	if strings.Count(strings.TrimRight(chunk, "\n"), "\n") != 0 {
		return "", false
	}
	depth, quoted := 0, false
	opens := []int{}
	for index := 0; index < len(chunk); index++ {
		c := chunk[index]
		switch {
		case quoted:
			if c == '\\' {
				index++
			} else if c == '"' {
				quoted = false
			}
		case c == '"':
			quoted = true
		case c == '-' && index+1 < len(chunk) && chunk[index+1] == '>':
			index++
		case c == '(' || c == '[' || c == '{' || c == '<':
			if depth == 0 && c == '{' {
				opens = append(opens, index)
			}
			depth++
		case c == ')' || c == ']' || c == '}' || c == '>':
			depth--
		case depth == 0 && c == ':' && index > 0 && chunk[index-1] == ' ' && index+1 < len(chunk) && chunk[index+1] == ' ':
			before := strings.TrimRight(chunk[:index], " ")
			if strings.HasSuffix(before, "}") && len(opens) > 0 {
				open := opens[len(opens)-1]
				if open == 0 || chunk[open-1] != '<' {
					close := len(before) - 1
					return chunk[:close] + ", " + attribute + chunk[close:], true
				}
			}
			return before + " {" + attribute + "} " + chunk[index:], true
		}
	}
	return "", false
}
