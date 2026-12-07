package testsupport

import (
	"fmt"
	"math/big"
	"math/rand"
)

// GeneratedIntegerCase is a replayable, pure int32 invocation. Its private tree
// admits only literals, two parameter slots and +, -, *. Validity is proved for
// the concrete inputs, including every intermediate; it is not a proof for all
// possible calls to the emitted function. No allocation, effects, implicit
// widening, floating-point reassociation or unchecked arithmetic is generated.
// Rules: rules/compiler/compiler_testing.md §§32,40,43,54;
// rules/foundations/operators.md §§17–21.
type GeneratedIntegerCase struct {
	ID         string
	Seed       int64
	Index      int
	Inputs     [2]int32
	expression *generatedIntegerExpr
}

type generatedIntegerExpr struct {
	op          string
	value       int32
	left, right *generatedIntegerExpr
}

// GeneratedIntegerVariant contains concrete source and its independently
// calculated expected result. The source checks the actual runtime invocation
// against that result and returns 0 for equality, 1 for disagreement.
// Rules: rules/compiler/compiler_testing.md §§25,32,54.
type GeneratedIntegerVariant struct {
	ID, Source string
	Expected   int32
}

// GenerateIntegerCases creates a bounded deterministic corpus, not an active
// fuzz campaign. Seed plus index replays the same case by requesting index+1
// cases. Every generated candidate is admitted by the independent exact verifier;
// failed/oversized requests return no partial corpus. The fixed version suffix
// identifies this generator's replay contract, not a persistent metadata schema.
// Rules: rules/compiler/compiler_testing.md §§32,40,43,54.
func GenerateIntegerCases(seed int64, count int) ([]GeneratedIntegerCase, error) {
	if count < 1 || count > 64 {
		return nil, fmt.Errorf("integer generator count must be 1..64")
	}
	random := rand.New(rand.NewSource(seed))
	cases := make([]GeneratedIntegerCase, 0, count)
	boundaries := []int32{-32768, -1, 0, 1, 32767}
	for index := 0; index < count; index++ {
		c := GeneratedIntegerCase{ID: fmt.Sprintf("integer-v1/%d/%d", seed, index), Seed: seed, Index: index}
		c.Inputs = [2]int32{boundaries[index%len(boundaries)], int32(random.Intn(33) - 16)}
		for attempt := 0; attempt < 256; attempt++ {
			c.expression = &generatedIntegerExpr{op: "+", left: generateIntegerExpr(random, 3), right: &generatedIntegerExpr{op: "left"}}
			if _, err := verifyGeneratedInteger(c.expression, c.Inputs); err == nil {
				break
			}
			c.expression = nil
		}
		if c.expression == nil {
			return nil, fmt.Errorf("%s: no valid candidate within budget", c.ID)
		}
		cases = append(cases, c)
	}
	return cases, nil
}

// generateIntegerExpr uses a fixed depth budget and a closed grammar. Generation
// does not certify its own arithmetic; verifyGeneratedInteger owns admission.
// Rules: rules/compiler/compiler_testing.md §§32(2),32(5)–(6),40.
func generateIntegerExpr(random *rand.Rand, depth int) *generatedIntegerExpr {
	if depth == 0 || random.Intn(4) == 0 {
		switch random.Intn(3) {
		case 0:
			return &generatedIntegerExpr{op: "left"}
		case 1:
			return &generatedIntegerExpr{op: "right"}
		default:
			return &generatedIntegerExpr{op: "literal", value: int32(random.Intn(17) - 8)}
		}
	}
	return &generatedIntegerExpr{op: []string{"+", "-", "*"}[random.Intn(3)], left: generateIntegerExpr(random, depth-1), right: generateIntegerExpr(random, depth-1)}
}

