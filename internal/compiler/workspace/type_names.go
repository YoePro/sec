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
		name += "[" + strings.Join(args, ", ") + "]"
	}
	return name
}
