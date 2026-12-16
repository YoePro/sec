package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestDecimalMembersLSP loads the trusted core: decimal and decimal128 share
// the compiler-known conversions and the core-declared ToString overloads, and
// hover shows the selected conversion signature.
// Rules: rules/library/core-library.md §§ 10.2, 10.4, 10.6, 10.7.
func TestDecimalMembersLSP(t *testing.T) {
	uri := uriFromPath(filepath.Join(t.TempDir(), "decimal_members.sec"))
	source := `module main

fn Use(value: decimal, wide: decimal128) Result[void, error] {
    let whole: int64 := try value.ToInt64(RoundingMode.Floor)
    let ratio: float64 := try wide.ToFloat64()
    let text: string := try wide.ToString("N2", ",", " ")
    let plain: string := try value.ToString("F2")
    discard whole
    discard ratio
    discard text
    discard plain
    return Ok()
}
`
	for _, diagnostic := range analyze(uri, source) {
		if diagnostic.Severity == 1 {
			t.Fatalf("unexpected error: %+v", diagnostic)
		}
	}
	position := offsetPosition(source, strings.Index(source, "ToFloat64"))
	hover, ok := hoverForSource(uri, source, position)
	if !ok || !strings.Contains(hover.Contents.Value, "Result[float64, ConversionError]") {
		t.Fatal(hover, ok)
	}
}

// TestDecimalSignatureHelp covers every method and approved overload on both
// carriers, with exact public parameter names/types rather than display parsing.
// Rules: rules/library/core-library.md — §§10.2,10.4,10.6;
// rules/compiler/compiler_known_members.md — §74.3, LSP.
func TestDecimalSignatureHelp(t *testing.T) {
	for _, receiver := range []string{"decimal", "decimal128"} {
		for _, test := range []struct {
			name, args, result string
			parameters         []string
			optional           int
		}{
			{"Normalize", "", receiver, nil, 0}, {"Floor", "", receiver, nil, 0}, {"Ceiling", "", receiver, nil, 0}, {"Truncate", "", receiver, nil, 0}, {"Round", "", receiver, nil, 0},
			{"Min", "value", receiver, []string{"other: " + receiver}, 0}, {"Max", "value", receiver, []string{"other: " + receiver}, 0},
			{"Abs", "", "Result[" + receiver + ", OverflowError]", nil, 0},
			{"Clamp", "value, value", "Result[" + receiver + ", RangeError]", []string{"minimum: " + receiver, "maximum: " + receiver}, 0},
			{"Rescale", "2", "Result[" + receiver + ", PrecisionError]", []string{"scale: int32"}, 0},
			{"RoundTo", "2, RoundingMode.Floor", "Result[" + receiver + ", PrecisionError]", []string{"scale: int32", "mode: RoundingMode"}, 1},
			{"ToInt", "RoundingMode.Floor", "Result[int, ConversionError]", []string{"mode: RoundingMode"}, 1},
			{"ToInt32", "RoundingMode.Floor", "Result[int32, ConversionError]", []string{"mode: RoundingMode"}, 1},
			{"ToInt64", "RoundingMode.Floor", "Result[int64, ConversionError]", []string{"mode: RoundingMode"}, 1},
			{"ToInt128", "RoundingMode.Floor", "Result[int128, ConversionError]", []string{"mode: RoundingMode"}, 1},
			{"ToFloat", "RoundingMode.Floor", "Result[float, ConversionError]", []string{"mode: RoundingMode"}, 1},
			{"ToFloat32", "RoundingMode.Floor", "Result[float32, ConversionError]", []string{"mode: RoundingMode"}, 1},
			{"ToFloat64", "RoundingMode.Floor", "Result[float64, ConversionError]", []string{"mode: RoundingMode"}, 1},
		} {
			t.Run(receiver+"/"+test.name, func(t *testing.T) {
				source := "module main\nfn F(value: " + receiver + ") void {\n discard value." + test.name + "(" + test.args + ")\n}\n"
				uri := uriFromPath(filepath.Join(t.TempDir(), "decimal_signature.sec"))
				// Query before the close parenthesis, including the final argument.
				offset := strings.Index(source, test.name+"(") + len(test.name) + 1 + len(test.args)
				help, ok := signatureHelpForSource(uri, source, offsetPosition(source, offset))
				if !ok || len(help.Signatures) != 1+test.optional {
					t.Fatalf("no overload help: %+v %v", help, ok)
				}
				for index, signature := range help.Signatures {
					count := len(test.parameters) - test.optional + index
					want := "fn " + test.name + "(" + strings.Join(test.parameters[:count], ", ") + ") " + test.result
					if signature.Label != want || len(signature.Parameters) != count || signature.Documentation.Value == "" {
						t.Fatalf("signature %+v, want %s", signature, want)
					}
					for i, parameter := range signature.Parameters {
						if parameter.Label != test.parameters[i] {
							t.Fatalf("parameter %+v", parameter)
						}
					}
				}
				if help.ActiveSignature != test.optional {
					t.Fatalf("wrong selected overload %+v", help)
				}
			})
		}
	}
}

