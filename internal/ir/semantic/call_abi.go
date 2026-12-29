package semantic

import (
	"errors"
	"fmt"
	"strings"

	"sec/internal/abi"
	"sec/internal/sema"
)

// CallABIRefID identifies one record of a module's call ABI table; zero means
// that no plan was selected.
type CallABIRefID uint32

// CallABIRecord is the read-only physical call contract of one concrete
// function under the module's plan. The function keeps its semantic
// signature, transfers and argument order; only later lowering uses the plan.
// A function whose physical representation is not selected yet has no plan and
// names the missing fact.
// Rules: rules/mlir/semantic-ir/sec_semantic_ir_callable_abi_package25.md —
// §§ 1–8; rules/mlir/packages/sec-mlir-dialect_package25.md — §§ 34, 38.
type CallABIRecord struct {
	ID         CallABIRefID
	Function   FunctionID
	Convention abi.ConventionFamily
	Resolved   bool
	Plan       abi.CallABIPlan
	// Fingerprint repeats the plan's fingerprint for printed and serialized
	// modules.
	Fingerprint string `json:",omitempty"`
	// Operands maps every explicit ABI parameter to its position among the
	// function's parameters, which also hold compiler inputs.
	Operands []int `json:",omitempty"`
	// VarArgs are the promoted extra argument types of one kind of C variadic
	// call. A record with them is the contract of those calls, not of the
	// function, which has its own record.
	VarArgs []TypeID `json:",omitempty"`
	// Missing is the reason an unresolved record has no plan.
	Missing string `json:",omitempty"`
}

// conventionOf is the calling-convention intent the source resolved to.
// Rules: rules/platform/abi.md — §4; sec_semantic_ir_callable_abi_package25.md — § 2.
func conventionOf(fn *Function) (abi.ConventionFamily, error) {
	if fn.ABI == "" {
		return abi.ConventionSec, nil
	}
	family := abi.ConventionFamily(fn.ABI)
	return family, family.Validate()
}

// isCallWithABI reports the operations that call their Callee directly.
// Rules: package25 § 38.
func isCallWithABI(kind OpKind) bool { return kind == OpDirectCall || kind == OpForeignCall }

