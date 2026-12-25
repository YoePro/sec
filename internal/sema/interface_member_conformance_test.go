package sema

import "testing"

// Every parameter ownership and variadic mode is part of a method requirement.
// Rules: rules/declarations/interfaces.md — §§ 3.6, 6, 12;
// rules/declarations/functions.md — §§ 35-38.
func TestInterfaceParameterContracts(t *testing.T) {
	modes := []struct{ name, parameter, use string }{
		{"value", "m: Message", "discard m.Id"},
		{"ref", "m: ref Message", "discard m.Id"},
		{"ref mut", "m: ref mut Message", "m.Id = 2"},
		{"consuming", "-> m: Message", "discard m.Id"},
		{"variadic", "m: ...Message", "discard m.Len"},
	}
	var cases []conformanceCase
	for _, required := range modes {
		for _, given := range modes {
			want := ""
			if required.name != given.name {
				want = "parameter 1 m is"
			}
			cases = append(cases, conformanceCase{required.name + " by " + given.name,
				"interface Courier { fn Send(" + required.parameter + ") void }\n" +
					"impl Port implements Courier { fn Send(" + given.parameter + ") void { " + given.use + " } }\n", want})
		}
	}
	checkConformance(t, "type Message struct { Id: int }\ntype Port struct { N: int }\n", cases)
}

// Properties conform by type, accessors, fallibility, receiver and category.
// Rules: rules/declarations/interfaces.md — §§ 6, 8, 12.
func TestInterfacePropertyContracts(t *testing.T) {
	checkConformance(t, "enum E error { Bad }\ntype P struct { n: int }\n", []conformanceCase{
		{"get", "interface I { property V: int { get } }\nimpl P implements I { property V: int { get { return self.n } } }\n", ""},
		{"get set", "interface I { property V: int { get set v } }\nimpl P implements I { property V: int { get { return self.n } set v { self.n = v } } }\n", ""},
		{"more than required", "interface I { property V: int { get } }\nimpl P implements I { property V: int { get { return self.n } set v { self.n = v } } }\n", ""},
		{"missing", "interface I { property V: int { get } }\nimpl P implements I { fn W() int { return self.n } }\n", "V"},
		{"missing setter", "interface I { property V: int { get set v } }\nimpl P implements I { property V: int { get { return self.n } } }\n", "set"},
		{"wrong type", "interface I { property V: int { get } }\nimpl P implements I { property V: bool { get { return true } } }\n", "V"},
		{"fallible for infallible", "interface I { property V: int { get set v } }\nimpl P implements I { property V: int { get { return self.n } try set v { if v < 0 { return Err(E.Bad) } self.n = v } } }\n", "set"},
		{"static for instance", "interface I { property V: int { get } }\nimpl P implements I { static property V: int { get { return 1 } } }\n", "static"},
		{"mutating getter", "interface I { property V: int { get } }\nimpl P implements I { property V: int { get { self.n += 1 return self.n } } }\n", "V"},
		{"method for property", "interface I { property V: int { get } }\nimpl P implements I { fn V() int { return self.n } }\n", "V"},
		{"inherited", "interface A { property V: int { get } }\ninterface I implements A { fn W() int }\nimpl P implements I { fn W() int { return self.n } }\n", "V"},
		{"conflicting inherited", "interface A { property V: int { get } }\ninterface B { property V: bool { get } }\ninterface I implements A, B { }\n", "V"},
	})
}

