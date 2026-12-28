package sema

import (
	"strings"
	"testing"
)

// checkMatrix analyzes each statement alone in a function with the given
// parameters. An empty want accepts it; otherwise one error must contain want.
func checkMatrix(t *testing.T, declarations, parameters string, cases [][2]string) {
	t.Helper()
	for _, test := range cases {
		source := "module main\n" + declarations + "\nfn Use(" + parameters + ") void {\n    " + test[0] + "\n}\n"
		errors := analyzeSourceRaw(t, source)
		kept := errors[:0:0]
		for _, err := range errors {
			// Each case uses only its own parameters.
			if !strings.Contains(err.Message, "is never used") && !strings.Contains(err.Message, "unused parameter") {
				kept = append(kept, err)
			}
		}
		if test[1] == "" {
			if len(kept) != 0 {
				t.Errorf("%s: %v", test[0], kept)
			}
			continue
		}
		found := false
		for _, err := range kept {
			found = found || strings.Contains(err.Message, test[1])
		}
		if !found {
			t.Errorf("%s: want %q, got %v", test[0], test[1], kept)
		}
	}
}

// TestLengthFormsAgreeAcrossFamilies gives Len and len one uint count for
// every eligible family and rejects every other argument.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — §§ 33–42, 113C.1
func TestLengthFormsAgreeAcrossFamilies(t *testing.T) {
	families := []string{"string", "ref string", "int[3]", "ref int[]", "ref mut int[]", "ref int[3]", "list[int]", "ref list[int]", "list[int, 8]",
		"map[string, int]", "map[string, int, 4]", "set[string]", "set[string, 4]"}
	for _, family := range families {
		checkMatrix(t, "", "value: "+family, [][2]string{
			{"let same: bool := value.Len == len(value)\n    discard same", ""},
			{"let count: uint := len(value)\n    discard count", ""},
			{"let count: int := len(value)\n    discard count", "uint"},
			{"let count: int := value.Len\n    discard count", "uint"},
		})
	}
	impostor := "type Impostor struct {\n    items: int,\n}\nimpl Impostor {\n    fn Len() uint { return 1 }\n}"
	checkMatrix(t, impostor, "value: Impostor, n: int, values: ref int[]", [][2]string{
		{"discard len(value)", "len"},
		{"discard len(n)", "len"},
		{"discard len(values, values)", "len"},
		{"discard len()", "len"},
	})
	if errors := analyzeSourceRaw(t, "module main\nfn len(value: int) uint { discard value\n return 0 }\n"); len(errors) == 0 {
		t.Error("a user function named len was accepted")
	}
}

// TestEmptinessForms keeps the property spelling and the eligible receivers.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — §§ 40, 113C.1(1)
func TestEmptinessForms(t *testing.T) {
	for _, family := range []string{"int[3]", "ref int[]", "list[int]", "list[int, 8]", "map[string, int]", "set[string]"} {
		checkMatrix(t, "", "value: "+family, [][2]string{
			{"let empty: bool := value.IsEmpty\n    discard empty", ""},
			{"discard value.IsEmpty()", "IsEmpty"},
		})
	}
	checkMatrix(t, "", "value: StringView, n: int", [][2]string{
		{"let empty: bool := value.IsEmpty()\n    discard empty", ""},
		{"discard n.IsEmpty", "IsEmpty"},
	})
}

// TestNumericMemberMatrix separates type members from instance members and
// keeps the exact resolved type.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — § 113C.3
//   - rules/library/core-library.md — §§ 9.4, 10.1
func TestNumericMemberMatrix(t *testing.T) {
	checkMatrix(t, "", "n: int32, u: uint8, f: float32, d: decimal", [][2]string{
		{"let v: int32 := int32.Min\n    discard v", ""},
		{"let v: uint8 := uint8.Max\n    discard v", ""},
		{"let v: uint := int32.Bits\n    discard v", ""},
		{"let v: float32 := float32.Epsilon\n    discard v", ""},
		{"let v: float32 := float32.NegativeInfinity\n    discard v", ""},
		{"let v: float64 := float64.NaN\n    discard v", ""},
		{"let v: Option[string] := int.Unit\n    discard v", ""},
		{"let v: Option[string] := decimal.Unit\n    discard v", ""},
		{"let v: int32 := d.Scale\n    discard v", ""},
		{"let v: float32 := f.Floor\n    discard v", ""},
		{"let v: bool := f.IsSubnormal\n    discard v", ""},
		{"let v: float32 := f.Min(f)\n    discard v", ""},
		{"let v: Result[float32, RangeError] := f.Clamp(f, f)\n    discard v", ""},
		{"discard int32.min", "min"},
		{"discard int32.NaN", "int32 is a type"},
		{"discard float32.Bits", "float32 is a type"},
		{"discard bool.Min", "bool is a type"},
		{"discard n.Bits", "Bits"},
		{"discard n.Unit", "Unit"},
		{"discard decimal.Scale", "decimal is a type"},
		{"discard f.Floor()", "Floor"},
		{"discard u.IsNaN", "IsNaN"},
	})
}

