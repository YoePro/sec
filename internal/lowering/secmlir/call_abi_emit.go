package secmlir

import (
	"fmt"
	"strings"

	"sec/internal/abi"
	"sec/internal/ir/semantic"
)

// callABISchema is the first Sec MLIR schema with the call ABI table and the
// #sec.abi.call_plan reference (SEC-MLIR-P25, dialect v21).
const callABISchema = 21

// emitCallABITable writes, from schema 21, the resolved ABI model of the plan
// as sec.abi.model and one physical call contract per function as
// sec.abi.call_plans = {"A<id>" = {...}}. The records copy the immutable plans
// of Semantic IR; no transport is decided here.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v21.md — §§ 1–3, 14;
// rules/mlir/packages/sec-mlir-dialect_package25.md — §§ 39, 41.
func (e *emitter) emitCallABITable() error {
	if e.schemaVersion < callABISchema || len(e.module.CallABIs) == 0 || e.module.LayoutPlan == nil {
		return nil
	}
	physical := ""
	entries := make([]string, 0, len(e.module.CallABIs))
	for _, record := range e.module.CallABIs {
		text, model, err := callABIText(record, e.module)
		if err != nil {
			return fmt.Errorf("call ABI of %s: %w", record.Function, err)
		}
		if model != "" {
			physical = model
		}
		entries = append(entries, fmt.Sprintf("A%d = {%s}", record.ID, text))
	}
	fmt.Fprintf(&e.out, "sec.abi.call_plans = {%s}, ", strings.Join(entries, ", "))
	if physical != "" {
		fmt.Fprintf(&e.out, "sec.abi.model = {compiler = %s, physical = %s, schema = %s}, ", mlirString(abi.NativeCompilerABIVersion), mlirString(physical), mlirString(abi.ABISchema))
	}
	return nil
}

// callABIReference is the attribute text naming one record, or empty.
// Rules: sec_mlir_dialect_v21.md — § 3; package25 § 41.
func (e *emitter) callABIReference(ref semantic.CallABIRefID) string {
	record, ok := e.module.CallABIOf(ref)
	if !ok || e.schemaVersion < callABISchema {
		return ""
	}
	return fmt.Sprintf("sec.abi.call_plan = #sec.abi.call_plan<id = %d, fingerprint = %s>", record.ID, mlirString(record.Fingerprint))
}

// callABIText spells one record and returns its physical model name.
// Rules: sec_mlir_dialect_v21.md — §§ 3, 14; package25 §§ 34, 41, 50.
func callABIText(record semantic.CallABIRecord, module *semantic.Module) (string, string, error) {
	fields := []string{"callable = " + mlirString(string(record.Function)), "convention = " + mlirString(string(record.Convention))}
	if !record.Resolved {
		return strings.Join(append(fields, "missing = "+mlirString(record.Missing)), ", "), "", nil
	}
	spec, err := record.Plan.Spec()
	if err != nil {
		return "", "", err
	}
	fields = append(fields, "fingerprint = "+mlirString(record.Fingerprint), "model = "+mlirString(spec.Model.Identity.Model))
	if spec.Instantiation != "" {
		fields = append(fields, "instantiation = "+mlirString(spec.Instantiation))
	}
	if len(spec.Hidden) != 0 {
		hidden := make([]string, len(spec.Hidden))
		for index, parameter := range spec.Hidden {
			hidden[index] = "{role = " + mlirString(string(parameter.Role)) + assignmentText(parameter.Assignment) + "}"
		}
		fields = append(fields, "hidden = ["+strings.Join(hidden, ", ")+"]")
	}
	if spec.Return != nil {
		text, err := plannedValueText(*spec.Return)
		if err != nil {
			return "", "", err
		}
		fields = append(fields, "result = {"+text+"}")
	}
	names := functionParameterNames(module, record.Function)
	parameters := make([]string, len(spec.Parameters))
	for index, parameter := range spec.Parameters {
		text, err := plannedValueText(parameter)
		if err != nil {
			return "", "", err
		}
		operand := record.Operands[index]
		name := ""
		if operand < len(names) {
			name = names[operand]
		}
		parameters[index] = fmt.Sprintf("{operand = %d : i64, source_name = %s, %s}", operand, mlirString(name), text)
	}
	fields = append(fields, "parameters = ["+strings.Join(parameters, ", ")+"]")
	stack := fmt.Sprintf("align = %d : i64, bytes = %d : i64, home = %d : i64", spec.Stack.AlignmentBytes, spec.Stack.ArgumentBytes, spec.Stack.HomeBytes)
	if spec.Stack.VariadicFloats != nil {
		stack += fmt.Sprintf(", variadic_floats = %d : i64", *spec.Stack.VariadicFloats)
	}
	fields = append(fields, "stack = {"+stack+"}")
	if spec.Variadic {
		fields = append(fields, "variadic = true")
	}
	if len(spec.VarArgs) != 0 {
		// The contract of one kind of variadic call, not of the declaration.
		extras := make([]string, len(spec.VarArgs))
		for index, argument := range spec.VarArgs {
			text, err := plannedValueText(argument)
			if err != nil {
				return "", "", err
			}
			extras[index] = "{" + text + "}"
		}
		fields = append(fields, "varargs = ["+strings.Join(extras, ", ")+"]")
	}
	return strings.Join(fields, ", "), spec.Model.Physical, nil
}

