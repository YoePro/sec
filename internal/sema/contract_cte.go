package sema

import (
	"math/big"
	"strconv"

	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// compileTimeIdentifierResolver supplies canonical declaration-owned values to
// the shared CTE evaluator (static.md §§15–16; compile_time_evaluation.md §47).
type compileTimeIdentifierResolver func(*ast.Identifier) (DefaultConstant, compileTimeOutcome)

// compileTimeOutcome classifies an expression evaluated in a
// SemanticCompileTimeRequiredContext.
type compileTimeOutcome int

const (
	// compileTimeEvaluated: the value was established at compile time.
	compileTimeEvaluated compileTimeOutcome = iota
	// compileTimeNotConstant: the expression depends on runtime state, an
	// unknown name, or an operation that cannot complete at compile time.
	compileTimeNotConstant
	// compileTimeRequiresExecution: the expression calls a function or reads a
	// property getter. Such execution is legal semantic CTE (MD-011) but the
	// compiler's semantic CTE executor is not implemented yet.
	compileTimeRequiresExecution
	// compileTimeAlreadyInvalid: the parser already reported the expression.
	compileTimeAlreadyInvalid
	// compileTimeForbiddenClock is permanently invalid semantic CTE, unlike a
	// deterministic getter whose execution merely awaits the CTE executor.
	compileTimeForbiddenClock
	// compileTimeExecutionFailed: the semantic CTE executor ran the
	// expression and established no value; the failure is recorded in the
	// analyzer's CTE results (cte_requests.go).
	compileTimeExecutionFailed
)

// semanticCompileTimeConstant evaluates a contract or default expression in a
// SemanticCompileTimeRequiredContext. Contract arguments and defaults are
// ordinary expressions; this is the compiler's shared constant evaluation, not
// a contract-only evaluator: literals and literal operators, the module's
// immutable compile-time-established bindings through the shared integer
// evaluator, and width-aware operators over immutable primitive bindings. Calls and
// property getters are legal semantic CTE but need the not yet implemented
// executor; they are classified separately so the diagnostic never claims the
// source is invalid. Ambient clock input is forbidden independently of
// executor availability and can never establish a compile-time value.
//
// Rules:
//   - rules/corrections/applied/missing-decisions-md010-md014-correction-20261003.md — §§ 3.1–3.17, 3.22–3.29, 9.2
//   - rules/compiler/compile_time_evaluation.md — "SemanticCompileTimeRequiredContext"
//   - rules/types/contracts.md — contract arguments; rules/types/default_values.md — explicit defaults
//   - rules/types/temporal.md — §3
//   - rules/corrections/applied/temporal-now-correction-20260928.md — §7
func (a *Analyzer) semanticCompileTimeConstant(expr ast.Expression) (DefaultConstant, compileTimeOutcome) {
	return a.semanticCompileTimeConstantVisiting(expr, map[string]bool{}, Type{})
}

// semanticCompileTimeConstantVisiting resolves immutable bindings without
// cycles and applies contextual scalar semantics before evaluating operators.
// An optional identity resolver supplies declaration-owned static initial values
// instead of the name-based constant shortcut or runtime flow state.
// Rules: rules/compiler/compile_time_evaluation.md — §§2(3),47;
// rules/types/contracts.md — Contract arguments; rules/types/default_values.md — Explicit defaults;
// rules/types/temporal.md — §3 (no clock input in semantic CTE).
// rules/mlir/packages/sec-mlir-dialect_package20.md — §§12–20,82.
func (a *Analyzer) semanticCompileTimeConstantVisiting(expr ast.Expression, visiting map[string]bool, context Type, resolver ...compileTimeIdentifierResolver) (DefaultConstant, compileTimeOutcome) {
	// A required position executed by the semantic CTE executor reads the
	// established outcome (cte_requests.go).
	if value, outcome, established := a.establishedCompileTimeValue(expr); established {
		if outcome == compileTimeEvaluated {
			return a.prepareCompileTimeConstant(value, context)
		}
		return value, outcome
	}
	var identifier compileTimeIdentifierResolver
	if len(resolver) > 0 {
		identifier = resolver[0]
	}
	return a.semanticCompileTimeConstantResolving(expr, visiting, context, identifier, nil)
}

// compileTimeExpressionResolver supplies declaration-bound specialized values;
// false leaves the expression to the ordinary shared CTE implementation.
// Rules: rules/compiler/compile_time_evaluation.md §§4(4),17;
// rules/declarations/functions.md §38A(5)(2),(9).
type compileTimeExpressionResolver func(ast.Expression) (DefaultConstant, compileTimeOutcome, bool)

// semanticCompileTimeConstantResolving shares operators and short-circuiting
// between ordinary CTE and concrete pack-length specialization. Resolvers never
// execute arguments or mutate the shared template's expression facts.
// Rules: rules/compiler/compile_time_evaluation.md §§2(3),4(4),17,47;
// rules/declarations/functions.md §38A(5)(2),(9).
func (a *Analyzer) semanticCompileTimeConstantResolving(expr ast.Expression, visiting map[string]bool, context Type, identifier compileTimeIdentifierResolver, expression compileTimeExpressionResolver) (result DefaultConstant, outcome compileTimeOutcome) {
	if expr == nil {
		return DefaultConstant{}, compileTimeAlreadyInvalid
	}
	if expression != nil {
		// Each concrete intermediate retains its source type and target bounds.
		if typ, known := a.ResolvedTypeOf(expr); known {
			context = typ
			defer func() {
				if outcome == compileTimeEvaluated && result.Integer != nil {
					low, high, integer := scalarIntegerDomain(typ)
					if integer && (result.Integer.Cmp(low) < 0 || result.Integer.Cmp(high) > 0) {
						result, outcome = DefaultConstant{}, compileTimeNotConstant
					}
				}
			}()
		}
		if value, state, handled := expression(expr); handled {
			return value, state
		}
	}
	// Materialization of an already analyzed static uses the resolved scalar
	// type of each intermediate; a bool result must not make float operands exact.
	if identifier != nil {
		if typ, ok := a.ResolvedTypeOf(expr); ok && (typ.Kind == FloatType || typ.Kind == DecimalType) {
			context = typ
		}
		if value, outcome, handled := a.staticQuantityConstant(expr, visiting, identifier, expression); handled {
			return value, outcome
		}
	}

	if _, invalid := expr.(*ast.InvalidExpression); invalid {
		return DefaultConstant{}, compileTimeAlreadyInvalid
	}
	if a.compileTimeClockRead(expr) {
		return DefaultConstant{}, compileTimeForbiddenClock
	}
	if value, ok := a.nominalMemberConstant(expr, context); ok {
		return value, compileTimeEvaluated
	}
	if name, qualified := a.qualifiedStaticName(expr); qualified && identifier != nil {
		// `Type.Name` depends on that static's initial value like a plain
		// static name (static.md §§ 8, 16).
		return identifier(name)
	}
	if member, ok := expr.(*ast.MemberExpression); ok {
		if value, known := a.NumericUnitConstantOf(member); known {
			return value, compileTimeEvaluated
		}
		if dimension, known := a.ResolvedUnitDimensionOf(member); known {
			return unitDimensionConstant(dimension), compileTimeEvaluated
		}
		if value, known, query := a.sizeOfConstant(member, nil); query && known {
			return value, compileTimeEvaluated
		}
	}
	// MD-143: BuildInfo.Current().Field is a constant of the plan snapshot.
	if value, outcome, handled := a.buildInfoFieldConstant(expr); handled {
		return value, outcome
	}
	if value, outcome, handled := a.floatPropertyConstant(expr); handled {
		return value, outcome
	}
	if value, outcome, handled := a.buildInfoCurrentConstant(expr); handled {
		return value, outcome
	}
	if constant, ok := defaultConstantFromExpression(expr); ok && !compileTimeOperatorExpression(expr) {
		if numeric, ok := expr.(interface{ Suffix() string }); ok && numeric.Suffix() == "g" && context.Kind != FloatType {
			context = a.types["float"]
		}
		return a.prepareCompileTimeConstant(constant, context)
	}
	if identifier == nil && expression == nil {
		if value, ok := a.integerConstantValueUsing(expr, a.registerWidthConstants[a.currentModule]); ok && context.Kind != FloatType && context.Kind != DecimalType {
			return DefaultConstant{Kind: IntType, Lexeme: value.String(), Integer: value}, compileTimeEvaluated
		}
	}
	switch expr := expr.(type) {
	case *ast.MemberExpression:
		// A projection or getter on a clock-derived value remains clock input.
		if _, outcome := a.semanticCompileTimeConstantResolving(expr.Object, visiting, Type{}, identifier, expression); outcome == compileTimeForbiddenClock {
			return DefaultConstant{}, outcome
		}
		if value, outcome, handled := a.floatCorePropertyConstant(expr, visiting, identifier, expression); handled {
			return value, outcome
		}
	case *ast.CallExpression:
		// Arguments are evaluated before invoking a getter/function; an absent
		// executor must not classify a forbidden clock operand as legal CTE.
		callee := expr.Callee
		if callee == nil && expr.Function != nil {
			callee = expr.Function
		}
		if callee != nil {
			if _, outcome := a.semanticCompileTimeConstantResolving(callee, visiting, Type{}, identifier, expression); outcome == compileTimeForbiddenClock {
				return DefaultConstant{}, outcome
			}
		}
		for _, argument := range expr.Arguments {
			if _, outcome := a.semanticCompileTimeConstantResolving(argument, visiting, Type{}, identifier, expression); outcome == compileTimeForbiddenClock {
				return DefaultConstant{}, outcome
			}
		}
		// P20 § 59: a conversion proven exact folds to its target value.
		if value, outcome, handled := a.numericConversionConstant(expr, visiting, identifier, expression); handled {
			return value, outcome
		}
		if value, outcome, handled := a.floatCoreCallConstant(expr, visiting, identifier, expression); handled {
			return value, outcome
		}
	case *ast.ConversionExpression:
		if _, outcome := a.semanticCompileTimeConstantResolving(expr.Value, visiting, Type{}, identifier, expression); outcome == compileTimeForbiddenClock {
			return DefaultConstant{}, outcome
		}
	case *ast.Identifier:
		if identifier != nil {
			return identifier(expr)
		}
		binding, ok := a.moduleImmutableBindings[a.currentModule][expr.Value]
		if !ok || binding.Value == nil || visiting[expr.Value] {
			return DefaultConstant{}, compileTimeNotConstant
		}
		// A static initialized by semantic CTE execution has an established
		// value (cte_requests.go).
		if value, outcome, established := a.establishedCompileTimeValue(binding.Value); established {
			return value, outcome
		}
		visiting[expr.Value] = true
		defer delete(visiting, expr.Value)
		bindingContext := context
		if binding.Type != nil {
			if typ, exists := a.types[a.resolveTypeName(binding.Type.Name)]; exists {
				bindingContext = typ
			}
		}
		value, outcome := a.semanticCompileTimeConstantResolving(binding.Value, visiting, bindingContext, identifier, expression)
		if bindingContext.Named && (bindingContext.Kind == StringType || bindingContext.Kind == CharType || bindingContext.Kind == RuneType) {
			value.NominalText = true
		}
		return value, outcome
	case *ast.PrefixExpression:
		if literal, signed := decimalLiteralValue(expr); signed && expr.Operator == "-" && context.Kind == DecimalType {
			// The sign belongs to the exact value, so the least coefficient is
			// reached without a positive value beyond the greatest
			// (MD-066 § 3(2); layout.md § 19).
			if exact, finite := decimalValueRat(literal); finite {
				return a.prepareCompileTimeConstant(DefaultConstant{Kind: DecimalType, Exact: exact, Decimal: &literal}, context)
			}
		}
		inner, outcome := a.semanticCompileTimeConstantResolving(expr.Right, visiting, context, identifier, expression)
		if outcome != compileTimeEvaluated {
			return DefaultConstant{}, outcome
		}
		if expr.Operator == "+" && (inner.Exact != nil || inner.Integer != nil) {
			return inner, compileTimeEvaluated
		}
		if expr.Operator == "-" && inner.Integer != nil {
			value := new(big.Int).Neg(inner.Integer)
			return DefaultConstant{Kind: IntType, Lexeme: value.String(), Integer: value}, compileTimeEvaluated
		}
		if expr.Operator == "-" && inner.Kind == FloatType && inner.FloatBits != 0 && inner.Exact == nil {
			// An infinity or NaN negates in its binary format (P20 § 20).
			number, err := strconv.ParseFloat(inner.Lexeme, inner.FloatBits)
			if err != nil {
				return DefaultConstant{}, compileTimeNotConstant
			}
			return compileTimeFloatValue(-number, inner.FloatBits)
		}
		if expr.Operator == "-" && inner.Exact != nil {
			// Negation toggles the resolved floating sign, including zero.
			// Rules: rules/mlir/packages/sec-mlir-dialect_package20.md — §20.
			if wideFloatBits(inner.FloatBits) {
				_, negative, _ := wideFloatOperand(inner, inner.FloatBits)
				value, ok := wideFloatConstant(new(big.Rat).Neg(inner.Exact), !negative, inner.FloatBits)
				if !ok {
					return DefaultConstant{}, compileTimeNotConstant
				}
				return value, compileTimeEvaluated
			}
			if inner.FloatBits != 0 {
				number, err := strconv.ParseFloat(inner.Lexeme, inner.FloatBits)
				if err != nil {
					return DefaultConstant{}, compileTimeNotConstant
				}
				value, ok := binaryFloatConstant(-number, inner.FloatBits)
				if !ok {
					return DefaultConstant{}, compileTimeNotConstant
				}
				return value, compileTimeEvaluated
			}
			inner.Exact = new(big.Rat).Neg(inner.Exact)
			if inner.Decimal != nil && inner.Decimal.Coefficient != nil {
				// Negation keeps the represented scale (MD-049 § 13(2)).
				inner.Decimal = &DecimalValue{Coefficient: new(big.Int).Neg(inner.Decimal.Coefficient), Scale: inner.Decimal.Scale}
			}
			inner.Lexeme = ""
			return a.prepareCompileTimeConstant(inner, context)
		}
		if expr.Operator == "!" && inner.Kind == BoolType {
			inner.Bool = !inner.Bool
			return inner, compileTimeEvaluated
		}
	case *ast.InfixExpression:
		left, outcome := a.semanticCompileTimeConstantResolving(expr.Left, visiting, context, identifier, expression)
		if outcome != compileTimeEvaluated {
			return DefaultConstant{}, outcome
		}
		if left.Kind == BoolType && (expr.Operator == "&&" && !left.Bool || expr.Operator == "||" && left.Bool) {
			return left, compileTimeEvaluated
		}
		rightContext := context
		if left.FloatBits != 0 {
			rightContext = Type{Kind: FloatType, FloatBits: left.FloatBits}
		}
		if left.DecimalBits == 128 {
			rightContext = Type{Kind: DecimalType, Name: "decimal128"}
		}
		right, outcome := a.semanticCompileTimeConstantResolving(expr.Right, visiting, rightContext, identifier, expression)
		if outcome != compileTimeEvaluated {
			return DefaultConstant{}, outcome
		}
		return a.compileTimeBinary(expr.Operator, left, right)

	}
	if a.compileTimeExpressionExecutes(expr) {
		return DefaultConstant{}, compileTimeRequiresExecution
	}
	return DefaultConstant{}, compileTimeNotConstant
}

// compileTimeExpressionExecutes reports whether expr contains a form whose
// compile-time result only the executor establishes: a call, a member read
// that is not an enum-member reference, an aggregate literal, an index or
// slice, try or match. A member of an enum type names a value (or an unknown
// member), never a getter.
// Rules: rules/compiler/compile_time_evaluation.md — §§ 8(5), 20, 32.
func (a *Analyzer) compileTimeExpressionExecutes(expr ast.Expression) bool {
	switch expr := expr.(type) {
	case *ast.CallExpression, *ast.IndexExpression, *ast.SliceExpression, *ast.TryExpression, *ast.MatchExpression,
		*ast.ArrayLiteral, *ast.StructLiteral, *ast.NewExpression:
		return true
	case *ast.MemberExpression:
		if _, ok := a.nominalMemberOwner(expr, Type{}); ok {
			return false
		}
		if owner, ok := expr.Object.(*ast.Identifier); ok {
			if typ, exists := a.types[owner.Value]; exists && typ.Kind == EnumType {
				return false
			}
		}
		return true
	case *ast.PrefixExpression:
		return a.compileTimeExpressionExecutes(expr.Right)
	case *ast.InfixExpression:
		return a.compileTimeExpressionExecutes(expr.Left) || a.compileTimeExpressionExecutes(expr.Right)
	case *ast.BitExtractionExpression:
		return a.compileTimeExpressionExecutes(expr.Value)
	case *ast.ConversionExpression:
		return a.compileTimeExpressionExecutes(expr.Value)
	}
	return false
}

// semanticCompileTimeInteger evaluates an integer-valued required position.
func (a *Analyzer) semanticCompileTimeInteger(expr ast.Expression) (*big.Int, compileTimeOutcome) {
	constant, outcome := a.semanticCompileTimeConstant(expr)
	if outcome != compileTimeEvaluated {
		return nil, outcome
	}
	if constant.Integer == nil {
		return nil, compileTimeNotConstant
	}
	return new(big.Int).Set(constant.Integer), compileTimeEvaluated
}

// semanticCompileTimeExact evaluates an exact numeric required position, used
// by decimal and floating-point range bounds.
func (a *Analyzer) semanticCompileTimeExact(expr ast.Expression) (*big.Rat, string, compileTimeOutcome) {
	if exact, lexeme, ok := exactNumericConstant(expr); ok {
		return exact, lexeme, compileTimeEvaluated
	}
	constant, outcome := a.semanticCompileTimeConstant(expr)
	if outcome != compileTimeEvaluated {
		return nil, "", outcome
	}
	switch {
	case constant.Exact != nil:
		return new(big.Rat).Set(constant.Exact), constant.Lexeme, compileTimeEvaluated
	case constant.Integer != nil:
		return new(big.Rat).SetInt(constant.Integer), constant.Lexeme, compileTimeEvaluated
	}
	return nil, "", compileTimeNotConstant
}

// semanticCompileTimeDecimal returns the scale-bearing value of a compile-time
// decimal or integer expression: a literal's spelled scale, the represented
// scale of a computed or bound decimal constant, or scale 0 for an integer.
// It never parses formatted decimal text back.
// Rules: rules/compiler/semantic_ir.md — § 128(1);
// rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md — §§ 3(1), 3(4), 13(1)-(4).
func (a *Analyzer) semanticCompileTimeDecimal(expr ast.Expression) (DecimalValue, bool) {
	if value, ok := decimalLiteralValue(expr); ok {
		return value, true
	}
	constant, outcome := a.semanticCompileTimeConstant(expr)
	if outcome != compileTimeEvaluated {
		return DecimalValue{}, false
	}
	return compileTimeDecimalOperand(constant)
}

// reportCompileTimeRequirement diagnoses a required position that could not
// be established: S1101 for a call or getter awaiting the semantic CTE
// executor, otherwise the owning invalid-argument diagnostic. Forbidden clock
// input retains a permanent semantic error and deterministic-value guidance.
// Rules: rules/compiler/compile_time_evaluation.md — §8(5);
// rules/types/temporal.md — §3;
// rules/corrections/applied/temporal-now-correction-20260928.md — §7.
func (a *Analyzer) reportCompileTimeRequirement(expr ast.Expression, outcome compileTimeOutcome, position string, invalidID string, help string) {
	switch outcome {
	case compileTimeAlreadyInvalid, compileTimeEvaluated:
		return
	case compileTimeExecutionFailed:
		a.reportCompileTimeExecutionFailure(expr, position)
	case compileTimeRequiresExecution:
		// The probe analysis defers the position to the semantic CTE
		// executor instead of reporting it (cte_requests.go).
		if a.cteProbe {
			a.deferCompileTimeExecution(expr)
			return
		}
		a.addErrorAtTokenWithMetadata(expressionToken(expr), diagnostics.SemanticCompileTimeExecutionUnavailable,
			"Use a literal or an immutable compile-time binding until compile-time execution of calls and property getters is implemented.",
			"%s %s requires compile-time execution of a call or property getter, which the compiler does not implement yet", position, expr.String())
	case compileTimeForbiddenClock:
		a.addErrorAtTokenWithMetadata(expressionToken(expr), invalidID,
			"Use deterministic compile-time values; read the clock in runtime code.",
			"current UTC wall-clock access is forbidden in compile-time-required %s %s", position, expr.String())
	default:
		a.addErrorAtTokenWithMetadata(expressionToken(expr), invalidID, help, "%s %s cannot be evaluated at compile time", position, expr.String())
	}
}
