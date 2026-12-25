package sema

import "testing"

// Moving an owned member out needs the mutable receiver the requirement
// grants. Whether a member may stay empty on return is questions.md question 10.
// Rules: rules/declarations/interfaces.md — §§ 3.3, 6;
// rules/memory/ownership.md — partial ownership.
func TestInterfaceMethodConsumesOwnedMember(t *testing.T) {
	const prelude = "@noCopy\ntype Token struct { n: int }\nimpl Token { free { } }\ntype P struct { t: Token }\nfn Eat(-> t: Token) int { return t.n }\n"
	checkConformance(t, prelude, []conformanceCase{
		{"shared receiver", "interface I { fn Take() int }\nimpl P implements I { fn Take() int { return Eat(<-self.t) } }\n", "receiver"},
		{"mutable receiver, refilled", "interface I { mut fn Take() int }\nimpl P implements I { fn Take() int { let n := Eat(<-self.t) self.t = Token { n: 0 } return n } }\n", ""},
		{"optional member", "type O struct { t: Option[Token] }\ninterface I { mut fn Take() Option[Token] }\nimpl O implements I { fn Take() Option[Token] { let old :<- self.t self.t = None return old } }\n", ""},
	})
}