// Generic interfaces: concrete contracts, inheritance through arguments, and
// constraints satisfied only by explicit conformance.
// Rules: rules/declarations/interfaces.md — §§ 5, 9.
func TestGenericInterfaceContracts(t *testing.T) {
	const prelude = "interface Source[T] { fn Next() T }\ninterface Named { fn Name() int }\ntype P struct { n: int }\n"
	const twoKeys = "interface Keyed[K] { fn Key(k: K) int }\nimpl P implements Keyed[int], Keyed[bool] { fn Key(k: int) int { return k + self.n } fn Key(k: bool) int { if k { return 1 } return self.n } }\n"
	checkConformance(t, prelude, []conformanceCase{
		{"concrete", "impl P implements Source[int] { fn Next() int { return self.n } }\n", ""},
		{"wrong argument", "impl P implements Source[bool] { fn Next() int { return self.n } }\n", "Next"},
		{"inherits generic", "interface Both[T] implements Source[T], Named { }\nimpl P implements Both[int] { fn Next() int { return self.n } fn Name() int { return 1 } }\n", ""},
		{"inherits generic, wrong", "interface Both[T] implements Source[T], Named { }\nimpl P implements Both[bool] { fn Next() int { return self.n } fn Name() int { return 1 } }\n", "Next"},
		{"inherits concrete", "interface Ints implements Source[int] { }\nimpl P implements Ints { fn Next() bool { return true } }\n", "Next"},
		{"inherited satisfies constraint", "interface Both[T] implements Source[T], Named { }\nimpl P implements Both[int] { fn Next() int { return self.n } fn Name() int { return 1 } }\nfn F[X: Source[int]](x: ref X) int { return x.Next() }\nfn M() int { let p := P { n: 1 } return F(ref p) }\n", ""},
		{"inherited, wrong argument", "interface Both[T] implements Source[T], Named { }\nimpl P implements Both[int] { fn Next() int { return self.n } fn Name() int { return 1 } }\nfn F[X: Source[bool]](x: ref X) bool { return x.Next() }\nfn M() bool { let p := P { n: 1 } return F(ref p) }\n", "Source[bool]"},
		{"structural match is not conformance", "impl P { fn Name() int { return 1 } }\nfn F[X: Named](x: ref X) int { return x.Name() }\nfn M() int { let p := P { n: 1 } return F(ref p) }\n", "Named"},
		{"argument constraint", "interface Keyed[K: Named] { fn Key(k: ref K) int }\nimpl P implements Keyed[int] { fn Key(k: ref int) int { return 1 } }\n", "Named"},
		{"argument count", "impl P implements Source[int, bool] { fn Next() int { return self.n } }\n", "Source"},
		{"missing arguments", "impl P implements Source { fn Next() int { return self.n } }\n", "Source"},
		{"method generics", "interface Bad { fn Map[U](v: int) U }\n", "Map"},
		{"two instances", "impl P implements Source[int], Source[bool] { fn Next() int { return self.n } }\n", "Next"},
		{"two instances by overload", twoKeys, ""},
		{"second instance satisfies constraint", twoKeys + "fn F[X: Keyed[bool]](x: ref X) int { return x.Key(true) }\nfn M() int { let p := P { n: 1 } return F(ref p) }\n", ""},
		{"same instance twice", "impl P implements Source[int], Source[int] { fn Next() int { return self.n } }\n", "duplicate implemented interface Source[int]"},
		{"inherits a later declaration", "interface Early implements Late[int] { fn A() int }\ninterface Late[T] { fn B() T }\nimpl P implements Early { fn A() int { return 1 } fn B() int { return self.n } }\nfn F[X: Late[int]](x: ref X) int { return x.B() }\nfn M() int { let p := P { n: 1 } return F(ref p) }\n", ""},
		{"inherits a later declaration, missing", "interface Early implements Late[int] { fn A() int }\ninterface Late[T] { fn B() T }\nimpl P implements Early { fn A() int { return self.n } }\n", "missing method B"},
		{"inherits a later plain declaration, missing", "interface Early implements Late { fn A() int }\ninterface Late { fn B() int }\nimpl P implements Early { fn A() int { return self.n } }\n", "missing method B"},
		{"signature names a later declaration", "interface Early { fn A(v: ref Late[int]) int }\ninterface Late[T] { fn B() T }\nimpl P implements Early { fn A(v: ref Late[int]) int { return v.B() + self.n } }\nfn F(v: ref Late[int]) int { return v.B() }\nfn G(e: ref Early, v: ref Late[int]) int { return e.A(v) }\n", ""},
		{"cycle", "interface X implements Y { }\ninterface Y implements X { }\n", "X"},
		{"generic implementer", "type Q[T] struct { v: T }\nimpl Q[T] implements Source[T] { fn Next() T { return self.v } }\nfn F[X: Source[int]](x: ref X) int { return x.Next() }\nfn M() int { let q := Q[int] { v: 1 } return F(ref q) }\n", ""},
	})
}