// TestDecimalPublicSurfaceNavigation covers the full mirrored property/method
// inventory and the three trusted-core ToString overloads. Compiler-owned
// symbols navigate to friendly read-only documents; ToString keeps real source.
// Rules: rules/compiler/compiler_known_members.md — §74.3, Synthetic definitions;
// rules/library/core-library.md — §§10.2,10.4,10.7.
func TestDecimalPublicSurfaceNavigation(t *testing.T) {
	for _, receiver := range []string{"decimal", "decimal128"} {
		t.Run(receiver, func(t *testing.T) {
			names := []string{"Scale", "IsInteger", "IsZero", "IsPositive", "IsNegative", "Sign", "Normalize", "Floor", "Ceiling", "Truncate", "Round", "Min", "Max", "Abs", "Clamp", "Rescale", "RoundTo", "ToInt", "ToInt32", "ToInt64", "ToInt128", "ToFloat", "ToFloat32", "ToFloat64"}
			arguments := map[string]string{"Min": "value", "Max": "value", "Clamp": "value, value", "Rescale": "2", "RoundTo": "2"}
			var body strings.Builder
			body.WriteString("module main\nfn F(value: " + receiver + ") void {\n")
			for index, name := range names {
				body.WriteString("discard value." + name)
				if index >= 6 {
					body.WriteString("(" + arguments[name] + ")")
				}
				body.WriteByte('\n')
			}
			body.WriteString("discard value.ToString()\ndiscard value.ToString(\"R\")\ndiscard value.ToString(\"N2\", \",\", \" \")\n}\n")
			source := body.String()
			uri := uriFromPath(filepath.Join(t.TempDir(), "decimal_navigation.sec"))
			for _, diagnostic := range analyze(uri, source) {
				if diagnostic.Severity == 1 {
					t.Fatalf("valid mirrored API rejected: %+v", diagnostic)
				}
			}
			for index, name := range names {
				offset := strings.Index(source, "value."+name) + len("value.")
				pos := offsetPosition(source, offset)
				hover, ok := hoverForSource(uri, source, pos)
				if !ok || !strings.Contains(hover.Contents.Value, name) {
					t.Fatalf("missing hover %s: %+v", name, hover)
				}
				if index < 6 && !strings.Contains(hover.Contents.Value, "property "+name) {
					t.Fatalf("property presented as method: %+v", hover)
				}
				locations := definitionsForSource(uri, source, pos)
				if len(locations) != 1 {
					t.Fatalf("missing navigation %s: %+v", name, locations)
				}
				text, ok := compilerKnownDefinitionText(locations[0].URI)
				if !ok || !strings.Contains(text, "Member:     "+receiver+"."+name) || !strings.Contains(text, "Synthetic read-only definition") {
					t.Fatalf("incorrect synthetic %s: %s", name, text)
				}
				assertNoCompilerKnownDisplayIDs(t, text)
			}
			for _, call := range []string{"ToString()", "ToString(\"R\")", "ToString(\"N2\", \",\", \" \")"} {
				offset := strings.Index(source, call)
				if offset < 0 {
					t.Fatal("fixture missing call", call)
				}
				locations := definitionsForSource(uri, source, offsetPosition(source, offset))
				if len(locations) != 1 || !strings.HasSuffix(locations[0].URI, "/core/"+receiver+".sec") {
					t.Fatalf("ToString lost real core source: %+v", locations)
				}
				help, ok := signatureHelpForSource(uri, source, offsetPosition(source, offset+len(call)-1))
				if !ok || len(help.Signatures) == 0 || !strings.Contains(help.Signatures[help.ActiveSignature].Label, "Result[string, StringError]") {
					t.Fatalf("missing ToString signature: %+v", help)
				}
			}
			completionSource := "module main\nfn F(value: " + receiver + ") void {\nvalue.\n}\n"
			items := completeSource(uri, completionSource, strings.Index(completionSource, "value.")+len("value."))
			seen := map[string]bool{}
			for _, item := range items {
				seen[item.Label] = true
			}
			for _, name := range append(names, "ToString") {
				if !seen[name] {
					t.Fatalf("completion missing %s: %+v", name, items)
				}
			}
		})
	}
}

// TestDecimalSignatureRecovery selects explicit overloads while editing a
// missing/wrong argument, and preserves property syntax and nominal operands.
// Rules: rules/tooling/lsp.md — Signature help, Invalid regions;
// rules/library/core-library.md — §§10.2,10.4,10A.
func TestDecimalSignatureRecovery(t *testing.T) {
	for _, test := range []struct {
		prefix, call, marker string
		selected, parameter  int
		want                 string
	}{
		{"", "value.ToInt64()", "ToInt64(", 0, 0, "fn ToInt64() Result[int64, ConversionError]"},
		{"", "value.ToInt64(123)", "ToInt64(123", 1, 0, "fn ToInt64(mode: RoundingMode) Result[int64, ConversionError]"},
		{"", "value.RoundTo(2, )", "RoundTo(2, ", 1, 1, "fn RoundTo(scale: int32, mode: RoundingMode) Result[decimal128, PrecisionError]"},
		{"type Amount decimal128 scale 2 range 0..100\n", "named.Min(named)", "Min(named", 0, 0, "fn Min(other: Amount) Amount"},
	} {
		source := "module main\n" + test.prefix + "fn F(value: decimal128, named: " + func() string {
			if test.prefix != "" {
				return "Amount"
			}
			return "decimal128"
		}() + ") void {\ndiscard " + test.call + "\n}\n"
		uri := uriFromPath(filepath.Join(t.TempDir(), "decimal_recovery.sec"))
		help, ok := signatureHelpForSource(uri, source, offsetPosition(source, strings.Index(source, test.marker)+len(test.marker)))
		if !ok || help.ActiveSignature != test.selected || help.ActiveParameter != test.parameter || help.Signatures[help.ActiveSignature].Label != test.want {
			t.Fatalf("%s: %+v ok=%v", test.call, help, ok)
		}
	}
	source := "module main\nfn F(value: decimal128) void {discard value.Scale()}\n"
	if help, ok := signatureHelpForSource("file:///tmp/decimal_property.sec", source, offsetPosition(source, strings.Index(source, "Scale(")+len("Scale("))); ok {
		t.Fatalf("property acquired signature %+v", help)
	}
}
