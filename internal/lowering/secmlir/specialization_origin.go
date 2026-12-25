package secmlir

import (
	"fmt"
	"strings"

	"sec/internal/ir/semantic"
)

// specializationAttribute carries a specialization's source provenance beside
// sec.function_id, which names its ordered concrete arguments. It is metadata
// for diagnostics and inspection and selects no code.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v21.md — § 19;
// rules/compiler/generics_lowering.md — § 7;
// rules/compiler/monomorphization.md — §§ 7.2, 20.1, 20.8.
func specializationAttribute(origin *semantic.SpecializationOrigin) string {
	at := func(location semantic.Location) string {
		return mlirString(fmt.Sprintf("%s:%d:%d", location.File, location.Line, location.Column))
	}
	constraints := make([]string, len(origin.Constraints))
	for index, constraint := range origin.Constraints {
		constraints[index] = mlirString(constraint.Parameter + ": " + constraint.Interface)
	}
	requests := make([]string, len(origin.Requests))
	for index, request := range origin.Requests {
		requests[index] = fmt.Sprintf("{by = %s, at = %s}", mlirString(string(request.Requester)), at(request.Location))
	}
	return fmt.Sprintf("{name = %s, declared = %s, constraints = [%s], requests = [%s]}",
		mlirString(origin.Name), at(origin.Declaration), strings.Join(constraints, ", "), strings.Join(requests, ", "))
}