// eachOperation visits every operation, including those of cleanup regions,
// and stops at the first error.
// Rules: rules/compiler/semantic_ir.md — § 36; package25 § 38.
func eachOperation(blocks []*Block, visit func(*Operation) error) error {
	for _, block := range blocks {
		for index := range block.Operations {
			op := &block.Operations[index]
			if err := visit(op); err != nil {
				return err
			}
			if op.Region != nil {
				if err := eachOperation(op.Region.Blocks, visit); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// attachCallABIs builds one call ABI record per function from the plan's ABI
// model and lets every direct call name its callee's record. Sema has already
// decided legality; a rejected representation is an unresolved record here and
// a compile error only for a foreign signature the selected ABI cannot carry.
// Rules: package25 §§ 8, 35, 38; rules/platform/abi.md — §§ 28–31.
func (b *builder) attachCallABIs() error {
	model, selected, modelError := b.analyzer.CallABIModel()
	if !selected {
		return nil
	}
	if key, ok := b.analyzer.LayoutPlanKey(); ok && b.module.LayoutPlan == nil {
		b.module.LayoutPlan = &key
	}
	if b.module.LayoutPlan == nil {
		return nil
	}
	if model != nil && model.PlanKey() != b.module.LayoutPlan.String() {
		return fmt.Errorf("call ABI model and layout table belong to different plans")
	}
	records := map[FunctionID]CallABIRefID{}
	functions := map[FunctionID]*Function{}
	for _, fn := range b.module.Functions {
		if fn == nil {
			continue
		}
		convention, err := conventionOf(fn)
		if err != nil {
			return fmt.Errorf("function %s: %w", fn.ID, err)
		}
		functions[fn.ID] = fn
		record := CallABIRecord{Function: fn.ID, Convention: convention}
		if err := b.appendCallABI(model, modelError, fn, &record, fn.Location); err != nil {
			return err
		}
		if fn.CallableSlot != 0 && record.Missing != "" {
			return &UnsupportedFeatureError{Feature: "call through " + fn.Name + " without a resolved call ABI (" + record.Missing + ")", Package: b.maxPackage, Location: fn.Location}
		}
		if fn.InterfaceSlot != nil && record.Missing != "" {
			// Only its plan tells how to call through a table entry.
			return &UnsupportedFeatureError{Feature: "interface dispatch of " + fn.Name + " without a resolved call ABI (" + record.Missing + ")", Package: b.maxPackage, Location: fn.Location}
		}
		fn.CallABI, records[fn.ID] = record.ID, record.ID
	}
	sites := map[string]CallABIRefID{}
	for _, fn := range b.module.Functions {
		if fn == nil {
			continue
		}
		types := valueTypes(fn)
		if err := eachOperation(fn.Blocks, func(op *Operation) error {
			if !isCallWithABI(op.Kind) {
				return nil
			}
			op.CallABI = records[op.Callee]
			callee := functions[op.Callee]
			if callee == nil || len(op.Operands) <= len(callee.Parameters) {
				return nil
			}
			record := CallABIRecord{Function: callee.ID, Convention: abi.ConventionC}
			for _, extra := range op.Operands[len(callee.Parameters):] {
				record.VarArgs = append(record.VarArgs, types[extra])
			}
			key := fmt.Sprint(callee.ID, record.VarArgs)
			if sites[key] == 0 {
				if err := b.appendCallABI(model, modelError, callee, &record, op.Location); err != nil {
					return err
				}
				sites[key] = record.ID
			}
			op.CallABI = sites[key]
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// appendCallABI plans one record and adds it to the module's table.
// Rules: package25 §§ 22, 35, 38; rules/platform/abi.md — §§ 24, 28–31.
func (b *builder) appendCallABI(model *abi.Model, modelError error, fn *Function, record *CallABIRecord, site Location) error {
	record.ID = CallABIRefID(len(b.module.CallABIs) + 1)
	if modelError != nil {
		record.Missing = modelError.Error()
	} else if err := b.planCallABI(model, fn, record); err != nil {
		var unsupported *abi.UnsupportedTransportError
		if record.Convention != abi.ConventionSec && errors.As(err, &unsupported) {
			return fmt.Errorf("function %s at %s: %w", fn.ID, formatLocation(site), err)
		}
		record.Missing, record.Operands = err.Error(), nil
	}
	b.module.CallABIs = append(b.module.CallABIs, *record)
	return nil
}

// valueTypes maps every value of a function, including those of its cleanup
// regions, to its type.
// Rules: rules/compiler/semantic_ir.md — § 36.
func valueTypes(fn *Function) map[ValueID]TypeID {
	types := map[ValueID]TypeID{}
	for _, parameter := range fn.Parameters {
		types[parameter.Value.ID] = parameter.Value.Type
	}
	var visit func(blocks []*Block)
	visit = func(blocks []*Block) {
		for _, block := range blocks {
			for _, parameter := range block.Parameters {
				types[parameter.ID] = parameter.Type
			}
			for index := range block.Operations {
				for _, result := range block.Operations[index].Results {
					types[result.ID] = result.Type
				}
				if region := block.Operations[index].Region; region != nil {
					visit(region.Blocks)
				}
			}
		}
	}
	visit(fn.Blocks)
	return types
}

// planCallABI builds the plan of one function from its semantic signature.
// Rules: package25 §§ 26, 35, 47; rules/platform/abi.md — §§ 21, 30.
func (b *builder) planCallABI(model *abi.Model, fn *Function, record *CallABIRecord) error {
	foreign := record.Convention != abi.ConventionSec
	value := func(id TypeID, reference *ReferenceMetadata, parameter bool) (abi.ValueRequest, error) {
		source, ok := b.sourceTypeOf(id)
		if !ok {
			return abi.ValueRequest{}, fmt.Errorf("type !%d has no source layout request", id)
		}
		if foreign && parameter && referenceRepresented(b.module.Types, id) {
			if typ, ok := b.module.Types.Lookup(id); ok && typ.Kind == TypeReference {
				return abi.ValueRequest{TypeIdentity: "foreign " + formatType(typ), ForeignReference: true}, nil
			}
		}
		fact, ok := b.analyzer.ResolvedLayoutFactOf(source)
		if reference != nil && referenceRepresented(b.module.Types, id) {
			fact, ok = b.analyzer.ResolvedReferenceLayoutFactOf(source, referenceRepresentationFacts(reference))
		}
		if !ok {
			return abi.ValueRequest{}, fmt.Errorf("type !%d has no resolved layout", id)
		}
		return abi.ValueRequest{TypeIdentity: fact.Requirement, Layout: fact.Layout.ID}, nil
	}
	request := abi.CallRequest{Callable: string(fn.ID), Convention: record.Convention, Variadic: fn.CVariadic}
	if fn.Specialization != nil {
		request.Instantiation = fn.Specialization.Identity
		if request.Instantiation == "" {
			request.Instantiation = fn.Specialization.Template
		}
	}
	if !typeHasKind(b.module.Types, fn.ReturnType, TypeVoid) {
		result, err := value(fn.ReturnType, returnedReference(b.module.Types, fn.ReturnType), false)
		if err != nil {
			return err
		}
		request.Return = &result
	}
	for index, parameter := range fn.Parameters {
		if fn.CPointerCallee && index == 0 {
			continue // the address called, not an argument of the C function
		}
		if parameter.HiddenAllocationContext {
			request.Hidden = append(request.Hidden, abi.AllocationContextRole)
			continue
		}
		argument, err := value(parameter.Value.Type, parameter.Reference, true)
		if fn.CallableSlot != 0 && index == hiddenParameterCount(fn) {
			// The target receives the environment, not the function value.
			environment, failed := b.environmentType()
			if failed != nil {
				return failed
			}
			argument, err = value(environment, nil, true)
		} else if fn.InterfaceSlot != nil && index == hiddenParameterCount(fn) {
			argument, err = b.interfaceObjectRequest(parameter)
		}
		if err != nil {
			return fmt.Errorf("parameter %d: %w", index, err)
		}
		request.Parameters = append(request.Parameters, argument)
		record.Operands = append(record.Operands, index)
	}
	for index, extra := range record.VarArgs {
		argument, err := value(extra, nil, true)
		if err != nil {
			return fmt.Errorf("variadic argument %d: %w", index, err)
		}
		request.VarArgs = append(request.VarArgs, argument)
	}
	plan, err := model.BuildCallPlan(request)
	if err != nil {
		return err
	}
	record.Plan, record.Resolved, record.Fingerprint = plan, true, plan.Fingerprint()
	return nil
}

// returnedReference states that a directly returned reference or view is a
// proven one: its validity was settled in the callee, and a caller that needs
// an epoch keeps that of its own argument.
// Rules: rules/memory/reference_model.md — § 45(6); rules/platform/abi.md — § 21.
func returnedReference(types *TypeTable, id TypeID) *ReferenceMetadata {
	if !referenceRepresented(types, id) {
		return nil
	}
	return packReference(packIdentity, sema.ReferenceProvenanceParameter, "caller-owned-borrow")
}

// CallABIOf returns the call ABI record a reference names.
// Rules: package25 § 38.
func (m *Module) CallABIOf(ref CallABIRefID) (CallABIRecord, bool) {
	if ref == 0 || int(ref) > len(m.CallABIs) {
		return CallABIRecord{}, false
	}
	return m.CallABIs[ref-1], true
}

// verifyCallABIs checks the table against the semantic signatures: one record
// per function under the module's plan, the same positions and hidden inputs,
// representations that agree with the layout table, and calls that name their
// callee's record.
// Rules: sec_semantic_ir_callable_abi_package25.md — § 9; package25 §§ 38, 43.
func verifyCallABIs(module *Module) error {
	if len(module.CallABIs) == 0 {
		for _, fn := range module.Functions {
			if fn != nil && fn.CallABI != 0 {
				return fmt.Errorf("function %s names call ABI #%d without a table", fn.ID, fn.CallABI)
			}
		}
		return nil
	}
	if module.LayoutPlan == nil {
		return fmt.Errorf("call ABI table has no plan")
	}
	functions := map[FunctionID]*Function{}
	for _, fn := range module.Functions {
		if fn != nil {
			functions[fn.ID] = fn
		}
	}
	layouts := map[TypeID][]LayoutRecord{}
	for _, record := range module.Layouts {
		if record.Proof == LayoutProofResolved {
			layouts[record.Type] = append(layouts[record.Type], record)
		}
	}
	seen := map[FunctionID]bool{}
	for index, record := range module.CallABIs {
		site := fmt.Sprintf("call ABI #%d", record.ID)
		if record.ID != CallABIRefID(index+1) {
			return fmt.Errorf("%s out of order", site)
		}
		fn := functions[record.Function]
		if len(record.VarArgs) != 0 {
			if fn == nil || !fn.CVariadic || !seen[record.Function] {
				return fmt.Errorf("%s has variadic arguments but no variadic callee before it", site)
			}
		} else if fn == nil || seen[record.Function] || fn.CallABI != record.ID {
			return fmt.Errorf("%s does not belong to exactly one function that names it", site)
		}
		seen[record.Function] = true
		if convention, err := conventionOf(fn); err != nil || convention != record.Convention {
			return fmt.Errorf("%s has convention %q, function %s has %q", site, record.Convention, fn.ID, fn.ABI)
		}
		if err := verifyCallABIRecord(module, fn, record, layouts); err != nil {
			return fmt.Errorf("%s of %s: %w", site, fn.ID, err)
		}
	}
	for _, fn := range module.Functions {
		if fn == nil {
			continue
		}
		if !seen[fn.ID] {
			return fmt.Errorf("function %s has no call ABI record", fn.ID)
		}
		types := valueTypes(fn)
		if err := eachOperation(fn.Blocks, func(op *Operation) error {
			if !isCallWithABI(op.Kind) {
				if op.CallABI != 0 {
					return fmt.Errorf("%s %s names call ABI #%d but is not a direct call", fn.ID, op.Kind, op.CallABI)
				}
				return nil
			}
			callee := functions[op.Callee]
			if callee != nil && len(op.Operands) > len(callee.Parameters) {
				record, known := module.CallABIOf(op.CallABI)
				extras := op.Operands[len(callee.Parameters):]
				if !known || record.Function != op.Callee || len(record.VarArgs) != len(extras) {
					return fmt.Errorf("%s calls variadic %s without the call ABI of its arguments", fn.ID, op.Callee)
				}
				for index, extra := range extras {
					if types[extra] != record.VarArgs[index] {
						return fmt.Errorf("%s calls %s with another type for variadic argument %d than call ABI #%d", fn.ID, op.Callee, index, op.CallABI)
					}
				}
				return nil
			}
			if callee != nil && op.CallABI != callee.CallABI {
				return fmt.Errorf("%s calls %s through call ABI #%d instead of #%d", fn.ID, op.Callee, op.CallABI, callee.CallABI)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// verifyCallABIRecord checks one record against its function's signature.
// Rules: sec_semantic_ir_callable_abi_package25.md — §§ 1, 4, 6, 9.
func verifyCallABIRecord(module *Module, fn *Function, record CallABIRecord, layouts map[TypeID][]LayoutRecord) error {
	if !record.Resolved {
		if record.Missing == "" || record.Fingerprint != "" || len(record.Operands) != 0 {
			return fmt.Errorf("an unresolved plan must name only what is missing")
		}
		return nil
	}
	spec, err := record.Plan.Spec()
	if err != nil {
		return err
	}
	if spec.Callable != string(fn.ID) || spec.Model.Identity.Family != record.Convention || spec.Model.PlanKey != module.LayoutPlan.String() || record.Fingerprint != record.Plan.Fingerprint() {
		return fmt.Errorf("the plan belongs to another callable, convention or CompilationPlan")
	}
	if spec.Variadic != fn.CVariadic || len(spec.VarArgs) != len(record.VarArgs) {
		return fmt.Errorf("the plan and the declaration disagree about variadic arguments")
	}
	if typeHasKind(module.Types, fn.ReturnType, TypeVoid) != (spec.Return == nil) {
		return fmt.Errorf("the plan and the function disagree about a result")
	}
	agrees := func(what string, id TypeID, planned abi.PlannedValue) error {
		for _, layoutRecord := range layouts[id] {
			prefix := fmt.Sprintf("s%s/a%s/", layoutRecord.SizeBytes, layoutRecord.AlignBytes)
			if strings.HasPrefix(planned.Representation, prefix) {
				return nil
			}
		}
		if len(layouts[id]) != 0 && !strings.HasSuffix(planned.Representation, "/foreign-address") {
			return fmt.Errorf("%s was classified from %s, not from its layout record", what, planned.Representation)
		}
		return nil
	}
	if spec.Return != nil {
		if err := agrees("the result", fn.ReturnType, *spec.Return); err != nil {
			return err
		}
	}
	context, operands := false, []int{}
	for index, parameter := range fn.Parameters {
		if fn.CPointerCallee && index == 0 {
			continue
		}
		if parameter.HiddenAllocationContext {
			context = true
			continue
		}
		operands = append(operands, index)
	}
	for _, hidden := range spec.Hidden {
		if hidden.Role == abi.AllocationContextRole {
			if !context {
				return fmt.Errorf("the plan has an allocation context the function does not take")
			}
			context = false
		}
	}
	if context {
		return fmt.Errorf("the plan drops the function's allocation context")
	}
	if len(spec.Parameters) != len(operands) || len(record.Operands) != len(operands) {
		return fmt.Errorf("the plan has %d parameters, the function %d", len(spec.Parameters), len(operands))
	}
	for ordinal, operand := range operands {
		if record.Operands[ordinal] != operand {
			return fmt.Errorf("parameter %d maps to operand %d instead of %d", ordinal, record.Operands[ordinal], operand)
		}
		if dispatched(fn) && operand == hiddenParameterCount(fn) {
			// The implementation takes the object's address, not the view.
			if info, err := spec.Parameters[ordinal].Info.Snapshot(); err != nil || info.Kind != abi.Direct || len(info.Parts) != 1 {
				return fmt.Errorf("the first operand of a dispatched call is one address")
			}
			continue
		}
		if err := agrees(fmt.Sprintf("parameter %d", ordinal), fn.Parameters[operand].Value.Type, spec.Parameters[ordinal]); err != nil {
			return err
		}
	}
	for index, extra := range record.VarArgs {
		if err := agrees(fmt.Sprintf("variadic argument %d", index), extra, spec.VarArgs[index]); err != nil {
			return err
		}
	}
	return nil
}

// VerifyCallABICompatibility compares every imported declaration of a unit
// with the unit that defines it: the physical contracts must be equal, and an
// unresolved contract is compatible only with the same unresolved contract.
// Rules: rules/platform/abi.md — §§ 31, 35–37; package25 §§ 37, 46.
func VerifyCallABICompatibility(importer, definer *Module) error {
	defined := map[FunctionID]CallABIRecord{}
	for _, record := range definer.CallABIs {
		if len(record.VarArgs) == 0 {
			defined[record.Function] = record
		}
	}
	for _, fn := range importer.Functions {
		if fn == nil || !fn.Imported || fn.DefiningModule != definer.Identity {
			continue
		}
		caller, known := importer.CallABIOf(fn.CallABI)
		callee, present := defined[fn.ID]
		if !present {
			continue // the linker reports a missing definition
		}
		if !known || caller.Resolved != callee.Resolved {
			return fmt.Errorf("%s has different ABI contracts in %s and %s", fn.ID, importer.Identity, definer.Identity)
		}
		if caller.Resolved {
			if err := caller.Plan.Signature().CheckCompatible(callee.Plan.Signature()); err != nil {
				return fmt.Errorf("%s: %w", fn.ID, err)
			}
		}
	}
	return nil
}

// formatCallABITable prints the records deterministically.
// Rules: rules/compiler/semantic_ir.md — § 108(5); package25 §§ 38, 50.
func formatCallABITable(out *strings.Builder, module *Module) {
	if len(module.CallABIs) == 0 {
		return
	}
	out.WriteString("\n  call-abis {\n")
	for _, record := range module.CallABIs {
		fmt.Fprintf(out, "    #%d %q convention=%s", record.ID, record.Function, record.Convention)
		if !record.Resolved {
			fmt.Fprintf(out, " unresolved missing=%q\n", record.Missing)
			continue
		}
		spec, err := record.Plan.Spec()
		if err != nil {
			fmt.Fprintf(out, " invalid=%q\n", err)
			continue
		}
		fmt.Fprintf(out, " model=%s result=%s", spec.Model.Physical, transportText(spec.Return))
		for _, hidden := range spec.Hidden {
			fmt.Fprintf(out, " hidden=%s", hidden.Role)
		}
		for index := range spec.Parameters {
			fmt.Fprintf(out, " p%d=%s", index, transportText(&spec.Parameters[index]))
		}
		for index := range spec.VarArgs {
			fmt.Fprintf(out, " v%d=%s", index, transportText(&spec.VarArgs[index]))
		}
		fmt.Fprintf(out, " stack=%d %s\n", spec.Stack.ArgumentBytes, record.Fingerprint)
	}
	out.WriteString("  }\n")
}

// transportText is the short spelling of one planned value: the passing kind
// with its machine classes and widths, and the stack offset when it has one.
// Rules: package25 § 50.
func transportText(value *abi.PlannedValue) string {
	if value == nil {
		return "none"
	}
	info, err := value.Info.Snapshot()
	if err != nil {
		return "invalid"
	}
	text := string(info.Kind)
	if len(info.Parts) != 0 {
		parts := make([]string, len(info.Parts))
		for index, part := range info.Parts {
			parts[index] = fmt.Sprintf("%s%d", part.Class, part.WidthBits)
		}
		text += "(" + strings.Join(parts, ",") + ")"
	}
	if value.Assignment.Stack != nil {
		text += fmt.Sprintf("@stack+%d", value.Assignment.Stack.OffsetBytes)
	}
	return text
}