// TestCollectionMemberMatrix keeps every operation on its own receivers.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — §§ 50, 97.3–97.4, 113C.4
func TestCollectionMemberMatrix(t *testing.T) {
	checkMatrix(t, "", "a: ref mut int[], l: ref mut list[int], b: ref mut list[int, 8], m: ref mut map[string, int], s: ref mut set[int], r: ref list[int], fixed: int[3]", [][2]string{
		{"a.Fill(1)", ""},
		{"a.Reverse()", ""},
		{"let v: Result[void, CollectionError] := l.Append(1)\n    discard v", ""},
		{"let v: uint := l.Capacity\n    discard v", ""},
		{"let v: uint := b.Capacity\n    discard v", ""},
		{"let v: Result[void, CollectionError] := l.Reserve(4)\n    discard v", ""},
		{"let v: Result[list[int], CollectionError] := list[int].WithCapacity(4)\n    discard v", ""},
		{"let v: bool := m.ContainsKey(\"a\")\n    discard v", ""},
		{"let v: bool := s.Contains(1)\n    discard v", ""},
		{"discard r.Append(1)", "mutable"},
		{"discard a.Append(1)", "Append"},
		{"discard a.Capacity", "Capacity"},
		{"discard fixed.Capacity", "Capacity"},
		{"discard fixed.Reserve(1)", "Reserve"},
		{"discard m.Append(1)", "Append"},
		{"discard s.ContainsKey(1)", "ContainsKey"},
		{"discard l.Union(l)", "Union"},
		{"discard l.Reserve(-1)", "overflows uint"},
	})
}

// TestRawPointerMemberMatrix keeps the unsafe, typed and void restrictions.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — §§ 75, 97.7, 113C.5
func TestRawPointerMemberMatrix(t *testing.T) {
	checkMatrix(t, "", "p: RawPtr[int], b: RawPtr[byte], v: RawPtr[void]", [][2]string{
		{"unsafe { let x: int := p.Read()\n    discard x }", ""},
		{"unsafe { p.VolatileWrite(1) }", ""},
		{"unsafe { discard p.Offset(1) }", ""},
		{"unsafe { discard b.AddBytes(1) }", ""},
		{"unsafe { discard p.Difference(p) }", ""},
		{"discard p.Read()", "unsafe"},
		{"discard p.AsRef", "unsafe"},
		{"unsafe { discard v.Read() }", "void"},
		{"unsafe { discard v.Offset(1) }", "Offset"},
		{"unsafe { discard v.AsRef }", "void"},
		{"unsafe { discard p.AddBytes(1) }", "AddBytes"},
		{"unsafe { discard p.Difference(b) }", "Difference"},
	})
}

// TestIteratorRequirementMatrix requires explicit conformance and mutable
// authority; an equal method name is not the protocol.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — §§ 97.9, 113C.7
//   - rules/control-flow/flowcontrol_for.md — §§ 37–37.1
func TestIteratorRequirementMatrix(t *testing.T) {
	declarations := `type Conforming struct {
    left: int,
}
impl Conforming implements Iterator[int] {
    fn Next() Option[int] {
        if self.left == 0 { return None }
        self.left -= 1
        return Some(self.left)
    }
}
type NameOnly struct {
    left: int,
}
impl NameOnly {
    fn Next() Option[int] {
        self.left -= 1
        return Some(self.left)
    }
}
fn Drain[I: Iterator[int]](items: ref mut I) int {
    let mut total := 0
    for item in items { total += item }
    return total
}
fn View(items: ref mut Iterator[int]) int {
    let mut total := 0
    for item in items { total += item }
    return total
}`
	checkMatrix(t, declarations, "a: ref mut Conforming, b: ref mut NameOnly, shared: ref Iterator[int]", [][2]string{
		{"for item in a { discard item }", ""},
		{"discard Drain(a)", ""},
		{"discard View(a)", ""},
		{"for item in b { discard item }", "NameOnly"},
		{"discard Drain(b)", "NameOnly"},
		{"discard View(b)", "NameOnly"},
		{"for item in shared { discard item }", "mut"},
	})
}
