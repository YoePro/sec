package workspace

import "sec/internal/ast"

// enumDeclaration projects the parser's real enum/member boundaries. The
// outline contains its children and complete initializers, including default
// markers and decoded strings, without guessing a closing brace in bad source.
// Rules: rules/declarations/enums.md — §§5,8.2,18;
// rules/tooling/lsp.md — "Document symbols".
func enumDeclaration(declaration *ast.EnumDeclaration) (Declaration, bool) {
	if declaration == nil || declaration.Name == nil {
		return Declaration{}, false
	}
	symbol := namedDeclaration(declaration.Name.Value, "enum", Enum, declaration.Token, declaration.Name.Token)
	for _, member := range declaration.Values {
		if member == nil || member.Name == nil {
			continue
		}
		child := namedDeclaration(member.Name.Value, "enum member", EnumMember, member.Token, member.Name.Token)
		if member.EndToken.Line > 0 {
			child.RangeTokens = append(child.RangeTokens, member.EndToken)
		}
		symbol.Children = append(symbol.Children, child)
		symbol.RangeTokens = append(symbol.RangeTokens, child.RangeTokens...)
	}
	if declaration.BodyClose.Line > 0 {
		symbol.RangeTokens = append(symbol.RangeTokens, declaration.BodyClose)
	}
	return symbol, true
}
