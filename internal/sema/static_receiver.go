package sema

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"strings"
)

// inferImplicitImplProperty resolves an unqualified property only when the
// current callable has the required receiver. Static bodies retain their type
// scope for associated declarations, but that scope grants no instance.
// Rules: rules/declarations/static.md — §§9,9.1;
// rules/declarations/properties.md — §§4,8,10.
func (a *Analyzer) inferImplicitImplProperty(expr *ast.Identifier) (Type, bool) {
	if a.currentImplTarget == "" {
		return Type{}, false
	}
	target, ok := a.types[a.currentImplTarget]
	if !ok {
		return Type{}, false
	}
	property, found := a.lookupResolvedProperty(target, expr.Value)
	if !found {
		return Type{}, false
	}
	if a.currentFunctionMetadata.Static && !property.Static {
		a.addErrorAtTokenWithMetadata(expr.Token, diagnostics.StaticInstanceReceiverRequired,
			"Access the property through an instance passed to this function, or use an instance method when self is required.",
			"instance property %s requires a value receiver in static method %s", expr.Value, a.currentFunctionMetadata.Name)
		return Type{Kind: InvalidType}, true
	}
	property, ok = a.resolveReadableProperty(target, expr.Value, expr.Token)
	if !ok {
		return Type{Kind: InvalidType}, true
	}
	if !a.recordResolvedPropertyRead(expr, target, property) {
		return Type{Kind: InvalidType}, true
	}
	return property.Type, true
}

// staticReceiverlessCandidates prevents an enclosing impl scope from supplying
// an implicit receiver to a static function. Explicit value receivers bypass
// this filter; module functions and static overloads remain candidates.
// Rules: rules/declarations/static.md — §§9,9.1;
// rules/declarations/functions.md — §§22–23 (instance/static methods),19–20 (overloads).
func (a *Analyzer) staticReceiverlessCandidates(call *ast.CallExpression, functions []Function) []Function {
	// `Type.Method()` names no value, so no scope supplies its receiver.
	member, qualified := call.Callee.(*ast.MemberExpression)
	if qualified {
		// A unit function takes its quantity as an ordinary argument.
		if _, unit := member.Object.(*ast.UnitReferenceExpression); unit {
			return functions
		}
	}
	if !a.currentFunctionMetadata.Static && !qualified {
		return functions
	}
	allowed := make([]Function, 0, len(functions))
	for _, function := range functions {
		// A constructor is reached through `new T(...)`, which creates its own
		// receiver, so a static factory may construct its type
		// (rules/declarations/static.md § 9; std-net-http.md § 14.2 factories).
		if !functionUsesReceiver(function) || strings.HasPrefix(function.Name, "@init:") {
			allowed = append(allowed, function)
		}
	}
	if len(functions) > 0 && len(allowed) == 0 && !a.currentFunctionMetadata.Static {
		a.addErrorAtTokenWithMetadata(member.Property.Token, diagnostics.StaticInstanceReceiverRequired,
			"Call the method through a value of the type.",
			"method %s requires an instance receiver", callExpressionName(call))
	} else if len(functions) > 0 && len(allowed) == 0 {
		a.addErrorAtTokenWithMetadata(callCalleeDefinitionToken(call), diagnostics.StaticInstanceReceiverRequired,
			"Call the method through an instance passed to this function, or use an instance method when self is required.",
			"method %s requires an instance receiver in static method %s", callExpressionName(call), a.currentFunctionMetadata.Name)
	}
	return allowed
}

// reportInstanceQualifiedStatic rejects a static member reached through a
// value: static members are accessed through their type so shared type-level
// state stays explicit.
// Rules: rules/declarations/static.md — § 8 "Static member access", § 28.
func (a *Analyzer) reportInstanceQualifiedStatic(token lexer.Token, owner Type, member string) {
	ownerName := typeDisplayName(owner)
	a.addErrorAtTokenWithMetadata(token, diagnostics.StaticTypeQualifiedAccess,
		"Write "+ownerName+"."+member+" instead of reaching the static member through a value.",
		"static member %s must be accessed through type %s", member, ownerName)
}

// instanceQualifiedStaticStorage reports whether member names type-owned
// static storage of owner, which a value receiver must not reach.
func (a *Analyzer) instanceQualifiedStaticStorage(owner Type, member string) bool {
	if owner.Name == "" {
		return false
	}
	symbol, ok := a.symbols.lookup(owner.Name + "." + member)
	return ok && symbol.Storage == StorageOriginStatic
}

// allStaticFunctions reports a non-empty candidate set whose every member is
// a static fn, which an explicit value receiver must not call.
func allStaticFunctions(functions []Function) bool {
	for _, function := range functions {
		if !function.Static {
			return false
		}
	}
	return len(functions) > 0
}

// reportStaticSelf rejects self in a static method or a static property,
// neither of which has an instance.
// Rules: rules/declarations/static.md — §§ 9, 11, 28.
func (a *Analyzer) reportStaticSelf(token lexer.Token, name string) bool {
	if name != "self" || !a.currentFunctionMetadata.Static {
		return false
	}
	kind, member := "method", a.currentFunctionMetadata.Name
	if property, accessor, ok := strings.Cut(a.currentFunctionName, "."); ok && (accessor == "get" || accessor == "set") {
		kind, member = "property", property
	}
	member = member[strings.LastIndex(member, ".")+1:]
	a.addErrorAtTokenWithMetadata(token, diagnostics.StaticInstanceReceiverRequired,
		"Pass the instance as a parameter, or declare the member without static.",
		"self cannot be used in static %s %s", kind, member)
	return true
}

// reportTypeQualifiedField rejects an instance field reached through its type.
// Rules: rules/declarations/static.md — § 8 "Static member access".
func (a *Analyzer) reportTypeQualifiedField(token lexer.Token, owner Type, name string) bool {
	if _, ok := lookupStructField(owner, name); !ok {
		return false
	}
	a.addErrorAtTokenWithMetadata(token, diagnostics.StaticInstanceReceiverRequired,
		"Read the field through a value of the type.",
		"instance field %s.%s requires a value receiver", typeDisplayName(owner), name)
	return true
}
