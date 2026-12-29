package main

import (
	"fmt"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/mlirbody"
	"sec/internal/sema"
)

// mlirParameter is a source parameter of a function with an MLIR body, together
// with the values of the body that refer to it.
type mlirParameter struct {
	function *ast.FunctionDeclaration
	token    lexer.Token
	values   []mlirbody.Value
	uses     []mlirbody.Value
	// unclear says why the uses are not established; uses is then empty.
	unclear string
}

// mlirParametersOf describes the parameters of a function with an MLIR body. A
// value refers to a parameter only when nothing in the body binds its name again.
//
// Rules: rules/tooling/lsp.md — § 37; rules/memory/unsafe.md — § 56.3(1)
func mlirParametersOf(function *ast.FunctionDeclaration) []mlirParameter {
	values := mlirbody.Values(function.MLIRBody.Text.Lexeme)
	var parameters []mlirParameter
	for _, declared := range function.Parameters {
		if declared.Name == nil {
			continue
		}
		parameter := mlirParameter{function: function, token: declared.Name.Token, values: values}
		name := strings.TrimPrefix(sema.MLIRValueName(declared.Name.Value), "%")
		for _, value := range values {
			if value.Name != name {
				continue
			}
			switch value.Role {
			case mlirbody.Binding:
				parameter.unclear = "%" + name + " is also bound inside the body"
			case mlirbody.Unclear:
				parameter.unclear = "%" + name + " stands in a form that may bind it again"
			default:
				parameter.uses = append(parameter.uses, value)
			}
		}
		if parameter.unclear != "" {
			parameter.uses = nil
		}
		parameters = append(parameters, parameter)
	}
	return parameters
}

// mlirParameterMatching returns the first parameter of an MLIR body that the
// predicate accepts.
//
// Rules: rules/tooling/lsp.md — § 37
func mlirParameterMatching(program *ast.Program, accepts func(mlirParameter) bool) (mlirParameter, bool) {
	var result mlirParameter
	found := false
	ast.Visit(program, func(node any) bool {
		function, ok := node.(*ast.FunctionDeclaration)
		if ok && !found && function.MLIRBody != nil {
			for _, parameter := range mlirParametersOf(function) {
				if accepts(parameter) {
					result, found = parameter, true
					break
				}
			}
		}
		return !found
	})
	return result, found
}

// mlirParameterDeclaredAt finds the parameter that a definition token declares.
//
// Rules: rules/tooling/lsp.md — § 37
func mlirParameterDeclaredAt(program *ast.Program, definition lexer.Token) (mlirParameter, bool) {
	return mlirParameterMatching(program, func(parameter mlirParameter) bool {
		return sameSourceToken(parameter.token, definition)
	})
}

// ranges returns where the body names the parameter, without the `%`. The text
// is that of the file that declares the function.
//
// Rules: rules/tooling/lsp.md — § 37
func (p mlirParameter) ranges(text string) []lspRange {
	var ranges []lspRange
	for _, use := range p.uses {
		ranges = append(ranges, p.rangeOf(text, use))
	}
	return ranges
}

// rangeOf maps one value of the body to its place in the source file.
//
// Rules: rules/tooling/lsp.md — § 37
func (p mlirParameter) rangeOf(text string, value mlirbody.Value) lspRange {
	base := p.function.MLIRBody.Text.ByteStart
	return lspRange{Start: offsetPosition(text, base+value.Start), End: offsetPosition(text, base+value.End)}
}

// mlirValueSource follows a cursor on a parameter's value inside an MLIR body to
// the declaration of the parameter, where the ordinary symbol queries work. The
// returned range is that of the value. Any other position is returned unchanged.
//
// Rules: rules/tooling/lsp.md — § 37
func mlirValueSource(uri string, text string, pos position) (position, lspRange, bool) {
	token, ok := sourceTokenAtPosition(uri, text, pos)
	if !ok || token.Type != lexer.MLIR_BODY {
		return pos, lspRange{}, false
	}
	offset := lineCharToOffset(text, pos.Line, pos.Character) - token.ByteStart
	var selected mlirbody.Value
	parameter, found := mlirParameterMatching(parseProgramForLSP(uri, text), func(parameter mlirParameter) bool {
		if parameter.function.MLIRBody.Text.ByteStart != token.ByteStart {
			return false
		}
		for _, use := range parameter.uses {
			// The `%` belongs to the value for a cursor, but not for an edit.
			if offset >= use.Start-1 && offset < use.End {
				selected = use
				return true
			}
		}
		return false
	})
	if !found {
		return pos, lspRange{}, false
	}
	return tokenRange(text, parameter.token).Start, parameter.rangeOf(text, selected), true
}

// rejectMLIRParameterRename declines to rename a parameter whose uses in an MLIR
// body are not established. An empty new name asks only about the parameter.
//
// Rules: rules/tooling/lsp.md — § 37
func rejectMLIRParameterRename(program *ast.Program, definition lexer.Token, newName string) error {
	parameter, ok := mlirParameterDeclaredAt(program, definition)
	if !ok {
		return nil
	}
	if parameter.unclear != "" {
		return fmt.Errorf("the uses of %s in the MLIR body of %s are not certain: %s", definition.Lexeme, parameter.function.Name.Value, parameter.unclear)
	}
	if newName == "" {
		return nil
	}
	if newName == "self" {
		return fmt.Errorf("%%self names the receiver in an MLIR body")
	}
	renamed := sema.MLIRValueName(newName)
	for _, value := range parameter.values {
		if "%"+value.Name == renamed {
			return fmt.Errorf("the MLIR body of %s already uses %s", parameter.function.Name.Value, renamed)
		}
	}
	return nil
}
