package sema

import "testing"

// An ownership test narrows a conditionally available Place wherever the
// tested value decides the path: through !, && and ||, in the right operand,
// in loops, assertions and subjectless switches. A value the right operand
// consumed is not available again.
// Rules: rules/memory/ownership.md — §§ 5.6, 20–21; rules/memory/references.md — § 4;
// rules/foundations/operators.md — "Short-circuit evaluation".
func TestAvailabilityRefinementThroughConditions(t *testing.T) {
	prelude := "fn Flag() bool { return true }\ntype Own struct { V: int[], N: int, }\nfn Eat(o: Own) void { discard o.N }\nfn Seen(o: ref Own) bool { return o.N > 0 }\nfn Gone(o: Own) bool { return o.N > 0 }\nfn Look(o: ref Own) void { discard o.N }\n"
	checkConformance(t, prelude, []conformanceCase{
		{"field avail", "fn F() void {\n let mut o: Own\n if Flag() { let v :<- o.V\n discard v }\n if o.V is available {\n let r := ref o.V\n discard r.Len\n }\n}", ""},
		{"field cond", "fn F() void {\n let mut o: Own\n if Flag() { let v :<- o.V\n discard v }\n let r := ref o.V\n discard r.Len\n}", "was moved on one possible"},
		{"field cond sibling", "fn F() void {\n let mut o: Own\n if Flag() { let v :<- o.V\n discard v }\n let r := ref o.N\n discard *r\n}", ""},
		{"whole avail through field", "fn F() void {\n let mut o: Own\n if Flag() { let v :<- o.V\n discard v }\n if o.V is available {\n let r := ref o\n Look(r)\n }\n}", ""},
		{"whole ref after partial", "fn F() void {\n let mut o: Own\n if Flag() { let v :<- o.V\n discard v }\n let r := ref o\n Look(r)\n}", "was moved on one possible"},
		{"refined invalidated", "fn F() void {\n let mut o: Own\n if Flag() { Eat(<-o) }\n if o is available {\n Eat(<-o)\n let r := ref o\n Look(r)\n }\n}", "consumed by call"},
		{"refined and", "fn F() void {\n let mut o: Own\n if Flag() { Eat(<-o) }\n if o is available && Flag() {\n let r := ref o\n Look(r)\n }\n}", ""},
		{"refined not return", "fn F() void {\n let mut o: Own\n if Flag() { Eat(<-o) }\n if !(o is available) { return }\n let r := ref o\n Look(r)\n}", ""},
		{"arena generation", "fn F() Result[void, error] {\n let mut m := Arena.Growable(64u)\n let p := try m.New[int]()\n m.Reset()\n if m is available { discard *p }\n return Ok()\n}", "eset"},
		{"refined closure", "fn F() void {\n let mut o: Own\n if Flag() { Eat(<-o) }\n if o is available {\n let f := capture(ref o) fn() int { return o.N }\n discard f()\n }\n}", ""},
		{"cond closure", "fn F() void {\n let mut o: Own\n if Flag() { Eat(<-o) }\n let f := capture(ref o) fn() int { return o.N }\n discard f()\n}", "consumed by"},
		{"rhs", "fn F() void {\n let mut o: Own\n if Flag() { Eat(<-o) }\n if o is available && Seen(o) { Look(o) }\n}", ""},
		{"rhs consumes", "fn F() void {\n let mut o: Own\n if Flag() { Eat(<-o) }\n if o is available && Gone(<-o) { Look(o) }\n}", "consumed by call"},
		{"after rhs consumes", "fn F() void {\n let mut o: Own\n if Flag() { Eat(<-o) }\n if o is available && Gone(<-o) { discard Flag() }\n Look(o)\n}", "consumed by"},
		{"or else", "fn F() void {\n let mut o: Own\n if Flag() { Eat(<-o) }\n if o is not available || Flag() { return }\n Look(o)\n}", ""},
		{"or then", "fn F() void {\n let mut o: Own\n if Flag() { Eat(<-o) }\n if o is available || Flag() { Look(o) }\n}", "consumed by"},
		{"not and else", "fn F() void {\n let mut o: Own\n if Flag() { Eat(<-o) }\n if !(o is not available || Flag()) { Look(o) }\n}", ""},
		{"and else", "fn F() void {\n let mut o: Own\n if Flag() { Eat(<-o) }\n if o is available && Flag() { discard Flag() } else { Look(o) }\n}", "consumed by"},
		{"two", "fn F() void {\n let mut o: Own\n let mut p: Own\n if Flag() { Eat(<-o)\n Eat(<-p) }\n if o is available && p is available { Look(o)\n Look(p) }\n}", ""},
		{"assert", "fn F() void {\n let mut o: Own\n if Flag() { Eat(<-o) }\n assert o is available\n Look(o)\n}", ""},
		{"while", "fn F() void {\n let mut o: Own\n if Flag() { Eat(<-o) }\n while o is available { Eat(<-o) }\n}", ""},
		{"while and", "fn F() void {\n let mut o: Own\n while o is available && Flag() { Eat(<-o) }\n}", ""},
		{"while bad", "fn F() void {\n let mut o: Own\n while Flag() { Eat(<-o) }\n}", "consumed by"},
		{"switch", "fn F() void {\n let mut o: Own\n if Flag() { Eat(<-o) }\n switch {\n case o is available: Look(o)\n default: discard Flag()\n }\n}", ""},
		{"switch not", "fn F() void {\n let mut o: Own\n if Flag() { Eat(<-o) }\n switch {\n case o is not available: discard Flag()\n default: Look(o)\n }\n}", ""},
		{"switch bad", "fn F() void {\n let mut o: Own\n if Flag() { Eat(<-o) }\n switch {\n case o is available: discard Flag()\n default: Look(o)\n }\n}", "consumed by call"},
		{"loop", "fn F() void {\n let mut o: Own\n for i in 0..3 {\n if o is available {\n let r := ref o\n Look(r)\n }\n if i == 1 && o is available { Eat(<-o) }\n }\n}", ""},
	})
}
