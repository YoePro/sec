package sema

import (
	"strings"
	"testing"
)

// TestDecimalPublicAPIParity audits the complete MD-068 registry inventory,
// including properties, nominal operand/results, optional overload parameters,
// synthetic documentation and exclusion of invented coefficient/parse members.
// Rules: rules/corrections/applied/md066-md067-md068-decimal-correction-20261028.md — §9(2–5);
// rules/compiler/compiler_known_members.md — §74.3.
func TestDecimalPublicAPIParity(t *testing.T) {
	expected := map[string]string{
		"Scale": "int32", "IsInteger": "bool", "IsZero": "bool", "IsPositive": "bool", "IsNegative": "bool", "Sign": "int",
		"Normalize": "decimal", "Floor": "decimal", "Ceiling": "decimal", "Truncate": "decimal", "Round": "decimal",
		"Min": "decimal", "Max": "decimal", "Abs": "Result[decimal, OverflowError]", "Clamp": "Result[decimal, RangeError]",
		"Rescale": "Result[decimal, PrecisionError]", "RoundTo": "Result[decimal, PrecisionError]",
		"ToInt": "Result[int, ConversionError]", "ToInt32": "Result[int32, ConversionError]", "ToInt64": "Result[int64, ConversionError]", "ToInt128": "Result[int128, ConversionError]",
		"ToFloat": "Result[float, ConversionError]", "ToFloat32": "Result[float32, ConversionError]", "ToFloat64": "Result[float64, ConversionError]",
	}
	var narrow map[string]CompilerKnownMember
	for _, receiver := range []string{"decimal", "decimal128"} {
		seen := map[string]CompilerKnownMember{}
		prefix := "CKM-DECIMAL-"
		if receiver == "decimal128" {
			prefix = "CKM-DECIMAL128-"
		}
		for _, member := range CompilerKnownMembersForType(builtinType(receiver), false) {
			if !strings.HasPrefix(member.ID, prefix) {
				continue
			}
			result, wanted := expected[member.Name]
			if !wanted {
				t.Fatalf("invented member %s.%s", receiver, member.Name)
			}
			if _, duplicate := seen[member.Name]; duplicate {
				t.Fatalf("duplicate %s.%s", receiver, member.Name)
			}
			result = strings.ReplaceAll(result, "decimal", receiver)
			if got := typeDisplayName(member.Result); got != result {
				t.Fatalf("%s.%s returns %s, expected %s", receiver, member.Name, got, result)
			}
			if member.ID != prefix+strings.ToUpper(member.Name) || member.Documentation == "" || member.Signature == "" || member.Rule == "" {
				t.Fatalf("missing identity/docs: %+v", member)
			}
			text := CompilerKnownSyntheticDefinition(member)
			lines := strings.Split(text, "\n")
			line := CompilerKnownSyntheticSignatureLine(text)
			overloads := compilerKnownOverloads(member.Signature)
			if line <= 0 || lines[line] != overloads[len(overloads)-1] || !strings.Contains(strings.Join(lines[:line], "\n"), "// "+member.Documentation) {
				t.Fatalf("signature/docs detached: %s", text)
			}
			if member.Kind == CompilerKnownMethod {
				optional := 0
				if strings.HasPrefix(member.Name, "ToInt") || strings.HasPrefix(member.Name, "ToFloat") || member.Name == "RoundTo" {
					optional = 1
				}
				if member.OptionalParameters != optional {
					t.Fatalf("%s overloads: %+v", member.Name, member)
				}
				if optional == 1 {
					last := member.Parameters[len(member.Parameters)-1]
					if last.Name != "mode" || last.Type.Name != "RoundingMode" {
						t.Fatal(last)
					}
				}
				if member.Name == "Min" || member.Name == "Max" || member.Name == "Clamp" {
					for _, parameter := range member.Parameters {
						if parameter.Type.Name != receiver {
							t.Fatal("wrong operand carrier", member)
						}
					}
				}
			} else if len(member.Parameters) != 0 || member.OptionalParameters != 0 {
				t.Fatal("property acquired call parameters", member)
			}
			if receiver == "decimal128" {
				other := narrow[member.Name]
				if strings.ReplaceAll(member.Signature, "decimal128", "decimal") != other.Signature || member.Kind != other.Kind || len(member.Parameters) != len(other.Parameters) {
					t.Fatalf("mirror mismatch %s: %s vs %s", member.Name, member.Signature, other.Signature)
				}
			}
			seen[member.Name] = member
		}
		if len(seen) != len(expected) {
			t.Fatalf("%s inventory %d, want %d", receiver, len(seen), len(expected))
		}
		if receiver == "decimal" {
			narrow = seen
		}
	}
}