// functionParameterNames returns the source parameter names of a function.
// Rules: package25 § 50.
func functionParameterNames(module *semantic.Module, id semantic.FunctionID) []string {
	for _, function := range module.Functions {
		if function != nil && function.ID == id {
			names := make([]string, len(function.Parameters))
			for index, parameter := range function.Parameters {
				names[index] = parameter.Name
			}
			return names
		}
	}
	return nil
}

// plannedValueText spells the transport of one semantic value with its source
// type for diagnostics and debug maps.
// Rules: package25 §§ 33, 41, 50; rules/platform/abi.md — §§ 9–14.
func plannedValueText(value abi.PlannedValue) (string, error) {
	info, err := value.Info.Snapshot()
	if err != nil {
		return "", err
	}
	text := fmt.Sprintf("align = %d : i64, kind = %s, representation = %s, source_type = %s", info.AlignmentBytes, mlirString(string(info.Kind)), mlirString(value.Representation), mlirString(value.TypeIdentity))
	if info.Indirect != nil {
		text += ", storage = " + mlirString(string(info.Indirect.Role))
	}
	if len(info.Attributes) != 0 {
		attributes := make([]string, len(info.Attributes))
		for index, attribute := range info.Attributes {
			attributes[index] = fmt.Sprintf("{name = %s, value = %s}", mlirString(attribute.Name), mlirString(attribute.Value))
		}
		text += ", attributes = [" + strings.Join(attributes, ", ") + "]"
	}
	if len(info.Parts) != 0 {
		parts := make([]string, len(info.Parts))
		for index, part := range info.Parts {
			path := make([]string, len(part.SemanticFieldPath))
			for position, field := range part.SemanticFieldPath {
				path[position] = fmt.Sprintf("%d : i64", field)
			}
			parts[index] = fmt.Sprintf("{class = %s, extension = %s, offset = %d : i64, path = [%s], width = %d : i64}", mlirString(string(part.Class)), mlirString(string(part.Extension)), part.OffsetBits, strings.Join(path, ", "), part.WidthBits)
		}
		text += ", parts = [" + strings.Join(parts, ", ") + "]"
	}
	return text + assignmentText(value.Assignment), nil
}

// assignmentText spells the resources of one transported value.
// Rules: package25 §§ 23–24; rules/platform/abi.md — §§ 25–26.
func assignmentText(assignment abi.Assignment) string {
	text := ""
	if len(assignment.Registers) != 0 {
		uses := make([]string, len(assignment.Registers))
		for index, use := range assignment.Registers {
			uses[index] = fmt.Sprintf("{class = %s, count = %d : i64, first = %d : i64}", mlirString(string(use.Class)), use.Count, use.First)
		}
		text += ", registers = [" + strings.Join(uses, ", ") + "]"
	}
	if use := assignment.Stack; use != nil {
		text += fmt.Sprintf(", stack = {align = %d : i64, offset = %d : i64, size = %d : i64}", use.AlignmentBytes, use.OffsetBytes, use.SizeBytes)
	}
	return text
}
