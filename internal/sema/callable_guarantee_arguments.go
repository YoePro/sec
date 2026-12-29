package sema

import (
	"math/big"

	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// validateCallableGuaranteeArguments checks declaration-local argument sets
// after allocation-free module constants are known. Valid declarations retain
// the proof capability gate: syntax and value validation do not prove a bound
// or no-reentry guarantee. The parser owns attachment/argument-shape recovery.
// Rules: rules/foundations/attributes.md — §§68(9),72(6),96(3-4),97(1);
// rules/compiler/compile_time_evaluation.md — PlanTimeRequiredContext.
func (a *Analyzer) validateCallableGuaranteeArguments(program *ast.Program) {
	a.withProgramModules(program, func(statement ast.Statement) {
		ast.Visit(statement, func(node any) bool {
			var attributes []*ast.Attribute
			claims := DeclaredCallableGuarantees{Classification: CallableGuaranteeObligation}
			switch declaration := node.(type) {
			case *ast.FunctionDeclaration:
				attributes = declaration.Attributes
				if declaration.Name == nil {
					return false
				}
				claims.Declaration = declaration.Name.Token
				if declaration.Extern {
					claims.Classification = CallableGuaranteeUntrusted
				} else if !declaration.HasBody() {
					claims.Classification = CallableGuaranteeRequirement
				}
			case *ast.TypeDeclStatement:
				attributes = declaration.Attributes
				if declaration.Name == nil {
					return false
				}
				claims.Declaration = declaration.Name.Token
				claims.Classification = CallableGuaranteeRequirement
			case *ast.ImplStatement, *ast.InterfaceDeclaration:
				return true
			default:
				return false
			}
			levels := map[string]*ast.Attribute{}
			valid := []*ast.Attribute{}
			errorsBefore := len(a.errors)
			for _, attribute := range attributes {
				if attribute == nil || attribute.Name == nil {
					continue
				}
				switch attribute.Name.Value {
				case "stackBound":
					level, bytes, ok := a.validateStackBoundArguments(attribute)
					if !ok {
						continue
					}
					if previous := levels[level]; previous != nil {
						a.addErrorAtTokenWithMetadataAndPrevious(attribute.Name.Token, previous.Name.Token, diagnostics.AttributeDuplicate,
							"Keep one @stackBound per measurement level; omission means machine.",
							"duplicate @stackBound for measurement %s", level)
						continue
					}
					levels[level] = attribute
					bound := DeclaredStackGuarantee{Present: true, Bytes: bytes.String(), Source: attribute.Name.Token}
					if level == "machine" {
						claims.Machine = bound
					} else {
						claims.Semantic = bound
					}
					valid = append(valid, attribute)
				case "noReentry":
					if len(attribute.Arguments) != 0 {
						a.addErrorAtTokenWithMetadata(attribute.Name.Token, diagnostics.AttributeInvalidArgument,
							"@noReentry takes no arguments.", "@noReentry takes no arguments")
						continue
					}
					valid = append(valid, attribute)
					claims.NoReentry = true
					claims.NoReentrySource = attribute.Name.Token
				}
			}
			// Do not compound invalid source arguments with an implementation
			// capability failure for another claim on the same declaration.
			if len(a.errors) == errorsBefore {
				if !claims.empty() {
					a.declaredCallableGuarantees[sourceTokenLocation(claims.Declaration)] = claims
				}
				// A foreign declaration only states its claim. Nothing uses the
				// claim as a fact until a contract attests to it (ffi.md § 57.1).
				if claims.Classification == CallableGuaranteeUntrusted {
					return false
				}
				for _, attribute := range valid {
					if !implementedAttributes[attribute.Name.Value] {
						a.reportCapabilityUnavailable(attribute.Name.Token, "The declaration is normalized; proof and invocation enforcement must be implemented before this guarantee can be accepted.",
							"attribute @%s is not implemented yet", attribute.Name.Value)
					}
				}
			}
			return false
		})
	})
}

// validateStackBoundArguments evaluates exact integers and strings through the
// shared semantic constant evaluator; no machine-width conversion or truncation
// is performed. A valid zero is retained as a finite bound by later contract
// normalization, never interpreted here as an absent limit.
// Rules: rules/foundations/attributes.md — §96(3-4).
func (a *Analyzer) validateStackBoundArguments(attribute *ast.Attribute) (string, *big.Int, bool) {
	level := "machine"
	bytes := false
	valid := true
	var count *big.Int
	for _, argument := range attribute.Arguments {
		if argument == nil || argument.Name == nil || argument.Value == nil {
			valid = false // Parser supplies the argument-shape diagnostic.
			continue
		}
		if offending, what := planTimeViolation(argument.Value); offending != nil {
			a.appendError(planTimeArgumentError("stackBound", offending, what))
			valid = false
			continue
		}
		value, outcome := a.callableGuaranteePlanTimeValue(argument.Value)
		if outcome == compileTimeAlreadyInvalid {
			valid = false
			continue
		}
		switch argument.Name.Value {
		case "bytes":
			bytes = true
			if outcome != compileTimeEvaluated || !isIntegerType(Type{Kind: value.Kind}) || value.Integer == nil || value.Integer.Sign() < 0 {
				a.addErrorAtTokenWithMetadata(expressionToken(argument.Value), diagnostics.AttributeInvalidArgument,
					"Use an exact nonnegative plan-time integer byte count; zero is a finite bound. No conversion or truncation is applied.",
					"@stackBound bytes must evaluate to an exact nonnegative integer")
				valid = false
			} else {
				count = new(big.Int).Set(value.Integer)
			}
		case "measurement":
			if outcome != compileTimeEvaluated || value.Kind != StringType || value.String != "machine" && value.String != "semantic" {
				a.addErrorAtTokenWithMetadata(expressionToken(argument.Value), diagnostics.AttributeInvalidArgument,
					"Use the plan-time string machine or semantic; omission means machine.",
					"@stackBound measurement must evaluate to machine or semantic")
				valid = false
			} else {
				level = value.String
			}
		}
	}
	return level, count, valid && bytes
}

// callableGuaranteePlanTimeValue shares CTE operators and immutable-binding
// resolution while admitting only plan-time expressions, including inside
// referenced bindings. Configuration values come from the selected plan through
// its canonical parameter lookup; no user callable or getter is executed.
// Rules: rules/foundations/attributes.md — §§8(1),96(3);
// rules/compiler/compile_time_evaluation.md — §§4(5),5(2-4).
func (a *Analyzer) callableGuaranteePlanTimeValue(expr ast.Expression) (DefaultConstant, compileTimeOutcome) {
	resolve := func(expr ast.Expression) (DefaultConstant, compileTimeOutcome, bool) {
		if offending, what := planTimeViolation(expr); offending != nil {
			a.appendError(planTimeArgumentError("stackBound", offending, what))
			return DefaultConstant{}, compileTimeAlreadyInvalid, true
		}
		if literal, ok := expr.(*ast.IntegerLiteral); ok && literal.Suffix() != "" {
			// An integer-shaped token may denote decimal, float, char or
			// rune. Reuse canonical literal typing without inferring calls.
			typ, _ := a.inferExpression(literal)
			if typ.Kind == InvalidType {
				return DefaultConstant{}, compileTimeAlreadyInvalid, true
			}
			if !isIntegerType(typ) {
				return DefaultConstant{Kind: typ.Kind}, compileTimeEvaluated, true
			}
		}
		member, ok := expr.(*ast.MemberExpression)
		if !ok || member.Property == nil || a.sourceSelection == nil {
			return DefaultConstant{}, compileTimeNotConstant, false
		}
		object, ok := member.Object.(*ast.Identifier)
		if !ok || object.Value != "config" {
			return DefaultConstant{}, compileTimeNotConstant, false
		}
		value, problem := a.sourceSelection.whenOperand(member)
		if problem != nil {
			a.appendError(*problem)
			return DefaultConstant{}, compileTimeAlreadyInvalid, true
		}
		switch value.kind {
		case "integer":
			integer, ok := new(big.Int).SetString(value.text, 10)
			if ok {
				return DefaultConstant{Kind: IntType, Integer: integer}, compileTimeEvaluated, true
			}
		case "string":
			return DefaultConstant{Kind: StringType, String: value.text}, compileTimeEvaluated, true
		case "bool":
			return DefaultConstant{Kind: BoolType, Bool: value.text == "true"}, compileTimeEvaluated, true
		}
		return DefaultConstant{}, compileTimeNotConstant, true
	}
	return a.semanticCompileTimeConstantResolving(expr, map[string]bool{}, Type{}, nil, resolve)
}
