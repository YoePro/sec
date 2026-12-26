package sema

import (
	"strings"

	"sec/internal/ast"
	"sec/internal/operators"
)

// OperatorFailureClass is the failure class every accepted operator records.
// Rules: rules/foundations/operators.md — § 94.
type OperatorFailureClass string

const (
	OperatorInfallible    OperatorFailureClass = "infallible"
	OperatorRuntimeCheck  OperatorFailureClass = "runtime-checked"
	OperatorMaterializes  OperatorFailureClass = "materializing"
	OperatorShortCircuits OperatorFailureClass = "short-circuiting"
)

// OperatorDescription is the detached, resolved description of one accepted
// operator use: what it does, on which types, in which order it evaluates and
// how it can fail. Tools present it; they never derive it again.
// Rules: rules/foundations/operators.md — §§ 94, 110, 112, 113; rules/tooling/lsp.md — Hover.
type OperatorDescription struct {
	Operator string
	Name     string
	Left     *Type
	Right    *Type
	// Common is the type in which a mixed-width operation computes (§ 17(7)).
	Common        *Type
	Result        *Type
	Precedence    string
	Associativity operators.Associativity
	Evaluation    string
	Class         OperatorFailureClass
	Failure       string
	// ProvenSafe marks a checked operation that cannot fail for its operands.
	ProvenSafe bool
	// Contracts is set when the result is checked at run time against the
	// contracts of its type before it is stored (§§ 86, 99).
	Contracts bool
}

const (
	evaluateLeftRight   = "left operand, then right operand"
	evaluateOperand     = "the operand once"
	evaluateDestination = "the destination place once, then the value once; the result is stored only after every check"
)

// operatorNames gives the meaning of every kind that has one spelling in every
// type family. Comparison names are composed in operatorName.
// Rules: rules/foundations/operators.md — §§ 15–40, 112.
var operatorNames = map[ResolvedOperatorKind]string{
	ResolvedIntegerUnaryPlus: "integer identity", ResolvedIntegerNegateChecked: "integer negation", ResolvedIntegerBitNot: "bitwise complement",
	ResolvedIntegerAddChecked: "integer addition", ResolvedIntegerSubtractChecked: "integer subtraction", ResolvedIntegerMultiplyChecked: "integer multiplication",
	ResolvedIntegerDivideChecked: "integer division, truncating toward zero", ResolvedIntegerRemainderChecked: "integer remainder, with the sign of the left operand",
	ResolvedIntegerBitAnd: "bitwise and", ResolvedIntegerBitOr: "bitwise or", ResolvedIntegerBitXor: "bitwise exclusive or",
	ResolvedIntegerShiftLeftUnsignedChecked: "left shift", ResolvedIntegerShiftLeftSignedChecked: "left shift",
	ResolvedIntegerShiftRightUnsignedChecked: "logical right shift", ResolvedIntegerShiftRightSignedChecked: "arithmetic right shift, keeping the sign",
	ResolvedMembershipCompare: "element membership, first match from the left", ResolvedNegatedMembershipCompare: "negated element membership, first match from the left",
	ResolvedBoolNot: "logical negation", ResolvedMatrixMultiply: "matrix multiplication",
	ResolvedFloatUnaryPlus: "floating identity", ResolvedFloatNegate: "floating negation", ResolvedFloatAdd: "floating addition", ResolvedFloatSubtract: "floating subtraction",
	ResolvedFloatMultiply: "floating multiplication", ResolvedFloatDivide: "floating division", ResolvedFloatRemainder: "floating remainder, with the sign of the left operand",
	ResolvedDecimalNegateChecked: "decimal negation", ResolvedDecimalUnaryPlus: "decimal identity", ResolvedDecimalAddChecked: "decimal addition",
	ResolvedDecimalSubtractChecked: "decimal subtraction", ResolvedDecimalMultiplyChecked: "decimal multiplication", ResolvedDecimalDivideChecked: "decimal division",
	ResolvedDecimalRemainderChecked: "decimal remainder, with the sign of the left operand",
}

// operatorFailures names the failures a checked kind can report.
// Rules: rules/foundations/operators.md — §§ 15.2, 18, 22, 23, 27.4, 38, 39.
var operatorFailures = map[ResolvedOperatorKind]string{
	ResolvedIntegerNegateChecked: "overflow", ResolvedIntegerAddChecked: "overflow", ResolvedIntegerSubtractChecked: "overflow", ResolvedIntegerMultiplyChecked: "overflow",
	ResolvedIntegerDivideChecked: "zero divisor, overflow", ResolvedIntegerRemainderChecked: "zero divisor, overflow",
	ResolvedIntegerShiftLeftUnsignedChecked: "shift count outside the width", ResolvedIntegerShiftLeftSignedChecked: "shift count outside the width, overflow",
	ResolvedIntegerShiftRightUnsignedChecked: "shift count outside the width", ResolvedIntegerShiftRightSignedChecked: "shift count outside the width",
	ResolvedDecimalNegateChecked: "overflow", ResolvedDecimalAddChecked: "overflow, scale overflow", ResolvedDecimalSubtractChecked: "overflow, scale overflow",
	ResolvedDecimalMultiplyChecked: "overflow, scale overflow", ResolvedDecimalDivideChecked: "zero divisor, overflow, scale overflow", ResolvedDecimalRemainderChecked: "zero divisor, overflow, scale overflow",
}

