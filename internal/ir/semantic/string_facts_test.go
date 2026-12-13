package semantic

import (
	"strings"
	"testing"
)

const stringFactsSource = `module main

type Label string

fn pick(text: string, flag: bool) string {
    if flag {
        return "hé"
    }
    return text
}

fn main() int {
    let label: Label := "hé"
    let other := pick("x", true)
    if label.Len != 2 || other.SizeOf != 2 || label == Label(other) {
        return 1
    }
    return 0
}
`

func buildStringFactsModule(t *testing.T) *Module {
	t.Helper()
	module, err := buildStringValueSource(t, stringFactsSource, 14)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	return module
}

func stringFactsFunction(module *Module, name string) *Function {
	for _, fn := range module.Functions {
		if fn.Name == name {
			return fn
		}
	}
	return nil
}

// Literal payloads are module plans (one per distinct payload, with exact
// byte and rune counts); a literal and its named conversion share the static
// backing and lifetime; parameters and call results inherit theirs; every
// string operation carries its unit tags without allocation or failure.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 8, 32, 36.
func TestStringFactsAreDerived(t *testing.T) {
	module := buildStringFactsModule(t)
	if len(module.StringLiterals) != 2 {
		t.Fatalf("literal plans = %+v", module.StringLiterals)
	}
	for _, plan := range module.StringLiterals {
		if plan.Payload == "hé" && (plan.ByteCount != 3 || plan.RuneCount != 2) {
			t.Fatalf("hé plan = %+v", plan)
		}
	}
	origins := map[StringOrigin]int{}
	for _, fn := range module.Functions {
		for _, fact := range fn.StringValues {
			origins[fact.Origin]++
		}
	}
	for _, origin := range []StringOrigin{StringOriginLiteral, StringOriginNamedConvert, StringOriginParameter, StringOriginCallResult} {
		if origins[origin] == 0 {
			t.Fatalf("missing %s facts: %v", origin, origins)
		}
	}
	main := stringFactsFunction(module, "main")
	units := map[OpKind][]StringUnit{}
	for _, plan := range main.StringOperations {
		units[plan.Kind] = plan.ResultUnits
		if plan.Allocation != "none" || plan.Failure != "none" {
			t.Fatalf("plan = %+v", plan)
		}
	}
	if units[OpStringRuneLength][0] != StringUnitRuneCount || units[OpStringByteLength][0] != StringUnitByteCount || units[OpStringEquals][0] != StringUnitPredicate {
		t.Fatalf("unit tags = %v", units)
	}
}

// The verifier rejects facts that disagree with their operations.
func TestStringFactsVerifierRejectsTampering(t *testing.T) {
	cases := map[string]func(*Module){
		"no string facts": func(m *Module) {
			fn := stringFactsFunction(m, "pick")
			fn.StringValues = fn.StringValues[1:]
		},
		"unit tags differ": func(m *Module) {
			fn := stringFactsFunction(m, "main")
			fn.StringOperations[0].ResultUnits = []StringUnit{StringUnitByteCount}
			if fn.StringOperations[0].Kind == OpStringByteLength {
				fn.StringOperations[0].ResultUnits = []StringUnit{StringUnitRuneCount}
			}
		},
		"must neither allocate nor fail": func(m *Module) {
			stringFactsFunction(m, "main").StringOperations[0].Allocation = "may-allocate"
		},
		"does not follow its": func(m *Module) {
			fn := stringFactsFunction(m, "pick")
			for index := range fn.StringValues {
				if fn.StringValues[index].Origin == StringOriginParameter {
					fn.StringValues[index].Lifetime = StringLifetimeStatic
				}
			}
		},
		"must keep the backing": func(m *Module) {
			fn := stringFactsFunction(m, "main")
			for index := range fn.StringValues {
				if fn.StringValues[index].Origin == StringOriginNamedConvert {
					fn.StringValues[index].Backing, fn.StringValues[index].Lifetime = StringBackingOtherResolved, StringLifetimeInherited
					fn.StringValues[index].Literal, fn.StringValues[index].ByteCount, fn.StringValues[index].RuneCount = 0, 0, 0
				}
			}
		},
		"named string %": func(m *Module) {
			fn := stringFactsFunction(m, "main")
			for index := range fn.StringValues {
				if fn.StringValues[index].Origin == StringOriginNamedConvert {
					fn.StringValues[index].Source = fn.StringValues[index].Value
				}
			}
		},
		"byte or rune count does not match": func(m *Module) {
			m.StringLiterals[0].RuneCount++
		},
		"not valid UTF-8": func(m *Module) {
			m.StringLiterals[0].Payload = "\xff"
			m.StringLiterals[0].ByteCount, m.StringLiterals[0].RuneCount = 1, 1
		},
		"origin": func(m *Module) {
			fn := stringFactsFunction(m, "main")
			for index := range fn.StringValues {
				if fn.StringValues[index].Origin == StringOriginCallResult {
					fn.StringValues[index].Origin = StringOriginStorageLoad
				}
			}
		},
	}
	for want, tamper := range cases {
		module := buildStringFactsModule(t)
		tamper(module)
		if err := Verify(module); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: err = %v", want, err)
		}
	}
}

// The facts travel through the JSON transport and verify on the way back.
func TestStringFactsSurviveSerialization(t *testing.T) {
	module := buildStringFactsModule(t)
	data, err := Serialize(module)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := Deserialize(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(decoded.StringLiterals) != len(module.StringLiterals) {
		t.Fatalf("literal plans %d, want %d", len(decoded.StringLiterals), len(module.StringLiterals))
	}
	main, original := stringFactsFunction(decoded, "main"), stringFactsFunction(module, "main")
	if len(main.StringValues) != len(original.StringValues) || len(main.StringOperations) != len(original.StringOperations) {
		t.Fatalf("facts %d/%d, want %d/%d", len(main.StringValues), len(main.StringOperations), len(original.StringValues), len(original.StringOperations))
	}
}
