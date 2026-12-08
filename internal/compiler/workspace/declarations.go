// Package workspace owns protocol-neutral compiler workspace declaration facts.
package workspace

import (
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// DeclarationOf renders one declaration with its parser-owned kind and children.
// Rules: rules/tooling/lsp.md — "Document symbols"; rules/declarations/static.md — §§6,9.
func DeclarationOf(stmt ast.Statement) (Declaration, bool) {
	switch stmt := stmt.(type) {
	case *ast.CAliasDeclaration:
		// MD-021 § 3: a standalone transparent C alias.
		if stmt == nil || stmt.Name == nil {
			return Declaration{}, false
		}
		symbol := namedDeclaration(stmt.Name.Value, "C alias of "+TypeName(stmt.Target), Alias, stmt.Token, stmt.Name.Token)
		if stmt.Close.Line > 0 {
			symbol.RangeTokens = append(symbol.RangeTokens, stmt.Close)
		}
		return symbol, true
	case *ast.ModuleStatement:
		if stmt == nil {
			return Declaration{}, false
		}
		return namedDeclaration(stmt.Path, "module", Module, stmt.Token, stmt.Token), true
	case *ast.TypeDeclStatement:
		if stmt == nil || stmt.Name == nil {
			return Declaration{}, false
		}
		kind := Type
		detail := "type"
		if stmt.StructType != nil {
			kind = Struct
			detail = "struct"
		} else if stmt.Union {
			kind = Union
			detail = "union"
		} else if len(stmt.Variants) > 0 {
			kind = Enum
			detail = "enum"
		}
		symbol := namedDeclaration(stmt.Name.Value, detail, kind, stmt.Token, stmt.Name.Token)
		if stmt.StructType != nil {
			for _, field := range stmt.StructType.Fields {
				if field != nil && field.Name != nil {
					symbol.Children = append(symbol.Children, namedDeclaration(field.Name.Value, TypeName(field.Type), Field, field.Token, field.Name.Token))
				}
			}
		}
		for _, variant := range stmt.Variants {
			if variant != nil {
				symbol.Children = append(symbol.Children, namedDeclaration(variant.Value, "enum member", EnumMember, variant.Token, variant.Token))
			}
		}
		for _, variant := range stmt.UnionVariants {
			if variant != nil && variant.Name != nil {
				symbol.Children = append(symbol.Children, namedDeclaration(variant.Name.Value, "union member", UnionMember, variant.Token, variant.Name.Token))
			}
		}
		return symbol, true
	case *ast.UnitDeclStatement:
		if stmt == nil || stmt.Name == nil {
			return Declaration{}, false
		}
		return namedDeclaration(stmt.Name.Value, "unit", Unit, stmt.Token, stmt.Name.Token), true
	case *ast.EnumDeclaration:
		return enumDeclaration(stmt)
	case *ast.InterfaceDeclaration:
		if stmt == nil || stmt.Name == nil {
			return Declaration{}, false
		}
		symbol := namedDeclaration(stmt.Name.Value, "interface", Interface, stmt.Token, stmt.Name.Token)
		for _, method := range stmt.Methods {
			if method != nil && method.Name != nil {
				symbol.Children = append(symbol.Children, functionDeclaration(method, Method))
			}
		}
		for _, property := range stmt.Properties {
			if property != nil && property.Name != nil {
				symbol.Children = append(symbol.Children, namedDeclaration(property.Name.Value, propertyDetail(TypeName(property.Type), property.Static), Property, property.Token, property.Name.Token))
			}
		}
		for _, event := range stmt.Events {
			if event != nil && event.Name != nil {
				symbol.Children = append(symbol.Children, namedDeclaration(event.Name.Value, TypeName(event.Payload), Event, event.Token, event.Name.Token))
			}
		}
		return symbol, true
	case *ast.FunctionDeclaration:
		if stmt == nil || stmt.Name == nil {
			return Declaration{}, false
		}
		return functionDeclaration(stmt, Function), true
	case *ast.StructStatement:
		if stmt == nil || stmt.Name == nil {
			return Declaration{}, false
		}
		symbol := namedDeclaration(stmt.Name.Value, "struct", Struct, stmt.Token, stmt.Name.Token)
		for _, field := range stmt.Fields {
			if field != nil && field.Name != nil {
				symbol.Children = append(symbol.Children, namedDeclaration(field.Name.Value, TypeName(field.Type), Field, field.Token, field.Name.Token))
			}
		}
		return symbol, true
	case *ast.LetStatement:
		if stmt == nil || stmt.Name == nil {
			return Declaration{}, false
		}
		detail := TypeName(stmt.Type)
		if stmt.Static {
			detail = "static let " + detail
			if stmt.Mutable {
				detail = "static let mut " + TypeName(stmt.Type)
			}
		}
		return namedDeclaration(stmt.Name.Value, detail, Variable, stmt.Token, stmt.Name.Token), true
	case *ast.LetGroupStatement:
		if stmt == nil || len(stmt.Lets) == 0 {
			return Declaration{}, false
		}
		group := namedDeclaration("let", "variables", BindingGroup, stmt.Token, stmt.Token)
		for _, let := range stmt.Lets {
			if let != nil && let.Name != nil {
				group.Children = append(group.Children, namedDeclaration(let.Name.Value, TypeName(let.Type), Variable, let.Token, let.Name.Token))
			}
		}
		return group, true
	case *ast.ImplStatement:
		if stmt == nil || stmt.Target == nil {
			return Declaration{}, false
		}
		name := "impl " + stmt.Target.Name
		if stmt.Extends {
			name = "impl extends " + stmt.Target.Name
		} else if len(stmt.Implements) > 0 {
			interfaces := make([]string, 0, len(stmt.Implements))
			for _, ref := range stmt.Implements {
				interfaces = append(interfaces, TypeName(ref))
			}
			name += " implements " + strings.Join(interfaces, ", ")
		}
		symbol := namedDeclaration(name, "impl", Impl, stmt.Token, stmt.Target.Token)
		symbol.ImplTarget, symbol.Extension = stmt.Target.Name, stmt.Extends
		for _, member := range stmt.Members {
			if child, ok := declarationForImplMember(member); ok {
				symbol.Children = append(symbol.Children, child)
			}
		}
		return symbol, true
	default:
		return Declaration{}, false
	}
}

// declarationForImplMember retains impl member categories in the nested outline.
// Rules: rules/tooling/lsp.md — "Document symbols"; rules/declarations/static.md — §§6,9.
func declarationForImplMember(member ast.ImplMember) (Declaration, bool) {
	switch member := member.(type) {
	case *ast.FunctionDeclaration:
		if member == nil || member.Name == nil {
			return Declaration{}, false
		}
		return functionDeclaration(member, Method), true
	case *ast.InitDeclaration:
		if member == nil {
			return Declaration{}, false
		}
		detail := "constructs"
		if member.ErrorType != nil {
			detail += "; error " + TypeName(member.ErrorType)
		}
		return namedDeclaration("init", detail, Initializer, member.Token, member.Token), true
	case *ast.FreeDeclaration:
		if member == nil {
			return Declaration{}, false
		}
		return namedDeclaration("free", "custom destruction", Destructor, member.Token, member.Token), true
	case *ast.PropertyDeclaration:
		if member == nil || member.Name == nil {
			return Declaration{}, false
		}
		return propertyDeclaration(member), true
	case *ast.EventDeclaration:
		if member == nil || member.Name == nil {
			return Declaration{}, false
		}
		return namedDeclaration(member.Name.Value, "event", Event, member.Token, member.Name.Token), true
	case *ast.TypeDeclStatement:
		return DeclarationOf(member)
	case *ast.UnitDeclStatement:
		return DeclarationOf(member)
	case *ast.EnumDeclaration:
		return DeclarationOf(member)
	case *ast.LetStatement:
		return DeclarationOf(member)
	default:
		return Declaration{}, false
	}
}

// functionDeclaration retains the callable result and receiver category.
// Rules: rules/tooling/lsp.md — "Document symbols"; rules/declarations/static.md — §§6,9.
func functionDeclaration(fn *ast.FunctionDeclaration, kind Kind) Declaration {
	detail := "fn"
	if fn.Static {
		detail = "static fn"
	}
	if fn.ReturnType != nil {
		detail += " " + TypeName(fn.ReturnType)
	}
	return namedDeclaration(fn.Name.Value, detail, kind, fn.Token, fn.Name.Token)
}

// namedDeclaration keeps the selection range inside the declaration range.
// Rules: rules/tooling/lsp.md — "Document symbols"; rules/declarations/static.md — §§6,9.
func namedDeclaration(name string, detail string, kind Kind, token lexer.Token, selectionToken lexer.Token) Declaration {
	return Declaration{Name: name, Detail: detail, Kind: kind,
		RangeTokens: []lexer.Token{token, selectionToken}, Selection: selectionToken}
}

// propertyDeclaration retains the accessor declaration's receiver category.
// Rules: rules/declarations/properties.md — §§8,10; rules/tooling/lsp.md — "Document symbols".
func propertyDeclaration(property *ast.PropertyDeclaration) Declaration {
	detail := propertyDetail(TypeName(property.Type), property.Static)
	return namedDeclaration(property.Name.Value, detail, Property, property.Token, property.Name.Token)
}

// propertyDetail preserves the static/instance category in the outline.
// Rules: rules/declarations/properties.md — §§8,10; rules/tooling/lsp.md — "Document symbols".
func propertyDetail(detail string, static bool) string {
	if static {
		return "static property " + detail
	}
	return detail
}