// operatorComparisons names the comparison behind each spelling.
// Rules: rules/foundations/operators.md — §§ 41, 56.
var operatorComparisons = map[string]string{
	"==": "equality", "!=": "inequality", "<": "less than", "<=": "less than or equal", ">": "greater than", ">=": "greater than or equal",
}

// DescribeOperator returns the description of an accepted prefix, infix or `is`
// expression, or of a compound assignment statement. It reads recorded facts
// only and reports false for everything else.
// Rules: rules/foundations/operators.md — §§ 94(2), 110, 113.
func (a *Analyzer) DescribeOperator(node any) (OperatorDescription, bool) {
	if a == nil {
		return OperatorDescription{}, false
	}
	switch node := node.(type) {
	case *ast.PrefixExpression:
		if node == nil {
			return OperatorDescription{}, false
		}
		if resolved, ok := a.ResolvedOperatorOf(node); ok {
			description := a.describeResolvedOperator(node.Operator, resolved)
			description.Evaluation = evaluateOperand
			return describePrecedence(description, "unary "+node.Operator), true
		}
	case *ast.InfixExpression:
		if node != nil {
			return a.describeInfixOperator(node)
		}
	case *ast.StateTestExpression:
		if fact, ok := a.ResolvedStateTestOf(node); ok {
			subject, result := fact.SubjectType, Type{Name: "bool", Kind: BoolType}
			description := OperatorDescription{Operator: "is", Name: "state test", Left: &subject, Result: &result, Evaluation: evaluateOperand, Class: OperatorInfallible}
			if fact.Negated {
				description.Operator, description.Name = "is not", "negated state test"
			}
			return describePrecedence(description, description.Operator), true
		}
	case *ast.IfStatement:
		if node != nil && node.OptionBinding != nil {
			if subject, ok := a.ResolvedTypeOf(node.OptionBinding.Subject); ok {
				result := Type{Name: "bool", Kind: BoolType}
				return describePrecedence(OperatorDescription{Operator: "is", Name: "state test that binds the value of Some on the true path", Left: &subject, Result: &result, Evaluation: evaluateOperand, Class: OperatorInfallible}, "is"), true
			}
		}
	case *ast.MatchExpression:
		if node != nil && node.OptionAbsenceTest {
			if subject, ok := a.ResolvedTypeOf(node.Subject); ok {
				result := Type{Name: "bool", Kind: BoolType}
				description := OperatorDescription{Operator: "is", Name: "state test", Left: &subject, Result: &result, Evaluation: evaluateOperand, Class: OperatorInfallible}
				if node.OptionAbsenceNegated {
					description.Operator, description.Name = "is not", "negated state test"
				}
				return describePrecedence(description, description.Operator), true
			}
		}
	case *ast.AssignmentStatement:
		if node != nil {
			return a.describeCompoundAssignment(node)
		}
	}
	return OperatorDescription{}, false
}

// describeInfixOperator selects the fact that owns an infix expression.
// Rules: rules/foundations/operators.md — §§ 13, 29, 32, 63–68, 113.
func (a *Analyzer) describeInfixOperator(node *ast.InfixExpression) (OperatorDescription, bool) {
	result := Type{Name: "bool", Kind: BoolType}
	description := OperatorDescription{Operator: node.Operator, Evaluation: evaluateLeftRight, Class: OperatorInfallible, Result: &result}
	if flow, ok := a.ResolvedLogicalFlowOf(node); ok {
		left, right := flow.LeftType, flow.RightType
		description.Left, description.Right, description.Class = &left, &right, OperatorShortCircuits
		description.Name, description.Evaluation = "lazy logical and", "left operand; the right operand only when the left is true"
		if node.Operator == "||" {
			description.Name, description.Evaluation = "lazy logical or", "left operand; the right operand only when the left is false"
		}
		return describePrecedence(description, node.Operator), true
	}
	if membership, ok := a.ResolvedRangeMembershipOf(node); ok {
		value := membership.ValueType
		description.Name, description.Left = "range membership", &value
		description.Evaluation = "the value, then the lower and upper bounds, each once"
		if membership.Negated {
			description.Name = "negated range membership"
		}
		return describePrecedence(description, node.Operator), true
	}
	if plan, ok := a.StringConcatPlanOf(node); ok {
		text := Type{Name: "string", Kind: StringType}
		description.Name, description.Result = "string concatenation, one materialization of the whole chain", &text
		description.Evaluation = "every segment from left to right, each once"
		if left, ok := a.ResolvedTypeOf(node.Left); ok {
			description.Left = &left
		}
		if right, ok := a.ResolvedTypeOf(node.Right); ok {
			description.Right = &right
		}
		if plan.Runtime {
			description.Class, description.Failure = OperatorMaterializes, "allocation"
		}
		return describePrecedence(description, node.Operator), true
	}
	if update, ok := a.ResolvedConstrainedOperatorOf(node); ok {
		description = a.describeResolvedOperator(node.Operator, update.Operation)
		description.Contracts = update.contractsMayFail()
		return describePrecedence(description, node.Operator), true
	}
	if resolved, ok := a.ResolvedOperatorOf(node); ok {
		return describePrecedence(a.describeResolvedOperator(node.Operator, resolved), node.Operator), true
	}
	return OperatorDescription{}, false
}

