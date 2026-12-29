package secmlir

import (
	"strings"
	"testing"

	"sec/internal/platform/target"
)

// A pointer inside its own pointee is spelled without the pointee; only the
// operation that needs it gets a typed view. Other pointers keep their type
// and their module keeps its schema.
//
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md — §§ 1, 9.
func TestSelfPointersAreViewedWhereThePointeeIsNeeded(t *testing.T) {
	emit := func(source string) (string, uint32) {
		t.Helper()
		module, err := buildPackage19TargetSource(t, source, "linux", "amd64")
		if err != nil {
			t.Fatal(err)
		}
		definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
		plan, err := definition.ScalarPlan()
		if err != nil {
			t.Fatal(err)
		}
		version := RequiredSchema(module, callABISchema)
		output, err := EmitWithOptions(module, plan, EmitOptions{DialectVersion: version})
		if err != nil {
			t.Fatal(err)
		}
		return string(output), version
	}
	text, version := emit(`module main
type Node struct { value: int, next: RawPtr[Node], }
fn Next(at: RawPtr[Node]) RawPtr[Node] {
    unsafe { return at.Offset(1).Read().next }
}
fn main() int { return 0 }`)
	if version != callableSchema {
		t.Fatalf("schema = %d", version)
	}
	if strings.Count(text, `"sec.raw_ptr.view"(`) != 3 || !strings.Contains(text, `= "sec.raw_ptr.offset"(%p0`) {
		t.Fatalf("want one view into and one out of the offset, and one into the read:\n%s", text)
	}

	text, version = emit(`module main
type Leaf struct { value: int, }
type Holder struct { leaf: RawPtr[Leaf], }
fn Value(at: RawPtr[Holder]) int {
    unsafe { return at.Read().leaf.Read().value }
}
fn main() int { return 0 }`)
	if version != callABISchema || strings.Contains(text, "sec.raw_ptr.view") || strings.Contains(text, "!sec.raw_ptr<none>") {
		t.Fatalf("a pointer to another type needs no view (schema %d):\n%s", version, text)
	}
}