// verifyGeneratedInteger evaluates with arbitrary precision, independently of
// compiler constant evaluation and Go int32 wrapping. Unknown slots/operators,
// cycles, excessive depth, missing/extra children and any overflowing intermediate
// reject the candidate even when its final mathematical value would fit.
// Rules: rules/compiler/compiler_testing.md §§32(2),32(5)–(6),53–54;
// rules/foundations/operators.md §§18–21.
func verifyGeneratedInteger(expression *generatedIntegerExpr, inputs [2]int32) (int32, error) {
	budget := 128
	var visit func(*generatedIntegerExpr, int) (*big.Int, error)
	visit = func(e *generatedIntegerExpr, depth int) (*big.Int, error) {
		budget--
		if e == nil || depth > 12 || budget < 0 {
			return nil, fmt.Errorf("missing or excessive integer expression")
		}
		var value *big.Int
		switch e.op {
		case "literal", "left", "right":
			if e.left != nil || e.right != nil {
				return nil, fmt.Errorf("integer leaf has children")
			}
			v := e.value
			if e.op == "left" {
				v = inputs[0]
			}
			if e.op == "right" {
				v = inputs[1]
			}
			value = big.NewInt(int64(v))
		case "+", "-", "*":
			lhs, err := visit(e.left, depth+1)
			if err != nil {
				return nil, err
			}
			rhs, err := visit(e.right, depth+1)
			if err != nil {
				return nil, err
			}
			value = new(big.Int)
			switch e.op {
			case "+":
				value.Add(lhs, rhs)
			case "-":
				value.Sub(lhs, rhs)
			case "*":
				value.Mul(lhs, rhs)
			}
		default:
			return nil, fmt.Errorf("unverified integer operation %q", e.op)
		}
		if value.Cmp(big.NewInt(-2147483648)) < 0 || value.Cmp(big.NewInt(2147483647)) > 0 {
			return nil, fmt.Errorf("int32 intermediate overflow")
		}
		return value, nil
	}
	value, err := visit(expression, 0)
	if err != nil {
		return 0, err
	}
	return int32(value.Int64()), nil
}

// Variants verifies the input before transforming it, then independently verifies
// every transformed tree. Preconditions: all operations are pure int32 arithmetic
// with representable intermediates for this invocation. Commutation applies only
// to + and * (never subtraction); adding zero preserves even the extreme int32
// values. Renaming addresses parameter slots in a closed function with no other
// bindings, so it cannot capture or shadow a name. The source oracle is calculated
// before rendering, never learned from a compiler run or baseline output.
// Rules: rules/compiler/compiler_testing.md §§25,32,40,54;
// rules/foundations/operators.md §§18–21; rules/foundations/names_scopes_visibility.md — Name resolution.
func (c GeneratedIntegerCase) Variants() ([]GeneratedIntegerVariant, error) {
	expected, err := verifyGeneratedInteger(c.expression, c.Inputs)
	if err != nil {
		return nil, err
	}
	variants := []struct {
		name       string
		expression *generatedIntegerExpr
		names      [2]string
	}{
		{"original", c.expression, [2]string{"left", "right"}},
		{"commuted", commuteGeneratedInteger(c.expression), [2]string{"left", "right"}},
		{"neutral-addition", &generatedIntegerExpr{op: "+", left: c.expression, right: &generatedIntegerExpr{op: "literal"}}, [2]string{"left", "right"}},
		{"renamed", c.expression, [2]string{"firstInput", "secondInput"}},
	}
	result := make([]GeneratedIntegerVariant, 0, len(variants))
	for _, variant := range variants {
		actual, err := verifyGeneratedInteger(variant.expression, c.Inputs)
		if err != nil || actual != expected {
			return nil, fmt.Errorf("%s: metamorphic precondition/equivalence failed", variant.name)
		}
		expr := renderGeneratedInteger(variant.expression, variant.names)
		source := fmt.Sprintf("module main\n\nfn Compute(%s: int32, %s: int32) int32 {\n    return %s\n}\nfn main() int {\n    if Compute(int32(%d), int32(%d)) == int32(%d) { return 0 }\n    return 1\n}\n", variant.names[0], variant.names[1], expr, c.Inputs[0], c.Inputs[1], expected)
		result = append(result, GeneratedIntegerVariant{ID: c.ID + "/" + variant.name, Source: source, Expected: expected})
	}
	return result, nil
}

// commuteGeneratedInteger copies the verified pure tree and swaps only +/*
// operands. These operations have the same exact result and operand checks in
// either order; no effects or partial evaluation order can be changed here.
// Rules: rules/compiler/compiler_testing.md §32(3); rules/foundations/operators.md §§18–21.
func commuteGeneratedInteger(e *generatedIntegerExpr) *generatedIntegerExpr {
	if e == nil {
		return nil
	}
	copy := *e
	copy.left, copy.right = commuteGeneratedInteger(e.left), commuteGeneratedInteger(e.right)
	if e.op == "+" || e.op == "*" {
		copy.left, copy.right = copy.right, copy.left
	}
	return &copy
}

// renderGeneratedInteger prints only a previously verified closed expression;
// explicit types and parentheses preserve its type and evaluation tree.
// Rules: rules/compiler/compiler_testing.md §32; rules/foundations/grammar.md — Expressions.
func renderGeneratedInteger(e *generatedIntegerExpr, names [2]string) string {
	switch e.op {
	case "left":
		return names[0]
	case "right":
		return names[1]
	case "literal":
		return fmt.Sprintf("int32(%d)", e.value)
	default:
		return "(" + renderGeneratedInteger(e.left, names) + " " + e.op + " " + renderGeneratedInteger(e.right, names) + ")"
	}
}