// describeCompoundAssignment describes `target op= value` through its
// underlying operator.
// Rules: rules/foundations/operators.md — §§ 84–88.
func (a *Analyzer) describeCompoundAssignment(node *ast.AssignmentStatement) (OperatorDescription, bool) {
	if appended, ok := a.ResolvedStringAppendOf(node.Value); ok && node.Operator == "+=" {
		text := Type{Name: "string", Kind: StringType}
		description := OperatorDescription{Operator: node.Operator, Name: "string append", Left: &text, Result: &text, Evaluation: evaluateDestination, Class: OperatorInfallible}
		if appended.Plan.Runtime {
			description.Class, description.Failure = OperatorMaterializes, "allocation"
		}
		return description, true
	}
	resolved, ok := a.ResolvedCompoundAssignmentOf(node)
	update, constrained := a.ResolvedConstrainedUpdateOf(node)
	if constrained {
		resolved = update.Operation
	} else if !ok {
		return OperatorDescription{}, false
	}
	description := a.describeResolvedOperator(strings.TrimSuffix(node.Operator, "="), resolved)
	description.Operator, description.Evaluation, description.Contracts = node.Operator, evaluateDestination, constrained && update.contractsMayFail()
	return description, true
}

// describeResolvedOperator turns one resolved kind into its description.
// Rules: rules/foundations/operators.md — §§ 17, 41–62, 94, 113.
func (a *Analyzer) describeResolvedOperator(operator string, resolved ResolvedOperator) OperatorDescription {
	left, result := resolved.LeftType, resolved.ResultType
	description := OperatorDescription{Operator: operator, Left: &left, Right: resolved.RightType, Common: resolved.OperandType, Result: &result, Evaluation: evaluateLeftRight, Class: OperatorInfallible}
	description.Name = operatorNames[resolved.Kind]
	if comparison, ok := operatorComparisons[operator]; ok && description.Name == "" {
		family := string(resolved.Kind)
		if end := strings.Index(family, "-compare-"); end > 0 {
			family = strings.ReplaceAll(family[:end], "-", " ")
		}
		description.Name = strings.TrimSpace(family + " " + comparison)
		switch {
		case strings.HasPrefix(string(resolved.Kind), "float"):
			description.Name += "; NaN is unequal to every value and orders with none"
		case strings.HasPrefix(string(resolved.Kind), "string"):
			description.Name += " by content"
		}
	}
	if isIntegerType(left) && strings.HasPrefix(description.Name, "integer ") {
		sign := "unsigned "
		if dereferenceType(left).Kind == IntType {
			sign = "signed "
		}
		description.Name = sign + description.Name
	}
	if resolved.FailureBehavior == OperatorArithmeticFailure {
		description.Class, description.Failure = OperatorRuntimeCheck, operatorFailures[resolved.Kind]
		description.ProvenSafe = resolved.ArithmeticProvenSafe || resolved.ShiftCountProven
	}
	return description
}

// describePrecedence adds the canonical row of the shared operator table.
// Rules: rules/foundations/operators.md — §§ 7, 10.
func describePrecedence(description OperatorDescription, spelling string) OperatorDescription {
	for _, definition := range operators.Definitions() {
		for _, candidate := range definition.Spellings {
			if candidate == spelling || candidate == strings.TrimPrefix(spelling, "unary ") && definition.Precedence == operators.Prefix {
				description.Precedence, description.Associativity = definition.Category, definition.Associativity
				return description
			}
		}
	}
	return description
}

// IntegerTypeContains reports that every value of source is a value of target.
// Rules: rules/types/types.md — "Lossless widening"; rules/foundations/operators.md — § 17(7).
func IntegerTypeContains(target, source Type) bool {
	return target.MinInteger != nil && target.MaxInteger != nil && source.MinInteger != nil && source.MaxInteger != nil &&
		target.MinInteger.Cmp(source.MinInteger) <= 0 && target.MaxInteger.Cmp(source.MaxInteger) >= 0
}
