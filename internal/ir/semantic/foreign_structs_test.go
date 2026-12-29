package semantic

import (
	"strings"
	"testing"
)

const foreignStructSource = `module main
extern "C" type Session struct
extern "C" type Request struct { size: c::int, session: RawPtr[Session], }
type Plain struct { size: c::int, }
extern "C" fn Send(request: Request, session: ref Session) c::int
fn Use(request: Request, session: ref Session, plain: Plain) c::int {
    discard plain
    return Send(request, session)
}
`

// Semantic IR tells a C struct, an incomplete one and an ordinary struct apart.
// Rules: rules/platform/ffi.md — §§ 15–17, 50.
func TestForeignStructDefinitions(t *testing.T) {
	module := callABIModuleOf(t, foreignStructSource, "amd64")
	seen := map[string]StructDefinition{}
	for _, definition := range module.Structs {
		seen[definition.Name] = definition
	}
	if request := seen["Request"]; request.ForeignABI != "C" || request.Incomplete || request.Defaultable || len(request.Fields) != 2 {
		t.Errorf("Request = %+v", request)
	}
	if session := seen["Session"]; session.ForeignABI != "C" || !session.Incomplete || len(session.Fields) != 0 {
		t.Errorf("Session = %+v", session)
	}
	if plain := seen["Plain"]; plain.ForeignABI != "" || plain.Incomplete || !plain.Defaultable {
		t.Errorf("Plain = %+v", plain)
	}
	text := Format(module)
	for _, want := range []string{" extern=C {", " extern=C incomplete {"} {
		if !strings.Contains(text, want) {
			t.Errorf("printed module lacks %q:\n%s", want, text)
		}
	}
	for index := range module.Structs {
		if module.Structs[index].Name == "Plain" {
			module.Structs[index].Incomplete = true
		}
	}
	if err := verifyStructDefinitions(module); err == nil || !strings.Contains(err.Error(), "is not a valid C struct") {
		t.Errorf("an incomplete struct without a C declaration verifies: %v", err)
	}
}

// Semantic IR marks a C union, builds it from one member and keeps every
// member at the start of its storage.
// Rules: rules/platform/ffi.md — §§ 18, 50; rules/compiler/semantic_ir.md — § 23(5).
func TestForeignUnionDefinition(t *testing.T) {
	module := callABIModuleOf(t, `module main
extern "C" type Value union { whole: c::int, real: c::double, }
extern "C" fn Take(value: Value) void
fn Use(real: c::double) c::int {
    let value := Value { real: real }
    Take(value)
    return value.whole
}
`, "amd64")
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	text := Format(module)
	for _, want := range []string{" extern=C union {", "foreign-union.construct"} {
		if !strings.Contains(text, want) {
			t.Errorf("printed module lacks %q:\n%s", want, text)
		}
	}
	union := &module.Structs[0]
	if union.Name != "Value" || !union.Overlapping || len(union.Fields) != 2 {
		t.Fatalf("union = %+v", *union)
	}
	union.ForeignABI = ""
	if err := verifyStructDefinitions(module); err == nil || !strings.Contains(err.Error(), "is not a valid C struct") {
		t.Errorf("a Sec struct with overlapping fields verifies: %v", err)
	}
}

// Semantic IR marks a C enum, whose every carrier value is valid, and no test
// for a declared value stands before one.
// Rules: rules/platform/ffi.md — §§ 19, 50; rules/declarations/enums.md — § 19.
func TestForeignEnumDefinition(t *testing.T) {
	module := callABIModuleOf(t, `module main
extern "C" type Color enum { Red = 1, Green = 2, }
extern "C" fn Paint(c: Color) void
fn Use(raw: int) void {
    match Color(raw) {
        Ok(c)  => { Paint(c) }
        Err(_) => { Paint(Color.Red) }
    }
}
`, "amd64")
	found := false
	for _, definition := range module.Enums {
		if definition.Name == "Color" {
			found = definition.ForeignABI == "C" && definition.Open() && definition.RepresentationKind == EnumRepresentationInteger
		}
	}
	text := Format(module)
	if !found || !strings.Contains(text, "representation=integer width=0 extern=C {") || strings.Contains(text, string(OpEnumIsDeclared)) {
		t.Errorf("C enum definition or conversion is wrong:\n%s", text)
	}
	for index := range module.Enums {
		if module.Enums[index].Name == "Color" {
			module.Enums[index].ForeignABI = "D"
		}
	}
	if err := verifyEnumUnionDefinitions(module); err == nil || !strings.Contains(err.Error(), "is not a C enum") {
		t.Errorf("an unknown foreign ABI verifies: %v", err)
	}
}
