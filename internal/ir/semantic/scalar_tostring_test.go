package semantic

import (
	"reflect"
	"testing"

	"sec/internal/sema"
)

// A direct compiler-known ToString of an integer, float, decimal or rune sequence is one try materialization
// with a single builtin-formatted segment whose Result is the call's value, a
// char one with a single char segment (U+0000 + c); bool selects static text
// without a materialization (§§ 55-57).
// Rules: rules/compiler/compiler_known_members.md — §§ 52.1, 55-57, 59-61;
// rules/library/core-library.md — § 10.7;
// rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 19, 21.
func TestScalarToStringBuildsFormattedMaterialization(t *testing.T) {
	source := `module main

fn number(n: int) Result[string, StringError] {
    let text := try n.ToString()
    return Ok(text)
}

fn count(u: uint) Result[string, StringError] {
    let text := try u.ToString()
    return Ok(text)
}

fn flag(ok: bool) Result[string, StringError] {
    let text := try ok.ToString()
    return Ok(text)
}

fn letter(c: char) Result[string, StringError] {
    let text := try c.ToString()
    return Ok(text)
}

fn real(x: float) Result[string, StringError] {
    let text := try x.ToString()
    return Ok(text)
}

fn exact(d: decimal) Result[string, StringError] {
    let text := try d.ToString()
    return Ok(text)
}

fn runes(rs: rune[2]) Result[string, StringError] {
    let text := try rs.ToString()
    return Ok(text)
}
`
	module, err := analyzedModule(t, source, 19)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("%v\n%s", err, Format(module))
	}
	want := map[string]string{"number": "CKM-TOSTRING-SIGNED-INTEGER", "count": "CKM-TOSTRING-UNSIGNED-INTEGER", "flag": "", "letter": "char", "real": "CKM-TOSTRING-FLOAT", "exact": "CKM-TOSTRING-DECIMAL", "runes": "CKM-TOSTRING-RUNE-SEQUENCE"}
	for _, fn := range module.Functions {
		formatter, tracked := want[fn.Name]
		if !tracked {
			continue
		}
		var found []*StringMaterializationFacts
		texts := map[string]bool{}
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				switch op.Kind {
				case OpStringMaterialize:
					found = append(found, op.StringMaterialization)
				case OpConstString:
					texts[op.String] = true
				}
			}
		}
		if formatter == "char" {
			if len(found) != 1 || !reflect.DeepEqual(found[0].Segments, []sema.StringConcatSegmentKind{sema.StringConcatChar}) ||
				found[0].Formatters != nil || found[0].Failure != sema.StringMaterializationTry {
				t.Fatalf("%s: want one try materialization of a char segment\n%s", fn.Name, Format(module))
			}
		} else if formatter == "" {
			if len(found) != 0 || !texts["true"] || !texts["false"] {
				t.Fatalf("%s: bool ToString must select static text, got %d materializations and %v\n%s", fn.Name, len(found), texts, Format(module))
			}
		} else if len(found) != 1 || !reflect.DeepEqual(found[0].Segments, []sema.StringConcatSegmentKind{sema.StringConcatBuiltinFormatted}) ||
			!reflect.DeepEqual(found[0].Formatters, []string{formatter}) || found[0].Failure != sema.StringMaterializationTry {
			t.Fatalf("%s: want one try materialization formatted by %s\n%s", fn.Name, formatter, Format(module))
		}
		delete(want, fn.Name)
	}
	if len(want) != 0 {
		t.Fatalf("missing functions %v", want)
	}
}
