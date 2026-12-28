package workspace

import (
	"fmt"
	"sec/internal/ast"
	"strings"
)

// TypeName renders the declared syntactic type without resolving names.
// Rules: rules/tooling/lsp.md — "Document symbols", "Shared compiler workspace".
func TypeName(ref *ast.TypeReference) string {
	if ref == nil {
		return ""
	}
	name := ref.Name
	if ref.FunctionReturnType != nil {
		name = functionTypeName(ref)
	}
	if name == "" && ref.Unit != "" {
		name = ref.Unit
	}
	if name == "" && ref.ElementType != nil {
		name = TypeName(ref.ElementType)
	}
	if ref.Ref {
		if ref.MutableRef {
			name = "ref mut " + name
		} else {
			name = "ref " + name
		}
	}
	if ref.Slice {
		name += "[]"
	}
	if ref.ArrayLengthExpression != nil {
		name += "[" + ref.ArrayLengthExpression.String() + "]"
	} else if ref.ArrayLength > 0 {
		name += fmt.Sprintf("[%d]", ref.ArrayLength)
	}
	if len(ref.TypeArgs) > 0 {
		args := make([]string, 0, len(ref.TypeArgs))
		for _, arg := range ref.TypeArgs {
			args = append(args, TypeName(arg))
		}
		name = ast.TypeArgumentText(name, ref.OwnerArguments, args)
	}
	return name
}

// functionTypeName renders fn(...) R and c::fn(...) R.
// Rules: rules/declarations/functions.md — Function types; rules/platform/ffi.md — § 24.
func functionTypeName(ref *ast.TypeReference) string {
	parameters := make([]string, 0, len(ref.FunctionParameterTypes)+1)
	for _, parameter := range ref.FunctionParameterTypes {
		parameters = append(parameters, TypeName(parameter))
	}
	if ref.CVariadic != nil {
		parameters = append(parameters, "...")
	}
	form := "fn("
	if ref.ForeignFunction {
		form = "c::fn("
	}
	return form + strings.Join(parameters, ", ") + ") " + TypeName(ref.FunctionReturnType)
}
