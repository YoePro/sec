package sema

import "testing"

// A borrowed interface view reads and writes exactly the properties the
// interface requires, with the accessors, setter fallibility and receiver
// authority the requirement declares.
// Rules: rules/declarations/interfaces.md — §§ 6, 7.1, 8; rules/declarations/properties.md — §§ 4–6.
func TestInterfaceViewProperties(t *testing.T) {
	prelude := "enum Bad error { No, }\ntype Cell struct { V: int, }\ninterface Sized {\n property Size: int { get }\n}\ninterface Store implements Sized {\n property Level: int {\n get\n set value\n }\n property Sink: int { set value }\n property Safe: int {\n get\n try set value Bad\n }\n property View: ref Cell { get }\n fn Look() ref Cell\n}\ninterface Holder[T] {\n property Item: T { get }\n}\n" +
		"type A struct { N: int, C: Cell, }\nimpl A implements Store {\n property Size: int { get { return self.N } }\n property Level: int {\n get { return self.N }\n set value { self.N = value }\n }\n property Sink: int { set value { self.N = value } }\n property Safe: int {\n get { return self.N }\n try set value Bad {\n if value < 0 { return Err(Bad.No) }\n self.N = value\n }\n }\n property View: ref Cell { get { return ref self.C } }\n fn Look() ref Cell { return ref self.C }\n property Extra: int { get { return 1 } }\n}\n"
	checkConformance(t, prelude, []conformanceCase{
		{"read", "fn F(x: ref Sized) int { return x.Size }", ""},
		{"inherited read", "fn F(x: ref Store) int { return x.Size + x.Level }", ""},
		{"concrete argument", "fn F(x: ref Store) int { return x.Size }\nfn G(a: ref A) int { return F(a) }", ""},
		{"generic interface", "fn F(x: ref Holder[int]) int { return x.Item }", ""},
		{"generic interface type", "fn F(x: ref Holder[int]) string { return x.Item }", "int"},
		{"write", "fn F(x: ref mut Store) void {\n x.Level = 3\n x.Level += 1\n x.Sink = 2\n}", ""},
		{"write through a shared view", "fn F(x: ref Store) void { x.Level = 3 }", "immutable place"},
		{"read of a write-only property", "fn F(x: ref Store) int { return x.Sink }", "has no getter"},
		{"compound of a write-only property", "fn F(x: ref mut Store) void { x.Sink += 3 }", "has no getter"},
		{"write of a read-only property", "fn F(x: ref mut Store) void { x.Size = 3 }", "has no setter"},
		{"wrong value type", "fn F(x: ref mut Store) void { x.Level = \"a\" }", "cannot assign"},
		{"fallible setter without try", "fn F(x: ref mut Store) void { x.Safe = 3 }", "requires try"},
		{"fallible setter with try", "fn F(x: ref mut Store) Result[void, Bad] {\n try x.Safe = 3\n return Ok()\n}", ""},
		{"member outside the interface", "fn F(x: ref Store) int { return x.Extra }", "unknown member"},
		{"borrow of a returned reference", "fn F(x: ref mut Store) int {\n let c := x.View\n x.Level = 2\n return c.V\n}", "borrowed"},
		{"borrow of a method result", "fn F(x: ref mut Store) int {\n let c := x.Look()\n x.Level = 2\n return c.V\n}", "borrowed"},
		{"returned reference", "fn F(x: ref Store) ref Cell { return x.View }", ""},
		{"no declared guarantee", "@noPanic\nfn F(x: ref Sized) int { return x.Size }", "noPanic"},
	})
}
